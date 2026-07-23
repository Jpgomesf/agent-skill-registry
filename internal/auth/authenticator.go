package auth

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// KeyStore is auth's own narrow, consumer-defined seam over the api-key
// repository: exactly the two methods authentication needs. Implemented by
// internal/store (*store.APIKeyRepo). Declaring it here (not depending on
// internal/registry) is why auth precedes every registry consumer cleanly.
type KeyStore interface {
	GetByID(ctx context.Context, id string) (store.APIKey, error)
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
}

// Authenticator resolves a bearer token to a Principal.
type Authenticator struct {
	keys KeyStore
}

// NewAuthenticator returns an Authenticator backed by the given KeyStore.
func NewAuthenticator(keys KeyStore) *Authenticator {
	return &Authenticator{keys: keys}
}

// Authenticate parses the bearer token, looks up the key, verifies the secret
// in constant time, rejects revoked keys, and returns the owner Principal.
// It opens an "auth.verify" child span via the OTel global tracer (a no-op
// until a TracerProvider is installed at boot). TouchLastUsed is best-effort
// and never fails the request. The Authorization header value is never logged.
func (a *Authenticator) Authenticate(ctx context.Context, bearer string) (Principal, error) {
	ctx, span := otel.Tracer("auth").Start(ctx, "auth.verify")
	defer span.End()

	parsed, err := ParseKey(bearer)
	if err != nil {
		return Principal{}, err
	}
	key, err := a.keys.GetByID(ctx, parsed.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Principal{}, ErrUnknownKey
		}
		return Principal{}, err
	}
	if key.RevokedAt != nil {
		return Principal{}, ErrRevokedKey
	}
	if !VerifyHash(key.KeyHash, HashSecret(parsed.Secret)) {
		return Principal{}, ErrUnknownKey
	}
	scopes := make([]Scope, len(key.Scopes))
	for i, s := range key.Scopes {
		scopes[i] = Scope(s)
	}
	_ = a.keys.TouchLastUsed(ctx, key.ID, time.Now())
	return Principal{KeyID: key.ID, OwnerID: key.OwnerID, Scopes: scopes}, nil
}
