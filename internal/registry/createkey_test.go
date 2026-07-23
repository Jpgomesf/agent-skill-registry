package registry

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// ---- wOwners: registry.OwnerRepo (Create, GetByID, GetByName) ----
type wOwners struct{ owners map[string]store.Owner }

func (f *wOwners) GetByName(_ context.Context, name string) (store.Owner, error) {
	o, ok := f.owners[name]
	if !ok {
		return store.Owner{}, store.ErrNotFound
	}
	return o, nil
}
func (f *wOwners) GetByID(_ context.Context, id uuid.UUID) (store.Owner, error) {
	for _, o := range f.owners {
		if o.ID == id {
			return o, nil
		}
	}
	return store.Owner{}, store.ErrNotFound
}
func (f *wOwners) Create(_ context.Context, name string) (store.Owner, error) {
	o := store.Owner{ID: uuid.New(), Name: name}
	if f.owners == nil {
		f.owners = map[string]store.Owner{}
	}
	f.owners[name] = o
	return o, nil
}

// ---- wKeys: registry.APIKeyRepo (Create, GetByID, TouchLastUsed, Revoke) ----
type wKeys struct{ created map[string]store.APIKey }

func (f *wKeys) Create(_ context.Context, k store.APIKey) error {
	if f.created == nil {
		f.created = map[string]store.APIKey{}
	}
	f.created[k.ID] = k
	return nil
}
func (f *wKeys) GetByID(_ context.Context, id string) (store.APIKey, error) {
	k, ok := f.created[id]
	if !ok {
		return store.APIKey{}, store.ErrNotFound
	}
	return k, nil
}
func (f *wKeys) TouchLastUsed(context.Context, string, time.Time) error { return nil }
func (f *wKeys) Revoke(context.Context, string, time.Time) error        { return nil }

func TestCreateKeyNewOwner(t *testing.T) {
	owners := &wOwners{owners: map[string]store.Owner{}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	res, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopePublisher},
	})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	parsed, err := auth.ParseKey(res.Plaintext)
	if err != nil {
		t.Fatalf("plaintext must parse: %v", err)
	}
	if res.KeyID != parsed.ID {
		t.Fatalf("KeyID = %s want %s", res.KeyID, parsed.ID)
	}
	stored, ok := keys.created[parsed.ID]
	if !ok {
		t.Fatal("key not persisted")
	}
	if !auth.VerifyHash(stored.KeyHash, auth.HashSecret(parsed.Secret)) {
		t.Fatal("stored hash must match plaintext")
	}
	if stored.OwnerID != owners.owners["acme"].ID {
		t.Fatal("key must bind to the (auto-created) owner")
	}
	if len(stored.Scopes) != 1 || stored.Scopes[0] != "publisher" {
		t.Fatalf("scopes = %v", stored.Scopes)
	}
}

func TestCreateKeyExistingOwner(t *testing.T) {
	existing := store.Owner{ID: uuid.New(), Name: "acme"}
	owners := &wOwners{owners: map[string]store.Owner{"acme": existing}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	res, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopeReader},
	})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	parsed, _ := auth.ParseKey(res.Plaintext)
	if keys.created[parsed.ID].OwnerID != existing.ID {
		t.Fatalf("key must bind to existing owner %s", existing.ID)
	}
	if len(owners.owners) != 1 {
		t.Fatalf("must not create a second owner, have %d", len(owners.owners))
	}
}
