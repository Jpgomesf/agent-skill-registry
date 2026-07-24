# 4. Bearer API keys hashed with sha256 (not OIDC, not bcrypt)

## Status
Accepted

## Context
Auth options range from full OIDC/SSO to simple API keys. "Use bcrypt/argon2"
targets low-entropy human passwords.

## Decision
Bearer API keys `skr_live_<publicid>_<secret>`, hashed at rest. Because the secret
is 256-bit high-entropy random, **sha256 is the correct and fast choice** (bcrypt's
work factor defends a small keyspace, which does not apply). Verify in constant
time. Ownership resolves through the stable owner principal, never the key.

## Consequences
- O(1) auth lookup via `UNIQUE(key_hash)`; no per-request KDF cost.
- Key rotation/revocation never orphans a pack.
- OIDC/SSO and a key-rotation UI are roadmap.
