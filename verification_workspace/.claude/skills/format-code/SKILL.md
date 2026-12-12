---
name: format-code
description: Make verification code more readable - logical names, structure, formatting, safe optimizations - and prove that nothing it declares, checks or records changed. Use for the code-formatter agent's work, between test-writer and test-reviewer, or on fetched code before its review.
---

# Format verification code

Paths are relative to `verification_workspace/`; `../` is the repository root. `S` below means
`.claude/skills/format-code`.

**When.** A new leaf: after `test-writer`, before `test-reviewer`, so the review covers the final
code. Fetched code: during `fetch-leaf`, before its review debt is settled. Never on a `COMPLETE`
leaf unless the owner asks; then the leaf returns to `IN PROGRESS` until it is rerun and reviewed.
Formatting goes in its own commit, separate from behaviour changes, when the owner asks to commit.

**Steps.**

1. Log a `W` row (skill `delegate-leaf`); the handoff names the writable paths and the modules to run.
2. Before: `python3 -B S/invariants.py snapshot ../verification > <scratch>/before.json`.
   Run each module touched once (skill `run-module`), with evidence to a scratch folder, and keep its `record.json`.
3. Make the changes (agent `code-formatter`): names, structure, comments, safe optimizations. Not checks, string literals, record fields, timing, ports or isolation.
4. `gofmt -s -w` on the changed files (the `format_go` hook also does this after each edit).
5. From `..`: `go vet -tags verification ./verification/...` and
   `go test -tags verification -run '^$' ./verification/...` (compiles every package, runs nothing).
6. After: `python3 -B S/invariants.py snapshot ... > <scratch>/after.json`, then
   `python3 -B S/invariants.py compare <scratch>/before.json <scratch>/after.json` must print `unchanged`.
7. Rerun the same modules: `python3 -B S/invariants.py checks <before record.json> <after record.json>` must print `unchanged`; results equal; no new skip; each fault control still gives `FAIL`.
8. Hand to `test-reviewer`. The formatter never reviews its own change.
9. Record the outcome in the `W` row (skill `record-result`).

If any step fails, undo the change that caused it. Do not loosen a check to make it pass.
