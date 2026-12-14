# Independent review findings

Both reviewers inspected the task implementation and evidence independently. Neither modified files or ran tests.

## Architecture and security review

- **P2, unresolved separate correction:** `internal/camera/virtual-lab/manager.go` puts RTSP publisher user-info in FFmpeg argv. This environment-isolation task does not fix argument exposure. Track as a separate owner-approved correction; it blocks Phase B integration under the no-credentials-to-FFmpeg requirement.
- **P2, inventory coverage:** initial inventory omitted standalone simulator/operator scripts and the Docker healthcheck. Closed in `launch-inventory.md`: those paths, inherited environments and configurable URL-to-argv boundary are now classified. They remain outside the application subprocess helper scope.
- **P2, per-path environment oracle:** actual-child environment tests exercise the shared Go helper, not each callsite independently. Disposition: reported as NOT RUN in `test-results.md`; source wiring is audited and existing caller behavior tests passed. This remains a verification limit, not a claim of per-callsite observation.
- **P3, executable lookup trust:** Go and Python executable discovery still uses the service/operator `PATH`. The deployed process must have a trusted PATH; the change preserves existing lookup behavior and does not establish that deployment assumption.
- **Python runtime coverage:** actual synthetic-child environment checks passed, but real FFmpeg/AVFoundation capture execution was unavailable on Linux and is explicitly NOT RUN.
- **Standalone publisher URL exposure:** `virtual-devices/mac-camera/publish.sh` prints configurable `RTSP_URL` and passes it to FFmpeg argv. If URL user-info is configured, it may appear in logs and process arguments. Recorded for a separate tooling correction; unchanged here.

## Verification review

- **P2, inventory coverage:** same omission as above; closed by adding the omitted launch paths and scope dispositions.
- **P2, per-path child environment observation:** same coverage limit as above; explicitly recorded as NOT RUN.
- **P2, cleanup evidence:** closed by `cleanup-attestation.md`, recording empty task container/network/image inventory, removed extracted binaries, and retained unrelated Ollama.
- **P3, candidate revision identity:** all ten changed source/test file hashes independently matched the manifest before publication. Publication must bind the evidence to the final commit/tree identity and verify GitHub readback; see the report's publication record after commit.

## Review disposition

No review finding identified an environment-isolation implementation defect. The separate argv credential exposure remains a material blocker to Phase B integration and requires its own owner-scoped correction. Human owner acceptance of this branch remains pending.
