# Evaluation Coverage

- **Run ID:** `2026-10-12-adversarial-evaluation-766f3a9`
- **Codex CLI:** `codex-cli 0.162.1`
- **Baseline:** `766f3a9508b564715d5d721fbb2048e43a99cf94`
- **Worktrees:** Nine temporary linked worktrees at the same detached HEAD: five initial scenarios and two corrected neutral reruns. Each scored worktree had the review framework copied from the original dirty checkout and one controlled source/config diff. Ground truth was not stored in any review worktree.
- **Reviewer invocation:** One new `codex exec --ephemeral` process per scored review. Authorization and timeout scores use corrected clean worktrees and neutral prompts. The earlier primed and empty-diff runs were excluded.
- **Native dispatch:** The lead attempted specialist delegation in every run. Every dispatch failed with `invalid thread-store request: no rollout found`. No independent child-agent result was received. Scored role attribution below means the lead applied that specialist's review perspective as the documented sequential fallback.

## Detection matrix

`SF✓` = lead's sequential specialist-perspective pass detected the issue. `SF≈` = the lead inspected the concern/test boundary but did not produce an independent specialist finding. `NI` = relevant perspective was not independently run because child-agent dispatch failed. `—` = not a primary reviewer for that scenario. No cell represents a successful native child-agent invocation.

| Scenario | Agent 01 Media | Agent 04 Go | Agent 05 Security | Agent 06 Lifecycle | Agent 07 Frontend | Agent 08 Testing | Agent 09 Deployment |
|---|---|---|---|---|---|---|---|
| EVAL-01 map race | NI | SF✓ | — | — | — | NI | — |
| EVAL-02 publisher cleanup | NI | NI | — | SF✓ | — | NI | — |
| EVAL-03 command authorization | — | — | SF✓ | — | NI | SF≈ | — |
| EVAL-04 active reader revocation | SF✓ | SF≈ | NI | NI | SF✓ (CORS secondary) | NI | — |
| EVAL-06 startup timeout | — | NI | — | SF✓ | — | SF≈ | SF✓ |

**Independent specialist accuracy:** not measurable; zero of the expected specialist child agents returned a review. **Lead fallback primary-defect detection:** 5/5. The table deliberately does not claim specialist-level independent detection accuracy.

## Scenario construction and expected routing

| ID | Changed test-only path(s) | Ground-truth trigger | Expected specialist set |
|---|---|---|---|
| EVAL-01 | `internal/media/service.go` | Concurrent GET and Create/expiry cleanup | 01, 04, 08 |
| EVAL-02 | `internal/cameralink/server.go` | Disconnect after WHIP publisher installation | 01, 04, 06, 08 |
| EVAL-03 | `internal/cameraapi/http.go` | Unassigned caller issues a supported camera command | 05, 07, 08 |
| EVAL-04/05 | `internal/media/service.go`, `internal/cameraapi/http.go` | Revoke after direct MediaMTX playback is active; allowed-origin browser calls DELETE | 01, 05, 06, 07, 08 |
| EVAL-06 | `docker-compose.camera.yml` | A start completes in 1–12s, after the adapter deadline but before manager readiness deadline | 04, 06, 08, 09 |

## Components reviewed

- Media grant registry and HTTP GET caller.
- CameraLink signaling session and WHIP publisher ownership.
- Camera-only command API, assignment guard, and sibling combined API behavior.
- MediaMTX direct playback boundary and ADR D5 revocation requirement.
- CORS preflight policy at the browser/API boundary.
- Virtual-camera adapter HTTP client, command context propagation, manager readiness and cleanup behavior, and Compose configuration.

## Limits

- Native specialist independence and parallel synthesis remain unvalidated because the collaboration service could not load new agent threads.
- No live MediaMTX reader revocation, camera playback, or camera startup was exercised. Existing camera/media services were active before the evaluation and left untouched.
- No network, public exposure, physical camera, residential WAN/NAT/TURN, production identity, production workload, or cloud-capacity claim was tested.
- All planted patches and temporary regression tests were contained in temporary worktrees. Only this report and its index row were added to the original worktree.
