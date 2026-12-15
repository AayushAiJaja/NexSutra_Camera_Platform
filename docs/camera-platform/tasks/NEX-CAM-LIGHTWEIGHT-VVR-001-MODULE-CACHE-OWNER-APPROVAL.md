# Module cache preparation — explicit owner approval

Accountable owner: Rupesh Basnet. D-MOD-01 APPROVED. LOW risk. Absolute expiry 2026-12-15T22:00:00Z; no extension.

Owner explicitly approves exactly the scope and controls in decision commit 20c9d3f62d9aeac07ce02a24d086ff6874d16711, NEX-CAM-LIGHTWEIGHT-VVR-001-MODULE-CACHE-DECISION.md. All conditions and stop rules remain binding.

Verify clean execution branch codex/nex-cam-lightweight-vvr-001 and draft PR13 exact head d53831c35955eb2206084a6bde6a2a4fc132b537; verify ancestry and fast-forward to this approval commit. Preserve product baseline 099d0828f252b6aba60d37204c8ba69734218da8 and NEAF v0.1.0-operational.2 / fe35da4d1180d7b1fb17bf0cec0f1dc025c41854.

Prepare only the exact pinned module closure in the task-owned cache using approved TLS origins, checksum verification and resource controls. No direct VCS fallback, unpinned versions, missing checksum acceptance, global changes or go.mod/go.sum edits. Enforce 1 GiB additional task-owned allocation cap and all decision thresholds. Repeat offline dependency listings for all 17 manifest roots; inspect actual dependency errors, not exit status alone. No compilation or tests. Record provenance, resource and cleanup evidence, independent review and append-only report to existing draft PR13. Stop for fresh C3 authorization. No Docker, subscriber runtime, CI, deployment or merge. No product qualification.
