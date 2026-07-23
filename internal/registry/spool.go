package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// errTooLarge signals the compressed upload exceeded MaxUploadBytes.
var errTooLarge = errors.New("registry: upload too large")

// cleanupSpool closes and removes a spool temp file. Safe on nil.
func cleanupSpool(f *os.File) {
	if f == nil {
		return
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
}

// spoolAndHash streams r (bounded to maxBytes) into a temp file while computing
// the sha256 digest. Returns the seekable spool, "sha256:<hex>" digest and the
// exact byte count. Callers must cleanupSpool the returned file.
func spoolAndHash(r io.Reader, maxBytes int64) (*os.File, string, int64, error) {
	f, err := os.CreateTemp("", "asr-upload-*.gz")
	if err != nil {
		return nil, "", 0, err
	}
	h := sha256.New()
	limited := io.LimitReader(r, maxBytes+1)
	n, err := io.Copy(io.MultiWriter(f, h), limited)
	if err != nil {
		cleanupSpool(f)
		return nil, "", 0, err
	}
	if n > maxBytes {
		cleanupSpool(f)
		return nil, "", 0, errTooLarge
	}
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	return f, digest, n, nil
}
