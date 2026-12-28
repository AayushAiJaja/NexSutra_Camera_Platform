# Local Independent Review Protocol (Model-Agnostic, NEAF-Aligned)

This repository uses a vendor- and model-agnostic independent review workflow aligned with NEAF (`.neaf/neaf/AGENTS.md` and `.neaf/neaf/templates/evidence-report.md`). The builder and reviewer must be separate sessions (`builder != reviewer`), and the reviewer must operate strictly **read-only**.

## Quick Start

1. **Commit the candidate** on a task branch (clean tracked working tree).
2. **Prepare an isolated detached worktree & saved review prompt:**
   ```bash
   scripts/prepare-review.sh <base-sha> <candidate-sha> --spec <contract-path> --risk HIGH
   ```
   This saves the prompt to `/tmp/nex-review-<repo>-<short-sha>.prompt.md` and `refs/notes/review-requests` (pass `--print` to also echo it to `stdout`).
   For a **re-review round**, include `--prev <prev-reviewed-sha>` so the reviewer also receives the exact incremental delta (`<prev>..<candidate>`):
   ```bash
   scripts/prepare-review.sh <base-sha> <new-sha> --prev <prev-reviewed-sha> --spec <contract-path> --risk HIGH
   ```
3. **Send the one-line instruction** printed by the script to your chosen second LLM model/session:
   ```text
   Perform the independent review in /tmp/nex-review-<repo>-<short-sha>.prompt.md
   ```
4. **Reviewer saves the report via fallback chain** (preserving the exact candidate SHA and tree):
   - First choice: attach directly via `git notes --ref=reviews` on `<candidate-sha>`.
   - Second choice (if sandbox blocks `.git/`): write `/tmp/nex-review-<repo>-<short-sha>.report.md` and report `NOTE_WRITE_BLOCKED`.
   - Third choice (if sandbox also blocks `/tmp`): print to `stdout` and report `NOTE_WRITE_BLOCKED`.
5. **Read (and if needed attach) the review directly from Git:**
   ```bash
   scripts/prepare-review.sh --show-review <candidate-sha>
   # If the reviewer left a pending .report.md due to NOTE_WRITE_BLOCKED:
   scripts/prepare-review.sh --attach-review <candidate-sha>
   ```
   (Equivalent raw command: `git notes --ref=reviews show <candidate-sha>`.)
6. **Feed structured findings back** to the builder. Any fixes require a **new immutable commit SHA**.
7. **Human owner acceptance** is required at the exact candidate SHA before merge or release.
8. **Operator cleans up** the temporary review worktree and sidecar `.prompt.md`/`.report.md` files after the review finishes (do not expect a sandboxed reviewer to write `.git/worktrees`):
   ```bash
   scripts/prepare-review.sh --cleanup /tmp/nex-review-<repo>-<short-sha>
   ```

## Autonomous Codex Loop (No Copy-Paste)

When `codex` CLI is installed locally, you can automate the request -> review -> attach -> cleanup round with `scripts/run-review.sh`:

```bash
scripts/run-review.sh <base-sha> <candidate-sha> [--prev <prev-sha>] --spec <contract-path> --risk HIGH
```

The wrapper prepares the detached worktree and `refs/notes/review-requests`, runs `codex exec --sandbox read-only`, attaches the report to `refs/notes/reviews` (handling `NOTE_WRITE_BLOCKED` automatically), prints a machine-parseable `VERDICT=ACCEPT|CONDITIONAL_ACCEPT|REJECT|BLOCKED|UNKNOWN` summary, and cleans up the temporary worktree on exit.

### Autonomous Loop Guardrails
- **Default `MAX_ROUNDS = 3`:** Stop and escalate to the human owner if the review has not reached `ACCEPT` after 3 rounds.
- **Holistic fix rule:** On round 2+ in the same file/function, audit the full state machine and lock ordering before committing a new SHA.
- **Trusted harness & untrusted input:** `scripts/run-review.sh` extracts `scripts/prepare-review.sh` from `<base-sha>`, frames candidate diffs/docs/PR text as untrusted *data*, and invokes `codex exec` with `--sandbox read-only --ignore-user-config --ignore-rules --ephemeral -c 'mcp_servers={}'`. Run `run-review.sh` from the trusted base branch checkout (never from an unvetted candidate branch).
- **State & adjacent-branch tests:** Maintain a compact state-transition matrix for stateful/protocol changes, test neighboring invalid/empty/revoked/mismatch branches in the same pass, and prefer shared contract tests when dual stores exist.
- **Human merge gate (mandatory):** Never auto-merge or auto-push on `ACCEPT`. Human owns merge, schema changes, and any pilot/production-readiness claim.
- **On `CONDITIONAL ACCEPT`:** Run the specified missing verification check locally, report the result, and stop for human merge approval.

### Repo-Specific Go SQL Check (Not Global NEAF)
- Before requesting review on Go SQL changes, check for swallowed `rows.Scan()` errors and missing `rows.Err()` after `for rows.Next()` loops:
  ```bash
  grep -rnE "rows\.Scan\(.*\); err == nil|for rows\.Next\(\)" internal/ cmd/
  ```
  Verify every `rows.Next()` loop propagates both `rows.Scan()` errors and `rows.Err()` before closing/returning.

## Design Rules

- **No model/tool lock-in:** Works with any LLM CLI, IDE agent, local model, or human reviewer.
- **Exact SHA preserved:** Review notes live in `refs/notes/reviews`, never mutating the reviewed commit SHA or branch tree.
- **No self-approval:** Implementation completion is never acceptance.
- **Honest evidence labels:** Use only `PASS`, `FAIL`, `INCONCLUSIVE`, or `NOT_RUN`.
- **Zero secret exposure:** Never include `.env`, tokens, credentials, or private keys in exported diffs or review reports.
