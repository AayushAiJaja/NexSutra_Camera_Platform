# NEX-CAM-AGENT-CODEC-FIX-001 — Unified codec propagation

**Disposition: implementation and focused regression checks PASS; synthetic runtime acceptance PARTIAL / FAIL at publisher readiness.** This does not establish pilot, product, or release qualification.

## Source identity and diagnosis

- Product/task parent: `e1ca86e0d53caa1a6cd883ca572d054d4f7f0dfa` (PR #3 head; remained open and unchanged during this task).
- Instruction commit: `92c9e9bc7b6e30f704cfa130f08c47988742ede0`, parented by the specified parent commit.
- Implementation candidate used for runtime: `180f4450274d439d65e46cbaaa78ac34071acec1`.
- Final documentation/evidence head is the published PR head confirmed by GitHub readback and recorded in the task handoff.

The prior exact-candidate run (`NEX-CAM-PILOT-SLICE-001` run 003) showed both unified agents exiting with `mock SDK source requires the development-only H.264 opt-in`. Inspection confirmed `runUnified()` built `cameralink.AgentConfig` without `VideoCodec`, while the existing `NewAgent` uses an unset VP8 default, rejects unsupported codecs and non-development H.264, and requires H.264 for `mock-sdk`. The Compose fixture supplied `CAMERA_VIDEO_CODEC=h264`, but unified mode discarded it. This task carries that setting into the config builder used directly by `runUnified()`. No codec policy, auth, grant, media relay, Compose, legacy-agent, or production behavior changed.

## Implementation and regression checks

The minimal code change extracts the existing unified media-agent config construction into `unifiedMediaAgentConfig(...)`, adds `VideoCodec: os.Getenv("CAMERA_VIDEO_CODEC")`, and leaves the existing `NewAgent` validation/defaulting authoritative. Regression tests exercise the same builder used by `runUnified()` and feed the result to `NewAgent`:

| Check | Result |
|---|---|
| Unset codec preserves empty config input and NewAgent’s existing VP8 default | PASS |
| Explicit VP8 accepted | PASS |
| Explicit H.264 accepted for development synthetic source | PASS |
| H.264 rejected outside development | PASS |
| Unsupported H.265 rejected by existing codec validation | PASS |
| H.264 file source rejected | PASS |
| H.264 mock SDK opt-in accepted; VP8 mock SDK remains rejected | PASS |

Before-fix evidence is the prior run 003 at parent PR #3 head: both agents logged the mock SDK opt-in error. After-fix focused command:

```text
go test -count=1 -p 1 ./cmd/camera-device-agent ./internal/camera/signaling
ok isp_management_abstraction/cmd/camera-device-agent 0.004s
ok isp_management_abstraction/internal/camera/signaling 2.808s
```

The command ran in a disposable, resource-limited Go 1.25 Alpine container with task-local module/build cache. `gofmt` and `git diff --check` passed. `go vet -p 1 ./cmd/camera-device-agent ./internal/camera/signaling` passed with no diagnostics. The runtime Compose build also compiled the implementation candidate’s platform, device-agent and signaling binaries successfully.

## Synthetic runtime acceptance

Command:

```text
python3 -B scripts/run-camera-odm-emu-acceptance.py --evidence-dir <absolute-repository-path>/docs/camera-platform/evidence/NEX-CAM-AGENT-CODEC-FIX-001/odm-emu-run-001
```

Candidate was clean at `180f4450274d439d65e46cbaaa78ac34071acec1`. The runner used the inherited corrected Compose fixture (both agents explicitly unified); the Compose file SHA-256 was `6e86a799d0c5bfca8d4c4a4d5e3b703c978a8c0c7fc876ccf4e7b941d7d90a65`.

| Gate | Result | Observation |
|---|---|---|
| Build and platform/signaling/media readiness | PASS | All five local images built; all services, including both agent services, reported healthy. |
| Independent authenticated device connectivity | PASS | Browser oracle observed each camera’s `device_connectivity=ONLINE`; both independent signaling status endpoints reached online. |
| Control endpoint transport | PARTIAL PASS | `get_status`, `get_capabilities`, and `start_stream` POSTs for both cameras returned HTTP 200. The existing browser helper does not assert the command response’s semantic `success` field, so this is not a claim that `start_stream` succeeded. |
| Independent MediaMTX publisher sessions | FAIL | Browser oracle timed out after 20 seconds waiting for Camera A’s active publisher session. |
| Actual decoded H.264 playback / advancing frames | NOT RUN | The runner did not reach browser grant/playback checks because publisher readiness failed. |
| Revoke, stop/restart and WSS reconnect isolation checks | NOT RUN | The runner stopped at publisher readiness. |
| Secure subscriber OIDC/BFF or canonical A05/A06 | OUT OF SCOPE / NOT RUN | The reused development fixture harness does not implement these gates; no inference is made. |

This is a distinct runtime blocker after codec propagation. The run proves authenticated connectivity and online WSS status but does not establish that the stream-start command semantically succeeded or identify why no publisher appeared. The next scoped task should diagnose and fix the `start_stream` → WebRTC RTP → WHIP/MediaMTX publisher transition, preserve terminal error details, and make the existing runner assert command success before advancing. Do not widen this task or call the missing publisher a codec-policy failure.

## Resource preflight and cleanup

Host: Apple Silicon ARM64 macOS, 8 GiB RAM. Docker Desktop 4.83, Engine 29.6.2, Docker VM 8 CPUs / 4,108,630,464 bytes RAM, Compose 5.3.1; Python 3.15.2, OpenSSL 4.1.0, Go 1.25 Alpine. Before runtime, memory pressure reported 32% free and swap had 1,182 MiB free; host disk had 27 GiB free. Docker reported 26.83 GB images, 1.597 GB containers, 9.886 GB volumes and 23.48 GB build cache before this task’s toolchain pull/build. No global prune was run. Existing `ollama` was the sole unrelated running container and was untouched. Peak CPU/RAM during the short acceptance was not sampled; post-run host disk remained 27 GiB free.

Run project `camodm76b25fe02552` used internal networks, synthetic disposable credentials/certificates, no published host ports, and had no Docker socket or CA signing key mounted; four distinct TLS leaf keys were reported. Exact project-label queries after exit returned no task containers, networks or volumes. The cleanup receipt confirms removed containers/networks and certificates/credentials. It does **not** attest graceful agent shutdown before teardown or a positive agent-log secret scan (`agents_stopped_before_teardown=false`, `agent_logs_secret_scan_clear=false`); these remain evidence limitations. The runner-produced Compose logs are redacted; raw environment and certificates were not committed.

## Image identities

Manifest list digests from run build output: camera agent A `sha256:8d74f80932666402361847c8d2b97720fceb2bde249bec3b0fba28024c7273a5`; camera agent B `sha256:b951045fc515209888b3a91ab0c4ced0272b074f535ab8378c808af633125800`; platform `sha256:179ae44ef9808cd9aac1350e0124ecb4a9f525df0f9abbfbc1ca551350ec9d9c`; signaling `sha256:48dbbbaf7eb6a3ec02715588c2d9b7d392faff6c196a926993b4b56adbdf555b`; browser `sha256:9cc99cf51ead755dd1573e9d7826976c222b02ee12060ec9549d92760be498df`; MediaMTX `sha256:00ef3d1a243f3769ca36769b47df241a0c269c83a7735005b817505c49adb651`; NGINX `sha256:5616878291a2eed594aee8db4dade5878cf7edcb475e59193904b198d9b830de`. Build bases: Go `golang:1.25-alpine@sha256:1ae0735f00daffa3aaf1363a5184c0d2dc55c78e3db4ec70241cdac97bf84b59`, Playwright `mcr.microsoft.com/playwright/python:v1.60.0-noble@sha256:8ff591d613b01c884cc488339ed4318b4513eaf0c57a164a878ba49e70e3f384`, distroless `gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab`.

## Reviews, blockers and next steps

Independent architecture/security review confirmed the change only carries the existing environment value to the same `NewAgent` validation path, preserving defaults, H.264 restrictions, unsupported codec rejection, and the legacy path. It found no security or architecture blocker and confirmed that the publisher failure, lack of decoded playback, and cleanup-attestation gaps are accurately bounded.

Independent verification review confirmed the tests exercise the production config builder plus `NewAgent`, the candidate/Compose identities are separately stated, and runtime reporting does not infer command semantic success or playback from HTTP 200. It found no case-accounting or evidence blocker.

No security restriction was changed. No owner decision was approved, migration obligation closed, CI enabled, or prior PR modified.

Remaining blockers: publisher readiness and decoded playback; task-runner omission of semantic command outcome evidence; broader subscriber and canonical acceptance remain open under separate scopes. Recommended immediate follow-up is the scoped publisher-transition diagnosis/fix above, then rerun this exact two-camera browser oracle before taking up subscriber acceptance.
