package skillpack

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Masterminds/semver/v3"
	"github.com/goccy/go-yaml"
)

// errTooLarge trips once cumulative decompressed bytes exceed the cap.
var errTooLarge = errors.New("skillpack: uncompressed size exceeds limit")

// maxSkillMDBytes caps the SKILL.md read. The manifest is metadata, not payload,
// so it need not be read up to MaxUncompressedBytes; this bound is a
// defense-in-depth memory guard independent of the archive-wide limit.
const maxSkillMDBytes int64 = 1 << 20 // 1 MiB

// validationErr builds a single-field *ValidationError.
func validationErr(field, reason string) *ValidationError {
	return &ValidationError{Errors: []FieldError{{Field: field, Reason: reason}}}
}

// limitedReader counts decompressed bytes flowing through it and fails as soon
// as the running total exceeds max. Wrapping the gzip stream (not each entry)
// means a zip bomb can never force the tar reader to pull more than max+chunk
// bytes before the guard trips.
type limitedReader struct {
	r   io.Reader
	n   int64
	max int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += int64(n)
	if l.n > l.max {
		return n, errTooLarge
	}
	return n, err
}

// safePath cleans a tar entry name (tar uses forward slashes) and rejects
// absolute paths and any ".." traversal. Returns the cleaned relative path and
// true when the name is safe.
func safePath(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if strings.HasPrefix(name, "/") {
		return "", false
	}
	clean := path.Clean(name)
	if clean == ".." || clean == "." ||
		strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", false
	}
	if strings.HasPrefix(clean, "/") {
		return "", false
	}
	return clean, true
}

// legacyRegularType is the historical regular-file typeflag ('\x00'). It is the
// value of the now-deprecated tar.TypeRegA; archive/tar's Reader normalizes it
// to TypeReg on read, but we accept it defensively. Referenced by value to keep
// the guard clear of the SA1019 deprecation warning.
const legacyRegularType byte = 0

// isRegular reports whether a tar typeflag denotes a regular file. Everything
// that is not a regular file or a directory (symlink, hardlink, char/block
// device, fifo) is rejected by the caller with the "symlink" reason token.
func isRegular(typeflag byte) bool {
	return typeflag == tar.TypeReg || typeflag == legacyRegularType
}

// frontmatterBlock extracts the YAML between the leading "---" line and the
// next "---" line. Returns the raw YAML (with a trailing newline) and true when
// both delimiters are present.
func frontmatterBlock(data []byte) ([]byte, bool) {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	const open = "---\n"
	if !strings.HasPrefix(s, open) {
		return nil, false
	}
	rest := s[len(open):]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return nil, false
	}
	return []byte(rest[:idx+1]), true
}

var knownKeys = map[string]bool{
	"name": true, "description": true, "version": true,
	"license": true, "keywords": true,
}

// parseManifest extracts and validates the SKILL.md frontmatter. It returns the
// manifest, sorted forward-compat warnings, and a slice of FieldErrors (empty
// when the manifest is valid). packName must equal manifest.name; a present
// version must be valid semver and, when expectedVersion != "", equal it.
func parseManifest(data []byte, packName, expectedVersion string) (Manifest, []string, []FieldError) {
	block, ok := frontmatterBlock(data)
	if !ok {
		return Manifest{}, nil, []FieldError{{Field: "SKILL.md", Reason: ReasonBadFrontmatter}}
	}

	var raw map[string]any
	if err := yaml.Unmarshal(block, &raw); err != nil {
		return Manifest{}, nil, []FieldError{{Field: "frontmatter", Reason: ReasonBadFrontmatter}}
	}
	var m Manifest
	if err := yaml.Unmarshal(block, &m); err != nil {
		return Manifest{}, nil, []FieldError{{Field: "frontmatter", Reason: ReasonBadFrontmatter}}
	}

	var warnings []string
	for k := range raw {
		if !knownKeys[k] {
			warnings = append(warnings, "unknown frontmatter key: "+k)
		}
	}
	sort.Strings(warnings)

	var errs []FieldError
	if m.Name == "" || m.Name != packName {
		errs = append(errs, FieldError{Field: "name", Reason: ReasonBadFrontmatter})
	}
	// Spec: description is 1–500 characters. Count runes, not bytes, so a
	// multibyte description is measured by characters as documented.
	if trimmed := strings.TrimSpace(m.Description); trimmed == "" ||
		utf8.RuneCountInString(m.Description) > 500 {
		errs = append(errs, FieldError{Field: "description", Reason: ReasonBadFrontmatter})
	}
	if m.Version != "" {
		mv, err := semver.NewVersion(m.Version)
		switch {
		case err != nil:
			errs = append(errs, FieldError{Field: "version", Reason: ReasonBadFrontmatter})
		case expectedVersion != "":
			ev, everr := semver.NewVersion(expectedVersion)
			if everr != nil || !mv.Equal(ev) {
				errs = append(errs, FieldError{Field: "version", Reason: ReasonBadFrontmatter})
			}
		}
	}
	if len(m.Keywords) > 20 {
		errs = append(errs, FieldError{Field: "keywords", Reason: ReasonBadFrontmatter})
	}
	return m, warnings, errs
}

// walkTarball streams the gzip tarball through the safety guards, returning the
// sorted regular-file list and the raw SKILL.md bytes. Any guard failure yields
// a *ValidationError with a single field error (streaming cannot continue).
func walkTarball(r io.Reader, limits Limits) ([]string, []byte, *ValidationError) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, validationErr("archive", ReasonNotGzip)
	}
	defer func() { _ = gz.Close() }()

	lr := &limitedReader{r: gz, max: limits.MaxUncompressedBytes}
	tr := tar.NewReader(lr)

	var files []string
	var skillMD []byte
	count := 0

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if errors.Is(err, errTooLarge) {
				return nil, nil, validationErr("archive", ReasonTooLarge)
			}
			return nil, nil, validationErr("archive", ReasonNotGzip)
		}

		count++
		if count > limits.MaxTarballFiles {
			return nil, nil, validationErr("archive", ReasonTooManyFiles)
		}

		clean, ok := safePath(hdr.Name)
		if !ok {
			return nil, nil, validationErr(hdr.Name, ReasonPathTraversal)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if !isRegular(hdr.Typeflag) {
			return nil, nil, validationErr(hdr.Name, ReasonSymlink)
		}

		if clean == "SKILL.md" {
			// Cap the metadata read: read one byte past the limit so an
			// oversize SKILL.md is rejected rather than silently truncated.
			data, err := io.ReadAll(io.LimitReader(tr, maxSkillMDBytes+1))
			if err != nil {
				if errors.Is(err, errTooLarge) {
					return nil, nil, validationErr("archive", ReasonTooLarge)
				}
				return nil, nil, validationErr("archive", ReasonNotGzip)
			}
			if int64(len(data)) > maxSkillMDBytes {
				return nil, nil, validationErr("SKILL.md", ReasonTooLarge)
			}
			skillMD = data
		} else if _, err := io.Copy(io.Discard, tr); err != nil {
			if errors.Is(err, errTooLarge) {
				return nil, nil, validationErr("archive", ReasonTooLarge)
			}
			return nil, nil, validationErr("archive", ReasonNotGzip)
		}
		files = append(files, clean)
	}

	if skillMD == nil {
		return nil, nil, validationErr("SKILL.md", ReasonMissingSkillMD)
	}
	sort.Strings(files)
	return files, skillMD, nil
}

// Validate streams a gzip tarball through the archive-safety guards and parses
// SKILL.md. r is the spooled gzip copy; packName and expectedVersion come from
// the request. Returns a *ValidationError (=> HTTP 422) on any failure.
func Validate(r io.Reader, packName, expectedVersion string, limits Limits) (ValidateResult, error) {
	files, skillMD, verr := walkTarball(r, limits)
	if verr != nil {
		return ValidateResult{}, verr
	}
	manifest, warnings, ferrs := parseManifest(skillMD, packName, expectedVersion)
	if len(ferrs) > 0 {
		return ValidateResult{}, &ValidationError{Errors: ferrs}
	}
	return ValidateResult{Manifest: manifest, Files: files, Warnings: warnings}, nil
}
