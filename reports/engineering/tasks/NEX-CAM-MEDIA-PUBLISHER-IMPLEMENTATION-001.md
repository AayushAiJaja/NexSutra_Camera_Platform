# NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001 — Phase B report

**Revision:** 1.0 approved specification, executed after owner-authorized Phase B resumption
**Execution branch:** `codex/nex-cam-media-publisher-implementation-001`
**Integrated instruction baseline:** `aba792888f4b25ddc9ba9e7ff61906cf130e6d60`
**Accepted containment ancestor:** `013e597f935d94e568b47d0e3c93382399c6e6a3`
**Current status (2026-12-14): BLOCKED / NOT QUALIFIED pending owner acceptance.** The run-005 and run-004 discrepancies described in this historical report were reconciled in the dependency-remediation work. The exact Phase B candidate passed two-camera runtime acceptance; production/default and Phase B images scanned with zero Trivy findings after Go remediation. The Alpine virtual-device image findings were subsequently remediated and the exact rebuilt images have zero Trivy findings. The bounded FFmpeg advisory inventory and independent reviews are complete; D02 is complete within the owner-approved scope, with feature-level residual exposure documented. D03 authorizes a blocked stacked draft PR marked DO NOT MERGE. This does not claim pilot, production, physical-camera, release, OIDC/BFF, canonical A05/A06 or VVR qualification.

## Summary

Implemented an explicit ARM64-capable `acceptance` target for the camera-agent image. Only the two synthetic agents in `docker-compose.odm-emu-acceptance.yml` select it. The default target and production Compose continue to use the unchanged distroless nonroot runtime without FFmpeg. The acceptance target copies the pinned static FFmpeg binary and its bundled documentation/version manifest; it adds no shell, package manager, credentials or runtime configuration changes.

The original two-camera synthetic acceptance passed on the integrated branch. Both agents authenticated and came online, their `start_stream` results were semantically `COMPLETED`, independent MediaMTX publishing paths were active, signaling RTP counters advanced, and authorized WHEP readers decoded H.264 at each configured resolution. Existing denial, revocation, stop/restart, WSS reconnect, independent-camera continuity and cleanup checks passed.

The initial Docker Scout scan attempt could not run because its CLI required unavailable Docker ID authentication and returned no findings. The owner authorized Trivy in commit `a8206584108f283ab645371f1a1500810d3ba827`, without changing the security criteria. Trivy 0.77.0 was obtained from its official immutable release and signature-verified. Its vulnerability database was successfully retrieved and fresh at scan time. The scan found 66 vulnerabilities: 2 Critical, 23 High, 27 Medium, 1 Low, and 13 Unknown; all had fixed-version metadata, with no unfixed findings. The Critical and High findings are material unresolved findings under the unchanged security criteria. Publication is stopped for owner direction. The scan result's image config ID also differs from the previously recorded run-004 local image ID, and Docker daemon readback was unavailable to resolve that discrepancy. No pilot or release qualification is claimed.

## Change set

- `Dockerfile.camera-device-agent`: pinned `mwader/static-ffmpeg` as a source stage; retained the existing distroless nonroot production stage; added an acceptance stage with `/ffmpeg`, bundled docs and `versions.json`; ended with an empty `default` stage inheriting production.
- `docker-compose.odm-emu-acceptance.yml`: both synthetic camera agents explicitly build target `acceptance`.
- `scripts/run-camera-odm-emu-browser-acceptance.py`: added a bounded assertion and sanitized evidence record that each signaling video RTP packet counter advances after media starts. Existing acceptance criteria were preserved and made more directly auditable.
- `internal/camera/signaling/video_source_h264_test.go`: added negative startup coverage for missing and invalid FFmpeg executables; failed startup retains no child command, emits no frame and closes cleanly.
- `scripts/tests/test_camera_device_agent_image_targets.py`: added production/acceptance boundary checks and a mutation that proves the check rejects FFmpeg copied into the implicit default target.

No product signaling, authentication, subscriber authorization, codec policy, RTSP publishing, accepted containment, or production source behavior was changed.

## Dependency provenance and license

The acceptance target uses `mwader/static-ffmpeg@sha256:f5d100184884eb3e82b0eb14bb5ebf98da99826ac824989720297fb9ef21c822`, upstream tag `9.0.2-1`, resolved to upstream repository commit `a6e07cb2da57b29dc45a4b932dd6a5c07740efc9`. The artifact manifest advertises `linux/arm64` and `linux/amd64`; the ARM64 child digest is `sha256:a4207247c686fbe1753039214d04df2dc5be2ecd9aa233a122912aa31984d67c`. The upstream build source identifies FFmpeg 9.0.2 source archive SHA-256 `ee80a25a5621df84498cef46917be87eab3b4f01951e85c2c7cbe5c94914ee70`, with `--enable-gpl`, `--enable-version3`, `--enable-libx264`, static linking, and libx264 source commit `b35605ace3ddf7c1a5d67a2eb553f034aef41d55`.

The exact ARM64 FFmpeg binary extracted from the pinned artifact hashes to `fd63f670fb1ad8a9ce069bbdf01ffcba5de9b3a33531c220df139b3c1a8f7b0a`. `ffmpeg -version`, `ffmpeg -L`, and `ffmpeg -hide_banner -encoders` confirmed version 9.0.2, GPL version 3 or later, and `libx264` availability. The image was built and run as uid 65532 on ARM64 with no network, a read-only root filesystem, dropped capabilities, and `no-new-privileges`. The acceptance image includes the upstream docs and version manifest. The owner authorized GPL-licensed FFmpeg/libx264 for internal synthetic acceptance and prohibited external distribution; do not distribute the acceptance image. Reassess notices and corresponding-source duties before any conveyance or broader use.

Exact image IDs, provenance, runtime checks, and scan status are in [`dependency-provenance.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/dependency-provenance.json) and [`image-verification.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/image-verification.json).

## Verification results

| Check | Result | Evidence |
|---|---|---|
| ARM64 default and acceptance image builds | PASS | `image-verification.json` |
| Default production target stays nonroot and FFmpeg-free | PASS | Default image id `sha256:5e76989641a079eb0faee860f93f5caed083faf8808aba83261630369df55ab5`; restricted attempt to execute `/usr/local/bin/ffmpeg` returned exit 127 because the path is absent |
| Acceptance target FFmpeg execution, GPL report and libx264 encoder | PASS | `dependency-provenance.json`, `image-verification.json` |
| Image target and mutation unit tests | PASS | `test-results.json` |
| Go FFmpeg command and signaling packages, including negative source startup | PASS | [`focused-go-tests.log`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/focused-go-tests.log), `test-results.json` |
| Acceptance runner Python regression tests | PASS | `test-results.json` |
| Trivy vulnerability scan | BLOCKED | [`run-005/scan-summary.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-005/scan-summary.json), [`run-005/trivy-results.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-005/trivy-results.json); 66 findings including 2 Critical and 23 High; stop for owner direction |
| Authenticated independent synthetic agents and semantic start-stream results | PASS | [`command-results.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/command-results.json) |
| Independent MediaMTX publishers and advancing RTP counters | PASS | [`full-acceptance.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/full-acceptance.json) |
| Authorized H.264 browser playback | PASS | Camera A: 111 decoded frames at 320x240; Camera B: 50 decoded frames at 480x270; same `full-acceptance.json` |
| Authorization denial, active grant revocation, stop/restart, reconnect and isolation | PASS | `full-acceptance.json` |
| Graceful stop, log secret scan and runtime cleanup | PASS | [`agents-stopped.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/agents-stopped.json), [`cleanup.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/cleanup.json), [`post-teardown-inventory.json`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-004/post-teardown-inventory.json) |

The integrated acceptance remained on its existing 20-second publisher-readiness bound. It used isolated internal networks, no published ports and no Docker socket mount. The runner gracefully stopped both agents, captured redacted agent logs, and removed the task project containers and networks. Post-teardown inventory recorded empty container and network results. The pre-teardown service snapshot is retained separately and is not the final resource inventory.

An initial focused Go invocation mounted `ffmpeg` without `ffprobe`, causing the file-media test setup to fail before its helper process ran. The environment was corrected to mount both binaries from the same immutable artifact; the complete FFmpeg command and signaling package rerun passed. This was a test-container setup issue, not a product defect.

## Resource preflight and usage

The MacBook is Apple Silicon ARM64 with 8 GiB host RAM; Docker Desktop reported ARM64, 8 CPUs and 4,108,632,064 bytes for its VM. Before the final acceptance rerun, host memory pressure reported 31% free, disk reported 23 GiB available, and only the unrelated pre-existing `ollama` container was running. During the browser phase, the highest sampled browser-container usage was approximately 1.15 GiB on the earlier run; the later monitored sample was 326 MiB, with overall host free memory remaining about 31%. Go tests ran serially (`-p 1 -parallel 1`) in a read-only ARM64 container with bounded tmpfs storage. No global prune or unrelated container stop was performed.

## Independent reviews

At that earlier report revision, architecture/security and verification reviews covered implementation/runtime evidence only; the then-new Trivy scan was not reviewed and publication was blocked. The subsequent dependency remediation, Alpine scans, identity reconciliation and D05 final security/verification reviews are recorded in the later remediation and closure reports linked below. The earlier review record remains at [`review-findings.md`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/review-findings.md).

Verification review confirmed the integrated two-agent/browser evidence and likewise requested exact identities, test results and post-teardown evidence; those artifacts are now present. Final review status is recorded in [`review-findings.md`](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/review-findings.md).

## Superseding FFmpeg security status — run-011

The original FFmpeg scan and identity statements above record the earlier pre-remediation state; subsequent dependency remediation and run-009/010 evidence supersede those statuses. The pinned acceptance-only FFmpeg artifact remains unchanged. The final bounded security inventory reviewed the official FFmpeg Security page's complete 9.0 section and assessed two additional concrete version-matching leads it surfaced. The five prior leads and both additional leads are all not triggered by the fixed synthetic-only invocation, while vulnerable features remain in the binary. Independent architecture/security and verification reviews PASS. This supports continued use only within the exact generated `lavfi testsrc2` to libx264 `h264 pipe:1` path. See the [run-011 inventory record](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/ffmpeg-security-inventory.md) and [final review findings](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/final-review-findings.md). It is not a binary-wide clean claim or qualification of arbitrary media input. Owner acceptance remains pending; the stacked draft PR remains blocked and must not be merged.

## Current blockers and acceptance boundary

The earlier scan/image-identity blockers in this section were superseded by run-009 remediation and exact image-bound verification; the original scan records remain historical evidence. The run-011 FFmpeg assessment is complete with bounded scope and has passed independent architecture/security and verification review. No execution blocker remains for this assessment. The draft PR remains **BLOCKED / NOT QUALIFIED / DO NOT MERGE** pending final owner acceptance. Implementation and synthetic acceptance do not establish pilot, production, physical-camera, release, OIDC/BFF, canonical A05/A06, or VVR qualification.

The separate Go RTSP publisher remains independent and untouched. Accepted PR #8 containment remains integrated in ancestry; Phase B did not restore or bypass the disabled virtual-lab publishing path.

## Superseding final security status — 2026-12-14

The original scan and identity statements above record the pre-remediation state. Run-009 and run-010 supersede those statuses while preserving the original evidence. Go module/toolchain remediation and govulncheck source/test/binary scans passed; production/default and Phase B Go/Distroless image scans are zero findings. The exact Phase B two-camera acceptance passed with independent authenticated sessions/publishers and decoded H.264 playback, and the denial, revocation, restart, reconnect and cleanup tests passed. Alpine simulator image findings were closed on new exact image IDs with targeted BusyBox/OpenSSL/zlib upgrades and fresh zero-finding Trivy scans. These simulator images are absent from the Phase B Compose topology; their changes do not invalidate the recorded Phase B runtime image identities.

The pinned static FFmpeg artifact still contains vulnerable features. Run-011 completes D02 within the owner-approved bounded scope: the five prior leads and two additional version-matching leads were assessed against the exact fixed invocation and the full FFmpeg 9.0 section of the captured official inventory was checked. All seven leads have no trigger in this fixed synthetic path, while feature-level exposure remains. The independent reviews accept this assessment with its stated limits; no binary-wide clean claim or residual-risk waiver is made. See [run-011 inventory](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/ffmpeg-security-inventory.md), [run-011 final reviews](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/final-review-findings.md), [dependency remediation status](NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001.md) and [Alpine closure report](NEX-CAM-ALPINE-SECURITY-CLOSURE-001.md).
