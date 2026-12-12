# Review Coverage

- **Run ID:** 2026-10-12-targeted-media-service-766f3a9
- **Codex CLI version:** `codex-cli 0.162.1` (`codex --version`; emitted a PATH-alias permission warning, but returned the version)
- **Native custom-agent roles discovered:** `camera_review_orchestrator`, `camera_webrtc_media`, `camera_connectivity_device`, `camera_control_audio`, `camera_go_concurrency`, `camera_security_privacy`, `camera_lifecycle_reliability`, `camera_testing_verification`, `camera_deployment_observability`, `camera_frontend_ux`, and `camera_architecture_odm` (registered under `.codex/agents/`). Configured concurrency: 3 child threads per session.
- **Orchestration:** native batched

## Invoked agents

| Agent | Role | Assigned scope | Result received? |
|---|---|---|---|
| Agent 01 | `camera_webrtc_media` | Service and direct callers for playback URL, grant lifetime, MediaMTX boundary; contracts | Yes |
| Agent 04 | `camera_go_concurrency` | Service/session map, request contexts, synchronization, scoped tests and direct callers | Yes |
| Agent 05 | `camera_security_privacy` | Demo assignment authorization, request identity, URL/session expiry and privacy boundary | Yes |

All three specialists ran read-only analyses. The concurrency limit caused dispatch in two batches: Agents 01/04 first, then Agent 05 after a slot opened. All assigned results were received. No sequential fallback was used. Agents 06/08 and other roles were not invoked because publisher lifecycle and broad verification were outside this service-level target; Agent 04 inspected the scoped tests. No specialist ran tests or services.

## Components and boundaries reviewed

| Component/boundary | Files/symbols inspected | Coverage notes |
|---|---|---|
| Media service | `isp_management_abstraction/internal/media/service.go`: `NewService`, `safePath`, `ListForDemoSubscriber`, `AllowsDemoSubscriber`, `Create`, `Get` | Mapping validation, authorization checks, URL construction, TTL, random IDs, capacity and mutex-protected session storage inspected. |
| Service tests | `isp_management_abstraction/internal/media/service_test.go` | Existing assignment/profile/path/expiry tests inspected statically; not executed. Concurrency/cap coverage gap recorded. |
| Direct HTTP callers | `isp_management_abstraction/internal/cameraapi/http.go` and `internal/api/http.go`: media-session POST/GET handlers; API test cases | Caller-supplied demo subscriber field and resulting session response/expiry mapping inspected. |
| Bootstrap callers | `cmd/camera-platform/main.go` and `cmd/server/main.go` service construction sites | Only configuration/wiring into the scoped service reviewed. |
| Governing media contract | `isp_management_abstraction/README.md` Phase 3C.2 lab contract; `docs/decisions/ADR-camera-hybrid-media-topology.md` D1/D5/D6 | Compared documented lab limitations with production identity and revocation requirements. |

## Out of scope and gaps

- Dirty worktree paths (`AGENTS.md`, `.codex/`, and the existing untracked `docs/reviews/` framework) were excluded from the target and preserved. The review target was committed HEAD, not those worktree changes.
- No tests, race detector, vet, formatting checks, browser/media runs, Compose validation, or service readiness checks were executed, per pilot instruction.
- No MediaMTX runtime/auth behavior, physical camera/ODM, public WAN/NAT/TURN, production identity integration, or production deployment exposure was verified.
- No confirmed code defect was reported by the invoked specialists. Agent 04's missing-test concern is distinct from a functional defect; Agents 01/05's media-revocation and trusted-identity assessments were deduplicated into separate deferred requirements because they require different corrections.
