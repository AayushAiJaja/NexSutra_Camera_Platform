"""Independent synthetic negative tests for the fail-closed ODM evaluator."""

import importlib.util
import json
from pathlib import Path
import re
import tempfile
import unittest
import subprocess
import sys
from test_acceptance_runner import (EXPECTED_ODM_HOST_MEDIA_OBSERVATION,
    EXPECTED_ODM_IDENTITIES, EXPECTED_ODM_INVALID_TARGET,
    expected_odm_host_media_observation, runner, valid_odm_browser_result)


ROOT = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location(
    "odm_acceptance_verifier", ROOT / "odm_acceptance_verifier.py"
)
verifier = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(verifier)
MUTATION_SPEC = importlib.util.spec_from_file_location(
    "run_odm_mutations", ROOT / "run_odm_mutations.py"
)
mutations = importlib.util.module_from_spec(MUTATION_SPEC)
MUTATION_SPEC.loader.exec_module(mutations)


class EvidenceEvaluatorTests(unittest.TestCase):
    def good_browser_result(self):
        return {
            "source_sha": "abc123",
            "source_fingerprint": "sha256:test-fingerprint",
            "project": "project-a",
            "status": "PASS",
            "cleanup": {"status": "PASS", "readers_removed": True},
            "subscribers": [{"subscriber_id": "subscriber-a"}, {"subscriber_id": "subscriber-b"}],
            "cases": [
                {"id": "TC-A", "status": "PASS", "source_sha": "abc123"},
                {"id": "TC-B", "status": "PASS", "source_sha": "abc123"},
            ],
        }

    def test_complete_source_bound_browser_result_passes(self):
        result = verifier.evaluate_browser_result(
            self.good_browser_result(),
            required_case_ids=["TC-A", "TC-B"],
            expected_source_sha="abc123",
            expected_project="project-a",
        )
        self.assertEqual(result["status"], "PASS", result["errors"])

    def test_zero_exit_with_structured_fail_is_rejected(self):
        result = self.good_browser_result()
        result["status"] = "FAIL"
        evaluation = verifier.evaluate_browser_result(
            result, required_case_ids=["TC-A", "TC-B"], expected_source_sha="abc123",
            expected_project="project-a"
        )
        self.assertEqual(evaluation["status"], "FAIL")

    def test_zero_exit_with_cleanup_fail_is_rejected(self):
        result = self.good_browser_result()
        result["cleanup"]["status"] = "FAIL"
        evaluation = verifier.evaluate_browser_result(
            result, required_case_ids=["TC-A", "TC-B"], expected_source_sha="abc123",
            expected_project="project-a"
        )
        self.assertEqual(evaluation["status"], "FAIL")

    def test_missing_and_duplicate_cases_are_rejected(self):
        for cases in ([{"id": "TC-A", "status": "PASS"}], [
            {"id": "TC-A", "status": "PASS"},
            {"id": "TC-A", "status": "PASS"},
            {"id": "TC-B", "status": "PASS"},
        ]):
            with self.subTest(cases=cases):
                result = self.good_browser_result()
                result["cases"] = cases
                evaluation = verifier.evaluate_browser_result(
                    result,
                    required_case_ids=["TC-A", "TC-B"],
                    expected_source_sha="abc123",
                    expected_project="project-a",
                )
                self.assertIn(evaluation["status"], {"FAIL", "BLOCKED"})

    def test_unknown_status_wrong_sha_and_absent_cleanup_fail_closed(self):
        cases = [
            ({"status": "WHAT"}, "unsupported"),
            ({"source_sha": "wrong"}, "source SHA"),
            ({"cleanup": None}, "cleanup"),
        ]
        for changes, expected in cases:
            with self.subTest(changes=changes):
                result = self.good_browser_result()
                result.update(changes)
                evaluation = verifier.evaluate_browser_result(
                    result,
                    required_case_ids=["TC-A", "TC-B"],
                    expected_source_sha="abc123",
                    expected_project="project-a",
                )
                self.assertIn(evaluation["status"], {"FAIL", "BLOCKED"})
                self.assertTrue(any(expected in error for error in evaluation["errors"]))

    def test_missing_malformed_or_wrong_type_evidence_raises(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "absent.json"
            with self.assertRaises(verifier.EvidenceError):
                verifier.load_json(path)
            path.write_text("[]", encoding="utf-8")
            with self.assertRaises(verifier.EvidenceError):
                verifier.load_json(path)
            path.write_text("{", encoding="utf-8")
            with self.assertRaises(verifier.EvidenceError):
                verifier.load_json(path)

    def test_aggregate_never_defaults_missing_result_to_pass(self):
        self.assertEqual(verifier.aggregate_mandatory_results([]), "BLOCKED")
        self.assertEqual(verifier.aggregate_mandatory_results([None]), "BLOCKED")
        self.assertEqual(
            verifier.aggregate_mandatory_results([{"status": "PASS"}, {"status": "SKIPPED"}]),
            "BLOCKED",
        )
        self.assertEqual(
            verifier.aggregate_mandatory_results([{"status": "FAIL"}]), "FAIL"
        )

    def test_artifact_manifest_requires_existing_matching_digest_and_safe_path(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            content = root / "case.json"
            content.write_text('{"status":"PASS"}', encoding="utf-8")
            digest = verifier.sha256_file(content)
            self.assertEqual(
                verifier.validate_artifact_manifest(
                    {"artifacts": [{"path": "case.json", "sha256": digest}]}, root
                ),
                [],
            )
            self.assertTrue(
                verifier.validate_artifact_manifest(
                    {"artifacts": [{"path": "missing", "sha256": digest}]}, root
                )
            )
            self.assertTrue(
                verifier.validate_artifact_manifest(
                    {"artifacts": [{"path": "../escape", "sha256": digest}]}, root
                )
            )

    def test_traceability_requires_executable_ids_for_each_requirement(self):
        self.assertEqual(
            verifier.validate_traceability(
                ["REQ-1", "REQ-2"], {"REQ-1": ["test_one"], "REQ-2": ["TC-2"]}
            ),
            [],
        )
        self.assertTrue(
            verifier.validate_traceability(["REQ-1", "REQ-2"], {"REQ-1": []})
        )

    def test_published_traceability_matrix_covers_both_specification_requirement_sets(self):
        parent_spec = ROOT.parents[1] / "docs/camera-platform/acceptance/NEX-ODM-ACCEPTANCE-SPEC-001.md"
        task_spec = ROOT.parents[1] / "docs/camera-platform/acceptance/NEX-ODM-ACCEPTANCE-SPEC-002.md"
        matrix_path = ROOT.parents[1] / "docs/camera-platform/acceptance/NEX-ODM-ACCEPTANCE-TRACEABILITY-002.json"
        matrix = json.loads(matrix_path.read_text(encoding="utf-8"))
        parent_requirements = sorted(set(re.findall(
            r"^[-*] \*\*(ODM-ACC-[A-Z]+-[0-9]+):", parent_spec.read_text(encoding="utf-8"), re.MULTILINE
        )))
        task_requirements = sorted(set(re.findall(
            r"^[-*] \*\*(ODM-H2-[A-Z]+-[0-9]+)", task_spec.read_text(encoding="utf-8"), re.MULTILINE
        )))
        parent_entries = matrix["parent_requirements"]
        task_entries = matrix["task_requirements"]
        self.assertEqual(sorted(entry["id"] for entry in parent_entries), parent_requirements)
        self.assertEqual(sorted(entry["id"] for entry in task_entries), task_requirements)
        for entries in (parent_entries, task_entries):
            for entry in entries:
                self.assertTrue(entry["test_ids"], entry["id"])
                self.assertIn(entry["implementation"], matrix["status_vocabulary"]["implementation"])
                self.assertIn(entry["execution"], matrix["status_vocabulary"]["execution"])
                if entry["implementation"] != "MISSING":
                    self.assertTrue(entry["evidence"], entry["id"])

    def test_secret_canary_scan_returns_labels_never_values(self):
        secret = "SYNTHETIC-CANARY-PRIVATE"
        leaked = verifier.find_unredacted_secrets(f"request={secret}", [secret])
        self.assertEqual(leaked, ["synthetic-secret-1"])
        self.assertNotIn(secret, json.dumps(leaked))


class HarnessNegativeSelfTests(unittest.TestCase):
    def _fixture(self, root):
        source_sha, fingerprint, run_id, project = "a" * 40, "b" * 64, "f" * 32, "subpilot-selftest"
        browser = valid_odm_browser_result()
        browser.update({"source_sha": source_sha, "source_fingerprint": fingerprint,
                       "run_id": run_id, "project": project})
        for case in browser["cases"]:
            case["source_sha"] = source_sha
        summary = {"source_sha": source_sha, "source_fingerprint": fingerprint,
            "source_dirty": False, "project": project, "run_id": run_id,
            "error": None, "resource_gate": "PASS", "isolation": "PASS",
            "acceptance": {"required": "PASS"},
            "cleanup": {"status": "PASS", "media_inventory": {"status": "PASS", "paths": {
                "odm-agent-9001": {"ready": False, "readers": 0, "publisher": False},
                "odm-agent-9002": {"ready": False, "readers": 0, "publisher": False}}}, "owned_resources_after": {
                key: 0 for key in ("containers", "networks", "volumes", "agent_processes", "media_readers", "media_publishers")}},
            "resource_snapshots": [{"stats_status": "PASS", "stats": [{"Name": "api"}], "containers": []}],
            "cases": [{"exit_code": 0, "structured_result": {"valid": True}}],
            "harness_integrity": {"status": "PASS", "fixture_ids": sorted(verifier.load_integrity_schema()["harness_negative_fixtures"])}}
        return browser, summary, source_sha, fingerprint, run_id, project

    def _write_artifacts(self, root, browser, summary):
        mapping = {"host-summary": "host-summary.json", "browser-result": "browser-result.json",
                   "source-provenance": "source-provenance.json", "cleanup-record": "cleanup-record.json"}
        root.chmod(0o700)
        (root / mapping["host-summary"]).write_text(json.dumps({"evidence":"synthetic"}), encoding="utf-8")
        (root / mapping["browser-result"]).write_text(json.dumps(browser), encoding="utf-8")
        (root / mapping["source-provenance"]).write_text(json.dumps({"source_sha":summary["source_sha"],"source_fingerprint":summary["source_fingerprint"]}),encoding="utf-8")
        (root / mapping["cleanup-record"]).write_text(json.dumps(summary["cleanup"]),encoding="utf-8")
        return verifier.build_artifact_manifest(root, "odm-acceptance", run_id=summary["run_id"],
            source_sha=summary["source_sha"], source_fingerprint=summary["source_fingerprint"],
            project=summary["project"], files_by_id=mapping)

    def test_h3_002_malformed_duration_reaches_final_verdict_without_exception(self):
        invalid_durations = ["ABSENT", None, "30", True, -1, float("nan"), float("inf"), -float("inf")]
        criteria = ["ODM enrollment ordering", "Authentik login", "Owned camera listing",
            "ODM cross-tenant authorization", "ODM two-feed identity and decoded playback",
            "Two media renewals", "Five stop/restart cycles per viewer", "Logout revocation",
            "No leaked MediaMTX readers"]
        with tempfile.TemporaryDirectory() as temporary:
            for index, value in enumerate(invalid_durations):
                with self.subTest(duration=repr(value)):
                    root = Path(temporary) / str(index)
                    root.mkdir(mode=0o700)
                    browser, summary, sha, fingerprint, run_id, project = self._fixture(root)
                    enrollment = next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002")
                    if value == "ABSENT":
                        enrollment.pop("publisher_absent_for_seconds")
                    else:
                        enrollment["publisher_absent_for_seconds"] = value
                    browser_path = root / "browser-result.json"
                    browser_path.write_text(json.dumps(browser, allow_nan=True), encoding="utf-8")
                    matrix = {"required": "PASS", **{name: "BLOCKED" for name in criteria}}
                    validation = runner.apply_odm_browser_result(
                        matrix, criteria, browser_path,
                        expected_project=project, expected_source_sha=sha,
                        expected_source_fingerprint=fingerprint, expected_run_id=run_id,
                        expected_identities=EXPECTED_ODM_IDENTITIES,
                        expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                        expected_media_path="odm-agent-9001",
                        host_media_path_observation=expected_odm_host_media_observation(browser),
                        browser_exit_code=0)
                    summary["acceptance"] = matrix
                    summary["cases"] = [{"exit_code": 0, "structured_result": {
                        "valid": validation["valid"], "status": validation["status"]}}]
                    summary["artifacts"] = self._write_artifacts(root, browser, summary)
                    integrity = verifier.evaluate_odm_run_summary(
                        summary, expected_source_sha=sha, expected_project=project,
                        required_gates=["required", *criteria], expected_run_id=run_id,
                        expected_source_fingerprint=fingerprint,
                        expected_media_paths=["odm-agent-9001", "odm-agent-9002"], artifact_root=root)
                    final = runner.compute_acceptance_status(odm_mode=True,
                        qualification_integrity=integrity)
                    self.assertFalse(validation["valid"], validation)
                    self.assertNotEqual(final, "PASS")

    def test_h3_001_timeline_and_h3_003_identity_negatives_reach_final_verdict(self):
        cases = [
            ("short-monotonic", lambda case, host: case["events"][4].update({"elapsed_seconds": 32.9})),
            ("short-utc", lambda case, host: case["events"][4].update({"at_utc": "2026-01-01T00:00:32.999Z"})),
            ("claim-exceeds-window", lambda case, host: case.update({"publisher_absent_for_seconds": 30.01})),
            ("utc-reordered", lambda case, host: case["events"][3].update({"at_utc": "2026-01-01T00:00:34Z"})),
            ("owner-camera-mismatch", lambda case, host: case["events"][2].update({"camera_id": "camera-b"})),
            ("child-media-camera-mismatch", lambda case, host: case.update({"media_path_camera_id": "camera-b"})),
            ("host-media-camera-mismatch", lambda case, host: host.update({"camera_id": "camera-b"})),
            ("stale-host-observation", lambda case, host: host.update({"run_id": "0" * 32})),
            ("missing-command-target", lambda case, host: case["events"][3].pop("camera_id")),
        ]
        criteria = ["ODM enrollment ordering", "Authentik login", "Owned camera listing",
            "ODM cross-tenant authorization", "ODM two-feed identity and decoded playback",
            "Two media renewals", "Five stop/restart cycles per viewer", "Logout revocation",
            "No leaked MediaMTX readers"]
        with tempfile.TemporaryDirectory() as temporary:
            for index, (label, mutate) in enumerate(cases):
                with self.subTest(case=label):
                    root = Path(temporary) / str(index)
                    root.mkdir(mode=0o700)
                    browser, summary, sha, fingerprint, run_id, project = self._fixture(root)
                    enrollment = next(c for c in browser["cases"] if c["id"] == "ODM-ACC-TC-002")
                    host_observation = expected_odm_host_media_observation(browser)
                    mutate(enrollment, host_observation)
                    browser_path = root / "browser-result.json"
                    browser_path.write_text(json.dumps(browser), encoding="utf-8")
                    matrix = {"required": "PASS", **{name: "BLOCKED" for name in criteria}}
                    validation = runner.apply_odm_browser_result(
                        matrix, criteria, browser_path,
                        expected_project=project, expected_source_sha=sha,
                        expected_source_fingerprint=fingerprint, expected_run_id=run_id,
                        expected_identities=EXPECTED_ODM_IDENTITIES,
                        expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                        expected_media_path="odm-agent-9001",
                        host_media_path_observation=host_observation, browser_exit_code=0)
                    summary["acceptance"] = matrix
                    summary["cases"] = [{"exit_code": 0, "structured_result": {
                        "valid": validation["valid"], "status": validation["status"]}}]
                    summary["artifacts"] = self._write_artifacts(root, browser, summary)
                    integrity = verifier.evaluate_odm_run_summary(
                        summary, expected_source_sha=sha, expected_project=project,
                        required_gates=["required", *criteria], expected_run_id=run_id,
                        expected_source_fingerprint=fingerprint,
                        expected_media_paths=["odm-agent-9001", "odm-agent-9002"], artifact_root=root)
                    final = runner.compute_acceptance_status(odm_mode=True,
                        qualification_integrity=integrity)
                    self.assertFalse(validation["valid"], {"case": label, "validation": validation})
                    self.assertNotEqual(final, "PASS", {"case": label, "integrity": integrity})

    def test_all_eighteen_negative_fixtures_reach_final_acceptance_decision(self):
        schema = verifier.load_integrity_schema()
        self.assertEqual(len(schema["harness_negative_fixtures"]), 18)
        cases = {
            "no-start": lambda b,s,m: next(c for c in b["cases"] if c["id"]=="ODM-ACC-TC-007")["observations"][0].update({"decoded_frames":0}),
            "frozen-feed": lambda b,s,m: b["subscribers"][0]["final_60s"].update({"decoded_frames":b["subscribers"][0]["initial"]["decoded_frames"]}),
            "identical-feeds": lambda b,s,m: b["cases"][3]["observations"][1].update({"content_fingerprint":b["cases"][3]["observations"][0]["content_fingerprint"]}),
            "wrong-camera": lambda b,s,m: b["cases"][3]["observations"][0].update({"camera_id":"camera-wrong"}),
            "cross-tenant-allow": lambda b,s,m: b["authorization_denials"][0].update({"grant_status":200}),
            "ineffective-revocation": lambda b,s,m: b["subscribers"][0]["logout_revocation"].update({"renewal_status":200}),
            "leaked-reader": lambda b,s,m: b["cleanup"].update({"readers_removed":False}),
            "leaked-publisher": lambda b,s,m: s["cleanup"]["owned_resources_after"].update({"media_publishers":1}),
            "orphan-agent": lambda b,s,m: s["cleanup"]["owned_resources_after"].update({"agent_processes":1}),
            "orphan-container": lambda b,s,m: s["cleanup"]["owned_resources_after"].update({"containers":1}),
            "missing-evidence": lambda b,s,m: m["artifacts"].pop(),
            "invalid-result": lambda b,s,m: b["cases"][0].update({"status": []}),
            "runner-exception": lambda b,s,m: s.update({"error":"RuntimeError"}),
            "skipped-mandatory": lambda b,s,m: b["cases"][0].update({"status":"SKIPPED"}),
            "stale-report": lambda b,s,m: b.update({"run_id":"0"*32}),
            "wrong-source-sha": lambda b,s,m: b.update({"source_sha":"c"*40}),
            "partial-cycle": lambda b,s,m: b["cases"].pop(),
            "mutation-false-success": lambda b,s,m: s["harness_integrity"]["fixture_ids"].pop(),
        }
        label_to_case = {spec["fixture_id"]: case_id for case_id,spec in schema["harness_negative_fixtures"].items()}
        with tempfile.TemporaryDirectory() as temporary:
            for label, mutate in cases.items():
                case_id = label_to_case[label]
                with self.subTest(fixture=case_id):
                    browser, summary, sha, fingerprint, run_id, project = self._fixture(Path(temporary))
                    root = Path(temporary) / case_id
                    root.mkdir(mode=0o700)
                    missing_artifact = label == "missing-evidence"
                    if not missing_artifact:
                        mutate(browser, summary, {})
                    manifest = self._write_artifacts(root, browser, summary)
                    if missing_artifact:
                        manifest["artifacts"].pop()
                    # Traverse the same host orchestration path used by the
                    # live runner: browser evidence -> criterion matrix ->
                    # evidence/run-summary evaluator -> final verdict. The
                    # lower-level negative chain remains an additional
                    # diagnostic, not the acceptance authority.
                    browser_path = root / "browser-result.json"
                    browser_path.write_text(json.dumps(browser), encoding="utf-8")
                    criteria = [
                        "ODM enrollment ordering", "Authentik login", "Owned camera listing",
                        "ODM cross-tenant authorization", "ODM two-feed identity and decoded playback",
                        "Two media renewals", "Five stop/restart cycles per viewer", "Logout revocation",
                        "No leaked MediaMTX readers",
                    ]
                    matrix = {"required": "PASS", **{name: "BLOCKED" for name in criteria}}
                    matrix.update({"Python harness tests": "PASS", "Go unit tests": "PASS",
                                   "Go race tests": "PASS", "Go vet": "PASS"})
                    validation = runner.apply_odm_browser_result(
                        matrix, criteria, browser_path,
                        expected_project=project,
                        expected_source_sha=sha,
                        expected_source_fingerprint=fingerprint,
                        expected_run_id=run_id,
                        expected_identities=EXPECTED_ODM_IDENTITIES,
                        expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                        expected_media_path="odm-agent-9001",
                        host_media_path_observation=expected_odm_host_media_observation(browser),
                        browser_exit_code=0)
                    summary["acceptance"] = matrix
                    summary["cases"] = [{"exit_code": 0, "structured_result": {
                        "valid": validation["valid"], "status": validation["status"]}}]
                    summary["artifacts"] = manifest
                    result = verifier.evaluate_negative_fixture_chain(browser, manifest, root, summary,
                        required_case_ids=[item["id"] for item in browser["cases"]] if label != "partial-cycle" else [
                            "ODM-ACC-TC-006","ODM-ACC-TC-009","ODM-ACC-TC-002","ODM-ACC-TC-007","ODM-ACC-TC-009-FOREIGN-GRANT","ODM-ACC-TC-007-60S","ODM-ACC-TC-008","ODM-ACC-TC-012"],
                        expected_source_sha=sha, expected_source_fingerprint=fingerprint,
                        expected_run_id=run_id, expected_project=project, required_gates=["required"],
                        expected_task_id=runner.ODM_EXPECTED_TASK_ID,
                        expected_specifications=runner.ODM_EXPECTED_SPECIFICATIONS,
                        expected_media_paths=["odm-agent-9001", "odm-agent-9002"],
                        expected_identities=EXPECTED_ODM_IDENTITIES,
                        expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                        expected_media_path="odm-agent-9001",
                        host_media_path_observation=expected_odm_host_media_observation(browser))
                    self.assertIn(result["status"], {"FAIL","BLOCKED"}, result)
                    integrity = verifier.evaluate_odm_run_summary(
                        summary, expected_source_sha=sha, expected_project=project,
                        required_gates=["required", *criteria], expected_run_id=run_id,
                        expected_source_fingerprint=fingerprint,
                        expected_media_paths=["odm-agent-9001", "odm-agent-9002"], artifact_root=root)
                    overall = runner.compute_acceptance_status(
                        odm_mode=True, qualification_integrity=integrity)
                    self.assertEqual(overall, "FAIL", {"case_validation": validation,
                        "integrity": integrity, "chain": result, "overall_status": overall})

    def test_task_and_specification_binding_reaches_final_acceptance_decision(self):
        corruptions = [
            (lambda b: b.pop("task_id"), "task or specification metadata"),
            (lambda b: b.update({"task_id": 9}), "task or specification metadata"),
            (lambda b: b.update({"specification": "NEX-ODM-OTHER-SPEC"}), "task or specification metadata"),
            (lambda b: b.pop("specification_version"), "task or specification metadata"),
            (lambda b: b.update({"specification_version": None}), "task or specification metadata"),
            (lambda b: b.update({"specification_version": "9.9.9"}), "task or specification metadata"),
            (lambda b: b.update({"harness_specification": "NEX-ODM-OTHER-SPEC"}), "task or specification metadata"),
            (lambda b: b.update({"harness_specification_version": "9.9.9"}), "task or specification metadata"),
            (lambda b: next(c for c in b["cases"] if c["id"] == "ODM-ACC-TC-002").pop("events"), "events"),
            (lambda b: next(c for c in b["cases"] if c["id"] == "ODM-ACC-TC-002")["events"].__setitem__(0, None), "events"),
            (lambda b: next(c for c in b["cases"] if c["id"] == "ODM-ACC-TC-002")["events"].reverse(), "event"),
            (lambda b: next(c for c in b["cases"] if c["id"] == "ODM-ACC-TC-002")["events"][2].update({"elapsed_seconds": 0.5}), "elapsed times"),
        ]
        for corrupt, expected_error in corruptions:
            with self.subTest(corrupt=corrupt), tempfile.TemporaryDirectory() as temporary:
                root = Path(temporary)
                browser, summary, sha, fingerprint, run_id, project = self._fixture(root)
                corrupt(browser)
                criteria = ["ODM enrollment ordering", "Authentik login", "Owned camera listing",
                    "ODM cross-tenant authorization", "ODM two-feed identity and decoded playback",
                    "Two media renewals", "Five stop/restart cycles per viewer", "Logout revocation",
                    "No leaked MediaMTX readers"]
                matrix = {name: "BLOCKED" for name in criteria}
                browser_path = root / "browser-result.json"
                browser_path.write_text(json.dumps(browser), encoding="utf-8")
                validation = runner.apply_odm_browser_result(
                    matrix, criteria, browser_path,
                    expected_project=project, expected_source_sha=sha,
                    expected_source_fingerprint=fingerprint, expected_run_id=run_id,
                    expected_identities=EXPECTED_ODM_IDENTITIES,
                    expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                    expected_media_path="odm-agent-9001",
                    host_media_path_observation=expected_odm_host_media_observation(browser),
                    browser_exit_code=0)
                summary["acceptance"] = {**matrix, "required": "PASS"}
                summary["cases"] = [{"exit_code": 0, "structured_result": {"valid": validation["valid"]}}]
                manifest = self._write_artifacts(root, browser, summary)
                summary["artifacts"] = manifest
                integrity = verifier.evaluate_odm_run_summary(
                    summary, expected_source_sha=sha, expected_project=project,
                    required_gates=["required", *criteria], expected_run_id=run_id,
                    expected_source_fingerprint=fingerprint,
                    expected_media_paths=["odm-agent-9001", "odm-agent-9002"], artifact_root=root)
                final = runner.compute_acceptance_status(odm_mode=True, qualification_integrity=integrity)
                self.assertFalse(validation["valid"], validation)
                self.assertTrue(any(expected_error in error for error in validation["errors"]), validation)
                self.assertNotEqual(final, "PASS")

    def test_all_positive_evidence_passes_the_same_acceptance_decision_chain(self):
        browser, summary, sha, fingerprint, run_id, project = self._fixture(Path("."))
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            manifest = self._write_artifacts(root, browser, summary)
            browser_path = root / "browser-result.json"
            browser_path.write_text(json.dumps(browser), encoding="utf-8")
            criteria = [
                "ODM enrollment ordering", "Authentik login", "Owned camera listing",
                "ODM cross-tenant authorization", "ODM two-feed identity and decoded playback",
                "Two media renewals", "Five stop/restart cycles per viewer", "Logout revocation",
                "No leaked MediaMTX readers",
            ]
            matrix = {"required": "PASS", **{name: "BLOCKED" for name in criteria}}
            matrix.update({"Python harness tests": "PASS", "Go unit tests": "PASS",
                           "Go race tests": "PASS", "Go vet": "PASS"})
            validation = runner.apply_odm_browser_result(
                matrix, criteria, browser_path,
                expected_project=project, expected_source_sha=sha,
                expected_source_fingerprint=fingerprint, expected_run_id=run_id,
                expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=expected_odm_host_media_observation(browser),
                browser_exit_code=0)
            self.assertTrue(validation["valid"], validation)
            summary["acceptance"] = matrix
            summary["cases"] = [{"exit_code": 0, "structured_result": {"valid": True}}]
            summary["artifacts"] = manifest
            result = verifier.evaluate_negative_fixture_chain(browser, manifest, root, summary,
                required_case_ids=[item["id"] for item in browser["cases"]],
                expected_source_sha=sha, expected_source_fingerprint=fingerprint,
                expected_run_id=run_id, expected_project=project, required_gates=["required"],
                expected_task_id=runner.ODM_EXPECTED_TASK_ID,
                expected_specifications=runner.ODM_EXPECTED_SPECIFICATIONS,
                expected_media_paths=["odm-agent-9001", "odm-agent-9002"],
                expected_identities=EXPECTED_ODM_IDENTITIES,
                expected_invalid_enrollment_target=EXPECTED_ODM_INVALID_TARGET,
                expected_media_path="odm-agent-9001",
                host_media_path_observation=expected_odm_host_media_observation(browser))
        self.assertEqual(result["status"], "PASS", result)
        self.assertEqual(runner.compute_acceptance_status(
            odm_mode=True, qualification_integrity=result["run_summary"]), "PASS")

    def test_missing_direct_media_inventory_blocks_final_acceptance(self):
        browser, summary, sha, fingerprint, run_id, project = self._fixture(Path("."))
        del summary["cleanup"]["media_inventory"]
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            summary["artifacts"] = self._write_artifacts(root, browser, summary)
            integrity = verifier.evaluate_odm_run_summary(
                summary, expected_source_sha=sha, expected_project=project,
                expected_run_id=run_id, expected_source_fingerprint=fingerprint,
                expected_media_paths=["odm-agent-9001", "odm-agent-9002"],
                required_gates=["required"], artifact_root=root)
        self.assertEqual(integrity["status"], "BLOCKED")
        self.assertIn("direct MediaMTX inventory", " ".join(integrity["errors"]))
        self.assertEqual(runner.compute_acceptance_status(
            odm_mode=True, qualification_integrity=integrity), "FAIL")

    def test_incomplete_direct_media_inventory_blocks_final_acceptance(self):
        browser, summary, sha, fingerprint, run_id, project = self._fixture(Path("."))
        summary["cleanup"]["media_inventory"]["paths"].pop("odm-agent-9002")
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            summary["artifacts"] = self._write_artifacts(root, browser, summary)
            integrity = verifier.evaluate_odm_run_summary(
                summary, expected_source_sha=sha, expected_project=project,
                expected_run_id=run_id, expected_source_fingerprint=fingerprint,
                expected_media_paths=["odm-agent-9001", "odm-agent-9002"],
                required_gates=["required"], artifact_root=root)
        self.assertEqual(integrity["status"], "BLOCKED")
        self.assertIn("expected paths", " ".join(integrity["errors"]))


class MutationClassificationTests(unittest.TestCase):
    def classify(self, **overrides):
        values = {
            "applied": True,
            "test_exit_code": 1,
            "expected_failure_signature_observed": True,
            "infrastructure_error": False,
            "restored_fingerprint_matches": True,
        }
        values.update(overrides)
        return verifier.classify_mutation(**values)

    def test_only_intended_assertion_failure_counts_as_killed(self):
        self.assertEqual(self.classify(), "KILLED")
        self.assertEqual(self.classify(test_exit_code=0), "SURVIVED")
        self.assertEqual(self.classify(expected_failure_signature_observed=False), "INVALID")
        self.assertEqual(self.classify(infrastructure_error=True), "INVALID")
        self.assertEqual(self.classify(applied=False), "INVALID")
        self.assertEqual(self.classify(restored_fingerprint_matches=False), "BLOCKED")

    def test_mutation_runner_uses_disposable_git_archive_and_restores_copy(self):
        with tempfile.TemporaryDirectory() as directory:
            repo = Path(directory) / "repo"
            repo.mkdir()
            subprocess.run(["git", "init", "-q", str(repo)], check=True)
            subprocess.run(["git", "-C", str(repo), "config", "user.name", "Harness Test"], check=True)
            subprocess.run(["git", "-C", str(repo), "config", "user.email", "harness@example.invalid"], check=True)
            (repo / "sample.txt").write_text("baseline\n", encoding="utf-8")
            subprocess.run(["git", "-C", str(repo), "add", "sample.txt"], check=True)
            subprocess.run(["git", "-C", str(repo), "commit", "-qm", "fixture"], check=True)
            source_sha = subprocess.run(
                ["git", "-C", str(repo), "rev-parse", "HEAD"],
                check=True, capture_output=True, text=True,
            ).stdout.strip()
            check_original = [sys.executable, "-c",
                "from pathlib import Path; import sys,time; ok=Path('sample.txt').read_text() == 'baseline\\n'; time.sleep(0.12); sys.exit(0 if ok else 1)"]
            check_mutated = [sys.executable, "-c",
                "from pathlib import Path; import sys; ok=Path('sample.txt').read_text() == 'mutated\\n'; print('EXPECTED_MUTATION_FAILURE' if ok else 'unexpected'); sys.exit(1 if ok else 0)"]
            result = mutations.run_one(repo, source_sha, {
                "id": "SYNTHETIC-01",
                "source_path": "sample.txt",
                "before": "baseline",
                "after": "mutated",
                "baseline_command": check_original,
                "mutated_command": check_mutated,
                "expected_failure_pattern": "EXPECTED_MUTATION_FAILURE",
                "timeout_seconds": 5,
            })
            self.assertEqual(result["classification"], "KILLED", result)
            self.assertTrue(result["evidence"]["restored_fingerprint_matches"])
            self.assertEqual((repo / "sample.txt").read_text(encoding="utf-8"), "baseline\n")


if __name__ == "__main__":
    unittest.main()
