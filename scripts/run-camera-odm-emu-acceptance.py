#!/usr/bin/env python3
"""Build, run and tear down the isolated ODM unified-agent acceptance lab."""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import secrets
import subprocess
import tempfile
import time
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[1]
COMPOSE = ROOT / "docker-compose.odm-emu-acceptance.yml"


def secret() -> str:
    return secrets.token_hex(32)


def write_certificate(directory: pathlib.Path) -> None:
    ca_config = directory / "ca.cnf"
    ca_config.write_text("""[req]
distinguished_name=dn
req_extensions=v3_req
prompt=no
[dn]
CN=CAM-ODM-EMU disposable private CA
[v3_ca]
basicConstraints=critical,CA:TRUE
keyUsage=critical,keyCertSign,cRLSign
subjectKeyIdentifier=hash
""", encoding="utf-8")
    commands = [["openssl", "genrsa", "-out", str(directory / "ca.key"), "2048"],
                ["openssl", "req", "-x509", "-new", "-nodes", "-key", str(directory / "ca.key"), "-sha256", "-days", "2", "-subj", "/CN=CAM-ODM-EMU disposable private CA", "-extensions", "v3_ca", "-config", str(ca_config), "-out", str(directory / "ca.crt")]]
    for command in commands:
        subprocess.run(command, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
    leaf_profiles = {
        "platform": ["camera-platform"],
        "gateway": ["platform.test", "media.test"],
        "signaling-a": ["signaling-a.test"],
        "signaling-b": ["signaling-b.test"],
    }
    for name, hostnames in leaf_profiles.items():
        config = directory / f"{name}.cnf"
        alt_names = "\n".join(f"DNS.{index}={hostname}" for index, hostname in enumerate(hostnames, 1))
        config.write_text(f"""[req]
distinguished_name=dn
req_extensions=v3_req
prompt=no
[dn]
CN={hostnames[0]}
[v3_req]
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=@alt_names
[alt_names]
{alt_names}
""", encoding="utf-8")
        commands = [
            ["openssl", "genrsa", "-out", str(directory / f"{name}.key"), "2048"],
            ["openssl", "req", "-new", "-key", str(directory / f"{name}.key"), "-out", str(directory / f"{name}.csr"), "-config", str(config)],
            ["openssl", "x509", "-req", "-in", str(directory / f"{name}.csr"), "-CA", str(directory / "ca.crt"), "-CAkey", str(directory / "ca.key"), "-CAcreateserial", "-out", str(directory / f"{name}.crt"), "-days", "2", "-sha256", "-extensions", "v3_req", "-extfile", str(config)],
        ]
        for command in commands:
            subprocess.run(command, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30)
    for path in directory.glob("*.key"):
        path.chmod(0o600)


def nginx_config() -> str:
    return """map $http_upgrade $connection_upgrade { default upgrade; '' close; }
server {
  listen 8443 ssl; server_name platform.test;
  ssl_certificate /run/camera-tls/server.crt; ssl_certificate_key /run/camera-tls/server.key;
  ssl_protocols TLSv1.2 TLSv1.3;
  location / { proxy_set_header Host $host; proxy_set_header X-Forwarded-Proto https; proxy_pass http://camera-platform:8080; }
}
server {
  listen 8443 ssl; server_name media.test;
  ssl_certificate /run/camera-tls/server.crt; ssl_certificate_key /run/camera-tls/server.key;
  ssl_protocols TLSv1.2 TLSv1.3;
  location / { proxy_http_version 1.1; proxy_set_header Host $host; proxy_buffering off; proxy_request_buffering off; proxy_pass http://mediamtx:8889; }
}
"""


def signaling_nginx_config(server_name: str) -> str:
    return f"""map $http_upgrade $connection_upgrade {{ default upgrade; '' close; }}
server {{
  listen 8443 ssl; server_name {server_name};
  ssl_certificate /run/camera-tls/server.crt; ssl_certificate_key /run/camera-tls/server.key;
  ssl_protocols TLSv1.2 TLSv1.3;
  location / {{ proxy_http_version 1.1; proxy_set_header Host $host; proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection $connection_upgrade; proxy_read_timeout 1h; proxy_buffering off; proxy_pass http://camera-webrtc-server:8095; }}
}}
"""


def mediamtx_config(callback_secret: str) -> str:
    lines = [
        "logLevel: info", "api: yes", "apiAddress: :9997", "authMethod: http",
        f"authHTTPAddress: http://camera-platform:8080/internal/media/authorize?secret={callback_secret}",
        "rtsp: no", "rtmp: no", "hls: no", "srt: no", "moq: no", "webrtc: yes",
        "webrtcAddress: :8889", "webrtcLocalUDPAddress: :8189", "webrtcLocalTCPAddress: :8189",
        "webrtcIPsFromInterfaces: yes", "webrtcICEServers2: []",
        'webrtcAllowOrigins: ["https://platform.test:8443"]', "paths:",
        "  odm-camera-a:", "    source: publisher", "  odm-camera-b:", "    source: publisher", "",
    ]
    return "\n".join(lines)


def dotenv_value(value: str) -> str:
    if "'" in value or "\n" in value or "\r" in value:
        raise ValueError("unsafe generated Compose environment value")
    return "'" + value + "'"


def redact_sensitive(text: str, sensitive_values: list[str]) -> str:
    for value in sorted({item for item in sensitive_values if len(item) >= 16}, key=len, reverse=True):
        text = text.replace(value, "[REDACTED]")
    lines = [line.rstrip() for line in text.splitlines()]
    return "\n".join(lines) + ("\n" if text.endswith("\n") else "")


def agents_stopped_successfully(services: list[dict]) -> bool:
    expected = {"camera-agent-a", "camera-agent-b"}
    agents = [item for item in services if item.get("Service") in expected]
    names = [item.get("Service") for item in agents]
    return len(agents) == 2 and set(names) == expected and len(set(names)) == 2 and all(
        item.get("State", "").lower() == "exited" and item.get("ExitCode") == 0 for item in agents
    )


def sanitized_service_inventory(raw: str) -> str:
    """Keep only runtime state; omit project labels, host paths and bind sources."""
    parsed = json.loads(raw) if raw.lstrip().startswith("[") else [json.loads(line) for line in raw.splitlines() if line.strip()]
    safe = [{key: item[key] for key in ("Service", "State", "Health", "ExitCode") if key in item}
            for item in parsed if isinstance(item, dict)]
    return json.dumps(safe, indent=2, sort_keys=True) + "\n"


def sanitized_agent_inventory(items: list[dict]) -> list[dict]:
    return [{key: item[key] for key in ("Service", "State", "ExitCode") if key in item}
            for item in items if isinstance(item, dict)]


def compose_cmd(project: str, env_file: pathlib.Path, *args: str) -> list[str]:
    # Keep BuildKit and Compose work serial on the resource-limited engineering host.
    return ["docker", "compose", "--parallel", "1", "-p", project, "-f", str(COMPOSE), "--env-file", str(env_file), *args]


def build_runtime_images(project: str, env_file: pathlib.Path) -> None:
    for service in ("camera-platform", "camera-webrtc-server", "camera-agent-a", "camera-agent-b", "browser-test"):
        run(compose_cmd(project, env_file, "build", service), timeout=20 * 60)
    run(compose_cmd(project, env_file, "up", "-d", "--no-build", "--wait", "--wait-timeout", "300"), timeout=20 * 60)


def run(command: list[str], *, capture=False, check=True, timeout=60):
    return subprocess.run(command, check=check, text=True, stdout=subprocess.PIPE if capture else None, stderr=subprocess.STDOUT if capture else None, timeout=timeout)


def validate_certificate_mounts(config_output: str) -> dict[str, object]:
    config = json.loads(config_output)
    services = config.get("services", {})
    networks = config.get("networks", {})
    if not networks or any(network.get("internal") is not True for network in networks.values()):
        raise ValueError("every acceptance runtime network must be internal")
    for service_name, service in services.items():
        if service.get("ports"):
            raise ValueError(f"acceptance service {service_name} must not publish host ports")

    def mounts(service_name: str) -> list[dict]:
        return services.get(service_name, {}).get("volumes", [])

    platform_cert_sources = {
        volume.get("target"): pathlib.Path(str(volume.get("source", ""))).resolve()
        for volume in mounts("camera-platform")
    }
    leaf_cert_source = platform_cert_sources.get("/run/camera-tls/server.crt")
    if leaf_cert_source is None:
        raise ValueError("camera-platform server certificate mount is required")
    cert_directory = leaf_cert_source.parent
    tls_sources = {}
    for service_name in ("camera-platform", "tls-gateway", "signaling-gateway-a", "signaling-gateway-b"):
        service_mounts = {volume.get("target"): pathlib.Path(str(volume.get("source", ""))).resolve() for volume in mounts(service_name)}
        if not {"/run/camera-tls/server.crt", "/run/camera-tls/server.key"}.issubset(service_mounts):
            raise ValueError(f"{service_name} must receive only the TLS server certificate and key")
        tls_sources[service_name] = (service_mounts["/run/camera-tls/server.crt"], service_mounts["/run/camera-tls/server.key"])
    if len({pair[0] for pair in tls_sources.values()}) != len(tls_sources) or len({pair[1] for pair in tls_sources.values()}) != len(tls_sources):
        raise ValueError("each TLS service must receive its own leaf certificate and private key")
    agent_urls = [services.get(name, {}).get("environment", {}).get("SIGNALING_URL") for name in ("camera-agent-a", "camera-agent-b")]
    if not all(agent_urls) or agent_urls[0] == agent_urls[1]:
        raise ValueError("each camera agent must use an independent WSS interruption endpoint")
    browser_targets = {volume.get("target") for volume in mounts("browser-test")}
    if "/run/camera-tls/ca.crt" not in browser_targets or "/run/camera-tls/server.key" in browser_targets:
        raise ValueError("browser-test must receive the CA certificate only")
    for service_name in services:
        for volume in mounts(service_name):
            source = str(volume.get("source", ""))
            target = str(volume.get("target", ""))
            source_path = pathlib.Path(source).resolve()
            try:
                cert_directory.relative_to(source_path)
            except ValueError:
                pass
            else:
                raise ValueError(f"certificate directory or one of its parents must not be mounted into service {service_name}")
            if target in {"/run/camera-tls", "/run/camera-ca"}:
                raise ValueError(f"certificate material must be mounted as individual files, not a directory ({service_name})")
            if pathlib.Path(source).name == "ca.key" or target.endswith("/ca.key"):
                raise ValueError(f"CA signing key must remain on the host, not in service {service_name}")
            if source.endswith("docker.sock") or target.endswith("docker.sock"):
                raise ValueError("acceptance containers must not receive the Docker socket")
    return {"all_networks_internal": True, "published_host_ports": False, "docker_socket_mounted": False,
            "ca_signing_key_mounted": False, "distinct_tls_leaf_keys": len(tls_sources),
            "independent_camera_wss_endpoints": True}


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--evidence-dir", type=pathlib.Path)
    args = parser.parse_args()
    project = "camodm" + uuid.uuid4().hex[:12]
    evidence = args.evidence_dir or pathlib.Path(tempfile.gettempdir()) / f"{project}-evidence"
    evidence.mkdir(parents=True, exist_ok=False)
    evidence.chmod(0o700)
    temp = tempfile.TemporaryDirectory(prefix=f"{project}-")
    temp_dir = pathlib.Path(temp.name)
    cert_dir = temp_dir / "certs"
    cert_dir.mkdir(mode=0o700)
    env_path = None
    values = {}
    sensitive_values = []
    succeeded = False
    failure_output = ""
    try:
        write_certificate(cert_dir)
        nginx_path = temp_dir / "nginx.conf"
        nginx_path.write_text(nginx_config(), encoding="utf-8")
        signaling_a_path = temp_dir / "nginx-signaling-a.conf"
        signaling_a_path.write_text(signaling_nginx_config("signaling-a.test"), encoding="utf-8")
        signaling_b_path = temp_dir / "nginx-signaling-b.conf"
        signaling_b_path.write_text(signaling_nginx_config("signaling-b.test"), encoding="utf-8")
        mtx_path = temp_dir / "mediamtx.yml"
        enrollment_a, enrollment_b = secret(), secret()
        signal_a, signal_b = secret(), secret()
        control, operator, callback = secret(), secret(), secret()
        api_password, publisher_password = secret(), secret()
        api_user, publisher_user = "odm-api-" + secrets.token_hex(4), "odm-pub-" + secrets.token_hex(4)
        provisions = [
            {"device_id": "odm-device-a", "camera_id": "odm-camera-a", "enrollment_credential": enrollment_a, "allowed_commands": ["get_status", "get_capabilities", "start_stream", "stop_stream", "ping"]},
            {"device_id": "odm-device-b", "camera_id": "odm-camera-b", "enrollment_credential": enrollment_b, "allowed_commands": ["get_status", "get_capabilities", "start_stream", "stop_stream", "ping"]},
        ]
        catalog = [
            {"camera_id": "odm-camera-a", "model": "Generic Linux Mock Camera", "profile_id": "camprof_odm_emu_a"},
            {"camera_id": "odm-camera-b", "model": "Illustrative ODM Reference Mock Camera", "profile_id": "camprof_odm_emu_b"},
        ]
        mappings = [
            {"camera_id": "odm-camera-a", "camera_profile_id": "camprof_odm_emu_a", "path": "odm-camera-a", "allowed_demo_subscriber_ids": ["odm-fixture-a"]},
            {"camera_id": "odm-camera-b", "camera_profile_id": "camprof_odm_emu_b", "path": "odm-camera-b", "allowed_demo_subscriber_ids": ["odm-fixture-b"]},
        ]
        mtx_path.write_text(mediamtx_config(callback), encoding="utf-8")
        values = {
            "ODM_EMU_MEDIAMTX_CONFIG": str(mtx_path), "ODM_EMU_NGINX_CONFIG": str(nginx_path),
            "ODM_EMU_NGINX_SIGNALING_A": str(signaling_a_path),
            "ODM_EMU_NGINX_SIGNALING_B": str(signaling_b_path),
            "ODM_EMU_CERT_DIR": str(cert_dir), "ODM_EMU_EVIDENCE_DIR": str(evidence),
            "ODM_EMU_DEVICE_PROVISIONS_JSON": json.dumps(provisions, separators=(",", ":")),
            "ODM_EMU_AGENT_PROVISION_A": json.dumps(provisions[0], separators=(",", ":")),
            "ODM_EMU_AGENT_PROVISION_B": json.dumps(provisions[1], separators=(",", ":")),
            "ODM_EMU_SIGNALING_TOKENS_JSON": json.dumps({"odm-camera-a": signal_a, "odm-camera-b": signal_b}, separators=(",", ":")),
            "ODM_EMU_CAMERA_CATALOG_JSON": json.dumps(catalog, separators=(",", ":")),
            "ODM_EMU_MEDIA_MAPPINGS_JSON": json.dumps(mappings, separators=(",", ":")),
            "ODM_EMU_SIGNALING_TOKEN_A": signal_a, "ODM_EMU_SIGNALING_TOKEN_B": signal_b,
            "ODM_EMU_CONTROL_TOKEN": control, "ODM_EMU_OPERATOR_TOKEN": operator,
            "ODM_EMU_CALLBACK_SECRET": callback, "ODM_EMU_API_USERNAME": api_user,
            "ODM_EMU_API_PASSWORD": api_password, "ODM_EMU_PUBLISHER_USERNAME": publisher_user,
            "ODM_EMU_PUBLISHER_PASSWORD": publisher_password,
        }
        sensitive_values = [enrollment_a, enrollment_b, signal_a, signal_b, control, operator, callback,
                            api_password, publisher_password, api_user, publisher_user]
        env_path = temp_dir / "compose.env"
        env_path.write_text("".join(f"{key}={dotenv_value(value)}\n" for key, value in values.items()), encoding="utf-8")
        env_path.chmod(0o600)
        print(f"Compose project: {project}")
        print(f"Evidence directory: {evidence}")
        rendered_config = run(compose_cmd(project, env_path, "config", "--format", "json"), capture=True, timeout=60)
        security_summary = validate_certificate_mounts(rendered_config.stdout)
        (evidence / "compose-security.json").write_text(json.dumps(security_summary, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        # Compose's multi-service Bake graph can compile all Go services at once.
        # Build each declared service separately, then start only the already-built images.
        build_runtime_images(project, env_path)
        browser_command = compose_cmd(project, env_path, "exec", "-T", "browser-test", "python3", "/opt/camera-h264-test/run-camera-odm-emu-browser-acceptance.py", "--evidence-dir", "/evidence")
        browser_process = subprocess.Popen(browser_command, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        wss_request = evidence / "wss-interrupt.request"
        wss_done = evidence / "wss-interrupt.done"
        deadline = time.monotonic() + 9 * 60
        while browser_process.poll() is None and time.monotonic() < deadline:
            if wss_request.exists() and not wss_done.exists():
                run(compose_cmd(project, env_path, "restart", "signaling-gateway-a"), timeout=45)
                wss_done.write_text("restarted\n", encoding="utf-8")
            time.sleep(0.2)
        if browser_process.poll() is None:
            browser_process.terminate()
            try:
                browser_process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                browser_process.kill()
            browser_process.communicate(timeout=5)
            raise TimeoutError("browser acceptance exceeded its bounded runtime")
        browser_output = browser_process.communicate(timeout=5)[0]
        print(browser_output.strip())
        if browser_process.returncode != 0:
            raise subprocess.CalledProcessError(browser_process.returncode, browser_command, output=browser_output)
        # Graceful stop must close both SDK/encoder lifetimes before project teardown.
        run(compose_cmd(project, env_path, "stop", "camera-agent-a", "camera-agent-b"), timeout=60)
        stopped = run(compose_cmd(project, env_path, "ps", "--all", "--format", "json"), capture=True, timeout=30).stdout
        (evidence / "compose-stopped-services.json").write_text(sanitized_service_inventory(stopped), encoding="utf-8")
        agent_stopped = False
        try:
            parsed = json.loads(stopped) if stopped.lstrip().startswith("[") else [json.loads(line) for line in stopped.splitlines() if line.strip()]
            agent_services = [item for item in parsed if item.get("Service") in {"camera-agent-a", "camera-agent-b"}]
            agent_stopped = agents_stopped_successfully(agent_services)
        except (json.JSONDecodeError, AttributeError, TypeError):
            pass
        (evidence / "agents-stopped.json").write_text(json.dumps({"agents_exited": agent_stopped, "agent_services": sanitized_agent_inventory(agent_services if "agent_services" in locals() else [])}, indent=2) + "\n", encoding="utf-8")
        logs = run(compose_cmd(project, env_path, "logs", "--no-color", "camera-agent-a", "camera-agent-b"), capture=True, check=False, timeout=30).stdout or ""
        logs = redact_sensitive(logs, sensitive_values)
        (evidence / "agent-logs.redacted.txt").write_text(logs, encoding="utf-8")
        if any(len(value) >= 16 and value in logs for value in sensitive_values):
            raise RuntimeError("agent log evidence contains a generated secret")
        if not agent_stopped:
            raise RuntimeError("both agent containers did not reach an exited state after graceful stop")
        (evidence / "runner-result.json").write_text(json.dumps({"project": project, "result": "PASS", "external_ports_published": False, "runtime_networks_internal": True, "docker_socket_mounted": False, "ca_signing_key_mounted": False}, indent=2) + "\n", encoding="utf-8")
        succeeded = True
    except Exception as exc:
        print(f"Harness failed: {type(exc).__name__}; see evidence directory and disposable Compose status")
        if isinstance(exc, subprocess.CalledProcessError):
            failure_output = exc.stdout or ""
        elif isinstance(exc, subprocess.TimeoutExpired):
            captured = exc.stdout or ""
            failure_output = captured.decode("utf-8", "replace") if isinstance(captured, bytes) else captured
        if env_path and env_path.exists():
            try:
                # Preserve task-owned agents' graceful shutdown and log evidence on failures too.
                run(compose_cmd(project, env_path, "stop", "camera-agent-a", "camera-agent-b"),
                    capture=True, check=False, timeout=60)
                stopped = run(compose_cmd(project, env_path, "ps", "--all", "--format", "json"),
                              capture=True, check=False, timeout=30).stdout or "[]"
                (evidence / "compose-stopped-services.json").write_text(sanitized_service_inventory(stopped), encoding="utf-8")
                try:
                    parsed = json.loads(stopped) if stopped.lstrip().startswith("[") else [json.loads(line) for line in stopped.splitlines() if line.strip()]
                    agent_services = [item for item in parsed if item.get("Service") in {"camera-agent-a", "camera-agent-b"}]
                    agents_stopped = agents_stopped_successfully(agent_services)
                except (json.JSONDecodeError, AttributeError, TypeError):
                    agent_services, agents_stopped = [], False
                (evidence / "agents-stopped.json").write_text(json.dumps({"agents_exited": agents_stopped, "agent_services": sanitized_agent_inventory(agent_services)}, indent=2) + "\n", encoding="utf-8")
                agent_logs = run(compose_cmd(project, env_path, "logs", "--no-color", "camera-agent-a", "camera-agent-b"), capture=True, check=False, timeout=30).stdout or ""
                agent_logs = redact_sensitive(agent_logs, sensitive_values)
                (evidence / "agent-logs.redacted.txt").write_text(agent_logs, encoding="utf-8")
                status = run(compose_cmd(project, env_path, "ps", "--format", "json"), capture=True, check=False, timeout=30)
                (evidence / "compose-status.json").write_text(sanitized_service_inventory(status.stdout or "[]\n"), encoding="utf-8")
                logs = run(compose_cmd(project, env_path, "logs", "--no-color", "--tail", "100"), capture=True, check=False, timeout=30)
                sanitized = logs.stdout or ""
                sanitized = redact_sensitive(sanitized, sensitive_values)
                (evidence / "compose-logs.redacted.txt").write_text(sanitized, encoding="utf-8")
                failure_output = redact_sensitive(failure_output, sensitive_values)
                (evidence / "browser-failure.redacted.txt").write_text(failure_output, encoding="utf-8")
            except Exception:
                pass
    finally:
        if env_path and env_path.exists():
            try:
                run(compose_cmd(project, env_path, "down", "--volumes", "--remove-orphans"), check=False, timeout=120)
            except (subprocess.TimeoutExpired, OSError):
                print("Compose teardown command timed out or could not run; checking for remaining resources")
        temp.cleanup()
    try:
        containers = run(["docker", "ps", "-aq", "--filter", f"label=com.docker.compose.project={project}"], capture=True, check=False, timeout=30).stdout.strip()
        networks = run(["docker", "network", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"], capture=True, check=False, timeout=30).stdout.strip()
    except (subprocess.TimeoutExpired, OSError):
        containers, networks = None, None
    log_evidence = (evidence / "agent-logs.redacted.txt").read_text() if (evidence / "agent-logs.redacted.txt").exists() else ""
    cleanup = {"containers_removed": containers == "", "networks_removed": networks == "", "cleanup_check_complete": containers is not None and networks is not None, "published_ports": False, "credentials_and_certificates_removed": not temp_dir.exists(), "agents_stopped_before_teardown": (evidence / "agents-stopped.json").exists() and json.loads((evidence / "agents-stopped.json").read_text()).get("agents_exited") is True, "agent_logs_secret_scan_clear": (evidence / "agent-logs.redacted.txt").exists() and not any(len(value) >= 16 and value in log_evidence for value in sensitive_values)}
    (evidence / "cleanup.json").write_text(json.dumps(cleanup, indent=2) + "\n", encoding="utf-8")
    if containers != "" or networks != "":
        print("Cleanup verification failed; disposable Compose resources remain")
        return 1
    cleanup_ok = cleanup["containers_removed"] and cleanup["networks_removed"] and cleanup["cleanup_check_complete"] and cleanup["credentials_and_certificates_removed"] and cleanup["agents_stopped_before_teardown"] and cleanup["agent_logs_secret_scan_clear"] and not cleanup["published_ports"]
    if succeeded and cleanup_ok:
        acceptance_path = evidence / "full-acceptance.json"
        acceptance = json.loads(acceptance_path.read_text(encoding="utf-8"))
        acceptance["checks"]["gate_e_integrated_cleanup"] = {"result": "PASS", **cleanup, "agent_processes": "gracefully exited", "mock_sdk_encoder_stop": "commanded before exit; shutdown covered by existing SDK lifecycle tests"}
        acceptance_path.write_text(json.dumps(acceptance, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    if not succeeded or not cleanup_ok:
        return 1
    print(f"Cleanup verified; evidence retained at {evidence}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
