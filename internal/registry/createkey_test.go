package registry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// ---- wOwners: registry.OwnerRepo (Create, GetByID, GetByName) ----
type wOwners struct {
	owners    map[string]store.Owner
	createErr error  // e.g. store.ErrConflict to simulate a lost owner-create race
	onCreate  func() // hook: mutate owners between Create failing and the re-read
}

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
	if f.createErr != nil {
		if f.onCreate != nil {
			f.onCreate()
		}
		return store.Owner{}, f.createErr
	}
	o := store.Owner{ID: uuid.New(), Name: name}
	if f.owners == nil {
		f.owners = map[string]store.Owner{}
	}
	f.owners[name] = o
	return o, nil
}

// ---- wKeys: registry.APIKeyRepo (Create, GetByID, TouchLastUsed, Revoke) ----
type wKeys struct {
	created   map[string]store.APIKey
	createErr error // store.ErrConflict to simulate a key-id primary-key collision
}

func (f *wKeys) Create(_ context.Context, k store.APIKey) error {
	if f.createErr != nil {
		return f.createErr
	}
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

// TestCreateKeyOwnerCreateRaceReReads simulates two concurrent CreateKey calls
// for the same NEW owner: the loser's owner Create trips UNIQUE(name) →
// store.ErrConflict. It must re-read the winner's committed owner and proceed —
// never a 500.
func TestCreateKeyOwnerCreateRaceReReads(t *testing.T) {
	winner := store.Owner{ID: uuid.New(), Name: "acme"}
	owners := &wOwners{owners: map[string]store.Owner{}, createErr: store.ErrConflict}
	owners.onCreate = func() { owners.owners["acme"] = winner }
	keys := &wKeys{created: map[string]store.APIKey{}}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	res, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopePublisher},
	})
	if err != nil {
		t.Fatalf("owner-create race must not error: %v", err)
	}
	parsed, _ := auth.ParseKey(res.Plaintext)
	if keys.created[parsed.ID].OwnerID != winner.ID {
		t.Fatalf("key must bind to the race winner's owner %s, got %s", winner.ID, keys.created[parsed.ID].OwnerID)
	}
}

// TestCreateKeyIDConflictMapsTo409 asserts a key-id primary-key collision on
// insert surfaces as a domain version_conflict (409-mapping), not internal (500).
func TestCreateKeyIDConflictMapsTo409(t *testing.T) {
	owners := &wOwners{owners: map[string]store.Owner{"acme": {ID: uuid.New(), Name: "acme"}}}
	keys := &wKeys{created: map[string]store.APIKey{}, createErr: store.ErrConflict}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	_, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopeReader},
	})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionConflict {
		t.Fatalf("key-id collision must map to a version_conflict (409), got %v", err)
	}
}
