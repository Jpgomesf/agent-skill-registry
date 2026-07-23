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

func yankFixture(owner uuid.UUID) (*Service, *wVersions) {
	packID := uuid.New()
	packs := &wPacks{byName: map[string]store.Pack{"web-scraper": {ID: packID, Name: "web-scraper", OwnerID: owner}}}
	versions := &wVersions{byKey: map[string]store.Version{
		wvkey(packID, "1.2.0"): {
			ID: uuid.New(), PackID: packID, Version: "1.2.0", BlobDigest: "sha256:abc",
			Manifest:    []byte(`{"name":"web-scraper","description":"x"}`),
			Files:       []byte(`["SKILL.md"]`),
			PublishedAt: time.Unix(0, 0).UTC(), PublishedBy: "key_a1b2",
		},
	}}
	svc := NewService(Deps{Cfg: pubCfg(), Packs: packs, Versions: versions})
	return svc, versions
}

func TestYankSuccess(t *testing.T) {
	owner := uuid.New()
	svc, versions := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	view, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Reason: "security", Principal: p})
	if err != nil {
		t.Fatalf("Yank: %v", err)
	}
	if !view.Yanked || view.YankedReason != "security" {
		t.Fatalf("view = %+v", view)
	}
	if !versions.setYankCalled || !versions.setYankValue || versions.setYankReason == nil || *versions.setYankReason != "security" {
		t.Fatalf("SetYanked not called correctly: %+v", versions)
	}
}

func TestYankUnyankClearsReason(t *testing.T) {
	owner := uuid.New()
	svc, versions := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	view, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: false, Reason: "ignored", Principal: p})
	if err != nil {
		t.Fatalf("Yank: %v", err)
	}
	if view.Yanked || view.YankedReason != "" {
		t.Fatalf("unyank must clear: %+v", view)
	}
	if versions.setYankReason != nil {
		t.Fatalf("unyank reason must be nil, got %v", versions.setYankReason)
	}
}

func TestYankForbiddenNotOwner(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestYankForbiddenNoPublisher(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopeReader}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestYankAdminOverridesOwner(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopePublisher, auth.ScopeAdmin}}
	if _, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p}); err != nil {
		t.Fatalf("admin must yank any pack: %v", err)
	}
}

func TestYankPackNotFound(t *testing.T) {
	svc, _ := yankFixture(uuid.New())
	p := auth.Principal{Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "missing", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodePackNotFound {
		t.Fatalf("want pack_not_found, got %v", err)
	}
}

func TestYankVersionNotFound(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "9.9.9", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
}
