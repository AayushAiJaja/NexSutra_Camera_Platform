import importlib.util
import json
import pathlib
import re
import tempfile
import subprocess
import unittest
from unittest import mock


RUNNER = pathlib.Path(__file__).resolve().parents[1] / "run-camera-odm-emu-acceptance.py"
SPEC = importlib.util.spec_from_file_location("camera_odm_emu_acceptance_runner", RUNNER)
runner = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(runner)
COMMANDS = pathlib.Path(__file__).resolve().parents[1] / "camera_acceptance_commands.py"
COMMAND_SPEC = importlib.util.spec_from_file_location("camera_acceptance_commands", COMMANDS)
commands = importlib.util.module_from_spec(COMMAND_SPEC)
COMMAND_SPEC.loader.exec_module(commands)


class AcceptanceRunnerTests(unittest.TestCase):
    def test_command_semantic_failure_over_http_200_is_rejected(self):
        response = {"request_id": "req-1", "accepted": True, "execution": {"state": "FAILED",
                    "error": {"code": "MEDIA_SOURCE_FAILED", "message": "source unavailable"}}}
        with self.assertRaises(commands.CommandResultError) as raised:
            commands.validate_command_result("cam-a", "start_stream", "req-1", 200, response)
        self.assertEqual("semantic_rejection", raised.exception.kind)
        self.assertEqual("MEDIA_SOURCE_FAILED", raised.exception.result["error_code"])

    def test_command_semantic_success_requires_matching_correlation(self):
        response = {"request_id": "req-1", "accepted": True, "execution": {"state": "COMPLETED",
                    "result": {"streaming": True, "stream_state": "STREAMING"}}}
        self.assertEqual("PASS", commands.validate_command_result("cam-a", "start_stream", "req-1", 200, response)["result"])
        response["request_id"] = "other"
        with self.assertRaises(commands.CommandResultError) as raised:
            commands.validate_command_result("cam-a", "start_stream", "req-1", 200, response)
        self.assertEqual("correlation", raised.exception.kind)

    def test_targeted_success_bit_mutation_is_detected(self):
        response = {"request_id": "req-1", "accepted": True, "execution": {"state": "COMPLETED",
                    "result": {"streaming": True, "stream_state": "STREAMING"}}}
        self.assertEqual("PASS", commands.validate_command_result("cam-a", "start_stream", "req-1", 200, response)["result"])
        response["execution"]["state"] = "FAILED"
        with self.assertRaises(commands.CommandResultError):
            commands.validate_command_result("cam-a", "start_stream", "req-1", 200, response)

    def test_publisher_timeout_keeps_start_command_correlation(self):
        diagnostic = commands.publisher_timeout_result("cam-a", {"request_id": "start-req-9"}, "publisher absent")
        self.assertEqual("start-req-9", diagnostic["request_id"])
        self.assertEqual("publisher_timeout", diagnostic["kind"])

    def test_subprocess_timeout_is_passed_to_child_process(self):
        with mock.patch.object(runner.subprocess, "run", return_value=mock.sentinel.result) as child:
            result = runner.run(["fake-command"], timeout=7)

        self.assertIs(result, mock.sentinel.result)
        self.assertEqual(child.call_args.kwargs["timeout"], 7)

    def test_runtime_images_are_built_one_service_at_a_time_before_start(self):
        env_file = pathlib.Path("/tmp/acceptance.env")
        with mock.patch.object(runner, "run") as execute:
            runner.build_runtime_images("project", env_file)

        commands = [call.args[0] for call in execute.call_args_list]
        self.assertEqual(["build", "camera-platform"], commands[0][-2:])
        self.assertEqual(["build", "camera-webrtc-server"], commands[1][-2:])
        self.assertEqual(["build", "camera-agent-a"], commands[2][-2:])
        self.assertEqual(["build", "camera-agent-b"], commands[3][-2:])
        self.assertEqual(["build", "browser-test"], commands[4][-2:])
        self.assertEqual(["up", "-d", "--no-build", "--wait", "--wait-timeout", "300"], commands[5][-6:])

    def test_generated_environment_rejects_line_injection(self):
        for value in ("a\nb", "a\rb", "a'b"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                runner.dotenv_value(value)

    def test_standalone_enrollment_and_session_credentials_are_redacted(self):
        enrollment = "enroll-credential-0123456789abcdef"
        session = "playback-grant-0123456789abcdef"
        redacted = runner.redact_sensitive(f"device={enrollment} grant={session}  \n", [enrollment, session])
        self.assertNotIn(enrollment, redacted)
        self.assertNotIn(session, redacted)
        self.assertIn("[REDACTED]", redacted)
        self.assertTrue(redacted.endswith("\n"))
        self.assertFalse(redacted.splitlines()[0].endswith(" "))

    def test_agent_shutdown_requires_successful_exit_status(self):
        stopped = [
            {"Service": "camera-agent-a", "State": "exited", "ExitCode": 0},
            {"Service": "camera-agent-b", "State": "exited", "ExitCode": 0},
        ]
        self.assertTrue(runner.agents_stopped_successfully(stopped))
        stopped[1]["ExitCode"] = 2
        self.assertFalse(runner.agents_stopped_successfully(stopped))
        stopped[1] = {"Service": "camera-agent-a", "State": "exited", "ExitCode": 0}
        self.assertFalse(runner.agents_stopped_successfully(stopped))
        self.assertFalse(runner.agents_stopped_successfully(stopped[:1]))

    def test_service_inventory_omits_host_paths_and_project_labels(self):
        raw = '[{"Service":"camera-agent-a","State":"exited","ExitCode":0,"Labels":"/private/tmp/sensitive","Name":"random-project-agent"}]'
        inventory = json.loads(runner.sanitized_service_inventory(raw))
        self.assertEqual([{"Service": "camera-agent-a", "State": "exited", "ExitCode": 0}], inventory)

    def test_tls_services_get_distinct_leaves_with_scoped_sans(self):
        with tempfile.TemporaryDirectory(prefix="camodm-cert-test-") as temp:
            directory = pathlib.Path(temp)
            runner.write_certificate(directory)
            expected = {
                "platform": {"camera-platform"},
                "gateway": {"platform.test", "media.test"},
                "signaling-a": {"signaling-a.test"},
                "signaling-b": {"signaling-b.test"},
            }
            key_digests = set()
            for name, expected_sans in expected.items():
                result = subprocess.run(
                    ["openssl", "x509", "-in", str(directory / f"{name}.crt"), "-noout", "-ext", "subjectAltName"],
                    check=True, text=True, capture_output=True, timeout=10,
                )
                actual_sans = set(re.findall(r"DNS:([^,\s]+)", result.stdout))
                self.assertEqual(expected_sans, actual_sans)
                key = (directory / f"{name}.key").read_bytes()
                self.assertNotIn(key, key_digests)
                key_digests.add(key)
                self.assertEqual(0, (directory / f"{name}.key").stat().st_mode & 0o077)

    def test_certificate_mount_policy_keeps_ca_signing_key_on_host(self):
        config = {"services": {
            "camera-platform": {"volumes": [{"source": "/tmp/certs/platform.crt", "target": "/run/camera-tls/server.crt"}, {"source": "/tmp/certs/platform.key", "target": "/run/camera-tls/server.key"}]},
            "tls-gateway": {"volumes": [{"source": "/tmp/certs/gateway.crt", "target": "/run/camera-tls/server.crt"}, {"source": "/tmp/certs/gateway.key", "target": "/run/camera-tls/server.key"}]},
            "signaling-gateway-a": {"volumes": [{"source": "/tmp/certs/signaling-a.crt", "target": "/run/camera-tls/server.crt"}, {"source": "/tmp/certs/signaling-a.key", "target": "/run/camera-tls/server.key"}]},
            "signaling-gateway-b": {"volumes": [{"source": "/tmp/certs/signaling-b.crt", "target": "/run/camera-tls/server.crt"}, {"source": "/tmp/certs/signaling-b.key", "target": "/run/camera-tls/server.key"}]},
            "camera-agent-a": {"environment": {"SIGNALING_URL": "wss://signaling-a.test:8443/v1/camera/session"}, "volumes": [{"source": "/tmp/certs/ca.crt", "target": "/run/camera-ca/ca.crt"}]},
            "camera-agent-b": {"environment": {"SIGNALING_URL": "wss://signaling-b.test:8443/v1/camera/session"}, "volumes": [{"source": "/tmp/certs/ca.crt", "target": "/run/camera-ca/ca.crt"}]},
            "browser-test": {"volumes": [{"source": "/tmp/certs/ca.crt", "target": "/run/camera-tls/ca.crt"}]},
        }, "networks": {"control": {"internal": True}, "media": {"internal": True}}}
        runner.validate_certificate_mounts(json.dumps(config))
        config["services"]["signaling-gateway-a"]["volumes"].pop()
        with self.assertRaises(ValueError):
            runner.validate_certificate_mounts(json.dumps(config))
        config["services"]["signaling-gateway-a"]["volumes"].append({"source": "/tmp/certs/signaling-a.key", "target": "/run/camera-tls/server.key"})
        runner.validate_certificate_mounts(json.dumps(config))
        config["services"]["browser-test"]["volumes"].append({"source": "/tmp/certs/ca.key", "target": "/run/camera-tls/ca.key"})
        with self.assertRaises(ValueError):
            runner.validate_certificate_mounts(json.dumps(config))
        for source, target in (("/tmp/certs", "/run/camera-tls"), ("/tmp/certs", "/opt/test-certs"), ("/tmp", "/host-tmp")):
            config["services"]["browser-test"]["volumes"] = [{"source": source, "target": target}]
            with self.subTest(source=source, target=target), self.assertRaises(ValueError):
                runner.validate_certificate_mounts(json.dumps(config))

    def test_isolation_policy_rejects_published_ports_and_external_networks(self):
        config = {"services": {"agent": {"volumes": [], "ports": ["127.0.0.1:1234:1234"]}}, "networks": {"control": {"internal": True}}}
        with self.assertRaises(ValueError):
            runner.validate_certificate_mounts(json.dumps(config))
        config["services"]["agent"]["ports"] = []
        config["networks"]["control"]["internal"] = False
        with self.assertRaises(ValueError):
            runner.validate_certificate_mounts(json.dumps(config))


if __name__ == "__main__":
    unittest.main()
