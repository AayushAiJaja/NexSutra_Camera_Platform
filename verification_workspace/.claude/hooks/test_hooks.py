"""Tests for the hooks. Run: python3 -B -m unittest -q test_hooks (from .claude/hooks/)."""
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
WORKSPACE = HERE.parents[1]


def run(script, payload, project=WORKSPACE):
    env = dict(os.environ, CLAUDE_PROJECT_DIR=str(project))
    out = subprocess.run(["python3", "-I", str(HERE / script)], input=json.dumps(payload),
                         capture_output=True, text=True, env=env, timeout=30)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout) if out.stdout.strip() else None


def decision(result):
    return result and result["hookSpecificOutput"]["permissionDecision"]


class Bash(unittest.TestCase):
    def d(self, cmd, project=WORKSPACE):
        return decision(run("guard_bash.py", {"tool_name": "Bash", "tool_input": {"command": cmd}}, project))

    def test_stash(self):
        for cmd in ["git stash", "git stash pop", "git -C .. stash; ls", "git stash save x", "git stash push -u"]:
            self.assertEqual(self.d(cmd), "deny", cmd)
        for cmd in ["git stash push -u -m tag1", "git stash list", "git stash apply abc123"]:
            self.assertIsNone(self.d(cmd), cmd)

    def test_git(self):
        self.assertEqual(self.d("git merge main"), "deny")
        self.assertEqual(self.d("git rebase -i HEAD~2"), "deny")
        self.assertIsNone(self.d("git rebase --abort"))
        self.assertEqual(self.d("git branch -D x"), "deny")
        self.assertEqual(self.d("git push origin HEAD"), "ask")
        self.assertEqual(self.d("git push --force-with-lease origin HEAD"), "ask")
        self.assertEqual(self.d("git add -f test_plan.md"), "deny")
        self.assertIsNone(self.d("git commit -m x"))
        self.assertIsNone(self.d("git status"))

    def test_mediamtx_and_evidence(self):
        self.assertEqual(self.d("docker stop mediamtx"), "deny")
        self.assertEqual(self.d("docker compose -f mediamtx.yml down"), "deny")
        self.assertIsNone(self.d("docker ps"))
        self.assertEqual(self.d("rm -rf evidence/media/x"), "deny")
        self.assertEqual(self.d("VERIFY_FAULT=x VERIFY_EVIDENCE_DIR=/a/verification_workspace/evidence verification/run.sh media"), "deny")

    def test_rollup_needs_clean_tree(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)
            subprocess.run(["git", "init", "-q", str(repo)], check=True)
            (repo / "verification_workspace").mkdir()
            (repo / "product.go").write_text("x")
            self.assertEqual(self.d("go run ./verification/cmd/rollup -evidence e", repo / "verification_workspace"), "deny")
            (repo / "product.go").unlink()
            (repo / "verification_workspace" / "plan.md").write_text("x")
            self.assertIsNone(self.d("go run ./verification/cmd/rollup -evidence e", repo / "verification_workspace"))


class Edit(unittest.TestCase):
    def d(self, path, tool="Edit", **extra):
        ti = {"file_path": str(path), **extra}
        return decision(run("guard_edit.py", {"tool_name": tool, "tool_input": ti, "cwd": str(WORKSPACE)}))

    def test_paths(self):
        repo = WORKSPACE.parent
        self.assertEqual(self.d(WORKSPACE / "evidence/media/r/output.txt", "Write"), "deny")
        self.assertEqual(self.d("evidence/x.txt", "Write"), "deny")
        self.assertEqual(self.d(WORKSPACE / "verification_htmls/charter.html"), "deny")
        self.assertEqual(self.d(repo / "internal/camera/api/http.go"), "ask")
        self.assertEqual(self.d(repo / ".github/workflows/ci.yml"), "ask")
        self.assertEqual(self.d(WORKSPACE / "../cmd/x.go"), "ask")
        for ok in [repo / "verification/core/record.go", repo / "docs/vvr/NEX-VVR-SPEC-001.md",
                   repo / "reports/vvr/tasks/a.md", WORKSPACE / "test_plan.md", WORKSPACE / ".claude/rules/git.md"]:
            self.assertIsNone(self.d(ok), ok)

    def test_summary_block(self):
        self.assertEqual(self.d(WORKSPACE / "test_status.md", old_string="<!-- summary:begin", new_string="x"), "deny")
        self.assertIsNone(self.d(WORKSPACE / "test_status.md", old_string="no such text here 123", new_string="x"))


class Written(unittest.TestCase):
    def test_personal_details(self):
        with tempfile.TemporaryDirectory() as tmp:
            ws = Path(tmp) / "verification_workspace"
            (ws / ".claude/rules").mkdir(parents=True)
            bad = ws / ".claude/rules/x.md"
            bad.write_text("see " + str(Path.home()) + "/x")
            local = ws / "test_plan.md"
            local.write_text("see " + str(Path.home()))
            mail = ws / "AGENTS.md"
            mail.write_text("contact reviewer@example.invalid; Co-Authored-By: x <co-author@anthropic.com>")
            clean = ws / "README.md"
            clean.write_text("relative paths only, user@example.com")
            got = lambda p: run("check_written.py", {"tool_name": "Write", "tool_input": {"file_path": str(p)}}, ws)
            self.assertEqual(got(bad)["decision"], "block")
            self.assertEqual(got(mail)["decision"], "block")
            self.assertIsNone(got(local))
            self.assertIsNone(got(clean))


class FormatGo(unittest.TestCase):
    def test_gofmt_and_python(self):
        with tempfile.TemporaryDirectory() as tmp:
            ws = Path(tmp) / "verification_workspace"
            (ws / "tools").mkdir(parents=True)
            code = Path(tmp) / "verification/core"
            code.mkdir(parents=True)
            got = lambda p: run("format_go.py", {"tool_name": "Edit", "tool_input": {"file_path": str(p)}}, ws)
            ugly = code / "a.go"
            ugly.write_text("package core\nfunc  f( ) { x := []int{1}; _ = x[0:len(x)] }\n")
            out = got(ugly)
            self.assertIn("reformatted", out["hookSpecificOutput"]["additionalContext"])
            self.assertIn("x[0:]", ugly.read_text())  # -s simplification applied
            self.assertIsNone(got(ugly))  # already formatted: silent
            broken = code / "b.go"
            broken.write_text("package core\nfunc {\n")
            self.assertEqual(got(broken)["decision"], "block")
            outside = Path(tmp) / "c.go"
            outside.write_text("package x\nfunc  f(){}\n")
            self.assertIsNone(got(outside))
            self.assertIn("func  f", outside.read_text())  # product or other code untouched
            bad_py = ws / "tools/t.py"
            bad_py.write_text("def f(:\n")
            self.assertEqual(got(bad_py)["decision"], "block")
            bad_py.write_text("def f():\n    return 1\n")
            self.assertIsNone(got(bad_py))


class SessionStart(unittest.TestCase):
    def test_prints_summary(self):
        env = dict(os.environ, CLAUDE_PROJECT_DIR=str(WORKSPACE))
        out = subprocess.run(["python3", "-I", str(HERE / "session_start.py")], input="{}", capture_output=True,
                             text=True, env=env, timeout=90)
        self.assertEqual(out.returncode, 0)
        self.assertIn("NexSutra verification", out.stdout)


if __name__ == "__main__":
    unittest.main()
