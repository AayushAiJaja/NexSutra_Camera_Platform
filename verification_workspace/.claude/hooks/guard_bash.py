"""PreToolUse hook for Bash: enforce the mechanical rules in .claude/rules/.

Denies or asks; never rewrites a command. Reads the hook JSON on stdin.
"""
import json
import os
import re
import subprocess
import sys
from pathlib import Path

WORKSPACE = Path(os.environ.get("CLAUDE_PROJECT_DIR") or Path(__file__).resolve().parents[2])
REPO = WORKSPACE.parent


def decide(kind, reason):
    print(json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse",
                                             "permissionDecision": kind,
                                             "permissionDecisionReason": reason}}))
    sys.exit(0)


def running_runs():
    try:
        out = subprocess.run(["pgrep", "-f", "verification/run.sh"], capture_output=True, text=True)
        return len([p for p in out.stdout.split() if p.strip()])
    except Exception:
        return 0


def dirty_outside_workspace():
    try:
        out = subprocess.run(["git", "-C", str(REPO), "status", "--porcelain", "--", ".",
                              ":(exclude)verification_workspace"], capture_output=True, text=True)
        return out.stdout.strip()
    except Exception:
        return ""


def check(cmd):
    c = " ".join(cmd.split())
    git = r"\bgit(?:\s+-C\s+\S+)?\s+"
    # Shared stash (rules/git.md): no bare stash, no pop, no save.
    if re.search(git + r"stash\s*(?:$|[;&|)]|pop\b|save\b)", c) or \
       (re.search(git + r"stash\s+push\b", c) and not re.search(r"\s-m\s|--message", c)):
        return "deny", "Bare `git stash`/`stash pop` is not allowed: the stash is shared by all worktrees. Use `git stash push -u -m <tag>` and `git stash apply <sha>`, or a WIP commit."
    if re.search(git + r"(merge|rebase)\b(?!\s+--abort)", c):
        return "deny", "Never merge or rebase on your own (rules/git.md). Ask the owner."
    if re.search(git + r"branch\s+(-D|--delete\s+--force|-d)\b", c):
        return "deny", "Never delete branches (rules/git.md)."
    if re.search(git + r"push\b", c):
        if re.search(r"\s(-f|--force|--force-with-lease)\b", c):
            return "ask", "Force push: allowed only with the owner's OK for this push (amended initialization commit)."
        return "ask", "Push only when the owner asks (rules/git.md)."
    if re.search(git + r"add\b.*\s(-f|--force)\b", c):
        return "deny", "Never force-add: the records in verification_workspace/ are git-ignored on purpose."
    if re.search(r"\bdocker\b.*\b(stop|kill|rm|restart|down|pause)\b", c) and re.search(r"mediamtx", c, re.I):
        return "deny", "Never stop the owner's own MediaMTX container (rules/runs-and-evidence.md)."
    if re.search(r"\brm\b[^;&|]*\bevidence\b", c):
        return "deny", "Evidence is never deleted (rules/runs-and-evidence.md)."
    if "verification/run.sh" in c:
        if "VERIFY_FAULT=" in c and re.search(r"VERIFY_EVIDENCE_DIR=\S*verification_workspace/evidence", c):
            return "deny", "Fault controls write to a scratch folder, never to evidence/."
        n = running_runs()
        if n >= 2:
            return "deny", f"{n} runs are already going: at most two, and only for independent leaves."
        if n == 1:
            return "ask", "Another run is going. A second run is allowed only for an independent leaf with its own ports, database and evidence folder."
    if "cmd/rollup" in c:
        dirty = dirty_outside_workspace()
        if dirty:
            return "deny", "Roll-up needs a clean tree outside verification_workspace/; uncommitted:\n" + dirty[:500]
    return None


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    cmd = (data.get("tool_input") or {}).get("command") or ""
    result = check(cmd)
    if result:
        decide(*result)
    sys.exit(0)


if __name__ == "__main__":
    main()
