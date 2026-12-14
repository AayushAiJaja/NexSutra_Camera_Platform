# NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001 — integrated remediation assessment

**Current status (2026-12-14): BLOCKED / NOT QUALIFIED pending final independent verification and owner acceptance.** The 28 Alpine package findings per virtual-device image found in run-009 were remediated with targeted package upgrades and both rebuilt images scanned with zero findings on a fresh Trivy database. Phase B Go/runtime evidence remains bound to unchanged Phase B image IDs. The owner-bounded run-011 inventory completes D02 within a proportional, non-exhaustive scope: five prior leads and two additional version-matching advisories were assessed against the exact controlled synthetic invocation. Vulnerable FFmpeg features remain in the static acceptance binary. No binary-wide clean claim, risk waiver, pilot qualification, or merge approval is made.

## Exact baselines and preservation

- Product repository: rupesh007/NexSutra_Camera_Platform
- Execution branch: codex/nex-cam-media-publisher-implementation-001
- Initial owner instruction: 871479d911d5dac291cd4c780322857a7617224e
- Option B authorization: d1cf7a3c37671f69b6681f0be3222a055ddebd72
- Alpine security closure authorization: 3e4de5a3c880502f5038f8f7cca52a6f325a09d9 (integrated by merge commit `6000ccc3c5fb329d4c7bf032d2e38ff49e0e12f4`)
- Authorization integration: 4312caca8b2720afbbce2d4204f53dc5c1b9b7da
- Latest Phase A evidence checkpoint: 519e754
- Earlier local-work preservation checkpoint: 03a4c5d497d55336f7807769df08d2347b4a179b
- NEAF: v0.1.0-operational.2 at fe35da4d1180d7b1fb17bf0cec0f1dc025c41854; clean detached read-only checkout
- Accepted RTSP containment: 013e597f935d94e568b47d0e3c93382399c6e6a3 remains in ancestry.

The dirty run-005 scan and updated Phase B report were inspected, checkpointed without alteration, and preserved before a history-preserving merge of the exact owner instruction. The earlier run-005 evidence remains unchanged.

## Baseline findings and advisory verification

The fresh Trivy 0.77.0 recheck of the same ARM64 acceptance image produced exit status **1** (findings present), with 66 findings: 2 Critical, 23 High, 27 Medium, 1 Low, and 13 Unknown. All 66 have fixed-version metadata; zero are unfixed. No ignore file, severity exclusion, or suppression was used.

All 62 Go package findings match CVE aliases in the official Go vulnerability database, and their fixed-version metadata matches the Go advisories. The four Debian findings were checked against Debian's security tracker. The complete original Trivy result remains in run-005; recheck status and counts are summarized in run-006.

Pinned govulncheck v1.11.0, built with the checksum-verified Go 1.27.5 toolchain, completed a source-level symbol scan with exit status **0**. Its JSON recorded 83 reachable finding events across 44 Go advisory IDs in Pion DTLS, x/net, x/crypto, x/sys, and x/text. These findings are retained for remediation; reachability is not used as a waiver. The official Go vulnerability database last-modified timestamp in the result is 2026-12-11T21:51:05Z.

### Historical image binding

Run-004 recorded Docker's local image ID `sha256:2b407cbd58e4031c36e229517f489bfccc809c231b904183ace8635edcf822a9`. Run-005's saved-image scan recorded config-blob digest `sha256:61e6b9023a7353e7881dbab7be3b4b6b46dcbd1f0147c8958af000d26eb38389`. The archive SHA-256 (`23000a8425714d0d2170e6ae569b8af53d4ae6526dcfa4860863ef1e7f70116b`), rootfs DiffIDs, and displayed runtime configuration/timestamp match the current tag export, but the config digests differ. This establishes content/rootfs equivalence, not identical immutable image identity. Per the task requirement, exact run-005 scan-to-run-004 image binding is **UNBOUND**; the old scan cannot serve as identity-bound qualification evidence.

## Approved targeted remediation plan and implementation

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

The proposed build toolchain is Go 1.27.5 with the ARM64 builder pinned to the index digest `sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1` or, preferably, its exact ARM64 manifest digest `sha256:65d3a95d796975da5652187b1a07f045db323be4f36a9549d40b7a6ae36f51dc`. Docker Buildx confirms the image index and ARM64 child manifest; the local config/image ID is recorded separately in run-007. The current distroless Debian 12 image still reports four Debian advisories; the Debian 13 nonroot candidate `gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5` produced a Trivy exit status of 0 with no findings. Go binary and FFmpeg compatibility must be established by the authorized build and runtime checks before adoption.

The pre-edit root module graph contains 44 modules. The reviewed plan was applied: Pion DTLS 3.1.10 → 3.1.15, x/crypto 0.48.0 → 0.60.0, x/net 0.50.0 → 0.64.0, x/sys 0.41.0 → 0.50.0, x/text 0.34.0 → 0.44.0, x/sync 0.19.0 → 0.25.0 (required by the selected graph), and the Go directive 1.25.0 → 1.26.0. `go mod verify` passed. Complete checksums, graph/MVS output, upstream tag commits and the selected module metadata are preserved in run-007. x/mod 0.42.0 and x/tools 0.52.0 remain transitive graph nodes, not direct root requirements. The pinned Go 1.27.5 toolchain exceeds the selected modules' Go 1.26.0 floor.

The changed root-module images were built for Linux ARM64. The production/default camera-agent target remains FFmpeg-free; its executable hash equals the acceptance executable hash. Acceptance images retain the approved static FFmpeg digest. The Debian-based production images now use the pinned Debian 13 nonroot ARM64 manifest. The virtual-camera images were rebuilt without cache so their existing Alpine package installation used the current v3.22 repository; it still supplied vulnerable versions, and the findings remain open.

### Target-by-target build, binary, and image oracle

The full gate matrix is versioned in [run-007/target-verification-matrix.json](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-007/target-verification-matrix.json). It records each output binary, final image base/role, FFmpeg presence, production/acceptance/lab status, govulncheck binary gate, Trivy gate, and required runtime or regression checks. At a high level:

| Dockerfile target | Output executable | Final image / role | Required verification |
|---|---|---|---|
| `Dockerfile.camera-device-agent` `production`/`default` | `/camera-device-agent` | distroless production; same default behavior, no FFmpeg | binary govulncheck; image Trivy; image boundary tests |
| `Dockerfile.camera-device-agent` `acceptance` | `/camera-device-agent` | distroless acceptance with pinned FFmpeg 9.0.2 | binary govulncheck; image Trivy; image boundary tests; full two-camera runtime |
| `Dockerfile.camera-platform` | `/camera-platform` | distroless production | binary govulncheck; image Trivy; focused tests |
| `Dockerfile.camera-webrtc-server` | `/camera-webrtc-server` | distroless production | binary govulncheck; image Trivy; focused tests |
| `Dockerfile.camera-talkback-lab` runtime | `/camera-talkback-lab` | distroless lab runtime | binary govulncheck; image Trivy; talkback tests |
| `Dockerfile.camera-talkback-lab` `test` | Go test command | Go/Alpine test image | image Trivy; test suite; source govulncheck with test config |
| `Dockerfile.virtual-camera` | `/virtual-camera-agent` | Alpine synthetic-device runtime (installs distro FFmpeg) | binary govulncheck; image Trivy; focused tests |
| `Dockerfile.virtual-camera-lab` | `/virtual-camera-lab` | Alpine lab runtime (installs distro FFmpeg) | binary govulncheck; image Trivy; virtual-lab regression/mutation |
| `virtual-devices/dlink-relay/Dockerfile` | separate source/build context | separate legacy relay | excluded from root-module upgrade; record independent module provenance only if root graph dependency is demonstrated |

Every root-module output and final image listed above is rebuilt and checked serially. The two camera-agent acceptance containers use the same acceptance image and are independently verified during the runtime run. The separate D-Link relay is outside the root module graph and is not upgraded without a demonstrated dependency relationship. Production/default and acceptance image identities are recorded separately even where binaries match.

The matrix explicitly excludes `Dockerfile.camera-h264-test` (unchanged Python/Playwright image; browser acceptance still runs against rebuilt services) and `virtual-devices/camera-001/Dockerfile` (standalone shell/Alpine image with no root Go build). The separate D-Link image is also excluded for its independent build context/module.

The scratch-only proposed `go.mod`/`go.sum`, complete module graph, MVS JSON, and upstream module metadata are versioned in run-007 for independent review. Compared with baseline, the proposed module file changes the Go directive to 1.26.0, upgrades the six targeted modules, and raises `golang.org/x/sync` from 0.19.0 to 0.25.0 as required by the selected graph. The proposal does not intentionally upgrade other root requirements. Source govulncheck `-json` exit 0 means analysis completed, not that no findings exist; JSON findings must be parsed as the oracle. The final source runs include both `govulncheck -json ./...` and `govulncheck -test -json ./...`; per-binary scans use `govulncheck -mode=binary -json <exact-built-binary>`. JSON mode exits 0 regardless of findings; human-readable mode returns exit 3 when findings exist. This behavior is captured in [the official command documentation](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck#section-documentation). Findings are evaluated from the JSON stream and each actual process status is recorded separately.

The bounded plan preserved acceptance-only FFmpeg packaging, subprocess environment isolation and RTSP containment. Every target in the root-module matrix was rebuilt and the affected test suites were run. The two camera-agent variants have byte-identical Go binaries. Trivy JSON mode used all severities, did not use `--ignore-unfixed`, and recorded actual exit codes. The Go/Distroless target scans returned zero findings. Each rebuilt virtual-device Alpine image has 28 findings: 7 High, 11 Medium and 10 Low; all records include fixed-version metadata, with no Critical, Unknown or unfixed records. They comprise duplicate package records for 14 distinct CVEs affecting BusyBox, OpenSSL and zlib. A no-cache rebuild confirmed the Alpine v3.22 repository still installs BusyBox 1.37.0-r20 and OpenSSL 3.5.9-r0, below the scanner database's listed fixed versions. These are unresolved image gates. The targeted Go changes did not cause them, but the task requires affected-image findings to be evaluated and does not permit waivers.

The final two-camera Phase B run used the exact Compose-built candidate images and passed: both camera agents authenticated independently and became healthy; start-stream commands completed semantically; the cameras published to independent MediaMTX paths with advancing RTP; browser playback decoded 128 H.264 frames at 320×240 and 67 frames at 480×270. Anonymous WHEP denial, invalid basic-auth denial, active grant revocation, continuity of Camera B during Camera A restart, Camera A WSS reconnect, post-reconnect command success, publisher/reader stop, grant revocation, graceful agent stop, secret log scan and task-resource cleanup all passed. This run does not close the Alpine image scan gate.

The exact Go/Distroless images used by the final runtime were rescanned by Trivy and returned zero findings. Their image/config IDs, all target image IDs, scanner reports, scanner database timestamp, binary hashes and FFmpeg hash are recorded in [run-009/qualification-summary.json](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/qualification-summary.json) and [run-009/image-inspect.json](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/image-inspect.json). The source-input manifest fingerprints 133 relevant Go files, module manifests, Dockerfiles, acceptance Compose configuration and acceptance scripts; its aggregate SHA-256 is `4a27bce66a407e21a3087bfdb2f95c643f6132418bad099be44aa36c96916c94`, based on parent commit `4312caca8b2720afbbce2d4204f53dc5c1b9b7da`. Trivy's process exit code is 0 even when it reports findings unless `--exit-code` is configured; JSON counts, not exit code alone, are the finding oracle.

govulncheck v1.11.0 was run in JSON source, source-with-tests and binary modes using Go 1.27.5. Source and source-with-tests each completed with exit 0 and zero `finding` events. Six distinct built Go executables (including the shared agent executable) each completed with exit 0 and zero `finding` events. The JSON stream also includes OSV advisory messages and SBOM records; those are not `finding` events. Official govulncheck documentation states that JSON mode exits 0 regardless of detected vulnerabilities, so the parsed event count is the result oracle. No unreachable-function or binary-symbol limitation is used as a waiver. The database timestamp was 2026-12-11T21:51:05Z.

## Track B — pinned FFmpeg 9.0.2 advisory applicability

Trivy's run-005 image results contain Debian and Go package records but no FFmpeg/libx264 package record. The pinned ARM64 executable is statically linked, so this Trivy output is not FFmpeg vulnerability coverage. Owner Option B (`d1cf7a3`) authorizes a targeted applicability assessment in parallel with Track A; it grants no residual-risk waiver and authorizes no replacement artifact.

The exact pinned artifact is `mwader/static-ffmpeg@sha256:f5d100…`, ARM64 manifest `sha256:a4207247…`, FFmpeg binary SHA-256 `fd63f670…`, source archive SHA-256 `ee80a25a…`, and build enables static GPLv3-or-later with libx264. Run-007 captures `-buildconf`, `-protocols`, and `-demuxers` output from that exact digest in network-isolated, read-only, resource-limited containers. The build does include `--enable-libssh`; `-protocols` lists `sftp`; and the MOV/MP4 demuxer is present. The vulnerable components are therefore compiled in. Trivy's omission must not be represented as non-applicability.

The findings are confirmed against NVD and upstream references: [CVE-2026-107675](https://nvd.nist.gov/vuln/detail/CVE-2026-107675) is missing host-key verification in the libssh SFTP handler (upstream fix commit `2b822b7f…`, PR 24384); [CVE-2026-107676](https://nvd.nist.gov/vuln/detail/CVE-2026-107676) can serialize uninitialized bytes from crafted HDR10+ metadata (upstream fix commit `2c2f6e96…`, PR 24590); [CVE-2026-107678](https://nvd.nist.gov/vuln/detail/CVE-2026-107678) can exhaust stack/CPU when freeing PSSH structures from crafted MP4 input (upstream tracking PR 24593; no fixed version was verified). The pinned 9.0.2 sources fall within the reported affected range.

The original Phase B camera-agent acceptance service sets `CAMERA_VIDEO_CODEC=h264`, `VIRTUAL_CAMERA_MEDIA_SOURCE=mock-sdk`, a known mock profile, fixed output dimensions/FPS and per-camera credentials. The mock SDK selects `syntheticH264Source`, whose argument vector is fixed: `-f lavfi -i testsrc2=size=...:rate=...`, libx264 encoding, and `-f h264 pipe:1`. It takes no external media URL, local user file, MP4, HDR side data, or SFTP address. The process is started directly without a shell through `ffmpegcmd.New`; the child environment is explicitly empty. The resulting raw H.264 bytes are read by Go and sent through the separately authenticated WebRTC session. RTSP containment remains in place and the FFmpeg command does not publish to RTSP. The two agents use internal-only Compose control networks; the FFmpeg child shares its agent's network namespace, so no claim is made that the binary itself is network-isolated. Its fixed argument construction does not invoke network protocols.

Applicability by finding for the authorized synthetic acceptance path:

| CVE | Trigger/affected feature | Feature compiled? | Fixed path invokes trigger? | Scoped assessment |
|---|---|---:|---:|---|
| CVE-2026-107675 | SFTP via libssh without server host-key verification | Yes | No; fixed lavfi input and `pipe:1` output, no URL or credentials are passed to FFmpeg | Not applicable to this fixed command path; latent if invocation/configuration expands |
| CVE-2026-107676 | HDR10+ metadata serializer receiving crafted HDR metadata with `tone_mapping_flag=0` | HDR-related utility is in FFmpeg build; no HDR metadata is generated or supplied by the fixed `testsrc2` source | No | Not applicable to this fixed input path; not a binary-wide clean finding |
| CVE-2026-107678 | MOV/MP4 demux of attacker-crafted PSSH boxes and recursive free | MOV/MP4 demuxer is compiled | No; no media file is opened | Not applicable to this fixed input path; latent if file input is introduced |

The specific camera-agent Phase B invocation demonstrates non-applicability at its controlled call site, not absence of vulnerable code in the static binary. The exact FFmpeg binary copied into the final runtime image has SHA-256 `fd63f670fb1ad8a9ce069bbdf01ffcba5de9b3a33531c220df139b3c1a8f7b0a`, matching the approved artifact. Production/default images exclude FFmpeg; only the internal synthetic acceptance image contains it. The security review confirmed the bounded assessment for these three findings. Any user-configurable URL/file input, external FFmpeg interface, or broader image use invalidates the assessment and requires review. This assessment does not establish that the FFmpeg artifact has no other vulnerabilities. Additional advisory leads surfaced during research, including decoder and protocol findings; they are not individually assessed here. The reviewers therefore block any binary-wide clean claim, but this report makes no such claim.

No FFmpeg artifact or build changes are proposed. The independent architecture/security review accepted the three-advisory call-site assessment within the fixed Phase B path and recorded a separate open limitation for other unassessed advisories; no residual-risk waiver is implied.

## Resource preflight and execution status

The host is Apple Silicon ARM64 with 8 GiB RAM; preflight showed 34% memory free and 12 GiB free disk. Docker Desktop reported 4 GiB and 8 CPUs. The unrelated Ollama container was left running. The two runtime attempts that began multi-service concurrent builds were interrupted before startup and their Compose resources were verified absent. The existing runner was minimally corrected to build its five declared services one at a time; 13 runner tests and 15 camera tests passed before the final runtime run. The final synthetic runtime used internal-only networks, no published host ports, and ephemeral credentials/certificates. Its harness verified graceful agent stop, secret-free logs, credential/certificate cleanup, and removal of containers/networks. No run-004 runtime evidence was reused.

## Superseding Alpine and FFmpeg closure update — run-010

The Phase B Compose topology does not contain `virtual-camera` or `virtual-camera-lab`; it builds two camera agents from the acceptance target and connects services over internal-only control/media networks. The separate `docker-compose.camera.yml` topology does not prove equivalent isolation for general use: the virtual camera receives camera/control tokens and a configurable read-only media mount on the project default network; the lab receives MediaMTX API credentials/control token and joins the MediaMTX camera-media network. Neither service is privileged or publishes a host port, but the Compose file does not establish that supplied credentials/media are always synthetic or that the simulator network/runtime is isolated from sensitive services. Therefore D01 deferral was not claimed for general Compose use. We applied the task-authorized targeted package remediation instead.

Both Alpine Dockerfiles now upgrade only the affected BusyBox, OpenSSL and zlib packages after installing the existing certificates/FFmpeg runtime. Serial ARM64 builds succeeded. The rebuilt images are `sha256:a0700573dd48ac8fa4f3e64fa3f129c7c03633617cfb0f57f57f599b49f48fe1` (`virtual-camera`) and `sha256:75e1838c5a3dff80e4ba233e281978585beaae97f97135941e6b593702f928b0` (`virtual-camera-lab`). Both contain BusyBox/busybox-binsh/ssl_client `1.37.0-r21`, OpenSSL libcrypto3/libssl3 `3.5.10-r0`, and zlib `1.4-r0`. Trivy 0.77.0 (binary SHA-256 `eb265d494ade6a6a90dbd0af98b3443e4c8787bd3e2b6f2c7863d73b253a84b2`) used its database updated `2026-12-14T01:16:37.704744553Z`, scanned all severities without ignore files or `--ignore-unfixed`, and reported **0 findings** for each exact image ID; actual scanner exit code was 0. The evidence includes full JSON, logs, database metadata, image inspect, and package-version outputs in [run-010](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/summary.json). The previous run-009 findings remain preserved as historical evidence.

The Alpine package change did not change Go source or the camera-agent/platform/WebRTC acceptance Dockerfiles. The rebuilt virtual-device Go binary hashes match the run-009 govulncheck-scanned binaries. The final Phase B Compose topology excludes these images, and the Phase B service image IDs and Compose file remain unchanged; therefore the exact successful run-009 two-camera runtime evidence remains applicable. A bounded no-network, read-only Alpine FFmpeg test generated two synthetic frames and encoded H.264 with libx264 successfully. This was a targeted affected-function check; the full Phase B runtime was not repeated because no Phase B artifact or path changed.

For D02, the exact approved static FFmpeg artifact and Phase B command remain unchanged. Run-007/run-010 assessed the five original/recovered leads. Run-011 captured the official FFmpeg Security page and checked its complete FFmpeg 9.0 section; it also assessed two additional version-matching advisories surfaced by that check: CVE-2026-125071 (JV decoder) and CVE-2026-135720 (DASH demuxer). The features are present, but none of the seven advisory triggers is supplied to the fixed generated-frame `lavfi testsrc2` to libx264 `pipe:1` command. This completes D02 with bounded scope; it is not binary-wide cleanliness. See [run-011 inventory and applicability record](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/ffmpeg-security-inventory.md). The former historical unidentified-lead blocker is resolved under D05's explicit scope decision; the upstream inventory is community-maintained and incomplete by design, and unreported vulnerabilities remain possible.

## Final reviews and acceptance status

- **Architecture/security review (run-009 historical):** The original review accepted Go remediation and the three scoped FFmpeg call-site assessments, while retaining the Alpine and binary-wide FFmpeg findings as open.
- **Verification review (run-009 historical):** The original review confirmed the exact Phase B scan/runtime bindings and identified that further FFmpeg leads were not enumerated.
- **Closure review (run-010):** Architecture/security review **PASS** for the scoped Alpine remediation and D01 disposition; verification review **PASS** for exact scan/package bindings and reuse of unchanged Phase B evidence. Its D02 inventory-gap finding is superseded by run-011.
- **Final D05 reviews:** Architecture/security **PASS** and verification **PASS** for run-011's bounded assessment. See [run-011 final review findings](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/final-review-findings.md).
- **Acceptance:** Overall **BLOCKED / NOT QUALIFIED / DO NOT MERGE** pending owner acceptance. No suppression, severity exclusion, fixed-version waiver, or binary-wide risk waiver has been applied.
- **Publication:** Authorized as a stacked draft PR and explicitly labeled BLOCKED / NOT QUALIFIED / DO NOT MERGE under D03. Publication will not imply qualification or merge approval.

## Evidence

- [Run-006 baseline summary](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/baseline-summary.json)
- [Trivy DB metadata](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/trivy-db-metadata.json)
- [Pinned toolchain and scanner provenance](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/toolchain-and-scanner-provenance.json)
- [Initial govulncheck result](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-006/govulncheck-initial.json)
- [Original Trivy result](../../../docs/camera-platform/evidence/NEX-CAM-MEDIA-PUBLISHER-IMPLEMENTATION-001/run-005/trivy-results.json)
- [Run-007 target verification matrix](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-007/target-verification-matrix.json)
- [Run-007 pre-edit module and toolchain verification](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-007/pre-edit-plan-verification.json)
- [Run-007 FFmpeg applicability record](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-007/ffmpeg-applicability.json)
- [Run-008 source/test govulncheck and regression evidence](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-008/govulncheck-final-source.json)
- [Run-009 integrated qualification summary](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/qualification-summary.json)
- [Run-009 final runtime evidence](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/phase-b-runtime-final/full-acceptance.json)
- [Run-009 Trivy and binary scan evidence](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009)
- [Run-009 test results and failed setup attempts](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/test-results.md)
- [Run-009 source-input manifest](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/source-input-manifest.json)
- [Run-009 independent review findings](../../../docs/camera-platform/evidence/NEX-CAM-DEPENDENCY-SECURITY-REMEDIATION-001/run-009/final-review-findings.md)
- [Run-010 Alpine remediation and current scan summary](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/summary.json)
- [Run-010 FFmpeg advisory applicability inventory](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/ffmpeg-advisory-applicability.md)
- [Run-010 independent review findings](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-010/final-review-findings.md)
- [Run-011 FFmpeg security inventory and applicability](../../../docs/camera-platform/evidence/NEX-CAM-ALPINE-SECURITY-CLOSURE-001/run-011/ffmpeg-security-inventory.md)

No pilot, production, or release qualification is claimed.
