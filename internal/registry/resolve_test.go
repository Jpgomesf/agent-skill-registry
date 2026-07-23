package registry

import (
	"errors"
	"testing"

	"github.com/Masterminds/semver/v3"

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
