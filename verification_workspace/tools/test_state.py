#!/usr/bin/env python3
"""Tests for state.py: the tree is built from the spec, and every transition the rules forbid is refused.

Run: python3 -B -m unittest -q test_state   (from tools/)
"""
import hashlib
import json
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import state as S

SPEC = """# spec
| Task | Name | Module | Driver | CAM |
|---|---|---|---|---|
| L2-T01 | Start up (start) | x | y | CAM-27 |
| L2-T02 | Enrol (enrol) | x | y | CAM-16 |

| Leaf | What | n | Tag | From |
|---|---|---|---|---|
| L2-T01-F01 | feature one | 1 | LOCAL | new |
| L2-T01-S01–S02 | refused things | 2 | SPLIT | `M3` |
| L2-T01-B01 | timing | 1 | LOCAL | new |
| L2-T01-O01 | not here | 1 | OUT | - |
| L2-T02-F01 | enrol works | 1 | IMPORT | `M5` |
| L2-T02-S01 | per route | per route | LOCAL | new |
| L3-T01-F01 | media | 1 | NEW | new |
"""


class Base(unittest.TestCase):
    def setUp(self):
        self.dir = Path(tempfile.mkdtemp())
        self.root = self.dir / "ws"
        (self.root / "evidence").mkdir(parents=True)
        (self.dir / "spec.md").write_text(SPEC)
        (self.root / "test_plan.md").write_text(
            "# plan\n\n## Delegation log\n\n" + S.PLAN_HEADER + "\n|---|---|---|---|---|---|---|---|\n"
            "| W01 | 2026-12-01 | S1 | test-writer | old work | done | x | y |\n\n## Next\n")
        subprocess.run(["git", "init", "-q", str(self.dir)], check=True)
        subprocess.run(["git", "-C", str(self.dir), "-c", "user.email=t@t", "-c", "user.name=t",
                        "commit", "-q", "--allow-empty", "-m", "x"], check=True)
        self.commit = subprocess.run(["git", "-C", str(self.dir), "rev-parse", "HEAD"],
                                     capture_output=True, text=True).stdout.strip()
        self.state = {"next": "", "waiting_on_you": [], "blockers": []}
        S.build(self.root, self.state, "../spec.md")
        S.import_w(self.root, self.state)
        self.w = S.add_w(self.root, self.state, "L2-T01-F01", "test-writer", "build F01")
        self.r = S.add_w(self.root, self.state, "L2-T01-F01", "test-reviewer", "review F01")

    def tearDown(self):
        shutil.rmtree(self.dir)

    def run_record(self, name, checks, dirty=False, commit=None):
        folder = self.root / "evidence" / "mod" / name
        folder.mkdir(parents=True)
        (folder / "record.json").write_text(json.dumps({
            "branch_commit": commit or self.commit, "uncommitted_changes": dirty, "checks": checks}))
        return f"evidence/mod/{name}"

    def nodes(self):
        return self.state["goals"]["nodes"]

    def refused(self, fn, *args, **kw):
        with self.assertRaises(S.Refused) as cm:
            fn(*args, **kw)
        return str(cm.exception)


class Build(Base):
    def test_tree(self):
        n = self.nodes()
        leaves = sorted(k for k, v in n.items() if v["kind"] == "leaf")
        self.assertEqual(leaves, ["L2-T01-B01", "L2-T01-F01", "L2-T01-O01", "L2-T01-S01", "L2-T01-S02",
                                  "L2-T02-F01", "L2-T02-S01", "L3-T01-F01"])
        self.assertEqual(n["L2-T01-S02"]["parent"], "L2.A.T01.S")
        self.assertEqual(n["L2-T01-B01"]["parent"], "L2.B.T01.B")
        self.assertEqual(n["L2-T01-O01"]["state"], "OUT")
        self.assertEqual(n["L2.A.T01.O"]["state"], "OUT")  # a group of only OUT leaves is out
        self.assertEqual(n["L2-T02-S01"]["expandable"], "per route")
        self.assertEqual(n["L2-T01-S01"]["aliases"], ["M3"])
        self.assertEqual(n["L2.A.T02"]["cam"], "CAM-16")
        self.assertEqual(n["L2.A.T01"]["state"], "WAITING")
        self.assertEqual(n["L3"]["requires"], ["L2"])

    def test_count_mismatch_refused(self):
        with self.assertRaises(ValueError):
            S.expand_ids("L2-T01-S01–S03", 2)
        self.assertEqual(S.expand_ids("L2-T01-F01", 3), ["L2-T01-F01.1", "L2-T01-F01.2", "L2-T01-F01.3"])
        self.assertEqual(S.expand_ids("L3-T02-F01, S01–S02", 3), ["L3-T02-F01", "L3-T02-S01", "L3-T02-S02"])

    def test_rebuild_keeps_progress_and_refuses_losing_it(self):
        S.start(self.state, "L2-T01-F01", self.w)
        S.build(self.root, self.state, "../spec.md")
        self.assertEqual(self.nodes()["L2-T01-F01"]["state"], "IN PROGRESS")
        (self.dir / "spec.md").write_text(SPEC.replace("| L2-T01-F01 | feature one | 1 | LOCAL | new |\n", ""))
        self.assertIn("L2-T01-F01", self.refused(S.build, self.root, self.state, "../spec.md"))

    def test_spec_change_is_a_problem(self):
        self.assertEqual([p for p in S.problems(self.root, self.state) if "spec" in p], [])
        (self.dir / "spec.md").write_text(SPEC + "\n")
        self.assertTrue(any("spec changed" in p for p in S.problems(self.root, self.state)))


class Transitions(Base):
    def test_start_rules(self):
        self.assertIn("WAITING", self.refused(S.start, self.state, "L2.A.T01", self.w))
        self.assertIn("needs L2", self.refused(S.start, self.state, "L3-T01-F01", self.w))
        self.assertIn("needs L2.A", self.refused(S.start, self.state, "L2-T01-B01", self.w))
        self.assertIn("W99", self.refused(S.start, self.state, "L2-T01-F01", "W99"))
        self.assertIn("OUT", self.refused(S.start, self.state, "L2-T01-O01", self.w))
        S.start(self.state, "L2-T01-F01", self.w)
        self.assertIn("IN PROGRESS", self.refused(S.start, self.state, "L2-T01-F01", self.w))

    def good(self, nid="L2-T01-F01", cid=None):
        S.start(self.state, nid, self.w)
        run = self.run_record(f"r-{nid}", [{"id": cid or nid, "result": "PASS"}])
        ctl = self.run_record(f"c-{nid}", [{"id": cid or nid, "result": "FAIL"}])
        S.complete(self.root, self.state, nid, run, w=self.w, review=self.r, control=ctl)

    def test_complete_with_all_evidence(self):
        self.good()
        v = self.nodes()["L2-T01-F01"]
        self.assertEqual(v["state"], "COMPLETE")
        self.assertEqual(v["evidence"]["results"], {"L2-T01-F01": "PASS"})
        self.assertEqual(S.problems(self.root, self.state), [])

    def test_complete_refusals(self):
        S.start(self.state, "L2-T01-F01", self.w)
        ok = self.run_record("ok", [{"id": "L2-T01-F01", "result": "PASS"}])
        ctl = self.run_record("ctl", [{"id": "L2-T01-F01", "result": "FAIL"}])
        weak = self.run_record("weak", [{"id": "L2-T01-F01", "result": "PASS"}])
        dirty = self.run_record("dirty", [{"id": "L2-T01-F01", "result": "PASS"}], dirty=True)
        ghost = self.run_record("ghost", [{"id": "L2-T01-F01", "result": "PASS"}], commit="0" * 40)
        blocked = self.run_record("blocked", [{"id": "L2-T01-F01", "result": "BLOCKED"}])
        other = self.run_record("other", [{"id": "L2-T01-F99", "result": "PASS"}])
        args = (self.root, self.state, "L2-T01-F01")
        self.assertIn("uncommitted", self.refused(S.complete, *args, dirty, w=self.w, review=self.r, control=ctl))
        self.assertIn("not in this repository", self.refused(S.complete, *args, ghost, w=self.w, review=self.r, control=ctl))
        self.assertIn("only PASS or FAIL", self.refused(S.complete, *args, blocked, w=self.w, review=self.r, control=ctl))
        self.assertIn("no check", self.refused(S.complete, *args, other, w=self.w, review=self.r, control=ctl))
        self.assertIn("--review", self.refused(S.complete, *args, ok, w=self.w, control=ctl))
        self.assertIn("not by test-reviewer", self.refused(S.complete, *args, ok, w=self.w, review=self.w, control=ctl))
        w2 = S.add_w(self.root, self.state, "L2-T01-F01", "test-reviewer", "wrote it as reviewer")
        self.assertIn("same worker", self.refused(S.complete, *args, ok, w=w2, review=self.r, control=ctl))
        self.assertIn("did not FAIL", self.refused(S.complete, *args, ok, w=self.w, review=self.r, control=weak))
        self.assertIn("--control", self.refused(S.complete, *args, ok, w=self.w, review=self.r))
        self.assertIn("IMPORT or MERGE", self.refused(S.complete, *args, ok, no_new_code=True, control=ctl))
        outside = self.dir / "elsewhere"
        outside.mkdir()
        (outside / "record.json").write_text(json.dumps({"branch_commit": self.commit, "checks": []}))
        self.assertIn("under evidence/", self.refused(S.complete, *args, str(outside), w=self.w, review=self.r, control=ctl))
        self.assertEqual(self.nodes()["L2-T01-F01"]["state"], "IN PROGRESS")

    def test_split_needs_own_id_import_may_use_alias(self):
        S.start(self.state, "L2-T01-S01", self.w)
        run = self.run_record("split", [{"id": "M3", "result": "PASS"}])
        self.assertIn("own ID", self.refused(S.complete, self.root, self.state, "L2-T01-S01", run,
                                             w=self.w, review=self.r, no_control="x"))
        S.start(self.state, "L2-T02-F01", self.w)
        run = self.run_record("imp", [{"id": "M5", "result": "PASS"}])
        S.complete(self.root, self.state, "L2-T02-F01", run, no_new_code=True, no_control="control in the earlier work")
        self.assertEqual(self.nodes()["L2-T02-F01"]["state"], "COMPLETE")

    def test_expandable_leaf_takes_sub_ids(self):
        S.start(self.state, "L2-T02-S01", self.w)
        run = self.run_record("exp", [{"id": "L2-T02-S01/GET-cameras", "result": "PASS"},
                                      {"id": "L2-T02-S01/GET-profile", "result": "FAIL"}])
        ctl = self.run_record("expc", [{"id": "L2-T02-S01/GET-cameras", "result": "FAIL"}])
        S.complete(self.root, self.state, "L2-T02-S01", run, w=self.w, review=self.r, control=ctl)
        self.assertEqual(len(self.nodes()["L2-T02-S01"]["evidence"]["results"]), 2)

    def test_parents_promote_and_reopen(self):
        n = self.nodes()
        self.good("L2-T01-S01")
        self.assertEqual(n["L2.A.T01.S"]["state"], "WAITING")
        self.good("L2-T01-S02")
        self.assertEqual(n["L2.A.T01.S"]["state"], "NOT STARTED")  # it becomes a leaf
        self.assertEqual(n["L2.A.T01"]["state"], "WAITING")
        S.start(self.state, "L2.A.T01.S", self.w)
        run = self.run_record("grp", [{"id": "L2-T01-S01", "result": "PASS"}])
        S.complete(self.root, self.state, "L2.A.T01.S", run, w=self.w, review=self.r)
        self.assertEqual(n["L2.A.T01.S"]["state"], "COMPLETE")
        S.reopen(self.state, "L2-T01-S02", "check was wrong")
        self.assertEqual(n["L2-T01-S02"]["state"], "IN PROGRESS")
        self.assertEqual(n["L2.A.T01.S"]["state"], "WAITING")
        self.assertEqual(n["L2-T01-S02"]["evidence"], {})
        self.assertTrue(n["L2-T01-S02"]["previous_evidence"])
        self.assertIn("reason", self.refused(S.reopen, self.state, "L2-T01-S01", " "))

    def test_tampering_shows(self):
        self.good()
        rec = self.root / "evidence" / "mod" / "r-L2-T01-F01" / "record.json"
        rec.write_text(rec.read_text().replace("PASS", "FAIL"))
        self.assertTrue(any("changed after completion" in p for p in S.problems(self.root, self.state)))
        rec.unlink()
        self.assertTrue(any("missing" in p for p in S.problems(self.root, self.state)))
        self.nodes()["L2-T01-F01"]["state"] = "WAITING"
        self.assertTrue(any("impossible state" in p for p in S.problems(self.root, self.state)))

    def test_ready_order_and_pair(self):
        lines = S.ready(self.state, 10)
        ids = [l.split()[0] for l in lines if l.startswith("L")]
        self.assertEqual(ids[0], "L2-T02-F01")  # CAM-16 tasks first
        self.assertNotIn("L3-T01-F01", ids)
        self.assertNotIn("L2-T01-B01", ids)
        self.assertTrue(lines[-1].startswith("possible parallel pair: L2-T02-F01 and L2-T01-F01"))


class Delegations(Base):
    def test_rows(self):
        self.assertEqual([w["id"] for w in self.state["delegations"]], ["W01", "W02", "W03"])
        plan = (self.root / "test_plan.md").read_text()
        self.assertIn("| W03 | ", plan)
        self.assertLess(plan.index("| W03 |"), plan.index("## Next"))
        S.done_w(self.root, self.state, self.w, "built", reviewer=self.r)
        self.assertIn("built; reviewer W03", (self.root / "test_plan.md").read_text())
        self.assertIn("already done", self.refused(S.done_w, self.root, self.state, self.w, "again"))
        self.assertIn("already", self.refused(S.import_w, self.root, self.state))
        self.assertIn("no goal", self.refused(S.add_w, self.root, self.state, "L9-T01-F01", "x", "y"))

    def test_cli_saves_and_refuses(self):
        (self.root / "verification_state.json").write_text(json.dumps(self.state))
        ok = subprocess.run(["python3", "-B", str(Path(S.__file__)), "--root", str(self.root),
                             "goals", "start", "L2-T01-F01", "--w", self.w], capture_output=True, text=True)
        self.assertEqual(ok.returncode, 0, ok.stderr)
        saved = json.loads((self.root / "verification_state.json").read_text())
        self.assertEqual(saved["goals"]["nodes"]["L2-T01-F01"]["state"], "IN PROGRESS")
        before = hashlib.sha256((self.root / "verification_state.json").read_bytes()).hexdigest()
        no = subprocess.run(["python3", "-B", str(Path(S.__file__)), "--root", str(self.root),
                             "goals", "start", "L3-T01-F01", "--w", self.w], capture_output=True, text=True)
        self.assertEqual(no.returncode, 1)
        self.assertIn("REFUSED", no.stderr)
        self.assertEqual(before, hashlib.sha256((self.root / "verification_state.json").read_bytes()).hexdigest())


ORDERED = SPEC + """
| Order | Task | Name | Why |
|---|---|---|---|
| 1 | L0-T01 | Factory | base |
| 2 | L2-T02 | Enrol | first |
| 3 | L2-T01 | Start | second |
| 4 | L3-T01 | Media | last |

| Leaf | What | n | Tag | From |
|---|---|---|---|---|
| L0-T01-F01 | factory works | 1 | NEW | new |
"""


class Order(Base):
    """Level 0 and the spec's order of work (VVR-GOAL-012, VVR-SCOPE-032)."""

    def rebuild(self, text):
        (self.dir / "spec.md").write_text(text)
        S.build(self.root, self.state, "../spec.md")

    def test_level0_gates_level2(self):
        self.rebuild(ORDERED)
        n = self.nodes()
        self.assertEqual(n["L0"]["requires"], [])
        self.assertEqual(n["L2"]["requires"], ["L0"])
        self.assertEqual(n["L3"]["requires"], ["L2"])
        self.assertNotIn("L0.B", n)  # one phase, no chains, no matrix
        self.assertNotIn("L0.A.chains", n)
        self.assertEqual(n["L0.A.T01"]["title"], "L0-T01 Factory (Phase A)")
        self.assertIn("needs L0", self.refused(S.start, self.state, "L2-T01-F01", self.w))
        S.start(self.state, "L0-T01-F01", self.w)

    def test_order_table_decides(self):
        self.rebuild(ORDERED)
        ids = [line.split()[1] for line in S.work_order(self.state) if not line.startswith("--")]
        self.assertEqual(ids[:5], ["L0-T01-F01", "L2-T02-F01", "L2-T02-S01", "L2-T01-F01", "L2-T01-S01"])
        self.assertLess(ids.index("L2.A.chains"), ids.index("L2-T01-B01"))  # Phase B after the Phase A runs
        self.assertEqual(S.ready(self.state, 1)[0].split()[0], "L0-T01-F01")

    def test_without_table_cam16_first(self):
        ids = [line.split()[1] for line in S.work_order(self.state) if not line.startswith("--")]
        self.assertEqual(ids[0], "L2-T02-F01")  # L2-T02 is under CAM-16

    def test_component_waves(self):
        waves = ORDERED + """
| Wave | Module | Prefix | Parts | Leaves |
|---|---|---|---|---|
| 1 | `media` | M | core | 2 |
| 2 | `device_admin` | D | rig | 1 |
| 3 | `LOCAL` | — | new | 2 |

| Leaf | What | n | Tag | From |
|---|---|---|---|---|
| L2-T01-F02 | split from media | 1 | SPLIT | M7 |
| L2-T01-F03 | merged media and admin | 1 | MERGE | M8, D2 |
| L2-T02-F02 | imported from admin | 1 | IMPORT | D9 |
"""
        self.rebuild(waves)
        ids = [line.split()[1] for line in S.work_order(self.state, "L2") if not line.startswith("--")]
        # wave 1: IMPORT (T02-F01, M5) before SPLIT (T01-S01, T01-S02, T01-F02 by task order T02, T01);
        # wave 2: the MERGE that also needs the admin module, after the IMPORT from it; LOCAL last.
        self.assertEqual(ids[:7], ["L2-T02-F01", "L2-T01-F02", "L2-T01-S01", "L2-T01-S02",
                                   "L2-T02-F02", "L2-T01-F03", "L2-T02-S01"])
        self.assertEqual(ids.index("L2.A.chains"), ids.index("L2-T01-F01") + 1)  # runs after every leaf
        with self.assertRaises(ValueError):
            self.rebuild(waves.replace("| 2 | `device_admin` | D |", "| 2 | `device_admin` | M |"))

    def test_order_table_must_cover_every_task(self):
        with self.assertRaises(ValueError):
            self.rebuild(ORDERED.replace("| 3 | L2-T01 | Start | second |\n", ""))
        with self.assertRaises(ValueError):
            self.rebuild(ORDERED.replace("| 3 | L2-T01 |", "| 3 | L2-T02 |"))


class Branches(Base):
    """One branch per step of the order of work, each from the finished tip of the one before."""

    rebuild = Order.rebuild

    def sh(self, *args, cwd=None):
        return subprocess.run(["git", "-C", str(cwd or self.dir), "-c", "user.email=t@t", "-c", "user.name=t", *args],
                              capture_output=True, text=True, check=True).stdout.strip()

    def setUp(self):
        super().setUp()
        self.rebuild(ORDERED)
        self.main = self.sh("branch", "--show-current")

    def test_chain_in_order(self):
        self.assertEqual(S.steps(self.state)[:3], ["L0", "L2A", "L2A-RUNS"])
        self.assertIn("next step to branch is L0", self.refused(S.branch_add, self.root, self.state, "L2A", "b", "../wt"))
        self.assertIn("--parent", self.refused(S.branch_add, self.root, self.state, "L0", self.main, "..", existing=True))
        S.branch_add(self.root, self.state, "L0", self.main, "..", existing=True, parent=self.main)
        # Level 0 not complete: the next step's branch cannot start yet
        self.assertIn("L0 is not complete", self.refused(S.branch_add, self.root, self.state, "L2A", "vvr/w1", "../wt"))
        # a Level 2 goal has no branch yet
        for nid, v in self.nodes().items():
            if nid.startswith("L0"):
                v["state"] = "COMPLETE"
        self.assertIn("no branch yet", self.refused(S.start, self.state, "L2-T02-F01", self.w, self.root))
        S.branch_add(self.root, self.state, "L2A", "vvr/w1", "../wt")
        self.assertEqual(self.sh("branch", "--show-current", cwd=self.dir / "wt"), "vvr/w1")
        self.assertEqual(S.branch_problems(self.root, self.state), [])
        S.start(self.state, "L2-T02-F01", self.w, self.root)
        # the parent moves on: shown as a problem, never fixed by the tool
        self.sh("commit", "-q", "--allow-empty", "-m", "later on L0")
        self.assertIn("1 commit(s) not in vvr/w1", " ".join(S.branch_problems(self.root, self.state)))
        self.assertEqual([l.split()[0] for l in S.branch_list(self.root, self.state)][:2], ["L0", "L2A"])

    def test_work_only_on_the_step_branch(self):
        S.branch_add(self.root, self.state, "L0", self.main, "..", existing=True, parent=self.main)
        self.sh("checkout", "-q", "-b", "elsewhere")
        self.assertIn("not on", self.refused(S.start, self.state, "L0-T01-F01", self.w, self.root))
        self.sh("checkout", "-q", self.main)
        S.start(self.state, "L0-T01-F01", self.w, self.root)
        stray = self.sh("commit-tree", "HEAD^{tree}", "-m", "not on the branch")
        run = self.run_record("stray", [{"id": "L0-T01-F01", "result": "PASS"}], commit=stray)
        self.assertIn("not on " + self.main, self.refused(S.complete, self.root, self.state, "L0-T01-F01", run,
                                                         self.w, self.r, no_control="x"))
        ok = self.run_record("ok", [{"id": "L0-T01-F01", "result": "PASS"}])
        S.complete(self.root, self.state, "L0-T01-F01", ok, self.w, self.r, no_control="x")


if __name__ == "__main__":
    unittest.main()
