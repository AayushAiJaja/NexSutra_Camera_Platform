# Local Independent Review Protocol (Model-Agnostic, NEAF-Aligned)

This repository uses a vendor- and model-agnostic independent review workflow aligned with NEAF (`.neaf/neaf/AGENTS.md` and `.neaf/neaf/templates/evidence-report.md`). The builder and reviewer must be separate sessions (`builder != reviewer`), and the reviewer must operate strictly **read-only**.

## Quick Start

1. **Commit the candidate** on a task branch (clean tracked working tree).
2. **Prepare an isolated detached worktree & prompt:**
   ```bash
   scripts/prepare-review.sh <base-sha> <candidate-sha> --spec <contract-path> --risk HIGH
   ```
   For a **re-review round**, include `--prev <prev-reviewed-sha>` so the reviewer also receives the exact incremental delta (`<prev>..<candidate>`):
   ```bash
   scripts/prepare-review.sh <base-sha> <new-sha> --prev <prev-reviewed-sha> --spec <contract-path> --risk HIGH
   ```
3. **Paste the printed prompt** into your chosen second LLM model/session (or a separate read-only agent) with local access to the detached worktree path printed in the prompt.
4. **Reviewer stores the report in local Git (`refs/notes/reviews`)** attached to the exact reviewed SHA (preserving the candidate commit SHA and working tree). If sandboxed from writing `.git`, the reviewer outputs the report to stdout with `NOTE_WRITE_BLOCKED`.
5. **Read the review directly from Git** in the builder session or terminal:
   ```bash
   scripts/prepare-review.sh --show-review <candidate-sha>
   ```
   (Equivalent raw command: `git notes --ref=reviews show <candidate-sha>`.)
6. **Feed structured findings back** to the builder. Any fixes require a **new immutable commit SHA**.
7. **Human owner acceptance** is required at the exact candidate SHA before merge or release.
8. **Operator cleans up** the temporary review worktree after the review finishes (do not expect a sandboxed reviewer to write `.git/worktrees`):
   ```bash
   scripts/prepare-review.sh --cleanup /tmp/nex-review-<repo>-<short-sha>
   ```

## Design Rules

- **No model/tool lock-in:** Works with any LLM CLI, IDE agent, local model, or human reviewer.
- **Exact SHA preserved:** Review notes live in `refs/notes/reviews`, never mutating the reviewed commit SHA or branch tree.
- **No self-approval:** Implementation completion is never acceptance.
- **Honest evidence labels:** Use only `PASS`, `FAIL`, `INCONCLUSIVE`, or `NOT_RUN`.
- **Zero secret exposure:** Never include `.env`, tokens, credentials, or private keys in exported diffs or review reports.
