# NEX-MIG-DEPENDENCY-001 — G3 Dependency and Build Qualification

**Result: PARTIAL — core camera build and local qualification pass; two required Python verifier suites remain blocked by an excluded SUB-PILOT dependency.**

## Baseline and workspace

Execution branch: `codex/nex-mig-dependency-001`, created from contract commit `a85ee59d0e19b9d99a6f87077f1897e3148ed065`. The approved extraction baseline remains `migration/extracted-baseline` at `c58af76014ce90f382e6e00c030a846f5a0962ac`, tree `9d18f0b46521f7f3fe2e093a6782923a5045335c`.

The approved 301-file manifest digest is `2113b6f494e170f00b5e7f659696dec52a83d8d38352466cc4cceda3ec991361`. I verified all 591 manifest rows, the 301 unique extraction destinations, six distinct selected source commit/tree identities, source blob and mode identities, and every destination blob and mode in the target tree. The target baseline tree has zero missing or additional files. I also rehashed all 21 source artifact entries against the reviewed source candidate and checked the eight original remote checkpoint tag objects and peeled commits against the pinned receipt. See `source-baseline-verification.json`, `source-provenance-verification.json`, and `checkpoint-tag-verification.json`.

The original TechMind checkout was used only for read-only Git provenance checks. It was never mounted into a build or test container. `web_acs_integration/` has no diff from the extraction baseline.

## Qualification results

| Area | Result | Evidence |
|---|---|---|
| Go module closure | PASS | `go mod verify`; 44 module entries including the root module, 212 graph edges, 411 package/test dependency paths; closure resolved with the task-local cache. |
| Go compile, tests, race, vet | PASS | Go 1.25.14 / linux arm64; 28 packages. All six camera and lab commands compile. Full tests and vet passed with `GOPROXY=off` on the task-owned internal-only Docker network; full race suite passed there too. |
| PostgreSQL persistence | PASS | Clean PostgreSQL 16.16 instance; migrations 001–004 applied in order. Credential, BFF session and ownership integration packages passed normally and under `-race`. |
| Python syntax and unit tests | PARTIAL | 31 Python files parse under Python 3.12.16; 36 tests passed across identity cases, harness security, virtual camera, and current camera runner safeguards. Two legacy verifier suites fail import because the omitted SUB-PILOT runner is referenced by path. |
| Camera and lab container builds | PASS | Eight images built with `--pull --no-cache`, including the root service images, browser harness, and synthetic camera-001. Image digests are recorded in `container-qualification.json`. |
| Docker Compose | PASS for current root configs | `docker-compose.camera.yml`, `docker-compose.odm-emu-acceptance.yml`, and `virtual-devices/docker-compose.yml` parse with synthetic configuration only; no service was started. |
| CI relocation | Local PASS; hosted pending | Workflow YAML parses and its seven safeguard tests pass. Stale `isp_management_abstraction` working-directory settings were removed. GitHub Actions remains disabled; no hosted workflow was enabled or dispatched. |

The first experimental Go run used Docker `--network=none`. Pion ICE-dependent signaling tests timed out because the container had no network interface. With the same task-local module cache, `GOPROXY=off`, and the internal-only task network, the complete Go build, test, race, and vet checks passed. The network-none result is recorded as environment sensitivity, not a product test failure.

## Independent dependency boundaries

The module name remains `isp_management_abstraction`; there are no `replace` directives, workspace files, or vendored dependencies. Camera executables use camera packages and the shared `internal/config`, `internal/domain`, `internal/adapters`, and `internal/repository/postgres` packages. The shared domain/config sources still contain ISP concepts and dormant GenieACS configuration, but no ISP server binary or ACS service is required by the camera executables or current camera Compose topology.

Python product and unit paths use the standard library. The browser test image pins Playwright 1.60.0 and installs its transitive packages. No Python requirements or project manifest is present.

The two blocked Python suites (`test_acceptance_runner.py` and `test_odm_acceptance_verifier.py`) import `isp_management_abstraction/scripts/run-subscriber-acceptance.py`. The source copy is the broader SUB-PILOT runner and its Compose configuration expects the original shared ISP root. That runner was not in the exact approved extraction. I did not restore it, rewrite the assertions, or mark either suite skipped. Full G3 PASS needs a separately reviewed camera-only runner/test-fixture boundary or a separately authorized dependency correction, followed by both suites passing.

The current camera Compose file also mounts `./secrets` for optional device TLS material and `../sim_videos` (overridable with `SIM_VIDEOS_HOST_DIR`) for file-backed simulator media. These are external runtime inputs outside the extraction tree, not build dependencies. Synthetic/test media defaults do not require customer video. They were not mounted into qualification containers and no runtime test was claimed.

Two additional items are classified separately from core camera build closure:

- The optional D-Link relay image fails to build because `virtual-devices/dlink-relay/main.go` is absent from the approved extraction and is recorded as deferred in the source manifest. No source was restored. The core camera images build; physical D-Link qualification remains deferred.
- The older SUB-PILOT Compose layers still refer to the former `isp_management_abstraction` layout and unextracted test runner/Dockerfile paths. They are not used by the current root camera workflow and were not treated as qualified.

## Minimal migration corrections

1. In `cmd/camera-platform/main.go`, removed stale `Width` and `Height` struct fields from camera catalog wiring. The corresponding configuration and catalog types do not define those fields; this blocked compilation. Existing catalog behavior is preserved.
2. In `.github/workflows/odm-emulator-acceptance.yml`, removed two `working-directory: isp_management_abstraction` entries so the existing safeguard and acceptance script paths resolve from the new repository root. The workflow trigger, permissions, assertions, and command remain unchanged.

No product feature, security control, Go module identity, test assertion, source history, or file in `web_acs_integration/` was changed.

## Database, CI, and operations boundaries

Migrations were tested on a fresh PostgreSQL 16.16 database in a task-owned internal-only network without host ports or production credentials. The six product tables and 16 indexes created by migrations 001–004 were inspected. Go store integration tests then exercised the repository migration runner and persistence APIs. The PostgreSQL container and network were removed after evidence capture. The existing `ollama` container was left untouched. Built images remain local under task-specific `nexg3-*` tags; no registry push occurred.

The PostgreSQL image also created one data volume. I identified it by exact name and creation timestamp; its anonymous-volume classification is inferred from its generated ID and association with the task-owned container, not from a recorded Docker label. The original inspect output was not retained, so no additional pre-removal fields are claimed. I removed that exact volume and confirmed with a read-only exact-name lookup that it no longer exists. No other Docker volumes were removed. The full command/result ledger is in `commands-and-results.json`.

The only repository workflow is `workflow_dispatch` for live isolated ODM/browser acceptance. Repository Actions permission readback returned `enabled: false`; no dispatch occurred. Local equivalents for the workflow YAML and runner-safeguard step passed. Hosted CI proof is pending separate authorization. No browser/media acceptance, live IdP, physical camera, production system, or G4 qualification was run.

The approved G2 extraction evidence records 69 inherited whitespace findings; the raw source files remain unchanged. The current candidate diff check reports zero new findings. A root-commit replay with the local Git version is recorded separately in `whitespace-validation.json` because its diagnostic-site and output-line counts differ from the historical extraction report's counter. No whitespace cleanup was performed.

## Engineering continuity and stop point

The existing product obligations remain open, including HARNESS-003A A05/A06, ID-01–14, TC-002, HARNESS-003B through 003F, subscriber acceptance/reliability, physical ODM integration, SDK adapter qualification, security/reliability/mutation testing, and independent review findings. VVR v0.4 remains draft with 453 draft leaves; the dedicated VVR and verification workspaces are absent from this extraction. No obligation or draft leaf was promoted or closed.

Independent architecture, security, and verification reviews are bound to the substantive candidate commit and artifact-manifest digest. Their receipt is published at `docs/camera-platform/migration/evidence/NEX-MIG-DEPENDENCY-001/review-receipt.json` in the final metadata-only publication commit after review completion; it is intentionally excluded from the artifact manifest to avoid a self-referential digest. `final-artifact-checksums.json` records its digest. At the substantive candidate commit reviewed by the specialists, the receipt is not yet present; the final branch commit supplies it. The detailed commands, hashes, image IDs, database result, CI limitations, corrections, and cleanup record are in the adjacent evidence files.

G3 is delivered for owner review as **PARTIAL**. The core camera platform builds independently, while the two blocked legacy Python verifier suites prevent a complete G3 pass. No merge to `migration/extracted-baseline`, G4 functional/security equivalence, cutover, or product release was initiated.
