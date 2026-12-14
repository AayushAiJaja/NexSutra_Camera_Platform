#!/usr/bin/env python3
"""Prepare, run, inspect and remove the isolated manual subscriber lab."""

from __future__ import annotations

import argparse
import base64
import hashlib
import ipaddress
import json
import os
import pathlib
import secrets
import shutil
import socket
import subprocess
import sys
import time

ROOT = pathlib.Path(__file__).resolve().parents[1]
COMPOSE_FILES = (
    ROOT / "docker-compose.camera.yml",
    ROOT / "simulators/mobile-client/fixtures/compose.acceptance.yml",
    ROOT / "simulators/mobile-client/fixtures/compose.odm.acceptance.yml",
    ROOT / "simulators/mobile-client/fixtures/compose.manual-subscriber.yml",
)
ALLOWLIST = {
    "camera-platform", "camera-webrtc-server", "mediamtx", "subscriber-dashboard",
    "subscriber-edge", "mediamtx-edge", "authentik-server", "authentik-worker", "authentik-gateway",
    "authentik-postgres", "authentik-redis", "camera-postgres", "acceptance-provisioner",
    "odm-agent-a", "odm-agent-b",
}
INFRASTRUCTURE = [
    "camera-postgres", "authentik-postgres", "authentik-redis", "authentik-server",
    "authentik-worker", "camera-webrtc-server", "mediamtx", "camera-platform",
    "authentik-gateway", "subscriber-dashboard", "subscriber-edge", "mediamtx-edge",
]
EDGE_PORTS = {
    (18443, 443, "tcp"), (18444, 18444, "tcp"), (18445, 443, "tcp"),
    (18189, 18189, "udp"), (18189, 18189, "tcp"),
}
FORBIDDEN = {
    "virtual-camera", "virtual-camera-lab", "camera-device-agent",
    "acceptance-browser", "acceptance-go-tests",
}


def fail(message: str) -> "NoReturn":
    raise RuntimeError(message)


def redact_compose_text(text: str, env_path: pathlib.Path) -> str:
    try:
        for line in env_path.read_text(encoding="utf-8").splitlines():
            key, _, encoded = line.partition("=")
            try:
                value = json.loads(encoded)
            except json.JSONDecodeError:
                value = encoded
            if isinstance(value, str) and len(value) >= 8:
                text = text.replace(value, "[redacted]")
    except OSError:
        pass
    return text


def run(command: list[str], *, capture: bool = False, timeout: int = 60,
        cwd: pathlib.Path | None = None) -> subprocess.CompletedProcess:
    try:
        return subprocess.run(command, check=True, text=True, stdout=subprocess.PIPE if capture else subprocess.DEVNULL,
                              stderr=subprocess.STDOUT if capture else subprocess.DEVNULL, timeout=timeout, cwd=cwd)
    except subprocess.CalledProcessError as exc:
        detail = ""
        if capture and isinstance(exc.stdout, str):
            import re
            names = sorted(set(re.findall(r'The "([A-Z][A-Z0-9_]+)" variable is not set', exc.stdout)))
            if names:
                detail = "; unresolved configuration keys: " + ", ".join(names[:20])
            else:
                sanitized = exc.stdout
                if "--env-file" in command:
                    env_path = pathlib.Path(command[command.index("--env-file") + 1])
                    sanitized = redact_compose_text(sanitized, env_path)
                useful = [line.strip() for line in sanitized.splitlines()
                          if any(word in line.lower() for word in ("error", "invalid", "unsupported", "must", "failed", "cannot", "could not"))]
                lines = useful or [line.strip() for line in sanitized.splitlines() if line.strip()]
                if lines:
                    detail = "; " + " | ".join(lines[:4])[:600]
        label = " ".join(command[:3])
        if command[:2] == ["docker", "compose"]:
            label = "docker compose " + next((item for item in command if item in {"config", "network", "ps", "build", "up", "run", "down"}), "operation")
        fail(f"{label} operation failed (exit {exc.returncode}){detail}")
    except (OSError, subprocess.TimeoutExpired) as exc:
        fail(f"{command[0]} operation unavailable ({type(exc).__name__})")


def project_root() -> pathlib.Path:
    return ROOT.resolve()


def require_clean_source(expected_commit: str | None = None) -> str:
    status = run(["git", "status", "--porcelain", "--untracked-files=all"], capture=True, cwd=project_root()).stdout
    commit = run(["git", "rev-parse", "HEAD"], capture=True, cwd=project_root()).stdout.strip()
    if status:
        fail("source worktree must be clean before preparing or building the manual lab")
    if expected_commit is not None and commit != expected_commit:
        fail("source commit changed after the manual lab was prepared")
    return commit


def validate_runtime(path: pathlib.Path, *, require_manifest: bool) -> tuple[pathlib.Path, dict | None]:
    if not path.is_absolute():
        fail("runtime directory must be an absolute path")
    if path.is_symlink():
        fail("runtime directory cannot be a symbolic link")
    resolved = path.resolve(strict=False)
    try:
        resolved.relative_to(project_root())
    except ValueError:
        pass
    else:
        fail("runtime directory must be outside the product repository")
    if resolved == pathlib.Path(resolved.anchor):
        fail("runtime directory cannot be a filesystem root")
    manifest_path = resolved / "manifest.json"
    if require_manifest:
        if resolved.is_symlink() or not resolved.is_dir() or not manifest_path.is_file() or manifest_path.is_symlink():
            fail("runtime directory is not a prepared task-owned directory")
        info = resolved.stat()
        if info.st_uid != os.getuid() or info.st_mode & 0o077:
            fail("runtime directory permissions are broader than 0700")
        try:
            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            fail("runtime manifest is unavailable")
        if manifest.get("schema") != 1 or manifest.get("runtime_dir") != str(resolved):
            fail("runtime ownership marker does not match this directory")
        return resolved, manifest
    if resolved.exists():
        fail("runtime directory already exists; refusing to reuse or overwrite it")
    resolved.parent.mkdir(parents=True, exist_ok=True)
    resolved.mkdir(mode=0o700)
    return resolved, None


def secret() -> str:
    return secrets.token_urlsafe(36)


def compose_env_value(value: str) -> str:
    return json.dumps(value, ensure_ascii=True)


def write_private(path: pathlib.Path, data: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    temporary = path.with_name(path.name + ".tmp")
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        stream.write(data)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)
    path.chmod(0o600)


def write_certificate(certs: pathlib.Path, project: str) -> str:
    certs.mkdir(mode=0o700, exist_ok=True)
    ca_key, ca_cert = certs / "ca.key", certs / "ca.crt"
    config = certs / "ca.cnf"
    config.write_text(f"""[req]
distinguished_name=dn
prompt=no
x509_extensions=v3_ca
[dn]
CN=NexSutra subscriber lab {project} CA
[v3_ca]
basicConstraints=critical,CA:TRUE
keyUsage=critical,keyCertSign,cRLSign
subjectKeyIdentifier=hash
""", encoding="utf-8")
    commands = [
        ["openssl", "genrsa", "-out", str(ca_key), "2048"],
        ["openssl", "req", "-x509", "-new", "-nodes", "-key", str(ca_key), "-sha256", "-days", "2",
         "-config", str(config), "-out", str(ca_cert)],
    ]
    for command in commands:
        run(command, timeout=30)
    profiles = {
        "authentik-tls/server": ["authentik.test"],
        "subscriber-tls/server": ["subscriber.test"],
        "mediamtx-tls/server": ["mediamtx.test"],
        "device-tls/device": ["camera-platform", "camera-platform-control"],
        "camera-webrtc-tls/camera-webrtc": ["camera-webrtc-server"],
    }
    for base, names in profiles.items():
        leaf_dir = certs / pathlib.Path(base).parent
        leaf_dir.mkdir(mode=0o700, exist_ok=True)
        stem = pathlib.Path(base).name
        san_lines = "\n".join(f"DNS.{n}={name}" for n, name in enumerate(names, 1))
        leaf_config = leaf_dir / f"{stem}.cnf"
        leaf_config.write_text(f"""[req]
distinguished_name=dn
prompt=no
req_extensions=v3_req
[dn]
CN={names[0]}
[v3_req]
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=@alt_names
[alt_names]
{san_lines}
""", encoding="utf-8")
        key, csr, crt = leaf_dir / f"{stem}.key", leaf_dir / f"{stem}.csr", leaf_dir / f"{stem}.crt"
        for command in (
            ["openssl", "genrsa", "-out", str(key), "2048"],
            ["openssl", "req", "-new", "-key", str(key), "-out", str(csr), "-config", str(leaf_config)],
            ["openssl", "x509", "-req", "-in", str(csr), "-CA", str(ca_cert), "-CAkey", str(ca_key),
             "-CAcreateserial", "-out", str(crt), "-days", "2", "-sha256", "-extensions", "v3_req", "-extfile", str(leaf_config)],
        ):
            run(command, timeout=30)
        key.chmod(0o600)
        csr.unlink(missing_ok=True)
    ca_key.chmod(0o600)
    (certs / "authentik-ca.pem").write_bytes(ca_cert.read_bytes())
    (certs / "authentik-ca.pem").chmod(0o600)
    fingerprint = run(["openssl", "x509", "-in", str(ca_cert), "-noout", "-fingerprint", "-sha256"], capture=True).stdout.strip()
    return fingerprint.split("=", 1)[-1].replace(":", "").lower()


def choose_control_subnet() -> tuple[str, str]:
    listed = run(["docker", "network", "ls", "--format", "{{.ID}}"], capture=True).stdout.split()
    used = []
    if listed:
        raw = run(["docker", "network", "inspect", *listed], capture=True, timeout=45).stdout
        try:
            for item in json.loads(raw):
                for config in (item.get("IPAM", {}).get("Config") or []):
                    if config.get("Subnet"):
                        used.append(ipaddress.ip_network(config["Subnet"], strict=False))
        except (json.JSONDecodeError, ValueError, TypeError):
            fail("could not establish non-overlapping Docker network ranges")
    # Docker's default bridge allocator can reserve a broader 172.16/12 pool
    # after this preflight, even when current inspect output shows no overlap.
    # Use a checked, less-common RFC1918 /24 outside that default pool.
    for third in range(240, 255):
        network = ipaddress.ip_network(f"10.253.{third}.0/24")
        if all(not network.overlaps(other) for other in used):
            return str(network), str(network.network_address + 10)
    fail("no unused isolated Docker control subnet is available")


def make_mediamtx_config(callback: str) -> str:
    return "\n".join((
        "logLevel: info", "api: yes", "apiAddress: :9997", "authMethod: http",
        f"authHTTPAddress: http://camera-platform:8080/internal/media/authorize?secret={callback}",
        "rtsp: no", "rtmp: no", "hls: no", "srt: no", "moq: no", "webrtc: yes",
        "webrtcAddress: :8889", "webrtcLocalUDPAddress: :18189", "webrtcLocalTCPAddress: :18189",
        "webrtcIPsFromInterfaces: no", 'webrtcAdditionalHosts: ["127.0.0.1"]',
        'webrtcAllowOrigins: ["https://mediamtx.test:18445"]', "webrtcICEServers2: []", "paths:",
        "  odm-camera-a:", "    source: publisher", "  odm-camera-b:", "    source: publisher", "",
    ))


def make_env(runtime: pathlib.Path, project: str, subnet: str, provisioner_ip: str) -> dict[str, str]:
    state = runtime / "runtime"
    evidence = runtime / "evidence"
    credentials = runtime / "credentials"
    for item in (state, evidence, credentials, state / "device-tls"):
        item.mkdir(mode=0o700, parents=True, exist_ok=True)
    for agent in ("a", "b"):
        placeholder = credentials / f"odm-agent-{agent}.env"
        if not placeholder.exists():
            write_private(placeholder, "# Provisioned with fresh per-run device credentials.\n")
    sim_videos = state / "empty-sim-video-dir"
    sim_videos.mkdir(mode=0o700)
    oidc_issuer = "https://authentik.test:18444/application/o/subpilot-acceptance/"
    ui_origin = "https://subscriber.test:18443"
    media_origin = "https://mediamtx.test:18445"
    client_id = "subpilot-manual-" + secrets.token_hex(5)
    camera_data = [
        {"camera_id": "TM-CAM-9001", "model": "Generic Linux Mock Camera", "profile_id": "camprof_odm_emu_a"},
        {"camera_id": "TM-CAM-9002", "model": "Illustrative ODM Reference Mock Camera", "profile_id": "camprof_odm_emu_b"},
    ]
    principal_maps = [
        {"issuer": oidc_issuer, "subject": "subpilot-05", "principal_id": "subpilot-05", "tenant_id": "tenant-odm-01", "camera_ids": ["TM-CAM-9001"]},
        {"issuer": oidc_issuer, "subject": "subpilot-06", "principal_id": "subpilot-06", "tenant_id": "tenant-odm-02", "camera_ids": ["TM-CAM-9002"]},
    ]
    media_maps = [
        {"camera_profile_id": "camprof_odm_emu_a", "camera_id": "TM-CAM-9001", "path": "odm-camera-a", "allowed_demo_subscriber_ids": ["subpilot-05"]},
        {"camera_profile_id": "camprof_odm_emu_b", "camera_id": "TM-CAM-9002", "path": "odm-camera-b", "allowed_demo_subscriber_ids": ["subpilot-06"]},
    ]
    token_a, token_b = secret(), secret()
    observer_username, observer_password = "observer-" + secrets.token_hex(5), secret()
    publisher_username, publisher_password = "publisher-" + secrets.token_hex(5), secret()
    callback_secret = secret()
    (state / "mediamtx.yml").write_text(make_mediamtx_config(callback_secret), encoding="utf-8")
    (state / "mediamtx.yml").chmod(0o600)
    password_names = {f"SUBPILOT_USER_{n}_PASSWORD": secret() for n in range(1, 7)}
    env: dict[str, str] = {
        "SUBPILOT_REPO_ROOT": str(ROOT),
        "SIM01_ACCEPTANCE_PROJECT": project,
        "SIM01_ACCEPTANCE_HOST_UID": str(os.getuid()),
        "SIM01_ACCEPTANCE_HOST_GID": str(os.getgid()),
        "SIM01_ACCEPTANCE_RUNTIME_DIR": str(state),
        "SIM01_ACCEPTANCE_EVIDENCE_DIR": str(evidence),
        "SIM01_ACCEPTANCE_CREDENTIALS_DIR": str(credentials),
        "SIM01_ACCEPTANCE_CAMERA_CONTROL_SUBNET": subnet,
        "SIM01_ACCEPTANCE_PROVISIONER_IP": provisioner_ip,
        "SIM_VIDEOS_HOST_DIR": str(sim_videos),
        "SIM01_UI_ORIGIN": ui_origin,
        "SIM01_AUTHENTIK_ISSUER": oidc_issuer,
        "SIM01_AUTHENTIK_GATEWAY_PORT": "18444",
        "SIM01_OIDC_REDIRECT_URI": ui_origin + "/auth/callback",
        "SIM01_MEDIAMTX_ORIGIN": media_origin,
        "SIM01_ACCEPTANCE_TLS_SPKI_HASHES": "",
        "SIM01_OIDC_USERS_JSON": "{}",
        "SIM01_CLIENTS_JSON": "[]",
        "SIM01_FOUR_FEED_ONLY": "0",
        "SIM01_ODM_CLIENTS_JSON": "[]",
        "SIM01_SOURCE_SHA": run(["git", "rev-parse", "HEAD"], capture=True, cwd=project_root()).stdout.strip(),
        "SIM01_SOURCE_FINGERPRINT": "manual-subscriber-lab",
        "SIM01_RUN_ID": project,
        "ODM_ACCEPTANCE_SPEC_VERSION": "manual-v1",
        "ODM_HARNESS_SPEC_VERSION": "manual-v1",
        "ODM_ACCEPTANCE_SLICE_SPEC": "manual subscriber lab",
        "ODM_ACCEPTANCE_SLICE_SPEC_VERSION": "manual-v1",
        "ODM_INTEGRITY_SCHEMA_VERSION": "manual-v1",
        "SIM01_MEDIAMTX_OBSERVER_USERNAME": observer_username,
        "SIM01_MEDIAMTX_OBSERVER_PASSWORD": observer_password,
        "SIM01_MEDIAMTX_API": "http://mediamtx:9997",
        "MEDIAMTX_API_USERNAME": observer_username,
        "MEDIAMTX_API_PASSWORD": observer_password,
        "SUBPILOT_MEDIAMTX_PUBLISHER_USERNAME": publisher_username,
        "SUBPILOT_MEDIAMTX_PUBLISHER_PASSWORD": publisher_password,
        "MEDIAMTX_PUBLISHER_USERNAME": publisher_username,
        "MEDIAMTX_PUBLISHER_PASSWORD": publisher_password,
        "MEDIAMTX_AUTH_CALLBACK_SECRET": callback_secret,
        "SUBPILOT_MEDIAMTX_CALLBACK_SECRET": callback_secret,
        "CAMERA_CONTROL_TOKEN": secret(),
        "ODM_CAMERA_AUTH_TOKEN_A": token_a,
        "ODM_CAMERA_AUTH_TOKEN_B": token_b,
        "ODM_CAMERA_AUTH_TOKENS_JSON": json.dumps({"TM-CAM-9001": token_a, "TM-CAM-9002": token_b}, separators=(",", ":")),
        "ODM_CAMERA_MEDIA_PATHS": "TM-CAM-9001=odm-camera-a,TM-CAM-9002=odm-camera-b",
        "ODM_EMU_CAMERA_CATALOG_JSON": json.dumps(camera_data, separators=(",", ":")),
        "SUBPILOT_OIDC_CLIENT_ID": client_id,
        "SUBPILOT_OIDC_CLIENT_SECRET": secret(),
        "SUBPILOT_OIDC_MAPPINGS_JSON": json.dumps(principal_maps, separators=(",", ":")),
        "SUBPILOT_MEDIA_SESSION_MAPPINGS_JSON": json.dumps(media_maps, separators=(",", ":")),
        "SUBPILOT_BFF_SESSION_KEY": base64.b64encode(secrets.token_bytes(32)).decode(),
        "SUBPILOT_DEVICE_ADMIN_TOKEN": secret(),
        "SUBPILOT_DEVICE_OPERATOR_TOKEN": secret(),
        "SUBPILOT_MEDIAMTX_CALLBACK_SECRET": callback_secret,
        "SUBPILOT_CAMERA_DATABASE_PASSWORD": secret(),
        "SUBPILOT_AUTHENTIK_DATABASE_PASSWORD": secret(),
        "SUBPILOT_AUTHENTIK_SECRET_KEY": secret() + secret(),
        "SUBPILOT_AUTHENTIK_BOOTSTRAP_PASSWORD": secret(),
        "SUBPILOT_AUTHENTIK_BOOTSTRAP_TOKEN": secret(),
        "SIM01_ACCEPTANCE_OUTPUT_FILE": "/runtime/odm-claim-secrets.json",
        "SIM01_DEVICE_CREDENTIALS_FILE": "/device-credentials/odm-device-credentials.json",
        "ODM_AGENT_A_ENV_FILE": "/device-credentials/odm-agent-a.env",
        "ODM_AGENT_B_ENV_FILE": "/device-credentials/odm-agent-b.env",
    }
    env.update(password_names)
    # Keep Authentik admin access transient: provision.py revokes the bootstrap
    # API token after configuring the synthetic OIDC provider and user accounts.
    env_path = runtime / "runtime" / "compose.env"
    write_private(env_path, "".join(f"{key}={compose_env_value(value)}\n" for key, value in env.items()))
    users_path = runtime / "credentials" / "synthetic-users.json"
    write_private(users_path, json.dumps({f"subpilot-0{n}": password_names[f"SUBPILOT_USER_{n}_PASSWORD"] for n in range(5, 7)}, indent=2) + "\n")
    return env


def compose_command(manifest: dict, *args: str) -> list[str]:
    return ["docker", "compose", "--parallel", "1", "-p", manifest["project"],
            *[item for file in COMPOSE_FILES for item in ("-f", str(file))],
            "--env-file", manifest["env_file"], *args]


def validate_resolved_config(manifest: dict) -> dict:
    result = run(compose_command(manifest, "config", "--format", "json"), capture=True, timeout=90)
    config_path = pathlib.Path(manifest["runtime_dir"]) / "evidence" / "compose-resolved.private.json"
    write_private(config_path, result.stdout)
    try:
        config = json.loads(result.stdout)
    except json.JSONDecodeError:
        fail("resolved Compose configuration is invalid")
    services = config.get("services") or {}
    if not ALLOWLIST.issubset(services):
        fail("resolved Compose configuration is missing an approved lab service")
    if set(services) & FORBIDDEN:
        # These services may be present only with a non-default profile; they
        # must not be in the actual dependency closure or explicit up list.
        for name in set(services) & FORBIDDEN:
            profiles = services[name].get("profiles", [])
            if not profiles:
                fail("a contained or automated service is active in the default Compose graph")
    closure: set[str] = set()
    visiting = list(ALLOWLIST)
    while visiting:
        name = visiting.pop()
        if name in closure:
            continue
        if name not in ALLOWLIST:
            fail("an unapproved service is required by the manual lab")
        closure.add(name)
        deps = services[name].get("depends_on") or {}
        visiting.extend(deps.keys())
    if closure != ALLOWLIST:
        fail("manual service dependency closure differs from the published allowlist")
    expected_labels = {
        "com.nexsutra.task": "NEX-CAM-SUBSCRIBER-RECOVERY-001",
        "com.nexsutra.run-id": manifest["project"],
    }
    for name in ALLOWLIST:
        service = services[name]
        if service.get("labels", {}) != expected_labels:
            fail("manual service ownership labels are incomplete")
        if service.get("privileged") or service.get("network_mode") == "host" or service.get("pid") == "host" or service.get("ipc") == "host":
            fail("host-level container isolation is not permitted")
        if service.get("devices") or service.get("cap_add"):
            fail("manual service requests host devices or added capabilities")
        if name in {"odm-agent-a", "odm-agent-b"} and (service.get("build") or {}).get("target") != "acceptance":
            fail("manual mock-SDK camera agents must use the approved acceptance image target")
        for mount in service.get("volumes", []) or []:
            if mount.get("type") != "bind":
                continue
            source = pathlib.Path(mount.get("source", "")).resolve(strict=False)
            if str(source) in ("/var/run/docker.sock", "/run/docker.sock"):
                fail("Docker socket mounts are not permitted")
            if source.is_relative_to(project_root()):
                if not mount.get("read_only"):
                    fail("repository bind mounts must be read-only")
            elif not source.is_relative_to(pathlib.Path(manifest["runtime_dir"])):
                fail("manual bind mount source is outside the repository and task runtime")
    ports = []
    for name in ALLOWLIST:
        for port in services[name].get("ports", []) or []:
            target = port.get("published")
            ip = port.get("host_ip")
            if ip != "127.0.0.1" or target is None:
                fail("manual service has a non-loopback or dynamic host port")
            ports.append((int(target), int(port.get("target")), port.get("protocol", "tcp")))
    if set(ports) != EDGE_PORTS or len(ports) != len(EDGE_PORTS):
        fail("published host ports differ from the approved loopback edge and ICE set")
    networks = config.get("networks") or {}
    attached = {network for name in ALLOWLIST for network in (services[name].get("networks") or {})}
    if not attached or any(not networks.get(name, {}).get("internal", False) for name in attached):
        fail("manual runtime networks are not all internal")
    for name in attached:
        if networks[name].get("external") or networks[name].get("labels", {}) != expected_labels:
            fail("manual runtime network is external or lacks task ownership labels")
    for name, volume in (config.get("volumes") or {}).items():
        if volume.get("external") or volume.get("labels", {}) != expected_labels:
            fail("manual runtime volume is external or lacks task ownership labels")
    if "VIRTUAL_CAMERA_LAB_URL" not in services["camera-platform"].get("environment", {}):
        fail("contained VirtualCamera adapter URL is not explicitly neutralized")
    if services["camera-platform"]["environment"]["VIRTUAL_CAMERA_LAB_URL"] not in ("", None):
        fail("contained VirtualCamera adapter URL is not empty")
    return {"result": "PASS", "source_commit": manifest["source_sha"],
            "compose_model_sha256": hashlib.sha256(result.stdout.encode("utf-8")).hexdigest(),
            "allowlist": sorted(ALLOWLIST), "dependency_closure": sorted(closure),
            "forbidden_profile_services": sorted(set(services) & FORBIDDEN),
            "published_loopback_ports": sorted([item[0] for item in ports]), "networks_internal": True,
            "published_loopback_bindings": [
                {"host_ip": "127.0.0.1", "host_port": host, "container_port": target, "protocol": protocol}
                for host, target, protocol in sorted(ports)
            ],
            "virtual_camera_lab_url_empty": True}


def verify_certificates(runtime: pathlib.Path) -> None:
    cert_dir = runtime / "runtime"
    ca = cert_dir / "ca.crt"
    profiles = {
        "authentik-tls/server.crt": "authentik.test",
        "subscriber-tls/server.crt": "subscriber.test",
        "mediamtx-tls/server.crt": "mediamtx.test",
        "device-tls/device.crt": "camera-platform-control",
        "camera-webrtc-tls/camera-webrtc.crt": "camera-webrtc-server",
    }
    for relative, hostname in profiles.items():
        cert = cert_dir / relative
        result = run(["openssl", "verify", "-CAfile", str(ca), "-verify_hostname", hostname, str(cert)], capture=True)
        if result.returncode != 0:
            fail("generated lab certificate SAN or issuer validation failed")


def check_host_ports_available() -> None:
    for port in sorted({item[0] for item in EDGE_PORTS}):
        for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
            probe = socket.socket(socket.AF_INET, kind)
            try:
                probe.bind(("127.0.0.1", port))
            except OSError:
                fail(f"required loopback host port {port} is already in use")
            finally:
                probe.close()


def inventory(manifest: dict, *, all_services: bool = True) -> list[dict]:
    args = ["ps", "--format", "json"]
    if all_services:
        args.insert(1, "--all")
    raw = run(compose_command(manifest, *args), capture=True, timeout=30).stdout
    items = []
    for line in raw.splitlines():
        if not line.strip():
            continue
        try:
            value = json.loads(line)
        except json.JSONDecodeError:
            continue
        items.append({key: value[key] for key in ("Service", "State", "Health", "ExitCode") if key in value})
    return items


def prepare(path: pathlib.Path) -> int:
    runtime, _ = validate_runtime(path, require_manifest=False)
    try:
        source_commit = require_clean_source()
        check_host_ports_available()
        project = "subpilot-" + secrets.token_hex(5)
        subnet, provisioner_ip = choose_control_subnet()
        (runtime / "runtime").mkdir(mode=0o700)
        fingerprint = write_certificate(runtime / "runtime", project)
        env = make_env(runtime, project, subnet, provisioner_ip)
        manifest = {
            "schema": 1, "project": project, "runtime_dir": str(runtime),
            "env_file": str(runtime / "runtime" / "compose.env"),
            "source_sha": env["SIM01_SOURCE_SHA"], "created_utc": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "ca_sha256": fingerprint, "ca_cert": str(runtime / "runtime" / "ca.crt"),
            "control_subnet": subnet, "provisioner_ip": provisioner_ip,
            "urls": {"subscriber": "https://subscriber.test:18443", "authentik": "https://authentik.test:18444",
                     "mediamtx": "https://mediamtx.test:18445"},
        }
        write_private(runtime / "manifest.json", json.dumps(manifest, indent=2, sort_keys=True) + "\n")
        verify_certificates(runtime)
        resolved = validate_resolved_config(manifest)
        write_private(runtime / "evidence" / "compose-security.json", json.dumps(resolved, indent=2, sort_keys=True) + "\n")
        print(f"Prepared isolated lab project {project}; source {source_commit}")
        print(f"Private synthetic login/claim inputs: {runtime / 'credentials' / 'synthetic-users.json'} (claim proofs appear after up)")
        print(f"Private lab CA: {manifest['ca_cert']} (SHA-256 {fingerprint})")
        print(f"If separately approved for login-Keychain trust, its unique certificate label is: NexSutra subscriber lab {project} CA")
        return 0
    except Exception:
        # prepare has not started Compose resources; remove only the newly created path.
        shutil.rmtree(runtime, ignore_errors=True)
        raise


def open_manifest(path: pathlib.Path) -> tuple[pathlib.Path, dict]:
    runtime, manifest = validate_runtime(path, require_manifest=True)
    import re
    if not re.fullmatch(r"subpilot-[a-f0-9]{10}", str(manifest.get("project", ""))):
        fail("runtime project identity is invalid")
    expected_env = runtime / "runtime" / "compose.env"
    if manifest.get("env_file") != str(expected_env) or not expected_env.is_file() or expected_env.is_symlink():
        fail("runtime Compose environment path does not belong to this task directory")
    if manifest.get("ca_cert") != str(runtime / "runtime" / "ca.crt"):
        fail("runtime certificate path does not belong to this task directory")
    return runtime, manifest


def up(path: pathlib.Path) -> int:
    runtime, manifest = open_manifest(path)
    require_clean_source(manifest["source_sha"])
    validate_resolved_config(manifest)
    try:
        for service in ("camera-platform", "camera-webrtc-server", "odm-agent-a", "odm-agent-b"):
            run(compose_command(manifest, "build", "--pull=false", service), timeout=20 * 60)
        run(compose_command(manifest, "up", "-d", "--no-build", "--wait", "--wait-timeout", "240", *INFRASTRUCTURE),
            capture=True, timeout=8 * 60)
        run(compose_command(manifest, "run", "--rm", "--no-deps", "acceptance-provisioner"), timeout=6 * 60)
        run(compose_command(manifest, "up", "-d", "--no-build", "--wait", "--wait-timeout", "120", "odm-agent-a", "odm-agent-b"), timeout=4 * 60)
        source_claims = runtime / "evidence" / "odm-claim-secrets.json"
        if not source_claims.is_file() or source_claims.is_symlink():
            fail("provisioner did not create its private synthetic claim-proof file")
        claims = json.loads(source_claims.read_text(encoding="utf-8"))
        users = json.loads((runtime / "credentials" / "synthetic-users.json").read_text(encoding="utf-8"))
        manual = {"synthetic_users": users, "claim_proofs": claims,
                  "cameras": {"subpilot-05": "TM-CAM-9001", "subpilot-06": "TM-CAM-9002"}}
        write_private(runtime / "credentials" / "manual-inputs.json", json.dumps(manual, indent=2, sort_keys=True) + "\n")
        inventory_data = inventory(manifest)
        write_private(runtime / "evidence" / "compose-up-services.json", json.dumps(inventory_data, indent=2, sort_keys=True) + "\n")
        manifest["started_utc"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        manifest["last_state"] = "up"
        write_private(runtime / "manifest.json", json.dumps(manifest, indent=2, sort_keys=True) + "\n")
    except Exception:
        try:
            diagnostic = run(compose_command(manifest, "logs", "--tail", "80", "--no-color",
                                             "camera-platform", "authentik-server", "authentik-worker", "authentik-gateway"),
                              capture=True, timeout=60).stdout
            diagnostic = redact_compose_text(diagnostic, pathlib.Path(manifest["env_file"]))
            relevant = [line for line in diagnostic.splitlines()
                        if any(word in line.lower() for word in ("error", "failed", "fatal", "exception", "traceback", "refused"))]
            if relevant:
                write_private(runtime / "evidence" / "startup-diagnostic.redacted.log", "\n".join(relevant[-100:]) + "\n")
        except Exception:
            pass
        resources = project_resources(manifest["project"])
        verify_project_resource_ownership(manifest["project"], resources)
        if any(resources.values()):
            run(compose_command(manifest, "down", "--volumes", "--remove-orphans"), timeout=180)
            if any(project_resources(manifest["project"]).values()):
                fail("partial startup failed and owned resource cleanup remains incomplete; use down")
        raise
    print(f"Lab is running at {manifest['urls']['subscriber']}")
    print(f"Authenticator: {manifest['urls']['authentik']}; media player: {manifest['urls']['mediamtx']}")
    print(f"Private login and one-time claim inputs: {runtime / 'credentials' / 'manual-inputs.json'}")
    print("Use the scoped DNS resolver and approved certificate-trust steps in simulators/mobile-client/README.md.")
    return 0


def status(path: pathlib.Path) -> int:
    runtime, manifest = open_manifest(path)
    print(json.dumps({"project": manifest["project"], "source_sha": manifest["source_sha"],
                      "services": inventory(manifest), "urls": manifest.get("urls", {})}, indent=2, sort_keys=True))
    return 0


def project_resources(project: str) -> dict[str, list[str]]:
    commands = {
        "containers": ["docker", "ps", "-aq", "--filter", f"label=com.docker.compose.project={project}"],
        "networks": ["docker", "network", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"],
        "volumes": ["docker", "volume", "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"],
    }
    return {name: run(command, capture=True, timeout=30).stdout.split() for name, command in commands.items()}


def verify_project_resource_ownership(project: str, resource_map: dict[str, list[str]]) -> None:
    expected = {
        "com.docker.compose.project": project,
        "com.nexsutra.task": "NEX-CAM-SUBSCRIBER-RECOVERY-001",
        "com.nexsutra.run-id": project,
    }
    for kind, ids in resource_map.items():
        if not ids:
            continue
        if kind == "containers":
            inspected = json.loads(run(["docker", "inspect", *ids], capture=True, timeout=45).stdout)
            labels_for = lambda item: item.get("Config", {}).get("Labels", {}) or {}
        elif kind == "networks":
            inspected = json.loads(run(["docker", "network", "inspect", *ids], capture=True, timeout=45).stdout)
            labels_for = lambda item: item.get("Labels", {}) or {}
        else:
            inspected = json.loads(run(["docker", "volume", "inspect", *ids], capture=True, timeout=45).stdout)
            labels_for = lambda item: item.get("Labels", {}) or {}
        for item in inspected:
            labels = labels_for(item)
            if any(labels.get(key) != value for key, value in expected.items()):
                fail("project resource ownership check failed; leaving resources untouched")


def down(path: pathlib.Path) -> int:
    runtime, manifest = open_manifest(path)
    resources = project_resources(manifest["project"])
    verify_project_resource_ownership(manifest["project"], resources)
    run(compose_command(manifest, "down", "--volumes", "--remove-orphans"), timeout=180)
    remaining = project_resources(manifest["project"])
    if any(remaining.values()):
        fail("task-owned container or network cleanup could not be verified")
    receipt = {"result": "PASS", "project": manifest["project"], "containers_remaining": False,
               "networks_remaining": False, "task_volumes_removed": True,
               "private_inputs_removed": True, "ca_sha256": manifest.get("ca_sha256")}
    print(json.dumps(receipt, sort_keys=True))
    shutil.rmtree(runtime)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="operation", required=True)
    for operation in ("prepare", "up", "status", "down"):
        item = sub.add_parser(operation)
        item.add_argument("--runtime-dir", type=pathlib.Path, required=True)
    args = parser.parse_args()
    try:
        if args.operation == "prepare":
            return prepare(args.runtime_dir)
        if args.operation == "up":
            return up(args.runtime_dir)
        if args.operation == "status":
            return status(args.runtime_dir)
        return down(args.runtime_dir)
    except Exception as exc:
        print(f"Subscriber lab {args.operation} failed: {type(exc).__name__}: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
