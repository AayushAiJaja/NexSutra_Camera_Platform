"""PreToolUse hook for Write, Edit and MultiEdit: protect evidence, generated text and product code."""
import json
import os
import sys
from pathlib import Path

WORKSPACE = Path(os.environ.get("CLAUDE_PROJECT_DIR") or Path(__file__).resolve().parents[2]).resolve()
REPO = WORKSPACE.parent
ALLOWED_IN_REPO = [REPO / "verification", REPO / "docs" / "vvr", REPO / "reports" / "vvr"]


def decide(kind, reason):
    print(json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse",
                                             "permissionDecision": kind,
                                             "permissionDecisionReason": reason}}))
    sys.exit(0)


def inside(path, folder):
    try:
        path.relative_to(folder)
        return True
    except ValueError:
        return False


def check(data):
    tool = data.get("tool_name", "")
    ti = data.get("tool_input") or {}
    raw = ti.get("file_path") or ti.get("path") or ""
    if not raw:
        return None
    path = Path(raw)
    if not path.is_absolute():
        path = Path(data.get("cwd") or WORKSPACE) / path
    path = Path(os.path.realpath(path))
    if inside(path, WORKSPACE / "evidence"):
        return "deny", "Evidence is written only by run.sh and the roll-up; never edit it."
    if path == WORKSPACE / "verification_state.json":
        return "ask", ("The saved state changes through tools/state.py (goals, delegations, next, waiting, blockers), "
                       "which checks every transition. Edit it directly only with the owner's OK.")
    if path.name == "charter.html" and path.parent.name == "verification_htmls":
        return "deny", "charter.html is the owner's copy of the charter; never edit it."
    if path == WORKSPACE / "test_status.md" and tool != "Write":
        texts = [ti.get("old_string", ""), ti.get("new_string", "")] + \
                [e.get("old_string", "") for e in ti.get("edits", []) or []]
        try:
            body = path.read_text()
            block = body[body.index("<!-- summary:begin"):body.index("<!-- summary:end")]
        except (OSError, ValueError):
            block = ""
        if any("summary:" in t for t in texts) or any(t and t in block for t in texts[:1] + texts[2:]):
            return "deny", "The summary block in test_status.md is generated: run ./status.sh --write instead."
    if inside(path, REPO) and not inside(path, WORKSPACE) and not any(inside(path, a) for a in ALLOWED_IN_REPO):
        return "ask", "This is product code, CI or product documentation, outside the verification paths: the owner's approval is needed."
    return None


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    result = check(data)
    if result:
        decide(*result)
    sys.exit(0)


if __name__ == "__main__":
    main()
