"""Offline standard-library tests for the Gate C3 runner resource gate."""

import importlib.util
import json
import pathlib
import tempfile
import unittest


RUNNER_PATH = pathlib.Path(__file__).with_name("gate-c3-resume-runner-v2.py")
SPEC = importlib.util.spec_from_file_location("gate_c3_runner_v2", RUNNER_PATH)
runner = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(runner)


def metrics(disk=None, memory=None, cache=None, missing=()):
    values = {
        "disk_free_bytes": runner.DISK_START_MIN if disk is None else disk,
        "memory_pressure_free_percent": runner.MEMORY_START_MIN if memory is None else memory,
        "combined_cache_bytes": runner.CACHE_MAX if cache is None else cache,
    }
    return ({name: {"value": value, "measured_at_utc": "2026-12-15T19:00:00Z"}
             for name, value in values.items() if name not in missing},
            {name: {"at_utc": "2026-12-15T19:00:00Z", "error_type": "OSError", "reason": "synthetic read failure"}
             for name in missing})


class ResourceGateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.evidence = pathlib.Path(self.tmp.name) / "gate.json"
        self.batch = {"sequence": 1, "package": "./internal/domain"}

    def call_gate(self, values):
        return runner.persist_resource_gate("pre_batch", self.batch, self.evidence,
                                            measure=lambda: values)

    def test_exact_threshold_boundaries_pass(self):
        record = self.call_gate(metrics())
        self.assertEqual("PASS", record["status"])
        self.assertEqual([], record["failed_metrics"])
        self.assertTrue(all(item["passed"] for item in record["comparisons"]))
        self.assertEqual(self.batch, json.loads(self.evidence.read_text())["batch"])
        self.assertEqual(runner.DISK_START_MIN, record["thresholds"]["disk_free_bytes"]["value"])
        self.assertEqual(runner.MEMORY_START_MIN, record["thresholds"]["memory_pressure_free_percent"]["value"])
        self.assertEqual(runner.CACHE_MAX, record["thresholds"]["combined_cache_bytes"]["value"])
        self.assertTrue(record["measurement_started_utc"].endswith("Z"))
        self.assertTrue(record["measurement_finished_utc"].endswith("Z"))

    def test_each_individual_threshold_failure_is_recorded(self):
        cases = [
            (metrics(disk=runner.DISK_START_MIN - 1), "disk_free_bytes", runner.DISK_START_MIN - 1, ">="),
            (metrics(memory=runner.MEMORY_START_MIN - 1), "memory_pressure_free_percent", runner.MEMORY_START_MIN - 1, ">="),
            (metrics(cache=runner.CACHE_MAX + 1), "combined_cache_bytes", runner.CACHE_MAX + 1, "<="),
        ]
        for values, expected, observed, operator in cases:
            with self.subTest(metric=expected):
                with self.assertRaises(runner.ResourceGateError) as caught:
                    self.call_gate(values)
                record = json.loads(self.evidence.read_text())
                self.assertEqual([expected], record["failed_metrics"])
                failure = record["failure_reasons"][0]
                self.assertEqual(observed, failure["observed"])
                self.assertEqual(operator, failure["operator"])
                self.assertEqual("BLOCKED", record["status"])
                self.assertEqual([expected], caught.exception.record["failed_metrics"])

    def test_multiple_threshold_failures_are_all_recorded(self):
        values = metrics(disk=runner.DISK_START_MIN - 1,
                         memory=runner.MEMORY_START_MIN - 1,
                         cache=runner.CACHE_MAX + 1)
        with self.assertRaises(runner.ResourceGateError):
            self.call_gate(values)
        record = json.loads(self.evidence.read_text())
        self.assertEqual(["disk_free_bytes", "memory_pressure_free_percent", "combined_cache_bytes"],
                         record["failed_metrics"])
        self.assertEqual(3, len(record["failure_reasons"]))

    def test_measurement_failure_preserves_partial_metrics_and_error(self):
        values = metrics(missing=("memory_pressure_free_percent",))
        with self.assertRaises(runner.ResourceGateError):
            self.call_gate(values)
        record = json.loads(self.evidence.read_text())
        self.assertIn("disk_free_bytes", record["measurements"])
        self.assertIn("combined_cache_bytes", record["measurements"])
        self.assertEqual("OSError", record["measurement_errors"]["memory_pressure_free_percent"]["error_type"])
        self.assertIn("memory_pressure_free_percent", record["failed_metrics"])
        self.assertEqual("measurement unavailable", record["failure_reasons"][0]["reason"])

    def test_measurement_failure_never_invokes_launcher(self):
        launched = []
        with self.assertRaises(runner.ResourceGateError):
            runner.launch_after_resource_gate(
                "pre_batch", self.batch, self.evidence, lambda: launched.append(True),
                measure=lambda: metrics(missing=("combined_cache_bytes",)),
            )
        self.assertEqual([], launched)

    def test_first_persisted_snapshot_precedes_threshold_evaluation(self):
        writes = []

        def writer(path, record):
            writes.append(json.loads(json.dumps(record)))
            runner.write_json(path, record)

        with self.assertRaises(runner.ResourceGateError):
            runner.persist_resource_gate("pre_batch", self.batch, self.evidence,
                                         measure=lambda: metrics(disk=runner.DISK_START_MIN - 1),
                                         writer=writer)
        self.assertEqual("MEASURED_EVALUATION_PENDING", writes[0]["status"])
        self.assertEqual([], writes[0]["comparisons"])
        self.assertEqual("BLOCKED", writes[1]["status"])

    def test_threshold_failure_never_invokes_launcher(self):
        launched = []
        with self.assertRaises(runner.ResourceGateError):
            runner.launch_after_resource_gate("pre_batch", self.batch, self.evidence,
                                              lambda: launched.append(True),
                                              measure=lambda: metrics(memory=runner.MEMORY_START_MIN - 1))
        self.assertEqual([], launched)

    def test_evidence_write_failure_never_invokes_launcher(self):
        launched = []

        def fail_write(_path, _record):
            raise OSError("synthetic evidence storage failure")

        with self.assertRaisesRegex(OSError, "evidence storage failure"):
            runner.launch_after_resource_gate("pre_batch", self.batch, self.evidence,
                                              lambda: launched.append(True),
                                              measure=lambda: metrics(), writer=fail_write)
        self.assertEqual([], launched)

    def test_batch_accounting_marks_blocked_batch_and_later_not_run(self):
        batches = [self.batch, {"sequence": 2, "package": "./internal/camera/identity"}]
        rows = runner.batch_accounting(batches, [], self.batch, "resource gate blocked")
        self.assertEqual(["BLOCKED_PRELAUNCH", "NOT_RUN"], [row["status"] for row in rows])
        self.assertEqual("resource gate blocked", rows[0]["reason"])

    def test_batch_accounting_does_not_call_launched_batch_prelaunch_blocked(self):
        batches = [self.batch, {"sequence": 2, "package": "./internal/camera/identity"}]
        rows = runner.batch_accounting(batches, [], self.batch, "post-launch evidence failure",
                                       active_batch_launched=True)
        self.assertEqual("INCOMPLETE_AFTER_LAUNCH", rows[0]["status"])
        self.assertNotEqual("BLOCKED_PRELAUNCH", rows[0]["status"])
        self.assertEqual("NOT_RUN", rows[1]["status"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
