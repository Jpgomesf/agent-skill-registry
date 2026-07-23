package registry

import (
	"context"
	"errors"

	"github.com/Masterminds/semver/v3"
	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// errUnparseableConstraint marks a syntactically invalid constraint string so
// the caller maps it to CodeInvalidConstraint (400) rather than a 404.
var errUnparseableConstraint = errors.New("registry: unparseable constraint")

// pickLatest returns the highest non-prerelease candidate, or nil if none exists.
func pickLatest(candidates []store.Version) *store.Version {
	var best *store.Version
	var bestV *semver.Version
	for i := range candidates {
		if candidates[i].IsPrerelease {
			continue
		}
		v, err := semver.NewVersion(candidates[i].Version)
		if err != nil {
			continue
		}
		if bestV == nil || v.GreaterThan(bestV) {
			bestV = v
			best = &candidates[i]
		}
	}
	return best
}

// resolveConstraint returns the highest candidate satisfying constraint.
// "latest" selects the highest non-prerelease. Prerelease eligibility is
// delegated to Masterminds/semver's Constraint.Check (node-semver semantics:
// a prerelease matches only when the constraint carries a prerelease at the
// same major.minor.patch tuple). Returns (nil, errUnparseableConstraint) on a
// bad expression, or (nil, nil) when nothing matches.
func resolveConstraint(constraint string, candidates []store.Version) (*store.Version, error) {
	if constraint == "latest" {
		return pickLatest(candidates), nil
	}
	c, err := semver.NewConstraint(constraint)
	if err != nil {
		return nil, errUnparseableConstraint
	}
	var best *store.Version
	var bestV *semver.Version
	for i := range candidates {
		v, err := semver.NewVersion(candidates[i].Version)
		if err != nil {
			continue
		}
		if !c.Check(v) {
			continue
		}
		if bestV == nil || v.GreaterThan(bestV) {
			bestV = v
			best = &candidates[i]
		}
	}
	return best, nil
}

// ResolveRequest is the input to Resolve.
type ResolveRequest struct {
	Name       string
	Constraint string
}

// ResolveResult is the resolved coordinate returned to the client.
type ResolveResult struct {
	Constraint  string `json:"constraint"`
	Resolved    string `json:"resolved"`
	Digest      string `json:"digest"`
	DownloadURL string `json:"download_url"`
}

// tracer is the package tracer from the OTel global provider. It is a no-op
// until the provider is installed at boot (Day 09), after which spans record.
// Every domain method that opens a span references this single package-level var.
var tracer = otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry")

// Resolve maps a constraint to the highest satisfying, non-yanked version.
func (s *Service) Resolve(ctx context.Context, req ResolveRequest) (ResolveResult, error) {
	ctx, span := tracer.Start(ctx, "registry.Resolve")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncResolve("pack_not_found")
			return ResolveResult{}, NotFoundPack(req.Name)
		}
		return ResolveResult{}, Internal(err)
	}
	candidates, err := s.versions.ListForResolve(ctx, pack.ID)
	if err != nil {
		return ResolveResult{}, Internal(err)
	}
	best, err := resolveConstraint(req.Constraint, candidates)
	if err != nil {
		return ResolveResult{}, Invalid(req.Constraint)
	}
	if best == nil {
		s.mx().IncResolve("no_match")
		return ResolveResult{}, NoMatch(req.Name, req.Constraint)
	}
	s.mx().IncResolve("hit")
	return ResolveResult{
		Constraint:  req.Constraint,
		Resolved:    best.Version,
		Digest:      best.BlobDigest,
		DownloadURL: downloadURL(req.Name, best.Version),
	}, nil
}
