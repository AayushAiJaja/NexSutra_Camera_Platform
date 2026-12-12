# NexSutra Camera Platform

This private repository is the independent engineering baseline for future NexSutra camera platform development. Its initial source snapshot came from the approved 301-file extraction manifest; the G3 dependency corrections and G5 engineering-continuity collateral are separately identified in the migration evidence. The final cutover state and exact remote `main` identity are recorded in the cutover receipt on `codex/nex-mig-cutover-001`.

## Engineering status

- G3 dependency/build qualification is **PARTIAL** and accepted for migration only. Core Go build/test/race/vet and selected container/database checks passed in its recorded environment. Two legacy Python verifier suites remain blocked by the excluded SUB-PILOT runner; optional D-Link support and hosted CI remain open.
- G5 engineering continuity is **PARTIAL** and accepted for migration only. Published VVR collateral and the 23-item backlog are preserved. The VVR runner/state and SPEC-002/003 review results were not recoverable from the pinned accessible sources.
- Full G4 functional and security equivalence is deferred to separately authorized product development. This repository is not product-qualified, pilot-ready or release-qualified.
- See [`POST-MIGRATION-BACKLOG.md`](docs/camera-platform/migration/POST-MIGRATION-BACKLOG.md) for all ten original obligations and their continuations. No product obligation was closed by migration.

## Scope and layout

The repository preserves the original product paths and Go module identity (`isp_management_abstraction`). It contains the camera cloud/platform code, ODM agent, subscriber-facing portal, media/signaling components, simulators, verification collateral, deployment files, specifications and historical evidence. The three legacy subscriber portal files formerly stored under `web_acs_integration/TechMind_GenieACS_Integration_FIXED/` are in `legacy_subscriber_portal/`; this remains an optional legacy integration with known missing dependencies, not a required camera platform dependency.

The VVR specification at revision 0.4 is a draft with 453 proposed leaves. `verification_workspace/` contains the published tracked scaffold, not the missing VVR runner or ignored execution state. Historical reports and review packages are evidence of their recorded period, not current test results. Review hooks and agent definitions are executable code: inspect and review them before any use.

NEAF integration is optional and deferred. Do not rename the Go module, expand the platform into unrelated ISP services, or make G4/VVR qualification a prerequisite for ordinary post-cutover engineering work.

## Build and verification entry points

The following commands are the Go commands recorded by G3. They are historical qualification evidence, not results from the cutover task; `GOPROXY=off` requires the task-local module cache used for that run.

```sh
go mod verify
GOPROXY=off go build ./...
GOPROXY=off go test ./... -count=1
GOPROXY=off go test -race ./... -count=1
GOPROXY=off go vet ./...
```

G3 also ran selected Python suites with `python -B -m unittest discover`; the blocked runner/verifier cases are `test_acceptance_runner.py` and `test_odm_acceptance_verifier.py` under `simulators/mobile-client`. See [`NEX-MIG-DEPENDENCY-001.md`](reports/engineering/tasks/NEX-MIG-DEPENDENCY-001.md) for the precise command results, environment and limitations. Root Dockerfiles and Compose configurations are documented by their names; the G3 report distinguishes image/build checks from services that were not started.

GitHub Actions are disabled at repository level. The checked-in ODM/browser workflow is manual-dispatch only; no hosted workflow was enabled or dispatched as part of migration. Do not treat a workflow file marked active by GitHub as evidence that repository Actions are enabled.

## Source provenance

- Extraction baseline: `migration/extracted-baseline` at `c58af76014ce90f382e6e00c030a846f5a0962ac`, tree `9d18f0b46521f7f3fe2e093a6782923a5045335c`.
- Approved extraction manifest SHA-256: `2113b6f494e170f00b5e7f659696dec52a83d8d38352466cc4cceda3ec991361`.
- G3 and G5 PARTIAL reports, artifact manifests, raw checksum evidence and review receipts are under `docs/camera-platform/migration/evidence/` and `reports/engineering/tasks/`.
- Original source repository, checkpoint tags and owner-controlled backups remain preserved; their identity and known same-host/off-host limitations are recorded in the cutover evidence.

Future engineering changes should use a scoped task branch and reviewed pull request. Preserve exact baseline provenance, all open backlog items, privacy boundaries and the distinction between migration equivalence and product qualification.
