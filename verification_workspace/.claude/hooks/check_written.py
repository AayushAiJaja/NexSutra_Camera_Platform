"""PostToolUse hook for Write, Edit and MultiEdit: keep personal details out of tracked files.

Tracked here: the workspace's own instructions, .claude/, tools/, and everything in the repository
outside verification_workspace/. Records (plan, state, evidence, agents.local.md) are local and not checked.
"""
import json
import os
import re
import sys
from pathlib import Path

WORKSPACE = Path(os.environ.get("CLAUDE_PROJECT_DIR") or Path(__file__).resolve().parents[2]).resolve()
REPO = WORKSPACE.parent
TRACKED_IN_WORKSPACE = {"AGENTS.md", "CLAUDE.md", "README.md", "status.sh", ".gitignore", ".claude", "tools"}
HOME = str(Path.home())
EMAIL = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")


def tracked(path):
    try:
        rel = path.relative_to(WORKSPACE)
        return rel.parts[0] in TRACKED_IN_WORKSPACE and rel.parts[:2] != (".claude", "settings.local.json")
    except ValueError:
        pass
    try:
        path.relative_to(REPO)
        return True
    except ValueError:
        return False


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    ti = data.get("tool_input") or {}
    raw = ti.get("file_path") or ""
    if not raw:
        sys.exit(0)
    path = Path(os.path.realpath(raw if os.path.isabs(raw) else Path(data.get("cwd") or WORKSPACE) / raw))
    if not tracked(path) or not path.is_file():
        sys.exit(0)
    text = path.read_text(errors="ignore")
    found = []
    if HOME in text:
        found.append(f"the home folder path ({HOME})")
    emails = {m for m in EMAIL.findall(text) if m.lower() != "co-author@anthropic.com" and not m.lower().endswith(("@example.com", "@mail.test"))}
    if emails:
        found.append("an email address")
    if found:
        print(json.dumps({"decision": "block",
                          "reason": f"{path.name} is tracked and now contains {' and '.join(found)}. "
                                    "Use relative paths and no personal details in tracked files; fix it now."}))
    sys.exit(0)


if __name__ == "__main__":
    main()
