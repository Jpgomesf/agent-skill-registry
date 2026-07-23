package registry

import (
	"context"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func bootstrapDeps() (*wOwners, *wKeys, wTx) {
	owners := &wOwners{owners: map[string]store.Owner{}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	tx := wTx{repos: TxRepos{Owners: owners, Keys: keys}}
	return owners, keys, tx
}

func TestBootstrapSeedsAdmin(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	plaintext, _, _, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	parsed, _ := auth.ParseKey(plaintext)
	seeded, ok := keys.created[parsed.ID]
	if !ok {
		t.Fatal("admin key not seeded")
	}
	if !auth.VerifyHash(seeded.KeyHash, auth.HashSecret(parsed.Secret)) {
		t.Fatal("seeded hash mismatch")
	}
	want := map[string]bool{"reader": true, "publisher": true, "admin": true}
	for _, s := range seeded.Scopes {
		delete(want, s)
	}
	if len(want) != 0 {
		t.Fatalf("admin must hold all scopes, missing %v", want)
	}
}

func TestBootstrapIdempotent(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	plaintext, _, _, _ := auth.GenerateKey()
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatalf("second Bootstrap must be a no-op: %v", err)
	}
	if len(keys.created) != 1 {
		t.Fatalf("expected exactly one key, got %d", len(keys.created))
	}
}

func TestBootstrapEmptyIsNoop(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	if err := Bootstrap(context.Background(), owners, keys, tx, ""); err != nil {
		t.Fatalf("empty bootstrap must succeed: %v", err)
	}
	if len(keys.created) != 0 {
		t.Fatal("empty bootstrap must create nothing")
	}
}

func TestBootstrapRejectsMalformed(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	if err := Bootstrap(context.Background(), owners, keys, tx, "not-a-key"); err == nil {
		t.Fatal("malformed bootstrap key must error")
	}
}
