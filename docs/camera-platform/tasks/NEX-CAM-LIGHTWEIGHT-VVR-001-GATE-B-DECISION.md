# NEX-CAM-LIGHTWEIGHT-VVR-001 — Gate A review and Gate B owner decision request

Created 2026-12-14. This is a **proposed owner decision**, not authorization to download or install anything. PR #13 source evidence head 86b9e79b3d326ace6604551fe3909590531d2c9e, draft and unmerged, product baseline 099d0828f252b6aba60d37204c8ba69734218da8, NEAF v0.1.0-operational.2. Existing task LOW expiry 2026-12-15T22:00:00Z remains the upper bound; it is not extended by this document.

## Gate A independent evidence readback

GitHub report and JSON source-bound evidence describe 32 previously passed Python tests and 20 newly passed tests, with ONVIF sandbox-denied attempt separately recorded before a 127.0.0.1 case passed isolated. Go 283 total: 244 U0–U2 statically triaged as local, 16 C1 external child-process, 23 I1 service integration. No Go executed. Classification is static, not verified per-test dependency proof. Historical verifier remains blocked at import, not fixed. No Docker or subscriber runtime work, no product changes. Gate A PASS for *discovery and bounded Python verification* only; overall PARTIAL/NOT QUALIFIED.

The Go official release metadata identifies go1.27.5.darwin-arm64.tar.gz, 68,324,942 bytes, SHA-256 fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0. HTTPS official distribution endpoint: https://go.dev/dl/go1.27.5.darwin-arm64.tar.gz (may redirect to dl.google.com). This matches prior Go 1.27.5 engineering build version; macOS binary is an architecture-specific artifact, not proof of matching previous Linux build bytes.

## Proposed Gate B authorization boundary — requires explicit owner acceptance

Risk LOW under existing task, owner Rupesh Basnet, absolute expiry 2026-12-15T22:00:00Z. Limited action: download the single named official archive via official go.dev/dl and its official redirect dl.google.com with HTTPS, verify exact SHA256 before extracting, and extract to task-owned /private/tmp/nex-cam-lightweight-vvr-001 only. No shell installer, elevated privileges, package-manager or system-wide PATH changes, and do not touch global /usr/local/go or host trust. Restrict network to official distribution endpoints for that artifact, no external scripts or module endpoints. Do not fetch any modules or modify go.mod/go.sum; disable auto-switching GOTOOLCHAIN=local and module network GOPROXY=off GOSUMDB=off for local checks. Record go version, go env GOROOT, architecture and checksums; check extraction paths for unsafe links/paths and ensure no extra files outside task-owned directory.

Preflight before download and extraction: determine accessible free disk, memory pressure, and exact task-owned paths; record denied swap/process/Docker observability and consider this a reason for conservative execution. If disk space materially worsens, source/URL/checksum mismatches, unexpected privilege prompt, unapproved network request, task expiry, or pressure anomaly, stop with BLOCKED evidence and cleanup only task-owned files. Budget a maximum 1 GiB of task-owned files including archive and extraction; stop if impossible. Host disk remains ~9.2 GiB at Gate A, but this is not a guarantee of build capacity.

Gate B success: verified archive + private extracted native arm64 toolchain + sanitized provenance and post-resource evidence, no other mutation. Do not compile Go source, run Go tests, download modules, start Docker, resume B1/B2/B3, merge PR13, or claim product qualification. A subsequent Gate C resource/smoke-test authorization is separate and must specify build-cache, test command, dependencies, and resource stop thresholds.

## Owner disposition

D-B1 accept this exact toolchain-only scope and expiry, OR D-B2 defer. No action may execute until the owner explicitly accepts D-B1. Preserve PR13 and add this approval into its evidence lineage only after owner confirmation.
