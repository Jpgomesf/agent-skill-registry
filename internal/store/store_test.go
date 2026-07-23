package store

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapErrTranslatesUniqueViolation(t *testing.T) {
	got := mapErr(&pgconn.PgError{Code: "23505"})
	if !errors.Is(got, ErrConflict) {
		t.Fatalf("mapErr(23505) = %v, want ErrConflict", got)
	}
}

func TestMapErrPassesOthersThrough(t *testing.T) {
	if got := mapErr(nil); got != nil {
		t.Fatalf("mapErr(nil) = %v, want nil", got)
	}
	boom := errors.New("boom")
	if got := mapErr(boom); !errors.Is(got, boom) {
		t.Fatalf("mapErr(boom) = %v, want boom", got)
	}
	// 23503 is a foreign-key violation, not a unique violation.
	if errors.Is(mapErr(&pgconn.PgError{Code: "23503"}), ErrConflict) {
		t.Fatal("mapErr must not translate non-23505 codes to ErrConflict")
	}
}

func TestSentinelsAreDistinct(t *testing.T) {
	if errors.Is(ErrNotFound, ErrConflict) {
		t.Fatal("ErrNotFound and ErrConflict must be distinct sentinels")
	}
}
