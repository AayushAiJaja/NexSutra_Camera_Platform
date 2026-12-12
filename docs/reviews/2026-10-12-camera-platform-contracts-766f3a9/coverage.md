# Review Coverage

- **Run ID:** `2026-10-12-camera-platform-contracts-766f3a9`
- **Codex CLI version:** NOT AVAILABLE from the current tool environment; no CLI command was run.
- **Native custom-agent roles discovered:** 11 project TOML profiles in `.codex/agents/`, including `camera_review_orchestrator`; this collaboration interface did not expose a profile selector. Generic native subagents were invoked with bounded read-only specialist tasks.
- **Orchestration:** native parallel/batched specialist reviews plus lead synthesis.

## Scope and routing plan

- **Mode and exact scope:** Repository-grounded CAM-01–CAM-36 implementation-contract specification and product readiness review; no code implementation.
- **Baseline:** branch `main`, HEAD `766f3a9508b564715d5d721fbb2048e43a99cf94`.
- **Affected components / behavioral boundaries:** camera domain/ONVIF, device connectivity, control/audio, API/media grants/MediaMTX, subscriber UI/SIM-01, VirtualCamera, deployment, test/CI, ODM/ISP/commercial boundaries.
- **Selected reviewers and routing reasons:** Architecture (component/order/ADR); Media+Security (WebRTC/session auth/revocation); ODM+ISP (device, vendor, ISP deployment); Control+Frontend (PTZ/audio/UI/session lifecycle); QA+Reliability (traceability and testability); Product+Commercial (white-label, costs, gates).
- **Configured concurrency limit:** `.codex/config.toml` states max 2 concurrent custom-agent threads per parent. The generic collaboration tool exposed a runtime limit of 4 including root; the initial inspection batch launched 3 children at once, exceeding the project-configured per-parent limit by one. Subsequent specialist tasks were launched after slots completed. This process deviation is recorded; no agent wrote files.
- **Initial changed-path inventory recorded:** yes. Initial status was `M AGENTS.md`, `?? .codex/`, `?? docs/reviews/`; no staged/committed changes.

## Invoked agents

| Agent | Role | Assigned scope | Result received? |
|---|---|---|---|
| `architecture_review` | Architecture lead perspective | Frozen specs, product boundary, dependencies and current status | Yes — independent specialist result |
| `media_security_review` | Media/WebRTC + security/privacy | Player, grants, authorization, revocation and tests | Yes — independent specialist result |
| `odm_isp_review` | Device/ODM + ISP integration/deployment | Device, ONVIF, ODM blockers, subscriber/ISP product, Compose/CI | Yes — independent specialist result |
| `control_client_review` | Control/audio + frontend | Commands, talkback, portal behavior, lifecycle | Yes — independent specialist result |
| `qa_reliability_review` | QA/reliability | Acceptance precision, test gaps, CI, evidence taxonomy | Yes — independent specialist result |
| `commercial_product_review` | Product/commercial | Tenant model, unit economics, licensing and sellability | Yes — independent specialist result |

Native launch attempts succeeded through the collaboration tool. The profile-specific `.codex` orchestrator was not invoked by name because the tool did not expose profile selection. Lead synthesis reconciled reports. Specialist outputs were read-only; root authored documents.

## Components and boundaries reviewed

| Component/boundary | Files/symbols inspected | Coverage notes |
|---|---|---|
| Camera architecture/governance | `AGENTS.md`, root project docs, ISP specs 01–08, camera ADR and roadmap | Frozen ISP specs preserved; camera ADR/roadmap status distinguished. |
| Canonical model/ONVIF | `internal/domain`, `internal/adapters/onvif`, `internal/cameras` | Read-only adapter only; no ODM claim. |
| Control/device | `internal/cameraconnectivity`, `internal/cameras/control.go`, device agent, VirtualCamera lab | Prototype/static provision; exact command scope and camera-wide stop reviewed. |
| API/media | `internal/cameraapi`, ISP `internal/api`, `internal/media`, MediaMTX configs | Demo identity, direct path, anonymous lab permissions and TTL behavior documented. |
| Client/audio | subscriber `cameras.js`, SIM-01, talkback PoC/AUD phase reports | Iframe decode opacity and synthetic talkback limits documented. |
| Deployment/tests | camera/ISP/combined Compose, CI workflow, Go/browser test files | Existing test classes inventoried; no execution claimed. |
| ODM/tenant/commercial | roadmap/ADR, identity/entitlement and deployment model evidence | External decisions and cost variables captured; no vendor claims. |

## Out of scope and gaps

Unrelated pre-existing dirty paths in `AGENTS.md`, `.codex/` and prior `docs/reviews/` were preserved. No Go/Compose/browser/hardware/WAN tests were run. No specific ODM, cloud, TURN quote, local legal advice, firmware contract, public identity provider, or production media-auth design was available. Numeric product SLOs remain proposed or undecided. Direct P2P/hybrid ordering remains an open decision.
