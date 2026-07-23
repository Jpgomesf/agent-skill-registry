CREATE TABLE owners (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_keys (
    id           text PRIMARY KEY,
    owner_id     uuid NOT NULL REFERENCES owners(id),
    key_hash     bytea NOT NULL UNIQUE,
    name         text NOT NULL,
    scopes       text[] NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);

CREATE TABLE packs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE
                CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'),
    description text NOT NULL DEFAULT '',
    owner_id    uuid NOT NULL REFERENCES owners(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE blobs (
    digest      text PRIMARY KEY,
    size_bytes  bigint NOT NULL,
    s3_key      text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE versions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    pack_id        uuid NOT NULL REFERENCES packs(id) ON DELETE CASCADE,
    version        text NOT NULL,
    major          int  NOT NULL,
    minor          int  NOT NULL,
    patch          int  NOT NULL,
    prerelease     text NOT NULL DEFAULT '',
    is_prerelease  boolean NOT NULL DEFAULT false,
    blob_digest    text NOT NULL REFERENCES blobs(digest),
    size_bytes     bigint NOT NULL,
    manifest       jsonb NOT NULL,
    files          jsonb NOT NULL,
    yanked         boolean NOT NULL DEFAULT false,
    yanked_reason  text,
    published_by   text NOT NULL REFERENCES api_keys(id),
    published_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (pack_id, version)
);

CREATE INDEX idx_versions_resolve
    ON versions (pack_id, is_prerelease, major DESC, minor DESC, patch DESC);
CREATE INDEX idx_versions_page ON versions (pack_id, published_at, id);
CREATE INDEX idx_packs_page    ON packs (created_at, id);
