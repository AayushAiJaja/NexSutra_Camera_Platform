# NEX-SUB-INTEGRATION-001 — Subscriber Pilot Integration Review and Qualification

## Status

**READY FOR MERGE.** No merge was performed. The live-qualified executable source is `c773eae0cdd5416230cefc3667125ae27bf1b65f`. At this closure review, PR #9 head and exact CI-tested SHA are `e9635b136a851d662fc2b408e1e1749e79ae8b96`; all changes after the qualified executable source are documentation-only. CI run `47556448375` passed all four ordinary jobs on that exact SHA. This closure report update is documentation-only; the exact final PR head and its CI result after this update are recorded in the PR description to avoid repeated documentation commits. PR #9 remains a draft pending independent/Product-owner review.

## Verified references and ancestry

- Remote main checkpoint: `4e0b9bce1a401482555c2135d16e1929409d14c3`.
- Reliability source checkpoint: `b754838f94176e817b102ba3a3dc8b43d99e100e`.
- Existing integration branch began at main and has preserved merge commit `8a3e8505a70b35991c5be0a15057dbf198e90f69`.
- Integration and existing corrections: `821f27304cf28fa126cdec146c614d42c4b18517` (virtual lab codec alignment), `5053850b53492c35ea2609c293ac225ee3cb28aa` (browser crash telemetry), `f4610b03f1d478930e2677f94953e1f9def1643d` (acceptance evidence), `c5987067d39b66aab5558b4660db7af89b1788e6` (suspension-aware deadlines), `3dd375458ff187b5fbb552b10f5f44605b6e6c4f` (OIDC readiness ordering), and final `c773eae0cdd5416230cefc3667125ae27bf1b65f` (pending API request diagnostics).
- Current remote main is `4e0b9bce1a401482555c2135d16e1929409d14c3`; integration branch `codex/nex-sub-integration-001` is `e9635b136a851d662fc2b408e1e1749e79ae8b96`. Draft PR #9 is open, mergeable, unmerged, and targets current main: https://github.com/rupesh007/techmind_project_docker_space/pull/9.
- The successful source branch CI SHA `5e641c890f2139e3777b18c62bc78426af45d4e9` and run `47502153981` are not evidence for the integrated source. Earlier integration CI at `821f273` is likewise not final-source CI.
- The four commits from `5e641c890f2139e3777b18c62bc78426af45d4e9` through source head `b754838f94176e817b102ba3a3dc8b43d99e100e` were documentation-only. Duplicate CI fixes `833a9d8` / `6530661` correspond to main's `a807bfa` / `abc4717`; no duplicate executable changes were carried. Experimental H.264 and unrelated ODM changes are excluded. No migration or dependency was added. Report `SUB-PILOT-02B-RELIABILITY-001.md` was absent from available refs.

## Integration and review

The isolated integration worktree is `/private/tmp/nex-sub-integration-001-20261205`. The original dirty main and subscriber worktrees were not modified. The integration uses a history-preserving merge from the qualified subscriber line, with existing main changes retained. No vendor PDFs, credentials, or runtime acceptance artifacts are included.

Reviews followed `.codex/agents/engineering_orchestrator.toml`; recorded read-only architecture and security/privacy reviews found no P0/P1 issue in authentication, session handling, tenant/principal mapping, camera ownership, device credentials, short-lived playback grants, MediaMTX authorization, revocation, restart recovery, subscriber commands, or network isolation. Existing controls remain in place. The 30-minute idle and eight-hour absolute session limits are unchanged; no keepalive, automatic reauthentication, or grant-lifetime extension was introduced. Runtime network isolation was checked on all six project networks in every final cycle.

The virtual camera codec correction is scoped to the virtual camera lab. Acceptance harness changes retain substantive checks; they add deterministic waits and diagnostics, and do not convert the acceptance assertions into success on failure.

## Reliability investigation: 37-minute event gap

The historical trace's last successful operation before the gap was a WHEP `POST` (201), completing viewer 3/camera 7 restart cycle at approximately `2026-12-05T11:22:39Z`. The first recorded subsequent operation was WHEP `DELETE` at `2026-12-05T12:00:01Z`; nearby BFF session and media-delete calls received 401. The 401 is expected idle-session enforcement after the existing 30-minute idle limit; it is not asserted as the cause of the gap.

Host `pmset -g log` showed macOS entering Idle Sleep at `2026-12-05 13:22:19` local (11:22:19Z), overlapping the gap, followed by dark-wake/sleep intervals through the event window. Host Python reported a `mach_absolute_time()` monotonic clock that pauses during system sleep. The runner previously used that clock for browser subprocess deadlines, so host suspension could pause the watchdog while wall time continued. This supports an environmental interruption as the explanation for the unexplained interval; it does not establish a platform defect. The original gap has not been reproduced under an awake host, so causal attribution remains **probable environmental interruption, not conclusively reproduced**.

Commit `c5987067d39b66aab5558b4660db7af89b1788e6` adds wall/monotonic discontinuity detection to subprocess and browser supervision, terminates a run on a detected suspension, and reports a specific host-suspension/clock-discontinuity diagnostic. Bounded deadlines remain in place. Live cycles were run under a temporary `caffeinate -i` process to prevent host idle sleep during qualification; no persistent system setting was changed and no application keepalive was added.

Other evidence-supported harness findings:

1. A failed earlier cycle had `camera-platform` restart 9 times with exit 1 and `OIDC discovery is unavailable`; OOMKilled was false. The runner had started the camera service before Authentik discovery was ready even though the provisioner supported bounded `--wait-authentik`. Commit `3dd375458ff187b5fbb552b10f5f44605b6e6c4f` now waits for discovery (300-second provisioner deadline, 330-second outer timeout) before camera startup. This is a test startup-order defect, not evidence of a platform resource defect.
2. One recovery attempt on `3dd3754` stalled at the browser's playback-session request; the collected API 401 had no timestamp and could not distinguish a stale login check from the failed current request. No OOM or browser crash occurred, and recovery passed in all three final cycles. Cause remains **unresolved / not reproduced**, not claimed fixed. Commit `c773eae0cdd5416230cefc3667125ae27bf1b65f` records sanitized API request method, path (without query), start/response time, status, elapsed time, and pending state, then includes recent request traces on recovery failures. This is diagnostic-only and does not change application authentication behavior.
3. During an earlier rapid teardown, project endpoint metadata was inconsistent and the isolation guard failed closed. Cleanup ownership was reconciled and test-owned resources removed; no guard was weakened.

## Environment and resource evidence

- Docker context `desktop-linux`; 8 CPUs; `4,108,632,064` bytes memory; Compose `v5.3.1`.
- Existing unrelated Ollama was left running and untouched; approximately 0% CPU and 15 MiB in observed samples.
- Browser service leaves Docker shared memory at the default 64 MiB. No final-cycle browser crash or OOM evidence was observed. Sampled final cycle 3 browser memory was approximately 563 MiB and virtual camera approximately 187 MiB. Earlier qualified four-viewer samples were approximately 577–757 MiB browser and 184–201 MiB virtual camera. No container was OOM-killed.
- Final run matrices report zero page crashes and zero unexpected browser process disconnects; intentional browser shutdowns are identified separately.

## Acceptance evidence on final source SHA

All four live runs below used clean source SHA `c773eae0cdd5416230cefc3667125ae27bf1b65f`, Docker Compose secure profile, and six passing runtime egress-isolation probes. Each teardown recorded zero owned containers, networks, and volumes.

| Run | Isolated project | Result |
|---|---|---|
| Four-subscriber cycle 1 | `subpilot-20261205182043-d1c8bc50` | PASS |
| Four-subscriber cycle 2 | `subpilot-20261205182810-5bd2af6c` | PASS |
| Four-subscriber cycle 3 | `subpilot-20261205183623-b0ecd16f` | PASS |
| Single-subscriber baseline | `subpilot-20261205184451-a5f76e80` | PASS |

Each four-subscriber cycle passed four distinct authenticated viewers and concurrent camera feeds, at least 60 seconds of advancing video, two successful renewals per subscriber, five stop/restart rounds per viewer, cross-tenant denial, logout revocation and subsequent login, camera interruption/recovery with unaffected viewer continuity, persistent sessions and protected playback after platform restart, and zero orphaned MediaMTX readers. Browser cases exited zero. The dedicated baseline passed authentication, owned-camera listing, cross-tenant denial, publisher readiness, protected playback, 60-second frame progression, two renewals, logout revocation, and reader cleanup. `BLOCKED` in each run's aggregate matrix means that a different invocation's criteria were not selected; it is not counted as a failure or a pass.

Sanitized results are preserved privately under `/private/tmp/NEX-SUB-INTEGRATION-001-final-cycle{1,2,3}-20261205.json` and `/private/tmp/NEX-SUB-INTEGRATION-001-single-baseline-20261205.json`. Historical sanitized gap and failed-run artifacts are also retained privately. They are not committed because runtime diagnostics may include ephemeral identifiers. The interrupted original result was copied before acceptance runs.

## Validation and publication gates

The runner's final four-subscriber runs executed the Go unit stage and observer authorization gate successfully. Earlier checks included 95 Python security/runner tests, six subscriber browser contract tests, and Python compilation. GitHub Actions run [47556448375](https://github.com/rupesh007/techmind_project_docker_space/actions/runs/47556448375) completed successfully against exact PR head `e9635b136a851d662fc2b408e1e1749e79ae8b96`. Go checks, Go race tests, Docker Compose configuration, and Reverse-audio MediaMTX integration all passed. Scheduled nightly workspace tests were skipped and are not independently qualified. Source-branch run `47502153981` is historical and is not used as integration evidence.

| Gate | Status |
|---|---|
| Architecture/security review | PASS, no P0/P1 finding |
| Six-network runtime egress guard | PASS in all four final runs |
| Single-subscriber live baseline | PASS on `c773eae` |
| Three consecutive four-subscriber cycles | PASS on `c773eae` |
| Current main and integration refs | PASS (`4e0b9bce1a401482555c2135d16e1929409d14c3` / `e9635b136a851d662fc2b408e1e1749e79ae8b96`) |
| PR #9 state | PASS: open, draft, unmerged, mergeable against current main; no submitted reviews or unresolved review threads |
| Live acceptance | PASS: single-subscriber baseline plus three consecutive four-subscriber cycles on `c773eae0cdd5416230cefc3667125ae27bf1b65f` |
| Six-network runtime egress isolation | PASS in all four live runs |
| Exact-head ordinary CI | PASS: run `47556448375` on `e9635b136a851d662fc2b408e1e1749e79ae8b96`; four required jobs passed |
| Scheduled nightly workspace tests | SKIPPED; not independently qualified |
| Post-qualification changes | Documentation only: `reports/engineering/tasks/NEX-SUB-INTEGRATION-001.md` |
| Designated reporting branch publication | PASS: `codex/sub-pilot-02b-reliability-001-report`; remote report readback verified |

## Residual risks and limitations

- The original Chromium crash was not conclusively diagnosed. Final acceptance observed no browser page crashes or unexpected process disconnects, but that does not establish the original crash's cause.
- The isolated recovery stall was not reproduced during final acceptance and remains unresolved; API request diagnostics now make a recurrence easier to distinguish.
- Scheduled nightly workspace checks were skipped by ordinary CI and have not been independently qualified as a scheduled run.
- Physical ODM hardware integration remains pending; this qualification covers the simulated virtual-camera lab only.
- Four simulated subscribers demonstrate the stated acceptance scenario, not production-scale capacity.
- The original 37-minute event gap remains a probable host-suspension interruption rather than a conclusively reproduced cause; its subsequent 401 is expected enforcement of the unchanged idle-session limit.

## Final recommendation

Recommend **READY FOR MERGE** after independent review and Product-owner approval. Do not merge without that explicit approval. The live-qualified executable SHA is `c773eae0cdd5416230cefc3667125ae27bf1b65f`; CI run `47556448375` passed on exact integration head `e9635b136a851d662fc2b408e1e1749e79ae8b96`. Any final documentation-only commit after that head must receive ordinary CI; its final SHA and run are recorded in the PR description rather than by another report edit. No platform root cause is claimed for the original event gap or unreproduced recovery stall.
