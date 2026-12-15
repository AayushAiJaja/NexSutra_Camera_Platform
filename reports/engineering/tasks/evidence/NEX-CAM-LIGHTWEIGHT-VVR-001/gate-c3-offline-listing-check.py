#!/usr/bin/env python3
"""Read-only C3 dependency listing; never compiles or executes tests."""

import hashlib
import json
import os
import pathlib
import subprocess
import sys


ROOT = pathlib.Path(__file__).resolve().parents[5]
TASK_TMP = pathlib.Path("/private/tmp/nex-cam-lightweight-vvr-001")
GO = TASK_TMP / "toolchain/go/bin/go"
MANIFEST = ROOT / "docs/camera-platform/verification/NEX-CAM-LIGHTWEIGHT-VVR-001-GATE-C3-PLAN.json"
OUTPUT = ROOT / "reports/engineering/tasks/evidence/NEX-CAM-LIGHTWEIGHT-VVR-001/gate-c3-offline-resolution-v2.json"


def parse_json_stream(text):
    decoder = json.JSONDecoder()
    offset = 0
    while offset < len(text):
        while offset < len(text) and text[offset].isspace():
            offset += 1
        if offset == len(text):
            break
        record, offset = decoder.raw_decode(text, offset)
        yield record


def main():
    manifest = json.loads(MANIFEST.read_text())
    env = os.environ.copy()
    env.update(
        {
            "GOENV": "off",
            "GOWORK": "off",
            "GOTOOLCHAIN": "local",
            "GOPROXY": "off",
            "GOSUMDB": "off",
            "GOPRIVATE": "none",
            "GONOPROXY": "none",
            "GONOSUMDB": "none",
            "GOINSECURE": "",
            "GOFLAGS": "-mod=readonly",
            "GOMODCACHE": str(TASK_TMP / "gomod"),
            "GOCACHE": str(TASK_TMP / "gocache"),
        }
    )
    batches = []
    for batch in manifest["batches"]:
        command = [str(GO), "list", "-e", "-test", "-deps", "-json", batch["package"]]
        result = subprocess.run(
            command,
            cwd=ROOT,
            env=env,
            capture_output=True,
            text=True,
            timeout=60,
            check=False,
        )
        records = list(parse_json_stream(result.stdout))
        errors = []
        modules = set()
        for record in records:
            if record.get("Error"):
                errors.append(
                    {
                        "package": record.get("ImportPath"),
                        "error": record["Error"].get("Err"),
                    }
                )
            for error in record.get("DepsErrors", []):
                errors.append(
                    {
                        "package": record.get("ImportPath"),
                        "error": error.get("Err"),
                        "import_stack": [x.get("ImportPath") for x in error.get("ImportStack", [])],
                    }
                )
            module = record.get("Module") or {}
            if module.get("Path"):
                modules.add(module["Path"] + "@" + module.get("Version", ""))
        batches.append(
            {
                "sequence": batch["sequence"],
                "package": batch["package"],
                "exit_code": result.returncode,
                "package_records": len(records),
                "root_test_record_present": any(
                    item.get("ImportPath", "").endswith(".test") for item in records
                ),
                "dependency_errors": errors,
                "stdout_sha256": hashlib.sha256(result.stdout.encode()).hexdigest(),
                "stderr_sha256": hashlib.sha256(result.stderr.encode()).hexdigest(),
                "stderr_nonempty": bool(result.stderr.strip()),
                "resolved_modules": sorted(modules),
            }
        )
    output = {
        "task": "NEX-CAM-LIGHTWEIGHT-VVR-001 bounded module cache preparation",
        "manifest_sha256": hashlib.sha256(MANIFEST.read_bytes()).hexdigest(),
        "command_template": "go list -e -test -deps -json <manifest package>",
        "environment": {
            "GOPROXY": "off",
            "GOSUMDB": "off",
            "GOTOOLCHAIN": "local",
            "GOENV": "off",
            "GOWORK": "off",
            "GOFLAGS": "-mod=readonly",
        },
        "compilation_performed": False,
        "tests_executed": False,
        "batches": batches,
        "summary": {
            "batch_count": len(batches),
            "exit_nonzero_count": sum(item["exit_code"] != 0 for item in batches),
            "dependency_error_count": sum(len(item["dependency_errors"]) for item in batches),
            "missing_test_record_count": sum(not item["root_test_record_present"] for item in batches),
            "stderr_nonempty_count": sum(item["stderr_nonempty"] for item in batches),
            "distinct_resolved_modules": len(
                {module for item in batches for module in item["resolved_modules"]}
            ),
        },
    }
    OUTPUT.write_text(json.dumps(output, indent=2) + "\n")
    print(json.dumps(output["summary"], indent=2))
    return 0 if all(
        item["exit_code"] == 0
        and not item["dependency_errors"]
        and item["root_test_record_present"]
        and not item["stderr_nonempty"]
        for item in batches
    ) else 1


if __name__ == "__main__":
    sys.exit(main())
