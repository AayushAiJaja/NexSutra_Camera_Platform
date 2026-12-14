# NEX-CAM-RTSP-CREDENTIAL-ISOLATION-001 — diagnosis and stop report

**Disposition:** implementation is **BLOCKED** at the specification's secure-mechanism gate. No product source was changed. A supported correction cannot be completed within the current subprocess architecture without selecting a new credential transport, publisher implementation or trust boundary. This report presents alternatives for owner direction; it does not resume Phase B.

## Baseline and authority

- Product repository: `rupesh007/NexSutra_Camera_Platform`.
- Parent baseline: `7966f3764b5a31e340d549825f5b85d5d87803e6` (exact expected parent of instruction commit).
- Instruction commit: `60159c73e62a5bc5f3566d7bee31e6533f27cf71`.
- Execution branch: `codex/nex-cam-rtsp-credential-isolation-001`, created at the exact instruction commit.
- NEAF read-only checkout: `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`; clean and unchanged.
- Paused Phase B branch remains at `46ecf7e7f3b26fd256c40d8bffff317e0cfe1214`; PR #6 remains its separate parent correction. No existing branch was reset, rewritten or modified.
- The applicable NEAF skills read were specification, architecture-design, git-isolation, linux, docker, secure-engineering, software-verification and reliability-recovery. Lifecycle and assignment/report/acceptance templates were consulted.

## Confirmed exposure and controls

`Manager.Start` builds the configured RTSP path, inserts `MEDIAMTX_PUBLISHER_USERNAME` and `MEDIAMTX_PUBLISHER_PASSWORD` as URL user-info, and passes the resulting URL to the process factory. `launchFFmpeg` appends that URL as the final FFmpeg argument. This exposes the configured publisher credentials through child process arguments. PR #6's `ffmpegcmd.CommandContext` gives the child an explicitly empty environment, so credentials are not inherited by the FFmpeg child environment through this path. This task did not launch a process with sentinel values; no real or synthetic credential values were used or recorded.

The service itself receives the publisher credential pair through its Compose environment. MediaMTX uses `authMethod: http`; the application callback checks the exact configured publisher username/password and calls `AllowsPublishPath` before accepting `action=publish`. Existing unit tests cover valid publisher credentials and reject a wrong credential, an unmapped path and a subscriber bearer token. No authentication or path authorization was weakened.

Application errors are passed through `sanitizeDiagnostic`, which redacts URL user-info before runtime state or process failure messages are exposed. This does not cure argv visibility. The existing sanitizer test is not an end-to-end assertion that synthetic values are absent from actual captured process logs.

The standalone paths also reviewed are listed in [`launch-inventory.md`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CREDENTIAL-ISOLATION-001/launch-inventory.md). Configurable RTSP URLs in shell publishers and the Docker healthcheck can carry URL user-info into arguments; the macOS publisher also prints the URL. Those defaults are credential-free, but the same no-argv requirement cannot be satisfied there by log redaction alone.

## FFmpeg mechanism assessment

The Phase B dependency approval selected static FFmpeg 9.0.2, which was used by the prior PR #6 scoped regression checks; this is not established as the virtual-camera-lab image's FFmpeg build. FFmpeg 9.0.2's versioned RTSP muxer option table contains transport, flags, port, buffer, timeout, user-agent and TLS settings, but no RTSP username/password AVOption. The versioned protocol documentation specifies RTSP URL syntax and supported muxer options; it documents no separate RTSP muxer credential channel. The existing command helper intentionally removes the environment, and putting secrets in another command option or URL query would still expose them in argv. No unsupported `-user`/`-password` option is proposed.

The virtual-camera-lab image itself uses `apk add ffmpeg` from Alpine 3.22 without pinning an FFmpeg package version. Therefore compatibility of a future design with that exact runtime FFmpeg build is **NOT VERIFIED**. MediaMTX is configured from `bluenviron/mediamtx:1.21.1-ffmpeg`; repository dependency qualification records ARM64 digest `sha256:00ef3d1a243f3769ca36769b47df241a0c269c83a7735005b817505c49adb651`.

Versioned references: [FFmpeg 9.0.2 RTSP muxer source](https://github.com/FFmpeg/FFmpeg/blob/n9.0.2/libavformat/rtsp.c), [FFmpeg 9.0.2 protocol documentation](https://github.com/FFmpeg/FFmpeg/blob/n9.0.2/doc/protocols.texi), [MediaMTX v1.21.1 configuration](https://github.com/bluenviron/mediamtx/blob/v1.21.1/mediamtx.yml), and [MediaMTX authentication documentation](https://mediamtx.org/docs/features/authentication).

## Phase B reachability

`docker-compose.camera.yml` includes and starts `virtual-camera-lab`, so the exposed code is present in that development stack. The authorized Phase B browser runner, however, controls the two synthetic camera agents through the WebRTC control API. The approved synthetic H.264 source sends encoded bytes to `pipe:1` for the existing Pion/WHIP path; it does not call `virtual-lab.Manager.Start` or construct an RTSP publishing URL. Thus this exact FFmpeg RTSP credential exposure was **not exercised by the Phase B acceptance path**. The virtual-lab remains a separately callable product test service and the exposure is still a valid security finding. This task does not decide whether it is a Phase B integration gate.

## Why implementation stopped

There is no existing in-process RTSP publishing client or libavformat binding in the product module. The current CLI process can receive credentials only through a supported input channel; the supported RTSP CLI path places user-info in its URL. The existing authenticated WHIP publisher is not a drop-in for this file-backed RTSP lab manager: it changes ingest protocol and the media lifecycle. Using an unverified command-line option, environment variable, URL query, or anonymous publish would violate the task.

The remaining plausible designs all cross a boundary that the task says to return to the owner before changing:

1. **Programmatic FFmpeg/libavformat publisher:** use a reviewed helper/library that applies supported RTSP auth options in memory, while feeding the existing file/transcode pipeline. This adds native/runtime and licensing/build obligations and needs a defined credential IPC mechanism if a separate helper is used.
2. **Go RTSP publisher:** replace or split FFmpeg's output role and supply authentication as in-memory client configuration. This requires an approved RTSP dependency and a scoped design for file decode/transcode, H.264/audio packetization, readiness, cancellation and cleanup.
3. **Authenticated local relay:** FFmpeg publishes to a tightly scoped local endpoint and a relay authenticates to MediaMTX. This adds a process, secret transport and trust boundary; it must not become an unauthenticated publishing workaround.
4. **Protocol/path redesign:** route this simulator through an already authenticated media-ingest interface or remove the RTSP publisher use case. This changes the virtual-lab contract and needs owner approval.

The following are explicitly rejected: URL/log redaction alone; `-user`/`-password` without version-specific support; putting the password in the child environment or a shell command; a persistent plaintext credential file; broadening MediaMTX paths; anonymous publishing; and claiming hidden process metadata makes argv safe.

## Requirement status

| Requirement | Result | Evidence / reason |
|---|---|---|
| Exact baseline, instruction commit, NEAF pin and dedicated branch | PASS | Source identities and task spec pins; clean task branch at instruction commit |
| Audit RTSP URL, FFmpeg argv/env, diagnostics, standalone publishers and healthcheck | PASS (source audit) | `launch-inventory.md` |
| Preserve existing RTSP authentication and path checks | PASS (source/test review) | Callback checks exact publisher credential and configured path; no code changed |
| Identify Phase B reachability | PASS | Compose inclusion distinguished from the runner's separate H.264-to-WHIP path |
| Supported mechanism compatible with the exact virtual-lab FFmpeg runtime | BLOCKED | No in-scope supported CLI credential input; actual Alpine package version is unpinned and not verified |
| Authenticated RTSP publish and actual media reception after correction | BLOCKED | No compliant correction candidate exists to test |
| Wrong credential/path runtime rejection after correction | BLOCKED | Existing callback unit tests cover these policy branches; an isolated end-to-end corrected publisher run cannot be performed without a selected design |
| Synthetic sentinel absent from actual child argv, environment and captured logs | FAIL (current argv), PASS by design for PR #6 env isolation, NOT RUN for runtime log capture | Current process argument contains URL user-info; no new process was launched; no sentinel values were used |
| Targeted mutation and scoped regression tests | NOT RUN | No implementation was made; mutating an absent fix would not test a candidate. Existing environment-isolation tests remain in parent PR #6 |
| Independent architecture/security and verification reviews | PASS (diagnosis/design review only) | `review-findings.md`; reviewers made no edits or test claims |
| Phase B packaging, hosted CI and merge | NOT RUN | Explicitly out of scope |

## Preflight and cleanup

Read-only preflight: macOS ARM64 host reported 52% system memory free; Docker Desktop Linux/aarch64 reports 8 CPUs and 4,108,632,064 bytes; host swap reported 1,204.75 MiB free and disk had 25 GiB available. The only running container observed was the pre-existing unrelated `ollama`. No containers or networks were started for this blocked design, so no task runtime resources required cleanup. No real credentials or production endpoints were used.

## Owner decision requested

Please select whether to authorize a new, exact-revision design task for one of the alternatives above, or defer/remove this simulator RTSP publishing path. If selecting a new publisher/helper/relay, the next specification must define the credential IPC channel, process visibility assumptions, path authorization, versioned FFmpeg/MediaMTX inputs, error redaction, lifecycle ownership, negative tests and acceptance evidence. Until that decision and a newly approved specification, no product implementation or Phase B change is made.

The evidence bundle is [`NEX-CAM-RTSP-CREDENTIAL-ISOLATION-001`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CREDENTIAL-ISOLATION-001/). This report is not a product qualification or human acceptance record.
