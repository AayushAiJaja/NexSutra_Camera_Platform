# Follow-up

## Finding disposition

| Finding | Disposition | Evidence |
|---|---|---|
| REV-2026-10-13-camera-contract-rework-02-766f3a9-F-001 | FIXED | API reviewer final PASS; IF-010/020/028 summaries align with referenced schema body and headers. |
| REV-2026-10-13-camera-contract-rework-02-766f3a9-F-002 | FIXED | API reviewer final PASS; IF-033 path parameter is explicit and GET body is absent. |
| REV-2026-10-13-camera-contract-rework-02-766f3a9-F-003 | FIXED | Security/media and QA final reviews confirm `TALKING → RELEASING → READY` only after silence. |
| REV-2026-10-13-camera-contract-rework-02-766f3a9-F-004 | FIXED | QA final review confirms revoke-to-observation polling and server cleanup have separate bounds; local teardown follows observation immediately. |
| REV-2026-10-13-camera-contract-rework-02-766f3a9-F-005 | FIXED | QA identified missing IF-032 trace; requirement trace now includes it. |

## Remaining decisions and blockers

The selected P0 specifications are complete enough to avoid inventing interface shape and lifecycle behavior, but security-sensitive implementation handoff remains blocked by open decisions in `22-pilot-contract-completion.md` and `08-open-decisions.md`. Resolve trusted identity/tenant mapping, media-plane enforcement and effective revocation, persistence/transaction and audit acknowledgment semantics, ODM binding, and (if talkback remains mandatory) the finite lease and polling/cleanup bounds before implementing those affected capabilities.

All tests described in the contracts remain NOT RUN. Physical ODM support, media authorization enforcement, revocation deadlines, and WAN behavior require implementation and dedicated environments.
