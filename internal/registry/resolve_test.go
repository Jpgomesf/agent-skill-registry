package registry

import (
	"context"
	"errors"
	"testing"

	"github.com/Masterminds/semver/v3"
	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func mkVersions(specs ...string) []store.Version {
	out := make([]store.Version, 0, len(specs))
	for _, s := range specs {
		v := semver.MustParse(s)
		out = append(out, store.Version{
			Version:      v.String(),
			IsPrerelease: v.Prerelease() != "",
			BlobDigest:   "sha256:" + s,
		})
	}
	return out
}

func TestResolveConstraint(t *testing.T) {
	all := mkVersions("0.9.0", "1.0.0", "1.1.0", "1.2.0", "1.2.1", "1.3.0-rc.1", "2.0.0")
	onlyPre := mkVersions("1.0.0-alpha.1", "1.0.0-alpha.2")

	tests := []struct {
		name       string
		constraint string
		versions   []store.Version
		want       string // "" => expect no match
		wantErr    bool   // true => unparseable constraint
	}{
		{"exact", "1.2.0", all, "1.2.0", false},
		{"caret major", "^1.0.0", all, "1.2.1", false},
		{"caret minor", "^1.2.0", all, "1.2.1", false},
		{"tilde", "~1.2.0", all, "1.2.1", false},
		{"range", ">=1.2.0 <2.0.0", all, "1.2.1", false},
		{"x-range minor", "1.x", all, "1.2.1", false},
		{"x-range patch", "1.2.x", all, "1.2.1", false},
		{"wildcard excludes prerelease", "*", all, "2.0.0", false},
		{"caret excludes prerelease", "^1.3.0", all, "", false},
		{"prerelease constraint includes prerelease", "^1.3.0-0", all, "1.3.0-rc.1", false},
		{"prerelease range includes prerelease", ">=1.3.0-0 <1.4.0", all, "1.3.0-rc.1", false},
		{"latest picks highest stable", "latest", all, "2.0.0", false},
		{"caret two", "^2.0.0", all, "2.0.0", false},
		{"no match above range", "^3.0.0", all, "", false},
		{"unparseable", "not-a-range", all, "", true},
		{"latest only prereleases", "latest", onlyPre, "", false},
		{"exact prerelease", "1.0.0-alpha.1", onlyPre, "1.0.0-alpha.1", false},
		{"empty pack", "^1.0.0", nil, "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveConstraint(tt.constraint, tt.versions)
			if tt.wantErr {
				if !errors.Is(err, errUnparseableConstraint) {
					t.Fatalf("want errUnparseableConstraint, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.want == "" {
				if got != nil {
					t.Fatalf("want no match, got %s", got.Version)
				}
				return
			}
			if got == nil {
				t.Fatalf("want %s, got no match", tt.want)
			}
			if got.Version != tt.want {
				t.Fatalf("want %s, got %s", tt.want, got.Version)
			}
		})
	}
}

func newResolveService(pack store.Pack, versions []store.Version) *Service {
	return &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{pack.ID: versions}},
	}
}

func TestResolve(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	vs := mkVersions("1.0.0", "1.1.0", "1.2.0")

	t.Run("hit", func(t *testing.T) {
		s := newResolveService(pack, vs)
		got, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "^1.0.0"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Resolved != "1.2.0" || got.Digest != "sha256:1.2.0" {
			t.Fatalf("resolved/digest = %s / %s", got.Resolved, got.Digest)
		}
		if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
			t.Fatalf("download_url = %s", got.DownloadURL)
		}
		if got.Constraint != "^1.0.0" {
			t.Fatalf("constraint = %s", got.Constraint)
		}
	})

	t.Run("no match", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "^3.0.0"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodeNoMatchingVersion {
			t.Fatalf("want no_matching_version, got %v", err)
		}
	})

	t.Run("invalid constraint", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "nope"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodeInvalidConstraint {
			t.Fatalf("want invalid_constraint, got %v", err)
		}
	})

	t.Run("pack not found", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "ghost", Constraint: "^1.0.0"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodePackNotFound {
			t.Fatalf("want pack_not_found, got %v", err)
		}
	})
}
