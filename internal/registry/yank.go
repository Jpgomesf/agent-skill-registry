package registry

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// YankRequest is the yank/unyank command (contracts §2.4).
type YankRequest struct {
	Name      string
	Version   string
	Yanked    bool
	Reason    string
	Principal auth.Principal
}

// Yank flips the yanked flag on an exact (pack, version). Authorization:
// publisher scope AND owner-or-admin. Yanking excludes the version from resolve
// and default listings but never deletes bytes; unyank clears the reason.
func (s *Service) Yank(ctx context.Context, req YankRequest) (VersionView, error) {
	ctx, span := otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry").Start(ctx, "registry.yank")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundPack(req.Name)
		}
		return VersionView{}, Internal(err)
	}
	if !req.Principal.Has(auth.ScopePublisher) {
		return VersionView{}, Forbidden("publisher scope required to yank")
	}
	if !req.Principal.OwnsOrAdmin(pack.OwnerID) {
		return VersionView{}, Forbidden("only the pack owner may yank this version")
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, req.Version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundVersion(req.Name, req.Version)
		}
		return VersionView{}, Internal(err)
	}
	var reason *string
	if req.Yanked && req.Reason != "" {
		r := req.Reason
		reason = &r
	}
	if err := s.versions.SetYanked(ctx, v.ID, req.Yanked, reason); err != nil {
		return VersionView{}, Internal(err)
	}
	v.Yanked = req.Yanked
	v.YankedReason = reason
	return s.view(req.Name, v), nil
}
