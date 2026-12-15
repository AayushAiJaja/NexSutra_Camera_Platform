# NEX-CAM-LIGHTWEIGHT-VVR-001 — consolidated Gate C3 preflight

**Disposition: BLOCKED — Phase B NOT STARTED.** The owner-approved Phase A was completed on `codex/nex-cam-lightweight-vvr-001` after fast-forwarding from the verified PR #13 head to approval commit `0f00c9e619d75febc900519fecd6b6e98146776c`. The product source remains at approved baseline `099d0828f252b6aba60d37204c8ba69734218da8`. The existing C3 plan and test inventory were reused without modification.

## Identity and controls

- PR #13 was open and draft, base `main`, and its head exactly matched `3e0de6cec91b0e82d083d41c24887bc34deb5f12` before fast-forward. That head was an ancestor of the owner approval commit.
- C3 manifest SHA-256 matched the approved value: `7b9609a3a511d2c1f5b96188ac45b318ea79036dd1275144081b83797d8c2911`.
- The pinned NEAF checkout was detached, clean and at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Go 1.27.5 `darwin/arm64` was present at the approved task-owned GOROOT; its executable SHA-256 was `36596af896fb5cf4601a7a061e2df0df2a9367179692a0bf11a230908ffbf972`.
- Preflight resources: about 13 GiB disk free, memory-pressure free 50%, task module cache 0 KiB, task build cache 135,984 KiB. No compilation or tests were started.

## Coverage and dependency result

The immutable manifest covers 241 named candidates in 17 ordered package batches: U0=70, U1=51 and U2=120. Existing individual classifications, initialization notes and per-file side-effect markers were reviewed and retained. The inventory reports no test-source `init()` or `TestMain`; imported package initialization is not runtime-verified. U2's loopback scope and C1/I1/I2 exclusions remain as published in the manifest. Static eligibility is not claimed as execution proof.

A bounded `go list -e -test -deps` dependency listing was performed for all 17 manifest package roots with `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off` and `GOWORK=off`, using only the task-owned caches. The Go command reported module lookup disabled for missing module roots; the module cache remained empty, so no download occurred. Dependency metadata was resolvable for batches 1, 2, 5, 6, 8–14. The following six batches are blocked:

| Batch | Package | Missing direct module roots from `go.mod` |
|---:|---|---|
| 3 | `./internal/camera/connectivity` | `github.com/coder/websocket@v1.8.15`; `github.com/jackc/pgx/v5@v5.11.0` |
| 4 | `./internal/camera/api` | `github.com/pion/webrtc/v4@v4.2.23` |
| 7 | `./internal/camera/signaling` | `github.com/coder/websocket@v1.8.15`; `github.com/pion/rtp@v1.10.5`; `github.com/pion/webrtc/v4@v4.2.23` |
| 15 | `./internal/camera/talkback` | `github.com/pion/rtp@v1.10.5`; `github.com/pion/webrtc/v4@v4.2.23` |
| 16 | `./cmd/camera-device-agent` | `github.com/coder/websocket@v1.8.15`; `github.com/pion/rtp@v1.10.5`; `github.com/pion/webrtc/v4@v4.2.23` |
| 17 | `./cmd/camera-platform` | `github.com/coder/websocket@v1.8.15`; `github.com/jackc/pgx/v5@v5.11.0`; `github.com/pion/rtp@v1.10.5`; `github.com/pion/webrtc/v4@v4.2.23` |

Because all six dependency closures were unavailable offline, Phase A failed the explicit prerequisite. Under the owner decision, this is a global stop: even the 11 resolvable package batches were not executed. The exact transitive module closure is recorded by `go.mod`/`go.sum` but absent from the task-owned module cache; no download or partial test progression is authorized. The source/test closure for affected packages therefore remains unverified.

## Eligibility, initialization and side effects

The published test inventory and manifest were cross-checked for 241 exact test names, 17 package roots, tier totals and exclusions. Existing per-file markers identify local HTTP/socket, media/encoder, database and external-process behavior. Manifest test names exclude C1 external-process and I1/I2 database/service tests; static source markers are file-level and do not by themselves prove each selected test's runtime behavior. The package inventory's initialization scan found no `init()` or `TestMain` in test sources, but imported package initialization was not executed. No runtime side-effect claim is made. For U2, the pre-existing plan continues to allow only inspected task-owned loopback fixtures. Full affected dependency/init closure and execution remain blocked pending approved dependency preparation.

## Consolidated dependency-preparation proposal

Prepare an offline, provenance-recorded module cache containing the exact required module closure from the repository's existing `go.mod` and `go.sum`, without changing either file. At minimum the missing direct roots are the six module/version pairs listed above. The preparation task should identify every selected transitive module/version and checksum, verify it against the repository's existing sum records, place it in the task-owned cache, and demonstrate that a repeated offline dependency listing for all 17 manifest roots resolves without compilation or tests. Do not fetch modules under this authorization. Then obtain owner authorization for a fresh Gate C3 preflight/execution attempt; this approval explicitly stops before Phase B on the current missing dependency result.

## Results

- Phase A: **BLOCKED** by missing module dependencies in batches 3, 4, 7, 15, 16 and 17.
- Phase B: **NOT RUN** by mandatory stop rule; 241 tests remain unexecuted in this gate.
- Compilation, tests, module downloads, containers, subscriber runtime and hosted CI: **NOT RUN**.
- No product source, dependency manifest, or existing verification plan was modified.

Machine-readable evidence: [`gate-c3-preflight.json`](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-preflight.json). Historical evidence and the approved 17-batch manifest remain unchanged.

## Independent verification review

**PASS.** The independent reviewer confirmed authorization/product/NEAF identity, the 241-test and 17-batch manifest counts and tier totals, the missing-module mapping for six batches, the NOT_RUN disposition for all tests, and the absence of compilation, downloads or Phase B execution. The reviewer agreed the mandatory stop follows the owner decision and that dependency preparation requires further authorization. No review finding was returned. Review record: [`gate-c3-independent-review.json`](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-independent-review.json).
