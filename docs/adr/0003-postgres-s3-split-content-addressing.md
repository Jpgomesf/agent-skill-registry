# 3. Postgres for metadata, S3 for content-addressed blobs

## Status
Accepted

## Context
Skill packs are `tar.gz` blobs with rich queryable metadata. Storing blobs in
Postgres bloats the DB and couples bandwidth to the API; storing metadata in S3
makes queries impossible.

## Decision
Split by shape: Postgres holds metadata; S3/MinIO holds blobs under
content-addressed sharded keys `skills/sha256/<aa>/<hex>.tar.gz`. Uploads go
through the service (digest computed server-side, validated before write);
downloads redirect to presigned GETs.

## Consequences
- Immutability and dedup fall out of content addressing for free.
- Download bandwidth is offloaded to S3; API pods stay light.
- A `blobs` table without refcounts means GC is deferred (roadmap).
