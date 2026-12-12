#!/usr/bin/env python3
"""Generate contracts.html: the 36 CAM contracts as a dependency map that tells the
verification story step by step.

Facts come from sources, never typed in:
  - contracts, titles, owners, status, prerequisites: docs/camera-platform/contracts/
    contract-inventory.json at the product commit (default 21b147a), read with `git show`
  - test cases, pilot priority, readiness gate: test-traceability.json (same commit)
  - status written in each functional/CAM-xx-*.md (same commit), shown when it differs
  - coverage today and findings: the audit report on branch vvr/nex-vv-audit-001
    (section 5.2 and section 7.1)
  - which contract verification is on: test_plan.md "Contract order"
Only the story captions are written here; each names its source.

Usage: contracts_view.py [--product-ref REF] [--audit-ref REF] [--root DIR]
"""
import argparse
import html
import json
import re
import subprocess
from collections import Counter, defaultdict
from datetime import datetime, timezone
from pathlib import Path

CONTRACTS = "docs/camera-platform/contracts/"
AUDIT = "reports/vvr/tasks/NEX-VV-AUDIT-001.md"


def git(*args, cwd):
    return subprocess.check_output(["git", *args], cwd=cwd, text=True)


def show(ref, path, cwd):
    return git("show", f"{ref}:{path}", cwd=cwd)


def section(text, heading):
    level = len(heading) - len(heading.lstrip("#"))
    out, on = [], False
    for line in text.split("\n"):
        if line.rstrip() == heading:
            on = True
            continue
        if on and re.match(r"#{1,%d} " % level, line):
            break
        if on:
            out.append(line)
    if not on:
        raise SystemExit(f"section not found: {heading}")
    return "\n".join(out)


def table(body):
    lines = [l for l in body.split("\n") if l.startswith("|")]
    head = [c.strip() for c in lines[0].strip("|").split("|")]
    return [dict(zip(head, [c.strip() for c in l.strip("|").split("|")])) for l in lines[2:]]


def cam_numbers(text):
    """CAM ids named in a cell like 'CAM-01, 02, 03' or 'CAM-09 functional requirements (...); CAM-31'."""
    text = re.sub(r"\([^)]*\)", "", text)
    out = []
    for m in re.finditer(r"CAM-(\d{2})((?:\s*,\s*\d{2}\b)*)", text):
        out.append("CAM-" + m.group(1))
        out += ["CAM-" + n for n in re.findall(r"\d{2}", m.group(2))]
    return out


# Pages are written to the local, git-ignored page folder (verification_workspace/verification_htmls).
DEFAULT_OUT = Path(__file__).resolve().parents[1] / "verification_htmls"


def strip_tags(s):
    return html.unescape(re.sub(r"<[^>]+>", "", s)).strip()


def charter_section(page, sid):
    m = re.search(r'<section id="%s">(.*?)</section>' % sid, page, re.S)
    if not m:
        raise SystemExit(f"charter section not found: {sid}")
    return m.group(1)


def html_rows(fragment):
    rows = []
    for tr in re.findall(r"<tr>(.*?)</tr>", fragment, re.S):
        cells = [strip_tags(c) for c in re.findall(r"<td>(.*?)</td>", tr, re.S)]
        if cells:
            rows.append(cells)
    return rows


def task_ids(text):
    """'NEX-VV-API-001 / MUTATION-001 / FUZZ-001' -> full IDs, carrying the prefix forward."""
    out, prefix = [], "NEX-VV-"
    for pre, name in re.findall(r"(NEX-(?:VV|SEC|VVR)-)?([A-Z]+-001)", text):
        prefix = pre or prefix
        out.append(prefix + name)
    return out


# Which roadmap tasks deliver each charter capability (section 07 row -> section 11 tasks).
# Written here because the charter does not state it; shown on the page as a proposed mapping.
CAPABILITY_TASKS = {
    "Functional / end-to-end": ["NEX-VV-FRAMEWORK-001"],
    "API and protocol contracts": ["NEX-VV-API-001"],
    "Security assurance": ["NEX-SEC-AUDIT-001", "NEX-SEC-STANDARD-001", "NEX-SEC-CI-001"],
    "Network impairment": ["NEX-VV-NET-001"],
    "Media quality": ["NEX-VV-MEDIA-001"],
    "Performance / scale": ["NEX-VV-LOAD-001"],
    "Soak / reliability": ["NEX-VV-SOAK-001"],
    "Fault injection": ["NEX-VV-FAULT-001"],
    "Fuzz / property / mutation": ["NEX-VV-FUZZ-001", "NEX-VV-MUTATION-001"],
    "Compatibility": ["NEX-VV-COMPAT-001"],
    "Hardware-in-the-loop": ["NEX-VV-HIL-001"],
    "Upgrade / disaster recovery": ["NEX-VV-DR-001"],
    "Observability": [],
}

# Where the first handoff stands on the charter's specification-first flow (section 05).
# Written here from the plan and status files; each entry names its evidence.
FLOW_STATE = {
    "Discover": ("done", "audit NEX-VV-AUDIT-001 sections 1 to 6 (S16 A1 to A4)"),
    "Specify": ("done", "draft NEX-VVR-SPEC-001 v0.1 (S16 A6)"),
    "Review": ("partly", "one independent review held (W45) and its fixes made; the architecture, security and verification specialist reviews of spec section 11 are not held yet"),
    "Baseline": ("next", "waiting for the product owner to approve a spec version and SHA"),
    "Implement": ("todo", "not started: charter says build only after approval"),
    "Qualify": ("todo", "not started"),
    "Publish": ("todo", "per stage; the first handoff's drafts are already published on the audit branch"),
}


def charter_data(charter_path, audit, audit_ref, repo):
    page = Path(charter_path).read_text()
    flow = []
    for li in re.findall(r"<li>(.*?)</li>", charter_section(page, "spec"), re.S):
        m = re.match(r"<strong>([^<:]+):?</strong>:?\s*(.*)", li, re.S)
        if m:
            name = m.group(1).strip().rstrip(":")
            state, why = FLOW_STATE.get(name, ("todo", ""))
            flow.append({"name": name, "text": strip_tags(m.group(2)), "state": state, "why": why})
    if [f["name"] for f in flow] != list(FLOW_STATE):
        raise SystemExit(f"charter flow steps changed: {[f['name'] for f in flow]}")

    caps = [{"name": r[0], "text": r[1]} for r in html_rows(charter_section(page, "coverage"))]
    if [c["name"] for c in caps] != list(CAPABILITY_TASKS):
        raise SystemExit(f"charter capabilities changed: {[c['name'] for c in caps]}")
    gates_html = charter_section(page, "gates")
    gates = [{"name": r[0], "text": r[1]} for r in html_rows(gates_html)]
    labels = re.search(r"(GO requires.*?)(?:</p>|$)", gates_html, re.S)
    roadmap = [{"stage": r[0], "deliverable": r[1], "effort": r[2], "ids": task_ids(r[0])}
               for r in html_rows(charter_section(page, "roadmap"))]
    first = charter_section(page, "first")
    dod = [strip_tags(li) for li in re.findall(r"<li>(.*?)</li>", first.split("Definition of done", 1)[1], re.S)]

    # existing work per task, from the audit's cross-reference
    done_rows = []
    for row in table(section(audit, "### 4.1 By charter roadmap stage")):
        done_rows.append({"ids": task_ids(row["Charter stage"]), "stage": row["Charter stage"],
                          "done": row["Already done (where)"], "fit": row["Fit"],
                          "missing": row["What is missing for the charter"], "reuse": row["Reuse decision (proposed)"]})
    arch_rows = []
    for row in table(section(audit, "### 4.3 Earlier assignment TEST-ARCH-001 (branches `test/arch-001-*`)")):
        ids = task_ids(row["Feeds"])
        if "This audit" in row["Feeds"]:
            ids.append("NEX-VV-AUDIT-001")
        if re.search(r"\bspec\b|test matrix", row["Feeds"], re.I):
            ids.append("NEX-VVR-SPEC-001")
        arch_rows.append({"ids": sorted(set(ids)), "branch": row["Branch (head)"], "doc": row["Document under `docs/testing/`"],
                          "feeds": row["Feeds"], "reuse": row["Reuse"]})

    # which first-handoff files are published on the remote audit branch
    remote = "origin/" + audit_ref
    published = {}
    for name, path in (("NEX-VV-AUDIT-001", AUDIT), ("NEX-VVR-SPEC-001", "docs/vvr/NEX-VVR-SPEC-001.md")):
        ok = subprocess.run(["git", "cat-file", "-e", f"{remote}:{path}"], cwd=repo, capture_output=True).returncode == 0
        published[name] = ok
    remote_sha = subprocess.run(["git", "rev-parse", "--short", remote], cwd=repo, capture_output=True, text=True).stdout.strip()

    stage_state = {}
    for st in roadmap:
        ids = st["ids"]
        if any(published.get(i) for i in ids):
            stage_state[st["stage"]] = ("draft", "draft published on " + remote + (f" ({remote_sha})" if remote_sha else ""))
        else:
            stage_state[st["stage"]] = ("todo", "not started")
    for st in roadmap:
        st["state"], st["stateWhy"] = stage_state[st["stage"]]
        st["existing"] = [r for r in done_rows if set(r["ids"]) & set(st["ids"])]
        st["arch"] = [r for r in arch_rows if set(r["ids"]) & set(st["ids"])]
        if st["state"] == "draft" and "NEX-SEC-AUDIT-001" in st["ids"]:
            st["stateWhy"] += "; NEX-SEC-AUDIT-001 not started (candidates handed over in audit section 7.2)"
    fit = {i: r["fit"] for r in done_rows for i in r["ids"]}
    for c in caps:
        c["tasks"] = CAPABILITY_TASKS[c["name"]]
        vals = sorted({fit[i] for i in c["tasks"] if i in fit})
        named = [v for v in vals if v.strip() not in ("—", "-", "")]
        c["fit"] = "; ".join(named) if named else ("none" if vals else "no dedicated stage in the roadmap")

    rec = section(audit, "## 7a. Recommendation").strip().split("\n")[0]
    spec = show(audit_ref, SPEC, repo)
    url = git("remote", "get-url", "origin", cwd=repo).strip()
    m = re.search(r"github\.com[:/](.+?)(?:\.git)?$", url)
    base = f"https://github.com/{m.group(1)}/blob/{audit_ref}/" if m else ""
    return {"discover": doc_groups(audit, DISCOVER), "specify": doc_groups(spec, SPECIFY),
            "auditUrl": base + AUDIT if base else "", "specUrl": base + SPEC if base else "",
            "flow": flow, "caps": caps, "gates": gates, "labels": strip_tags(labels.group(1)) if labels else "",
            "roadmap": roadmap, "dod": dod, "recommendation": rec, "published": published,
            "remote": remote, "remoteSha": remote_sha,
            "charterSha256": __import__("hashlib").sha256(Path(charter_path).read_bytes()).hexdigest()[:12]}


SPEC = "docs/vvr/NEX-VVR-SPEC-001.md"

# Plain-language headings for the Discover and Specify panels. The headings and one-line
# explanations are written here; the content under each is the document section itself.
DISCOVER = [
    ("Starting point: which product version we checked",
     "We checked the product exactly as it is on GitHub's main branch, and what changed since our earlier tests.",
     ["## 1. Baseline"]),
    ("How the product team organises engineering work",
     "The rules and AI agents the product team already uses. Our work has to fit into them, not compete with them.",
     ["## 2. Governance and agent framework (A1)"]),
    ("What testing already exists",
     "Which tests exist, which ones GitHub runs automatically on every change, and which kinds of testing are missing entirely.",
     ["## 3. Existing verification capability on `main` (A2)"]),
    ("Do the tests match what the product promises?",
     "The product's own tracking sheet says nothing was ever run. Here is how much of each of the 36 contracts is really tested.",
     ["### 5.1 The product's own traceability is stale", "### 5.2 Coverage by contract (summary)"]),
    ("Weak tests, and where our earlier work already helps",
     "Tests that look like they check something but check too little, and which of them our verification modules already cover better.",
     ["### 5.3 Weak assertions, and where existing VVR work already closes them"]),
    ("Would anyone notice if the security code broke?",
     "We imagined small bugs in each security decision and asked which test would catch them. \"Killed in CI\" means GitHub's automatic checks would catch it; \"only outside CI\" means only tests that GitHub never runs would; \"likely survives\" means nothing would. No bug was actually planted: this is from reading the code.",
     ["## 6. Critical security paths and test quality (A4)"]),
    ("What we found",
     "Ten problems with how the product is tested, each with a priority (P2 = meaningful test gap, P3 = minor). None says the product is broken today; they say where a breakage could go unnoticed.",
     ["### 7.1 Verification findings (NEX-VV-FIND)", "## 7a. Recommendation"]),
    ("Work already done that we will reuse",
     "Everything built earlier (our verification branch and the six TEST-ARCH-001 documents), and the stage where each piece will be picked up instead of redone.",
     ["### 4.1 By charter roadmap stage", "### 4.3 Earlier assignment TEST-ARCH-001 (branches `test/arch-001-*`)"]),
]
SPECIFY = [
    ("The problem, and what is in and out",
     "Why a proper testing system is needed, what this plan covers now, and what it deliberately leaves out.",
     ["## 1. Problem, scope and exclusions"]),
    ("What we reuse instead of rebuilding",
     "Existing tests and tools, and what happens to each of them.",
     ["## 2. Existing capability and reuse decisions"]),
    ("Rules every test run must follow",
     "So that every result can be trusted: tied to an exact code version, honest about skips, with evidence kept and secrets removed.",
     ["### 3.1 Environment and evidence"]),
    ("Rules that keep AI-written tests honest",
     "AI can write code and tests that agree with each other and are both wrong. These rules stop that.",
     ["### 3.2 Independence and AI-generated code assurance"]),
    ("Security promises we will test",
     "The things that must never happen, such as one subscriber seeing another's camera.",
     ["### 3.3 Security invariants under test"]),
    ("What we test first",
     "Stage 1 reruns what we already built on today's product; Stage 2 closes the security test gaps the audit found.",
     ["### 5.1 Stage 1 — scenarios carried over", "### 5.2 Stage 2 — critical security assurance (new)"]),
    ("How we know a stage is done",
     "The finish line for each stage, how measurements are reported, and which runs do not count.",
     ["## 6. Acceptance thresholds, sampling and invalid runs"]),
    ("Where it runs and how it stays safe",
     "Which machine, what limits, and how data and secrets are handled.",
     ["## 7. Environment, privileges, resources and cleanup", "## 8. Failure handling, privacy, retention and rollback"]),
    ("Who does what",
     "The AI helpers and the product team roles they stand in for.",
     ["## 9. Specialist roles (NEAF)"]),
    ("Build order",
     "The stages in order, what each builds on, and the charter's effort estimates.",
     ["## 10. Staged implementation"]),
    ("Decisions needed from you",
     "Nothing is built until these are answered and the spec is approved.",
     ["## 11. Specialist reviews and open decisions"]),
]


def doc_groups(text, groups):
    return [{"title": t, "plain": p, "md": "\n\n".join(h.lstrip("# ") and f"#### {h.lstrip('# ')}\n" + section(text, h).strip()
                                                    for h in hs)} for t, p, hs in groups]


def build(product_ref, audit_ref, root, charter_path=None):
    repo = root.parent
    inv = json.loads(show(product_ref, CONTRACTS + "contract-inventory.json", repo))
    tt = json.loads(show(product_ref, CONTRACTS + "test-traceability.json", repo))
    reqs = json.loads(show(product_ref, CONTRACTS + "requirements.json", repo))
    product_sha = git("rev-parse", product_ref, cwd=repo).strip()
    audit_sha = git("rev-parse", audit_ref, cwd=repo).strip()

    # status written in each functional contract document
    doc_status = {}
    for path in git("ls-tree", "--name-only", product_ref, CONTRACTS + "functional/", cwd=repo).split():
        m = re.search(r"(CAM-\d{2})-", path)
        if not m:
            continue
        s = re.search(r"\*\*Status:\*\*\s*([A-Z_]+)", show(product_ref, path, repo))
        if s:
            doc_status[m.group(1)] = s.group(1)

    deps = {c["contract_id"]: c["dependencies"] for c in inv}
    level = {}

    def lvl(c):
        if c not in level:
            level[c] = 0 if not deps[c] else 1 + max(lvl(d) for d in deps[c])
        return level[c]

    for c in deps:
        lvl(c)

    def downstream(c):
        seen, todo = set(), [c]
        while todo:
            x = todo.pop()
            for y, ds in deps.items():
                if x in ds and y not in seen:
                    seen.add(y)
                    todo.append(y)
        return seen

    tcs = defaultdict(list)
    for t in tt:
        tcs[t["test_case_id"][:6]].append(t)
    nreq = Counter(r["contract_id"] for r in reqs)

    audit = show(audit_ref, AUDIT, repo)
    coverage = {}
    for row in table(section(audit, "### 5.2 Coverage by contract (summary)")):
        key = {"Covered for the lab scope": "covered", "Partly covered": "partly", "None": "none"}[row["Coverage"]]
        for c in cam_numbers(row["Contracts"]):
            coverage[c] = key
    findings = defaultdict(list)
    for row in table(section(audit, "### 7.1 Verification findings (NEX-VV-FIND)")):
        for c in set(re.findall(r"CAM-\d{2}", row["Affects"])):
            findings[c].append({"id": row["ID"], "sev": row["Severity"],
                                "text": re.sub(r"[`*]", "", row["Finding (expected vs observed)"])})

    plan = (root / "test_plan.md").read_text()
    focus = {}
    for row in table(section(plan, "### Contract order (applies from S8; S5 to S7 give partial coverage only)")):
        m = re.search(r"CAM-\d{2}", row["Contract"])
        if m:
            focus[m.group(0)] = row["State"]

    contracts = []
    for c in inv:
        cid = c["contract_id"]
        cases = tcs[cid]
        contracts.append({
            "id": cid, "title": c["title"], "owner": c["owner"], "status": c["status"],
            "docStatus": doc_status.get(cid, ""), "deps": deps[cid], "level": level[cid],
            "dependents": sorted(y for y, ds in deps.items() if cid in ds),
            "reach": len(downstream(cid)), "reqs": nreq[cid],
            "cases": [{"id": t["test_case_id"], "pilot": t["pilot_priority"], "gate": t["readiness_gate"],
                       "status": t["status"]} for t in cases],
            "pilotBlocking": sum(t["pilot_priority"] == "PILOT_BLOCKING" for t in cases),
            "gate": cases[0]["readiness_gate"] if cases else "",
            "coverage": coverage.get(cid, "unknown"), "findings": findings.get(cid, []),
            "focus": focus.get(cid, ""), "evidence": c.get("evidence", ""),
        })
    missing = [c["id"] for c in contracts if c["coverage"] == "unknown"]
    if missing:
        raise SystemExit(f"audit section 5.2 does not classify: {missing}")
    return {
        "contracts": contracts,
        # The charter copy was dropped from the pages on 2026-12-08 (owner's decision); without it
        # the Charter roadmap tab is left out. Put charter.html back beside the page to restore it.
        "charter": (charter_data(charter_path, audit, audit_ref, repo)
                    if charter_path and Path(charter_path).is_file() else None),
        "productRef": product_ref, "productSha": product_sha,
        "auditRef": audit_ref, "auditSha": audit_sha,
        "generated": datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M UTC"),
        "totals": {"contracts": len(contracts), "requirements": len(reqs), "cases": len(tt),
                   "pilotBlocking": sum(t["pilot_priority"] == "PILOT_BLOCKING" for t in tt),
                   "executed": sum(t["status"] != "NOT RUN" for t in tt)},
    }


PAGE = r"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>NexSutra — the 36 contracts, the charter roadmap and the verification story</title>
<style>
  :root { --bg:#0f1420; --panel:#171e2e; --card:#1d2638; --line:#33425e; --text:#e6ebf5; --mute:#93a0b8;
          --accent:#5aa9ff; --good:#4cc38a; --part:#ffbe55; --none:#5b6880; --bad:#ff6b6b; --star:#ffd166; --focus:#c792ff; }
  @media (prefers-color-scheme: light) {
    :root { --bg:#f4f6fa; --panel:#fff; --card:#f0f3f9; --line:#c2cbdc; --text:#1a2233; --mute:#566178;
            --accent:#1f6fd1; --good:#1a8f5c; --part:#b97a00; --none:#9aa6bb; --bad:#c93434; --star:#a87500; --focus:#7a4fd0; }
  }
  * { box-sizing:border-box; }
  body { margin:0; background:var(--bg); color:var(--text); font:13px/1.4 system-ui,-apple-system,Segoe UI,sans-serif; }
  header { display:flex; flex-wrap:wrap; gap:8px 18px; align-items:center; padding:10px 16px; border-bottom:1px solid var(--line); }
  h1 { font-size:16px; margin:0; font-weight:650; }
  .sub { color:var(--mute); }
  .spacer { flex:1; }
  .seg { display:inline-flex; border:1px solid var(--line); border-radius:8px; overflow:hidden; }
  .seg button { background:var(--panel); color:var(--text); border:0; padding:5px 10px; cursor:pointer; font:inherit; }
  .seg button + button { border-left:1px solid var(--line); }
  .seg button.on { background:var(--accent); color:#fff; }
  #story { display:grid; grid-template-columns:auto 1fr auto; gap:14px; align-items:center; padding:10px 16px;
           background:var(--panel); border-bottom:1px solid var(--line); }
  #story .num { font-size:28px; font-weight:700; color:var(--accent); min-width:56px; text-align:center; }
  #story h2 { margin:0 0 3px; font-size:15px; }
  #story p { margin:0; color:var(--mute); max-width:1100px; }
  #story .src { font-size:11px; margin-top:4px; }
  .nav button { background:var(--card); color:var(--text); border:1px solid var(--line); border-radius:7px; padding:6px 12px;
                cursor:pointer; font:inherit; }
  .nav button:disabled { opacity:.35; cursor:default; }
  .dots { display:flex; gap:5px; justify-content:center; margin-top:6px; }
  .dots i { width:7px; height:7px; border-radius:50%; background:var(--line); cursor:pointer; }
  .dots i.on { background:var(--accent); }
  .legend { display:flex; gap:14px; padding:6px 16px; color:var(--mute); border-bottom:1px solid var(--line); flex-wrap:wrap; min-height:30px; }
  .legend span::before { content:""; display:inline-block; width:10px; height:10px; border-radius:3px; margin-right:5px;
                         vertical-align:-1px; background:var(--k); }
  #wrap { overflow-x:auto; }
  #stage { position:relative; padding:12px 16px 10px; min-width:1500px; }
  #grid { position:relative; z-index:2; display:grid; grid-template-columns:repeat(10, minmax(118px,1fr)); gap:0 30px; align-items:start; }
  .col h3 { margin:0 0 6px; font-size:10.5px; letter-spacing:.07em; text-transform:uppercase; color:var(--mute); font-weight:600; }
  .col { display:flex; flex-direction:column; gap:9px; }
  svg#lines { position:absolute; left:0; top:0; z-index:1; pointer-events:none; overflow:visible; }
  svg#lines path { fill:none; stroke:var(--line); stroke-width:1.2; opacity:.55; transition:opacity .15s, stroke .15s; }
  svg#lines path.hot { stroke:var(--accent); stroke-width:2; opacity:1; }
  svg#lines path.dim { opacity:.07; }
  .card { position:relative; background:var(--card); border:1px solid var(--line); border-left:5px solid var(--k, var(--line));
          border-radius:8px; padding:6px 8px 6px 7px; cursor:pointer; transition:opacity .2s, box-shadow .2s, transform .2s; }
  .card b { font-weight:700; font-size:12px; }
  .card small { display:block; color:var(--mute); font-size:11px; line-height:1.25; }
  .card .badges { display:flex; gap:4px; flex-wrap:wrap; margin-top:4px; }
  .card .badges span { font-size:10px; border:1px solid var(--line); border-radius:4px; padding:0 4px; color:var(--mute); }
  .card .badges .pb { color:var(--bad); border-color:var(--bad); }
  .card .badges .fd { color:var(--part); border-color:var(--part); }
  .card .badges .fo { color:var(--focus); border-color:var(--focus); font-weight:650; }
  .card.key::after { content:"★"; position:absolute; right:6px; top:3px; color:var(--star); font-size:13px; }
  .card.dim { opacity:.16; }
  .card.hi { box-shadow:0 0 0 2px var(--accent); transform:translateY(-1px); }
  .card.sel { box-shadow:0 0 0 3px var(--focus); }
  #info { margin:4px 16px 12px; padding:10px 12px; background:var(--panel); border:1px solid var(--line); border-radius:8px; min-height:74px; }
  #info .m { color:var(--mute); }
  #info table { border-collapse:collapse; margin-top:6px; }
  #info td { padding:1px 10px 1px 0; vertical-align:top; }
  footer { padding:0 16px 16px; color:var(--mute); font-size:11.5px; }
  code { font-size:11.5px; }
  #pCharter { padding:12px 16px 4px; }
  #pCharter h2 { font-size:14px; margin:18px 0 8px; }
  #pCharter h2:first-child { margin-top:2px; }
  #pCharter .lead { color:var(--mute); margin:0 0 8px; max-width:1200px; }
  .flowrow { display:grid; grid-template-columns:repeat(7, 1fr); gap:0 22px; }
  .flowrow > div { background:var(--card); border:1px solid var(--line); border-top:4px solid var(--k); border-radius:8px; padding:7px 9px; position:relative; }
  .flowrow > div + div::before { content:"→"; position:absolute; left:-17px; top:40%; color:var(--mute); }
  .flowrow b { display:block; } .flowrow small { color:var(--mute); display:block; margin-top:3px; }
  .flowrow .st { font-size:10.5px; text-transform:uppercase; letter-spacing:.06em; color:var(--k); font-weight:650; }
  .flowrow .here { position:absolute; top:-22px; left:50%; transform:translateX(-50%); background:var(--focus); color:#fff;
                   border-radius:10px; padding:0 8px; font-size:10.5px; white-space:nowrap; }
  .stages { display:grid; grid-template-columns:repeat(3, minmax(300px,1fr)); gap:10px; }
  .stage { background:var(--card); border:1px solid var(--line); border-left:5px solid var(--k); border-radius:8px; padding:8px 10px; }
  .stage .hd { display:flex; gap:8px; align-items:baseline; } .stage .hd b { flex:1; }
  .stage .n { font-weight:700; color:var(--mute); }
  .stage .st { font-size:10.5px; text-transform:uppercase; letter-spacing:.06em; color:var(--k); font-weight:650; }
  .stage p { margin:4px 0; } .stage .m { color:var(--mute); font-size:12px; }
  .stage details { margin-top:4px; } .stage summary { cursor:pointer; color:var(--accent); font-size:12px; }
  .stage ul { margin:4px 0 2px 16px; padding:0; } .stage li { margin:2px 0; font-size:12px; }
  table.t { border-collapse:collapse; width:100%; } table.t th, table.t td { text-align:left; vertical-align:top; padding:5px 8px; border-bottom:1px solid var(--line); }
  table.t th { color:var(--mute); font-weight:600; font-size:11.5px; }
  .pill { display:inline-block; border:1px solid var(--k); color:var(--k); border-radius:5px; padding:0 6px; font-size:11px; }
  .banner { background:var(--panel); border:1px solid var(--line); border-left:5px solid var(--part); border-radius:8px; padding:8px 12px; margin:6px 0; }
  .flowrow > div.click { cursor:pointer; }
  .flowrow > div.click:hover, .flowrow > div.open { box-shadow:0 0 0 2px var(--accent); }
  .flowrow .cta { display:block; margin-top:6px; color:var(--accent); font-size:11.5px; font-weight:600; }
  #flowDetail { margin-top:12px; background:var(--panel); border:1px solid var(--line); border-radius:10px; padding:10px 14px; }
  #flowDetail .top { display:flex; gap:12px; align-items:baseline; flex-wrap:wrap; }
  #flowDetail .top h3 { margin:0; font-size:15px; flex:1; }
  #flowDetail a { color:var(--accent); text-decoration:none; font-weight:600; } #flowDetail a:hover { text-decoration:underline; }
  #flowDetail .intro { color:var(--mute); margin:4px 0 8px; max-width:1100px; }
  #flowDetail details { border-top:1px solid var(--line); padding:6px 0; }
  #flowDetail summary { cursor:pointer; font-weight:650; font-size:13.5px; }
  #flowDetail summary .pl { display:block; font-weight:400; color:var(--mute); font-size:12.5px; margin:2px 0 0 14px; }
  .doc { margin:8px 0 4px 14px; max-width:1300px; }
  .doc h4 { font-size:11px; letter-spacing:.06em; text-transform:uppercase; color:var(--mute); margin:12px 0 4px; }
  .doc p { margin:5px 0; } .doc ul, .doc ol { margin:4px 0 6px 18px; padding:0; } .doc li { margin:2px 0; }
  .doc table { border-collapse:collapse; margin:6px 0; font-size:12px; }
  .doc th, .doc td { border:1px solid var(--line); padding:4px 7px; text-align:left; vertical-align:top; }
  .doc th { background:var(--card); color:var(--mute); font-weight:600; }
  .dod li { margin:4px 0; } .dod .k { font-weight:650; color:var(--k); }
</style>
</head>
<body>
<header>
  <h1>The 36 NexSutra contracts — what we are verifying, and in what order</h1>
  <span class="sub" id="totals"></span>
  <div class="seg" id="tabs"><button data-t="pContracts">Contracts</button><button data-t="pCharter">Charter roadmap</button></div>
  <span class="spacer"></span>
  <span class="sub cmodes">Colour by</span>
  <div class="seg cmodes" id="modes">
    <button data-m="status">Built</button><button data-m="coverage">Tested</button>
    <button data-m="pilot">Pilot-blocking</button><button data-m="plain">Plain</button>
  </div>
</header>
<div id="pContracts">
<section id="story">
  <div class="num" id="snum"></div>
  <div><h2 id="stitle"></h2><p id="stext"></p><p class="src sub" id="ssrc"></p><div class="dots" id="dots"></div></div>
  <div class="nav"><button id="prev">◀ Back</button> <button id="next">Next ▶</button></div>
</section>
<div class="legend" id="legend"></div>
<div id="wrap"><div id="stage"><svg id="lines"></svg><div id="grid"></div></div></div>
<div id="info"><span class="m">Click a contract for its details; hover to trace what it needs and what needs it. Arrows point from a prerequisite to the contract that needs it.</span></div>
</div>
<div id="pCharter" hidden></div>
<footer id="foot"></footer>
<script>
const D = __DATA__;
const C = Object.fromEntries(D.contracts.map(c => [c.id, c]));
const STATUS = {IMPLEMENTED_PARTIALLY_VERIFIED:["Built, partly verified","var(--good)"], PROTOTYPE_ONLY:["Prototype only","var(--part)"],
                NOT_IMPLEMENTED:["Not built","var(--none)"], CONTRACT_ONLY:["Contract only","var(--line)"]};
const COVER = {covered:["Covered (lab)","var(--good)"], partly:["Partly covered","var(--part)"], none:["No tests","var(--none)"]};
const COLS = ["Builds on nothing","Level 1","Level 2","Level 3","Level 4","Level 5","Level 6","Level 7","Level 8","Level 9"];
const up = id => { const s = new Set(), t = [...C[id].deps]; while (t.length) { const x = t.pop(); if (!s.has(x)) { s.add(x); t.push(...C[x].deps); } } return s; };
const down = id => { const s = new Set(), t = [...C[id].dependents]; while (t.length) { const x = t.pop(); if (!s.has(x)) { s.add(x); t.push(...C[x].dependents); } } return s; };
const keystones = new Set(D.contracts.filter(c => c.reach >= 12).map(c => c.id));
const focusIds = D.contracts.filter(c => c.focus).map(c => c.id);
const active = D.contracts.filter(c => /active/i.test(c.focus)).map(c => c.id);
const nextIds = D.contracts.filter(c => /proposed/i.test(c.focus)).map(c => c.id);
const pbIds = D.contracts.filter(c => c.pilotBlocking > 0).map(c => c.id);
const n = (pred) => D.contracts.filter(pred).length;

const STORY = [
 { t:"The promise: 36 contracts", m:"plain", hi:null,
   x:`The product is described by ${D.totals.contracts} contracts with ${D.totals.requirements} requirements and ${D.totals.cases} test cases. Each column is a level: a contract sits to the right of everything it needs. The ten on the left build on nothing; white-label packaging (CAM-34) sits nine levels deep.`,
   s:"contract-inventory.json (dependencies), requirements.json, test-traceability.json" },
 { t:"What must work before a pilot", m:"pilot", hi:pbIds,
   x:`${D.totals.pilotBlocking} of the ${D.totals.cases} test cases are pilot-blocking. They sit in ${pbIds.length} contracts, highlighted. The rest are needed only for commercial release, are optional, or are future features.`,
   s:"test-traceability.json, pilot_priority" },
 { t:"What is built so far", m:"status", hi:null,
   x:`${n(c=>c.status==="IMPLEMENTED_PARTIALLY_VERIFIED")} contracts are built and partly verified, ${n(c=>c.status==="PROTOTYPE_ONLY")} are prototypes, ${n(c=>c.status==="NOT_IMPLEMENTED")} are not built and ${n(c=>c.status==="CONTRACT_ONLY")} exist only as contracts. These statuses come from the product's own inventory, last updated in October; the audit found some out of date (for example CAM-15, where the contract document itself says partly built).`,
   s:"contract-inventory.json; functional/CAM-xx-*.md; audit finding NEX-VV-FIND-006" },
 { t:"The keystones", m:"plain", hi:[...keystones],
   x:`Starred contracts carry the rest: each has at least 12 contracts that depend on it, directly or through others. Persistence (CAM-24) and ODM integration (CAM-07) carry 22 each. A weakness here spreads furthest, so these get verified early and carefully.`,
   s:"computed from the dependency graph (transitive dependents)" },
 { t:"What is tested today", m:"coverage", hi:null,
   x:`${n(c=>c.coverage==="covered")} contracts are covered for the lab scope, ${n(c=>c.coverage==="partly")} partly and ${n(c=>c.coverage==="none")} have no tests. No contract has hardware, WAN or production evidence. ${D.totals.executed} of the ${D.totals.cases} contract test cases are recorded as executed in the product's traceability file.`,
   s:"audit NEX-VV-AUDIT-001 section 5.2; test-traceability.json" },
 { t:"Where verification is now: CAM-16 ownership and authorization", m:"coverage",
   hi:() => [...active, ...active.flatMap(a => [...up(a)])],
   x:`Verification started where security matters most and the code exists: who may see and control which camera (CAM-16, active). It rests on subscriber identity (CAM-15), tenants (CAM-19), the device registry (CAM-22), security (CAM-26) and the API (CAM-29), and through them on device identity (CAM-01), ODM integration (CAM-07) and persistence (CAM-24): all highlighted. Six verification modules and 76 checks cover it at the old product version; the audit found its production path is not exercised by CI (badges show findings).`,
   s:"test_plan.md \"Contract order\"; audit sections 4, 6 and 7.1" },
 { t:"What comes next, in the charter's order", m:"coverage",
   hi:() => [...active, ...nextIds, "CAM-26", "CAM-32"],
   x:`Stage 1 reruns the CAM-16 work on today's product. Stage 2 closes the security test gaps on CAM-15, CAM-16, CAM-09 and CAM-26 and makes traceability checkable (CAM-32). CAM-15 and CAM-09 are the next contracts proposed. Later stages reach network (CAM-10), media quality (CAM-08, CAM-11), reliability (CAM-28) and hardware (CAM-01, CAM-06, CAM-07), each after its own approval.`,
   s:"draft NEX-VVR-SPEC-001 sections 5 and 10 (proposed, not approved); test_plan.md \"Contract order\"" },
];

let mode = "plain", step = 0, pinned = null, storyHi = null;
const grid = document.getElementById("grid");
COLS.forEach((name, i) => {
  const col = document.createElement("div"); col.className = "col";
  col.innerHTML = `<h3>${name}</h3>`;
  D.contracts.filter(c => c.level === i).sort((a, b) => b.reach - a.reach || a.id.localeCompare(b.id)).forEach(c => {
    const el = document.createElement("div"); el.className = "card" + (keystones.has(c.id) ? " key" : ""); el.id = c.id;
    const b = [];
    if (c.pilotBlocking) b.push(`<span class="pb" title="pilot-blocking test cases">${c.pilotBlocking} pilot</span>`);
    if (c.findings.length) b.push(`<span class="fd" title="audit findings">${c.findings.length} finding${c.findings.length>1?"s":""}</span>`);
    if (c.focus) b.push(`<span class="fo" title="verification focus">${/active/i.test(c.focus) ? "NOW" : "NEXT"}</span>`);
    el.innerHTML = `<b>${c.id}</b><small>${c.title}</small><div class="badges">${b.join("")}</div>`;
    el.onmouseenter = () => trace(c.id); el.onmouseleave = () => trace(pinned);
    el.onclick = () => { pinned = pinned === c.id ? null : c.id; info(pinned); trace(pinned); };
    col.appendChild(el);
  });
  grid.appendChild(col);
});

function edges() {
  const svg = document.getElementById("lines"), st = document.getElementById("stage").getBoundingClientRect();
  svg.setAttribute("width", st.width); svg.setAttribute("height", st.height);
  let out = "";
  D.contracts.forEach(c => c.deps.forEach(d => {
    const a = document.getElementById(d).getBoundingClientRect(), b = document.getElementById(c.id).getBoundingClientRect();
    const x1 = a.right - st.left, y1 = a.top + a.height / 2 - st.top, x2 = b.left - st.left, y2 = b.top + b.height / 2 - st.top;
    const dx = Math.max(24, (x2 - x1) / 2);
    out += `<path data-a="${d}" data-b="${c.id}" d="M${x1},${y1} C${x1+dx},${y1} ${x2-dx},${y2} ${x2},${y2}" marker-end="url(#ar)"/>`;
  }));
  svg.innerHTML = `<defs><marker id="ar" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="6" markerHeight="6" orient="auto"><path d="M0,0 L8,4 L0,8 z" fill="var(--mute)"/></marker></defs>` + out;
  trace(pinned);
}

function colour() {
  const leg = document.getElementById("legend");
  D.contracts.forEach(c => {
    let k = "var(--line)";
    if (mode === "status") k = STATUS[c.status][1];
    if (mode === "coverage") k = COVER[c.coverage][1];
    if (mode === "pilot") k = c.pilotBlocking ? "var(--bad)" : "var(--none)";
    document.getElementById(c.id).style.setProperty("--k", k);
  });
  const L = mode === "status" ? Object.values(STATUS) : mode === "coverage" ? Object.values(COVER)
          : mode === "pilot" ? [["Has pilot-blocking test cases","var(--bad)"],["None pilot-blocking","var(--none)"]] : [];
  leg.innerHTML = L.map(([t, k]) => `<span style="--k:${k}">${t}</span>`).join("") +
    `<span style="--k:var(--star)">★ keystone (12+ depend on it)</span><span style="--k:var(--focus)">NOW / NEXT verification focus</span>`;
  document.querySelectorAll("#modes button").forEach(b => b.classList.toggle("on", b.dataset.m === mode));
}

function trace(id) {
  const cards = document.querySelectorAll(".card"), paths = document.querySelectorAll("#lines path[data-a]");
  cards.forEach(el => el.classList.remove("hi", "dim", "sel"));
  paths.forEach(p => p.classList.remove("hot", "dim"));
  if (id) {
    const set = new Set([id, ...up(id), ...down(id)]);
    cards.forEach(el => { if (!set.has(el.id)) el.classList.add("dim"); });
    document.getElementById(id).classList.add("sel");
    paths.forEach(p => p.classList.add(set.has(p.dataset.a) && set.has(p.dataset.b) ? "hot" : "dim"));
  } else if (storyHi) {
    cards.forEach(el => el.classList.add(storyHi.has(el.id) ? "hi" : "dim"));
    paths.forEach(p => p.classList.add(storyHi.has(p.dataset.a) && storyHi.has(p.dataset.b) ? "hot" : "dim"));
  }
}

function info(id) {
  const box = document.getElementById("info");
  if (!id) { box.innerHTML = `<span class="m">Click a contract for its details; hover to trace what it needs and what needs it.</span>`; return; }
  const c = C[id], st = STATUS[c.status][0];
  const doc = c.docStatus && c.docStatus !== c.status ? ` <span class="m">(its contract document says ${c.docStatus.replaceAll("_"," ").toLowerCase()})</span>` : "";
  const f = c.findings.map(x => `<div>${x.id} (${x.sev}): ${x.text}</div>`).join("") || `<span class="m">none</span>`;
  box.innerHTML = `<b>${c.id} — ${c.title}</b> <span class="m">· owner: ${c.owner}</span>
   <table>
    <tr><td class="m">Built</td><td>${st}${doc}</td></tr>
    <tr><td class="m">Tested today</td><td>${COVER[c.coverage][0]} <span class="m">(audit section 5.2)</span></td></tr>
    <tr><td class="m">Test cases</td><td>${c.cases.map(t => `${t.id} <span class="m">${t.pilot.replaceAll("_"," ").toLowerCase()}, ${t.gate}, ${t.status}</span>`).join("<br>")}</td></tr>
    <tr><td class="m">Requirements</td><td>${c.reqs}</td></tr>
    <tr><td class="m">Needs</td><td>${c.deps.join(", ") || "nothing"}</td></tr>
    <tr><td class="m">Needed by</td><td>${c.dependents.join(", ") || "nothing"} <span class="m">(${c.reach} in total, counting indirect)</span></td></tr>
    <tr><td class="m">Verification</td><td>${c.focus ? c.focus : '<span class="m">not planned yet</span>'}</td></tr>
    <tr><td class="m">Audit findings</td><td>${f}</td></tr>
   </table>`;
}

function go(i) {
  step = Math.max(0, Math.min(STORY.length - 1, i));
  const s = STORY[step];
  document.getElementById("snum").textContent = (step + 1) + "/" + STORY.length;
  document.getElementById("stitle").textContent = s.t;
  document.getElementById("stext").textContent = s.x;
  document.getElementById("ssrc").textContent = "Source: " + s.s;
  document.getElementById("prev").disabled = step === 0;
  document.getElementById("next").disabled = step === STORY.length - 1;
  document.querySelectorAll("#dots i").forEach((d, j) => d.classList.toggle("on", j === step));
  const h = typeof s.hi === "function" ? s.hi() : s.hi;
  storyHi = h ? new Set(h) : null;
  mode = s.m; pinned = null; info(null); colour(); trace(null);
}

document.getElementById("dots").innerHTML = STORY.map(() => "<i></i>").join("");
document.querySelectorAll("#dots i").forEach((d, j) => d.onclick = () => go(j));
document.getElementById("prev").onclick = () => go(step - 1);
document.getElementById("next").onclick = () => go(step + 1);
document.querySelectorAll("#modes button").forEach(b => b.onclick = () => { mode = b.dataset.m; colour(); });
document.addEventListener("keydown", e => { if (e.key === "ArrowRight") go(step + 1); if (e.key === "ArrowLeft") go(step - 1); });
document.getElementById("totals").textContent =
  `${D.totals.contracts} contracts · ${D.totals.requirements} requirements · ${D.totals.cases} test cases · ${D.totals.pilotBlocking} pilot-blocking`;
document.getElementById("foot").innerHTML =
  `Generated ${D.generated} by <code>tools/contracts_view.py</code> from product <code>${D.productRef}</code> (${D.productSha.slice(0,7)}) ` +
  `and the audit report on <code>${D.auditRef}</code> (${D.auditSha.slice(0,7)}). Contract statuses are the product's own (October); ` +
  `coverage is the audit's judgement; story captions are written in the generator. Regenerate after either source changes.`;
const K = D.charter, ST = {done:["Done","var(--good)"], draft:["Draft published","var(--good)"], partly:["Partly","var(--part)"],
  next:["Next: waiting on you","var(--focus)"], todo:["Not started","var(--none)"]};
const esc = s => String(s).replace(/[&<>]/g, c => ({"&":"&amp;","<":"&lt;",">":"&gt;"}[c]));
const md = s => esc(s).replace(/`([^`]+)`/g, "<code>$1</code>");
function inline(s) {
  return esc(s).replace(/`([^`]+)`/g, "<code>$1</code>").replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>")
    .replace(/(https?:\/\/[^\s)<]+)/g, '<a href="$1" target="_blank" rel="noopener">$1</a>');
}
function mdToHtml(md) {
  const L = md.split("\n"), out = []; let i = 0;
  while (i < L.length) {
    const l = L[i];
    if (!l.trim()) { i++; continue; }
    if (l.startsWith("#### ")) { out.push(`<h4>${inline(l.slice(5))}</h4>`); i++; continue; }
    if (l.startsWith("|")) {
      const rows = []; while (i < L.length && L[i].startsWith("|")) { rows.push(L[i]); i++; }
      const cells = r => r.replace(/^\||\|$/g, "").split("|").map(c => c.trim());
      const head = cells(rows[0]), body = rows.slice(2).map(cells);
      out.push(`<table><tr>${head.map(h => `<th>${inline(h)}</th>`).join("")}</tr>${body.map(r => `<tr>${r.map(c => `<td>${inline(c)}</td>`).join("")}</tr>`).join("")}</table>`);
      continue;
    }
    if (/^\s*([-*]|\d+\.)\s/.test(l)) {
      const items = [];
      while (i < L.length && (/^\s*([-*]|\d+\.)\s/.test(L[i]) || (/^\s{2,}\S/.test(L[i]) && items.length))) {
        const m = L[i].match(/^(\s*)([-*]|\d+\.)\s+(.*)$/);
        if (m) items.push({d: m[1].length, ord: /\d/.test(m[2]), t: m[3]}); else items[items.length - 1].t += " " + L[i].trim();
        i++;
      }
      let h = "", stack = [];
      items.forEach(it => {
        while (stack.length && stack[stack.length - 1].d > it.d) { h += `</li></${stack.pop().tag}>`; }
        if (!stack.length || stack[stack.length - 1].d < it.d) { const tag = it.ord ? "ol" : "ul"; stack.push({d: it.d, tag}); h += `<${tag}><li>`; }
        else h += "</li><li>";
        h += inline(it.t);
      });
      while (stack.length) h += `</li></${stack.pop().tag}>`;
      out.push(h); continue;
    }
    const para = []; while (i < L.length && L[i].trim() && !/^(\||#### |\s*([-*]|\d+\.)\s)/.test(L[i])) { para.push(L[i].trim()); i++; }
    out.push(`<p>${inline(para.join(" "))}</p>`);
  }
  return out.join("");
}
const PANELS = {
  Discover: {title: "What was discovered (the audit)", intro: "The audit looked at the product as it is today and asked: what testing exists, what does it really prove, and where could a problem slip through unnoticed? Open any heading below.", groups: () => K.discover, url: () => K.auditUrl, doc: "audit report"},
  Specify: {title: "What was specified (the draft plan)", intro: "The spec turns the audit into a plan: the rules every test must follow, the security promises to test, what to build first, how to know it is done, and the decisions needed before anything is built. Open any heading below.", groups: () => K.specify, url: () => K.specUrl, doc: "draft spec"},
};
let openPanel = null;
function showPanel(name) {
  const box = document.getElementById("flowDetail");
  openPanel = openPanel === name ? null : name;
  document.querySelectorAll(".flowrow > div").forEach(d => d.classList.toggle("open", d.dataset.n === openPanel));
  if (!openPanel) { box.hidden = true; return; }
  const P = PANELS[openPanel], gs = P.groups();
  box.innerHTML = `<div class="top"><h3>${P.title}</h3>${P.url() ? `<a href="${P.url()}" target="_blank" rel="noopener">Open the full ${P.doc} on GitHub ↗</a>` : ""}
     <a href="#" id="closeP">Close ✕</a></div><p class="intro">${P.intro}</p>` +
    gs.map((g, i) => `<details ${i === 0 ? "open" : ""}><summary>${esc(g.title)}<span class="pl">${esc(g.plain)}</span></summary><div class="doc">${mdToHtml(g.md)}</div></details>`).join("") +
    `<p class="sub" style="margin-top:8px">The headings and one-line explanations are written for this page; everything under them is the document's own text, read from <code>${D.auditRef}</code> (${D.auditSha.slice(0,7)}).</p>`;
  box.hidden = false;
  document.getElementById("closeP").onclick = e => { e.preventDefault(); showPanel(openPanel); };
  box.scrollIntoView({behavior: "smooth", block: "nearest"});
}
function charter() {
  if (!K) return;
  const flow = K.flow.map(f => `<div data-n="${f.name}" class="${PANELS[f.name] ? "click" : ""}" style="--k:${ST[f.state][1]}">${f.state==="next"?'<span class="here">we are here</span>':""}
     <span class="st">${ST[f.state][0]}</span><b>${f.name}</b><small>${esc(f.text)}</small><small><i>${esc(f.why)}</i></small>
     ${PANELS[f.name] ? `<span class="cta">${f.name === "Discover" ? "See what was discovered ▸" : "See what was specified ▸"}</span>` : ""}</div>`).join("");
  const stages = K.roadmap.map((s, i) => {
    const ex = s.existing.map(r => `<li><b>${md(r.fit)}</b> — ${md(r.done)}<br><span class="m">Missing: ${md(r.missing)} · Reuse: ${md(r.reuse)}</span></li>`).join("");
    const ar = s.arch.map(r => `<li>${md(r.branch)}: ${md(r.doc)} <span class="m">— ${md(r.reuse)}</span></li>`).join("");
    const caps = K.caps.filter(c => c.tasks.some(t => s.ids.includes(t))).map(c => c.name);
    const k = ST[s.state][1];
    return `<div class="stage" style="--k:${k}"><div class="hd"><span class="n">${i+1}</span><b>${esc(s.stage)}</b><span class="st">${ST[s.state][0]}</span></div>
      <p>${esc(s.deliverable)} <span class="m">· ${esc(s.effort)} engineer-days (charter estimate)</span></p>
      <p class="m">${esc(s.stateWhy)}</p>
      ${caps.length ? `<p class="m">Capabilities: ${caps.join(", ")}</p>` : ""}
      ${ex || ar ? `<details ${i < 3 ? "open" : ""}><summary>Existing work to reuse (${s.existing.length + s.arch.length})</summary><ul>${ex}${ar}</ul></details>` : `<p class="m">No existing work found for this stage.</p>`}
    </div>`; }).join("");
  const caps = K.caps.map(c => `<tr><td><b>${esc(c.name)}</b></td><td class="m">${esc(c.text)}</td><td>${c.tasks.join(", ") || "—"}</td><td>${md(c.fit)}</td></tr>`).join("");
  const gates = K.gates.map(g => `<tr><td><b>${esc(g.name)}</b></td><td>${esc(g.text)}</td></tr>`).join("");
  const dodState = [["met","S15: baseline 21b147a recorded; branch vvr/nex-vv-audit-001 from origin/main"],
                    ["met","audit sections 2 to 4"],
                    ["partly","gaps prioritized (audit section 7); private escalation of the security candidates waits on the product owner's choice of channel"],
                    [K.published["NEX-VVR-SPEC-001"] ? "met" : "pending", `spec and audit on ${K.remote}${K.remoteSha ? " (" + K.remoteSha + ")" : ""}; backlog in spec section 10, gates in section 6`],
                    ["pending","approval not yet requested: share the branch or open a draft PR; nothing implemented or merged"]];
  const DS = {met:"var(--good)", partly:"var(--part)", pending:"var(--focus)"};
  const dod = K.dod.map((d, i) => { const [s, w] = dodState[i] || ["pending",""];
    return `<li><span class="k" style="--k:${DS[s]}">${s.toUpperCase()}</span> ${esc(d)} <span class="sub">— ${esc(w)}</span></li>`; }).join("");
  document.getElementById("pCharter").innerHTML = `
   <h2>1 · Specification first: where the first handoff stands</h2>
   <p class="lead">The charter's order (section 05). Nothing is built until a spec version is approved.</p>
   <div class="flowrow" style="margin-top:26px">${flow}</div>
   <div id="flowDetail" hidden></div>
   <h2>2 · The roadmap, stage by stage, with the work we already have</h2>
   <p class="lead">Charter section 11. Each stage lists what earlier work it reuses (audit sections 4.1 and 4.3: the verification branch, the product's own harness and the six TEST-ARCH-001 documents). Reused results count only after a rerun at the approved baseline.</p>
   <div class="stages">${stages}</div>
   <h2>3 · The capabilities the charter requires, and how far each exists</h2>
   <p class="lead">Charter section 07. Which roadmap task delivers each capability is a proposed mapping written in the generator; how far it exists is the audit's "Fit" for that task.</p>
   <table class="t"><tr><th>Capability</th><th>What the charter asks</th><th>Delivered by</th><th>Exists today (audit 4.1)</th></tr>${caps}</table>
   <h2>4 · Qualification gates and the current recommendation</h2>
   <div class="banner"><b>Current recommendation (audit section 7a):</b> ${md(K.recommendation)}</div>
   <p class="lead">${esc(K.labels)}</p>
   <table class="t"><tr><th>Profile</th><th>Proposed trigger / scope (charter section 09)</th></tr>${gates}</table>
   <h2>5 · First assignment: definition of done</h2>
   <ul class="dod">${dod}</ul>
   <p class="sub">Charter copy <code>verification_htmls/charter.html</code> (sha256 ${K.charterSha256}…). Stage state is read from git: a stage is "draft published" when its document is on ${K.remote}.</p>`;
}
function tab(id) {
  document.querySelectorAll("#tabs button").forEach(b => b.classList.toggle("on", b.dataset.t === id));
  document.getElementById("pContracts").hidden = id !== "pContracts";
  document.getElementById("pCharter").hidden = id !== "pCharter";
  document.querySelectorAll(".cmodes").forEach(e => e.style.display = id === "pContracts" ? "" : "none");
  if (id === "pContracts") requestAnimationFrame(edges);
  history.replaceState(null, "", "#" + (id === "pCharter" ? "charter" : "contracts"));
}
document.querySelectorAll("#tabs button").forEach(b => b.onclick = () => tab(b.dataset.t));
if (!K) document.getElementById("tabs").hidden = true;
charter();
document.querySelectorAll(".flowrow > div.click").forEach(d => d.onclick = () => showPanel(d.dataset.n));
window.addEventListener("resize", edges);
const want = () => K && location.hash === "#charter" ? "pCharter" : "pContracts";
go(0); tab(want());
window.addEventListener("hashchange", () => tab(want()));
</script>
</body>
</html>
"""


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--product-ref", default="21b147a")
    ap.add_argument("--audit-ref", default="vvr/nex-vv-audit-001")
    ap.add_argument("--root", default=str(Path(__file__).resolve().parent.parent))
    ap.add_argument("--out", default=str(DEFAULT_OUT), help="folder to write contracts.html; holds charter.html if the Charter tab is wanted")
    a = ap.parse_args()
    root, out = Path(a.root), Path(a.out)
    data = build(a.product_ref, a.audit_ref, root, out / "charter.html")
    blob = json.dumps(data, ensure_ascii=False).replace("</", "<\\/")
    (out / "contracts.html").write_text(PAGE.replace("__DATA__", blob))
    print(f"wrote {out / 'contracts.html'}: {len(data['contracts'])} contracts, "
          f"{sum(len(c['deps']) for c in data['contracts'])} prerequisite links")


if __name__ == "__main__":
    main()
