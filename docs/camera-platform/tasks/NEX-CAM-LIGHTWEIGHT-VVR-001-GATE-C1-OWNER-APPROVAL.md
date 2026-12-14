# Gate C1 — explicit owner approval D-C1

Accountable owner: Rupesh Basnet. D-C1 APPROVED, LOW risk, absolute expiry 2026-12-15T22:00:00Z, no extension.

Owner explicitly approves exactly the scope and controls in decision commit d34346ce5e7c7540e9266cc97a4ac1cb80d479fc, NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C1-DECISION.md. All preflight, resource, offline dependency, timeout and task-owned process-group cleanup requirements remain binding. No waiver of unavailable monitoring or cleanup guarantees. Stop before execution if these cannot be satisfied.

Verify clean execution branch codex/nex-cam-lightweight-vvr-001 and draft PR13 exact head d3d7b1ac5440a3e23a94735320ecb40d7774c5f1, verify ancestry and fast-forward to this approval commit. Preserve product baseline 099d0828f252b6aba60d37204c8ba69734218da8 and pinned NEAF v0.1.0-operational.2 / fe35da4d1180d7b1fb17bf0cec0f1dc025c41854.

Only authorized test: isolated Go 1.27.5 go test -p=1 -count=1 -timeout=90s -run '^TestEntityIdentifierIsSourceScoped$' ./internal/domain. Use exact decision environment and task-owned caches, GOMAXPROCS=2, offline only, 512 MiB cache cap, 8 GiB/35% start and 5 GiB/30% stop thresholds, 120s wall timeout with scoped descendant cleanup. Review wrapper and verify monitoring/cleanup before launch; prove named test actually executed (capture verbose or structured test evidence without broadening selection; if exact command cannot prove this, report limitation rather than claim PASS). No module downloads, other tests, source changes, Docker, subscriber runtime, CI, deployment or merge.

Publish append-only evidence and independent review to existing draft PR13. Stop at Gate C2 authorization boundary, including if blocked or failed. No product qualification.
