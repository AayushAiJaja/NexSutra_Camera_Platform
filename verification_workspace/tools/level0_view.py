#!/usr/bin/env python3
"""Generate level0-tests.html: one animation per Level 0 goal (L0-T01 to T05) and its controls.

Run on demand only; nothing calls it automatically. It runs the Level 0 test of
verification/uvm once normally and once per VERIFY_FAULT control, into a temporary folder
that is deleted afterwards (never evidence/, never counted), and puts what each run
observed into the hand-written page template tools/level0_view.html. The leaf texts
come from the run records and spec section 10.2; the status from verification_state.json.

The scenes in the template are written by hand for the 19 leaves below. If the leaves or
the controls change, the generator refuses to run until the template is updated.

Usage: level0_view.py [--root DIR] [--out DIR] [--go PATH]
       writes OUT/level0-tests.html (default: verification_workspace/verification_htmls, git-ignored)
"""
import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

LEAVES = ["L0-T01-F01", "L0-T01-F02", "L0-T01-F03", "L0-T01-F04", "L0-T01-F05", "L0-T01-S01", "L0-T01-S02",
          "L0-T02-F01", "L0-T02-F02", "L0-T02-F03", "L0-T02-S01",
          "L0-T03-F01", "L0-T03-S01",
          "L0-T04-F01", "L0-T04-F02", "L0-T04-F03", "L0-T04-S01",
          "L0-T05-F01", "L0-T05-F02"]
MARKER = "L0-T00-F00"  # fails every control run, so a control run is never evidence
SPEC = "docs/vvr/NEX-VVR-SPEC-001.md"
UVM = "verification/uvm"
DEFAULT_GO = "/opt/homebrew/opt/go@1.25/bin/go"


def controls(repo):
    """(fault name, leaf ID) pairs, in the order of uvm/faults_test.go."""
    src = (repo / UVM / "faults_test.go").read_text()
    return re.findall(r'^\t\{"([a-z0-9-]+)", "(L0-T\d\d-[FS]\d\d)"', src, re.M)


def run_l0(repo, go, out_dir, fault):
    env = dict(os.environ, GOTOOLCHAIN="go1.25.0", VERIFY_EVIDENCE_DIR=str(out_dir),
               VERIFY_RUN_ID=fault or "normal", VERIFY_FAULT=fault,
               TMPDIR=os.path.realpath(os.environ.get("TMPDIR", tempfile.gettempdir())))
    env.pop("VERIFY_MODULE", None)
    proc = subprocess.run([go, "test", "-count=1", "-tags", "verification", "-run", "^TestL0$", "./verification/uvm/"],
                          cwd=repo, env=env, capture_output=True, text=True)
    records = list(Path(out_dir).rglob("record.json"))
    if len(records) != 1:
        raise SystemExit(f"run {fault or 'normal'}: expected one record.json, found {len(records)}\n{proc.stdout[-2000:]}{proc.stderr[-2000:]}")
    return json.loads(records[0].read_text())


def status_line(root):
    nodes = json.loads((root / "verification_state.json").read_text())["goals"]["nodes"]
    leaves = [nodes[i] for i in LEAVES if i in nodes]
    if len(leaves) != len(LEAVES):
        return "Level 0 leaves not found in the saved state."
    states = Counter(n["state"] for n in leaves)
    ws = sorted({n.get("w") for n in leaves if n.get("w")})
    text = ", ".join(f"{k} {v}" for k, v in sorted(states.items()))
    done = states.get("COMPLETE", 0)
    rest = "" if done == len(LEAVES) else (" A leaf is complete only after formatting, mutation review by test-reviewer, "
                                           "its control, and a recorded run at the baseline.")
    return f"{len(LEAVES)} Level 0 leaves: {text}" + (f" (under {', '.join(ws)})." if ws else ".") + rest


def build(root, go):
    repo = root.parent
    spec = (repo / SPEC).read_text()
    spec_ids = re.findall(r"^\| (L0-T\d\d-[FS]\d\d) \|", spec, re.M)
    if spec_ids != LEAVES:
        raise SystemExit(f"spec Level 0 leaves changed; update the template scenes first: {spec_ids}")
    ctl = controls(repo)
    if sorted(l for _, l in ctl) != sorted(LEAVES):
        raise SystemExit(f"controls no longer one per leaf; update the template first: {ctl}")
    template = (root / "tools" / "level0_view.html").read_text()
    missing = [f for f, _ in ctl if f'"{f}"' not in template]
    if missing:
        raise SystemExit(f"controls without a description in the template: {missing}")

    tmp = Path(tempfile.mkdtemp(prefix="level0-view-"))
    try:
        normal = run_l0(repo, go, tmp / "normal", "")
        by_id = {c["id"]: c for c in normal["checks"]}
        if sorted(by_id) != sorted(LEAVES):
            raise SystemExit(f"normal run recorded other checks than the 19 leaves: {sorted(by_id)}")
        leaves = {}
        for lid in LEAVES:
            c = by_id[lid]
            m = re.search(r"^\| " + re.escape(lid) + r" \| ([^|]+) \|", spec, re.M)
            leaves[lid] = {"action": c["action"], "expected": c["expected"], "observed": c["observed"], "result": c["result"],
                           "spec": m.group(1).strip().replace("`", "")}
        caught = 0
        for fault, lid in ctl:
            print(f"  control {fault}", file=sys.stderr)
            rec = run_l0(repo, go, tmp / fault, fault)
            checks = {c["id"]: c for c in rec["checks"]}
            own = checks[lid]
            also = [i for i, c in checks.items() if c["result"] == "FAIL" and i not in (lid, MARKER)]
            leaves[lid]["control"] = {"fault": fault, "observed": own["observed"], "result": own["result"], "alsoFails": also}
            caught += own["result"] == "FAIL"
    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    passed = sum(l["result"] == "PASS" for l in leaves.values())
    run = {"commit": normal["branch_commit"][:7], "base": normal["product_base_commit"][:7], "go": normal["go_version"],
           "date": normal["started_at"][:10], "dirty": bool(normal["uncommitted_changes"]),
           "normal": f"{passed} of {len(LEAVES)} PASS, result {normal['result']}",
           "controls": f"{caught} of {len(ctl)} FAIL their own leaf"}
    data = {"run": run, "leaves": leaves, "status": status_line(root),
            "generated": datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M UTC")}
    return template.replace("__DATA__", json.dumps(data, ensure_ascii=False).replace("</", "<\\/")), run


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    ap.add_argument("--out", type=Path, default=Path(__file__).resolve().parents[1] / "verification_htmls")
    ap.add_argument("--go", default=DEFAULT_GO if Path(DEFAULT_GO).exists() else "go")
    a = ap.parse_args()
    page, run = build(a.root, a.go)
    a.out.mkdir(parents=True, exist_ok=True)
    (a.out / "level0-tests.html").write_text(page)
    print(f"wrote {a.out / 'level0-tests.html'}: normal {run['normal']}; controls {run['controls']}; "
          f"commit {run['commit']}{' (uncommitted changes)' if run['dirty'] else ''}")


if __name__ == "__main__":
    main()
