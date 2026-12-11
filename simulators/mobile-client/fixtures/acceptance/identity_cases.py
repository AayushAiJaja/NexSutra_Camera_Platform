"""Canonical HTTPS probes for the ODM3 identity and credential cases.

This module deliberately exercises the production enrollment and credential
administration routes. It does not create authorization decisions or inspect
credential values in evidence. Agent/session-dependent cases remain with the
outer isolated acceptance runner.
"""

from __future__ import annotations

import json
import hashlib
import re
import secrets
import ssl
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timedelta, timezone


class IdentityProbeError(RuntimeError):
    """A sanitized canonical identity probe failure."""


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, new_url):
        return None


class CanonicalIdentityClient:
    """Small bounded client for the secure device administration API."""

    def __init__(self, base_url, admin_token, tls_context, *, timeout=5):
        parsed = urllib.parse.urlsplit(base_url)
        if (parsed.scheme != "https" or parsed.hostname != "camera-platform-control"
                or parsed.port != 8097 or parsed.username or parsed.password
                or parsed.query or parsed.fragment or parsed.path not in ("", "/")):
            raise ValueError("identity API must use the isolated camera-platform HTTPS endpoint")
        if not isinstance(admin_token, str) or len(admin_token) < 32:
            raise ValueError("isolated identity provisioner authorization is unavailable")
        if (not isinstance(tls_context, ssl.SSLContext)
                or tls_context.verify_mode != ssl.CERT_REQUIRED
                or not tls_context.check_hostname):
            raise ValueError("certificate and hostname verification are required")
        if type(timeout) not in (int, float) or not 0 < timeout <= 10:
            raise ValueError("identity probe timeout must be within 10 seconds")
        self.base_url = base_url.rstrip("/")
        self._admin_token = admin_token
        self._tls_context = tls_context
        self._opener = urllib.request.build_opener(
            urllib.request.HTTPSHandler(context=tls_context), _NoRedirect())
        self.timeout = timeout

    def request(self, method, path, payload=None, *, admin=True, correlation=None):
        if not isinstance(path, str) or not path.startswith("/device/") or ".." in path:
            raise ValueError("identity API path is invalid")
        data = None if payload is None else (
            payload if isinstance(payload, bytes) else json.dumps(payload, separators=(",", ":")).encode()
        )
        headers = {"Accept": "application/json"}
        if data is not None:
            headers["Content-Type"] = "application/json"
        if admin:
            headers.update({
                "Authorization": "Bearer " + self._admin_token,
                "X-Reason-Code": "ADMINISTRATIVE",
                "X-Correlation-ID": correlation or ("odm3-id-" + secrets.token_hex(8)),
            })
        request = urllib.request.Request(self.base_url + path, data=data, method=method, headers=headers)
        started = time.monotonic()
        try:
            with self._opener.open(request, timeout=self.timeout) as response:
                raw = response.read(64 * 1024)
                status = response.status
        except urllib.error.HTTPError as exc:
            # Do not retain response bodies: they may contain credentials or implementation details.
            status, raw = exc.code, b""
        except (urllib.error.URLError, OSError, TimeoutError) as exc:
            raise IdentityProbeError(
                f"canonical identity request failed ({type(getattr(exc, 'reason', exc)).__name__})"
            ) from None
        except Exception as exc:
            raise IdentityProbeError(f"canonical identity request failed ({type(exc).__name__})") from None
        document = None
        if raw:
            try:
                value = json.loads(raw)
                document = value if isinstance(value, dict) else None
            except (UnicodeDecodeError, json.JSONDecodeError):
                document = None
        return {"status": status, "document": document,
                "duration_ms": round((time.monotonic() - started) * 1000, 3)}

    def enroll(self, device_id, credential):
        return self.request("POST", "/device/v1/enroll", {
            "device_id": device_id, "enrollment_credential": credential,
        }, admin=False)

    def issue(self, device_id, camera_id, *, expires_at=None):
        payload = {"camera_id": camera_id, "allowed_commands": ["ping"]}
        if expires_at is not None:
            payload["expires_at"] = expires_at
        return self.request("POST", f"/device/admin/v1/devices/{device_id}/credentials",
                            payload, correlation="odm3-issue-" + secrets.token_hex(8))

    def rotate(self, device_id, *, expires_at=None):
        payload = {} if expires_at is None else {"expires_at": expires_at}
        return self.request("PUT", f"/device/admin/v1/devices/{device_id}/credentials",
                            payload, correlation="odm3-rotate-" + secrets.token_hex(8))

    def revoke(self, device_id):
        return self.request("DELETE", f"/device/admin/v1/devices/{device_id}/credentials",
                            {}, correlation="odm3-cleanup-" + secrets.token_hex(8))


def _credential_result(response, *, expected, label, identity, target_identity=None):
    status = response["status"]
    passed = status in expected
    doc = response.get("document") or {}
    ended = time.monotonic()
    duration = response.get("duration_ms", 0.0)
    # Never include credential, claim secret or connection token values.
    safe = {key: doc[key] for key in ("device_id", "camera_id", "credential_version", "expires_at")
            if key in doc}
    return {"case_id": label, "status": "PASS" if passed else "FAIL",
            "identity": identity, "http_status": status, "expected_http_status": list(expected),
            "response_metadata": safe, "duration_ms": duration,
            "target_identity": dict(target_identity) if isinstance(target_identity, dict) else None,
            "started_monotonic": max(0.0, ended - max(0.0, duration) / 1000.0),
            "ended_monotonic": ended,
            "credential_plaintext_recorded": False}


def execute_identity_http_cases(client, expected_identities, credential_values, *, observe,
                                observe_global=None,
                                run_project=None,
                                unknown_device_id=None,
                                unknown_camera_id=None,
                                unauthorized_device_id="odm3-unauthorized",
                                unauthorized_camera_id="odm3-unauthorized-camera",
                                monotonic=time.monotonic, sleep=time.sleep):
    """Execute supported canonical API cases and fail closed on missing observations.

    `expected_identities` is host-generated, with exactly A/B entries containing
    device_id and camera_id. `credential_values` is private in-memory input. The
    `observe` callback returns sanitized A/B runtime state. A case is not allowed
    to infer absence of side effects from those two identities alone. `observe_global`
    must return a complete all-identity credential/audit/session/media inventory
    and an append-only request-window event cursor that includes transient tickets.

    Cases requiring a running-agent lifecycle barrier or subscriber/browser
    ownership path are intentionally returned BLOCKED by the caller/outer runner.
    """
    if not callable(observe) or not isinstance(expected_identities, dict) or set(expected_identities) != {"A", "B"}:
        raise ValueError("host-pinned A/B identity inventory and state observer are required")
    if not isinstance(credential_values, dict) or set(credential_values) != {"A", "B"}:
        raise ValueError("private A/B enrollment credential inventory is required")
    identities = {}
    for label, item in expected_identities.items():
        if (not isinstance(item, dict) or set(item) != {"device_id", "camera_id"}
                or any(not isinstance(item[k], str)
                       or not re.fullmatch(r"[A-Za-z0-9._-]{1,128}", item[k]) for k in item)):
            raise ValueError("host-pinned identity inventory is malformed")
        if not isinstance(credential_values[label], str) or len(credential_values[label]) < 24:
            raise ValueError("private enrollment credential inventory is malformed")
        identities[label] = dict(item)

    raw_results = []

    def safe_runtime_observe():
        try:
            return observe(identities)
        except Exception:
            return None

    def global_snapshot(watched_ids):
        if not callable(observe_global):
            return None
        try:
            value = observe_global(sorted(set(watched_ids)))
        except Exception:
            return None
        base_keys = {"device_ids", "credential_records", "audit_events", "tickets",
                     "sessions", "publishers", "readers", "commands", "event_cursor"}
        optional_window_keys = {"events_since", "event_window_start"}
        if (not isinstance(value, dict)
                or set(value) not in (base_keys, base_keys | optional_window_keys)):
            return None
        if (not isinstance(value["device_ids"], list)
                or any(not isinstance(item, str) or not item for item in value["device_ids"])
                or type(value["event_cursor"]) is not int or value["event_cursor"] < 0):
            return None
        for key in base_keys - {"device_ids", "event_cursor"}:
            if not isinstance(value[key], list):
                return None
        if set(value) == base_keys | optional_window_keys:
            if (not isinstance(value["events_since"], list)
                    or type(value["event_window_start"]) is not int
                    or value["event_window_start"] < 0):
                return None
            for event in value["events_since"]:
                if (not isinstance(event, dict) or type(event.get("event_id")) is not int
                        or event["event_id"] <= 0
                        or not any(isinstance(event.get(key), str) and event[key]
                                   for key in ("device_id", "camera_id"))):
                    return None
        for key in ("credential_records", "audit_events", "tickets", "sessions",
                    "publishers", "readers", "commands"):
            for record in value[key]:
                if (not isinstance(record, dict)
                        or not any(isinstance(record.get(identity_key), str) and record[identity_key]
                                   for identity_key in ("device_id", "camera_id"))):
                    return None
        return value

    def global_unchanged(before, after, watched_ids):
        if before is None or after is None:
            return None
        # Durable rows and current resources must be unchanged. The observer's
        # post-request event window detects transient state that has disappeared
        # by the second snapshot (e.g. a created then consumed/expired ticket).
        event_window = after.get("events_since")
        if (not isinstance(event_window, list)
                or after.get("event_window_start") != before["event_cursor"]):
            return None
        if after["event_cursor"] - before["event_cursor"] != len(event_window):
            return None
        if [item["event_id"] for item in event_window] != list(
                range(before["event_cursor"] + 1, after["event_cursor"] + 1)):
            return None
        if event_window:
            # This isolated probe window should have no unrelated mutation
            # records. Any observed event is conservative non-PASS evidence.
            return False
        if after.get("event_cursor", -1) < before["event_cursor"]:
            return None
        for field in ("device_ids", "credential_records", "audit_events", "tickets",
                      "sessions", "publishers", "readers", "commands"):
            if before[field] != after[field]:
                return False
        return True

    def valid_inventory(value):
        """Require complete identity-bound inventories before proving no side effects."""
        if not isinstance(value, dict) or set(value) != {"A", "B"}:
            return False
        for label in ("A", "B"):
            state = value.get(label)
            if not isinstance(state, dict) or set(state) != {
                    "device_id", "camera_id", "sessions", "publishers", "readers", "commands"}:
                return False
            if (state["device_id"] != identities[label]["device_id"]
                    or state["camera_id"] != identities[label]["camera_id"]):
                return False
            for name in ("sessions", "publishers", "readers", "commands"):
                items = state[name]
                if (not isinstance(items, list)
                        or any(not isinstance(item, str) or not item for item in items)
                        or len(items) != len(set(items))):
                    return False
            if not state["sessions"] or not state["publishers"]:
                return False
        return True

    def denied(case_id, device_id, credential, camera_id, payload=None, expected=(400, 401),
               credential_source_device_id=None):
        before = safe_runtime_observe()
        watched_ids = [device_id, *[item["device_id"] for item in identities.values()]]
        global_before = global_snapshot(watched_ids)
        response = (client.enroll(device_id, credential) if payload is None else
                    client.request("POST", "/device/v1/enroll", payload, admin=False))
        global_after = global_snapshot(watched_ids)
        after = safe_runtime_observe()
        result = _credential_result(response, expected=expected, label=case_id,
                                    identity={"attempted_device_id": device_id},
                                    target_identity={"device_id": device_id, "camera_id": camera_id})
        if credential_source_device_id is not None:
            result["credential_source_device_id"] = credential_source_device_id
        before_valid, after_valid = valid_inventory(before), valid_inventory(after)
        unchanged = before_valid and after_valid and before == after
        result["side_effect_inventory_unchanged"] = unchanged
        global_no_effect = global_unchanged(global_before, global_after, watched_ids)
        result["global_side_effect_inventory_verified"] = global_no_effect is not None
        result["request_window_side_effect_free"] = global_no_effect is True
        if not before_valid or not after_valid:
            result["status"] = "BLOCKED"
            result["reason"] = "required identity-bound session/media/command inventories are missing or malformed"
        elif not unchanged or global_no_effect is not True:
            result["status"] = "BLOCKED" if global_no_effect is None else "FAIL"
            if global_no_effect is None:
                result["reason"] = "all-identity durable and transient side-effect observer is unavailable or malformed"
        elif not unchanged:
            result["status"] = "FAIL"
        raw_results.append(result)

    # Unknown, wrong, and swapped credential attempts traverse canonical enrollment.
    unknown = unknown_device_id or ("odm3-unknown-" + secrets.token_hex(8))
    unknown_camera = unknown_camera_id or (unknown + "-camera")
    if not isinstance(unknown, str) or not re.fullmatch(r"[A-Za-z0-9._-]{1,128}", unknown):
        raise ValueError("host-pinned unknown device identity is malformed")
    if not isinstance(unknown_camera, str) or not re.fullmatch(r"[A-Za-z0-9._-]{1,128}", unknown_camera):
        raise ValueError("host-pinned unknown camera identity is malformed")
    if (not isinstance(unauthorized_device_id, str)
            or not re.fullmatch(r"[A-Za-z0-9._-]{1,128}", unauthorized_device_id)
            or not isinstance(unauthorized_camera_id, str)
            or not re.fullmatch(r"[A-Za-z0-9._-]{1,128}", unauthorized_camera_id)):
        raise ValueError("host-pinned unauthorized administration identity is malformed")
    denied("ODM3-TC-ID-02", unknown, secrets.token_urlsafe(32),
           unknown_camera, expected=(401,))
    denied("ODM3-TC-ID-03", identities["A"]["device_id"], secrets.token_urlsafe(32),
           identities["A"]["camera_id"], expected=(401,))
    for presented, claimed in (("A", "B"), ("B", "A")):
        denied("ODM3-TC-ID-05", identities[claimed]["device_id"], credential_values[presented],
               identities[claimed]["camera_id"], expected=(401,),
               credential_source_device_id=identities[presented]["device_id"])

    malformed = (
        (b"", 400), (b"{", 400),
        (json.dumps({"device_id": identities["A"]["device_id"], "enrollment_credential": 17}).encode(), 400),
        (json.dumps({"device_id": identities["A"]["device_id"], "enrollment_credential": "x" * 4096}).encode(), 400),
    )
    for raw, status in malformed:
        denied("ODM3-TC-ID-07", identities["A"]["device_id"], "unused",
               identities["A"]["camera_id"], raw, expected=(status,))

    # Missing provisioner authentication is a canonical admin-boundary negative.
    before = safe_runtime_observe()
    watched_admin_ids = [unauthorized_device_id, unauthorized_camera_id,
                         *[item["device_id"] for item in identities.values()]]
    global_before = global_snapshot(watched_admin_ids)
    unauth = client.request("POST", f"/device/admin/v1/devices/{unauthorized_device_id}/credentials",
                            {"camera_id": unauthorized_camera_id, "allowed_commands": ["ping"]},
                            admin=False)
    global_after = global_snapshot(watched_admin_ids)
    after = safe_runtime_observe()
    result = _credential_result(unauth, expected=(401, 403), label="ODM3-TC-ID-08",
                                identity={"principal_class": "unauthenticated"},
                                target_identity={"device_id": unauthorized_device_id,
                                                 "camera_id": unauthorized_camera_id})
    before_valid, after_valid = valid_inventory(before), valid_inventory(after)
    result["side_effect_inventory_unchanged"] = before_valid and after_valid and before == after
    global_no_effect = global_unchanged(global_before, global_after, watched_admin_ids)
    result["global_side_effect_inventory_verified"] = global_no_effect is not None
    result["request_window_side_effect_free"] = global_no_effect is True
    result["subcheck_status"] = result["status"]
    result["status"] = "BLOCKED"
    result["reason"] = "unauthenticated admin denial was exercised; subscriber-only principal case requires browser session integration"
    if not before_valid or not after_valid:
        result["subcheck_status"] = "BLOCKED"
        result["reason"] = "required identity-bound session/media/command inventories are missing or malformed"
    elif before != after or global_no_effect is not True:
        if global_no_effect is False or before != after:
            result["subcheck_status"] = "FAIL"
        else:
            result["subcheck_status"] = "BLOCKED"
            result["reason"] = "all-identity durable and transient side-effect observer is unavailable or malformed"
    raw_results.append(result)

    # Use isolated synthetic IDs and the real admin API for expiration and rotation.
    # The host independently derives these isolated identities from the random
    # per-run project name and verifies the same binding in the final evaluator.
    if run_project is not None and (not isinstance(run_project, str)
            or not re.fullmatch(r"subpilot-[a-z0-9-]{8,64}", run_project)):
        raise ValueError("host-pinned identity probe project is malformed")
    namespace = run_project or "-".join(sorted(item["device_id"] for item in identities.values()))
    suffix = hashlib.sha256((namespace + "-identity-probes").encode()).hexdigest()[:12]
    temp_device, temp_camera = "odm3-exp-" + suffix, "odm3-exp-cam-" + suffix
    temp_created = False
    rot_created = False
    try:
        expiry = (datetime.now(timezone.utc) + timedelta(seconds=3)).replace(microsecond=0)
        expiry_text = expiry.isoformat().replace("+00:00", "Z")
        issued = client.issue(temp_device, temp_camera, expires_at=expiry_text)
        temp_created = issued["status"] == 201
        doc = issued.get("document") or {}
        exp_secret = doc.get("credential")
        if issued["status"] != 201 or not isinstance(exp_secret, str) or len(exp_secret) < 24:
            raw_results.append({"case_id": "ODM3-TC-ID-09", "status": "FAIL",
                            "reason": "canonical short-lived credential issuance failed",
                            "started_monotonic": time.monotonic(), "ended_monotonic": time.monotonic()})
        else:
            remaining = expiry.timestamp() - time.time()
            if remaining > 0:
                sleep(min(remaining + 0.15, 5))
            expired = client.enroll(temp_device, exp_secret)
            exp_result = _credential_result(expired, expected=(401,), label="ODM3-TC-ID-09",
                                            identity={"device_id": temp_device,
                                                      "credential_version": doc.get("credential_version")},
                                            target_identity={"device_id": temp_device,
                                                             "camera_id": temp_camera})
            exp_result["status"] = "BLOCKED"
            exp_result["subcheck_status"] = "PASS" if expired["status"] == 401 else "FAIL"
            exp_result["reason"] = "canonical expiry denial observed; full peer/session/media inventories are outside this helper"
            raw_results.append(exp_result)
            reconnect = client.enroll(temp_device, exp_secret)
            reconnect_result = _credential_result(reconnect, expected=(401,), label="ODM3-TC-ID-11",
                                                  identity={"device_id": temp_device,
                                                            "credential_version": doc.get("credential_version")},
                                                  target_identity={"device_id": temp_device,
                                                                   "camera_id": temp_camera})
            reconnect_result["status"] = "BLOCKED"
            reconnect_result["subcheck_status"] = "PASS" if reconnect["status"] == 401 else "FAIL"
            reconnect_result["reason"] = "canonical expired-credential denial observed without active-agent lifecycle evidence"
            raw_results.append(reconnect_result)
        # A separate synthetic record exercises canonical rotation and old-secret denial.
        rot_device, rot_camera = "odm3-rot-" + suffix, "odm3-rot-cam-" + suffix
        original = client.issue(rot_device, rot_camera)
        rot_created = original["status"] == 201
        original_doc = original.get("document") or {}
        old_secret = original_doc.get("credential")
        rotated = client.rotate(rot_device) if original["status"] == 201 else {"status": 0, "document": None}
        rotated_doc = rotated.get("document") or {}
        new_secret = rotated_doc.get("credential")
        # These checks establish store rotation while offline, not active-session behavior.
        old_result = client.enroll(rot_device, old_secret) if isinstance(old_secret, str) else {"status": 0, "document": None}
        old_result_record = _credential_result(old_result, expected=(401,), label="ODM3-TC-ID-13",
                                              identity={"device_id": rot_device,
                                                        "credential_version": rotated_doc.get("credential_version")},
                                              target_identity={"device_id": rot_device,
                                                               "camera_id": rot_camera})
        old_result_record["status"] = "BLOCKED"
        old_result_record["subcheck_status"] = "PASS" if old_result["status"] == 401 else "FAIL"
        old_result_record["reason"] = "rotated-out credential denial observed without active-agent lifecycle evidence"
        raw_results.append(old_result_record)
        new_result = client.enroll(rot_device, new_secret) if isinstance(new_secret, str) else {"status": 0, "document": None}
        rotation_ok = (original["status"] == 201 and rotated["status"] == 200
                       and rotated_doc.get("credential_version") == original_doc.get("credential_version", 0) + 1
                       and new_result["status"] == 201)
        raw_results.append({"case_id": "ODM3-TC-ID-12", "status": "BLOCKED",
                        "subcheck_status": "PASS" if rotation_ok else "FAIL",
                        "reason": "canonical rotation/new credential verified only without an active agent session",
                        "identity": {"device_id": rot_device,
                                     "credential_version": rotated_doc.get("credential_version")},
                        "target_identity": {"device_id": rot_device, "camera_id": rot_camera},
                        "started_monotonic": time.monotonic(), "ended_monotonic": time.monotonic(),
                        "credential_plaintext_recorded": False})
    finally:
        # Revoke any task-created persistent synthetic credential records.
        for device_id, created in ((temp_device, temp_created), ("odm3-rot-" + suffix, rot_created)):
            if not created:
                continue
            try:
                cleanup = client.revoke(device_id)
                if cleanup["status"] not in (204, 200):
                    raw_results.append({"case_id": "ODM3-TC-CLEANUP", "status": "FAIL",
                                        "identity": {"device_id": device_id},
                                        "started_monotonic": time.monotonic(), "ended_monotonic": time.monotonic(),
                                        "reason": "synthetic credential cleanup was not confirmed"})
            except IdentityProbeError:
                raw_results.append({"case_id": "ODM3-TC-CLEANUP", "status": "BLOCKED",
                                    "identity": {"device_id": device_id},
                                    "started_monotonic": time.monotonic(), "ended_monotonic": time.monotonic(),
                                    "reason": "synthetic credential cleanup could not be confirmed"})

    # These require runtime surfaces outside the secure provisioning client. Make
    # the incompleteness explicit so absence cannot look like successful coverage.
    for case_id, reason in (
        ("ODM3-TC-ID-01", "requires actual unified-agent enrollment and authenticated WSS/session observation"),
        ("ODM3-TC-ID-04", "requires a deliberately mismatched host-configured agent and ownership API session"),
        ("ODM3-TC-ID-06", "requires BFF ownership-claim replay and actual WSS ticket-consumption observation"),
        ("ODM3-TC-ID-10", "requires active agent/session expiry plus the specified command write barrier"),
        ("ODM3-TC-ID-14", "requires deterministic in-process rotation/reconnect barrier; no approved external seam exists"),
    ):
        now = monotonic()
        target = (identities["B"] if case_id == "ODM3-TC-ID-04" else identities["A"])
        raw_results.append({"case_id": case_id, "status": "BLOCKED", "reason": reason,
                            "target_identity": target,
                            "started_monotonic": now, "ended_monotonic": now})

    # One result per normative case ID; retain repeated malformed/swap inputs as sub-observations.
    grouped = {}
    for item in raw_results:
        grouped.setdefault(item["case_id"], []).append(item)
    results = []
    precedence = {"PASS": 0, "BLOCKED": 1, "FAIL": 2}
    for case_id, observations in grouped.items():
        verdict = max((item["status"] for item in observations), key=lambda value: precedence.get(value, 2))
        if len(observations) == 1:
            result = observations[0]
        else:
            result = {"case_id": case_id, "status": verdict, "observations": observations,
                      "started_monotonic": min(item.get("started_monotonic", 0.0) for item in observations),
                      "ended_monotonic": max(item.get("ended_monotonic", 0.0) for item in observations),
                      "credential_plaintext_recorded": False}
        results.append(result)
    return results
