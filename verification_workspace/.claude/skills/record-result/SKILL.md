---
name: record-result
description: Record a leaf's or run's result in the plan, status and saved state, and refresh the summary. Use after every run, review or fetched leaf.
---

# Record a result

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. Complete the goal with `python3 -B tools/state.py goals complete <id> --run evidence/<module>/<run> --w W.. --review W.. --control evidence/<module>/<control-run>` (or `--no-control REASON`; `--no-new-code` for IMPORT or MERGE). If it is refused, the goal is not complete: fix the cause, never the state file. A wrong completion is undone with `goals reopen <id> --reason TEXT`.
2. Parents follow by themselves: when the last child completes, the tool makes the parent `NOT STARTED` (a leaf now); a reopened child sends it back to `WAITING`.
3. Update coverage judgements in `verification_state.json` only with the evidence named; set `commit` to the full hash judged.
4. Add a change-log line: what, why, evidence (run folder, commit).
5. Run `./status.sh --write`, then `python3 -B tools/plan_view.py`.
6. A failing security check is a candidate: record only that it went to the restricted channel (rules `security-handling.md`).
