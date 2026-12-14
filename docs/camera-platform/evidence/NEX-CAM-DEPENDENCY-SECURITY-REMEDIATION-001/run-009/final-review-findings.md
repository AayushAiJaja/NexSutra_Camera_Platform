# Run 009 independent review findings

## Architecture and security review

**Overall: BLOCKED** by the two Alpine virtual-device image scans. The review accepted the Go dependency remediation, final runtime image and binary bindings, serial-build runner correction, and scoped assessment of the three owner-identified FFmpeg advisories.

- **REV-2026-12-13-DEPSEC-F-001 — OPEN, P1, security vulnerability.** The final `virtual-camera` and `virtual-camera-lab` images each contain 28 package records: 7 High, 11 Medium and 10 Low. All have fixed-version metadata; no Unknown, Critical or unfixed records. The no-cache rebuild still installed vulnerable versions. No waiver or suppression is supported. Resolve through owner-authorized package/base-image remediation and then rebuild, rescan, and run regression/startup checks.
- **REV-2026-12-13-DEPSEC-F-002 — OPEN, P2, unverified assumption.** The exact FFmpeg artifact has vulnerable SFTP, HDR metadata and MOV/MP4 features compiled. The review accepts non-applicability for the fixed lavfi-to-raw-H.264 Phase B call site only. Additional surfaced FFmpeg advisory leads remain unassessed; no binary-wide clean claim is supported or made.
- The final Phase B run, exact Compose image IDs, Trivy report bindings, agent/platform/WebRTC binary hashes and FFmpeg artifact hash were verified. No security control was weakened by the runner’s serial build correction.

## Verification review

**Overall: BLOCKED** by the Alpine findings; all other reviewed evidence gates passed.

- Source and source-with-tests govulncheck runs: zero `finding` events; each exited 0 in JSON mode. Six distinct Go executable scans: zero `finding` events; each exited 0. The official JSON-mode exit semantics are documented in the engineering report.
- Final Compose camera-agent A/B, platform and WebRTC image IDs match their Trivy `Metadata.ImageID` values; all four scans have zero findings. Runtime executable hashes match the govulncheck inventory; the FFmpeg binary hash matches the pinned artifact.
- Phase B: PASS, 128 and 67 decoded H.264 frames at the specified resolutions; semantic commands, independent paths/RTP, denial, revocation, restart, reconnect and cleanup evidence present.
- Go and Python regression, image-boundary mutation, runner sequencing test and talkback container test: PASS. The talkback container transcript and actual exit code are stored separately.
- Source build-input identity is recorded in `source-input-manifest.json`, which fingerprints the parent baseline plus 133 relevant source/configuration files; `qualification-summary.json` records its aggregate SHA-256.
- The two virtual-device Alpine images remain a material open scan gate. Do not waive on apparent runtime non-use; they are in the approved target matrix.
