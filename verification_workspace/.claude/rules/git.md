# Git

- Commit or push only when the owner asks. Never merge, never rebase on your own, never delete branches or work.
- Never use bare `git stash` / `git stash pop`: the stash is shared by all worktrees.
- Structural changes to this framework (this folder's layout, its `AGENTS.md`, `CLAUDE.md`, `.claude/`, `.gitignore`, README, `status.sh`, `tools/`, the code folder's layout and README, the pointer in `../AGENTS.md`) belong to the commit "feat(vvr): initialize the standalone camera testing framework": when the owner asks to commit, amend them into it only while it is the newest commit. Find it by its subject. If other commits sit on top, commit the change as `fixup! feat(vvr): initialize the standalone camera testing framework` on top, on both branches (audit first), and leave it there. Folding fixups (autosquash, rebase) happens only when the owner says so, at real approval time, with commands the owner runs; never ask for it before. After it is pushed, every amend needs the owner's OK (force push).
- Checks, fetched code and documents are separate commits, on the branch of their step of the order of work (`tools/state.py branch list`), never on another step's branch.
- Commit only named paths. The records in this folder are git-ignored on purpose; never force-add them.
- Commit messages end with `Co-Authored-By: Claude Sonnet 5.5 <co-author@anthropic.com>`.
