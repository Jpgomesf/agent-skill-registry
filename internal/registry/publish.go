package registry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/Masterminds/semver/v3"
	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// PublishRequest is the publish command (contracts §2.4). Body is the gzip
// stream (already MaxBytesReader-wrapped by the HTTP handler).
type PublishRequest struct {
	Name      string
	Version   string
	Principal auth.Principal
	ClientSHA string
	Body      io.Reader
}

// PublishResult reports the persisted view and whether a new version was
// created (201) versus an idempotent replay (200).
type PublishResult struct {
	Version VersionView
	Created bool
}

// publishResultLabel classifies an error into the registry_publish_total
// result label (success|conflict|invalid|error).
func publishResultLabel(err error) string {
	if err == nil {
		return "success"
	}
	var de *Error
	if errors.As(err, &de) {
		switch de.Code {
		case CodeVersionConflict:
			return "conflict"
		case CodeValidationFailed, CodeInvalidConstraint, CodePayloadTooLarge:
			return "invalid"
		}
	}
	return "error"
}

// Publish validates scope+version, spools+hashes the upload under the
// compressed cap, runs the skillpack safety/frontmatter gate, then persists
// (immutability + dedup + transactional insert) in persist.
func (s *Service) Publish(ctx context.Context, req PublishRequest) (res PublishResult, err error) {
	ctx, span := otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry").Start(ctx, "registry.publish")
	defer span.End()
	start := time.Now()
	defer func() { s.metrics.ObservePublish(publishResultLabel(err), time.Since(start)) }()

	if !req.Principal.Has(auth.ScopePublisher) {
		return PublishResult{}, Forbidden("publisher scope required")
	}
	sv, err := semver.NewVersion(req.Version)
	if err != nil {
		return PublishResult{}, Invalid(req.Version)
	}
	canonical := sv.String()

	spool, digest, size, err := spoolAndHash(req.Body, s.cfg.MaxUploadBytes)
	if errors.Is(err, errTooLarge) {
		return PublishResult{}, &Error{Code: CodePayloadTooLarge, Detail: "compressed upload exceeds the maximum allowed size"}
	}
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	defer cleanupSpool(spool)

	if req.ClientSHA != "" && req.ClientSHA != digest {
		return PublishResult{}, Validation([]skillpack.FieldError{{
			Field:  "X-Content-SHA256",
			Reason: "client digest does not match the uploaded content",
		}})
	}

	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return PublishResult{}, Internal(err)
	}
	vr, verr := skillpack.Validate(spool, req.Name, req.Version, skillpack.Limits{
		MaxUncompressedBytes: s.cfg.MaxUncompressedBytes,
		MaxTarballFiles:      s.cfg.MaxTarballFiles,
	})
	var ve *skillpack.ValidationError
	if errors.As(verr, &ve) {
		for _, fe := range ve.Errors {
			s.metrics.IncValidationFailure(fe.Reason)
		}
		return PublishResult{}, Validation(ve.Errors)
	}
	if verr != nil {
		return PublishResult{}, Internal(verr)
	}

	return s.persist(ctx, req, sv, canonical, digest, size, spool, vr)
}

// claimPack resolves the pack, creating it on first publish. A lost first-publish
// race (UNIQUE(name) → ErrConflict) is repaired by re-reading, then the caller's
// ownership is (re)checked — never a 500.
func (s *Service) claimPack(ctx context.Context, name string, p auth.Principal) (store.Pack, error) {
	pack, err := s.packs.GetByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		pack, err = s.packs.Create(ctx, name, "", p.OwnerID)
		if errors.Is(err, store.ErrConflict) {
			pack, err = s.packs.GetByName(ctx, name)
		}
	}
	if err != nil {
		return store.Pack{}, Internal(err)
	}
	if !p.OwnsOrAdmin(pack.OwnerID) {
		return store.Pack{}, Forbidden("you do not own pack " + name)
	}
	return pack, nil
}

func (s *Service) persist(ctx context.Context, req PublishRequest, sv *semver.Version, canonical, digest string, size int64, spool *os.File, vr skillpack.ValidateResult) (PublishResult, error) {
	pack, err := s.claimPack(ctx, req.Name, req.Principal)
	if err != nil {
		return PublishResult{}, err
	}

	// Immutability pre-check: same digest → idempotent replay (200); different → 409.
	if existing, gerr := s.versions.GetByVersion(ctx, pack.ID, canonical); gerr == nil {
		if existing.BlobDigest == digest {
			return PublishResult{Version: s.view(req.Name, existing), Created: false}, nil
		}
		return PublishResult{}, Conflict(req.Name, canonical)
	} else if !errors.Is(gerr, store.ErrNotFound) {
		return PublishResult{}, Internal(gerr)
	}

	// Blob PUT (Store head-then-puts internally; dedup returns Deduped=true).
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return PublishResult{}, Internal(err)
	}
	putStart := time.Now()
	pr, err := s.blob.Put(ctx, digest, size, spool)
	s.metrics.ObserveS3("put", time.Since(putStart))
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	if pr.Deduped {
		s.metrics.IncDedupHit()
	}

	manifestJSON, err := json.Marshal(vr.Manifest)
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	filesJSON, err := json.Marshal(vr.Files)
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	row := store.Version{
		PackID:       pack.ID,
		Version:      canonical,
		Major:        int(sv.Major()),
		Minor:        int(sv.Minor()),
		Patch:        int(sv.Patch()),
		Prerelease:   sv.Prerelease(),
		IsPrerelease: sv.Prerelease() != "",
		BlobDigest:   digest,
		SizeBytes:    size,
		Manifest:     manifestJSON,
		Files:        filesJSON,
		PublishedBy:  req.Principal.KeyID,
	}

	// The blob-metadata upsert (ON CONFLICT DO NOTHING) and the version insert
	// commit atomically. A concurrent (pack, version) publisher trips the UNIQUE
	// constraint → ErrConflict, which aborts the transaction; re-arbitration must
	// therefore run on a FRESH connection AFTER the tx, never inside the poisoned
	// one (a re-read inside an aborted tx would surface as a 500).
	txErr := s.tx.RunTx(ctx, func(ctx context.Context, repos TxRepos) error {
		if err := repos.Blobs.Upsert(ctx, store.Blob{Digest: digest, SizeBytes: size, S3Key: blob.Key(digest)}); err != nil {
			return err
		}
		return repos.Versions.Insert(ctx, row)
	})
	if txErr != nil {
		if errors.Is(txErr, store.ErrConflict) {
			// Concurrent same-version publisher won the race: same digest → replay
			// (200), different digest → conflict (409). Read on a fresh connection.
			existing, gerr := s.versions.GetByVersion(ctx, pack.ID, canonical)
			if gerr != nil {
				return PublishResult{}, Internal(gerr)
			}
			if existing.BlobDigest == digest {
				return PublishResult{Version: s.view(req.Name, existing), Created: false}, nil
			}
			return PublishResult{}, Conflict(req.Name, canonical)
		}
		var de *Error
		if errors.As(txErr, &de) {
			return PublishResult{}, de
		}
		return PublishResult{}, Internal(txErr)
	}

	// Committed. Read the persisted row (DB-populated id/published_at) for the view.
	inserted, err := s.versions.GetByVersion(ctx, pack.ID, canonical)
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	return PublishResult{Version: s.view(req.Name, inserted), Created: true}, nil
}
