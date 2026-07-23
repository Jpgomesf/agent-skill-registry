package auth

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPrincipalHas(t *testing.T) {
	owner := uuid.New()
	tests := []struct {
		name   string
		scopes []Scope
		want   Scope
		ok     bool
	}{
		{"has reader", []Scope{ScopeReader}, ScopeReader, true},
		{"missing publisher", []Scope{ScopeReader}, ScopePublisher, false},
		{"admin does not implicitly grant reader", []Scope{ScopeAdmin}, ScopeReader, false},
		{"multiple", []Scope{ScopeReader, ScopePublisher}, ScopePublisher, true},
		{"empty", nil, ScopeReader, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Principal{OwnerID: owner, Scopes: tt.scopes}
			if got := p.Has(tt.want); got != tt.ok {
				t.Fatalf("Has(%s) = %v, want %v", tt.want, got, tt.ok)
			}
		})
	}
}

func TestPrincipalOwnsOrAdmin(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()
	tests := []struct {
		name      string
		principal Principal
		packOwner uuid.UUID
		want      bool
	}{
		{"same owner", Principal{OwnerID: owner, Scopes: []Scope{ScopePublisher}}, owner, true},
		{"different owner no admin", Principal{OwnerID: other, Scopes: []Scope{ScopePublisher}}, owner, false},
		{"different owner but admin", Principal{OwnerID: other, Scopes: []Scope{ScopeAdmin}}, owner, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.principal.OwnsOrAdmin(tt.packOwner); got != tt.want {
				t.Fatalf("OwnsOrAdmin = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseKey(t *testing.T) {
	tests := []struct {
		name    string
		bearer  string
		wantID  string
		wantSec string
		wantErr error
	}{
		{"valid", "skr_live_key_a1b2_deadbeefcafe", "key_a1b2", "deadbeefcafe", nil},
		{"missing prefix", "key_a1b2_deadbeef", "", "", ErrMalformedKey},
		{"wrong prefix", "skr_test_key_a1b2_secret", "", "", ErrMalformedKey},
		{"no secret", "skr_live_key_a1b2_", "", "", ErrMalformedKey},
		{"not a key id", "skr_live_tok_a1b2_secret", "", "", ErrMalformedKey},
		{"empty", "", "", "", ErrMalformedKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseKey(tt.bearer)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				if got.ID != tt.wantID || got.Secret != tt.wantSec {
					t.Fatalf("got %+v, want id=%s secret=%s", got, tt.wantID, tt.wantSec)
				}
			}
		})
	}
}

func TestHashAndVerify(t *testing.T) {
	h1 := HashSecret("deadbeefcafe")
	h2 := HashSecret("deadbeefcafe")
	if len(h1) != 32 {
		t.Fatalf("hash length = %d, want 32", len(h1))
	}
	if !VerifyHash(h1, h2) {
		t.Fatal("identical secrets must verify")
	}
	if VerifyHash(h1, HashSecret("other")) {
		t.Fatal("different secrets must not verify")
	}
	if VerifyHash([]byte("short"), h1) {
		t.Fatal("length-mismatched inputs must not verify")
	}
}

func TestGenerateKey(t *testing.T) {
	plaintext, id, hash, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if len(hash) != 32 {
		t.Fatalf("hash length = %d, want 32", len(hash))
	}
	parsed, err := ParseKey(plaintext)
	if err != nil {
		t.Fatalf("generated key must parse: %v", err)
	}
	if parsed.ID != id {
		t.Fatalf("parsed id %s != returned id %s", parsed.ID, id)
	}
	if !VerifyHash(hash, HashSecret(parsed.Secret)) {
		t.Fatal("returned hash must match the plaintext secret")
	}
	// uniqueness sanity
	p2, _, _, _ := GenerateKey()
	if p2 == plaintext {
		t.Fatal("two generated keys collided")
	}
}
