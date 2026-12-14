# NEX-CAM-ALPINE-SECURITY-CLOSURE-001 — Alpine and FFmpeg security closure

**Disposition: BLOCKED / NOT QUALIFIED / DO NOT MERGE.** The two Alpine simulator image findings were remediated and the exact rebuilt images have fresh, unsuppressed Trivy scans with zero findings. The Phase B synthetic acceptance evidence remains valid because neither image is used by its Compose topology and none of its exact runtime images changed. D02 remains open because the previous review mentioned further FFmpeg decoder/protocol leads but did not preserve their identifiers. Two recoverable leads were assessed; they do not complete an unrecorded lead inventory. D03 permits publication of this reviewed blocked state as a stacked draft PR; it is not qualification or merge approval.

## Authorization and preservation

- Owner authorization: `3e4de5a3c880502f5038f8f7cca52a6f325a09d9`
- Authorization was merged history-preservingly into the existing execution branch at `6000ccc3c5fb329d4c7bf032d2e38ff49e0e12f4`; no local implementation/evidence was discarded.
- Pinned NEAF checkout remains read-only at `v0.1.0-operational.2`, commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Previous Go remediation, Go/Python regression, Trivy/govulncheck reports and run-009 Phase B runtime evidence are retained unchanged.

## Alpine images and boundary determination

The Phase B topology is `docker-compose.odm-emu-acceptance.yml`: it includes the platform, WebRTC server, two acceptance camera agents, MediaMTX, TLS/signaling gateways and browser test. It does not include `virtual-camera` or `virtual-camera-lab`. The Alpine images therefore do not participate in the authorized Phase B run. The previously recorded run-009 Phase B service image IDs and Compose file are unchanged; successful authenticated publishing, independent publishers/RTP, decoded browser frames, denial/revocation/restart/reconnect and cleanup evidence remain bound to those exact image IDs.

The separate `docker-compose.camera.yml` does not demonstrate adequate isolation for general simulator use. `virtual-camera` receives camera/control token variables and a configurable read-only simulator media mount on the project default network shared with camera services. `virtual-camera-lab` receives MediaMTX API credentials/control token and mounts camera catalog/media inputs; it joins the MediaMTX `camera-media` network. These services do not publish host ports, mount host devices or the Docker socket, and are not marked privileged. However, the file does not prove that supplied credentials and media are synthetic/nonsensitive or isolate the lab from the credentialed camera/media services. The conditional deferral requirements therefore were not claimed for general Compose use. The task-authorized targeted package remediation was performed.

## Targeted remediation and exact scans

Only the affected package set was upgraded in the two virtual-device Dockerfiles:

| Package | Previous | Rebuilt |
|---|---:|---:|
| busybox, busybox-binsh, ssl_client | 1.37.0-r20 | 1.37.0-r21 |
| libcrypto3, libssl3 | 3.5.9-r0 | 3.5.10-r0 |
| zlib | 1.3.2-r1 | 1.4-r0 |

Both serial ARM64 builds succeeded. Trivy 0.77.0 was verified by binary SHA-256 `eb265d494ade6a6a90dbd0af98b3443e4c8787bd3e2b6f2c7863d73b253a84b2`; its database was updated at `2026-12-14T01:16:37.704744553Z`, with next update `2026-12-15T01:16:37.704744312Z`. All severities (`UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL`) were included. No ignore file and no `--ignore-unfixed` were used.

| Image target | Exact image ID | Trivy exit | Findings |
|---|---|---:|---:|
| `virtual-camera` | `sha256:a0700573dd48ac8fa4f3e64fa3f129c7c03633617cfb0f57f57f599b49f48fe1` | 0 | 0 |
| `virtual-camera-lab` | `sha256:75e1838c5a3dff80e4ba233e281978585beaae97f97135941e6b593702f928b0` | 0 | 0 |

The package scan supersedes the earlier run-009 findings only for these exact rebuilt images; run-009 remains preserved as historical evidence. A bounded, no-network, read-only invocation of the Alpine FFmpeg generated two synthetic `lavfi testsrc2` frames and encoded H.264 with libx264 successfully. The Go executable hashes in both rebuilt images match the run-009 govulncheck-scanned binary hashes. The Alpine package changes do not affect Phase B image identities or runtime evidence.

## FFmpeg applicability assessment

The three owner-authorized assessments remain as recorded in run-007. The exact acceptance artifact is unchanged. The bounded decoder inventory confirms `flashsv` and `flashsv2` are present. Existing run-007 evidence confirms RTSP input and SFTP features are built. Against the fixed `lavfi testsrc2` → libx264 → `h264 pipe:1` invocation, two recoverable additional leads were assessed:

| Advisory | Feature | Assessment |
|---|---|---|
| [CVE-2026-125175](https://nvd.nist.gov/vuln/detail/CVE-2026-125175) | `flashsv` decoder; crafted FSV1/FLV input can disclose uninitialized heap content | `flashsv` is built, but this call site supplies generated lavfi frames and no FLV/FSV1 bytes; scoped not applicable to this fixed invocation. |
| [CVE-2026-107696](https://nvd.nist.gov/vuln/detail/CVE-2026-107696) | RTSP redirect loop from a malicious RTSP server | RTSP support is built, but the fixed command has no RTSP URL or network input; scoped not applicable to this invocation. |

These assessments do not claim the static artifact is binary-wide clean. The previous report/review says additional decoder/protocol advisory leads were surfaced but contains no identifiers, source URLs or affected-feature mapping. The recoverable advisory inventory is therefore incomplete and **D02 remains BLOCKED** until that historical set can be recovered or the owner identifies its expected scope. No residual-risk waiver is implied.

## Reviews, gates, and evidence

- Prior run-009 architecture/security and verification reviews remain valid for the unchanged Go remediation and Phase B candidate.
- Architecture/security review **PASS** for the targeted Alpine remediation and D01 disposition on the exact rebuilt images. Verification review **PASS** for Trivy/package/image bindings and reuse of unchanged Phase B runtime evidence. Verification confirms D02 **BLOCKED** because the predecessor did not retain the identifiers for all other surfaced decoder/protocol leads. See [run-010 final review findings](../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/final-review-findings.md).
- Phase B Go, production/acceptance images, static FFmpeg artifact and two-camera runtime were not changed by the Alpine Dockerfile remediation. The Phase B run was not repeated.
- No production deployment, hosted CI, NEAF change, external FFmpeg distribution, merge or qualification is authorized or claimed.

Evidence: [run-010 summary](../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/summary.json), [FFmpeg advisory inventory](../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/ffmpeg-advisory-applicability.md), full Trivy JSON/logs, Trivy DB metadata, exact image inspect, package versions, FFmpeg decoder inventory and bounded synthetic encode result are stored alongside the summary. Previous Phase B evidence is linked from the [dependency remediation report](NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001.md).
