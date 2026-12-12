# Follow-up

## Framework improvements proposed

1. **Repair and preflight native collaboration dispatch.** The current evaluation repeatedly hit a missing thread-store rollout. Add a small documented preflight or diagnostic path that verifies child-agent launch before expensive reviews begin. Preserve sequential fallback, but report native delegation as blocked exactly as these runs did.
2. **Keep blind prompts neutral.** Supply reusable prompt templates that state mode, baseline, and files without naming a suspected defect class. The initial authorization prompt received a more severe P0 than the neutral rerun's P1; exclude primed runs from detection and severity scoring.
3. **Add an adversarial harness with isolated truth.** The temporary setup mistake that copied pristine files over the source fixtures shows the need for a manifest-driven fixture verifier. Before each review, assert that exactly the intended patch is present and hash/record the ground-truth manifest outside the reviewed checkout.
4. **Make specialist score reporting explicit.** Current sequential fallback can apply specialist instructions, but it is not an independent specialist result. Reports should distinguish `native specialist result`, `lead sequential perspective`, and `not assessed`; do not calculate per-specialist accuracy from fallback labels.
5. **Bound review command output and search scope.** Several sessions emitted very large outputs by searching broad documentation trees. Prefer narrow package/caller searches and concise output caps to reduce review latency and improve evidence traceability.
6. **Retain cross-boundary CORS checks.** The revocation review's extra CORS finding was valid and demonstrates useful API/browser boundary coverage. Route-specific method/preflight contracts should remain in targeted review prompts and tests.

## Remediation backlog from planted defects

These actions are evaluation examples only; no production fixes were made here.

| Evaluation ID | Proposed implementation task |
|---|---|
| EVAL-01 | Restore consistent session-map synchronization and add a concurrent race regression test. |
| EVAL-02 | Preserve exactly-once WHIP publisher close/delete on camera-link session removal. |
| EVAL-03 | Restore the camera-only route's subscriber-camera assignment check and add a negative command test. |
| EVAL-04 | Design active MediaMTX reader ownership/revocation and prevent reconnection using revoked grants. |
| EVAL-05 | Permit DELETE in the camera API's configured CORS policy and cover browser preflight. |
| EVAL-06 | Align the synchronous command request deadline with startup and cleanup budgets, or make startup asynchronous. |

## Open validation work

- Re-run the five adversarial cases after native specialist dispatch works, and compare independent specialist detections with the sequential fallback.
- Add a disposable MediaMTX integration test for reader termination and reconnection denial after revocation.
- Measure the timeout behavior with a controlled delayed readiness fixture; do not infer live timing from the static budget comparison.
- Validate the report outputs' paths/status labels after cleaning the evaluation worktrees.

No code fix or agent-definition change is authorized by this report. Implement each proposed correction in a separate task.
