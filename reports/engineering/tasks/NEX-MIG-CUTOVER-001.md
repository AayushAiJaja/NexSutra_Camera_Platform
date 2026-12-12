# NEX-MIG-CUTOVER-001 — Final integrity review and engineering repository cutover

**Execution branch:** `codex/nex-mig-cutover-001`
**Contract commit:** `d2a4a87e31bc2f94066f5db81e5da91def5026a3`
**Integrity assessment:** PASS, subject to independent review of the exact candidate
**G3 / G5 disposition:** PARTIAL, accepted for migration only
**G4:** deferred to post-migration product development; not a cutover prerequisite

## Executive result

The G2 extraction, G3 qualification record, G5 continuity record, original source preservation and target repository controls reconcile to their pinned evidence. The 301-file extraction is unchanged except for the two exact G3 corrections already recorded in the G3 correction ledger. G5 did not alter any of those 301 paths. All 23 backlog items and OBL-001 through OBL-010 remain open. `web_acs_integration/` is present and frozen.

This candidate adds only repository-level engineering guidance, a baseline record, cutover integrity evidence, rollback instructions and this report. It does not repair product gaps, run product tests, change source branches, enable Actions or modify the default branch. The candidate must receive architecture, security and verification review against its exact artifact manifest before the authorized `main` creation/default-branch change. The final remote outcome is recorded separately in `cutover-receipt.json` on this execution branch.

## Pinned baseline and raw integrity checks

The G2 execution artifact manifest SHA-256 is `ed66912394196fd04c8b1959235aec12459bcae44a4bf8e400cab42a395e8c78`; its ten artifact digests and three independent review decisions match the published source execution receipt. The approved G2 manifest is the raw `final-extraction-manifest.jsonl` blob from source component-reconciliation commit `e354d7d283f9a5cf2c84cc3229cf279e3f396aef`; its SHA-256 is `2113b6f494e170f00b5e7f659696dec52a83d8d38352466cc4cceda3ec991361`. It contains 591 reconciliation rows, including 301 `EXTRACTION_CANDIDATE` records. The G2 exact mapping at source extraction publication `37c5e48e65b114e7935ba95c1d3d2a47f721bb61` has 301 rows across six source commits and six source trees. Source blobs, source modes, destination blobs/modes, byte counts and content digests match `migration/extracted-baseline` at commit `c58af76014ce90f382e6e00c030a846f5a0962ac`, tree `9d18f0b46521f7f3fe2e093a6782923a5045335c`.

G3's raw artifact manifest SHA-256 is `933792cd57ac12b505d816a8ea8ecf54b2ac6d3eebe7dbed74e5f1427ed4451c`; its 22 manifest entries, 24 checksum-index entries and review receipt bind to reviewed candidate `c6029f2decbceae3ba91331937ca90f0381fdbcc`. All checksummed bytes and review bindings match. Its two authorized source corrections are exactly `cmd/camera-platform/main.go` and `.github/workflows/odm-emulator-acceptance.yml`.

G5's raw artifact manifest SHA-256 is `bc00d5a6a9ce4f51308f931e673af9521cd3a7b6d0217a1143db5561f57aabc5`; its 134 manifest entries and all 136 final checksum-index entries match raw Git blob bytes, sizes and POSIX file modes. Its review receipt binds to `cad8f089d61f963641c9ebe96e4006f081106a31`. The publication commit `e33ac5e83680c526cba30cc572fe96df4e1dd825` adds only the review receipt and final checksum index after the reviewed candidate. G5 changes none of the 301 extracted destination files. Its independent security receipt records the prior privacy-hook finding as FIXED on the final reviewed candidate; no G5 security finding remains open.

Full per-file results, corrections, raw artifact checksums and commit relationships are in `docs/camera-platform/migration/evidence/NEX-MIG-CUTOVER-001/integrity-ledger.json`.

## Preservation, obligations and scope

The original TechMind repository remains private with `main` as its default branch at the observed source readback. All eight annotated checkpoint tags remain on the source remote with tag object, peeled commit and annotation identities matching the G1 evidence. The local source worktree is clean. The owner-private recovery locator was not published; both recorded backup bundle SHA-256 values were found, and the private backup directories retain mode `0700`. G1 limitations remain: encryption is unknown, no off-host copy exists, 18 worktrees were absent and 24 unreachable objects remain unclassified.

The G5 backlog is preserved byte-for-byte as its historical checkpoint artifact: 23 unique items, including OBL-001 through OBL-010. Its historical G6-pending flag predates the current owner authorization. The backlog does not require G4 before cutover. G3 and G5 PARTIAL are accepted for migration only, and G4 remains deferred. No product obligation was closed or reclassified.

The target's `web_acs_integration/` subtree has the same tree identity and three-file inventory as the extraction baseline. It remains physically present and frozen. No ACS implementation, missing VVR runner, blocked Python suite, D-Link support, NEAF work, Go module rename, Docker redesign or product implementation was introduced.

## Repository guidance

Root `README.md` and `AGENTS.md` establish the independent camera-platform scope, original module identity, current G3/G5 limitations, documented build/test entry points, backlog, draft VVR status, frozen ACS subtree and executable-hook trust boundary. Their commands are identified as the last G3 evidence; this cutover task did not run them. The repository-level workflow is manual-dispatch only; GitHub Actions permission readback was `enabled: false`. No workflow was dispatched.

## Validation and independent reviews

Read-only validation covered the raw G2/G3/G5 artifacts, all 301 source mappings, the two G3 corrections, the G5 change set, both review receipts, the 23-item backlog, source tags, backup digests, the frozen ACS subtree, repository visibility/default/Actions controls and cutover documentation. New documents receive a bounded secret/privacy scan. JSON parsing and structural checks are used; formal JSON Schema tooling is unavailable and is reported as such. Product tests, builds, Docker/runtime checks, hook execution and G4 qualification were not run.

Architecture/ODM, security/privacy and verification/reliability reviews are bound to the exact candidate commit and `artifact-manifest.json` SHA-256 in `independent-review-receipt.json`. A cutover is performed only if all three accept that exact candidate and the immediate pre-mutation GitHub controls still match the recorded state.

## Cutover and rollback

The reviewed publication is the sole source for the new `main`; creation is non-forced and does not change `migration/extracted-baseline` or any existing branch. After creating `main`, the default branch is switched only after exact remote SHA readback. If `main` creation or default update fails, no existing ref is rewritten or deleted; the actual state is recorded. `ROLLBACK-PLAN.md` describes owner-directed restoration of the default to the extraction branch while retaining `main` and all evidence.

The final remote `main` SHA/tree, private visibility, default branch, disabled Actions setting, extraction ref, source preservation and checksum publication are recorded in the separate `cutover-receipt.json`. The receipt is kept on the execution branch to avoid advancing `main` solely to embed its own final identity.
