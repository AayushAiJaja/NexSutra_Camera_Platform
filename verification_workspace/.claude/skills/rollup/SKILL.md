---
name: rollup
description: Roll up module runs into CAM test case results, on a clean tree at a recorded commit. Use when results across modules are needed.
---

# Roll-up

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. The tree must be clean outside this folder and `.claude/`: `git -C .. status --porcelain`. If not, stop: results from a dirty tree never count.
2. Every module the case needs must have a run at the current HEAD (`evidence/<module>/<run>/record.json`, `branch_commit`).
3. From `..`: `go run -tags verification ./verification/cmd/rollup -evidence <absolute path of this folder>/evidence`.
4. Run `./status.sh`: the roll-up must show as usable. If it says NOT USABLE, report the reason; do not work around it.
5. Never edit `evidence/_rollup/`. Never cite a withdrawn roll-up (the first S8c one, built by a local model).
