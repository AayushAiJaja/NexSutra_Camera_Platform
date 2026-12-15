# Gate C3 — explicit owner approval D-C3A

Accountable owner: Rupesh Basnet. D-C3A APPROVED. LOW risk. Absolute expiry 2026-12-15T22:00:00Z; no extension.

Owner explicitly approves dependency preflight and conditional automatic execution of the 17 batches exactly as defined in decision commit 8a913f980bc86eeecd54039d9e680099fd659d99, NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-DECISION.md. All conditions and stop rules remain binding.

Verify clean execution branch codex/nex-cam-lightweight-vvr-001 and draft PR13 exact head 3e0de6cec91b0e82d083d41c24887bc34deb5f12; verify ancestry and fast-forward to this approval commit. Preserve product baseline 099d0828f252b6aba60d37204c8ba69734218da8 and NEAF v0.1.0-operational.2 / fe35da4d1180d7b1fb17bf0cec0f1dc025c41854. Verify exact C3 manifest SHA256 7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911.

Phase A: inspect all 17 dependency/initialization and eligibility closures offline before compilation or tests. If any missing dependency or uncertain eligibility, stop before Phase B and publish consolidated preparation proposal; no downloads or partial execution. Phase B only if all preflight checks pass: exact ordered manifest, 241 candidate tests, automatic progression on PASS, no per-batch approvals. Apply all decision/manifest limits, including 45-minute sequence budget, 120s per command, 90s test timeout, serial compilation, GOMAXPROCS=2, 512 MiB combined cache, 8 GiB/35% start and 5 GiB/30% stop thresholds, reviewed task-owned process-group monitoring and cleanup, earliest expiry/deadline. Stop on first mandatory stop condition; no retries or bypass. No downloads, external network, Docker/services, source changes, CI, merge or subscriber runtime.

Publish append-only preflight and batch evidence, independent review and consolidated report to existing draft PR13. Stop at C3 boundary. No product qualification.
