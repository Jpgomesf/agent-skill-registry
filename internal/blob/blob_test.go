package blob

import "testing"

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
