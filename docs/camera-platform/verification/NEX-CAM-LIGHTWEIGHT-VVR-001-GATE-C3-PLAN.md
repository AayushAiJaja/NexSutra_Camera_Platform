# NEX-CAM-LIGHTWEIGHT-VVR-001 — Gate C3 consolidated Go plan

**Status: PROPOSED — NOT AUTHORIZED.** This plan does not authorize or start Gate C3. It is conditional on Gate C2 passing and requires one explicit owner authorization for the entire manifest. Under that single authorization, passing package batches progress automatically in order; no separate owner approval is required for each passing batch.

## Baselines and coverage

- Product source baseline: `099d0828f252b6aba60d37204c8ba69734218da8`.
- Go inventory: [`lightweight-test-inventory.json`](lightweight-test-inventory.json), SHA-256 recorded in the [machine-readable batch manifest](NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json).
- Batch manifest: [`NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json`](NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json), containing the exact eligible names, U0/U1/U2 tier, anchored run regex and argv per package.
- Go 1.27.5 darwin/arm64 at the already verified task-owned GOROOT; NEAF remains `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

The current inventory yields **241 remaining local tests across 17 package batches** after excluding the one C1 test and the two C2 ownership tests. Counts are 70 U0, 51 U1 and 120 U2. This is the inventory’s existing individual eligibility classification, not a new expansion of eligibility.

| Order | Package | Tests | U0 / U1 / U2 |
|---:|---|---:|---:|
| 1 | `internal/domain` | 11 | 11 / 0 / 0 |
| 2 | `internal/camera/identity` | 17 | 6 / 0 / 11 |
| 3 | `internal/camera/connectivity` | 45 | 0 / 0 / 45 |
| 4 | `internal/camera/api` | 5 | 0 / 0 / 5 |
| 5 | `internal/camera/media` | 22 | 0 / 0 / 22 |
| 6 | `internal/camera/deviceagent` | 2 | 2 / 0 / 0 |
| 7 | `internal/camera/signaling` | 52 | 20 / 23 / 9 |
| 8 | `internal/camera/virtual-lab` | 30 | 0 / 27 / 3 |
| 9 | `internal/config` | 19 | 19 / 0 / 0 |
| 10 | `internal/camera/adapters/onvif` | 9 | 0 / 0 / 9 |
| 11 | `internal/camera/adapters/virtualcameralab` | 3 | 0 / 0 / 3 |
| 12 | `internal/camera/catalog` | 2 | 2 / 0 / 0 |
| 13 | `internal/camera/virtualcamera` | 3 | 0 / 0 / 3 |
| 14 | `internal/camera/mediaio` | 1 | 1 / 0 / 0 |
| 15 | `internal/camera/talkback` | 11 | 7 / 0 / 4 |
| 16 | `cmd/camera-device-agent` | 2 | 1 / 1 / 0 |
| 17 | `cmd/camera-platform` | 7 | 1 / 0 / 6 |

The JSON manifest enumerates every test name. Its package-specific `-run` regex excludes C1 external-process tests and database/service tests even where those share a parent tree. PostgreSQL and MediaMTX integration packages, C1 subprocess tests, physical/hardware tests, unknown classifications and unclassified tests are outside this plan.

## One-authorization automatic progression

One future C3 owner approval must bind the exact product/NEAF baselines, this manifest’s SHA-256, ordered package list, expiry, no-download policy, resource limits and process cleanup policy. It authorizes the full sequence. A reviewed runner then processes exactly one package at a time:

1. Recheck authorization/expiry, clean checkout and product source identity; verify the pinned Go executable; inspect that batch’s dependency and package initialization closure; confirm offline prerequisites and start resource thresholds.
2. Execute that batch’s exact manifest argv sequentially with `GOMAXPROCS=2`, `-p=1`, `-count=1`, `-timeout=90s`, structured `-json` output, `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`, `GOENV=off`, and `GOWORK=off`.
3. Accept the batch only if every listed test emits exactly one `run`, one `pass`, zero `fail`, zero `skip`; there are no unexpected test events; command exit is zero; cache/resource bounds pass; and the process group is confirmed empty.
4. On PASS, record the batch result and automatically proceed to the next package under the same authorization. Do not pause for owner approval between passing batches.

Proposed outer sequence wall budget is 45 minutes, with a 120-second whole-command deadline per package and a 90-second Go test timeout. The owner must accept these proposed bounds in the single C3 authorization. No package may start after authorization expiry.

## Mandatory stop behavior

At the first failed/inconclusive batch or violated prerequisite, stop progression. Terminate only the current task-owned process group with SIGTERM, wait five seconds, use SIGKILL only for that still-verifiable group if needed, reap and verify empty. Preserve sanitized evidence, label the current result accurately and mark all later batches `NOT_RUN`.

Mandatory stops include: failed/skipped/missing/unexpected test events; nonzero exit or timeout; absent module or other dependency under offline resolution; any network/module retrieval request; source/toolchain/hash/worktree mismatch; unavailable resource monitoring; disk below 5 GiB, memory-pressure free below 30%, cache above 512 MiB; process escape or inconclusive cleanup; security finding or secret-like output; unexpected test side effect; unexplained resource pressure; authorization expiry or revocation. No test is retried automatically and no failed batch is bypassed.

## Offline dependencies and resources

No module downloads are authorized. The task-owned module cache is currently empty and the Go build cache is about 132 MiB after Gate C2. Some later package groups may import third-party modules; source/import closure and cached availability must be checked before each batch. If any required module is missing, stop at that batch and report the remaining batches `NOT_RUN`; do not fetch dependencies or request per-batch approval. A separate owner decision may be needed for dependency preparation.

Use the existing task-owned cache budget of 512 MiB combined, `GOMAXPROCS=2`, serial `-p=1`, start with at least 8 GiB free disk and 35% memory-pressure free, and stop below 5 GiB disk or 30% memory-pressure free. Record one-second disk, memory, process-group RSS/CPU and cache samples, plus pre/post host resource readings. Swap remains an observability limitation on this Mac and must not be inferred.

Gate C3 remains **NOT AUTHORIZED**. The report plan grants no individual test approval, module download, Docker/service startup, subscriber runtime, hosted CI, product change, merge, or product qualification.
