#!/usr/bin/env python3
"""The verification state: the goal tree and the delegations, changed only through checked transitions.

The goal tree is built from NEX-VVR-SPEC-001 section 10.2 (Levels 2 and 3) and kept in
verification_state.json under "goals"; delegations (W rows) under "delegations". Every change
goes through this tool, which refuses transitions the rules do not allow (spec 10.1, VVR-GOAL-001
to 011).

  state.py goals build [--spec PATH]          build or refresh the tree from the spec; keeps states and evidence
  state.py goals show <id>                    one goal, its parents, gates and evidence
  state.py goals summary                      progress per level, phase and task
  state.py goals ready [--limit N]            goals that may start now, in order; marks a possible parallel pair
  state.py goals order [--level L0|L2|L3]     the whole work queue in order (spec 10.1, "Order of work")
  state.py goals start <id> --w W             NOT STARTED -> IN PROGRESS (gates checked)
  state.py goals complete <id> --run DIR [--w W --review W --control RECORD | --no-control REASON | --no-new-code]
                                              IN PROGRESS -> COMPLETE, only with the evidence the rules ask for
  state.py goals reopen <id> --reason TEXT    COMPLETE or IN PROGRESS -> IN PROGRESS / NOT STARTED, with the reason kept
  state.py w import                           read the plan's Delegation log into the state (once)
  state.py w add --goal ID --worker NAME --task TEXT     new W number; also written as a plan row
  state.py w done <W> --outcome TEXT [--reviewer TEXT] [--evidence TEXT]
  state.py set next TEXT | waiting add|remove TEXT | blocker add|remove TEXT
  state.py branch list                        the chain of step branches (one per step of the order of work)
  state.py branch add STEP --branch NAME --worktree PATH [--existing] [--parent BRANCH]
                                              register the next step's branch; without --existing, create it and
                                              its worktree from the tip of the previous step's branch

Branches (owner decision 2026-12-08): every step of the order of work (Level 0; Level 2 Phase A
wave by wave; the Level 2 chained runs and matrix; Level 2 Phase B; Level 3 Phase A, its runs,
Phase B) has its own branch, started from the tip of the previous step's branch, and only when
every goal of that step is complete. Once a step has a branch, `goals start` refuses a goal of the
step unless its worktree is on that branch, and `goals complete` refuses a run whose commit is
not on it.

Paths are relative to this workspace (--root). Results are never stored here: a goal points to its
evidence folders, and the roll-up and status tool read the results from them.
"""
import argparse
import hashlib
import json
import re
import subprocess
import sys
from datetime import date
from pathlib import Path

LEAF_STATES = ("NOT STARTED", "IN PROGRESS", "COMPLETE", "OUT")
PARENT_STATES = ("WAITING",) + LEAF_STATES
TAGS = ("IMPORT", "SPLIT", "MERGE", "EXTEND", "LOCAL", "NEW", "OUT")
GROUPS = {"F": "features", "S": "security", "G": "expected gaps", "B": "timing (Phase B)", "O": "out of level"}
GROUP_ORDER = "FSGBO"
COUNTED = ("PASS", "FAIL")  # results that complete a leaf; BLOCKED and NOT RUN do not (VVR-GOAL-005)
SPEC_DEFAULT = "../docs/vvr/NEX-VVR-SPEC-001.md"
ALIAS = re.compile(r"\b([MOPDVG]\d{1,2}(?:-[a-z]+(?:-[a-z]+)*)?)\b")
LEAF_ROW = re.compile(r"^\|\s*(L[023]-T\d{2}-[A-Z]\d{2}[^|]*?)\s*\|\s*(.*?)\s*\|\s*(.*?)\s*\|\s*(.*?)\s*\|\s*(.*?)\s*\|\s*$")
TASK_ROW = re.compile(r"^\|\s*(L[023]-T\d{2})\s*\|\s*(.*?)\s*\|")
ORDER_ROW = re.compile(r"^\|\s*(\d+)\s*\|\s*(L[023]-T\d{2})\s*\|\s*(.*?)\s*\|")  # spec 10.1, "Order of work"
WAVE_ROW = re.compile(r"^\|\s*(\d+)\s*\|\s*`([A-Za-z_]+)`\s*\|\s*([A-Z—-])\s*\|")  # spec 10.1, "Component waves"
TAG_RANK = ("IMPORT", "SPLIT", "MERGE", "EXTEND", "LOCAL", "NEW", "OUT")  # simplest change first
LEVELS = {"L0": "Level 0: the testbench base", "L2": "Level 2: the Go camera platform",
          "L3": "Level 3: MediaMTX with the Go platform"}
LEVEL_ORDER = ("L0", "L2", "L3")


class Refused(Exception):
    """A transition the rules do not allow."""


# ---------------------------------------------------------------- files

def load(root):
    return json.loads((root / "verification_state.json").read_text())


def save(root, state):
    state["saved"] = date.today().isoformat()
    text = json.dumps(state, indent=2, ensure_ascii=False) + "\n"
    tmp = root / "verification_state.json.tmp"
    tmp.write_text(text)
    tmp.replace(root / "verification_state.json")


def git(root, *args):
    run = subprocess.run(["git", "-C", str(root), *args], capture_output=True, text=True)
    return run.stdout.strip() if run.returncode == 0 else None


# ---------------------------------------------------------------- building the tree from the spec

def expand_ids(cell, count):
    """'L2-T01-S01–S04' -> four IDs; 'L3-T02-F01, S01–S02' -> three; one ID with n > 1 -> ID.1 … ID.n."""
    m = re.match(r"(L[023]-T\d{2})-(.*)$", cell.strip())
    if not m:
        raise ValueError(f"not a leaf ID: {cell}")
    prefix, rest = m.groups()
    ids = []
    for part in [p.strip() for p in rest.split(",")]:
        r = re.fullmatch(r"([A-Z])(\d{2})(?:\s*[–-]\s*([A-Z])(\d{2}))?", part)
        if not r:
            raise ValueError(f"cannot read leaf IDs in {cell!r}")
        letter, first, letter2, last = r.groups()
        if letter2 and letter2 != letter:
            raise ValueError(f"range crosses groups in {cell!r}")
        for k in range(int(first), int(last or first) + 1):
            ids.append(f"{prefix}-{letter}{k:02d}")
    if count is not None and len(ids) != count:
        if len(ids) == 1 and count > 1:
            ids = [f"{ids[0]}.{k}" for k in range(1, count + 1)]
        else:
            raise ValueError(f"{cell!r}: {len(ids)} IDs but n = {count}")
    return ids


def parse_spec(text):
    """Leaves from the section 10.2 tables, and the CAM column of the Level 2 task table."""
    leaves, task_cams, task_names, order, waves = [], {}, {}, {}, {}
    for line in text.splitlines():
        wv = WAVE_ROW.match(line)
        if wv:
            key = "LOCAL" if wv.group(2) == "LOCAL" else wv.group(3)
            if key in waves:
                raise ValueError(f"component waves: {key} listed twice")
            waves[key] = int(wv.group(1))
            continue
        o = ORDER_ROW.match(line)
        if o:
            if o.group(2) in order:
                raise ValueError(f"order of work: {o.group(2)} listed twice")
            order[o.group(2)] = int(o.group(1))
            if o.group(2).startswith("L0-"):  # Level 0 has no task table; its names come from here
                task_names.setdefault(o.group(2), o.group(3))
            continue
        m = LEAF_ROW.match(line)
        if m:
            cell, what, n, tag, origin = m.groups()
            count = int(n) if n.isdigit() else None
            tags = [t.strip() for t in tag.split("+")]
            bad = [t for t in tags if t not in TAGS]
            if bad:
                raise ValueError(f"{cell}: unknown tag {bad}")
            for leaf_id in expand_ids(cell, count):
                leaves.append({"id": leaf_id, "text": what, "tags": tags, "from": origin,
                               "aliases": sorted(set(ALIAS.findall(origin))),
                               "expandable": None if count is not None else n})
            continue
        t = TASK_ROW.match(line)
        if t and t.group(1) not in task_names:
            cols = [c.strip() for c in line.strip().strip("|").split("|")]
            task_names[t.group(1)] = cols[1]
            if t.group(1).startswith("L2-") and len(cols) >= 5:
                task_cams[t.group(1)] = cols[4]
    if not leaves:
        raise ValueError("no leaf rows found (spec section 10.2)")
    if order:
        missing = sorted({leaf["id"][:6] for leaf in leaves} - set(order))
        if missing:
            raise ValueError(f"order of work (spec 10.1) misses tasks {', '.join(missing)}")
    return leaves, task_cams, task_names, [t for t, _ in sorted(order.items(), key=lambda kv: kv[1])], waves


def tree_from(leaves, task_cams, task_names):
    nodes = {}

    def node(nid, kind, parent, title, requires=()):
        nodes.setdefault(nid, {"id": nid, "kind": kind, "parent": parent, "title": title,
                               "requires": list(requires), "state": "WAITING"})
        return nodes[nid]

    present = [lv for lv in LEVEL_ORDER if lv in ("L2", "L3") or any(x["id"].startswith(lv) for x in leaves)]
    for i, level in enumerate(present):
        # Each level needs the one before it: L0 (testbench base) before L2, L2 before L3.
        node(level, "level", None, LEVELS[level], requires=present[i - 1:i])
        node(f"{level}.A", "phase", level, f"{level} Phase A: features and security")
        if level != "L0":
            node(f"{level}.B", "phase", level, f"{level} Phase B: timing", requires=[f"{level}.A"])
    for leaf in leaves:
        level, task, gid = leaf["id"][:2], leaf["id"][:6], leaf["id"].split("-")[2][0]
        phase = "B" if gid == "B" else "A"
        if f"{level}.{phase}" not in nodes:
            raise ValueError(f"{leaf['id']}: {LEVELS[level]} has no Phase {phase}")
        tnode = node(f"{level}.{phase}.{task[3:]}", "task", f"{level}.{phase}",
                     f"{task} {task_names.get(task, '')} ({'Phase B' if phase == 'B' else 'Phase A'})")
        tnode["cam"] = task_cams.get(task, "")
        gnode = node(f"{tnode['id']}.{gid}", "group", tnode["id"], f"{task} {GROUPS[gid]}")
        nodes[leaf["id"]] = {"id": leaf["id"], "kind": "leaf", "parent": gnode["id"], "title": leaf["text"],
                             "requires": [], "state": "OUT" if "OUT" in leaf["tags"] else "NOT STARTED",
                             "tags": leaf["tags"], "from": leaf["from"], "aliases": leaf["aliases"],
                             "expandable": leaf["expandable"], "evidence": {}}
    for level in ("L2", "L3"):  # Level 0 has no chains or run matrix: it has no system under verification
        tasks = sorted(n for n, v in nodes.items() if v["kind"] == "task" and v["parent"] == f"{level}.A")
        node(f"{level}.A.chains", "run", f"{level}.A", f"{level} chained runs across tasks", requires=tasks)
        node(f"{level}.A.matrix", "run", f"{level}.A", f"{level} run matrix: 1 to 4 cameras, 1 to 1 and 1 to many",
             requires=[f"{level}.A.chains"])
        nodes[f"{level}.A.chains"]["state"] = nodes[f"{level}.A.matrix"]["state"] = "NOT STARTED"
        nodes[f"{level}.A.chains"]["evidence"] = {}
        nodes[f"{level}.A.matrix"]["evidence"] = {}
    parents = {v["parent"] for v in nodes.values()}
    for v in nodes.values():
        v.setdefault("evidence", {})
        if v["state"] == "WAITING" and v["id"] not in parents:
            v["state"] = "NOT STARTED"  # a goal with nothing below it is a leaf from the start
    return nodes


def build(root, state, spec_path):
    spec = (root / spec_path).resolve()
    text = spec.read_text()
    leaves, cams, names, order, waves = parse_spec(text)
    fresh = tree_from(leaves, cams, names)
    old = (state.get("goals") or {}).get("nodes", {})
    kept, gone = 0, []
    for nid, v in old.items():
        if nid in fresh:
            for key in ("state", "evidence", "history", "w"):
                if key in v:
                    fresh[nid][key] = v[key]
            kept += 1
        elif v.get("state") not in (None, "NOT STARTED", "WAITING", "OUT"):
            gone.append(nid)
    if gone:
        raise Refused(f"the spec no longer has goals that have progress: {', '.join(gone)}. "
                      "Change the spec back, or reopen those goals first.")
    state["goals"] = {"source": {"spec": spec_path, "sha256": hashlib.sha256(text.encode()).hexdigest(),
                                 "built": date.today().isoformat()}, "order": order, "waves": waves, "nodes": fresh}
    recompute(state)
    n_leaves = sum(1 for v in fresh.values() if v["kind"] == "leaf")
    return f"{n_leaves} leaves, {len(fresh) - n_leaves} parent goals; kept the progress of {kept}"


# ---------------------------------------------------------------- the rules

def nodes_of(state):
    if "goals" not in state:
        raise Refused("no goal tree yet: run `state.py goals build`")
    return state["goals"]["nodes"]


def children(nodes, nid):
    return [v for v in nodes.values() if v["parent"] == nid]


def done(v):
    return v["state"] in ("COMPLETE", "OUT")


def recompute(state):
    """Parents follow their children, bottom-up. A parent whose children are all complete becomes a
    leaf (NOT STARTED); a complete parent whose child reopens goes back to WAITING."""
    nodes = nodes_of(state)
    depth = {}

    def d(nid):
        if nid not in depth:
            p = nodes[nid]["parent"]
            depth[nid] = 0 if p is None else d(p) + 1
        return depth[nid]

    for nid in sorted(nodes, key=d, reverse=True):
        v = nodes[nid]
        kids = children(nodes, nid)
        if not kids:
            continue
        if all(k["state"] == "OUT" for k in kids):
            v["state"] = "OUT"
        elif all(done(k) for k in kids):
            if v["state"] in ("WAITING", "OUT"):
                v["state"] = "NOT STARTED"
        elif v["state"] != "WAITING":
            if v["state"] == "COMPLETE":
                v.setdefault("history", []).append({"date": date.today().isoformat(),
                                                    "to": "WAITING", "why": "a child reopened"})
            v["state"] = "WAITING"


def ancestors(nodes, nid):
    out, p = [], nodes[nid]["parent"]
    while p:
        out.append(p)
        p = nodes[p]["parent"]
    return out


def gates(nodes, nid):
    """Unmet requirements of the goal and of every parent above it."""
    missing = []
    for a in [nid] + ancestors(nodes, nid):
        for r in nodes[a].get("requires", []):
            if not done(nodes[r]):
                missing.append(f"{a} needs {r}")
    return missing


def delegation(state, w):
    for row in state.get("delegations", []):
        if row["id"] == w:
            return row
    raise Refused(f"{w} is not in the Delegation log: add it with `state.py w add`")


def transition(state, nid, new, why):
    v = nodes_of(state)[nid]
    v.setdefault("history", []).append({"date": date.today().isoformat(), "from": v["state"], "to": new, "why": why})
    v["state"] = new


def start(state, nid, w, root=None):
    nodes = nodes_of(state)
    v = nodes.get(nid) or _unknown(nid)
    if root is not None and v["kind"] in ("leaf", "run"):
        on_step_branch(root, state, v)
    if v["state"] != "NOT STARTED":
        raise Refused(f"{nid} is {v['state']}: only a NOT STARTED goal can start"
                      + (" (its children are not all complete)" if v["state"] == "WAITING" else ""))
    missing = gates(nodes, nid)
    if missing:
        raise Refused(f"{nid} cannot start yet: " + "; ".join(missing))
    delegation(state, w)
    v["w"] = w
    transition(state, nid, "IN PROGRESS", f"started under {w}")


def read_record(root, path, label):
    folder = (root / path) if not Path(path).is_absolute() else Path(path)
    record = folder / "record.json" if folder.is_dir() else folder
    try:
        data = json.loads(record.read_text())
    except (OSError, ValueError) as err:
        raise Refused(f"{label}: cannot read {record}: {err}")
    return record, data


def matching(v, checks):
    """The record's checks that belong to this goal: by goal ID (or ID.k / ID/x for expandable goals),
    or by an earlier check ID unless the goal is SPLIT (a SPLIT leaf must be recorded under its own ID)."""
    nid, out = v["id"], []
    for c in checks:
        cid = str(c.get("id", ""))
        if cid == nid or (v.get("expandable") and (cid.startswith(nid + ".") or cid.startswith(nid + "/"))):
            out.append(c)
        elif "SPLIT" not in v.get("tags", []) and cid in v.get("aliases", []):
            out.append(c)
    return out


def complete(root, state, nid, run, w=None, review=None, control=None, no_control=None, no_new_code=False):
    nodes = nodes_of(state)
    v = nodes.get(nid) or _unknown(nid)
    if v["state"] != "IN PROGRESS":
        raise Refused(f"{nid} is {v['state']}: only an IN PROGRESS goal can complete")
    evidence = {}
    # 1. the run at a clean, recorded commit (VVR-GOAL-005; rules runs-and-evidence)
    record_path, rec = read_record(root, run, "--run")
    try:
        rel = record_path.resolve().relative_to((root / "evidence").resolve())
    except ValueError:
        raise Refused("--run must be a run folder under evidence/, written by run.sh")
    if rec.get("uncommitted_changes"):
        raise Refused(f"--run {rel.parent}: made with uncommitted changes; it does not count")
    commit = rec.get("branch_commit", "")
    if not commit or git(root, "cat-file", "-e", f"{commit}^{{commit}}") is None:
        raise Refused(f"--run {rel.parent}: its commit {commit[:7] or '?'} is not in this repository")
    if v["kind"] in ("leaf", "run"):
        b = on_step_branch(root, state, v)
        if b and not git_ok(root, "merge-base", "--is-ancestor", commit, b["branch"]):
            raise Refused(f"--run {rel.parent}: its commit {commit[:7]} is not on {b['branch']}, the branch of step {step_of(state, v)}")
    if v["kind"] == "leaf":
        mine = matching(v, rec.get("checks", []))
        if not mine:
            raise Refused(f"--run {rel.parent}: no check of {nid} in it"
                          + (" (a SPLIT leaf must be recorded under its own ID)" if "SPLIT" in v["tags"] else ""))
        bad = [f"{c['id']}={c.get('result')}" for c in mine if c.get("result") not in COUNTED]
        if bad:
            raise Refused(f"--run {rel.parent}: {', '.join(bad)}; only PASS or FAIL completes a leaf")
        evidence["results"] = {c["id"]: c["result"] for c in mine}
    evidence.update({"run": str(rel.parent), "commit": commit,
                     "record_sha256": hashlib.sha256(record_path.read_bytes()).hexdigest()})
    # 2. who built it and who reviewed it (independence)
    if no_new_code:
        if v["kind"] == "leaf" and not ({"IMPORT", "MERGE"} & set(v.get("tags", []))):
            raise Refused(f"--no-new-code is only for IMPORT or MERGE leaves and parent goals; {nid} is {v.get('tags')}")
        evidence["no_new_code"] = True
    else:
        if not (w and review):
            raise Refused("--w (who built it) and --review (who reviewed it) are needed, or --no-new-code")
        built, checked = delegation(state, w), delegation(state, review)
        if "reviewer" not in checked["worker"].lower():
            raise Refused(f"{review} was done by {checked['worker']}, not by test-reviewer")
        if checked["worker"] == built["worker"]:
            raise Refused("the reviewer and the writer are the same worker")
        evidence.update({"w": w, "review": review})
    # 3. the negative control (leaves only)
    if v["kind"] == "leaf":
        if control:
            cpath, crec = read_record(root, control, "--control")
            mine = matching(v, crec.get("checks", []))
            if not mine or not any(c.get("result") == "FAIL" for c in mine):
                raise Refused(f"--control: {nid} did not FAIL under the control; the check may not be able to fail")
            evidence["control"] = {"fault": crec.get("fault") or crec.get("environment", {}).get("VERIFY_FAULT", ""),
                                   "results": {c["id"]: c.get("result") for c in mine},
                                   "record_sha256": hashlib.sha256(cpath.read_bytes()).hexdigest()}
        elif no_control:
            evidence["control"] = {"none": no_control}
        else:
            raise Refused("--control (a control run where this check FAILs) is needed, or --no-control REASON")
    v["evidence"] = evidence
    transition(state, nid, "COMPLETE", f"evidence {evidence['run']}")
    recompute(state)


def reopen(state, nid, reason):
    nodes = nodes_of(state)
    v = nodes.get(nid) or _unknown(nid)
    if v["state"] not in ("COMPLETE", "IN PROGRESS"):
        raise Refused(f"{nid} is {v['state']}: nothing to reopen")
    if not reason.strip():
        raise Refused("a reason is needed")
    new = "IN PROGRESS" if v["state"] == "COMPLETE" else "NOT STARTED"
    if v["state"] == "COMPLETE":
        v.setdefault("previous_evidence", []).append(v.get("evidence", {}))
        v["evidence"] = {}
    transition(state, nid, new, reason)
    recompute(state)


def _unknown(nid):
    raise Refused(f"no goal {nid}")


# ---------------------------------------------------------------- views

def wave_of(v, waves):
    """The component wave of a leaf (spec 10.1): LOCAL leaves in the LOCAL wave; others in the
    latest wave of the earlier modules their aliases name; with no wave table, all in one."""
    if v["kind"] == "run":
        return 999  # chains and matrix after every leaf of their phase
    if not waves or v["kind"] != "leaf":
        return 0
    if "LOCAL" in v.get("tags", []):
        return waves.get("LOCAL", 99)
    found = [waves[a[0]] for a in v.get("aliases", []) if a[0] in waves]
    return max(found) if found else max(waves.values()) + 1


def order_key(nodes, v, order=(), waves=None):
    """Level 0, 2, 3; Phase A before B; then the component wave (spec 10.1, VVR-GOAL-012); inside
    a wave the simplest change first (IMPORT, SPLIT, MERGE, EXTEND); then the task's place in the
    task order table, or, with no such table, tasks under CAM-16 first, then by number; then
    features, security, gaps, timing; then the leaf number. Runs (chains, matrix) come after the
    leaves of their phase."""
    nid = v["id"]
    level = nid[:2]
    phase = 1 if ".B" in (v["parent"] or "") or ".B" in nid or "-B" in nid else 0
    tnum = re.search(r"T(\d{2})", nid)
    task_id = f"{level}-T{tnum.group(1)}" if tnum else None
    if task_id and task_id in order:
        place = (0, order.index(task_id))
    elif task_id:
        task = nodes.get(nodes.get(v["parent"], {}).get("parent", ""), {}) if v["kind"] == "leaf" else v
        place = (0 if "CAM-16" in task.get("cam", "") else 1, int(tnum.group(1)))
    else:
        place = (9, 99)
    group = re.search(r"-T\d{2}-([A-Z])\d{2}", nid)
    tags = v.get("tags") or ["NEW"]
    simple = max(TAG_RANK.index(t) for t in tags) if waves else 0
    return (LEVEL_ORDER.index(level) if level in LEVEL_ORDER else 9, phase, wave_of(v, waves or {}), simple, place,
            GROUP_ORDER.index(group.group(1)) if group else 9, nid)


def ordering(state):
    nodes, order, waves = nodes_of(state), state["goals"].get("order", []), state["goals"].get("waves", {})
    return lambda v: order_key(nodes, v, order, waves)


def ready(state, limit=10):
    nodes = nodes_of(state)
    open_ = [v for v in nodes.values() if v["state"] == "NOT STARTED" and not gates(nodes, v["id"])]
    open_.sort(key=ordering(state))
    lines = []
    for v in open_[:limit]:
        tags = "+".join(v.get("tags", [])) or v["kind"]
        lines.append(f"{v['id']:<16} {tags:<12} {v['title'][:90]}")
    pair = []
    for v in open_:
        if not pair or (v["kind"] == "leaf" and v["id"][:6] != pair[0]["id"][:6]):
            pair.append(v)
        if len(pair) == 2:
            break
    if len(pair) == 2:
        lines.append(f"possible parallel pair: {pair[0]['id']} and {pair[1]['id']} "
                     "(different tasks; confirm they share no files, ports, database or live state)")
    return lines or ["nothing is ready: see `state.py goals summary`"]


def work_order(state, level=None):
    """Every goal in the order it will be worked on, numbered, with its state: the whole queue,
    not only what is ready. Parents appear after their children (VVR-GOAL-003)."""
    nodes = nodes_of(state)
    rank = ordering(state)
    goals = [v for v in nodes.values() if v["kind"] in ("leaf", "run") and v["state"] != "OUT"
             and (level is None or v["id"].startswith(level))]
    goals.sort(key=rank)
    lines, task = [], None
    for i, v in enumerate(goals, 1):
        here = v["parent"] if v["kind"] == "leaf" else v["id"]
        here = nodes[here]["parent"] if v["kind"] == "leaf" else here
        if here != task:
            task = here
            lines.append(f"-- {nodes[here]['title']}")
        tags = "+".join(v.get("tags", [])) or v["kind"]
        lines.append(f"{i:>4} {v['id']:<16} {v['state']:<12} {tags:<12} {v['title'][:70]}")
    return lines


def counts(state):
    """Leaf counts per level and phase, by state, for the status summary."""
    nodes = nodes_of(state)
    out = {}
    for v in nodes.values():
        if v["kind"] != "leaf":
            continue
        key = v["parent"].split(".")[0] + "." + v["parent"].split(".")[1]
        out.setdefault(key, {}).setdefault(v["state"], 0)
        out[key][v["state"]] += 1
    return out


def summary(state):
    nodes = nodes_of(state)
    lines = []
    for key, by in sorted(counts(state).items()):
        total = sum(n for s, n in by.items() if s != "OUT")
        lines.append(f"{key:<5} {by.get('COMPLETE', 0):>3}/{total:<3} complete, "
                     f"{by.get('IN PROGRESS', 0)} in progress" + (f", {by['OUT']} out" if by.get("OUT") else ""))
    for v in sorted(nodes.values(), key=ordering(state)):
        if v["kind"] == "task":
            leaves = [x for g in children(nodes, v["id"]) for x in children(nodes, g["id"]) if x["state"] != "OUT"]
            c = sum(1 for x in leaves if x["state"] == "COMPLETE")
            lines.append(f"  {v['id']:<12} {c:>3}/{len(leaves):<3} {v['state']:<12} {v['title'][:60]}")
    return lines


def show(state, nid):
    nodes = nodes_of(state)
    v = nodes.get(nid) or _unknown(nid)
    lines = [f"{nid}  {v['kind']}  {v['state']}", f"  {v['title']}"]
    for key in ("tags", "from", "aliases", "expandable", "w", "requires"):
        if v.get(key):
            lines.append(f"  {key}: {v[key]}")
    lines.append(f"  parents: {' > '.join(reversed(ancestors(nodes, nid))) or '-'}")
    g = gates(nodes, nid)
    lines.append(f"  gates: {'; '.join(g) if g else 'open'}")
    if v.get("evidence"):
        lines.append(f"  evidence: {json.dumps(v['evidence'])}")
    for h in v.get("history", [])[-5:]:
        lines.append(f"  {h['date']} {h.get('from', '')} -> {h['to']}: {h['why']}")
    kids = children(nodes, nid)
    if kids:
        lines.append(f"  children: {sum(done(k) for k in kids)}/{len(kids)} complete")
    return lines


def problems(root, state):
    """Inconsistencies the status summary shows as warnings."""
    out = []
    if "goals" not in state:
        # A workspace beside the spec must have the tree; one without the spec (a test fixture) need not.
        return ["no goal tree in the state (tools/state.py goals build)"] if (root / SPEC_DEFAULT).is_file() else []
    src = state["goals"]["source"]
    try:
        text = (root / src["spec"]).read_text()
        if hashlib.sha256(text.encode()).hexdigest() != src["sha256"]:
            out.append("the spec changed since the goal tree was built (tools/state.py goals build)")
    except OSError:
        out.append(f"the spec {src['spec']} cannot be read")
    nodes = nodes_of(state)
    known = {d["id"] for d in state.get("delegations", [])}
    for v in nodes.values():
        if v["state"] not in (LEAF_STATES if not children(nodes, v["id"]) else PARENT_STATES):
            out.append(f"{v['id']}: impossible state {v['state']}")
        if v["state"] == "COMPLETE":
            e = v.get("evidence", {})
            if not e.get("run"):
                out.append(f"{v['id']} is COMPLETE without a run")
            elif not (root / "evidence" / e["run"] / "record.json").is_file():
                out.append(f"{v['id']}: its run {e['run']} is missing")
            elif hashlib.sha256((root / "evidence" / e["run"] / "record.json").read_bytes()).hexdigest() != e.get("record_sha256"):
                out.append(f"{v['id']}: its run record changed after completion")
            for key in ("w", "review"):
                if e.get(key) and e[key] not in known:
                    out.append(f"{v['id']}: {e[key]} is not in the Delegation log")
        if v["state"] == "IN PROGRESS" and v.get("w") and v["w"] not in known:
            out.append(f"{v['id']}: {v['w']} is not in the Delegation log")
        if v["state"] in ("IN PROGRESS", "COMPLETE") and gates(nodes, v["id"]):
            out.append(f"{v['id']} is {v['state']} although its gates are closed")
    return out + branch_problems(root, state)


# ---------------------------------------------------------------- delegations

PLAN_HEADER = "| ID | Date | Step | Worker | Task | Outcome | Session | Source |"


def plan_cell(text):
    return str(text).replace("|", "/").replace("\n", " ").strip()


def import_w(root, state):
    if state.get("delegations"):
        raise Refused("delegations are already in the state")
    plan = (root / "test_plan.md").read_text()
    section = plan.split("## Delegation log", 1)[1].split("\n## ", 1)[0]
    rows = []
    for line in section.splitlines():
        cols = [c.strip() for c in line.strip().strip("|").split("|")]
        if re.fullmatch(r"W\d+", cols[0] if cols else ""):
            rows.append({"id": cols[0], "date": cols[1], "goal": cols[2], "worker": cols[3], "task": cols[4],
                         "outcome": cols[5], "status": "done", "source": cols[7] if len(cols) > 7 else ""})
    state["delegations"] = rows
    return f"{len(rows)} delegations imported"


def add_w(root, state, goal, worker, task):
    rows = state.setdefault("delegations", [])
    if goal not in nodes_of(state) and not re.fullmatch(r"S\d+\w*", goal):
        raise Refused(f"no goal {goal}")
    number = max([int(r["id"][1:]) for r in rows] or [0]) + 1
    wid = f"W{number:02d}"
    row = {"id": wid, "date": date.today().isoformat(), "goal": goal, "worker": worker, "task": task,
           "outcome": "open", "status": "open", "source": "state.py"}
    rows.append(row)
    write_plan_row(root, row)
    return wid


def done_w(root, state, wid, outcome, reviewer="", evidence=""):
    row = delegation(state, wid)
    if row["status"] == "done":
        raise Refused(f"{wid} is already done")
    row.update({"status": "done", "outcome": outcome, "reviewer": reviewer, "evidence": evidence})
    write_plan_row(root, row)


def write_plan_row(root, row):
    """The plan shows the delegation as a row; the state is the source."""
    path = root / "test_plan.md"
    plan = path.read_text()
    text = "| " + " | ".join(plan_cell(x) for x in (
        row["id"], row["date"], row["goal"], row["worker"], row["task"],
        row["outcome"] + (f"; reviewer {row['reviewer']}" if row.get("reviewer") else "")
        + (f"; evidence {row['evidence']}" if row.get("evidence") else ""), "", "state.py")) + " |"
    lines = plan.split("\n")
    for i, line in enumerate(lines):
        if line.startswith(f"| {row['id']} |"):
            lines[i] = text
            break
    else:
        last = max((i for i, l in enumerate(lines) if re.match(r"\| W\d+ \|", l)), default=None)
        if last is None:
            raise Refused("the plan has no Delegation log rows to append to")
        lines.insert(last + 1, text)
    path.write_text("\n".join(lines))


# ---------------------------------------------------------------- command line

# ---------------------------------------------------------------- branches

def steps(state):
    """The steps of the order of work, in order (spec 10.1, VVR-GOAL-012)."""
    waves = sorted(set(state["goals"].get("waves", {}).values()))
    l2a = [f"L2A-W{n}" for n in waves] or ["L2A"]
    return ["L0"] + l2a + ["L2A-RUNS", "L2B", "L3A", "L3A-RUNS", "L3B"]


def step_of(state, v):
    level = v["id"][:2]
    if level == "L0":
        return "L0"
    if ".B" in (v["parent"] or "") or v["id"].endswith(".B"):
        return f"{level}B"
    if v["kind"] == "run":
        return f"{level}A-RUNS"
    waves = state["goals"].get("waves", {})
    if level == "L2" and waves:
        return f"L2A-W{wave_of(v, waves)}"
    return f"{level}A"


def step_goals(state, step):
    return [v for v in nodes_of(state).values() if v["kind"] in ("leaf", "run") and step_of(state, v) == step]


def git_ok(cwd, *args):
    return subprocess.run(["git", "-C", str(cwd), *args], capture_output=True, text=True).returncode == 0


def worktree_of(root, b):
    return (root / b["worktree"]).resolve()


def branch_add(root, state, step, branch, worktree, existing=False, parent=None):
    order, chain = steps(state), state.setdefault("branches", {})
    if step not in order:
        raise Refused(f"no step {step}; the steps are {', '.join(order)}")
    nxt = next((s for s in order if s not in chain), None)
    if step != nxt:
        raise Refused(f"the next step to branch is {nxt}, not {step}: branches follow the order of work")
    i = order.index(step)
    if i == 0:
        if not parent:
            raise Refused("the first step needs --parent (the branch it starts from)")
        parent_branch, parent_step = parent, None
    else:
        parent_step = order[i - 1]
        parent_branch = chain[parent_step]["branch"]
        left = [v["id"] for v in step_goals(state, parent_step) if v["state"] not in ("COMPLETE", "OUT")]
        if left:
            raise Refused(f"{parent_step} is not complete ({len(left)} goals left, e.g. {', '.join(left[:3])}); "
                          "the next step's branch starts from its finished tip")
    if git(root, "rev-parse", "--verify", "--quiet", parent_branch) is None:
        raise Refused(f"parent branch {parent_branch} does not exist")
    path = (root / worktree).resolve()
    if existing:
        if git(path, "branch", "--show-current") != branch:
            raise Refused(f"{worktree} is not a worktree on {branch}")
        if not git_ok(root, "merge-base", "--is-ancestor", parent_branch, branch) and \
                any(l.startswith("+") for l in (git(root, "cherry", branch, parent_branch) or "").splitlines()):
            raise Refused(f"{branch} does not contain {parent_branch}")
        base = git(root, "merge-base", parent_branch, branch)
    else:
        if git(root, "rev-parse", "--verify", "--quiet", f"refs/heads/{branch}") is not None:
            raise Refused(f"branch {branch} exists already; use --existing")
        if path.exists():
            raise Refused(f"{worktree} exists already")
        base = git(root, "rev-parse", parent_branch)
        run = subprocess.run(["git", "-C", str(root), "worktree", "add", "-b", branch, str(path), base],
                             capture_output=True, text=True)
        if run.returncode:
            raise Refused(f"git worktree add failed: {run.stderr.strip()}")
    chain[step] = {"branch": branch, "parent_step": parent_step, "parent_branch": parent_branch, "base": base,
                   "worktree": worktree, "created": date.today().isoformat()}
    return f"{step}: {branch} from {parent_branch} at {base[:7]}, worktree {worktree}"


def on_step_branch(root, state, v):
    """Refuse work on a goal whose step has a branch, unless its worktree is on that branch."""
    b = state.get("branches", {}).get(step_of(state, v))
    if not b:
        if state.get("branches"):
            raise Refused(f"{v['id']} belongs to step {step_of(state, v)}, which has no branch yet "
                          "(`state.py branch add`)")
        return None
    if git(worktree_of(root, b), "branch", "--show-current") != b["branch"]:
        raise Refused(f"{v['id']}: the worktree {b['worktree']} is not on {b['branch']}")
    return b


def branch_list(root, state):
    chain, lines = state.get("branches", {}), []
    for st in steps(state):
        goals = step_goals(state, st)
        done_n = sum(v["state"] in ("COMPLETE", "OUT") for v in goals)
        b = chain.get(st)
        where = f"{b['branch']}  ({b['worktree']}, from {b['parent_branch']} at {b['base'][:7]})" if b else "-"
        lines.append(f"{st:<9} {done_n:>3}/{len(goals):<3} {where}")
    return lines


def branch_problems(root, state):
    out = []
    for st, b in state.get("branches", {}).items():
        if git(root, "rev-parse", "--verify", "--quiet", f"refs/heads/{b['branch']}") is None:
            out.append(f"step {st}: branch {b['branch']} is missing")
            continue
        if git(worktree_of(root, b), "branch", "--show-current") != b["branch"]:
            out.append(f"step {st}: worktree {b['worktree']} is not on {b['branch']}")
        ahead = [l for l in (git(root, "cherry", b["branch"], b["parent_branch"]) or "").splitlines() if l.startswith("+")]
        if ahead:
            out.append(f"step {st}: {b['parent_branch']} has {len(ahead)} commit(s) not in {b['branch']} "
                       "(the owner carries them across)")
    return out


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    sub = ap.add_subparsers(dest="area", required=True)
    g = sub.add_parser("goals").add_subparsers(dest="cmd", required=True)
    b = g.add_parser("build"); b.add_argument("--spec", default=SPEC_DEFAULT)
    s = g.add_parser("show"); s.add_argument("id")
    g.add_parser("summary")
    r = g.add_parser("ready"); r.add_argument("--limit", type=int, default=10)
    o = g.add_parser("order"); o.add_argument("--level", choices=("L0", "L2", "L3"))
    st = g.add_parser("start"); st.add_argument("id"); st.add_argument("--w", required=True)
    c = g.add_parser("complete"); c.add_argument("id"); c.add_argument("--run", required=True)
    c.add_argument("--w"); c.add_argument("--review"); c.add_argument("--control"); c.add_argument("--no-control")
    c.add_argument("--no-new-code", action="store_true")
    ro = g.add_parser("reopen"); ro.add_argument("id"); ro.add_argument("--reason", required=True)
    w = sub.add_parser("w").add_subparsers(dest="cmd", required=True)
    w.add_parser("import")
    wa = w.add_parser("add"); wa.add_argument("--goal", required=True); wa.add_argument("--worker", required=True)
    wa.add_argument("--task", required=True)
    wd = w.add_parser("done"); wd.add_argument("id"); wd.add_argument("--outcome", required=True)
    wd.add_argument("--reviewer", default=""); wd.add_argument("--evidence", default="")
    se = sub.add_parser("set").add_subparsers(dest="cmd", required=True)
    sn = se.add_parser("next"); sn.add_argument("text")
    for name in ("waiting", "blocker"):
        p = se.add_parser(name); p.add_argument("op", choices=("add", "remove")); p.add_argument("text")
    br = sub.add_parser("branch").add_subparsers(dest="cmd", required=True)
    br.add_parser("list")
    ba = br.add_parser("add"); ba.add_argument("step"); ba.add_argument("--branch", required=True)
    ba.add_argument("--worktree", required=True); ba.add_argument("--existing", action="store_true")
    ba.add_argument("--parent")
    a = ap.parse_args(argv)
    root = a.root.resolve()
    state = load(root)
    changed, out = False, []
    try:
        if a.area == "goals":
            if a.cmd == "build":
                out, changed = [build(root, state, a.spec)], True
            elif a.cmd == "show":
                out = show(state, a.id)
            elif a.cmd == "summary":
                out = summary(state)
            elif a.cmd == "ready":
                out = ready(state, a.limit)
            elif a.cmd == "order":
                out = work_order(state, a.level)
            elif a.cmd == "start":
                start(state, a.id, a.w, root); out, changed = [f"{a.id} IN PROGRESS under {a.w}"], True
            elif a.cmd == "complete":
                complete(root, state, a.id, a.run, a.w, a.review, a.control, a.no_control, a.no_new_code)
                out, changed = [f"{a.id} COMPLETE"], True
            elif a.cmd == "reopen":
                reopen(state, a.id, a.reason); out, changed = [f"{a.id} reopened"], True
        elif a.area == "w":
            if a.cmd == "import":
                out, changed = [import_w(root, state)], True
            elif a.cmd == "add":
                out, changed = [add_w(root, state, a.goal, a.worker, a.task)], True
            elif a.cmd == "done":
                done_w(root, state, a.id, a.outcome, a.reviewer, a.evidence); out, changed = [f"{a.id} done"], True
        elif a.area == "branch":
            if a.cmd == "list":
                out = branch_list(root, state)
            else:
                out, changed = [branch_add(root, state, a.step, a.branch, a.worktree, a.existing, a.parent)], True
        elif a.area == "set":
            if a.cmd == "next":
                state["next"] = a.text
            else:
                key = "waiting_on_you" if a.cmd == "waiting" else "blockers"
                if a.op == "add":
                    state[key].append(a.text)
                elif a.text in state[key]:
                    state[key].remove(a.text)
                else:
                    raise Refused(f"not in {key}: {a.text}")
            out, changed = ["saved"], True
    except (Refused, ValueError) as err:
        print(f"REFUSED: {err}", file=sys.stderr)
        return 1
    if changed:
        save(root, state)
    print("\n".join(out))
    return 0


if __name__ == "__main__":
    sys.exit(main())
