#!/usr/bin/env python3
"""Generate plan.html from test_plan.md, test_status.md and verification_state.json.

Nothing is typed into the page by hand: every step, delegation, case result, gap and
change-log line is read from those files, so the page cannot disagree with them
(it can only be older: it shows when it was made and at which commit).

Usage: plan_view.py [--root DIR] [--out DIR]   writes OUT/plan.html (default: verification_workspace/verification_htmls, local and git-ignored)
"""
import argparse
import html
import json
import re
import subprocess
from datetime import datetime, timezone
from pathlib import Path


def section(text, heading):
    """Body of a markdown section, up to the next heading of the same or higher level."""
    level = len(heading) - len(heading.lstrip("#"))
    lines, out, on = text.split("\n"), [], False
    for line in lines:
        if line.rstrip() == heading:
            on = True
            continue
        if on and re.match(r"#{1,%d} " % level, line):
            break
        if on:
            out.append(line)
    return "\n".join(out) if on else ""


def rows(body):
    """Markdown table rows as dicts."""
    table = [l for l in body.split("\n") if l.startswith("|")]
    if len(table) < 2:
        return []
    head = [c.strip() for c in table[0].strip("|").split("|")]
    out = []
    for line in table[2:]:
        cells = [c.strip() for c in re.split(r"(?<!\\)\|", line.strip().strip("|"))]
        if len(cells) == len(head):
            out.append(dict(zip(head, cells)))
    return out


def bullets(body):
    return [re.sub(r"^\s*-\s+", "", l).strip() for l in body.split("\n") if re.match(r"\s*-\s+", l)]


def git(folder, *args):
    run = subprocess.run(["git", "-C", str(folder), *args], capture_output=True, text=True)
    return run.stdout.strip() if run.returncode == 0 else ""


def build(root):
    plan = (root / "test_plan.md").read_text()
    status = (root / "test_status.md").read_text()
    state = json.loads((root / "verification_state.json").read_text())
    roadmap = rows(section(plan, "## Roadmap"))
    phases = {r["Step"]: r.get("Done when", "") for r in rows(section(plan, "## Phases and steps"))}
    steps_status = {r["Step"]: r for r in rows(section(status, "## Steps"))}
    steps = []
    for r in roadmap:
        sid = r["Step"]
        st = steps_status.get(sid, {})
        steps.append({"id": sid, "state": r["State"], "approved": r["Approved"] == "Yes", "contract": r["Contract"],
                      "name": r["Short name"], "done_when": phases.get(sid, ""),
                      "output": st.get("Output", ""), "notes": st.get("Notes", "")})
    deleg = [{"id": r["ID"], "date": r["Date"], "step": r["Step"], "worker": r["Worker"], "task": r["Task"],
              "outcome": r["Outcome"], "source": r["Source"]} for r in rows(section(plan, "## Delegation log"))]
    summary = section(status, "## Notes").split("<!-- summary:begin")[0]  # not used; the block is below
    block = re.search(r"<!-- summary:begin.*?-->\n```\n(.*?)```", status, re.S)
    cases = []
    for line in (block.group(1) if block else "").split("\n"):
        m = re.match(r"(CAM-\d+-TC-\d+)\s+(PASS|FAIL|BLOCKED|NOT RUN|NOT APPLICABLE)\s*(.*)", line)
        if m:
            cases.append({"id": m.group(1), "result": m.group(2), "note": m.group(3)})
    cam = rows(section(plan, "### 1. CAM-16 — Ownership and authorization"))
    outline = []
    for i, line in enumerate(plan.split("\n"), 1):
        m = re.match(r"(#{2,3}) (.*)", line)
        if m:
            outline.append({"level": len(m.group(1)), "title": m.group(2), "line": i})
    for a, b in zip(outline, outline[1:] + [{"line": len(plan.split("\n")) + 1}]):
        a["lines"] = b["line"] - a["line"]
    log = []
    for line in section(plan, "## Change log").split("\n"):
        m = re.match(r"- (\d{4}-\d{2}-\d{2}): (.*)", line)
        if m:
            log.append({"date": m.group(1), "text": m.group(2)})
    tree = root.parent
    return {
        "made": datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M UTC"),
        "tree": git(tree, "rev-parse", "--short", "HEAD"),
        "saved": state.get("saved", ""),
        "state_commit": state.get("verification_commit", "")[:7],
        "next": state.get("next", ""), "waiting": state.get("waiting_on_you", []),
        "blockers": state.get("blockers", []),
        "steps": steps, "delegations": deleg, "cases": cases, "cam_cases": cam,
        "gaps": bullets(section(status, "## Gaps found")),
        "risks": bullets(section(plan, "### Suspected risks to check")),
        "open": bullets(section(plan, "## Open points")),
        "outline": outline, "log": log,
    }


TEMPLATE = Path(__file__).with_name("plan_view.template.html")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--out", type=Path, default=Path(__file__).resolve().parents[1] / "verification_htmls")
    args = parser.parse_args()
    data = build(args.root)
    page = TEMPLATE.read_text().replace("/*DATA*/null", json.dumps(data, ensure_ascii=False).replace("</", "<\\/"))
    (args.out / "plan.html").write_text(page)
    print(f"plan.html: {len(data['steps'])} steps, {len(data['delegations'])} delegations, "
          f"{len(data['cases'])} cases, {len(data['outline'])} plan sections, {len(data['log'])} log lines")


if __name__ == "__main__":
    main()
