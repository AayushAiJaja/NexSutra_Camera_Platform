#!/usr/bin/env python3
"""Run the isolated CAM-MEDIA-H264 experiment and enforce cleanup."""

from __future__ import annotations

import argparse
import json
import pathlib
import secrets
import subprocess
import tempfile
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[1]
COMPOSE_FILE = ROOT / "docker-compose.h264-experiment.yml"
MEDIA_CONFIG_ORIGIN = "http://127.0.0.1:18765"


def run(command: list[str], *, capture=False, check=True):
    return subprocess.run(command, check=check, text=True, capture_output=capture)


def media_config(publisher_password: str, viewer_password: str, api_password: str) -> str:
    lines = [
        "logLevel: info", "api: true", "apiAddress: :9997", "authMethod: internal", "authInternalUsers:",
        "  - user: h264-publisher", f"    pass: {publisher_password}", "    permissions:", "      - action: publish",
        '        path: "~^h264-camera-[ab]$"', "  - user: h264-viewer", f"    pass: {viewer_password}",
        "    permissions:", "      - action: read", '        path: "~^h264-camera-[ab]$"',
        "  - user: h264-api", f"    pass: {api_password}", "    permissions:", "      - action: api",
        "rtsp: false", "rtmp: false", "hls: false", "srt: false", "moq: false", "webrtc: true",
        "webrtcAddress: :8889", "webrtcLocalUDPAddress: :8189", "webrtcLocalTCPAddress: :8189",
        "webrtcIPsFromInterfaces: true", "webrtcICEServers2: []",
        f'webrtcAllowOrigins: ["{MEDIA_CONFIG_ORIGIN}"]', "paths:", "  h264-camera-a:", "    source: publisher",
        "  h264-camera-b:", "    source: publisher", "",
    ]
    return "\n".join(lines)


def write_env(path: pathlib.Path, values: dict[str, str]) -> None:
    path.write_text("\n".join(f"{key}={value}" for key, value in values.items()) + "\n", encoding="utf-8")


def project_leftovers(project: str) -> tuple[list[str], list[str]]:
    containers = run(["docker", "ps", "-a", "-q", "--filter", f"label=com.docker.compose.project={project}"], capture=True, check=False)
    networks = run(["docker", "network", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"], capture=True, check=False)
    container_ids = containers.stdout.split() if containers.returncode == 0 else ["<container-inspection-failed>"]
    network_ids = networks.stdout.split() if networks.returncode == 0 else ["<network-inspection-failed>"]
    return container_ids, network_ids


def cleanup(compose: list[str], project: str) -> tuple[bool, str]:
    errors = []
    for attempt in range(2):
        down = run(compose + ["down", "--volumes", "--remove-orphans"], capture=True, check=False)
        if down.returncode != 0:
            errors.append(f"compose down attempt {attempt + 1}: {down.stderr.strip() or down.stdout.strip()}")
        containers, networks = project_leftovers(project)
        if not containers and not networks:
            return down.returncode == 0, "; ".join(errors)
        if containers:
            removed = run(["docker", "rm", "-f", *containers], capture=True, check=False)
            if removed.returncode != 0:
                errors.append(f"container cleanup: {removed.stderr.strip()}")
        if networks:
            removed = run(["docker", "network", "rm", *networks], capture=True, check=False)
            if removed.returncode != 0:
                errors.append(f"network cleanup: {removed.stderr.strip()}")
    containers, networks = project_leftovers(project)
    if containers or networks:
        errors.append(f"project resources remain: containers={containers}, networks={networks}")
    return False, "; ".join(errors)


def inspect_network(project: str, name: str) -> dict:
    result = run(["docker", "network", "inspect", f"{project}_{name}"], capture=True)
    return json.loads(result.stdout)[0]


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--evidence-dir", type=pathlib.Path)
    args = parser.parse_args()
    project = "camh264" + uuid.uuid4().hex[:10]
    evidence = (args.evidence_dir or pathlib.Path(tempfile.gettempdir()) / (project + "-evidence")).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    secret = {name: secrets.token_hex(24) for name in ("camera_a", "camera_b", "control", "publisher", "viewer", "api")}
    outcomes: dict[str, object] = {
        "project": project,
        "mediamtx_image": "bluenviron/mediamtx:1.21.1-ffmpeg",
        "browser_image": "Google Chrome in mcr.microsoft.com/playwright/python:v1.60.0-noble (linux/amd64)",
        "camera_profiles": {"h264-camera-a": "320x240@15", "h264-camera-b": "480x270@15"},
        "codec_target": "Constrained Baseline profile-level-id=42c01f; packetization-mode=1; no B-frames",
        "authorization": "MediaMTX internal per-role users with random per-run passwords",
        "signaling_security": "development-only WS on an internal control network",
        "tests": {},
    }
    compose = ["docker", "compose", "-p", project, "-f", str(COMPOSE_FILE)]
    with tempfile.TemporaryDirectory(prefix=project + "-") as temporary:
        tempdir = pathlib.Path(temporary)
        config_path = tempdir / "mediamtx.yml"
        env_file = tempdir / ".env"
        config_path.write_text(media_config(secret["publisher"], secret["viewer"], secret["api"]), encoding="utf-8")
        write_env(env_file, {
            "H264_MEDIAMTX_CONFIG": str(config_path),
            "H264_EVIDENCE_DIR": str(evidence),
            "H264_PROJECT": project,
            "H264_CAMERA_TOKEN_A": secret["camera_a"],
            "H264_CAMERA_TOKEN_B": secret["camera_b"],
            "H264_CONTROL_TOKEN": secret["control"],
            "H264_PUBLISHER_USERNAME": "h264-publisher", "H264_PUBLISHER_PASSWORD": secret["publisher"],
            "H264_VIEWER_USERNAME": "h264-viewer", "H264_VIEWER_PASSWORD": secret["viewer"],
            "H264_API_USERNAME": "h264-api", "H264_API_PASSWORD": secret["api"],
        })
        compose += ["--env-file", str(env_file)]
        all_logs = ""
        try:
            up = compose + ["up", "-d", "--build"]
            outcomes["commands"] = ["docker compose ... up -d --build", "docker compose exec browser-test python3 /opt/camera-h264-test/run-camera-h264-browser-acceptance.py"]
            run(up, capture=True)

            control = inspect_network(project, "control")
            media = inspect_network(project, "media")
            inspect_network(project, "egress-probe")
            if not control.get("Internal") or not media.get("Internal") or control.get("EnableIPv6") or media.get("EnableIPv6"):
                raise AssertionError("control/media Docker networks must be internal with IPv6 disabled")
            container_ids = run(compose + ["ps", "-q"], capture=True).stdout.split()
            containers = json.loads(run(["docker", "inspect", *container_ids], capture=True).stdout)
            published = {container["Name"].lstrip("/"): container.get("HostConfig", {}).get("PortBindings") for container in containers if container.get("HostConfig", {}).get("PortBindings")}
            if published:
                raise AssertionError(f"disposable test services unexpectedly publish host ports: {published}")
            egress_network_name = f"{project}_egress-probe"
            credential_networks = {}
            for container in containers:
                name = container["Name"].lstrip("/")
                attached = set(container.get("NetworkSettings", {}).get("Networks", {}))
                if egress_network_name in attached and "egress-sentinel" not in name:
                    credential_networks[name] = sorted(attached)
            if credential_networks:
                raise AssertionError(f"test services other than the credential-free sentinel joined the egress network: {credential_networks}")
            sentinel = next(container for container in containers if "egress-sentinel" in container["Name"])
            sentinel_ip = sentinel["NetworkSettings"]["Networks"][egress_network_name]["IPAddress"]
            if not sentinel_ip:
                raise AssertionError("egress sentinel has no address on its isolated probe network")
            outcomes["tests"]["docker_network_isolation"] = {
                "control_internal": control["Internal"], "media_internal": media["Internal"],
                "control_ipv6_enabled": control.get("EnableIPv6", False), "media_ipv6_enabled": media.get("EnableIPv6", False),
                "published_host_ports": published, "credential_services_on_egress_network": credential_networks,
                "credential_free_sentinel_on_separate_network": True,
            }

            browser_test = run(compose + ["exec", "-T", "-e", f"H264_EGRESS_PROBE_IP={sentinel_ip}", "browser-test", "python3", "/opt/camera-h264-test/run-camera-h264-browser-acceptance.py", "--evidence-dir", "/evidence"], capture=True, check=False)
            result_file = evidence / "browser-result.json"
            browser_result = None
            if result_file.exists():
                browser_result = json.loads(result_file.read_text(encoding="utf-8"))
                outcomes["tests"].update(browser_result.get("tests", {}))
                outcomes["browser"] = browser_result.get("browser")
                if browser_result.get("error"):
                    outcomes["error"] = browser_result["error"]
            if browser_test.returncode != 0:
                outcomes["result"] = "FAIL"
                outcomes.setdefault("error", f"browser test runner exited with status {browser_test.returncode}")
            else:
                if not result_file.exists():
                    outcomes["result"] = "FAIL"
                    outcomes["error"] = "browser test exited successfully without writing browser-result.json"
                else:
                    required_browser_tests = {"two_publishers_browser_decode", "interruption_recovery", "separate_network_probe"}
                    browser = browser_result.get("browser", {})
                    tests = browser_result.get("tests", {})
                    if (browser_result.get("result") != "PASS" or browser_result.get("project") != project
                            or browser.get("name") != "Google Chrome" or not browser.get("version")
                            or not required_browser_tests.issubset(tests)):
                        outcomes["result"] = "FAIL"
                        outcomes["error"] = "browser evidence is incomplete, lacks the expected Chrome build/tests, or does not match the isolated project"
                    else:
                        outcomes["result"] = "PASS"

            logs = run(compose + ["logs", "--no-color"], capture=True, check=False)
            all_logs = logs.stdout
            negotiation = {
                "receiver_codec_log_count": logs.stdout.count("camera video codec negotiated"),
                "camera_receiver_profile_seen": "profile-level-id=42c01f" in logs.stdout.lower(),
            }
            outcomes["tests"]["negotiation_and_whip"] = negotiation
            if negotiation["receiver_codec_log_count"] < 2 or not negotiation["camera_receiver_profile_seen"]:
                outcomes["result"] = "FAIL"
                outcomes["error"] = f"missing receiver H.264 negotiation evidence: {negotiation}"
        except Exception as exc:
            outcomes["result"] = "FAIL"
            outcomes["error"] = f"{type(exc).__name__}: {exc}"
        finally:
            if not all_logs:
                logs = run(compose + ["logs", "--no-color"], capture=True, check=False)
                all_logs = logs.stdout
            if all_logs:
                (evidence / "container.log").write_text(all_logs, encoding="utf-8")
            clean, cleanup_error = cleanup(compose, project)
            if not clean:
                outcomes["result"] = "FAIL"
                outcomes["cleanup_error"] = cleanup_error or "Compose resources were not fully removed"
            outcomes["cleanup_verified"] = clean

    (evidence / "mediamtx-config.redacted.yml").write_text(media_config("<redacted>", "<redacted>", "<redacted>"), encoding="utf-8")
    (evidence / "result.json").write_text(json.dumps(outcomes, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(json.dumps(outcomes, indent=2, sort_keys=True))
    print(f"evidence directory: {evidence}")
    return 0 if outcomes.get("result") == "PASS" and outcomes.get("cleanup_verified") else 1


if __name__ == "__main__":
    raise SystemExit(main())
