# NEX-CAM-PILOT-SLICE-001 — Synthetic pilot slice

**Disposition: INCOMPLETE / BLOCKED.** This is bounded synthetic acceptance evidence, not product, pilot, or release qualification. No owner decision was approved, and no migration obligation was closed.

## Source and execution identity

- Instruction commit: `e1b93f45521b10de067a9b71d952618ce438fffd` on `docs/nex-cam-pilot-slice-001`.
- Product baseline: `893552e009eb16d41634d1d1c86b39cb5fe305f9`.
- Readiness planning reference: PR #2 commit `2640b7252ba96aca7c4cef99d49b7efae3521d43` (unmerged recommendations and owner-decision record; not approvals).
- Execution branch: `codex/nex-cam-pilot-slice-001`.
- Candidate for the successful service startup / failing agent run: instruction commit plus `docker-compose.odm-emu-acceptance.yml` fixture correction; file SHA-256 `6e86a799d0c5bfca8d4c4a4d5e3b703c978a8c0c7fc876ccf4e7b941d7d90a65`.
- Changed only the acceptance Compose fixture: set `CAMERA_AGENT_MODE=unified` for both synthetic agent services. No product source code changed.

## Preflight and isolation

Host is Apple Silicon ARM64 macOS, 8 GiB RAM. Docker Desktop 4.83, Engine 29.6.2, Compose 5.3.1; Docker VM reported 8 CPUs and 3.826 GiB RAM. Python 3.15.2 and OpenSSL 4.1.0. At preflight, host disk had about 30 GiB free; Docker reported about 23.79 GB images, 1.597 GB containers, 9.886 GB volumes and 22.37 GB build cache, so no global prune was run. Memory pressure reported 36% free; swap was 5.12 GiB total with 4.529 GiB used. Only unrelated `ollama` was running and was left untouched. Browser test and base images were cached. Workloads were run sequentially.

The acceptance Compose topology uses unique per-run project labels, synthetic disposable credentials and certificates, internal Docker networks, and no published host ports. Its security inventory reported all networks internal, no published ports, no Docker socket or CA signing key mount, four distinct TLS leaf keys, and separate WSS endpoints. No Authentik service is part of this ODM topology, and no task-scoped subscriber runtime/profile or authorized synthetic subscriber credentials were available to this run. The separate mobile acceptance Compose profile was not used because its wider topology points at stale paths; existing subscriber accounts were not used.

## Attempts and observed results

| Run | Candidate / command | Outcome |
|---|---|---|
| `odm-emu-run-001` | Baseline task candidate; `python3 -B scripts/run-camera-odm-emu-acceptance.py --evidence-dir <relative evidence path>` | Setup stopped before containers: Compose treated the relative browser evidence mount as an undefined named volume. Runner cleanup checks were inconclusive under the unprivileged Docker API call. A subsequent exact project-label inventory found no run-owned container/network. |
| `odm-emu-run-002` | Baseline task candidate; same runner with absolute evidence path | Services built and reported healthy, but browser oracle timed out waiting for Camera A `device_connectivity=ONLINE`. Sanitized logs show both agents idling because the fixture supplied per-agent unified provision variables while the default agent mode is legacy. This is a harness configuration defect. |
| `odm-emu-run-003` | Candidate with the single fixture correction above; same runner with absolute evidence path | Platform, signaling and media services became healthy. Both agents then exited at startup with `mock SDK source requires the development-only H.264 opt-in`. The unified entrypoint does not pass the fixture’s `CAMERA_VIDEO_CODEC=h264` into the signaling agent configuration. This is a product integration defect; task boundary forbids changing product behavior here. Acceptance stopped and the report proposes a separate implementation task. |

Run 003 runner exit status was 1. The runner removed all task project containers and networks and exact project-label inventories afterward returned empty for runs 001–003; the readback is recorded in [`post-run-resource-inventory.md`](../../../docs/camera-platform/evidence/NEX-CAM-PILOT-SLICE-001/post-run-resource-inventory.md). Its cleanup receipt records credentials/certificates removed and no published ports. It also reports `agents_stopped_before_teardown=false` and `agent_logs_secret_scan_clear=false`: the failure path does not gracefully stop/capture agents before teardown or produce a positive scan attestation. Container removal was independently confirmed; the missing graceful-stop and log-scan attestations remain an evidence limitation. `compose-status.json` is a pre-teardown snapshot, not evidence that resources remain running.

### Acceptance gates

| Gate | Result | Evidence / reason |
|---|---|---|
| Synthetic camera-only service build/start/readiness | **PARTIAL PASS** | Run 003 built platform, agents and signaling; platform and signaling became healthy. Both agents exited before enrollment because unified H.264 opt-in is not wired through. No publisher readiness established. |
| Authenticated outbound device connection and publisher | **BLOCKED** | No agent reached authenticated enrollment or publisher startup on corrected fixture candidate. |
| Subscriber OIDC/BFF, tenant-bound claim, list, authorized live view, advancing frames, renewal, stop/logout | **BLOCKED** | No Authentik lab/profile or approved synthetic login credentials; the available root harness uses a development fixture subscriber and is not the secure OIDC/BFF path. No substitution was made. |
| Denial cases: wrong tenant/camera/path, anonymous, expired/replayed grants, direct media bypass, invalid/replayed claim | **NOT RUN** | Secure subscriber stack was unavailable; no denial result inferred. |
| Two viewers, isolated stop/revoke, surviving viewer, restart/reconciliation, DB failure/recovery, revoke latency | **NOT RUN** | Requires subscriber/persistence topology and existing evaluators; no approved latency threshold evidence available. |
| A05 ID-01–08 (canonical live acceptance) | **BLOCKED** | Existing runner does not implement the complete canonical ID inventory; device enrollment did not reach readiness. ID-06 requires separate ownership-claim replay and consumed device-ticket replay observations; neither was run. |
| A06 ID-09–14 (expiry/rotation/reconnect) | **BLOCKED** | Existing runner/evaluator does not provide canonical A06 execution; no cases run. |

Individual canonical identity dispositions (the available runner has no matching canonical per-case evaluator; none are inferred PASS):

| Canonical case | Required behavior summary | Result |
|---|---|---|
| ID-01 | Two independent identity-bound enrollments | BLOCKED |
| ID-02 | Unknown device denied without side effects | NOT RUN |
| ID-03 | Wrong claim denied; peer unaffected | NOT RUN |
| ID-04 | Device/camera identity mismatch denied | NOT RUN |
| ID-05 | Swapped credentials denied | NOT RUN |
| ID-06 | Consumed ownership claim and consumed connection ticket replay independently denied | NOT RUN |
| ID-07 | Malformed input controlled denial before mutation | NOT RUN |
| ID-08 | Unauthorized administration denied without mutation | NOT RUN |
| ID-09 | Expired credential denied | NOT RUN |
| ID-10 | Active expiry invalidates session; barrier-controlled command cannot write after expiry | NOT RUN |
| ID-11 | Expired reconnect denied | NOT RUN |
| ID-12 | Authorized rotation, new credential succeeds, old state invalidated, peer preserved | NOT RUN |
| ID-13 | Rotated-out credential denied | NOT RUN |
| ID-14 | Barrier-controlled rotation/reconnect race accepts only committed credential | NOT RUN |

## Evidence and identities

Evidence is under [`docs/camera-platform/evidence/NEX-CAM-PILOT-SLICE-001/`](../../../docs/camera-platform/evidence/NEX-CAM-PILOT-SLICE-001/). Each run directory contains the runner’s redacted failure/log output, security inventory where available, cleanup receipt and pre-teardown status snapshot. Run 002 logs record both agents idle in legacy mode. Run 003 logs record both unified agents exiting on the H.264 opt-in error. Compose configuration SHA for run 003 is above. The runner built the local service images from the shared source tree; no immutable product commit beyond the task candidate plus this fixture-only change is claimed.

Representative run 003 image manifest-list digests from build output: browser `sha256:53fef072c2a742b91578b5607750197ff4730cca88a0b64f50ac3cfde1c82cd6`, agent A `sha256:75e6a6240a8b60da66d06d789e2debf9c2432b9314bfc4a880dcdd765d992edb`, agent B `sha256:70efdee7463c43f1f4e341cbafc3ecb5bbdd84ce06087289ca9c7310abed2663`, platform `sha256:0e273a03f80e59e02ce0b6b69b7256400917fcf79b4520922e53483e4ff96c52`, signaling `sha256:45ee000be7e41a33dab4ca5477a2fdb81efeebfb247ba6d8452804f6909f6c37`. Shared images: MediaMTX `sha256:00ef3d1a243f3769ca36769b47df241a0c269c83a7735005b817505c49adb651`, NGINX `sha256:5616878291a2eed594aee8db4dade5878cf7edcb475e59193904b198d9b830de`. Browser base was `mcr.microsoft.com/playwright/python:v1.60.0-noble@sha256:8ff591d613b01c884cc488339ed4318b4513eaf0c57a164a878ba49e70e3f384`; Go build base `golang:1.25-alpine@sha256:1ae0735f00daffa3aaf1363a5184c0d2dc55c78e3db4ec70241cdac97bf84b59`.

Peak container/host memory and CPU were not sampled during the short run. After cleanup, host `/` had about 27 GiB free. No task-owned containers or networks remained. No test-owned volume was created. Existing `ollama` was not stopped or modified.

## Findings and next work

1. **Implementation task (immediate):** pass the explicit development H.264 codec selection through the unified camera-device-agent `AgentConfig` (preserving the VP8 default and development-only H.264 restriction), add a focused regression check, and rerun the corrected synthetic acceptance candidate. This is a product change and is outside this task.
2. Then run the existing secure subscriber OIDC/BFF slice when a task-scoped Authentik profile and synthetic credentials are available; avoid rebuilding the full 003A harness as a prerequisite for that first slice.
3. Keep canonical A05/A06 ID execution, persistent DB lifecycle, revoke threshold qualification, and remaining 003A gates open until their own evaluators and evidence exist.

Owner decisions OD-03, OD-06, OD-12 and OD-21 remain unapproved. No numeric revoke bound or audit policy is selected here. G3/G5 remain partial, G4 remains deferred, VVR remains draft, and open migration/backlog obligations remain open.

## Independent reviews and publication

An independent architecture/security reviewer confirmed the unified-agent codec diagnosis against `runUnified()` and `NewAgent`, found no security control weakened by the fixture change, and agreed that the scope/result interpretation and security inventory support the stated partial/blocked outcomes. The reviewer asked for precision about Authentik availability; the wording above now distinguishes the ODM topology from a separate unusable mobile profile. The reviewer also confirmed that cleanup flags do not attest graceful stop or log-scan clearance.

An independent verification reviewer confirmed that A05/A06 dispositions account for every case, ID-06 names both distinct replay observations, and no PASS is inferred. The reviewer requested a captured post-run readback for run 001; the exact project-label inventory is now included in the evidence directory above. No other material verification finding was raised.

Independent verification review is in progress and its final findings will be appended before publication. Documentation and link validation, `git diff --check`, branch commit/push and draft PR readback will be recorded in the PR and final handoff. No hosted CI is enabled or dispatched; no PR is to be merged.
