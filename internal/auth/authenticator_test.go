package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

type fakeKeyRepo struct {
	key     store.APIKey
	touched bool
	getErr  error
}

func (f *fakeKeyRepo) GetByID(_ context.Context, id string) (store.APIKey, error) {
	if f.getErr != nil {
		return store.APIKey{}, f.getErr
	}
	if id != f.key.ID {
		return store.APIKey{}, store.ErrNotFound
	}
	return f.key, nil
}

func (f *fakeKeyRepo) TouchLastUsed(_ context.Context, _ string, _ time.Time) error {
	f.touched = true
	return nil
}

func newAuthFixture(t *testing.T) (*Authenticator, string, uuid.UUID) {
	t.Helper()
	plaintext, id, hash, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := uuid.New()
	repo := &fakeKeyRepo{key: store.APIKey{
		ID: id, OwnerID: owner, KeyHash: hash,
		Name: "ci", Scopes: []string{"reader", "publisher"},
	}}
	return NewAuthenticator(repo), plaintext, owner
}

func TestAuthenticateSuccess(t *testing.T) {
	a, plaintext, owner := newAuthFixture(t)
	p, err := a.Authenticate(context.Background(), plaintext)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if p.OwnerID != owner {
		t.Fatalf("owner = %s, want %s", p.OwnerID, owner)
	}
	if !p.Has(ScopePublisher) {
		t.Fatal("expected publisher scope")
	}
	if !a.keys.(*fakeKeyRepo).touched {
		t.Fatal("TouchLastUsed should have been called")
	}
}

func TestAuthenticateErrors(t *testing.T) {
	a, plaintext, _ := newAuthFixture(t)

	if _, err := a.Authenticate(context.Background(), "garbage"); !errors.Is(err, ErrMalformedKey) {
		t.Fatalf("malformed: got %v", err)
	}

	// unknown id -> ErrUnknownKey
	unknown := "skr_live_key_ffff_" + plaintext[len(plaintext)-16:]
	if _, err := a.Authenticate(context.Background(), unknown); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown: got %v", err)
	}

	// wrong secret, right id -> ErrUnknownKey (constant-time miss)
	wrong := plaintext[:len(plaintext)-4] + "0000"
	if _, err := a.Authenticate(context.Background(), wrong); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("wrong secret: got %v", err)
	}
}

func TestAuthenticateRevoked(t *testing.T) {
	a, plaintext, _ := newAuthFixture(t)
	now := time.Now()
	a.keys.(*fakeKeyRepo).key.RevokedAt = &now
	if _, err := a.Authenticate(context.Background(), plaintext); !errors.Is(err, ErrRevokedKey) {
		t.Fatalf("revoked: got %v", err)
	}
}
