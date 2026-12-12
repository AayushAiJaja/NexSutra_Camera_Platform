# Hooks

Registered in `../settings.json`; they run for sessions started in `verification_workspace/`.
They enforce the rules in `../rules/` that a script can check without judgement. Everything that
needs judgement stays a rule. Python 3 standard library only, run with `python3 -I`.

| Hook | Event | What it does | Rule |
|---|---|---|---|
| `session_start.py` | SessionStart | Runs `./status.sh` and puts its output into the session, to be shown unchanged; notes a missing `agents.local.md` | `session.md` 1 |
| `guard_bash.py` | PreToolUse, Bash | **Denies:** bare `git stash`, `stash pop` or `stash save`; merge and rebase; deleting branches; `git add -f`; stopping a MediaMTX container; `rm` on evidence; fault controls writing to `evidence/`; a third parallel run; a roll-up on a dirty tree. **Asks:** any push (force push named as such); a second parallel run | `git.md`, `runs-and-evidence.md` |
| `guard_edit.py` | PreToolUse, Write/Edit/MultiEdit | **Denies:** edits to `evidence/`, to `charter.html`, to the generated summary block in `test_status.md`. **Asks:** direct edits to `verification_state.json` (it changes through `tools/state.py`); edits to product code, CI or product docs outside `verification/`, `docs/vvr/`, `reports/vvr/` | `runs-and-evidence.md`, `verification-code.md` |
| `format_go.py` | PostToolUse, Write/Edit/MultiEdit | Runs `gofmt -s -w` on verification Go code when needed and tells the agent to re-read; blocks when a Go file no longer parses, or a Python file in `tools/` or `.claude/` no longer compiles | `verification-code.md` |
| `check_written.py` | PostToolUse, Write/Edit/MultiEdit | Blocks with a message when a tracked file now contains the home folder path or an email address (the co-author address and `example.com` are allowed) | `security-handling.md`, `git.md` |

"Denies" stops the tool call and tells the agent why. "Asks" puts the call to the owner.

**Considered and kept as rules, not hooks.** These need judgement, or a hook would only nag:
- goal-tree order and leaf completeness;
- whether a check asserts the contract;
- whether a result covers a CAM case;
- who reviews whom;
- logging every change (a Stop hook would fire on every turn);
- a secret scan of evidence (the run tooling redacts and D14 searches with the registered secrets; a pattern scan here would guess);
- blocking commits (the owner asks for commits, and the push is the outward step).

**Tests:** `python3 -B -m unittest -q test_hooks`, from this folder. Mutation passes on 2026-12-08 broke each guarded branch once (fourteen mutants, including four in `format_go.py`). The tests caught all fourteen. The concurrent-run branch uses `pgrep` and is not tested.
