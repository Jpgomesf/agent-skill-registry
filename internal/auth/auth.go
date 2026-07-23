// Package auth implements API-key parsing, hashing, scopes, owner-principal
// checks, and the bearer-token Authenticator. Ownership always resolves
// through OwnerID (the stable principal), never through the key.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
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
	ID     string // public id, e.g. "key_a1b2c3d4e5f60718" (key_ + 16 hex)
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

// HashSecret returns sha256(secret). sha256 (not bcrypt) is correct here: the
// secret is 256-bit high-entropy random, so there is nothing to brute-force.
func HashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// VerifyHash compares two hashes in constant time.
func VerifyHash(stored, computed []byte) bool {
	return subtle.ConstantTimeCompare(stored, computed) == 1
}

// GenerateKey mints a new key: it returns the one-time plaintext
// "skr_live_<id>_<secret>", the public id, and the stored sha256(secret) hash.
// The public id draws 8 random bytes (16 hex chars) so its 64-bit space keeps
// primary-key collisions negligible at any realistic key count — no
// collision-retry needed at the CreateKey call site.
func GenerateKey() (plaintext, id string, hash []byte, err error) {
	idBytes := make([]byte, 8)
	if _, err = rand.Read(idBytes); err != nil {
		return "", "", nil, err
	}
	secretBytes := make([]byte, 32)
	if _, err = rand.Read(secretBytes); err != nil {
		return "", "", nil, err
	}
	id = "key_" + hex.EncodeToString(idBytes)
	secret := hex.EncodeToString(secretBytes)
	plaintext = keyPrefix + id + "_" + secret
	return plaintext, id, HashSecret(secret), nil
}
