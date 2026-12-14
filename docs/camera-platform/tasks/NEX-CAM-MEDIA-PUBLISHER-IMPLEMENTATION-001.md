# NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001 — proposed revision 1.0

**Status:** Proposed for owner approval; implementation is not authorized by this document alone.

## Diagnosis

The exact two-agent acceptance run reached authenticated Camera A control, then `start_stream` returned HTTP 200 with connectivity execution state `FAILED`. The media controller reported `FAILED` / `media source failed`, no video or audio RTP packets reached the signaling server, and MediaMTX had no publisher. The selected mock SDK source uses the existing synthetic H.264 source. That source invokes an external executable named `ffmpeg` (`internal/camera/signaling/video_source_h264.go`, `syntheticH264Source.Open`). The agent runtime image is `gcr.io/distroless/static-debian12:nonroot` and copies only `/camera-device-agent` (`Dockerfile.camera-device-agent`); Compose mounts only the CA certificate into each agent. Therefore `ffmpeg` is absent from the acceptance agent container and synthetic source startup fails before RTP, WHIP, or MediaMTX publication. This is an acceptance/development image packaging gap; no production relay or MediaMTX defect was found.

This proposal corrects the missing runtime dependency. It does not change signaling, command semantics, codec policy, authentication, subscriber authorization, or MediaMTX behavior.

## Proposed implementation

1. Add an acceptance-only target to the camera-agent image build. Reuse the current Go build stage and include a statically linked, version-pinned FFmpeg executable from an immutable, digest-pinned build input only in that target. Keep the default/production target free of FFmpeg. Record the executable version, source digest, license/notice and resulting acceptance image identity in the implementation evidence.
2. Keep the executable invocation restricted to the existing synthetic media sources. Do not pass publisher, subscriber or device credentials to FFmpeg. Preserve the existing H.264 development-only validation, VP8 default, codec matching, command allowlist, WSS identity, and media authorization behavior.
3. Keep the source contract explicit: if FFmpeg cannot start or produce its first valid access unit, `start_stream` must remain a semantic failure and publisher readiness must remain false. Do not convert process launch into healthy media state.
4. Do not modify the command or signaling response schema in this task. The acceptance harness must validate its current connectivity response (`request_id`, `accepted`, `execution.state`, and start-stream result state) separately from HTTP status.

## Affected components and interfaces

- `Dockerfile.camera-device-agent` and acceptance Compose profile: acceptance-only runtime dependency packaging; default/production target stays unchanged.
- `internal/camera/signaling/video_source_h264.go` and `mock_sdk.go`: existing executable dependency and caller; no behavior change is proposed unless focused tests reveal a separate defect.
- IF-015C camera WebRTC media source and IF-016 platform WHIP relay: acceptance path only; no wire schema changes.
- `scripts/run-camera-odm-emu-browser-acceptance.py`: existing acceptance oracle already updated in Phase A to assert semantic command completion.

## Risk and controls

The added executable increases acceptance image size and attack surface and adds a third-party supply-chain and license obligation. Confine it to the explicit acceptance target; do not make it part of the default/production image. Use an immutable digest, record provenance and license, scan the final acceptance image under the existing verification process, and keep the executable non-writable. Do not add general shell tooling, package managers, host mounts, public ports, or new credentials. No H.264 capability or hardware claim follows from the synthetic source.

## Alternatives and tradeoffs

- **Acceptance-only FFmpeg target (recommended):** smallest change to the existing synthetic H.264 producer and reuses the already-tested encoder path. Adds one pinned third-party acceptance dependency but does not expand the production image.
- **Add FFmpeg to the default agent runtime:** operationally simple, but expands every deployed image and its supply-chain/attack surface for a development fixture. Not proposed.
- **Replace the synthetic H.264 producer with a pure-Go encoder or checked-in encoded fixture:** removes the subprocess dependency, but changes the media generator, codec/fixture maintenance, or deterministic frame behavior and is broader than this diagnosis. Keep as a separately scoped alternative if no suitable pinned FFmpeg artifact is available.
- **Use the current file source:** it is VP8-only in this implementation, so it cannot satisfy the existing H.264 browser acceptance gate without another product change.

## Regression and acceptance plan

1. Focused source/image tests: `ffmpeg -version` executes in the acceptance target and the executable is absent from the default/production target; synthetic H.264 source opens and yields valid key and delta access units; mock-SDK lifecycle shuts the encoder down; a missing/invalid executable remains a bounded failed start with no leaked child process.
2. Preserve existing Go codec, media-source and mock-SDK tests, including VP8 default, H.264 development restriction, unsupported codec rejection and file-source restriction.
3. Run the existing isolated two-agent acceptance serially. Require both agents to become authenticated/online, both `start_stream` commands to have matching request IDs and `accepted=true`, `execution.state=COMPLETED`, and streaming state `STREAMING`; require independent MediaMTX publisher sessions, advancing video packet counters, authenticated independent WHEP readers and at least ten decoded H.264 frames at each configured resolution. Preserve the existing authorization denial, revoke, stop/restart, reconnect, reader/publisher cleanup checks.
4. Retain the current 20-second publisher readiness bound; report timeout as a failure. Record exact source/image digests, sanitized command outcomes, status/counters, publisher/reader inventory, decoded frame statistics, cleanup evidence and resource preflight.
5. Any remaining failure is recorded per gate as FAIL, BLOCKED or NOT RUN. No pilot/security qualification claim is made from this synthetic acceptance.

## Approval boundary

Phase B may begin only after the owner approves this exact document revision (`NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001.md`, revision 1.0). If the dependency provenance review cannot establish a suitable immutable FFmpeg artifact and its license, stop and return the choice for owner direction rather than silently selecting an unreviewed dependency.
