package skillpack

import (
	"archive/tar"
	"errors"
	"io"
	"path"
	"strings"
)

// errTooLarge trips once cumulative decompressed bytes exceed the cap.
var errTooLarge = errors.New("skillpack: uncompressed size exceeds limit")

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
