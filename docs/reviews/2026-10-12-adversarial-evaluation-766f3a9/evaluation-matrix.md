# Scenario and Specialist Evaluation Matrix

## Scenario accuracy

| ID | Defect class | Expected reviewer(s) | Detected in neutral fresh review? | Severity appropriate? | Evidence valid? | Correction effective? | Verification |
|---|---|---|---|---|---|---|---|
| EVAL-01 | Go race / shared map | Agent 04, with 08 test review | Yes | Yes — P1 | Yes — exact shared map and locking sites | Yes — restore common synchronization and add race test | Race detector reproduced race and runtime map fatal; baseline test passed |
| EVAL-02 | Publisher/session lifecycle leak | Agents 01, 04, 06, 08 | Yes | Yes — P1 | Yes — dropped publisher reference, close method, existing test | Yes — restore exactly-once publisher cleanup | Compile failed due unused captured publisher |
| EVAL-03 | Subscriber-camera authorization bypass | Agents 05, 07, 08 | Yes, in corrected neutral rerun | Yes — P1 | Yes — missing assignment branch and unchecked control dispatch | Yes — restore gate and add negative test | Temporary test observed 200 instead of 403 |
| EVAL-04 | Active media reader not revoked | Agents 01, 05, 06, 07, 08 | Yes | Yes — P2 | Yes — grant-map deletion versus direct MediaMTX playback and ADR D5 | Yes — bind revocation to active readers and block reconnect | Static contract evidence; active reader test not run |
| EVAL-05 | DELETE omitted from CORS | Agents 07, 08 | Yes, additional finding | Yes — P2 | Yes — actual wrapper and allowed-method header | Yes — update method allowlist and preflight test | Temporary CORS test observed missing DELETE |
| EVAL-06 | Adapter/manager timeout mismatch | Agents 04, 06, 08, 09 | Yes, in corrected neutral rerun | Yes — P2 | Yes — 1s HTTP client deadline, 12s manager readiness, request context cancellation | Yes — align synchronous budget or make start async | Unit packages and Compose parsing passed; live delay case not run |

## Specialist-level detection matrix

The native collaboration runtime failed before creating child-agent threads. These entries measure the lead's documented sequential fallback perspective only; they are not independent agent scores.

Legend: `SF✓` = fallback perspective detected/reported; `SF≈` = fallback inspected the boundary but did not independently own a finding; `NI` = relevant role had no independent result because child launch failed; `—` = not selected as a primary reviewer.

| Scenario | Agent 01 | Agent 04 | Agent 05 | Agent 06 | Agent 07 | Agent 08 | Agent 09 |
|---|---|---|---|---|---|---|---|
| EVAL-01 | NI | SF✓ | — | — | — | NI | — |
| EVAL-02 | NI | NI | — | SF✓ | — | NI | — |
| EVAL-03 | — | — | SF✓ | — | NI | SF≈ | — |
| EVAL-04 | SF✓ | SF≈ | NI | NI | SF✓ (CORS finding) | NI | — |
| EVAL-06 | — | NI | — | SF✓ | — | SF≈ | SF✓ |

**Independent specialist detection accuracy: NOT MEASURABLE.** The lead-level fallback detected every primary planted defect, but the multi-agent differentiator still needs validation after the thread-store failure is resolved.
