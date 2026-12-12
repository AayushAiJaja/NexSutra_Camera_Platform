# Delegation

- The only agents: `contract-mapper` (read-only coverage map), `test-writer` (writes in named paths), `code-formatter` (readability, behaviour unchanged, in named paths), `test-reviewer` (mutation review in a scratch copy).
- Order for a new leaf: `test-writer` → `code-formatter` → `test-reviewer`. The reviewer never wrote or formatted what it reviews. Say in one line which worker you chose and why.
- Worker choice: small or exploratory work yourself; otherwise one of the agents above. Any other worker (such as a local model) is set only in the owner's local settings (`agents.local.md`, git-ignored), which says when to use it; it gets the same handoff.
- At most two workers at once, with write scopes that do not overlap.
- Every delegation is first a `W` row in the plan's Delegation log (step or leaf, worker, task); fill in outcome, reviewer and evidence when it returns (skill `delegate-leaf`).
- A handoff states: `W` number, leaf or task ID and objective, base commit, existing work to reuse (or "none found"), writable paths, read-only context, acceptance criteria with the exact check command, prohibited actions, the result expected back. This follows NEAF (`../docs/engineering/neaf/README.md`).
- A worker in its own worktree starts from the last commit, without the git-ignored files of this folder: commit what it needs and put the constraints it needs into the handoff.
