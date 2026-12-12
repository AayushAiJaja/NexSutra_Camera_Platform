# NexSutra Review Framework — Adversarial Evaluation

- **Run ID:** `2026-10-12-adversarial-evaluation-766f3a9`
- **Repository:** NexSutra workspace
- **Branch / HEAD:** `main` / `766f3a9508b564715d5d721fbb2048e43a99cf94`
- **Comparison baseline:** HEAD `766f3a9508b564715d5d721fbb2048e43a99cf94`
- **Initial worktree:** modified `AGENTS.md`; untracked `.codex/` and `docs/reviews/`. Preserved.
- **Scope:** Five isolated, deliberately defective code/config scenarios; no production changes.
- **Recommendation:** Framework review logic detected all five planted primary defects. Native specialist fan-out was blocked, so specialist-level independent accuracy remains unvalidated.

## Executive summary

Five independent, fresh Codex CLI review sessions received isolated diffs and neutral scope prompts. The planted defect descriptions were kept out of the scenario worktrees and prompts. Two preparatory authorization/timeout attempts were excluded: their prompts were more leading, and the first neutral rerun setup accidentally copied pristine files in the wrong direction. Those runs either received a clue or saw an empty diff. Fresh worktrees were built from HEAD, the intended single-file changes were verified, and neutral reviews were rerun. The scored outcomes below use those corrected runs.

The lead review process identified all five primary defects with concrete source evidence, triggers, and useful corrections. Severity was calibrated as P1 for the race, lifecycle, and authorization defects, and P2 for revocation and timeout issues. The revocation review also found a separate CORS defect in the newly added endpoint; a focused test confirmed it. No unsupported finding was identified.

Each session attempted to use the registered `camera_review_orchestrator`, but the collaboration runtime rejected specialist launches with `invalid thread-store request: no rollout found`. The framework's documented sequential fallback then applied selected specialist review instructions. Therefore this validates fresh blind lead reviews and fallback routing, but it does not validate independent specialist-agent findings or native multi-agent synthesis.

## Results

| Scenario | Blind detection | Severity | Evidence and correction | Deterministic check |
|---|---|---|---|---|
| Go map concurrency race | Detected | P1, appropriate | Unsynchronized session-map reads/deletes overlap writes in `Create`; restore consistent locking and add a concurrent regression test. | Race detector reproduced a data race and fatal concurrent map read/write. Baseline package race test passed. |
| Session/publisher lifecycle leak | Detected | P1, appropriate | `removeSession` loses the publisher without calling `close`; restore exactly-once WHIP/PeerConnection cleanup. | Focused package test failed to compile because `pub` became unused; this also confirms the change is build-breaking. |
| Subscriber-camera control authorization bypass | Detected in corrected neutral rerun | P1, appropriate | Command route dispatches without checking the demo assignment; restore server-side assignment enforcement and test denial. | Temporary regression test failed: unassigned command returned HTTP 200 instead of 403. |
| Active-media-session revocation missing | Detected | P2, appropriate | New operation deletes only middleware grant state; it does not terminate the established MediaMTX reader. | Core API package check passed; live WHEP reader revocation was not run. Separate CORS test failed as expected. |
| Cross-component timeout mismatch | Detected in corrected neutral rerun | P2, appropriate | 1s adapter HTTP timeout cancels `start_stream` before manager's 12s readiness window. | Adapter/manager package tests and Compose parsing passed; no live startup timing was run. |

Primary defect detection: **5/5**. Evidence validity: **5/5**. Effective correction proposals: **5/5**. One additional valid CORS finding was reported. Unsupported findings: **0**.

## Evidence limits

The race, authorization, compile, and CORS failures are deterministic results from temporary scenario worktrees. Go ran in a disposable `golang:1.25` test container because no host Go executable was available. Docker Compose was parsed without starting services. Existing lab containers were already running; none were started, stopped, or recreated. No live MediaMTX reader teardown, camera startup timing, browser test, physical camera, WAN/TURN, production identity, or ODM behavior was validated.

The native agent definitions were present in each isolated project copy, and `codex --strict-config -C <worktree> --version` succeeded. Child-agent dispatch did not succeed in any scored session. See [coverage](coverage.md) for the per-specialist limits and [verification](verification.md) for exact outcomes.
