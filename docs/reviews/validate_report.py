#!/usr/bin/env python3
"""Check structural completeness of one NexSutra camera review report."""

from __future__ import annotations

import re
import sys
from pathlib import Path


REQUIRED = ("summary.md", "findings.md", "coverage.md", "verification.md", "follow-up.md")
FINDING_FIELDS = (
    "Finding ID", "Severity", "Category", "Specialist", "Component", "Location",
    "Evidence", "Trigger", "Impact", "Recommendation", "Regression test",
    "Confidence", "Verification", "Status", "Evidence provenance", "Attribution",
)
ALLOWED_RESULTS = {"PASS", "FAIL", "BLOCKED", "NOT RUN", "NOT APPLICABLE"}


def fail(message: str) -> None:
    print(f"FAIL: {message}")
    raise SystemExit(1)


def main() -> None:
    if len(sys.argv) != 2:
        fail("usage: python3 docs/reviews/validate_report.py docs/reviews/<run-id>")
    report_dir = Path(sys.argv[1])
    if not report_dir.is_dir() or report_dir.parent.name != "reviews":
        fail("report directory must be a direct child of docs/reviews/")

    missing = [name for name in REQUIRED if not (report_dir / name).is_file()]
    if missing:
        fail("missing artifacts: " + ", ".join(missing))
    docs = {name: (report_dir / name).read_text(encoding="utf-8") for name in REQUIRED}
    for name, content in docs.items():
        if re.search(r"\b(?:TODO|TBD|<run-id>|<baseline SHA|\| PASS \| FAIL \| BLOCKED)", content):
            fail(f"unfilled template marker in {name}")

    run_id = report_dir.name
    for key in ("Run ID", "Date", "Repository", "Branch / HEAD", "Comparison baseline", "Dirty worktree", "Mode and scope"):
        match = re.search(rf"^- \*\*{re.escape(key)}:\*\*\s*(.*?)\s*$", docs["summary.md"], re.MULTILINE)
        if not match or not match.group(1):
            fail(f"summary.md has empty or missing {key}")
    if run_id not in docs["summary.md"]:
        fail("summary.md does not identify the run directory ID")

    findings = docs["findings.md"]
    blocks = re.split(r"(?=^Finding ID:\s*)", findings, flags=re.MULTILINE)[1:]
    if blocks:
        for block in blocks:
            values: dict[str, str] = {}
            for field in FINDING_FIELDS:
                match = re.search(rf"^{re.escape(field)}:\s*(.*?)\s*$", block, re.MULTILINE)
                if not match or not match.group(1):
                    fail(f"finding block has empty or missing {field}")
                values[field] = match.group(1)
            if values["Severity"].split()[0] not in {"P0", "P1", "P2", "P3"}:
                fail("finding has invalid severity")
            if values["Verification"].split()[0] not in ALLOWED_RESULTS:
                fail("finding has invalid verification status")
            if values["Status"].split()[0] not in {"OPEN", "ACCEPTED", "FIXED", "DEFERRED", "REJECTED"}:
                fail("finding has invalid status")
            if not re.search(r":\d+$", values["Location"]):
                fail("finding location must include a line number")
    elif "No findings." not in findings:
        fail("findings.md must contain a Finding ID block or state 'No findings.'")

    verification = docs["verification.md"]
    for result in re.findall(r"\|\s*(PASS|FAIL|BLOCKED|NOT RUN|NOT APPLICABLE)\s*\|", verification):
        if result not in ALLOWED_RESULTS:
            fail(f"invalid verification result: {result}")
    for required in ("Configured specialist concurrency limit", "Dispatch attempts and outcomes", "Initial changed-path inventory", "Final changed-path inventory", "Unexpected writes", "Report validator"):
        if required not in verification:
            fail(f"verification.md missing dispatch/write audit field: {required}")
    coverage = docs["coverage.md"]
    for required in ("Mode and exact scope", "Baseline", "Affected components", "Selected reviewers", "Configured concurrency limit", "Initial changed-path inventory recorded"):
        if required not in coverage:
            fail(f"coverage.md missing routing field: {required}")

    index = Path("docs/reviews/index.md")
    if not index.is_file() or run_id not in index.read_text(encoding="utf-8"):
        fail("docs/reviews/index.md does not link this run")
    if f"{run_id}/summary.md" not in index.read_text(encoding="utf-8"):
        fail("index entry does not link to this run's summary")
    print(f"PASS: {run_id} has all required artifacts and structural fields")


if __name__ == "__main__":
    main()
