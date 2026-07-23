package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSpoolAndHash(t *testing.T) {
	payload := []byte("hello gzip bytes")
	sum := sha256.Sum256(payload)
	wantDigest := "sha256:" + hex.EncodeToString(sum[:])

	f, digest, size, err := spoolAndHash(bytes.NewReader(payload), 1024)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	defer cleanupSpool(f)

	if digest != wantDigest {
		t.Errorf("digest = %s want %s", digest, wantDigest)
	}
	if size != int64(len(payload)) {
		t.Errorf("size = %d want %d", size, len(payload))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, payload) {
		t.Errorf("spooled bytes differ")
	}
}

func TestSpoolAndHashTooLarge(t *testing.T) {
	big := strings.NewReader(strings.Repeat("x", 2048))
	f, _, _, err := spoolAndHash(big, 1024)
	if f != nil {
		cleanupSpool(f)
	}
	if !errors.Is(err, errTooLarge) {
		t.Fatalf("expected errTooLarge, got %v", err)
	}
}
