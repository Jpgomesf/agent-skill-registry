package skillpack

import (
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
