# Gate C2 — explicit owner approval D-C2A

Accountable owner: Rupesh Basnet. D-C2A APPROVED. LOW risk. Absolute expiry 2026-12-15T22:00:00Z; no extension.

Owner explicitly approves exactly the two ownership tests, offline-only dependencies, resource limits and task-owned process-group cleanup defined in decision commit 5c364fd852774bdfc68b22f6736a3751a9230537, NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C2-DECISION.md. All conditions and stop rules remain binding.

Verify clean execution branch codex/nex-cam-lightweight-vvr-001 and draft PR13 exact head c558f3fcaad413c84e50d2ca3b30c6219927349f; verify ancestry and fast-forward to this approval commit. Preserve product baseline 099d0828f252b6aba60d37204c8ba69734218da8 and NEAF v0.1.0-operational.2 / fe35da4d1180d7b1fb17bf0cec0f1dc025c41854.

Only authorized command: /private/tmp/nex-cam-lightweight-vvr-001/toolchain/go/bin/go test -json -p=1 -count=1 -timeout=90s -run '^(TestNewClaimSecretIsHighEntropyEncodedAndHashOnly|TestClaimSecretParsersRejectWrongLengthAndEncoding)$' ./internal/camera/ownership

Revalidate dependency closure, toolchain and corrected C1 wrapper integrity, fresh resources, monitoring and scoped cleanup before launch. Apply exact decision environment, GOMAXPROCS=2, 512 MiB cache cap, 8 GiB/35% start and 5 GiB/30% stop thresholds, 120s wall deadline. Stop if prerequisites cannot be satisfied. No downloads, other tests, source changes, Docker, subscriber runtime, CI, deployment or merge. Record exact named run/pass events and resource/cleanup evidence; independent review; publish append-only results to existing draft PR13. Stop before any further test batch. No product qualification.
