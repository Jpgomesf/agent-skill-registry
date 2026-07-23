package skillpack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLimitedReaderUnderCap(t *testing.T) {
	src := bytes.NewReader(bytes.Repeat([]byte("a"), 100))
	lr := &limitedReader{r: src, max: 100}
	n, err := io.Copy(io.Discard, lr)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if n != 100 {
		t.Fatalf("copied %d bytes, want 100", n)
	}
}

func TestLimitedReaderOverCap(t *testing.T) {
	src := bytes.NewReader(bytes.Repeat([]byte("a"), 101))
	lr := &limitedReader{r: src, max: 100}
	_, err := io.Copy(io.Discard, lr)
	if !errors.Is(err, errTooLarge) {
		t.Fatalf("err = %v, want errTooLarge", err)
	}
}

func TestSafePath(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantOK   bool
		wantPath string
	}{
		{"root file", "SKILL.md", true, "SKILL.md"},
		{"nested file", "scripts/scrape.py", true, "scripts/scrape.py"},
		{"dot-slash prefix", "./SKILL.md", true, "SKILL.md"},
		{"absolute", "/etc/passwd", false, ""},
		{"parent traversal", "../evil", false, ""},
		{"embedded traversal", "a/../../evil", false, ""},
		{"trailing traversal", "a/..", false, ""},
		{"empty", "", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := safePath(tt.in)
			if ok != tt.wantOK {
				t.Fatalf("safePath(%q) ok = %v, want %v", tt.in, ok, tt.wantOK)
			}
			if ok && got != tt.wantPath {
				t.Fatalf("safePath(%q) = %q, want %q", tt.in, got, tt.wantPath)
			}
		})
	}
}

func TestIsRegular(t *testing.T) {
	if !isRegular(tar.TypeReg) {
		t.Error("TypeReg should be regular")
	}
	if !isRegular(legacyRegularType) {
		t.Error("legacy regular typeflag (\\x00, formerly TypeRegA) should be regular")
	}
	for _, flag := range []byte{
		tar.TypeSymlink, tar.TypeLink, tar.TypeChar, tar.TypeBlock, tar.TypeFifo,
	} {
		if isRegular(flag) {
			t.Errorf("typeflag %q should not be regular", flag)
		}
	}
}

func TestFrontmatterBlock(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantOK  bool
		wantYML string
	}{
		{
			"well formed",
			"---\nname: web-scraper\ndescription: hi\n---\n# body\n",
			true,
			"name: web-scraper\ndescription: hi\n",
		},
		{
			"crlf line endings",
			"---\r\nname: x\r\n---\r\nbody\r\n",
			true,
			"name: x\n",
		},
		{"no opening delimiter", "name: x\n", false, ""},
		{"no closing delimiter", "---\nname: x\n", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := frontmatterBlock([]byte(tt.in))
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && string(got) != tt.wantYML {
				t.Fatalf("block = %q, want %q", got, tt.wantYML)
			}
		})
	}
}

func TestParseManifest(t *testing.T) {
	good := "---\nname: web-scraper\ndescription: Scrape stuff\nversion: 1.2.0\n---\nbody\n"

	tests := []struct {
		name          string
		doc           string
		pack          string
		expectVersion string
		wantReasons   []string // Reason of each FieldError, in order
		wantWarnings  []string
	}{
		{"happy", good, "web-scraper", "1.2.0", nil, nil},
		{"no delimiters", "name: x\n", "web-scraper", "", []string{ReasonBadFrontmatter}, nil},
		{"malformed yaml", "---\nname: [unclosed\n---\n", "web-scraper", "", []string{ReasonBadFrontmatter}, nil},
		{"name mismatch", good, "other", "1.2.0", []string{ReasonBadFrontmatter}, nil},
		{
			"empty description",
			"---\nname: web-scraper\ndescription: \"\"\n---\n",
			"web-scraper", "",
			[]string{ReasonBadFrontmatter}, nil,
		},
		{
			"version mismatch",
			good, "web-scraper", "9.9.9",
			[]string{ReasonBadFrontmatter}, nil,
		},
		{
			"invalid semver version",
			"---\nname: web-scraper\ndescription: ok\nversion: not-semver\n---\n",
			"web-scraper", "",
			[]string{ReasonBadFrontmatter}, nil,
		},
		{
			"too many keywords",
			"---\nname: web-scraper\ndescription: ok\nkeywords: " +
				"[a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s,t,u]\n---\n",
			"web-scraper", "",
			[]string{ReasonBadFrontmatter}, nil,
		},
		{
			"unknown key warns not fails",
			"---\nname: web-scraper\ndescription: ok\nauthor: joao\n---\n",
			"web-scraper", "",
			nil, []string{"unknown frontmatter key: author"},
		},
		{
			// 300 two-byte runes = 600 bytes but only 300 chars: valid under the
			// rune-counted 1–500 bound (would fail a byte-length check).
			"multibyte description within rune cap",
			"---\nname: web-scraper\ndescription: " + strings.Repeat("é", 300) + "\n---\n",
			"web-scraper", "",
			nil, nil,
		},
		{
			"description over 500 runes",
			"---\nname: web-scraper\ndescription: " + strings.Repeat("a", 501) + "\n---\n",
			"web-scraper", "",
			[]string{ReasonBadFrontmatter}, nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, warnings, errs := parseManifest([]byte(tt.doc), tt.pack, tt.expectVersion)
			gotReasons := make([]string, len(errs))
			for i, e := range errs {
				gotReasons[i] = e.Reason
			}
			if len(gotReasons) != len(tt.wantReasons) {
				t.Fatalf("reasons = %v, want %v", gotReasons, tt.wantReasons)
			}
			for i := range gotReasons {
				if gotReasons[i] != tt.wantReasons[i] {
					t.Fatalf("reasons = %v, want %v", gotReasons, tt.wantReasons)
				}
			}
			if len(warnings) != len(tt.wantWarnings) {
				t.Fatalf("warnings = %v, want %v", warnings, tt.wantWarnings)
			}
			for i := range warnings {
				if warnings[i] != tt.wantWarnings[i] {
					t.Fatalf("warnings = %v, want %v", warnings, tt.wantWarnings)
				}
			}
		})
	}
}

var testLimits = Limits{MaxUncompressedBytes: 1 << 20, MaxTarballFiles: 100}

type tarEntry struct {
	name     string
	typeflag byte
	content  string
	linkname string
}

// makeTarGz builds a gzip-compressed tar archive from the given entries.
func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		flag := e.typeflag
		if flag == 0 {
			flag = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: flag,
			Mode:     0o644,
			Size:     int64(len(e.content)),
			Linkname: e.linkname,
		}
		if flag == tar.TypeDir {
			hdr.Mode = 0o755
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write header %q: %v", e.name, err)
		}
		if len(e.content) > 0 {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatalf("write body %q: %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	return buf.Bytes()
}

func validSkillMD(name string) string {
	return "---\nname: " + name + "\ndescription: A valid pack\n---\n# " + name + "\n"
}

func firstReason(t *testing.T, err error) string {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err type = %T, want *ValidationError (%v)", err, err)
	}
	if len(ve.Errors) == 0 {
		t.Fatal("ValidationError has no field errors")
	}
	return ve.Errors[0].Reason
}

func TestWalkTarballRejections(t *testing.T) {
	tests := []struct {
		name       string
		body       []byte
		wantReason string
	}{
		{"not gzip", []byte("this is not gzip"), ReasonNotGzip},
		{
			"path traversal",
			makeTarGz(t, []tarEntry{{name: "../evil.sh", content: "x"}}),
			ReasonPathTraversal,
		},
		{
			"absolute path",
			makeTarGz(t, []tarEntry{{name: "/etc/passwd", content: "x"}}),
			ReasonPathTraversal,
		},
		{
			"symlink",
			makeTarGz(t, []tarEntry{
				{name: "SKILL.md", content: validSkillMD("web-scraper")},
				{name: "link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			}),
			ReasonSymlink,
		},
		{
			"missing SKILL.md",
			makeTarGz(t, []tarEntry{{name: "README.md", content: "hi"}}),
			ReasonMissingSkillMD,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, verr := walkTarball(bytes.NewReader(tt.body), testLimits)
			if verr == nil {
				t.Fatal("expected a validation error, got nil")
			}
			if got := firstReason(t, verr); got != tt.wantReason {
				t.Fatalf("reason = %q, want %q", got, tt.wantReason)
			}
		})
	}
}

func TestWalkTarballTooManyFiles(t *testing.T) {
	limits := Limits{MaxUncompressedBytes: 1 << 20, MaxTarballFiles: 2}
	body := makeTarGz(t, []tarEntry{
		{name: "SKILL.md", content: validSkillMD("web-scraper")},
		{name: "a.txt", content: "a"},
		{name: "b.txt", content: "b"},
	})
	_, _, verr := walkTarball(bytes.NewReader(body), limits)
	if verr == nil || verr.Errors[0].Reason != ReasonTooManyFiles {
		t.Fatalf("verr = %v, want too_many_files", verr)
	}
}

func TestWalkTarballTooLarge(t *testing.T) {
	limits := Limits{MaxUncompressedBytes: 64, MaxTarballFiles: 100}
	body := makeTarGz(t, []tarEntry{
		{name: "SKILL.md", content: validSkillMD("web-scraper")},
		{name: "big.txt", content: string(bytes.Repeat([]byte("x"), 4096))},
	})
	_, _, verr := walkTarball(bytes.NewReader(body), limits)
	if verr == nil || verr.Errors[0].Reason != ReasonTooLarge {
		t.Fatalf("verr = %v, want too_large", verr)
	}
}

func TestWalkTarballSkillMDReadCap(t *testing.T) {
	// A SKILL.md larger than the 1 MiB metadata cap but well under the
	// archive-wide MaxUncompressedBytes must be rejected by the read cap, not
	// silently truncated.
	limits := Limits{MaxUncompressedBytes: 16 << 20, MaxTarballFiles: 100}
	oversize := "---\nname: web-scraper\ndescription: ok\n---\n" +
		strings.Repeat("x", (2<<20)) // ~2 MiB body, highly compressible
	body := makeTarGz(t, []tarEntry{{name: "SKILL.md", content: oversize}})
	_, _, verr := walkTarball(bytes.NewReader(body), limits)
	if verr == nil || verr.Errors[0].Reason != ReasonTooLarge {
		t.Fatalf("verr = %v, want too_large from SKILL.md read cap", verr)
	}
	if verr.Errors[0].Field != "SKILL.md" {
		t.Fatalf("field = %q, want SKILL.md", verr.Errors[0].Field)
	}
}

func TestWalkTarballHappyFilesSorted(t *testing.T) {
	body := makeTarGz(t, []tarEntry{
		{name: "scripts/", typeflag: tar.TypeDir},
		{name: "scripts/scrape.py", content: "print(1)"},
		{name: "SKILL.md", content: validSkillMD("web-scraper")},
	})
	files, skillMD, verr := walkTarball(bytes.NewReader(body), testLimits)
	if verr != nil {
		t.Fatalf("unexpected verr: %v", verr)
	}
	want := []string{"SKILL.md", "scripts/scrape.py"}
	if len(files) != len(want) || files[0] != want[0] || files[1] != want[1] {
		t.Fatalf("files = %v, want %v", files, want)
	}
	if len(skillMD) == 0 {
		t.Fatal("skillMD content not captured")
	}
}

func TestValidateHappyPath(t *testing.T) {
	body := makeTarGz(t, []tarEntry{
		{name: "SKILL.md", content: "---\nname: web-scraper\ndescription: Scrape data\n" +
			"version: 1.2.0\nauthor: joao\n---\n# web-scraper\n"},
		{name: "scripts/scrape.py", content: "print(1)"},
	})
	res, err := Validate(bytes.NewReader(body), "web-scraper", "1.2.0", testLimits)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.Manifest.Name != "web-scraper" || res.Manifest.Description != "Scrape data" {
		t.Fatalf("manifest = %+v", res.Manifest)
	}
	wantFiles := []string{"SKILL.md", "scripts/scrape.py"}
	if len(res.Files) != 2 || res.Files[0] != wantFiles[0] || res.Files[1] != wantFiles[1] {
		t.Fatalf("files = %v, want %v", res.Files, wantFiles)
	}
	if len(res.Warnings) != 1 || res.Warnings[0] != "unknown frontmatter key: author" {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestValidateFrontmatterFailurePropagates(t *testing.T) {
	body := makeTarGz(t, []tarEntry{
		{name: "SKILL.md", content: validSkillMD("wrong-name")},
	})
	_, err := Validate(bytes.NewReader(body), "web-scraper", "", testLimits)
	if got := firstReason(t, err); got != ReasonBadFrontmatter {
		t.Fatalf("reason = %q, want bad_frontmatter", got)
	}
}

func TestValidateArchiveFailureSkipsManifest(t *testing.T) {
	_, err := Validate(bytes.NewReader([]byte("nope")), "web-scraper", "", testLimits)
	if got := firstReason(t, err); got != ReasonNotGzip {
		t.Fatalf("reason = %q, want not_gzip", got)
	}
}
