"""Read-only structural/semantic evidence audit; no product tests or writes."""
import collections
import json
import re
from pathlib import Path
root = Path("docs/camera-platform/contracts")
files = sorted((root / "functional").glob("CAM-*.md"))
contracts = json.loads((root / "contract-inventory.json").read_text())
requirements = json.loads((root / "requirements.json").read_text())
tests = json.loads((root / "test-traceability.json").read_text())
req_ids = {r["requirement_id"] for r in requirements}
test_ids = {t["test_case_id"] for t in tests}
ids = {c["contract_id"] for c in contracts}
states = collections.Counter()
template_tests = 0
extra_shall_lines = []
for f in files:
    s = f.read_text()
    states[s.split("## State machine")[1].split("## Failure scenarios")[0]] += 1
    template_tests += len(re.findall(r"^- \*\*Steps:\*\* exercise .* once with valid context; repeat with duplicate, expired, wrong-tenant, dependency-timeout and malformed input variants\.", s, re.M))
    for n, line in enumerate(s.splitlines(), 1):
        if "SHALL" in line and not line.startswith(("**Normative requirement:", "- **Success behavior:", "- **Failure behavior:", "- **Acceptance criteria:")):
            extra_shall_lines.append(f"{f}:{n}")
graph = {c["contract_id"]: c["dependencies"] for c in contracts}
invalid_dependencies = {k:[d for d in v if d not in ids] for k,v in graph.items() if any(d not in ids for d in v)}
self_dependencies = [k for k,v in graph.items() if k in v]
mutual_dependencies = sorted({tuple(sorted((k,d))) for k,v in graph.items() for d in v if d != k and k in graph.get(d,[])})
status_conflicts = [c["contract_id"] for c in contracts if c.get("current_status",c["status"]) != c["status"]]
iface = json.loads((root / "interfaces.json").read_text())
ws = next(x for x in iface["operations"] if x["id"] == "IF-015")
source = Path("isp_management_abstraction/internal/cameraconnectivity/server.go").read_text()
source_routes = re.findall(r'mux.HandleFunc\("([^"]+)"', source)
result = {
    "functional_files":len(files), "contract_records":len(contracts),
    "requirements":len(requirements), "unique_requirement_ids":len(req_ids),
    "test_cases":len(tests), "unique_test_ids":len(test_ids),
    "broken_fr_to_tc":[r["requirement_id"] for r in requirements if r["test_case_id"] not in test_ids],
    "broken_tc_to_fr":[t["test_case_id"] for t in tests if not set(t["requirement_ids"]) <= req_ids],
    "distinct_state_machine_sections":len(states),
    "test_steps_using_generic_template":template_tests,
    "shall_lines_outside_numbered_fr_clauses":extra_shall_lines,
    "self_dependencies":self_dependencies, "mutual_dependency_pairs":mutual_dependencies,
    "invalid_dependency_identifiers":invalid_dependencies, "conflicting_status_records":status_conflicts,
    "documented_existing_device_route":ws["path"], "actual_device_routes":source_routes,
    "documented_device_route_exists": any(route.endswith(" " + ws["path"]) for route in source_routes),
    "journey_sequence_blocks":(root / "11-end-to-end-journeys.md").read_text().count("sequenceDiagram"),
}
print(json.dumps(result, indent=2))
