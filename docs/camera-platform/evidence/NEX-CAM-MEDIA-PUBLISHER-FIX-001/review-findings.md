# Independent Phase A review findings

Both reviewers were read-only and did not author the Phase A changes.

## Architecture and security review

- **Root cause and boundary:** confirmed the missing FFmpeg dependency for the synthetic H.264 source is supported by `video_source_h264.go`, the `mock-sdk` source factory, the distroless image recipe and run-002 semantic failure/counter evidence. The failure is before RTP/WHIP; no relay or MediaMTX defect is established.
- **P2 recommendation, closed:** avoid expanding the default/production agent image for a synthetic test source. The proposed spec now uses an acceptance-only target and keeps production free of FFmpeg.
- **P2 recommendation, addressed as a Phase B gate:** artifact provenance, immutable digest, version, license/notice and image scan must be recorded before implementation acceptance. If a suitable artifact cannot be established, stop for owner direction.
- **Security:** internal network, no published ports, distinct TLS leaves, no Docker socket or CA signing key mount, synthetic credentials, cleanup and redacted agent-log scan were verified. No security weakening or blocker found. FFmpeg remains acceptance-only and receives no service credentials.

## Verification review

- **P2 unsupported health claim, closed:** report states both agents started, Camera A authenticated status passed, and Camera B authenticated status was NOT RUN. It makes no Compose healthcheck claim for the agents.
- **P2 timeout correlation, closed:** timeout diagnostics carry the actual `start_stream` request ID through `publisher_timeout_result`; focused tests assert correlation.
- **P2 alternatives omitted, closed:** the proposed spec compares acceptance-only FFmpeg, FFmpeg in the default image, replacing the synthetic producer/fixture, and the VP8-only file source.
- **P2 source identity, closed:** `source-identities.json` records product source blobs, both runtime agent image config IDs, run-002 digests for the changed runner/browser/helper/Compose files, final Phase A file digests, and the focused test file digest for the 12-test run.
- **Evidence:** the reviewer confirmed the HTTP 200 / `accepted=true` / semantic `FAILED` result, zero RTP counters, empty publisher inventory, cleanup attestations, evidence JSON validity and report links. Run 001 remains explicitly identified as a harness development error and is not counted as product evidence.

## Review disposition

No unresolved review blocker remains for Phase A publication. Product implementation remains blocked on owner approval of the exact proposed specification revision 1.0; these reviews do not grant Phase B authority.
