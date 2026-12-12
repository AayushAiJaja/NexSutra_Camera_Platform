---
name: delegate-leaf
description: Hand one leaf to a worker with a NEAF handoff and a W row in the Delegation log. Use before any agent or ai task works on a leaf.
---

# Delegate a leaf

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. Choose the worker (rules `delegation.md`) and say why in one line. At most two workers at once, write scopes not overlapping. The writer of a check never reviews it.
2. Add the delegation first with `python3 -B tools/state.py w add --goal <id> --worker <agent> --task TEXT`: it gives the `W` number and writes the plan row. Then `goals start <id> --w W..` (refused if the goal's gates are closed).
3. Write the handoff with: `W` number; leaf ID and objective (one goal); base commit; existing work to reuse (from spec 10.2 and `test/verification-infra`, or "none found"); writable paths; read-only context; acceptance criteria with the exact check command; prohibited actions (production code, CI, evidence, plan, state, the owner's MediaMTX, secrets); the result expected back (changed paths, commands with outcomes, findings, blockers).
4. For a worker in its own worktree: commit what it needs first, and copy the constraints it needs into the handoff (it does not see git-ignored files).
5. When it returns: open the output and the diff yourself; check the diff stays in the writable paths; close it with `state.py w done W.. --outcome TEXT --reviewer W.. --evidence PATH`. Local-model output stays `inferred` until checked.
