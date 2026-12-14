# NEX-CAM-LIGHTWEIGHT-VVR-001 — proposed Gate C2 ownership smoke batch

**Status: PROPOSED — NOT AUTHORIZED.** The owner must explicitly approve D-C2A before any Gate C2 Go compilation or test. Evidence source: draft PR #13 at `c558f3fcaad413c84e50d2ca3b30c6219927349f`. Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`. NEAF `v0.1.0-operational.2` at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

## Gate C1 review

Published `gate-c1-execution.json` records Go 1.27.5 darwin/arm64; selected domain test emitted one run and one pass, exit 0; wall 11.098s, min disk 11,421,036,544 bytes, min memory-pressure free 41%, cache max 74.77 MiB, group RSS max 151,392 KiB, group empty after exit, zero module downloads. Wrapper originally failed before execution due macOS ps 'sid' incompatibility, was corrected and independently reviewed; C1 PASS only for one test. No broader qualification. Swap readback denied.

## Proposed exact selection

Package: `./internal/camera/ownership`, two existing U0 tests in `internal/camera/ownership/ownership_test.go`:

- `TestNewClaimSecretIsHighEntropyEncodedAndHashOnly`
- `TestClaimSecretParsersRejectWrongLengthAndEncoding`

Run exactly:

```sh
/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go/bin/go test -json -p=1 -count=1 -timeout=90s -run '^(TestNewClaimSecretIsHighEntropyEncodedAndHashOnly|TestClaimSecretParsersRejectWrongLengthAndEncoding)$' ./internal/camera/ownership
```

Source review found ownership.go imports context, crypto/rand, crypto/sha256, encoding/base64, errors, time and internal `identity` and `domain`; identity files use standard-library-only direct imports. Before any run, re-inspect full transitive test/package import and initialization closure, verify `go.mod`/ `go.sum` unchanged, reject external modules/process/service dependencies. If dependency analysis cannot establish offline execution from the pinned standard toolchain, stop with BLOCKED, no downloads.

## Environment and monitoring

Use verified isolated Go 1.27.5 darwin/arm64, immutable product source, task-owned `/private/tmp/nex-cam-lightweight-vvr-001` paths, and previously independently reviewed **corrected** C1 process-group wrapper only after revalidating its hash, no shell injection, complete descendant/timeout cleanup and resource monitor.

`GOROOT=/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go`; `GOENV=off`, `GOWORK=off`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOMODCACHE=/private/tmp/nex-cam-lightweight-vvr-001/gomod`, `GOCACHE=/private/tmp/nex-cam-lightweight-vvr-001/gocache`, `GOMAXPROCS=2`. No module downloads or network, no global Go/cache settings. No source modifications.

Serial `-p=1`; 90-second Go test timeout; 120-second whole-command timeout including compilation; on timeout, resource-stop or interruption terminate **only** the task-owned Go process session/group with SIGTERM, five-second grace and SIGKILL where safely needed, reap and confirm group empty. Do not use unsupported `ps sid` on macOS, and do not kill unrelated processes. If monitoring or guaranteed scoped cleanup is unavailable, stop before launch.

Start only at >=8 GiB free disk (>=8,388,608 KiB) and >=35% free memory-pressure. Stop at <5 GiB free (<5,242,880 KiB), <30% memory-pressure free, or task-owned Go cache >512 MiB combined. Take timestamped pre/during/post resource snapshots. Swap readback may be denied; record that limitation, do not claim a swap threshold, stop on inexplicable pressure. Retain the prior absolute LOW authorization expiry `2026-12-15T22:00:00Z`; **publication does not extend it**.

## Evidence and gate boundary

Record full argv, source SHA, Go version/hashed binary, structured per-name run/pass/fail JSON, exact exit, wall time, cache/disk/memory/RSS trends, module access, task group cleanup, blocked/errors and review findings. PASS only if exactly two selected names each emit one run and one pass, no unexpected test, exit 0, resource/cleanup conditions pass. Independent reviewer checks exact result arithmetic and limits. Append results to existing draft PR13 without rewriting older evidence. Stop before any third test, broader identity/ownership verification, service integration, product code fixes, CI, merge or subscriber B1/B2/B3.

Owner decision **D-C2A:** Approve this exact TWO-test bounded offline batch with scoped cleanup and existing expiry at LOW risk. **D-C2B:** Defer. No action may execute without owner acceptance.
