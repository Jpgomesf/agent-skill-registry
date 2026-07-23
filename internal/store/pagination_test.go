package store

import (
	"testing"

	"github.com/google/uuid"
)

func TestClampLimit(t *testing.T) {
	tests := []struct {
		name string
		in   int
		want int
	}{
		{"zero -> default", 0, 50},
		{"negative -> default", -3, 50},
		{"in range", 25, 25},
		{"at max", 100, 100},
		{"over max -> clamp", 500, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clampLimit(tt.in); got != tt.want {
				t.Fatalf("clampLimit(%d) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	sortKey := "2026-07-21T14:02:11.123456789Z"
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")

	tok := EncodeCursor(sortKey, id)
	if tok == "" {
		t.Fatal("EncodeCursor returned empty token")
	}

	gotKey, gotID, err := DecodeCursor(tok)
	if err != nil {
		t.Fatalf("DecodeCursor: %v", err)
	}
	if gotKey != sortKey {
		t.Fatalf("sortKey round-trip = %q, want %q", gotKey, sortKey)
	}
	if gotID != id {
		t.Fatalf("id round-trip = %v, want %v", gotID, id)
	}
}

func TestDecodeCursorRejectsGarbage(t *testing.T) {
	// "aGVsbG8" decodes to "hello" (no '|' separator); the others are not base64
	// or are empty.
	for _, bad := range []string{"!!!not-base64!!!", "aGVsbG8", ""} {
		if _, _, err := DecodeCursor(bad); err == nil {
			t.Fatalf("DecodeCursor(%q) = nil error, want error", bad)
		}
	}
}
