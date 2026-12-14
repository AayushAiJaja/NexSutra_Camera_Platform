# NEX-CAM-STACK-CONSOLIDATION-001 — PR #2–#9 consolidation review

**Disposition:** integrated candidate assembled; draft integration PR will remain **BLOCKED / PENDING OWNER ACCEPTANCE**. No existing PR or main was merged, retargeted, closed, or rewritten. This review does not grant pilot, production, physical-device, or release qualification.

## Authority and baselines

- Product repository: `rupesh007/NexSutra_Camera_Platform`.
- Instruction branch/commit: `docs/nex-cam-stack-consolidation-001` / `7ac0bc3569f10c0bcb75a39c649ad0931c137373`.
- Pinned remote main: `893552e009eb16d41634d1d1c86b39cb5fe305f9`.
- NEAF: `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`, clean detached checkout.
- Accountable owner: Rupesh Basnet; risk HIGH; authorization expires `2026-12-14T22:00:00Z`. Execution began and remains within the authorization window.
- Owner decisions D06–D08 authorize the exact bounded FFmpeg D02 assessment, the exact Phase B synthetic results at PR #9, and review of PRs #2–#9. They do not authorize any other pilot requirements or a merge to main.
- Integration branch: `codex/nex-cam-stack-consolidation-001`, created from pinned main.

## Remote identity verification

GitHub readback verified all eight PRs against the exact task pins. All are open drafts, unmerged, and have no submitted GitHub review records. The PR bodies and committed reports/evidence were inspected; their independent review findings are in the PR evidence bundles, not GitHub review submissions.

| PR | Exact head → base | Reconciled result | Acceptance recommendation |
|---|---|---|---|
| [#2](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/2) | `2640b7252ba96aca7c4cef99d49b7efae3521d43` → `893552e009eb16d41634d1d1c86b39cb5fe305f9` (`main`) | Read-only readiness assessment and roadmap; it explicitly says no readiness gate passed and owner decisions remain open. Its proposed next step became PR #3. | Accept as a planning/readiness record only. Do not treat recommendations or historical evidence as owner approvals or qualification. |
| [#3](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/3) | `e1ca86e0d53caa1a6cd883ca572d054d4f7f0dfa` → pinned `main` | Corrected fixture reached services; unified agent failed because H.264 selection was not propagated. Canonical A05/A06 and subscriber gates were blocked/not run. PR #4 fixes the identified codec wiring defect. | Accept the blocked outcome and sanitized evidence as historically accurate; do not accept it as a passing slice. Preserve remaining identity/subscriber obligations. |
| [#4](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/4) | `6b74785ff0987db5a7953e17f6c5010e57dcbdda` → PR #3 head | Minimal codec propagation with defaults and H.264 restrictions preserved; focused Go tests/vet passed. Runtime authenticated connectivity passed, but publisher readiness failed and playback was not run. Later PR #5 diagnosed missing FFmpeg and PR #9 qualified the approved synthetic path. | Recommend accept the scoped code correction and regression result; use PR #9 for the later synthetic runtime disposition. This does not close broader acceptance obligations. |
| [#5](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/5) | `2fb688aa33e18b228f577bdd6d5598f2c541e019` → PR #4 head | Phase A corrected semantic command-result verification, reproduced failure, and identified missing FFmpeg in the acceptance image. Proposed Phase B only; product correction awaited approval. | Recommend accept the diagnostic/harness evidence. The proposal was later approved and implemented in PR #9; retain the failure run as history. |
| [#6](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/6) | `7966f3764b5a31e340d549825f5b85d5d87803e6` → PR #5 head | Go FFmpeg/ffprobe child environments and Python children were isolated; sentinel/mutation and focused regressions passed. Per-caller observation and real AVFoundation launch were NOT RUN. PR #8 corrected a review-status inconsistency in the report. | Accept within the owner-accepted verified environment-isolation scope only. Preserve the NOT RUN limits; no broader subprocess claim. |
| [#7](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/7) | `f4766434ac9277a84e44a4b8184d63a78592a8b7` → PR #6 head | Diagnosis found credential-bearing RTSP URL user-info in virtual-lab FFmpeg argv; no secure CLI mechanism was supported within its scope. It is not exercised by the Phase B H.264→Pion/WHIP runner. No correction was implemented in this PR. | Accept as diagnosis only. PR #8 contains the exposed capability; it does not supply a secure replacement. |
| [#8](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/8) | `013e597f935d94e568b47d0e3c93382399c6e6a3` → PR #7 head | Owner accepted the fail-closed virtual-lab publishing containment within its verified scope. Focused Go/Python/mutation checks passed; actual RTSP publishing was intentionally NOT RUN. Existing authentication/path checks, ODM path and legacy ingestion were preserved. | Accept the contained state within the owner-accepted scope. Keep virtual-lab publishing disabled until a separately approved secure replacement; do not infer RTSP publisher qualification. |
| [#9](https://github.com/rupesh007/NexSutra_Camera_Platform/pull/9) | `090bd291d34d7159e67d8a59eaef74c3e7582acd` → PR #8 head | D06 accepts bounded FFmpeg D02 assessment; D07 accepts the Phase B synthetic results at this exact head. Go remediation, Alpine scan closure, two-camera authenticated publishing/decoded H.264, denial/revocation/restart/reconnect/cleanup evidence and final independent reviews are recorded. D02 is bounded and not a binary-wide clean claim. | Recommend accept only those exact D06/D07 results and evidence. Do not generalize to arbitrary FFmpeg input, physical cameras, pilot/production, OIDC/BFF, canonical A05/A06, or release qualification. |

Recommendations are engineering advice for the owner. D08 authorizes consolidation review; it does not itself accept PRs #2–#5 or authorize merging any PR.

## Candidate construction and evidence integrity

The isolated branch preserves the exact PR head commits and their original ancestry using merge commits. PR #2 was merged first, followed by PRs #3–#9 in dependency order; the exact instruction commit was then merged to preserve authorization and specification provenance. No source conflicts occurred. The candidate contains all eight PR heads as ancestors. Existing branch refs and PR metadata were not changed.

At integration checkpoint `adc01e61af1c5f4e468d167eb965bc3df898bee8` (tree `2006d4eb45f10500ad4b10f930643369456ff530`), comparison against PR #9 showed only five added documentation files from PR #2 and the consolidation instruction/specification. The implementation directories (`cmd`, `internal`, `scripts`, `virtual-camera`, `virtual-devices`), Go manifests, camera Dockerfiles and acceptance Compose file have identical tree/blob identities to PR #9. Detailed identities and evidence reuse rationale are in [candidate validation](../../../docs/camera-platform/evidence/NEX-CAM-STACK-CONSOLIDATION-001/integrated-candidate-validation.md); exact remote PR facts are in [the identity matrix](../../../docs/camera-platform/evidence/NEX-CAM-STACK-CONSOLIDATION-001/pr-identity-matrix.json).

This means the historical PR #3/#4 failures remain visible as historical results, while PR #9's successful synthetic results remain bound to unchanged source, image, Compose and runtime evidence. PR #7's material argv finding is reconciled by PR #8 fail-closed containment, not by claiming a secure RTSP publisher exists. The five prior and two additional FFmpeg leads and Alpine simulator results are not reopened; D06/D07 apply only within their approved exact scope.

## Verification and resource status

- All PR head/base identities, draft/open/unmerged state and zero GitHub review submissions were read back.
- All eight PR heads and the task instruction commit are ancestors of the candidate; the candidate is based on the exact pinned main.
- Implementation tree comparison against PR #9 is exact for all listed source/build paths; integration adds docs only.
- Integration-only diff hygiene is clean. The full aggregate main-to-candidate `git diff --check` reports trailing whitespace inside preserved historical evidence/log/manifest files. Those source blobs were not modified because provenance preservation takes precedence; this is recorded rather than hidden.
- Disk preflight showed about 10 GiB free and 95% filesystem use. Work was limited to serial Git merges and documentation review. No build, container, runtime, hosted CI, or global cleanup was performed. Existing successful regression/runtime evidence was reused because no tested source or artifact changed.
- Independent architecture/security and verification reviews **PASS**; findings are recorded in [the review record](../../../docs/camera-platform/evidence/NEX-CAM-STACK-CONSOLIDATION-001/review-findings.md). Both support draft publication and retain owner acceptance as the merge gate.

## Safe merge plan and remaining blockers

Do not merge PRs #2–#9 separately into main. After independent reviews and owner approval of this exact integrated candidate, use one authorized merge of the single integration PR to pinned main. This exposes the reconciled tree atomically and keeps the failed intermediate candidates out of main as standalone states. The integration merge retains every original head in ancestry. Afterward, verify each original head is an ancestor of main and reconcile the original open PRs as incorporated/superseded; do not rewrite their branches. Any closing/retargeting of originals must follow the approved merge plan and owner authorization.

Current blocker: owner acceptance and merge authorization for the exact integrated candidate. Other product gaps remain outside this consolidation: physical ODM/WAN qualification, secure onboarding and OTA ownership, subscriber/tenant production operations, talkback qualification if required, recording, and the disabled virtual-lab RTSP publisher replacement. The 23 backlog items and OBL-001–OBL-010 remain open unless separately accepted under their own evidence. The integrated PR is not product-qualified or release-qualified.
