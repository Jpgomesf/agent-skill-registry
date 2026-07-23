package skillpack

import (
	"bytes"
	"errors"
	"io"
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
