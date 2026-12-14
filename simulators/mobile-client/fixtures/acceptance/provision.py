#!/usr/bin/env python3
"""Provision only synthetic device credentials and claim proofs in this project."""

import base64
import json
import re
import sys
import os
import ssl
import socket
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


CAMERAS = [(f"TM-CAM-{n:04d}", f"subpilot-device-{n:04d}", f"tenant-subpilot-{n - 4:02d}") for n in range(5, 9)]
ODM_CAMERAS = [
    ("TM-CAM-9001", "odm-device-9001", "tenant-odm-01", "A"),
    ("TM-CAM-9002", "odm-device-9002", "tenant-odm-02", "B"),
]
ODM_CREDENTIAL_LIFETIME_SECONDS = 2 * 60 * 60
ODM_ALLOWED_COMMANDS = ["get_capabilities", "start_stream", "stop_stream", "ping"]
AUTHENTIK_BOOTSTRAP_TOKEN_IDENTIFIER = "authentik-bootstrap-token"
AUTHENTIK_BLUEPRINT_READINESS_TIMEOUT_SECONDS = 180
AUTHENTIK_TRANSIENT_RETRY_INTERVAL_SECONDS = 3


class AuthentikTransientError(RuntimeError):
    """A temporary Authentik/API availability error safe to retry during reads."""


def post(context, url, token, correlation, payload):
    body = json.dumps(payload, separators=(",", ":")).encode()
    request = urllib.request.Request(url, data=body, method="POST", headers={
        "Authorization": f"Bearer {token}",
        "Content-Type": "application/json",
        "X-Reason-Code": "ADMINISTRATIVE",
        "X-Correlation-ID": correlation,
    })
    try:
        with urllib.request.urlopen(request, context=context, timeout=10) as response:
            if response.status not in (200, 201):
                raise RuntimeError(f"device provisioning returned HTTP {response.status}")
            return json.load(response)
    except urllib.error.HTTPError as exc:
        # Never include a response body: implementations may change its contents.
        raise RuntimeError(f"device provisioning returned HTTP {exc.code}") from None


def authentik_request(url, token, method="GET", payload=None, context=None):
    endpoint = urllib.parse.urlsplit(url).path
    operation = f"{method} {endpoint}"
    body = None if payload is None else json.dumps(payload, separators=(",", ":")).encode()
    request = urllib.request.Request(url, data=body, method=method, headers={
        "Authorization": f"Bearer {token}", "Accept": "application/json",
        "Content-Type": "application/json", "X-Request-ID": "subpilot-oidc-provisioning",
    })
    try:
        with urllib.request.urlopen(request, context=context, timeout=10) as response:
            if response.status == 204 or not response.readable():
                return None
            raw = response.read()
            if not raw:
                return None
            return json.loads(raw)
    except urllib.error.HTTPError as exc:
        error_type = AuthentikTransientError if exc.code in (404, 408, 429, 500, 502, 503, 504) else RuntimeError
        detail = ""
        if method == "GET":
            try:
                body = exc.read(2048).decode("utf-8", errors="replace")
                for name, value in os.environ.items():
                    if value and len(value) >= 8 and re.search(r"(?i)(token|secret|password|credential|key)", name):
                        body = body.replace(value, "[redacted]")
                body = re.sub(r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+", "Bearer [redacted]", body)
                body = re.sub(r"(?i)[\"']?(authorization|cookie|set-cookie|password|secret|token)[\"']?\s*[:=]\s*(?:\"[^\"]*\"|'[^']*'|[^,\s;]+)", r"\1=[redacted]", body)
                detail = " response=" + " ".join(body.split())[:240] if body else ""
            except (OSError, UnicodeError):
                detail = " response=[unavailable]"
        raise error_type(f"isolated Authentik provisioning {operation} returned HTTP {exc.code}{detail}") from None
    except urllib.error.URLError as exc:
        reason = getattr(exc, "reason", None)
        reason_type = type(reason).__name__
        transient = isinstance(reason, (TimeoutError, socket.timeout, ConnectionError, socket.gaierror))
        error_type = AuthentikTransientError if transient else RuntimeError
        raise error_type(f"isolated Authentik provisioning {operation} service is unavailable ({reason_type})") from None
    except (TimeoutError, socket.timeout) as exc:
        raise AuthentikTransientError(f"isolated Authentik provisioning {operation} service is unavailable ({type(exc).__name__})") from None


def revoke_bootstrap_token(api, token, context):
    """Delete Authentik's documented bootstrap token and prove it no longer authenticates."""
    token_url = f"{api}/core/tokens/{AUTHENTIK_BOOTSTRAP_TOKEN_IDENTIFIER}/"
    before = authentik_request(token_url, token, context=context)
    if before.get("identifier") != AUTHENTIK_BOOTSTRAP_TOKEN_IDENTIFIER:
        raise RuntimeError("isolated Authentik bootstrap token could not be verified before revocation")
    authentik_request(
        token_url,
        token,
        "DELETE",
        context=context,
    )
    try:
        # Authentik's TokenAuthentication inherits DRF BaseAuthentication,
        # whose missing authenticate_header can render invalid credentials as
        # 403. Establish successful access above, then accept only a denial
        # from this same protected token object after the successful DELETE.
        authentik_request(token_url, token, context=context)
    except RuntimeError as exc:
        if "HTTP 401" in str(exc) or "HTTP 403" in str(exc):
            return
        raise RuntimeError("isolated Authentik bootstrap token revocation could not be verified") from None
    raise RuntimeError("isolated Authentik bootstrap token remained valid after revocation")


def _utc_timestamp():
    return time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())


def wait_camera_platform_ready():
    """Wait until the exact TLS control interface for provisioning is listening."""
    deadline = time.monotonic() + 180
    last_error = "not ready"
    context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
    request = urllib.request.Request(
        "https://camera-platform-control:8097/device/admin/v1/devices/subpilot-readiness/credentials",
        method="GET",
    )
    while time.monotonic() < deadline:
        try:
            # This read-only unsupported method must be rejected as 405 by the
            # mounted authenticated admin route. It verifies DNS, TLS and the
            # listener without invoking any provisioning mutation.
            with urllib.request.urlopen(request, context=context, timeout=3):
                last_error = "unexpected readiness response"
        except urllib.error.HTTPError as exc:
            if exc.code == 405:
                return
            last_error = f"HTTP {exc.code}"
        except (urllib.error.URLError, OSError, TimeoutError) as exc:
            # Docker service DNS and listener readiness can lag Authentik's
            # discovery endpoint. Retry only this prerequisite probe; the
            # authenticated provisioning requests below still fail closed.
            reason = getattr(exc, "reason", exc)
            last_error = type(reason).__name__
        time.sleep(2)
    raise RuntimeError(f"isolated camera platform readiness unavailable ({last_error})")


def write_private_json(path, value):
    if not path:
        raise RuntimeError("isolated credential evidence path is missing")
    os.umask(0o077)
    temporary = path + ".tmp"
    with open(temporary, "x", encoding="utf-8") as stream:
        json.dump(value, stream, separators=(",", ":"))
        stream.flush()
        os.fsync(stream.fileno())
    os.chmod(temporary, 0o600)
    os.replace(temporary, path)


def provision_oidc():
    token = os.environ.get("AUTHENTIK_BOOTSTRAP_TOKEN", "")
    client_id = os.environ.get("SUBPILOT_OIDC_CLIENT_ID", "")
    client_secret = os.environ.get("SUBPILOT_OIDC_CLIENT_SECRET", "")
    redirect_uri = os.environ.get("SUBPILOT_OIDC_REDIRECT_URI", "")
    if min(map(len, (token, client_id, client_secret, redirect_uri))) < 20:
        raise RuntimeError("isolated Authentik provisioning configuration is incomplete")
    context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
    gateway_port = os.environ.get("SIM01_AUTHENTIK_GATEWAY_PORT", "443")
    if not gateway_port.isdigit() or not 1 <= int(gateway_port) <= 65535:
        raise RuntimeError("isolated Authentik gateway port is invalid")
    api = f"https://authentik.test:{gateway_port}/api/v3"
    # Read the objects first and refuse to send the client secret until every
    # referenced flow and managed OpenID mapping has been verified.
    query = urllib.parse.urlencode({"managed": "goauthentik.io/providers/oauth2/scope-openid"})
    provider_query = urllib.parse.urlencode({"client_id": client_id})
    started = time.monotonic()
    deadline = started + AUTHENTIK_BLUEPRINT_READINESS_TIMEOUT_SECONDS
    last_error = "required blueprint objects are not visible yet"
    while True:
        try:
            auth_flow = authentik_request(f"{api}/flows/instances/default-provider-authorization-implicit-consent/", token, context=context)
            login_flow = authentik_request(f"{api}/flows/instances/default-authentication-flow/", token, context=context)
            invalidation_flow = authentik_request(f"{api}/flows/instances/default-provider-invalidation-flow/", token, context=context)
            mappings = authentik_request(f"{api}/propertymappings/provider/scope/?{query}", token, context=context).get("results", [])
            providers = authentik_request(f"{api}/providers/oauth2/?{provider_query}", token, context=context).get("results", [])
            apps_query = urllib.parse.urlencode({"slug": "subpilot-acceptance"})
            apps = authentik_request(f"{api}/core/applications/?{apps_query}", token, context=context).get("results", [])
            users = []
            user_count = 6 if os.environ.get("SIM01_ODM_ACCEPTANCE_MODE", "").strip() == "1" else 4
            for index in range(1, user_count + 1):
                username = f"subpilot-0{index}"
                result = authentik_request(f"{api}/core/users/?{urllib.parse.urlencode({'username': username})}", token, context=context).get("results", [])
                users.append(result)
            ready = all(item.get("pk") for item in (auth_flow, login_flow, invalidation_flow)) and len(mappings) == 1 and len(providers) == 1 and len(apps) == 1 and all(len(result) == 1 for result in users)
            if ready:
                print(f"{_utc_timestamp()} AUTHENTIK_BLUEPRINTS_READY elapsed_seconds={time.monotonic() - started:.1f}", flush=True)
                break
            last_error = "required blueprint objects are not visible yet"
        except AuthentikTransientError as exc:
            last_error = str(exc)
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            elapsed = time.monotonic() - started
            print(f"{_utc_timestamp()} AUTHENTIK_BLUEPRINTS_TIMEOUT elapsed_seconds={elapsed:.1f} last_error={last_error}", flush=True)
            raise RuntimeError(
                f"isolated Authentik blueprints did not become ready within "
                f"{AUTHENTIK_BLUEPRINT_READINESS_TIMEOUT_SECONDS} seconds ({last_error})"
            ) from None
        print(f"{_utc_timestamp()} AUTHENTIK_BLUEPRINT_READINESS_RETRY elapsed_seconds={time.monotonic() - started:.1f} cause={last_error}", flush=True)
        time.sleep(min(AUTHENTIK_TRANSIENT_RETRY_INTERVAL_SECONDS, remaining))
    if len(providers) != 1 or providers[0].get("authorization_flow") != auth_flow["pk"] or providers[0].get("invalidation_flow") != invalidation_flow["pk"] or mappings[0]["pk"] not in providers[0].get("property_mappings", []):
        raise RuntimeError("isolated Authentik OIDC provider did not resolve its required references")
    authentik_request(f"{api}/providers/oauth2/{providers[0]['pk']}/", token, "PATCH", {"client_secret": client_secret, "authentication_flow": login_flow["pk"]}, context=context)
    providers = authentik_request(f"{api}/providers/oauth2/?{provider_query}", token, context=context).get("results", [])
    if len(providers) != 1 or providers[0].get("authentication_flow") != login_flow["pk"]:
        raise RuntimeError("isolated Authentik OIDC login flow did not persist")
    if len(apps) != 1 or str(apps[0].get("provider")) != str(providers[0]["pk"]):
        raise RuntimeError("isolated Authentik OIDC application was not linked to its provider")
    user_count = 6 if os.environ.get("SIM01_ODM_ACCEPTANCE_MODE", "").strip() == "1" else 4
    for index in range(1, user_count + 1):
        password = os.environ.get(f"SUBPILOT_USER_{index}_PASSWORD", "")
        if len(users[index - 1]) != 1 or not users[index - 1][0].get("pk") or len(password) < 20:
            raise RuntimeError(f"synthetic Authentik user {index} is unavailable")
        authentik_request(f"{api}/core/users/{users[index - 1][0]['pk']}/set_password/", token, "POST", {"password": password}, context=context)


def write_private_text(path, value):
    """Create a mode-0600 task runtime file without ever printing its contents."""
    if not path or not os.path.isabs(path):
        raise RuntimeError("isolated ODM agent environment path must be absolute")
    directory = os.path.dirname(path)
    try:
        info = os.lstat(directory)
    except OSError:
        raise RuntimeError("isolated ODM agent runtime directory is unavailable") from None
    if not os.path.isdir(directory) or os.path.islink(directory) or info.st_mode & 0o077:
        raise RuntimeError("isolated ODM agent runtime directory must be a private non-symlink directory")
    temporary = path + ".tmp"
    try:
        fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            stream.write(value)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
        os.chmod(path, 0o600)
    except FileExistsError:
        raise RuntimeError("isolated ODM agent runtime file already exists") from None


def _dotenv_value(value):
    # Compose's dotenv syntax accepts JSON string quoting; json.dumps safely
    # quotes whitespace, quotes, and backslashes without exposing the value.
    return json.dumps(value, ensure_ascii=True)


def provision_odm_agents(context, base, admin_token):
    claims_path = os.environ.get("SIM01_ODM_CLAIM_SECRETS_FILE", "")
    credentials_path = os.environ.get("SIM01_ODM_DEVICE_CREDENTIALS_FILE", "")
    env_paths = {
        "A": os.environ.get("ODM_AGENT_A_ENV_FILE", ""),
        "B": os.environ.get("ODM_AGENT_B_ENV_FILE", ""),
    }
    media_tokens = {
        "A": os.environ.get("ODM_CAMERA_AUTH_TOKEN_A", ""),
        "B": os.environ.get("ODM_CAMERA_AUTH_TOKEN_B", ""),
    }
    if not claims_path or not credentials_path or any(not item for item in env_paths.values()):
        raise RuntimeError("isolated ODM credential and agent runtime paths are incomplete")
    if any(len(value) < 32 for value in media_tokens.values()):
        raise RuntimeError("isolated ODM media signaling credentials are incomplete")

    claims = {}
    credentials = {}
    for camera_id, device_id, _tenant_id, agent in ODM_CAMERAS:
        expires_at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + ODM_CREDENTIAL_LIFETIME_SECONDS))
        correlation = f"odm-provision-{camera_id.lower()}"
        issued = post(context, f"{base}/{device_id}/credentials", admin_token, correlation,
                      {"camera_id": camera_id, "allowed_commands": ODM_ALLOWED_COMMANDS, "expires_at": expires_at})
        if (not isinstance(issued, dict) or issued.get("device_id") != device_id or issued.get("camera_id") != camera_id
                or not isinstance(issued.get("credential"), str) or len(issued["credential"]) < 24
                or issued.get("expires_at") != expires_at):
            raise RuntimeError("isolated ODM enrollment credential response was invalid")
        claim = post(context, f"{base}/{device_id}/claim-secret", admin_token,
                     f"odm-claim-{camera_id.lower()}", {"tenant_id": _tenant_id})
        if not isinstance(claim, dict):
            raise RuntimeError("isolated ODM camera claim response was invalid")
        secret = claim.get("claim_secret", "")
        if claim.get("camera_id") != camera_id or not isinstance(secret, str) or len(secret) < 40:
            raise RuntimeError("isolated ODM camera claim response was invalid")
        claims[camera_id] = secret
        credentials[camera_id] = issued["credential"]
        provision = {
            "device_id": device_id,
            "camera_id": camera_id,
            "enrollment_credential": issued["credential"],
            "allowed_commands": ODM_ALLOWED_COMMANDS,
            "expires_at": expires_at,
        }
        env_content = "\n".join((
            "CAMERA_DEVICE_PROVISION_JSON=" + _dotenv_value(json.dumps(provision, separators=(",", ":"))),
            "CAMERA_AUTH_TOKEN=" + _dotenv_value(media_tokens[agent]),
            "",
        ))
        write_private_text(env_paths[agent], env_content)
    write_private_json(claims_path, claims)
    write_private_json(credentials_path, credentials)


def media_inventory():
    """Return sanitized task-path reader and publisher counts from MediaMTX."""
    base = os.environ.get("SIM01_MEDIAMTX_API", "").rstrip("/")
    username = os.environ.get("SIM01_MEDIAMTX_OBSERVER_USERNAME", "")
    password = os.environ.get("SIM01_MEDIAMTX_OBSERVER_PASSWORD", "")
    raw_paths = os.environ.get("ODM_CAMERA_MEDIA_PATHS", "")
    if not base.startswith("http://mediamtx:") or min(map(len, (username, password, raw_paths))) < 16:
        raise RuntimeError("isolated MediaMTX inventory configuration is unavailable")
    configured = {}
    for pair in raw_paths.split(","):
        parts = pair.split("=", 1)
        if len(parts) != 2 or not all(parts):
            raise RuntimeError("isolated MediaMTX path inventory configuration is malformed")
        configured[parts[0]] = parts[1]
    allowed = set(configured.values())
    if (not allowed or len(allowed) != len(configured)
            or any(not isinstance(path, str) or not re.fullmatch(r"odm-agent-[a-z0-9-]+", path) for path in allowed)):
        raise RuntimeError("isolated MediaMTX path inventory is invalid")
    request = urllib.request.Request(base + "/v3/paths/list")
    auth = base64.b64encode((username + ":" + password).encode()).decode()
    request.add_header("Authorization", "Basic " + auth)
    try:
        with urllib.request.urlopen(request, timeout=5) as response:
            document = json.loads(response.read(1024 * 1024))
    except Exception as exc:
        raise RuntimeError(f"isolated MediaMTX inventory unavailable ({type(exc).__name__})") from None
    items = document.get("items") if isinstance(document, dict) else None
    if not isinstance(items, list):
        raise RuntimeError("isolated MediaMTX inventory response is malformed")
    observed = {}
    for item in items:
        if not isinstance(item, dict):
            raise RuntimeError("isolated MediaMTX inventory contains a malformed path")
        name = item.get("name")
        if name in allowed:
            if name in observed:
                raise RuntimeError("isolated MediaMTX inventory contains a duplicate path")
            if type(item.get("ready")) is not bool:
                raise RuntimeError("isolated MediaMTX readiness observation is malformed")
            readers = item.get("readers")
            if not isinstance(readers, list):
                raise RuntimeError("isolated MediaMTX reader inventory is malformed")
            source = item.get("source")
            if source is not None and (not isinstance(source, dict)
                    or not isinstance(source.get("type"), str) or not source.get("type")):
                raise RuntimeError("isolated MediaMTX publisher inventory is malformed")
            observed[name] = {"ready": item["ready"],
                              "readers": len(readers),
                              "publisher": isinstance(source, dict)
                                  and source.get("type") == "publisher"}
    return {"status": "PASS", "paths": {name: observed.get(name, {"ready": False, "readers": 0, "publisher": False})
                                         for name in sorted(allowed)}}


def main():
    if sys.argv[1:] == ["--identity-probes"]:
        # This mode runs only inside the isolated provisioner, which is the sole
        # component holding the device-administration token. It emits sanitized
        # observations; the host evaluator still decides qualification.
        sys.path.insert(0, "/scripts")
        from identity_cases import CanonicalIdentityClient, execute_identity_http_cases
        credentials_path = os.environ.get("SIM01_ODM_DEVICE_CREDENTIALS_FILE", "")
        admin_token = os.environ.get("CAMERA_DEVICE_ADMIN_TOKEN", "")
        project = os.environ.get("SIM01_ACCEPTANCE_PROJECT", "")
        if not credentials_path or len(admin_token) < 32 or not re.fullmatch(r"subpilot-[a-z0-9-]{8,64}", project):
            raise RuntimeError("isolated identity probe configuration is unavailable")
        try:
            with open(credentials_path, encoding="utf-8") as stream:
                credentials_by_camera = json.load(stream)
        except (OSError, UnicodeError, json.JSONDecodeError):
            raise RuntimeError("isolated identity credential inventory is unavailable") from None
        identities = {label: {"device_id": device_id, "camera_id": camera_id}
                      for camera_id, device_id, _tenant, label in ODM_CAMERAS}
        credential_values = {label: credentials_by_camera.get(camera_id)
                             for camera_id, _device, _tenant, label in ODM_CAMERAS}
        tls = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
        client = CanonicalIdentityClient("https://camera-platform-control:8097", admin_token, tls)
        results = execute_identity_http_cases(
            client, identities, credential_values,
            # A/B and all-identity/transient inventories are mandatory to pass.
            # This runner version does not claim them when the platform observer
            # seam is unavailable; the live HTTP probes still execute and block.
            observe=lambda _expected: None,
            run_project=project,
            unknown_device_id=project + "-unknown-device",
            unknown_camera_id=project + "-unknown-camera",
            unauthorized_device_id=project + "-unauthorized-device",
            unauthorized_camera_id=project + "-unauthorized-camera",
        )
        print(json.dumps({"schema_version": "1.0.0", "results": results}, sort_keys=True))
        return
    if len(sys.argv) == 2 and sys.argv[1] == "--media-inventory":
        print(json.dumps(media_inventory(), sort_keys=True))
        return
    if len(sys.argv) == 3 and sys.argv[1] == "--camera-status":
        camera_id = sys.argv[2]
        if not re.fullmatch(r"TM-CAM-[0-9]{4}", camera_id):
            raise RuntimeError("camera status request identity is invalid")
        base = os.environ.get("CAMERA_CONTROL_SERVICE_URL", "").rstrip("/")
        token = os.environ.get("CAMERA_CONTROL_TOKEN", "")
        if not base.startswith("https://") or len(token) < 32:
            raise RuntimeError("internal signaling status observer is unavailable")
        request = urllib.request.Request(f"{base}/v1/cameras/{camera_id}/status",
            headers={"Authorization": "Bearer " + token})
        context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
        try:
            with urllib.request.urlopen(request, context=context, timeout=5) as response:
                document = json.loads(response.read(64 * 1024))
            if not isinstance(document, dict) or document.get("camera_id") != camera_id:
                raise RuntimeError("internal signaling status response identity mismatch")
            print(json.dumps({"camera_id": camera_id, "state": document.get("state"),
                              "last_seen_at": document.get("last_seen_at"),
                              "stream_state": document.get("stream_state")}, sort_keys=True))
            return
        except Exception as exc:
            raise RuntimeError(f"internal signaling status query failed ({type(exc).__name__})") from None
    if sys.argv[1:] == ["--wait-authentik"]:
        context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
        gateway_port = os.environ.get("SIM01_AUTHENTIK_GATEWAY_PORT", "443")
        if not gateway_port.isdigit() or not 1 <= int(gateway_port) <= 65535:
            raise RuntimeError("isolated Authentik gateway port is invalid")
        url = f"https://authentik.test:{gateway_port}/application/o/subpilot-acceptance/.well-known/openid-configuration"
        expected_issuer = os.environ.get("SIM01_AUTHENTIK_ISSUER", "https://authentik.test/application/o/subpilot-acceptance/")
        deadline = time.monotonic() + 300
        while time.monotonic() < deadline:
            try:
                with urllib.request.urlopen(url, context=context, timeout=5) as response:
                    document = json.loads(response.read(512 * 1024))
                if response.status == 200 and document.get("issuer") == expected_issuer:
                    print("Authentik OIDC discovery ready over internal HTTPS")
                    return
            except Exception:
                time.sleep(3)
        raise RuntimeError("isolated Authentik OIDC discovery did not become ready")
    provision_oidc()
    wait_camera_platform_ready()
    token = os.environ.get("CAMERA_DEVICE_ADMIN_TOKEN", "")
    expected_ip = os.environ.get("SIM01_ACCEPTANCE_PROVISIONER_IP", "")
    output = os.environ.get("SIM01_ACCEPTANCE_OUTPUT_FILE", "")
    device_credentials_output = os.environ.get("SIM01_DEVICE_CREDENTIALS_FILE", "")
    if len(token) < 32 or not expected_ip or not output or not device_credentials_output:
        raise RuntimeError("isolated provisioning configuration is incomplete")
    route = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        route.connect(("camera-platform-control", 8097))
        if route.getsockname()[0] != expected_ip:
            raise RuntimeError("provisioner source address does not match the isolated allowlist")
    finally:
        route.close()
    context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
    base = "https://camera-platform-control:8097/device/admin/v1/devices"
    manual_lab = os.environ.get("SIM01_MANUAL_SUBSCRIBER_LAB", "").strip() == "1"
    if manual_lab:
        # This profile creates only its two approved mock-SDK camera identities.
        provision_odm_agents(context, base, token)
    else:
        claims = {}
        device_credentials = {}
        for camera_id, device_id, tenant_id in CAMERAS:
            headers_id = f"subpilot-provision-{camera_id.lower()}"
            credential = post(context, f"{base}/{device_id}/credentials", token, headers_id,
                              {"camera_id": camera_id, "allowed_commands": ["ping"]})
            if credential.get("camera_id") != camera_id or not credential.get("credential"):
                raise RuntimeError("device credential issuance response was invalid")
            device_credentials[camera_id] = credential["credential"]
            claim = post(context, f"{base}/{device_id}/claim-secret", token,
                         f"subpilot-claim-{camera_id.lower()}", {"tenant_id": tenant_id})
            secret = claim.get("claim_secret", "")
            if claim.get("camera_id") != camera_id or len(secret) < 40:
                raise RuntimeError("camera claim proof response was invalid")
            claims[camera_id] = secret
        write_private_json(output, claims)
        write_private_json(device_credentials_output, device_credentials)
        if os.environ.get("SIM01_ODM_ACCEPTANCE_MODE", "").strip() == "1":
            provision_odm_agents(context, base, token)
    auth_context = ssl.create_default_context(cafile="/run/acceptance-ca.pem")
    gateway_port = os.environ.get("SIM01_AUTHENTIK_GATEWAY_PORT", "443")
    if not gateway_port.isdigit() or not 1 <= int(gateway_port) <= 65535:
        raise RuntimeError("isolated Authentik gateway port is invalid")
    revoke_bootstrap_token(f"https://authentik.test:{gateway_port}/api/v3", os.environ.get("AUTHENTIK_BOOTSTRAP_TOKEN", ""), auth_context)
    print("Synthetic SIM-01 and ODM device enrollment and claim proofs provisioned.")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print(f"Provisioning failed: {exc}", file=sys.stderr)
        sys.exit(1)
