# NEX-CAM-LIGHTWEIGHT-VVR-001 — bounded module-cache preparation

**Disposition: PASS for cache preparation and all 17 offline dependency listings. Stop before Gate C3 compilation/tests; fresh owner authorization is required.**

## Identity and controls

- Owner approval: D-MOD-01, exact commit `8812ce9627caa28ce10a1514f1a86901831ac84c`, LOW risk, expiry `2026-12-15T22:00:00Z`.
- Execution branch `codex/nex-cam-lightweight-vvr-001` was clean at PR #13 head `d53831c35955eb2206084a6bde6a2a4fc132b537`, and fast-forwarded to the approval commit without rewriting history.
- Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`. The C3 manifest remains SHA-256 `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911`.
- Pinned NEAF checkout remained clean at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Go 1.27.5 darwin/arm64 executable SHA-256: `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`.
- `go.mod` SHA-256 `83f4c1fb8e841d18bd474238ea1d783b7121da9e3ac6147b560250f1366675bb`; `go.sum` SHA-256 `2c970eb4548a56eef812e80983221523a0105371d27cc88d9262fa50cf8489ed`. Both hashes are unchanged after acquisition.
- Applied pinned NEAF lifecycle guidance and the read-only `git-isolation`, `secure-engineering`, `software-verification`, `reliability-recovery` and `specification` skills. Imported NEAF instructions were reviewed as documentation, not executed as governance.

The exact manifest-pinned closure is 29 module versions: four direct requirements and 25 indirect requirements. Each version had both its archive `h1:` checksum and its `/go.mod` checksum in the committed `go.sum` before acquisition. No version was selected from `latest`, and no dependency manifest changed.

## Acquired module set

| Kind | Exact module versions |
|---|---|
| Direct (4) | `github.com/coder/websocket@v1.8.15`; `github.com/jackc/pgx/v5@v5.11.0`; `github.com/pion/rtp@v1.10.5`; `github.com/pion/webrtc/v4@v4.2.23` |
| Indirect (25) | `github.com/google/uuid@v1.6.0`; `github.com/jackc/pgpassfile@v1.0.0`; `github.com/jackc/pgservicefile@v0.0.0-20240606120523-5a60cdf6a761`; `github.com/jackc/puddle/v2@v2.2.2`; `github.com/pion/datachannel@v1.6.3`; `github.com/pion/dtls/v3@v3.1.15`; `github.com/pion/ice/v4@v4.4.7`; `github.com/pion/interceptor@v0.1.49`; `github.com/pion/logging@v0.2.4`; `github.com/pion/mdns/v2@v2.2.2`; `github.com/pion/randutil@v0.1.0`; `github.com/pion/rtcp@v1.2.19`; `github.com/pion/sctp@v1.12.0`; `github.com/pion/sdp/v3@v3.0.20`; `github.com/pion/srtp/v3@v3.1.3`; `github.com/pion/stun/v4@v4.0.1`; `github.com/pion/transport/v5@v5.1.1`; `github.com/pion/turn/v5@v5.1.2`; `github.com/wlynxg/anet@v0.0.5`; `golang.org/x/crypto@v0.60.0`; `golang.org/x/net@v0.64.0`; `golang.org/x/sync@v0.25.0`; `golang.org/x/sys@v0.50.0`; `golang.org/x/text@v0.44.0`; `golang.org/x/time@v0.14.0` |

Go's `go mod download -json` returned 29 records with no per-module error. For each, the returned archive and `go.mod` h1 checksums matched the exact existing `go.sum` entries. The downloaded zip also has an independently recorded SHA-256 and byte count in [module-cache evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-module-cache.json). Go's `Origin` metadata identifies canonical upstream VCS tags/commits; that field is distinct from the network transport.

## Network and checksum provenance

Acquisition used Go 1.27.5 with `GOPROXY=https://proxy.golang.org` as the sole proxy (no comma/direct fallback), `GOSUMDB=sum.golang.org`, `GOPRIVATE=none`, `GONOPROXY=none`, `GONOSUMDB=none`, `GOINSECURE` empty, and isolated `GOMODCACHE`/`GOCACHE`. After acquisition, header-only checks covered all 87 exact `.info`, `.mod` and `.zip` endpoints for the 29 modules. Every endpoint returned HTTP 200 from `proxy.golang.org` with zero redirects; no module body was downloaded during these checks. The request paths/statuses are in [proxy endpoint evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-proxy-endpoints.json). Go and curl default TLS certificate validation remained enabled. The only configured module-content origin was `proxy.golang.org`; GitHub/Googlesource URLs in Go `Origin` records are upstream provenance metadata and were not contacted by this acquisition. **Limitation:** the original Go transfer did not emit an HTTP trace; the 87 checks verify current route behavior for the same exact URLs rather than replaying a historical per-request trace.

All 29 archive and `go.mod` checksum entries already existed in the pinned `go.sum`; Go validated downloaded module h1 sums against those entries. The checksum database was configured, but a separate sum.golang.org lookup was not needed for these already-recorded sums. No checksum was added or suppressed.

## Offline resolution for all 17 batches

Each approved manifest package root was processed separately with `go list -e -test -deps -json`, `GOFLAGS=-mod=readonly`, `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off` and `GOWORK=off`. The [reviewable checker script](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-offline-listing-check.py) parses every JSON package record and inspects both `.Error` and `.DepsErrors`. Its append-only [rerun evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-offline-resolution-v2.json) includes raw stdout/stderr SHA-256 per package root. All 17 commands exited 0, emitted their test package record, and had zero dependency errors or stderr. The union resolved 29 external modules plus the local product module.

| Batch | Package | Result | Dependency errors |
|---:|---|---|---:|
| 1 | `./internal/domain` | PASS | 0 |
| 2 | `./internal/camera/identity` | PASS | 0 |
| 3 | `./internal/camera/connectivity` | PASS | 0 |
| 4 | `./internal/camera/api` | PASS | 0 |
| 5 | `./internal/camera/media` | PASS | 0 |
| 6 | `./internal/camera/deviceagent` | PASS | 0 |
| 7 | `./internal/camera/signaling` | PASS | 0 |
| 8 | `./internal/camera/virtual-lab` | PASS | 0 |
| 9 | `./internal/config` | PASS | 0 |
| 10 | `./internal/camera/adapters/onvif` | PASS | 0 |
| 11 | `./internal/camera/adapters/virtualcameralab` | PASS | 0 |
| 12 | `./internal/camera/catalog` | PASS | 0 |
| 13 | `./internal/camera/virtualcamera` | PASS | 0 |
| 14 | `./internal/camera/mediaio` | PASS | 0 |
| 15 | `./internal/camera/talkback` | PASS | 0 |
| 16 | `./cmd/camera-device-agent` | PASS | 0 |
| 17 | `./cmd/camera-platform` | PASS | 0 |

This verifies dependency resolution only. It does not compile code, execute tests, validate test behavior or qualify the product.

## Broader module-graph check limitation

An offline `go mod verify` attempt did not complete because full module-graph traversal requested `github.com/stretchr/testify@v1.3.0` through the `go.mod` of `github.com/jackc/pgpassfile@v1.0.0`. The pinned `go.sum` contains that version's `/go.mod` checksum, but not an archive checksum; testify is not imported by the 17 package/test dependency listings and was not acquired. This broad graph-wide command is not evidence that any of the 17 listing closures is unresolved: the per-batch package/test listings explicitly report zero `.Error` and `.DepsErrors`. The limitation is retained for review; no manifest edit or unpinned acquisition was made.

## Resource and cache assessment

Pre-acquisition: 0 KiB task module cache, 135,984 KiB Go build cache, about 15.32 GiB free disk and 47% memory-pressure free. During acquisition, sampled disk remained about 15.22 GiB free and memory-pressure free was 48%. Post-acquisition: module cache 104,868 KiB (about 102.4 MiB), Go build cache 137,180 KiB (about 134.0 MiB), combined cache 236.4 MiB, about 275.6 MiB below the existing 512 MiB C3 cap. Disk remained about 14.98 GiB free and memory-pressure free 38%, above the 5 GiB/30% stop thresholds. Swap readback is unavailable on this host. The module cache allocation is about 102.4 MiB, within the separate 1 GiB preparation cap. No compilation occurred; the small build-cache growth is from Go metadata/listing activity, not compiled test packages.

The current state fits the existing 512 MiB combined cache budget. However, only 275.6 MiB remains for compilation, while the 17 package builds have not been measured. Therefore adequacy for Phase B is **not established**. For a future separately authorized C3 run, propose a bounded combined cache cap of **1 GiB**, retaining the existing 8 GiB/35% start and 5 GiB/30% stop thresholds, one-batch-at-a-time progression and all existing test/time controls. The larger cap is a proposal only and must be included in fresh owner authorization; the published manifest is unchanged.

## Gate result and next authorization boundary

Cache preparation: **PASS**. All 17 offline dependency listings: **PASS**. Broad `go mod verify`: **BLOCKED outside selected package closure** as explained above. Compilation and all 241 C3 tests: **NOT RUN**. A fresh consolidated C3 authorization is required before any compile or test command. No product source, `go.mod`, `go.sum`, test manifest, Docker services, subscriber runtime, hosted CI or PR merge was changed or performed.

## Independent verification review

**PASS WITH DOCUMENTED PROVENANCE LIMITATION.** Independent reviewers confirmed the 29 exact pinned versions and both checksum classes, the 17 package roots and parsed dependency-error results, the 87-endpoint matrix, and resource arithmetic. One reviewer considers proxy-only configuration plus the current endpoint matrix sufficient for this bounded task; another notes they cannot prove the original Go GET responses had the same no-redirect behavior because no HTTP trace was captured during that transfer. The 87 current HEAD checks do not retroactively prove that historical detail. The listing evidence also retains package-root presence as a `.test` suffix oracle and stdout hashes rather than raw Go JSON. No package dependency errors or checksum mismatches were found. Review evidence and both reviewer dispositions are in [gate-c3-module-cache-review.json](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-module-cache-review.json).

Owner disposition is needed only if historical per-request redirect proof is required for acceptance: accept the documented proxy-only configuration and exact endpoint matrix, or authorize a fresh traced acquisition of the same pinned modules when resource preflight is above the start threshold. The existing cache is already populated and no additional acquisition is attempted in this run.
