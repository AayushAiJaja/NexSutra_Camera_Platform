# Bounded FFmpeg security inventory review

Check time: `2026-12-14T09:48:54Z`  
Primary source: [FFmpeg Security](https://ffmpeg.org/security.html)  
Captured source: `ffmpeg-security.html`, SHA-256 `7655392e1e628a033f2f99440aad4fb96628d2f304813f6ad12103e88e3db07e`

## Inventory coverage

The final authoritative inventory check reviewed the upstream FFmpeg Security page and its complete **FFmpeg 9.0** section as captured at the time above. The release section lists these eight unique CVE identifiers as fixed in the 9.0 release line: CVE-2026-8461, CVE-2026-12706, CVE-2026-30997, CVE-2026-30998, CVE-2026-30999, CVE-2026-66038, CVE-2026-70629, and CVE-2026-70631. The pinned artifact is upstream FFmpeg 9.0.2, built from the 9.0.2 source archive (provenance in the implementation report). The official inventory does not identify a newer fix commit in that section which would be absent from 9.0.2; the source page does not itself prove each patch's binary inclusion.

The page also has a `git master` section and sections for other release lines. Their entries are not treated as 9.0.2 findings unless the source associates them with the 9.0 release section. This is a bounded upstream-maintained inventory check, not a search of every vulnerability database, issue tracker, unreleased report, downstream backport, or source-code defect. The page itself says its CVE list is community-maintained and invites reports of omissions. No exhaustive vulnerability-absence claim is made.

## Concrete additional advisories surfaced and assessed

During this final check, two separately published advisories were found that explicitly identify FFmpeg through 9.0.2 or FFmpeg 9.0 before 9.1. They are not listed in the captured upstream release inventory. They were assessed rather than silently treated as clean:

| Advisory | Feature and affected range | Exact artifact feature | Trigger on fixed Phase B command | Disposition |
|---|---|---:|---|---|
| [CVE-2026-125071](https://nvd.nist.gov/vuln/detail/CVE-2026-125071) | JV decoder null dereference from an oversized JV packet; NVD/VulnCheck reports FFmpeg through 9.0.2 | Present: `jv` decoder and `jv` demuxer are listed in the exact-artifact run-010/run-007 inventories | No. Phase B creates frames with `lavfi testsrc2`; it does not call a decoder with a JV packet or accept an input file/stream | Not applicable to this fixed command path. The static binary retains the vulnerable feature; applicability changes if arbitrary media decoding is introduced. |
| [CVE-2026-135720](https://nvd.nist.gov/vuln/detail/CVE-2026-135720) | DASH demuxer null dereference from a crafted MPD lacking codec metadata; affected FFmpeg 9.0 before 9.1, upstream fix in 9.1 | Present: `dash` demuxer is listed in the exact-artifact run-007 inventory | No. The command has no MPD, URL, network input, or demux operation | Not applicable to this fixed command path. The static binary retains the vulnerable feature; applicability changes if DASH input is introduced. |

These are feature-level vulnerabilities in the acceptance binary, not vulnerabilities in the generated `testsrc2` frames or H.264 encoder output. They were assessed against the same immutable FFmpeg 9.0.2 artifact and fixed input/output vector used by the five prior leads. Neither requires changing the artifact for the approved synthetic-only execution path under D05's proportional assurance decision. This is not a general waiver for decoding untrusted input.

## Five authorized leads and residual exposure

The three original leads and two recovered leads remain as assessed in run-007/run-010:

| Advisory | Affected capability present | Fixed call-site trigger supplied? | Scope result |
|---|---:|---:|---|
| CVE-2026-107675 (SFTP/libssh host-key verification) | Yes | No SFTP URL or external network input | Not applicable to fixed invocation; feature remains present |
| CVE-2026-107676 (HDR10+ metadata serialization) | Yes | No HDR10+ metadata input/output | Not applicable to fixed invocation; feature remains present |
| CVE-2026-107678 (MOV/MP4 PSSH recursive free) | Yes | No file or container input | Not applicable to fixed invocation; feature remains present |
| CVE-2026-125175 (flashsv/flashsv2 decoder disclosure) | Yes | No FLV/FSV1 bytes reach a decoder | Not applicable to fixed invocation; feature remains present |
| CVE-2026-107696 (RTSP redirect loop) | Yes | No RTSP URL or network input | Not applicable to fixed invocation; feature remains present |

Exact artifact identity: `mwader/static-ffmpeg@sha256:f5d100184884eb3e82b0eb14bb5ebf98da99826ac824989720297fb9ef21c822`; ARM64 FFmpeg binary SHA-256 `fd63f670fb1ad8a9ce069bbdf01ffcba5de9b3a33531c220df139b3c1a8f7b0a`. The existing command construction is fixed `-f lavfi -i testsrc2=...` to libx264 `-f h264 pipe:1`, launched without a shell with an explicitly empty environment. Run-007/run-010 provide build-configuration, demuxer, protocol and decoder inventories; run-009 provides the unchanged synthetic runtime binding.

Residual uncertainty: static binary features remain reachable if command construction, media-source policy, artifact distribution, or acceptance-image use expands. Trivy does not provide static-binary coverage here. This assessment covers the five authorized leads, the eight unique CVEs in the official FFmpeg 9.0 security-page section, and the two additional concrete version-matching advisories found and assessed above. It cannot establish that no other advisories or source-level defects exist. A material change from generated-only input requires a new assessment before use.
