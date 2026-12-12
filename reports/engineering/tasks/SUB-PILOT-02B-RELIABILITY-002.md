# SUB-PILOT-02B-RELIABILITY-002 — Reliability Investigation

## Status

**Acceptance: PASS** for the requested three consecutive four-subscriber cycles. The task branch is `codex/sub-pilot-02b-reliability-002`, based on subscriber preservation baseline `a437f92d83f0b14e3cc3ed3891859bf976de82c1`. Remote `main` was `4e0b9bce1a401482555c2135d16e1929409d14c3` at investigation start. No merge was performed.

## Environment qualification

- GitHub reachability and `git ls-remote origin refs/heads/main`: PASS.
- Docker context: `desktop-linux`; Docker Engine access: PASS.
- Docker allocation: 8 CPUs and 4,108,632,064 bytes (3.826 GiB).
- Docker Compose: v5.3.1.
- Existing `ollama` container was left running and untouched. Samples showed approximately 0% CPU and 15–17 MiB memory.
- Acceptance browser Compose service does not set `shm_size`; its Docker `/dev/shm` therefore uses the default 64 MiB allocation. No test container was observed OOM-killed or restarting during the completed cycles. Browser acceptance ran headless in the isolated Playwright container.
- Before the encoder cap, `virtual-camera-lab` used about 648–770% CPU (6.5–7.7 of the 8 allocated CPUs) during four-viewer playback, while browser frame evaluation hit a 30-second timeout. After the cap, observed virtual-lab usage was about 35–49% CPU; a browser sample was about 577 MiB. This supports CPU contention as the cause of the earlier browser timeout; no OOM evidence was found.
- The preflight passed. The six project networks (`default`, `authentik-store`, `camera-control`, `camera-media`, `camera-persistence`, `camera-simulator`) each passed the runtime guard: external DNS blocked, direct IP egress blocked, and shared `sim01` unreachable.

## Baseline and acceptance evidence

The single-subscriber live baseline passed in project `subpilot-20261205040646-7830637a`, including authenticated protected playback and lifecycle cleanup. The regression-enabled final run also passed the focused Python harness tests and `go test -p 1 ./...` with the isolated PostgreSQL test database.

Three consecutive final-source cycles completed with no acceptance errors. Each ran four independent Authentik subscribers against four distinct concurrently playing cameras, observed at least 60 seconds of advancing video, two successful media renewals per subscriber, five stop/restart rounds per viewer, cross-tenant denial, logout revocation followed by login, camera interruption and recovery while unaffected viewers continued, persistent sessions and protected playback after platform restart, and zero remaining test-owned MediaMTX readers. All six isolation checks passed in each cycle.

| Cycle | Isolated project | Isolation | Browser cases | Result |
|---|---|---|---|---|
| 1 | `subpilot-20261205080456-92220e93` | PASS (6/6) | Four cameras; recovery; persistent BFF session | PASS |
| 2 | `subpilot-20261205081124-231c2ce0` | PASS (6/6) | Four cameras; recovery; persistent BFF session | PASS |
| 3 | `subpilot-20261205083225-3df74ea4` | PASS (6/6) | Four cameras; recovery; persistent BFF session | PASS |

The regression-enabled final run was `subpilot-20261205083816-236a5af2`; its Python and Go test stages completed and all three browser cases passed. Its observer authorization gate was PASS. The single-subscriber-only criterion is reported BLOCKED in four-subscriber-only run matrices because that separate criterion is not executed in those invocations; the dedicated single-subscriber baseline above passed.

## Findings and correction

The investigation did not support memory exhaustion as the original root cause. The evidence showed CPU saturation from four FFmpeg/libvpx publishers competing with Chromium. The virtual lab now passes `-threads 1` to each libvpx encoder. The FFmpeg argument regression test asserts this cap. It limits each synthetic publisher's encoder thread use and materially reduced observed CPU load without reducing feed count, frame progress, or renewal success.

Acceptance-harness reliability corrections were also needed to make the criteria reflect actual behavior and avoid test-created false failures:

- Accept a fast Authentik SSO callback when Playwright misses the intermediate provider URL, while still requiring the expected BFF subject and session checks.
- Exercise logout and subsequent login explicitly.
- Wait for asynchronous mute delivery to the cross-origin player iframe before asserting client-local mute state.
- Use the authenticated browser session for recovery diagnostics so an unauthenticated 401 does not mask runtime state.
- Keep reader cleanup deterministic after browser contexts close and evaluate currently issued grants rather than historical grant IDs.
- Choose another configured subscriber's camera for cross-tenant denial instead of relying on hardcoded account/camera values.

An early cycle exposed the missing iframe wait: the UI button updated synchronously while the iframe applied the mute message asynchronously. A first attempted Playwright wait used an unsupported `FrameLocator` API; that run failed and was cleaned up. The final bounded polling uses supported locator evaluation and passed all three cycles. A separate transient isolation verification failed closed on a project endpoint ownership mismatch before browser cases began; a retry passed all six checks. No network guard was weakened.

## Resource and cleanup observations

- Completed cycles showed no browser crash or Docker OOM/restart signal. Every runner teardown reported zero owned containers, networks, and volumes.
- MediaMTX reported no remaining test readers after logout, recovery, platform restart, and cleanup in each passing cycle.
- The unrelated Ollama container was never stopped or modified.
- The original interrupted `latest-result.json` artifact was preserved privately before test runs and restored byte-for-byte afterward. It is intentionally excluded from commits; runtime credentials, session material, and vendor artifacts are not included in this report or commits.

## Version control and residual risk

The initial acceptance-harness correction is commit `0c27e45a1606912c866119d9aeb01c34b73d6b93`. Final-source code and harness corrections are commit `b5155ffeef1eac5339e3c59ed6fee65b44ead9df` (`Limit virtual camera encoder CPU use`). The CI baseline fixes were cherry-picked from upstream commits `a807bfa` and `abc4717` as `833a9d8` and `6530661`, respectively.

The first dispatched CI run, [47501316756](https://github.com/rupesh007/techmind_project_docker_space/actions/runs/47501316756), targeted report commit `3dface68248f5026d9280ccb310245f13211e0cd`. Go race and reverse-audio integration passed. Go checks and Compose configuration failed on two fixes already present in the recorded remote-main tree: OIDC formatting and synthetic MediaMTX environment values. Those exact upstream changes were cherry-picked onto the task branch. The CI-equivalent Go formatting check and all five Compose configuration checks pass locally after those commits.

Final CI run [47502153981](https://github.com/rupesh007/techmind_project_docker_space/actions/runs/47502153981) completed successfully for pushed SHA `5e641c890f2139e3777b18c62bc78426af45d4e9`. All four existing CI jobs passed: **Go checks**, **Go race tests**, **Docker Compose configuration**, and **Reverse-audio MediaMTX integration**. The scheduled-only nightly workspace job was skipped as expected. Task-branch pushes do not trigger this workflow, so it was dispatched through the existing `workflow_dispatch` trigger; no CI jobs or assertions were changed.

The report is committed separately on the dedicated task branch. No changes were made to the original dirty main or subscriber worktrees. No authentication, tenant isolation, ownership, media authorization, revocation, or network-isolation control was relaxed.

Residual limitations: Docker's default 64 MiB shared-memory allocation was not increased. The current headless workload passed under that default; higher browser concurrency or larger video surfaces may need a separately qualified allocation. Single-subscriber stop/restart is a distinct gate and was verified in its baseline run, not repeated in each four-subscriber-only cycle.
