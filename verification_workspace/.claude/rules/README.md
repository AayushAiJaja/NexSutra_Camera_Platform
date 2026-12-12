# Rules

Always loaded for sessions started in `verification_workspace/`. Short and binding; the fuller
text is in `verification_rules.md` (local). Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

| File | Covers |
|---|---|
| `session.md` | Start and end of a session, saved state |
| `goal-tree.md` | One goal per leaf, building from the leaves up, parallel leaves, fetching before writing |
| `judging.md` | Result words, what counts as PASS, evidence levels |
| `runs-and-evidence.md` | Running checks, skips, evidence folders, roll-up |
| `delegation.md` | Who does what, handoffs, the Delegation log |
| `verification-code.md` | How verification code is written |
| `security-handling.md` | Secrets and candidate security findings |
| `git.md` | Commits, the initialization commit, branches |

The parts a script can check are also enforced by hooks: see `../hooks/README.md`.
