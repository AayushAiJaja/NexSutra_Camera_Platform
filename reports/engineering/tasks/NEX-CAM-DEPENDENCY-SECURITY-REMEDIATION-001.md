# NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001 — Phase A assessment

**Status:** Phase A assessment complete; no product-source, dependency, Dockerfile, or runtime changes made. Phase B is pending independent review of the proposed plan and owner direction on static FFmpeg advisory coverage.

## Exact baselines and preservation

- Product repository: rupesh007/NexSutra_Camera_Platform
- Execution branch: codex/nex-cam-media-publisher-implementation-001
- Owner instruction: 871479d911d5dac291cd4c780322857a7617224e
- Authorization integration: f92e4428ee083d02e3e06cd754bc0cd3cfa113d3
- Local-work preservation checkpoint: 03a4c5d497d55336f7807769df08d2347b4a179b
- NEAF: v0.1.0-operational.2 at fe35da4d1180d7b1fb17bf0cec0f1dc025c41854; clean detached read-only checkout
- Accepted RTSP containment: 013e597f935d94e568b47d0e3c93382399c6e6a3 remains in ancestry.

The dirty run-005 scan and updated Phase B report were inspected, checkpointed without alteration, and preserved before a history-preserving merge of the exact owner instruction. The earlier run-005 evidence remains unchanged.

## Baseline findings and advisory verification

The fresh Trivy 0.77.0 recheck of the same ARM64 acceptance image produced exit status **1** (findings present), with 66 findings: 2 Critical, 23 High, 27 Medium, 1 Low, and 13 Unknown. All 66 have fixed-version metadata; zero are unfixed. No ignore file, severity exclusion, or suppression was used.

All 62 Go package findings match CVE aliases in the official Go vulnerability database, and their fixed-version metadata matches the Go advisories. The four Debian findings were checked against Debian's security tracker. The complete original Trivy result remains in run-005; recheck status and counts are summarized in run-006.

Pinned govulncheck v1.11.0, built with the checksum-verified Go 1.27.5 toolchain, completed a source-level symbol scan with exit status **0**. Its JSON recorded 83 reachable finding events across 44 Go advisory IDs in Pion DTLS, x/net, x/crypto, x/sys, and x/text. These findings are retained for remediation; reachability is not used as a waiver. The official Go vulnerability database last-modified timestamp in the result is 2026-12-11T21:51:05Z.

### Historical image binding

Run-004 recorded Docker's local image ID `sha256:2b407cbd58e4031c36e229517f489bfccc809c231b904183ace8635edcf822a9`. Run-005's saved-image scan recorded config-blob digest `sha256:61e6b9023a7353e7881dbab7be3b4b6b46dcbd1f0147c8958af000d26eb38389`. The archive SHA-256 (`23000a8425714d0d2170e6ae569b8af53d4ae6526dcfa4860863ef1e7f70116b`), rootfs DiffIDs, and displayed runtime configuration/timestamp match the current tag export, but the config digests differ. This establishes content/rootfs equivalence, not identical immutable image identity. Per the task requirement, exact run-005 scan-to-run-004 image binding is **UNBOUND**; the old scan cannot serve as identity-bound qualification evidence.

## Proposed targeted plan — pending review

The minimum Go module versions proposed to cover verified advisory fixes and govulncheck findings are:

| Component | Current | Proposed | Basis |
|---|---:|---:|---|
| github.com/pion/dtls/v3 | 3.1.10 | 3.1.15 | Fixes Critical Pion DTLS advisories; later patch release than the minimum fixed versions |
| golang.org/x/crypto | 0.48.0 | 0.60.0 | Covers all reported fixes, including GO-2026-5932; required by selected x/net module graph |
| golang.org/x/net | 0.50.0 | 0.64.0 | Covers all listed fixes, including both Unknown-severity advisories |
| golang.org/x/sys | 0.41.0 | 0.50.0 | Required by patched x/net/x/crypto module graph; above the verified fix version |
| golang.org/x/text | 0.34.0 | 0.44.0 | Covers govulncheck findings and is required by patched module graph |
| golang.org/x/term | not directly required | 0.48.0 | Required by patched x/net/x/crypto module graph |
| Go module directive | 1.25.0 | 1.26.0 | Required by selected x/crypto, x/net, x/sys, x/text, and x/term module directives |

The proposed build toolchain is Go 1.27.5 with ARM64 builder `golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1`. Docker inspection confirms that digest is present as the image's RepoDigest as well as its local image ID. The current distroless Debian 12 image still reports the four Debian advisories; the Debian 13 nonroot candidate `gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5` produced a Trivy exit status of 0 with no findings. Its Go agent and FFmpeg static compatibility must be established by the authorized focused image and runtime checks before adoption.

The pre-edit root module graph contains 44 modules. Existing selected versions are Pion DTLS 3.1.10, x/crypto 0.48.0, x/net 0.50.0, x/sys 0.41.0, x/text 0.34.0 and x/term 0.40.0. Proposed versions and module sums were resolved from `proxy.golang.org`; their upstream tag commits and checksums are recorded in `/private/tmp/nex-cam-remediation-001/proposed-module-metadata.json` for this local assessment. The Go 1.26 module directive requirement is declared by each proposed x/* module's downloaded `go.mod`; the existing module graph is recorded locally at `/private/tmp/nex-cam-remediation-001/go-list-initial.txt`. Before edits, this dependency metadata must be copied into versioned run evidence, and the final module graph must be checked for unrelated upgrades.

Affected Dockerfile inventory from the repository:

| Target | Root module | Image role |
|---|---|---|
| `Dockerfile.camera-device-agent` | root `go.mod` | production and acceptance targets |
| `Dockerfile.camera-platform` | root `go.mod` | production |
| `Dockerfile.camera-webrtc-server` | root `go.mod` | production |
| `Dockerfile.camera-talkback-lab` | root `go.mod` | lab runtime and test stage |
| `Dockerfile.virtual-camera` | root `go.mod` | synthetic device runtime |
| `Dockerfile.virtual-camera-lab` | root `go.mod` | lab runtime |
| `virtual-devices/dlink-relay/Dockerfile` | separate module/build context | separate legacy relay; not changed absent evidence it consumes the root module |

Every shipped production target using the root module must be rebuilt and scanned after dependency changes. Acceptance/test targets must also be checked where they compile the changed source. The separate D-Link relay is outside the root module graph and will not be upgraded without a demonstrated dependency relationship.

The implementation plan is to change only versions and build inputs needed to address verified findings, preserve the acceptance-only FFmpeg boundary, keep credentials isolated and RTSP publishing contained, then rebuild and scan the exact affected production and acceptance image targets. The final source and built Go binaries will be checked with govulncheck; final images will be scanned by Trivy without suppressions. The exact Phase B two-camera acceptance and its denial, revocation, restart, reconnect, playback, and cleanup cases will be rerun against the rebuilt acceptance image. Changed image evidence will not reuse run-004 runtime results.

## Static FFmpeg coverage and owner decision required

Trivy's run-005 image results contain Debian and Go package records but no FFmpeg/libx264 package record. The pinned FFmpeg executable is statically linked, so this Trivy image output does not establish component-level vulnerability coverage for it.

The approved FFmpeg 9.0.2 artifact has external advisories describing CVE-2026-107675, CVE-2026-107676, and CVE-2026-107678 for versions through 9.0.2 ([NVD CVE-2026-107675](https://nvd.nist.gov/vuln/detail/CVE-2026-107675), [NVD CVE-2026-107676](https://nvd.nist.gov/vuln/detail/CVE-2026-107676), [GHSA-rp4v-7m3g-89vg](https://github.com/advisories/GHSA-rp4v-7m3g-89vg)). The FFmpeg project's [security page](https://ffmpeg.org/security.html) does not list these identifiers, and its [download page](https://ffmpeg.org/download.html) still identifies 9.0.2 as the latest stable 9.0 release; no patched stable artifact or fixed version was established in Phase A. The authorized synthetic command uses a constant lavfi testsrc2 input and writes raw H.264 to a pipe. It does not read SFTP, MP4, or HDR input. This describes the current test command's surface but does not suppress the advisories or prove the binary itself free of those defects.

Before Phase B, the owner must decide whether to:

1. keep the previously approved internal-only FFmpeg 9.0.2 artifact for this fixed-input synthetic acceptance path, with the three advisories and Trivy's static-binary coverage limitation reported as residual risk; or
2. expand the dependency correction to a new FFmpeg artifact or source build, which requires establishing a trustworthy patched source/revision, GPL notices/source obligations, encoder compatibility, and a new exact artifact approval.

No FFmpeg version, source, or build change is made pending this decision. If neither option satisfies the unchanged security criteria, this task remains blocked.

The architecture/security review found the plan bounded and preserving the established controls. Its requested module graph and image-target evidence were added above; it confirmed the owner decision on FFmpeg remains unresolved. Independent verification review confirmed authorization and scanner provenance, but found that run-004/run-005 exact image binding must remain **UNBOUND**, and requested a target-by-target build/binary/image gate matrix. It agreed Phase B must remain stopped pending the owner FFmpeg scope decision. The target matrix and exact identity issue remain open. No product modifications were reviewed or made.

## Resource preflight and execution status

The host is Apple Silicon ARM64, 8 GiB RAM, 36% free memory at the sampled preflight, and 23 GiB free disk. Docker Desktop reports 4 GiB and 8 CPUs. The only running container is unrelated Ollama, using approximately 17 MiB of its configured 3.8 GiB limit. Builds and tests will be serial. No container was started or stopped for this assessment. The current product runtime was not restarted and the previously recorded Phase B runtime evidence was not reused as new qualification.

## Evidence

- [Run-006 baseline summary](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/baseline-summary.json)
- [Trivy DB metadata](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/trivy-db-metadata.json)
- [Pinned toolchain and scanner provenance](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/toolchain-and-scanner-provenance.json)
- [Initial govulncheck result](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/govulncheck-initial.json)
- [Original Trivy result](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-005/trivy-results.json)

No pilot, production, or release qualification is claimed.
