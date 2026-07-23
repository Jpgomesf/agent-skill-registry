package registry

import (
	"context"
	"errors"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// CreateKeyRequest mints a new API key for an owner (creating the owner if new).
type CreateKeyRequest struct {
	OwnerName string
	Name      string
	Scopes    []auth.Scope
}

// CreateKeyResult carries the one-time plaintext key (never persisted).
type CreateKeyResult struct {
	Plaintext string
	KeyID     string
	Scopes    []auth.Scope
}

// CreateKey resolves-or-creates the owner, mints a key, and persists only its hash.
func (s *Service) CreateKey(ctx context.Context, req CreateKeyRequest) (CreateKeyResult, error) {
	owner, err := s.owners.GetByName(ctx, req.OwnerName)
	if errors.Is(err, store.ErrNotFound) {
		owner, err = s.owners.Create(ctx, req.OwnerName)
		if errors.Is(err, store.ErrConflict) {
			// A concurrent CreateKey created this new owner first (UNIQUE(name));
			// the winner's row is now committed+visible, so re-read it — never a 500.
			owner, err = s.owners.GetByName(ctx, req.OwnerName)
		}
	}
	if err != nil {
		return CreateKeyResult{}, Internal(err)
	}
	plaintext, id, hash, err := auth.GenerateKey()
	if err != nil {
		return CreateKeyResult{}, Internal(err)
	}
	scopes := make([]string, len(req.Scopes))
	for i, sc := range req.Scopes {
		scopes[i] = string(sc)
	}
	if err := s.keys.Create(ctx, store.APIKey{
		ID:      id,
		OwnerID: owner.ID,
		KeyHash: hash,
		Name:    req.Name,
		Scopes:  scopes,
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			// Astronomically rare 64-bit key-id primary-key collision: surface a
			// clean 409-mapping conflict rather than a 500.
			return CreateKeyResult{}, Conflict(req.OwnerName, id)
		}
		return CreateKeyResult{}, Internal(err)
	}
	return CreateKeyResult{Plaintext: plaintext, KeyID: id, Scopes: req.Scopes}, nil
}
