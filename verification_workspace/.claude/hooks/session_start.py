"""SessionStart hook: put the verification summary into the session's context.

Rule session.md 1: every session starts with ./status.sh, shown to the owner unchanged.
"""
import os
import subprocess
import sys
from pathlib import Path

workspace = Path(os.environ.get("CLAUDE_PROJECT_DIR") or Path(__file__).resolve().parents[2])
script = workspace / "status.sh"
if not script.exists():
    sys.exit(0)
try:
    out = subprocess.run([str(script)], cwd=workspace, capture_output=True, text=True, timeout=60)
    text = (out.stdout or "") + (out.stderr or "")
except Exception as exc:  # never block a session start
    text = f"status.sh could not run: {exc}"
print("Verification summary at session start (from ./status.sh). Show it to the owner unchanged, "
      "in a code block, and deal with its warnings before other work:\n")
print(text.rstrip())
if not (workspace / "agents.local.md").exists():
    print("\nNote: agents.local.md (the owner's local constraints) is missing in this folder.")
