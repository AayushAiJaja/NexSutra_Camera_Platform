"""Focused policy tests for the manual subscriber Compose validator."""

import importlib.util
import json
import pathlib
import subprocess
import tempfile
import unittest
from unittest import mock


ROOT = pathlib.Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("subscriber_lab", ROOT / "scripts/run-camera-subscriber-lab.py")
lab = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(lab)


def compose_config():
    labels = {"com.nexsutra.task": "NEX-CAM-SUBSCRIBER-RECOVERY-001", "com.nexsutra.run-id": "subpilot-test1234"}
    services = {name: {"networks": {"default": {}}, "labels": labels} for name in lab.ALLOWLIST}
    services["odm-agent-a"]["build"] = {"target": "acceptance"}
    services["odm-agent-b"]["build"] = {"target": "acceptance"}
    services["camera-platform"]["environment"] = {"VIRTUAL_CAMERA_LAB_URL": ""}
    services["camera-platform"]["depends_on"] = {"camera-postgres": {"condition": "service_healthy"}}
    services["camera-postgres"]["depends_on"] = {}
    services["subscriber-edge"]["ports"] = [{"published": str(host), "target": target, "protocol": proto, "host_ip": "127.0.0.1"}
                                                for host, target, proto in sorted(lab.EDGE_PORTS)]
    return {"services": services, "networks": {"default": {"internal": True, "labels": labels}}, "volumes": {}}


class ResolvedConfigTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.manifest = {"runtime_dir": self.temp.name, "project": "subpilot-test1234", "env_file": str(pathlib.Path(self.temp.name) / "env"), "source_sha": "a" * 40}

    def tearDown(self):
        self.temp.cleanup()

    def validate(self, document):
        result = subprocess.CompletedProcess([], 0, stdout=json.dumps(document))
        with mock.patch.object(lab, "run", return_value=result):
            return lab.validate_resolved_config(self.manifest)

    def test_source_identity_requires_clean_tree_and_exact_commit(self):
        dirty = [subprocess.CompletedProcess([], 0, stdout=" M tracked.py\n"),
                 subprocess.CompletedProcess([], 0, stdout="a" * 40)]
        with mock.patch.object(lab, "run", side_effect=dirty):
            with self.assertRaisesRegex(RuntimeError, "worktree must be clean"):
                lab.require_clean_source()
        clean = [subprocess.CompletedProcess([], 0, stdout=""),
                 subprocess.CompletedProcess([], 0, stdout="a" * 40)]
        with mock.patch.object(lab, "run", side_effect=clean):
            self.assertEqual("a" * 40, lab.require_clean_source("a" * 40))

    def test_compose_failure_redaction_removes_synthetic_secret(self):
        env = pathlib.Path(self.temp.name) / "compose.env"
        env.write_text('SUBPILOT_TEST_PASSWORD="synthetic-sentinel-password-123"\n', encoding="utf-8")
        safe = lab.redact_compose_text("startup failed for synthetic-sentinel-password-123", env)
        self.assertNotIn("synthetic-sentinel-password-123", safe)
        self.assertIn("[redacted]", safe)

    def test_control_subnet_avoids_docker_default_172_pool(self):
        existing = [{"IPAM": {"Config": [{"Subnet": "172.30.0.0/16"}]}}]
        results = [subprocess.CompletedProcess([], 0, stdout="existing-network\n"),
                   subprocess.CompletedProcess([], 0, stdout=json.dumps(existing))]
        with mock.patch.object(lab, "run", side_effect=results):
            subnet, provisioner_ip = lab.choose_control_subnet()
        self.assertEqual("10.253.240.0/24", subnet)
        self.assertEqual("10.253.240.10", provisioner_ip)

    def test_accepts_exact_loopback_allowlist_and_internal_network(self):
        summary = self.validate(compose_config())
        self.assertEqual("PASS", summary["result"])
        self.assertEqual(sorted(lab.ALLOWLIST), summary["dependency_closure"])
        self.assertTrue(summary["virtual_camera_lab_url_empty"])
        self.assertEqual("a" * 40, summary["source_commit"])
        self.assertRegex(summary["compose_model_sha256"], r"^[0-9a-f]{64}$")
        self.assertIn({"host_ip": "127.0.0.1", "host_port": 18444, "container_port": 18444, "protocol": "tcp"},
                      summary["published_loopback_bindings"])

    def test_rejects_mismatched_host_and_container_port(self):
        config = compose_config()
        config["services"]["subscriber-edge"]["ports"][0]["target"] = 443
        with self.assertRaisesRegex(RuntimeError, "host ports differ"):
            self.validate(config)

    def test_rejects_production_image_for_synthetic_camera_agent(self):
        config = compose_config()
        config["services"]["odm-agent-a"]["build"]["target"] = "default"
        with self.assertRaisesRegex(RuntimeError, "approved acceptance image target"):
            self.validate(config)

    def test_rejects_non_loopback_published_port(self):
        config = compose_config()
        config["services"]["subscriber-edge"]["ports"][0]["host_ip"] = "0.0.0.0"
        with self.assertRaisesRegex(RuntimeError, "non-loopback"):
            self.validate(config)

    def test_rejects_unexpected_management_port(self):
        config = compose_config()
        config["services"]["camera-platform"]["ports"] = [{
            "published": "19997", "target": 9997, "protocol": "tcp", "host_ip": "127.0.0.1",
        }]
        with self.assertRaisesRegex(RuntimeError, "host ports differ"):
            self.validate(config)

    def test_rejects_nonempty_contained_lab_adapter(self):
        config = compose_config()
        config["services"]["camera-platform"]["environment"]["VIRTUAL_CAMERA_LAB_URL"] = "http://virtual-camera-lab:8096"
        with self.assertRaisesRegex(RuntimeError, "not empty"):
            self.validate(config)

    def test_rejects_forbidden_dependency(self):
        config = compose_config()
        config["services"]["virtual-camera-lab"] = {"profiles": ["contained"], "networks": {"default": {}}}
        config["services"]["camera-platform"]["depends_on"]["virtual-camera-lab"] = {"condition": "service_started"}
        with self.assertRaisesRegex(RuntimeError, "unapproved service"):
            self.validate(config)

    def test_rejects_forbidden_service_without_inactive_profile(self):
        config = compose_config()
        config["services"]["virtual-camera-lab"] = {"networks": {"default": {}}}
        with self.assertRaisesRegex(RuntimeError, "active in the default"):
            self.validate(config)

    def test_prepare_failure_removes_only_new_runtime_directory(self):
        with tempfile.TemporaryDirectory() as parent:
            runtime = pathlib.Path(parent) / "new-run"
            with mock.patch.object(lab, "require_clean_source", return_value="a" * 40), \
                    mock.patch.object(lab, "check_host_ports_available", side_effect=RuntimeError("preflight")):
                with self.assertRaisesRegex(RuntimeError, "preflight"):
                    lab.prepare(runtime)
            self.assertFalse(runtime.exists())


if __name__ == "__main__":
    unittest.main()
