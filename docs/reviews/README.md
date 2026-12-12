# NexSutra Camera Review Framework

This framework reviews the NexSutra Wi-Fi Camera Platform without implementing
corrections. It uses native Codex project agents, keeps review agents read-only,
and stores reports under this directory. Findings become separate implementation
tasks.

## Invocation

Open Codex at the repository root and issue one of the prompts below. The
`engineering_orchestrator` selects and coordinates relevant camera specialists
for review tasks. In a non-interactive run, use the same orchestrator:

```sh
codex exec -C "$PWD" "Use engineering_orchestrator. Review the current Git diff as a Change Review. Preserve all work and write the five report artifacts."
```

Codex CLI 0.162.1 has no `--agent` selector on `codex exec`; the root agent uses
the project instruction to dispatch the named orchestrator role. Interactive
Codex use works the same way. If custom role dispatch or native subagent tools
are unavailable, the root follows the sequential fallback below and records the
limitation in `coverage.md`.

## Review modes

Use one lead invocation for each mode:

```text
Use engineering_orchestrator. Targeted Review: SIM-01C.3 reader ownership and cleanup. Compare against <baseline SHA if applicable>.
Use engineering_orchestrator. Change Review: compare the current branch to origin/main. Include changed callers and tests; preserve unrelated dirty changes.
Use engineering_orchestrator. Full Camera Platform Review at HEAD <sha>.
Use engineering_orchestrator. Run a security-focused review of <paths/phase>, including authorization, tenant isolation, credentials, media grant expiry, and camera/microphone privacy.
Use engineering_orchestrator. Production Readiness Review for the camera-only deployment. Separate lab evidence from physical-device and production evidence.
Use engineering_orchestrator. Re-review unresolved findings REV-<run>-F-001 and REV-<run>-F-004 against their recorded follow-up status.
```

Change Review must state a comparison baseline. If none is supplied, report the
chosen baseline (`origin/main` when available, otherwise the current branch's
merge base) in every run artifact. Inspect the exact diff, changed tests, callers,
and dependencies. Do not absorb unrelated dirty work into the review scope.

## Native Codex setup

`.codex/config.toml` enables native multi-agent delegation, allows nesting for
root → orchestrator → specialists, and sets
`max_concurrent_threads_per_session = 2`. The orchestrator must read this value
for each run and dispatch no more than two children in a batch. Historical
reports may reflect a different runtime; they do not override current config.
Each `.codex/agents/*.toml` file is a project-scoped custom agent. The ten
specialist files and one lead file are registered native Codex agents, not just
Markdown personas. Agents use read-only sandbox settings. Codex propagates the
active parent permission policy to spawned agents; use a read-only parent for
review execution when reports are to be captured manually, or workspace-write
only when the orchestrator is explicitly producing report artifacts. The
orchestrator instruction permits writes only beneath a new `docs/reviews/`
run directory and this directory's index. Review agents never write.

Project configuration can be validated locally with:

```sh
codex --strict-config -C "$PWD" --version
```

The CLI version and registered profiles should be recorded in
`coverage.md`. Record each child launch attempt and outcome, including the exact
runtime error when launch fails. A role counts as an independent result only
when its child result is received. If dispatch fails, the lead may apply the
documented sequential fallback, but must label it as the lead's perspective;
fallback coverage is not specialist-agent coverage and must not be scored as
independent agent performance. Do not enable a paid/external API service or add
an orchestration dependency; agents use the signed-in Codex runtime.

## Routing

Select agents from both changed paths and the behavior being reviewed. The
orchestrator should use the smallest set that covers the change, add boundary
reviewers for cross-cutting behavior, and dispatch at most two specialists in a
batch in the nested workflow. Always include Agent 08 for changes that materially
alter tests or for a milestone review. Always include Agent 05 when identity,
authorization, credentials, media grants, camera commands, or microphone access
changes. The lead reads specifications itself and checks integration boundaries.

| Agent | Native role | Primary coverage |
|---|---|---|
| 01 | `camera_webrtc_media` | WebRTC, ICE, SDP, RTP, browser, Pion, MediaMTX |
| 02 | `camera_connectivity_device` | Camera identity, ONVIF/RTSP, TLS, NAT, firmware protocols |
| 03 | `camera_control_audio` | Camera commands, PTZ, microphone, reverse audio |
| 04 | `camera_go_concurrency` | Go backend, contexts, process ownership, concurrency |
| 05 | `camera_security_privacy` | Authentication, authorization, tenant isolation, privacy |
| 06 | `camera_lifecycle_reliability` | Runtime state, startup, recovery, cleanup, SIM-01 |
| 07 | `camera_frontend_ux` | Camera UI, subscriber experience, browser lifecycle |
| 08 | `camera_testing_verification` | Tests, fixtures, determinism, CI and evidence labels |
| 09 | `camera_deployment_observability` | Compose, operations, logs, capacity, graceful shutdown |
| 10 | `camera_architecture_odm` | Product boundary, abstractions, ODM assumptions |

Component map (actual paths should be reconfirmed for each run):

- Go camera platform: `isp_management_abstraction/cmd/camera-platform/`,
  `internal/{cameraapi,cameras,media,virtualcamera,virtualcameralab,cameralink,cameraconnectivity,cameratalkback}/`.
- Device/stream agents and simulation: `cmd/camera-device-agent/`,
  `cmd/virtual-camera-agent/`, `virtual-camera/`, `virtual-devices/`, and
  `simulators/`.
- Deployment and MediaMTX: `isp_management_abstraction/docker-compose*.yml`,
  `mediamtx*.yml`, camera `.env.example` files, and `virtual-devices/` Compose.
- Browser camera experiences: `web_acs_integration/TechMind_GenieACS_Integration_FIXED/`
  and `simulators/mobile-client/`.
- Governing architecture and validation: `isp_management_abstraction/docs/01`–`08`,
  camera ADRs, roadmap, phase evidence, and `.github/workflows/ci.yml`.

## Cross-component scenarios

For a selected scenario, review each boundary and dispatch the corresponding
specialists. Add specialists required by the changed implementation even if
they are not listed as primary below.

| Scenario | Boundary sequence | Lead specialists |
|---|---|---|
| A — Camera startup | Registration → authentication → connectivity → publisher → MediaMTX readiness → subscriber playback | 02, 04, 05, 06, 07, 08, 09, 10; add 01 for WebRTC |
| B — Camera shutdown | Subscriber/player disconnect → reader teardown → publisher/process cleanup → resource release | 01, 04, 06, 07, 08, 09 |
| C — Network recovery | Network loss → detection → reconnect → stream restoration → viewer recovery | 01, 02, 04, 06, 08, 09 |
| D — Concurrent subscribers | Assignment/auth → grants → WebRTC resources → independent teardown | 01, 05, 06, 07, 08, 09 |
| E — Audio talkback | Permission → audio transport → camera receiver → cancellation → cleanup | 01, 03, 04, 05, 06, 07, 08, 09 |
| F — PTZ control | Subscriber identity → camera ownership → capabilities → command → response | 02, 03, 04, 05, 07, 08, 10 |
| G — Platform restart | Process restart → state reconciliation → reconnect → media restoration → stale cleanup | 01, 02, 04, 06, 08, 09 |
| H — ODM compatibility | New model → identity/provisioning → protocol → capabilities → canonical adapter boundary | 02, 04, 05, 08, 09, 10 |

## Review safety and verification

- Reviews are read-only. Do not edit production code, test assertions, fixtures,
  deployment settings, or CI. Do not stage, commit, push, reset, stash, or clean.
- Preserve dirty changes. Record branch, HEAD, baseline, and dirty status before
  analysis. Label unrelated work without expanding the target.
- Before dispatch, record the requested mode, exact scope, comparison baseline,
  affected components and behavioral boundaries, selected reviewers, and the
  routing reason for each reviewer. After report creation, compare changed paths
  with the initial inventory. Only a new run directory and the appended index
  row are permitted review writes. Never revert unexpected changes; report them
  and stop making further writes.
- Do not start, stop, or recreate services. Do not run hardware-dependent or
  potentially disruptive integration tests. Check prerequisites first; mark
  unavailable checks BLOCKED.
- Do not print `.env`, credentials, tokens, private media paths with secrets, or
  private video content. Report only secret type and location if found.
- Prefer existing commands. Safe examples include `go test ./...`, `go test
  -race ./...`, `go vet ./...`, `gofmt -l`, `git diff --check`, and static
  frontend tests, but only run them when the scope and environment make them
  non-disruptive. Do not claim a test passed unless its output was observed.
- Do not call a missing test a functional defect. Track it as a test gap. Report
  physical ODM, residential WAN/NAT/TURN, cloud scaling, and production identity
  as unverified unless directly evidenced.

Every verification item is one of `PASS`, `FAIL`, `BLOCKED`, `NOT RUN`, or
`NOT APPLICABLE`. The specialist cannot change this status during synthesis.
For each finding, identify evidence provenance as source inspection, test
output, specification, or inference. Label inference and state its basis.
Attribution must distinguish `independent specialist result`, `lead sequential
fallback perspective`, and `lead synthesis`.

## Severity and finding standard

- **P0 — Critical:** immediate unauthorized access, serious privacy breach, or
  catastrophic release blocker.
- **P1 — High:** major functional failure, reproducible deadlock, significant
  leak, broken recovery, or serious reliability defect.
- **P2 — Medium:** important correctness issue, incomplete error handling,
  meaningful test gap, or operational weakness.
- **P3 — Low:** minor maintainability/documentation issue with actionable impact.

Do not inflate severity. Deduplicate by root cause; preserve distinct impacts
when they require separate fixes. Each finding uses this schema:

```text
Finding ID: REV-<run-id>-F-<NNN>
Severity: P0 | P1 | P2 | P3
Category: code defect | architecture defect | security vulnerability | missing test | operational risk | unverified assumption | deferred production requirement
Specialist: Agent NN / native role
Component: package/service/boundary
Location: path/to/file.ext:line
Evidence: exact code path, observed test/log, or specification contract
Trigger: concrete precondition and action
Impact: actual or likely user/system consequence
Recommendation: proposed correction for a separate implementation task
Regression test: test that would demonstrate the correction
Confidence: high | medium | low
Verification: PASS | FAIL | BLOCKED | NOT RUN | NOT APPLICABLE (explain)
Evidence provenance: source inspection | test output | specification | inference
Attribution: independent specialist result | lead sequential fallback perspective | lead synthesis
Status: OPEN | ACCEPTED | FIXED | DEFERRED | REJECTED (with evidence)
```

Only actionable findings introduced by the review target belong in `findings.md`.
Plausible risk, missing evidence, and deferred production work must be labeled
as such, not presented as confirmed defects.

## Report completeness validation

After writing the five artifacts, run the report validator:

```sh
python3 docs/reviews/validate_report.py docs/reviews/<run-id>
```

It checks required artifacts, unresolved template placeholders, run metadata,
finding fields, verification statuses, and an index link. It does not judge the
technical correctness of findings or prove that the report's claims are true.
Inspect the final Git status and ensure only the new report directory and
`docs/reviews/index.md` changed as a result of review work.

## Report history and unresolved findings

Create a new unique directory for every review, for example
`docs/reviews/2026-10-12-sim-01c3-766f3a9/`. Never overwrite a prior report.
Copy the five files from `templates/` and fill every required section. Append a
row to `index.md` with run ID, date, scope, HEAD, recommendation, and unresolved
finding IDs. When a later review resolves an item, update the index status and
link the resolving review; do not erase the original finding. Use the same
finding ID in follow-up reviews and mark `FIXED`, `ACCEPTED`, `DEFERRED`, or
`REJECTED` only with evidence. Keep finding history immutable in the original
run directory.

## Sequential fallback

When native subagent delegation is unavailable, the lead applies each selected
specialist prompt in sequence as a separate analysis pass. It labels each pass
`sequential fallback`, avoids claiming agents were invoked, applies the same
scope and evidence standard, and records the limitation in `coverage.md`.
Sequential fallback can provide structured review but does not satisfy a claim
that parallel agent execution was verified.
