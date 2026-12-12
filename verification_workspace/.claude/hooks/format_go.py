"""PostToolUse hook for Write, Edit and MultiEdit: keep verification code formatted and parseable.

- .go files under ../verification/: run `gofmt -s -w` when needed, and tell the
  agent the file was reformatted (re-read before editing again). Formatting only; gofmt never changes meaning.
- .py files in this workspace's tools/ and .claude/: check they still compile; block with the error if not.
"""
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

WORKSPACE = Path(os.environ.get("CLAUDE_PROJECT_DIR") or Path(__file__).resolve().parents[2]).resolve()
CODE = (WORKSPACE.parent / "verification").resolve()


def inside(path, folder):
    try:
        path.relative_to(folder)
        return True
    except ValueError:
        return False


def gofmt():
    return shutil.which("gofmt") or next((p for p in ("/opt/homebrew/bin/gofmt", "/usr/local/go/bin/gofmt") if Path(p).exists()), None)


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        sys.exit(0)
    raw = (data.get("tool_input") or {}).get("file_path") or ""
    if not raw:
        sys.exit(0)
    path = Path(os.path.realpath(raw if os.path.isabs(raw) else Path(data.get("cwd") or WORKSPACE) / raw))
    if not path.is_file():
        sys.exit(0)
    if path.suffix == ".go" and inside(path, CODE):
        tool = gofmt()
        if not tool:
            sys.exit(0)
        check = subprocess.run([tool, "-s", "-l", str(path)], capture_output=True, text=True)
        if check.returncode != 0:
            print(json.dumps({"decision": "block", "reason": f"gofmt cannot parse {path.name}:\n{check.stderr.strip()[:800]}"}))
        elif check.stdout.strip():
            subprocess.run([tool, "-s", "-w", str(path)], check=False)
            print(json.dumps({"hookSpecificOutput": {"hookEventName": "PostToolUse",
                              "additionalContext": f"{path.name} was reformatted with gofmt -s; re-read it before editing it again."}}))
    elif path.suffix == ".py" and (inside(path, WORKSPACE / "tools") or inside(path, WORKSPACE / ".claude")):
        try:
            compile(path.read_text(), str(path), "exec")
        except SyntaxError as exc:
            print(json.dumps({"decision": "block", "reason": f"{path.name} no longer compiles:\n{str(exc)[:800]}"}))
    sys.exit(0)


if __name__ == "__main__":
    main()
