# Follow-up

## Remediation tasks

| Finding ID | Action for separate implementation task | Suggested owner/component | Depends on |
|---|---|---|---|
| REV-2026-10-12-targeted-media-service-766f3a9-F-001 | Add deterministic concurrent session create/get/expiry and cap-boundary tests, then run the focused package with `-race`. | `internal/media` | No current defect is claimed; retain mutex behavior. |
| REV-2026-10-12-targeted-media-service-766f3a9-F-002 | Integrate trusted viewer identity and authoritative camera assignment before production exposure; reject caller-supplied demo IDs as identity. | Camera API/auth boundary | Production identity/authorization design and ADR D1. |
| REV-2026-10-12-targeted-media-service-766f3a9-F-003 | Enforce session-bound media authorization, active-reader teardown, reconnect denial, and audit at the media/signaling boundary before production exposure. | MediaMTX/signaling integration | Protected media deployment and ADR D5/D6. |

## Unresolved findings

- **REV-2026-10-12-targeted-media-service-766f3a9-F-001 — OPEN:** concurrent create/get, race, and cap-boundary regression coverage is absent from the scoped service tests; no test was run.
- **REV-2026-10-12-targeted-media-service-766f3a9-F-002 — DEFERRED:** the lab accepts a caller-supplied demo subscriber claim; trusted viewer identity and authoritative ownership are still required for production.
- **REV-2026-10-12-targeted-media-service-766f3a9-F-003 — DEFERRED:** middleware session expiry does not itself revoke MediaMTX path access; protected media authorization and revocation remain required for production.

## Deferred production requirements

This review does not claim physical ODM/firmware validation, production identity or authorization, WAN/NAT/TURN operation, cloud deployment, capacity measurements, or operational monitoring. None of those were tested or evidenced in this targeted source review.
