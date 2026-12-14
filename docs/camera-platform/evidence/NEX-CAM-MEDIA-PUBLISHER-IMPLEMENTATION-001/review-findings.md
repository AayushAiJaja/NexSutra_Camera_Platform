# Independent review findings — Phase B resumed

## Architecture/security review

**Final result:** no implementation boundary defect found.

- The explicit acceptance target alone copies FFmpeg; the default production target remains distroless, nonroot and FFmpeg-free.
- The accepted PR #8 containment commit is in the integrated branch ancestry. Phase B did not restore or bypass the disabled virtual-lab publisher.
- Existing RTSP ingestion, ODM WHIP/WebRTC publishing, subprocess empty-environment isolation, authorization and credential boundaries remain intact.
- The pinned artifact provenance, GPLv3-or-later notice, ARM64 execution, libx264 support and default/acceptance image IDs are recorded in `run-004/dependency-provenance.json` and `run-004/image-verification.json`.
- The prior Docker Scout attempt returned no scan result and remains recorded as a failed method. Owner authorization commit `a8206584108f283ab645371f1a1500810d3ba827` approves Trivy as the equivalent scanner without waiving criteria. The pinned Trivy distribution is verified; its database and image scan are pending.

## Verification review

**Final result:** acceptance and test evidence reviewed; no unsupported runtime PASS claim found.

- Source identities, ARM64 image identities, image-content checks, test outcomes, mutation result, RTP counters, decoded frame counts, authorization/revocation lifecycle, and post-teardown resource inventory are present in `run-004/`.
- Both start-stream command records show matching request/response IDs, `accepted=true`, execution `COMPLETED`, and streaming state `STREAMING`.
- Camera A and B decoded 111 and 50 H.264 frames at 320x240 and 480x270. Signaling video packet counters advanced from 0 to 1392 and 2096.
- Focused Go, Python and image-target mutation tests passed after the test container included both FFmpeg and ffprobe from the pinned artifact.
- **Pending required gate:** the owner-approved Trivy scan and database-freshness verification have not yet run. Do not publish or claim task completion until their results are reviewed.

## Review history and disposition

The first review pass requested source/image identities, test results, RTP counter evidence, post-teardown inventories and this review record. Those evidence gaps were closed in the final `run-004` bundle.

## Trivy run-005 independent review

**Architecture/security review:** the Trivy result is a successful scan against a fresh database, with all severities, unfixed findings, and no suppressions. The 2 Critical and 23 High findings are material pending CVE applicability review; Pion DTLS is part of the exercised WebRTC path. The earlier image-ID discrepancy, absent process exit status, and missing static FFmpeg package record were publication blockers. Do not waive package-scan findings on reachability alone.

**Verification review:** the machine-readable result is internally consistent: 66 findings with 2 Critical, 23 High, 27 Medium, 1 Low, and 13 Unknown; zero without fix metadata. Database freshness and result/log hashes were verified. The scan-to-candidate binding and captured exit status were initially incomplete.

## NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001 Phase A evidence update

The Phase A run-006 bundle now records a byte-identical fresh export of the run-005 acceptance-image archive, matching config blob and rootfs DiffIDs, and the actual Trivy recheck exit code 1. It also retains Trivy database metadata, the scanner distribution/signature verification receipt, and the initial govulncheck source result. The FFmpeg static-binary coverage limitation remains open; run-005's lack of a package record is not a clean FFmpeg scan.

The Phase A dependency remediation plan and FFmpeg advisory applicability are under independent review. No product dependency or image changes have been made. These Phase A reviews do not review or qualify any later remediation candidate.

The earlier reviewers did not edit files or run product tests. Review identities and exact candidate revision are recorded in the associated remediation report when Phase A reviews complete.
