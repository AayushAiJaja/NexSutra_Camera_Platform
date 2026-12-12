# NexSutra Camera Platform engineering baseline

## Baseline status

This record establishes the repository's migration baseline for engineering continuity. It does not qualify product behavior, security equivalence, pilot readiness or release readiness.

| Input | Pinned identity | Status |
|---|---|---|
| G2 extraction | `migration/extracted-baseline` `c58af76014ce90f382e6e00c030a846f5a0962ac`, tree `9d18f0b46521f7f3fe2e093a6782923a5045335c` | 301 approved files; exact mapping verified |
| Approved G2 manifest | SHA-256 `2113b6f494e170f00b5e7f659696dec52a83d8d38352466cc4cceda3ec991361` | 591 reconciliation rows, 301 extraction candidates |
| G3 | Publication `7639315e28b8cbfb59721b4ba01660293c624d75`; reviewed candidate `c6029f2decbceae3ba91331937ca90f0381fdbcc` | PARTIAL; accepted for migration only |
| G5 | Publication `e33ac5e83680c526cba30cc572fe96df4e1dd825`, tree `9e60b16fd8bca8e2cc12af15accd184fa4eb4e8f`; reviewed candidate `cad8f089d61f963641c9ebe96e4006f081106a31` | PARTIAL; accepted for migration only |
| G5 artifact manifest | SHA-256 `bc00d5a6a9ce4f51308f931e673af9521cd3a7b6d0217a1143db5561f57aabc5` | 134 reviewed candidate artifacts; final checksum index covers 136 files |

## Source and change reconciliation

The G2 file map contains 301 selected destination identities across six source commits and six source trees. Source Git blobs, source modes, destination Git blobs, destination modes, content hashes and byte counts match the approved map and extraction tree. The 301-file extraction remains unchanged except for the two G3 corrections recorded in the G3 correction ledger: `cmd/camera-platform/main.go` and `.github/workflows/odm-emulator-acceptance.yml`. G5 did not change any of those 301 paths. Its 134 mapped/generated artifact entries and its two post-review publication metadata files are individually checksummed.

`web_acs_integration/` remains physically present and frozen. Its subtree identity is the same in the extraction baseline and G5 candidate. The original TechMind repository, eight annotated checkpoint tags, and the two G1 backup bundles remain present. The backup hashes and private-storage mode are checked without publishing the owner-only locator. G1 residuals remain explicit: 18 worktrees were absent, 24 unreachable objects were not classified, encryption status is unknown, and no off-host backup was established.

## Engineering status and obligations

G3 remains PARTIAL: the two legacy Python verifier suites are blocked by the excluded SUB-PILOT runner; optional D-Link support and hosted CI remain open. G5 remains PARTIAL: the VVR runner/source modules, ignored workspace state/evidence and SPEC-002/003 review results were not recoverable from the pinned accessible sources. VVR 0.4 remains draft with 453 proposed leaves. G4 full functional/security equivalence is deferred to post-migration product development and is not a cutover prerequisite.

The 23-item post-migration backlog and all ten original obligation IDs OBL-001–OBL-010 remain open. The G5 backlog is preserved byte-for-byte as its historical checkpoint artifact; its G6-pending flag predates the current owner authorization. This cutover closes no product obligation. See `backlog-reconciliation.json`.

The source TechMind repository remains private with `main` as its default branch. The target repository was private, GitHub Actions were disabled, and `main` was absent at the pre-cutover control readback. The target's manual workflow definition is not proof that Actions are enabled; no workflow was dispatched.

## Final state

The substantive candidate paths and digests are recorded in `artifact-manifest.json`; its exact commit and reviewer decisions are bound in `independent-review-receipt.json`. The final remote `main` identity and control readback are recorded in the separate `cutover-receipt.json`. That receipt is kept on the execution branch so `main` is not advanced just to embed its own final commit identity.
