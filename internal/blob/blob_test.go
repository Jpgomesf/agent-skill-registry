package blob

import "testing"

// Compile-time assertion that *S3Store implements Store.
var _ Store = (*S3Store)(nil)

func TestKey(t *testing.T) {
	const hex64 = "9f2b1c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9"
	tests := []struct {
		name   string
		digest string
		want   string
	}{
		{
			"with sha256 prefix",
			"sha256:" + hex64,
			"skills/sha256/9f/" + hex64 + ".tar.gz",
		},
		{
			"without prefix",
			hex64,
			"skills/sha256/9f/" + hex64 + ".tar.gz",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Key(tt.digest); got != tt.want {
				t.Fatalf("Key(%q) = %q, want %q", tt.digest, got, tt.want)
			}
		})
	}
}

func TestChecksumSHA256(t *testing.T) {
	// sha256 of the empty string.
	const emptyHex = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	got, err := checksumSHA256("sha256:" + emptyHex)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	// base64(std) of the raw 32 empty-string digest bytes.
	const want = "47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	if got != want {
		t.Fatalf("checksumSHA256 = %q, want %q", got, want)
	}
}

func TestChecksumSHA256BadHex(t *testing.T) {
	if _, err := checksumSHA256("sha256:zzzz"); err == nil {
		t.Fatal("expected error for non-hex digest")
	}
}
