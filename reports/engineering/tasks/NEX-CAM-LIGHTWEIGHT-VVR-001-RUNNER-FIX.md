# NEX-CAM-LIGHTWEIGHT-VVR-001 — C3 runner resource evidence correction

**Disposition: CORRECTION IMPLEMENTED; C3 EXECUTION NOT AUTHORIZED.**

## Authorization and boundaries

- Accountable owner: Rupesh Basnet.
- Risk: LOW, confirmed by owner.
- Absolute expiry: `2026-12-15T22:50:20Z` (four hours from the authorization exchange at `2026-12-15T18:50:20Z`).
- Instruction commit: `4cbd29b4f89796b77349d58cf82346f6c4a10809`.
- Existing execution branch: `codex/nex-cam-lightweight-vvr-001`.
- Starting PR #13 head: `4bd5894f9eb0c6d2cbd3187cfc4b1f33f575432a`.
- Product baseline: `099d0828f252b6aba60d37204c8ba69734218da8`.
- NEAF: `v0.1.0-operational.2`, exact commit `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.

Only the bounded runner correction and Python standard-library verification were performed. There was no Go invocation, compilation, product test, FFmpeg execution, dependency download, product-source change, Docker activity, hosted CI, or merge. This work does not authorize or qualify another Gate C3 execution.

## Correction

The historical `gate-c3-resume-runner.py` and its prior evidence are preserved unchanged. The versioned successor is [gate-c3-resume-runner-v2.py](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner-v2.py).

The successor now:

- Writes a timestamped measurement snapshot before evaluating the sequence-start and each pre-batch resource gate.
- Persists individual metric timestamps, values, exact unchanged thresholds and comparison operators, pass/fail results, all failed metric names, and explicit failure reasons.
- Binds each pre-batch record to its sequence number and package. Measurement failures retain available partial measurements and the failed metric's error details.
- Fails closed: a measurement error, threshold failure, or either resource-evidence write failure raises before the Go launcher callback can run.
- Records a prelaunch-blocked batch as `BLOCKED_PRELAUNCH`; a launched batch without a completed result is `INCOMPLETE_AFTER_LAUNCH`; later unattempted batches are `NOT_RUN`. A sequence-start block is represented separately from batch attempts.

Existing resource thresholds, manifest, offline policy, timeout controls, Go command, test-event oracle, FFmpeg identity checks, and process-group cleanup logic were copied without policy changes. The original C3 attempt report remains historical evidence and is not rewritten to infer its missing sample.

## Verification

The offline Python standard-library test suite is [gate-c3-resume-runner-v2-test.py](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner-v2-test.py). Ten tests passed, covering exact threshold-boundary acceptance, each individual threshold failure, multiple simultaneous failures, partial measurements and an individual measurement error, persistence-before-evaluation ordering, no launch after threshold/measurement/evidence-write failure, and prelaunch, launched-incomplete, and later-unrun batch accounting.

The exact command and test outcomes are recorded in [test evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-resume-runner-v2-tests.json). The tests inject synthetic values and do not read host resources or run the C3 runner. No real resource preflight or Go command was performed.

## Review and next authorization boundary

The first independent review identified a P2 accounting issue: the active batch could be labeled `BLOCKED_PRELAUNCH` after a successful process launch if result collection failed. The runner now tracks confirmed launch state and labels this case `INCOMPLETE_AFTER_LAUNCH`; a regression test covers it. Independent re-review passed with no new findings; see [review evidence](evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-runner-v2-independent-review.json). A fresh consolidated owner authorization is required before any Gate C3 preflight that can compile or run product tests. Until then the runner correction is not a qualification result, and PR #13 must remain a draft.
