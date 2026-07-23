package skillpack

import (
	"archive/tar"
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
