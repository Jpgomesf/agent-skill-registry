// Package auth implements API-key parsing, hashing, scopes, owner-principal
// checks, and the bearer-token Authenticator. Ownership always resolves
// through OwnerID (the stable principal), never through the key.
package auth

import (
	"errors"
	"strings"

	"github.com/google/uuid"
)

// Scope is a bounded authorization scope carried by an API key.
type Scope string

// Scope constants enumerate the authorization scopes an API key may carry.
const (
	ScopeReader    Scope = "reader"
	ScopePublisher Scope = "publisher"
	ScopeAdmin     Scope = "admin"
)

// Principal is the authenticated caller.
type Principal struct {
	KeyID   string
	OwnerID uuid.UUID
	Scopes  []Scope
}

// Has reports whether the principal carries scope s (literal membership; admin
// is NOT an implicit superset — admin keys are minted with all scopes).
func (p Principal) Has(s Scope) bool {
	for _, have := range p.Scopes {
		if have == s {
			return true
		}
	}
	return false
}

// OwnsOrAdmin reports whether the principal owns the pack or holds admin.
func (p Principal) OwnsOrAdmin(packOwnerID uuid.UUID) bool {
	return p.OwnerID == packOwnerID || p.Has(ScopeAdmin)
}

// Sentinel errors distinguish the ways a bearer token can fail to authenticate.
var (
	ErrMalformedKey = errors.New("auth: malformed key")
	ErrRevokedKey   = errors.New("auth: key revoked")
	ErrUnknownKey   = errors.New("auth: unknown key")
)

// ParsedKey is the split form of "skr_live_<publicid>_<secret>", where the
// public id is itself "key_<rand>". The secret is opaque and underscore-free.
type ParsedKey struct {
	ID     string // public id, e.g. "key_a1b2"
	Secret string
}

const keyPrefix = "skr_live_"

// ParseKey splits a bearer token into its public id and secret.
// Returns ErrMalformedKey on any shape violation.
func ParseKey(bearer string) (ParsedKey, error) {
	rest, ok := strings.CutPrefix(bearer, keyPrefix)
	if !ok {
		return ParsedKey{}, ErrMalformedKey
	}
	// rest == "key_<rand>_<secret>"; keep the secret intact via SplitN(_, 3).
	parts := strings.SplitN(rest, "_", 3)
	if len(parts) != 3 || parts[0] != "key" || parts[1] == "" || parts[2] == "" {
		return ParsedKey{}, ErrMalformedKey
	}
	return ParsedKey{ID: parts[0] + "_" + parts[1], Secret: parts[2]}, nil
}
