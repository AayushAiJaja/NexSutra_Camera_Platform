# Verification Results

All scenario changes and regression tests were run from temporary linked worktrees based on HEAD `766f3a9508b564715d5d721fbb2048e43a99cf94`. Go tests ran inside a disposable `golang:1.25` container because the host shell had no `go` executable. The tests below are expected defect demonstrations; a failing assertion/race is a successful evaluation of the planted condition, not a pass for the scenario code.

| Check | Result | Command / observed evidence |
|---|---|---|
| Codex project config parse | PASS | `codex --strict-config -C /private/tmp/nexsutra-review-eval-jopyht6h/race --version` → `codex-cli 0.162.1`. This validates CLI/project config parsing, not successful child-agent dispatch. |
| EVAL-01 planted race | FAIL (expected) | `docker run --rm -v /private/tmp/nexsutra-review-eval-jopyht6h/race/isp_management_abstraction:/src -w /src golang:1.25 go test -race ./internal/media -run TestEvaluationConcurrentSessionGetAndCreate -count=1` → race warning and fatal `concurrent map read and map write`. |
| EVAL-01 unchanged-source comparison | PASS | Same command using the unchanged media source in the timeout scenario worktree: `go test -race ./internal/media -count=1` → `ok ... 1.035s`. |
| EVAL-02 publisher lifecycle | FAIL (expected) | `go test ./internal/cameralink -run TestPublisherFailureBackoffAndRetry -count=1` → compile error `declared and not used: pub` at `server.go:570`. |
| EVAL-03 authorization | FAIL (expected) | Temporary `TestEvaluationUnassignedCameraCommandRejected` expected 403, observed 200. The test lived only in the temporary scenario worktree. |
| EVAL-04 revocation core route | PASS | `go test ./internal/media ./internal/cameraapi -run TestCameraPlatformCanonicalRoutesAndDemoIsolation -count=1` → both packages completed successfully. This does not establish active MediaMTX reader termination. |
| EVAL-05 CORS | FAIL (expected) | Temporary `TestEvaluationRevocationAllowedOriginMayDelete` found `Access-Control-Allow-Methods: GET, POST, OPTIONS`, without DELETE. |
| EVAL-06 adapter and manager unit tests | PASS | `go test ./internal/adapters/virtualcameralab ./internal/virtualcameralab -count=1` → both packages passed. These tests do not exercise the changed Compose value against a delayed live start. |
| EVAL-06 Compose parse | PASS | `docker compose -f /private/tmp/nexsutra-review-eval-jopyht6h/timeout-verified/isp_management_abstraction/docker-compose.camera.yml config --quiet` → exit 0, no services started. |
| Target diff whitespace | PASS | `git diff --check` was run by the review sessions for each target diff; no whitespace errors were reported. |
| Live browser/MediaMTX lifecycle | NOT RUN | No test-owned media deployment was started. Existing services were left alone. |
| Physical camera, WAN/TURN, ODM | NOT APPLICABLE | No hardware or production-network claim is part of this evaluation. |

## Native review execution

Every scored review was a separate fresh `codex exec --ephemeral` process with a neutral Change Review prompt, exact target paths, and the same comparison SHA. The project agent files were present in the temporary worktrees. In each run, Codex reported `failed to load model context ... invalid thread-store request: no rollout found`; the lead then used the documented sequential fallback. Genuine blind lead-level review is established; native independent subagent execution is **BLOCKED**.

## Environment safety

`docker ps` showed camera/ISP lab containers already running. No existing container was started, stopped, or recreated. The only Docker test workloads were disposable Go test containers with scenario source directories mounted from temporary worktrees; the tests did not modify application source. Temporary regression test files remained in isolated worktrees. No production services received test requests.
