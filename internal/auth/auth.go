// Package auth implements API-key parsing, hashing, scopes, owner-principal
// checks, and the bearer-token Authenticator. Ownership always resolves
// through OwnerID (the stable principal), never through the key.
package auth

import "github.com/google/uuid"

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
