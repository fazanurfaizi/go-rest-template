# ADDR 001 - JWT signing and key lifecycle

- status: Accepted
- Date: 2026-12-05
- Context: `pkg/jwt`

## Decision

1. Single algorithm: RS256. Allowlist only verifies `RS256`.
   `alg=none` and HS256 are rejected before key lookup.
2. The private key is read from the configured file (`JWT.PrivateKeyPath`),
   minimum RSA 2048 bit, and not stored in repo.
3. Every token keeps `kid` in header. Verification selects the key by `kid`,
   not by claim or algorithm from token.
4. Rotation uses an overlap of `>= TTL + leeway + JWKS Cache TTL`. Old key keeps
   and can be verify until `retiresAT`, then reset.
5. JWKS only shows public key (`kty`, `kid`, `use`, `alg`, `n`, `e`),
   sorted by `kid`, and filtering out keys past the overlap window.
6. Verification Idp external is separated to `pkg/oidc`; `pkg/jwt` only served
   token.

## Consequences

- Key set is stored in-memory. Deployment multi-replicas must share the key source
  or must publish key per-replica using JWKS aggregate. Do not rely on each replica's
  local key set independently.
- No HSM/KMS is available yet. Key files is a lab boundary lab, not production.
- JWKS endpoint must be available while rotation; if is down, external verifier
  will be failed to stop.
- Compromise key is handle during rotation + `Retire` manually, not revocation per-token.

## Rejected Alternatives

- HS256 with shared secret; it is difficult to rotate and prone to inter-service
  leaks.
- 1 global key without `kid`: it is not safe for rotation.
- Reads key file per request: expensive and make blast radius too big.
