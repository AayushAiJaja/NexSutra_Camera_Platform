# NEX-CAM-FFMPEG-ENV-ISOLATION-001 — implementation report

**Disposition:** implementation, focused verification and independent reviews are complete. The owner accepted PR #6 at commit `7966f3764b5a31e340d549825f5b85d5d87803e6` within its verified environment-isolation scope. This does not claim full sandbox or runtime qualification and does not by itself resume or qualify Phase B.

**Status correction provenance:** the original opening disposition incorrectly said that independent reviews remained pending, while the review section and linked findings recorded both reviews as complete. This correction aligns the opening with those records and the owner's decision in `docs/camera-platform/tasks/NEX-CAM-RTSP-CONTAINMENT-001.md` at instruction commit `1824ee3e58012ad6ac95c7bec2ccca36ac29ee71`. PR #6 itself is not rewritten; the decision accepts its verified scope only.

## Baselines and authority

- Product repository: `rupesh007/NexSutra_Camera_Platform`.
- Instruction branch/commit: `docs/nex-cam-ffmpeg-env-isolation-001` / `e9e2ae13803b75dbc152f3f96bbef843fe57a725`.
- Execution branch: `codex/nex-cam-ffmpeg-env-isolation-001`, created at the exact instruction commit.
- Paused Phase B branch remains at `46ecf7e7f3b26fd256c40d8bffff317e0cfe1214`; it was not switched, edited, rebased or advanced by this task.
- Phase A base and intended PR base: `codex/nex-cam-media-publisher-fix-001` at `2fb688aa33e18b228f577bdd6d5598f2c541e019`.
- NEAF read-only checkout: tag `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`; checkout remained clean and unmodified.
- Owner authorization and task boundary: `docs/camera-platform/tasks/NEX-CAM-FFMPEG-ENV-ISOLATION-001.md`, as published at the instruction commit.
- Applicable NEAF skills read and applied: specification, architecture-design, git-isolation, linux, docker, secure-engineering, software-verification and reliability-recovery. The NEAF lifecycle and assignment, evidence-report and acceptance-record templates were consulted. NEAF was procedural only.

## Change summary

The Go helper in `internal/camera/ffmpegcmd` wraps the existing command factory, then sets `Cmd.Env` to a non-nil empty slice. The wrapper does not copy or filter parent variables. Existing command creation and PATH-based executable lookup happen before the child environment is replaced; the command's resolved executable path, arguments, contexts, streams, extra files and cleanup ownership remain unchanged.

All in-process camera FFmpeg/ffprobe launch sites use this boundary: synthetic H.264, synthetic VP8 (including its audio-bearing media lifecycle), file-media encoding and probing, and virtual-lab probing and RTSP publishing. Factory-injected commands pass through the same wrapper. The Python virtual-camera capture worker and RTSP probe use `env={}` with their existing already-resolved executable paths.

Two process-lifecycle tests that previously used environment variables as helper controls now pass those synthetic controls as command arguments. This preserves lifecycle behavior while allowing child environments to remain isolated.

## Requirements and check mapping

| Requirement | Implementation/check | Result |
|---|---|---|
| Empty non-nil child environment; no credential-name denylist | `internal/camera/ffmpegcmd.New`; actual child test sets provisioning, auth-token and arbitrary-name sentinels in the parent and observes the child environment | PASS |
| Apply boundary to injected command factories and all Go media launch paths | Factory wrapper at H.264, VP8 and file-media launch sites; direct helper use for file and virtual-lab ffprobe/ffmpeg; source-path regression suite | PASS |
| Preserve executable resolution, media behavior, cancellation and reaping | Existing command factory resolves the executable before `Env` is set; `Cmd.Path` absolute-path test; signaling and virtual-lab suites with FFmpeg available | PASS |
| Isolate Python virtual-camera FFmpeg and ffprobe children | `subprocess.Popen` and `subprocess.run` use explicit empty `env`; actual helper children see no unexpected environment variables while synthetic credentials are set in the parent | PASS |
| Detect accidental inherited environment mutation | Temporarily removed the Go environment reset and ran the targeted test; it failed after observing 13 inherited variable names, including all three synthetic sentinel names. The implementation was restored and the test passed | PASS (mutation detected) |
| Keep Phase B FFmpeg image packaging out of this task | No product Dockerfile, Compose image target or Phase B source was changed | PASS |

## Launch-path inventory and scope

The detailed inventory is in [`launch-inventory.md`](../../../docs/camera-platform/evidence/NEX-CAM-FFMPEG-ENV-ISOLATION-001/launch-inventory.md). In summary, application-managed camera Go and Python FFmpeg/ffprobe children now receive isolated environments. The inventory also classifies standalone macOS publishers, simulator Compose commands and manual preprocessing tools; they inherit their operator/service environments and are outside the shared application-helper boundary. Configurable RTSP URL values in those tools can appear in FFmpeg/ffprobe argv.

Standalone media preprocessing and test-fixture commands were reviewed and classified as tooling rather than application-managed camera subprocesses. FFmpeg started internally by the third-party MediaMTX process in its test configuration is also documented separately; this task does not alter that external process manager.

One distinct security concern was found during the relay audit: `internal/camera/virtual-lab/manager.go` constructs a credential-bearing RTSP URL and passes it as an FFmpeg argument. Environment isolation does not remove a credential from an argument. This argv exposure was not changed because this task authorizes environment isolation only; it is recorded for separate owner-scoped correction and remains a Phase B blocker under the existing no-credentials-to-FFmpeg boundary. The standalone publisher and Docker healthcheck paths also accept configurable RTSP URL values that are placed in argv; the macOS publisher additionally prints its URL to stdout. These standalone-tool exposures are recorded for owner triage.

## Verification

Exact commands and observed results are recorded in [`test-results.md`](../../../docs/camera-platform/evidence/NEX-CAM-FFMPEG-ENV-ISOLATION-001/test-results.md). Focused Go tests passed for `ffmpegcmd`, signaling and virtual-lab; `go vet` passed for the same packages. Signaling tests ran with the approved static FFmpeg 9.0.2 binaries from the previously approved immutable image manifest, mounted read-only and used only internally. Synthetic H.264, VP8, mock-SDK and file-media tests passed. The Python virtual-camera suite passed all 14 tests, including actual child-process environment checks.

Actual child environment assertions target the shared Go helper, not each caller independently. Go caller wiring was source-audited and caller behavior suites passed. Python tests exercised actual synthetic child processes; actual Python AVFoundation capture with FFmpeg was unavailable on Linux and was NOT RUN. Go executable lookup and Python executable discovery continue to rely on a trusted service/operator `PATH`, as required to preserve existing resolution semantics. See [`cleanup-attestation.md`](../../../docs/camera-platform/evidence/NEX-CAM-FFMPEG-ENV-ISOLATION-001/cleanup-attestation.md) for the post-test resource inventory.

SHA-256 identities for the changed source and test files are recorded in [`source-identities.json`](../../../docs/camera-platform/evidence/NEX-CAM-FFMPEG-ENV-ISOLATION-001/source-identities.json).

The host preflight measured 33% free system memory, 1.61 GiB free swap, and 25 GiB free disk. Docker Desktop exposed an 8 CPU / 4 GiB Linux ARM64 VM. Go checks ran serially in ephemeral containers capped at 2 CPUs and 2 GiB; the unrelated `ollama` container was left running. No production endpoint, public port, hosted CI or real credential was used. Synthetic sentinel values were not written to evidence.

## Findings and limitations

- The empty environment is a boundary on child environment inheritance; it is not a process sandbox and does not prevent same-UID process inspection, filesystem access or credentials present in command arguments.
- On this macOS Python runtime, the child Python helper reported `LC_CTYPE` and `__CF_USER_TEXT_ENCODING` despite `env={}`. These observed runtime variables are non-secret and are the only names permitted by the Python test; sentinel values and all other parent variables are excluded.
- The application helper does not constrain executable lookup. Deployment must supply a trusted `PATH`; changing resolution policy was outside this task.
- The virtual-lab RTSP argument credential exposure is separate from this environment-isolation correction and is not resolved here.
- No production image, acceptance image, browser acceptance, publisher qualification or Phase B packaging was built or run by this task.
- Human acceptance remains pending; implementation and producer-run tests are not acceptance.

## Reviews and publication

Independent architecture/security and verification reviews are complete. Findings and dispositions are recorded in [`review-findings.md`](../../../docs/camera-platform/evidence/NEX-CAM-FFMPEG-ENV-ISOLATION-001/review-findings.md). The reviewers identified no environment-isolation implementation defect; per-caller environment observation remains an explicit NOT RUN limit, and the separate RTSP argv credential exposure remains a material Phase B blocker.

The task branch is intended for a stacked draft PR targeting `codex/nex-cam-media-publisher-fix-001`. Its inherited authorization commits for the paused Phase B task are disclosed above and in the PR description. After publication, this correction remains separate until the owner accepts the exact revision; only then may a separately approved integration resume Phase B.
