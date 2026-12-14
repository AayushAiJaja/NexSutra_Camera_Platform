# Integrated candidate validation record

## Baselines and ancestry

- Remote `main` and local `origin/main`: `893552e009eb16d41634d1d1c86b39cb5fe305f9`.
- Instruction/authorization head: `7ac0bc3569f10c0bcb75a39c649ad0931c137373`.
- Pinned NEAF checkout: tag `v0.1.0-operational.2`, commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`; clean and detached.
- Isolated branch: `codex/nex-cam-stack-consolidation-001`, created from pinned main.
- Integration checkpoint before this report/evidence was added: commit `adc01e61af1c5f4e468d167eb965bc3df898bee8`; tree `2006d4eb45f10500ad4b10f930643369456ff530`.
- History-preserving merge commits were created for PR #2, then PR #3 through #9 in dependency order, then the exact consolidation instruction commit. All eight published PR head commits and the instruction commit are ancestors of the candidate. Existing branch refs and PR states were not rewritten.

## Tree comparison

Comparing the integration checkpoint to exact PR #9 head `090bd291d34d7159e67d8a59eaef74c3e7582acd` shows only five additional documentation files from PR #2 and the task authorization/specification:

```text
A docs/camera-platform/PILOT-ENGINEERING-ROADMAP.md
A docs/camera-platform/PILOT-OWNER-DECISIONS.md
A docs/camera-platform/tasks/NEX-CAM-PILOT-READINESS-001.md
A docs/camera-platform/tasks/NEX-CAM-STACK-CONSOLIDATION-001.md
A reports/engineering/tasks/NEX-CAM-PILOT-READINESS-001.md
```

Implementation subtree identities match PR #9 exactly:

| Path | Git tree/blob identity at PR #9 and integration checkpoint |
|---|---|
| `cmd` | `83267065ba5bcabe2d5e70c23cd5df839c5eb1b3` |
| `internal` | `ce047a21640bbcb4eb8fdadc5c8b8252e457d945` |
| `scripts` | `05043558d0afc4f2058b7c961553db6447ad69f5` |
| `virtual-camera` | `f5a6f58655590444ef39ae335d6e6e80eae214ca` |
| `virtual-devices` | `4be1e02d020e7da6c2786f4bfb4456e362564ecb` |
| `go.mod` | `7709a618635fad79bc0ecd6c89f6d51a89f66efc` |
| `go.sum` | `b233b4dccabe017b6d8486afa2fe5b309c98b741` |
| `Dockerfile.camera-device-agent` | `2382fbbe66c2077e4ce9b59c305212eee532cac7` |
| `Dockerfile.camera-platform` | `a3d35db15f2430771599e23efffb060fb87ba330` |
| `Dockerfile.camera-webrtc-server` | `ebccfa550e8d2d7b5545e3199a2556a99c47e260` |
| `Dockerfile.camera-talkback-lab` | `4c5a2754217eaa46be601510169d9bae7933bb6b` |
| `Dockerfile.virtual-camera` | `7f831a5bfb2592485266d7c0cd7227c3ba5d2be8` |
| `Dockerfile.virtual-camera-lab` | `d7a9a715c7954a97695aea541d4b434b8b8bdef0` |
| `docker-compose.odm-emu-acceptance.yml` | `23d36ebf906f985da86f6e9ee4a3e0d7a5252adc` |

PR #2 and the consolidation specification add documentation only; no product source, test harness, build recipe, runtime configuration, or historical evidence blob differs from PR #9 at this checkpoint.

## Existing evidence binding and reuse

- PR #3's evidence remains correctly marked incomplete/blocked; its unified H.264 configuration failure is addressed by PR #4.
- PR #4's focused codec tests remain valid for the identical `cmd` tree. Its failed publisher-readiness attempt is superseded by PR #5 diagnosis and the later accepted Phase B result; it is retained as historical evidence.
- PR #5's semantic command oracle, failure reproduction and diagnosis are retained; the proposed acceptance-only FFmpeg target was later approved and is present in PR #9.
- PR #6 environment isolation and PR #8 report-status correction are retained; owner acceptance applies within PR #6's verified scope. Per-caller observation and real AVFoundation process launch remain unverified as the source report states.
- PR #7 diagnosis is retained; PR #8 closes the exposure by disabling the virtual-lab publishing path, not by delivering a replacement publisher.
- PR #8 containment source and focused/mutation evidence are retained unchanged; actual virtual-lab RTSP publishing was intentionally not run.
- PR #9 D06/D07 synthetic evidence is unchanged. The two-camera acceptance, Go remediation, Alpine scans, FFmpeg assessment and exact identities remain bound to the same PR #9 tree/source/artifacts; consolidation added no implementation changes that invalidate those records.
- The run-009 Phase B runtime, run-010 Alpine scans and run-011 FFmpeg assessment are not repeated. The integration candidate's implementation tree is byte-identical to PR #9.

## Validation and resource boundary

- GitHub PR readback: all eight head/base SHAs, open/draft/unmerged status and zero submitted review records match the task pins.
- Git ancestry: all eight PR heads plus the exact instruction commit are ancestors of the integrated candidate.
- No merge conflicts occurred.
- Integration-only `git diff --check` against PR #9 is clean. The full baseline-to-candidate check surfaces trailing whitespace in preserved historical evidence/log/manifest files from earlier PRs; those blobs were left unchanged to preserve evidence provenance.
- Local free disk at preflight was about 10 GiB (95% filesystem use). The consolidation used serial Git merges only; no builds, runtime tests, containers, networked services, hosted CI, or global cleanup were run.
- Existing qualified tests and runtime evidence were reused because relevant implementation trees and artifact identities are unchanged. Documentation-only validation will be recorded with the final report.
