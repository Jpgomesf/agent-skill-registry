package store

import (
	"encoding/base64"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// PageParams is the keyset-pagination cursor input.
type PageParams struct {
	Limit  int    // clamped: default 50, max 100
	Cursor string // opaque base64 of (sort_key, id); "" == first page
}

const (
	defaultLimit = 50
	maxLimit     = 100
)

// clampLimit normalizes a caller-supplied limit into [1, maxLimit], defaulting
// non-positive values to defaultLimit.
func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultLimit
	case n > maxLimit:
		return maxLimit
	default:
		return n
	}
}

// EncodeCursor packs a keyset position (a stringified ordering key plus its
// tiebreak id) into an opaque base64 token handed back to clients as
// next_cursor. Callers format the ordering column (e.g. a timestamp) with
// time.RFC3339Nano before encoding.
func EncodeCursor(sortKey string, id uuid.UUID) string {
	raw := sortKey + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor reverses EncodeCursor. A malformed token returns an error so the
// API layer can map it to invalid_constraint / 400 rather than 500.
func DecodeCursor(cursor string) (string, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", uuid.Nil, err
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return "", uuid.Nil, errors.New("store: malformed cursor")
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return "", uuid.Nil, err
	}
	return parts[0], id, nil
}
