# NEX-CAM-MEDIA-PUBLISHER-FIX-001 — Phase A diagnosis

**Disposition:** harness semantic-result correction PASS; synthetic `start_stream` FAIL; product correction proposed, not implemented. This does not establish pilot, product or release qualification.

## Baseline and framework

- Product origin: `https://github.com/rupesh007/NexSutra_Camera_Platform.git`.
- Instruction branch/commit: `docs/nex-cam-media-publisher-fix-001` / `65f6407f75168f50fd17a256fc2a079424fe279a`; task branch: `codex/nex-cam-media-publisher-fix-001`, created from that commit.
- Product implementation parent: `6b74785ff0987db5a7953e17f6c5010e57dcbdda` (accepted scoped codec result, still unmerged on PR #4).
- NEAF read-only checkout: tag `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`. Remote operational tags observed: `.1` and `.2`; no later operational tag was found. Approved revision was not changed.
- Applied pinned NEAF skills: specification, architecture-design, git-isolation, linux, docker, secure-engineering, software-verification and reliability-recovery. The lifecycle and assignment/evidence-report/acceptance-record templates were consulted. NEAF remained a procedural reference; it was not modified or used as a runtime dependency.
- Prior pilot slice and codec-fix reports/evidence were inspected. The codec-fix report documented HTTP 200 transport results followed by a publisher timeout and explicitly noted that semantic command results were not asserted.

## Diagnosis and complete path

The exercised path is the unified device agent's connectivity session and lab command bridge, then its local media command, the agent's synthetic H.264 source, camera IF-015C WebRTC, the server-side Pion RTP receiver, IF-016 WHIP, MediaMTX publisher, WHEP browser reader and decoded frames.

The confirmed root cause is a missing FFmpeg runtime dependency in the acceptance agent image. The acceptance selects `VIRTUAL_CAMERA_MEDIA_SOURCE=mock-sdk`; the mock SDK creates the synthetic H.264 source in `internal/camera/signaling/video_source_h264.go`, which invokes external `ffmpeg` to produce encoded access units. [`Dockerfile.camera-device-agent`](../../../Dockerfile.camera-device-agent) uses a distroless static runtime and copies only `/camera-device-agent`. The Compose agent mounts only the private CA certificate. On the reproduced run, `start_stream` returned HTTP 200 but the correlated connectivity result was `accepted=true`, `execution.state=FAILED`, error `COMMAND_FAILED` / `stream could not be started`; status reported `stream_state=FAILED`, `stream_error=media source failed`. Source counters remained zero and no MediaMTX publisher existed. Thus the failure occurs during local source startup before RTP/WHIP, rather than at WHIP authentication or MediaMTX path setup. No defect was found in the relay or MediaMTX path.

The underlying process-start error is deliberately sanitized by existing agent code and is not exposed as raw text. The diagnosis follows from the selected source's explicit external `ffmpeg` invocation, the complete agent runtime image recipe and mounts, and the semantic failure/state/counter evidence. It does not rely on unsanitized stderr or infer a WHIP failure.

At diagnostic capture time, the connectivity heartbeat snapshot still reported `STOPPED` while the signaling server reported `FAILED` / `media source failed`. The correlated `start_stream` execution result and signaling state establish the failure; this snapshot timing difference is recorded as an observation and is not treated as a second confirmed root cause.

## Phase A harness correction

The browser helper previously treated HTTP 200 as command success. Phase A added a shared standard-library oracle and focused tests. It now validates matching `request_id`, boolean `accepted`, `execution.state`, and, for `start_stream`, a `STREAMING` state result. It distinguishes HTTP/transport failure, malformed/correlation failure, semantic rejection, and publisher readiness timeout. Rejection evidence retains bounded safe error code/message. All 12 focused tests passed; the targeted mutation changes a completed response to failed and the oracle rejects it. A publisher-timeout diagnostic also retains the actual `start_stream` request ID.

The first oracle iteration expected the direct IF-015C command-response schema. Its run showed that this acceptance uses the IF-015B connectivity bridge result envelope instead. The helper was corrected to validate the actual `accepted` / `execution.state` shape; run 001 is retained to make that harness iteration traceable and is not counted as product evidence.

Failure diagnostics now correlate the terminal command request with device connectivity, signaling state and packet counters, and a bounded publisher inventory. Failure cleanup now attempts graceful stop of both task-owned agents, captures their separate redacted logs, checks generated-secret leakage, and records the agent exit state before Compose teardown. Compose service inventories are sanitized to omit project labels and host paths.

## Acceptance outcomes

Focused command: `python3 -B -m unittest scripts.tests.test_camera_odm_emu_acceptance_runner -v` (12 tests). Runtime reproduction command: `python3 -B scripts/run-camera-odm-emu-acceptance.py --evidence-dir <absolute-repository-path>/docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-FIX-001/run-002`. Run 001 used the same command with `run-001` as its evidence directory.

| Gate | Result | Evidence |
|---|---|---|
| Focused harness tests, including HTTP 200 semantic rejection, request correlation, inventory sanitization, timeout correlation and targeted mutation | PASS (12 tests) | `scripts/tests/test_camera_odm_emu_acceptance_runner.py` |
| Internal isolated networks, no published host ports, distinct TLS leaves, no Docker socket/CA key mounts | PASS | `run-002/compose-security.json` |
| Both camera-agent processes started | PASS | `run-002/agent-logs.redacted.txt` |
| Camera A authenticated connectivity and signaling session | PASS | `run-002/runtime-diagnostics.json` |
| Camera A `get_status`, `get_capabilities` semantic results | PASS | `run-002/command-results.json` |
| Camera A `start_stream` semantic success | FAIL | HTTP 200; matching request ID; `accepted=true`; `execution.state=FAILED`; `COMMAND_FAILED` |
| Camera A source state and media counters | FAIL | `FAILED` / `media source failed`; video/audio packet counts 0 |
| Independent MediaMTX publishers | FAIL | publisher inventory empty at failure |
| Camera B command and authenticated signaling status in this run | NOT RUN | execution stopped after Camera A terminal command failure |
| Decoded browser playback, authorization denial, revoke, restart/reconnect | NOT RUN | blocked by failed source start |
| Security qualification/OIDC/BFF or canonical A05/A06 | OUT OF SCOPE / NOT RUN | no inference from this synthetic harness |

## Proposed product correction and acceptance plan

The proposed correction is an acceptance-only camera-agent image target that adds a static, immutable, version- and digest-pinned FFmpeg executable for the synthetic/mock-SDK source while leaving the default/production image free of FFmpeg. Keep invocation limited to the existing synthetic source, preserve codec defaults and development restrictions, record provenance/license, and do not expose credentials to the process. Alternatives and tradeoffs are documented in the proposed spec. No product files were changed in Phase A.

The exact proposed implementation, affected interfaces, risks, source/image tests, command semantics, publisher/frame oracles and approval boundary are in [`NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001.md`](../../../docs/camera-platform/tasks/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001.md). Phase B is blocked until the owner approves that exact revision. If no suitable immutable FFmpeg artifact and license can be established, the proposal requires owner direction rather than an unreviewed dependency choice.

## Resource preflight and cleanup

Preflight: host 8 GiB; host memory free 33%; swap free 568 MiB; filesystem free 27 GiB; Docker VM 8 CPUs / 4,108,632,064 bytes RAM; Docker 29.6.2. Only unrelated `ollama` was running and remained untouched. The two serial Compose runs rebuilt Go images; Go build steps took about 74 seconds on run 002. Post-run host memory free was 34%, filesystem free 25 GiB, and the only running container remained `ollama`. Docker resource totals after the run: 225 images / 26.85 GB, 24 containers / 1.597 GB, 18 volumes / 9.886 GB, build cache 25.14 GB. No prune was run. Peak per-process CPU/RAM was not sampled. Exact built agent image IDs and product blob IDs are in [`source-identities.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-FIX-001/source-identities.json).

Both runs record containers and networks removed, credentials/certificates removed, both agents gracefully stopped before teardown, and a clear scan of redacted agent logs. No task-owned runtime resources remain.

## Reviews, blockers and next action

Independent architecture/security and verification reviews found no blocker to Phase A publication. Architecture/security recommended confining FFmpeg to an acceptance-only image, binding immutable artifact provenance/license before Phase B, and avoiding production image expansion; the proposed spec was revised accordingly. Verification confirmed the actual connectivity bridge envelope and evidence, and identified/closed the timeout-correlation oracle and unsupported agent-health claim. Reviewer findings and disposition are recorded in [`review-findings.md`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-FIX-001/review-findings.md).

Blocker: missing FFmpeg executable causes synthetic source startup failure, preventing all publisher and browser gates. No owner decision is accepted on their behalf. Recommended immediate action is owner review of proposed specification revision 1.0; only after approval should Phase B implement and verify the image dependency correction.
