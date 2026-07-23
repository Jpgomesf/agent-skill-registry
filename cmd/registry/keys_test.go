package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

type fakeKeyCreator struct {
	req registry.CreateKeyRequest
	res registry.CreateKeyResult
}

func (f *fakeKeyCreator) CreateKey(_ context.Context, req registry.CreateKeyRequest) (registry.CreateKeyResult, error) {
	f.req = req
	return f.res, nil
}

func TestRunKeysCreate(t *testing.T) {
	fake := &fakeKeyCreator{res: registry.CreateKeyResult{
		Plaintext: "skr_live_key_a1b2_secret", KeyID: "key_a1b2",
	}}
	var out bytes.Buffer
	err := runKeysCreate(context.Background(), fake, []string{"--owner", "acme", "--scopes", "reader,publisher"}, &out)
	if err != nil {
		t.Fatalf("runKeysCreate: %v", err)
	}
	if fake.req.OwnerName != "acme" {
		t.Fatalf("owner = %s", fake.req.OwnerName)
	}
	if len(fake.req.Scopes) != 2 || fake.req.Scopes[0] != auth.ScopeReader || fake.req.Scopes[1] != auth.ScopePublisher {
		t.Fatalf("scopes = %v", fake.req.Scopes)
	}
	if !strings.Contains(out.String(), "skr_live_key_a1b2_secret") {
		t.Fatal("plaintext key must be printed once")
	}
}

func TestRunKeysCreateRequiresOwner(t *testing.T) {
	if err := runKeysCreate(context.Background(), &fakeKeyCreator{}, nil, &bytes.Buffer{}); err == nil {
		t.Fatal("missing --owner must error")
	}
}
