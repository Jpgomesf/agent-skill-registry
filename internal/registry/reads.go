package registry

import (
	"context"
	"errors"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// GetVersion returns the metadata view for an exact (name, version).
func (s *Service) GetVersion(ctx context.Context, name, version string) (VersionView, error) {
	ctx, span := tracer.Start(ctx, "registry.GetVersion")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundPack(name)
		}
		return VersionView{}, Internal(err)
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundVersion(name, version)
		}
		return VersionView{}, Internal(err)
	}
	return s.view(name, v), nil
}
