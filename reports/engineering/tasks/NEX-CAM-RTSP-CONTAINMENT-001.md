# NEX-CAM-RTSP-CONTAINMENT-001 — implementation report

**Disposition:** the vulnerable virtual-lab RTSP publisher is contained fail-closed. Focused Go, standalone-tool and mutation checks passed after restoration. Independent architecture/security and verification reviews found no unresolved material issue. Phase B has not been integrated or rerun; owner acceptance of this exact correction remains pending.

## Baseline and authority

- Product repository: `rupesh007/NexSutra_Camera_Platform`.
- Instruction branch/commit: `docs/nex-cam-rtsp-containment-001` / `1824ee3e58012ad6ac95c7bec2ccca36ac29ee71`.
- Parent baseline: `f4766434ac9277a84e44a4b8184d63a78592a8b7`.
- Execution branch: `codex/nex-cam-rtsp-containment-001`, created at the exact instruction commit.
- Stacked PR target: `codex/nex-cam-rtsp-credential-isolation-001`.
- NEAF read-only checkout: tag `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- The paused Phase B branch at `46ecf7e7f3b26fd256c40d8bffff317e0cfe1214` was preserved. PR #6 environment isolation was accepted by the owner at `7966f3764b5a31e340d549825f5b85d5d87803e6` within its verified scope; PR #7 diagnosis was accepted at `f4766434ac9277a84e44a4b8184d63a78592a8b7`.
- The task specification records the owner decision to disable vulnerable virtual-lab publishing, resume Phase B only after containment and controlled integration, and pursue a secure Go RTSP publisher separately.

## NEAF lifecycle and skills

Read NEAF `AGENTS.md`, the pinned task lifecycle, and the applicable specification, architecture-design, git-isolation, Linux, Docker, secure-engineering, software-verification and reliability-recovery skills. Consulted the lifecycle assignment, evidence-report and acceptance-record templates. NEAF was used as procedural guidance only; its repository was not modified.

## Change summary

The virtual-lab file-backed RTSP publisher now fails closed in two places. `Manager.Start` returns `ErrRTSPPublishingDisabled` before context checks, readiness, media-file work or process-factory invocation. The lower-level `launchFFmpeg` factory also returns the same error before starting ffprobe or FFmpeg. Both guards are unconditional in production; no environment variable, configuration field or API option enables them. The only `allowPublisher` setting is an unexported test fixture seam used to preserve existing fake-process lifecycle coverage; the real FFmpeg factory remains disabled even in those tests.

Publisher username/password configuration was removed from the virtual-lab Config and Compose service, and user-info construction was removed from the RTSP target. The separately required MediaMTX API credentials remain for readiness/API access. Authenticated `start_stream` calls now fail semantically; command capability data reports `streaming:false`, and the REST capability endpoint reports MEDIA as unsupported.

The standalone synthetic camera publisher, its healthcheck and the macOS publisher reject RTSP URLs containing user-info, raw query strings or fragments before publishing/probing or logging. Query and fragment rejection is a conservative boundary because tokens and vendor credentials can be carried there. Credential-free URLs retain the existing test-tool flow. The Mac device-listing operation clears `RTSP_URL` before its FFmpeg child and launches it with an empty environment plus `PATH`.

The correction does not change MediaMTX authentication callbacks or path authorization, ODM H.264→Pion/WHIP publishing, the existing RTSP ingestion interface, media grants, legacy RTSP ingestion or Phase B source code.

## Acceptance results

| Requirement | Result | Evidence |
|---|---|---|
| Fail-closed direct API, manager path and capability discovery | PASS | Manager and authenticated HTTP regression tests verify disabled response, no factory/readiness/process creation, no sentinel URL disclosure, command `streaming:false` and REST MEDIA unsupported. |
| Lower-level publisher cannot bypass | PASS | `launchFFmpeg` has an unconditional disabled gate; direct regression confirms the disabled error. |
| Standalone user-info, query and fragment URL exposure | PASS | Actual synthetic child-spy tests verify rejection before publisher/probe launch or Mac logging. Device listing does not inherit RTSP URL/sentinel data. The healthcheck entrypoint is executable for the container runtime. |
| Existing Go media, codec, environment-isolation and lifecycle regressions | PASS | `virtual-lab`, `ffmpegcmd` and `signaling` packages passed. |
| Mutation checks | PASS | Removing the manager gate, enabling the lower FFmpeg gate and removing standalone query/fragment rejection each caused the targeted tests to fail; source was restored and final suites passed. |
| Phase B does not depend on disabled capability | PASS (source review) | The authorized runner uses camera-agent signaling, synthetic H.264 stdout and Pion/WHIP; it does not call the virtual-lab service or its RTSP publisher. This does not qualify the Phase B runtime. |
| Authenticated RTSP publishing/media reception from the contained virtual-lab | NOT RUN | Starting the disabled publisher would contradict the approved containment task. The secure replacement is a separate future task. |
| Phase B integration, runtime acceptance, image packaging, hosted CI | NOT RUN | Containment must first receive owner acceptance; no integration or CI dispatch was performed. |

Exact commands and evidence are in [`test-results.md`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CONTAINMENT-001/test-results.md). Phase B source review is recorded in [`phase-b-path-review.md`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CONTAINMENT-001/phase-b-path-review.md).

## Prior report status correction

The opening disposition of the PR #6 environment-isolation report incorrectly said that independent reviews remained pending, while its review section and linked findings recorded both reviews complete. This branch corrects the opening to say reviews are complete and records the owner's acceptance at the verified PR #6 revision within the scoped environment-isolation boundary. A provenance note records the discrepancy and the owner decision source. PR #6 itself was not rewritten. The report's SHA-256 entry in its source-identity manifest was updated to match the corrected report; historical implementation-file identities were left unchanged.

## Independent reviews

Independent architecture/security and verification review found and closed two standalone coverage defects during this task: the Mac `--list-devices` FFmpeg child initially inherited `RTSP_URL`, and query-bearing URLs initially passed the user-info-only checker. The final implementation clears the listing environment and rejects user-info, query and fragment forms. Focused regression tests cover those paths. Review dispositions and reviewer details are recorded in [`review-findings.md`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CONTAINMENT-001/review-findings.md).

## Resources, cleanup and limits

Docker Desktop exposed an ARM64 VM with 8 CPUs and about 4.1 GiB RAM. Focused Go checks ran serially in the already cached ARM64 `golang:1.25-alpine` image, limited to 1 CPU and 1536 MiB RAM. Host preflight showed about 25 GiB free disk and about 1.2 GiB free swap. Runtime/media containers were not started. Ephemeral Go containers used `--rm`; Python test temporary files and subprocesses were cleaned. The unrelated `ollama` container was left unchanged. See [`cleanup-attestation.md`](../../../docs/camera-platform/evidence/NEX-CAM-RTSP-CONTAINMENT-001/cleanup-attestation.md).

This task contains the vulnerable virtual-lab RTSP publisher; it does not provide a secure replacement and does not qualify or integrate Phase B. The next step is owner acceptance of this exact correction, followed by the controlled Phase B integration already specified. A separately scoped secure Go RTSP publisher design/implementation remains an independent engineering activity and must not be conflated with legacy RTSP ingestion.
