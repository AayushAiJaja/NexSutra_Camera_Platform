# Session

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. Start: run `./status.sh` and show its output unchanged, in a code block. Deal with its warnings, or tell the owner, before other work.
2. Read `verification_inventory.md`, then `verification_state.json`, `test_plan.md` and `test_status.md`. Re-read the plan before each item: the owner edits it while you work.
3. Take one approved step or leaf, or plan and ask.
4. Save state as soon as something changes: `verification_state.json` holds steps, approvals, coverage judgements, the goal tree, the delegations, the next action, what waits on the owner and blockers. Goals, delegations, next, waiting and blockers change only through `python3 -B tools/state.py` (`goals`, `w`, `set`). Never put test results in it: goals point to evidence folders.
5. `verification_commit` is the full HEAD hash of this worktree that the state describes. Update it after every commit.
6. End: update plan and status, run `./status.sh --write`, show the summary again, then say in a few lines what changed.
7. Log every plan change in the plan's change log: what, why, evidence. Never mark a step approved without the owner's words. Set `plan_changes_seen` only after the owner says they saw them.
8. The NEX-VVR-SPEC-001 specification (`../docs/vvr/`) is provisionally approved by the VVR lead (2026-12-08); product-owner approval is pending. When real input arrives, the spec changes first.
