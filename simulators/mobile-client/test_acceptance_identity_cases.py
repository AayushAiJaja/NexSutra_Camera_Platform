"""Focused checks for the canonical ODM identity acceptance probes."""

import json
import ssl
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE / "fixtures" / "acceptance"))
import identity_cases  # noqa: E402


class _Response:
    status = 401

    def __enter__(self):
        return self

    def __exit__(self, *_args):
        return False

    def read(self, _limit):
        return b'{"credential":"never-publish-this"}'


class _Opener:
    def __init__(self):
        self.request = None

    def open(self, request, timeout):
        self.request = request
        self.timeout = timeout
        return _Response()


class _FakeClient:
    def __init__(self):
        self.enroll_statuses = iter([401, 401, 401, 401, 400, 400, 400, 400, 401, 401, 401, 201])
        self.issued = []
        self.revoked = []

    def enroll(self, _device_id, _credential):
        return {"status": next(self.enroll_statuses), "document": None, "duration_ms": 1}

    def request(self, method, path, payload, *, admin=True, correlation=None):
        return {"status": 403 if not admin else 401, "document": None, "duration_ms": 1}

    def issue(self, device_id, camera_id, *, expires_at=None):
        self.issued.append(device_id)
        version = 1
        return {"status": 201, "duration_ms": 1,
                "document": {"device_id": device_id, "camera_id": camera_id,
                             "credential": "synthetic-private-credential", "credential_version": version,
                             "expires_at": expires_at}}

    def rotate(self, device_id, *, expires_at=None):
        return {"status": 200, "duration_ms": 1,
                "document": {"device_id": device_id, "credential": "synthetic-new-credential",
                             "credential_version": 2, "expires_at": expires_at}}

    def revoke(self, device_id):
        self.revoked.append(device_id)
        return {"status": 204, "duration_ms": 1, "document": None}


class IdentityCasesTests(unittest.TestCase):
    def test_client_requires_trusted_isolated_https_endpoint(self):
        context = ssl.create_default_context()
        for url in ("http://camera-platform-control:8097", "https://evil:8097", "https://camera-platform-control:8097/x"):
            with self.subTest(url=url), self.assertRaises(ValueError):
                identity_cases.CanonicalIdentityClient(url, "a" * 32, context)

    def test_client_rejects_unverified_or_hostname_unchecked_tls_contexts(self):
        for context in (ssl._create_unverified_context(),):
            with self.subTest(verify_mode=context.verify_mode, check_hostname=context.check_hostname), self.assertRaises(ValueError):
                identity_cases.CanonicalIdentityClient(
                    "https://camera-platform-control:8097", "a" * 32, context)
        context = ssl.create_default_context()
        context.check_hostname = False
        with self.assertRaises(ValueError):
            identity_cases.CanonicalIdentityClient(
                "https://camera-platform-control:8097", "a" * 32, context)

    def test_request_uses_bearer_only_for_admin_and_never_returns_secret_fields(self):
        context, opener = ssl.create_default_context(), _Opener()
        with patch.object(identity_cases.urllib.request, "build_opener", return_value=opener):
            client = identity_cases.CanonicalIdentityClient(
                "https://camera-platform-control:8097", "admin-secret-value-is-private-123", context)
        result = client.request("POST", "/device/v1/enroll", {"device_id": "device-a"}, admin=False)
        self.assertNotIn("Authorization", opener.request.headers)
        self.assertEqual(opener.timeout, 5)
        safe = identity_cases._credential_result(result, expected=(401,), label="ODM3-TC-ID-03",
                                                  identity={"attempted_device_id": "device-a"})
        self.assertNotIn("never-publish-this", json.dumps(safe))
        self.assertNotIn("admin-secret-value-is-private-123", json.dumps(safe))

    def test_canonical_cases_are_unique_and_missing_inventory_fails_closed(self):
        client = _FakeClient()
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {"A": "private-device-credential-A-123456", "B": "private-device-credential-B-123456"}
        results = identity_cases.execute_identity_http_cases(
            client, ids, credentials, observe=lambda _ids: {"sessions": [], "publishers": [], "readers": []},
            sleep=lambda _seconds: None,
        )
        result_ids = [record["case_id"] for record in results]
        self.assertEqual(len(result_ids), len(set(result_ids)))
        self.assertTrue({"ODM3-TC-ID-02", "ODM3-TC-ID-03", "ODM3-TC-ID-05", "ODM3-TC-ID-07",
                         "ODM3-TC-ID-08", "ODM3-TC-ID-09", "ODM3-TC-ID-11", "ODM3-TC-ID-12",
                         "ODM3-TC-ID-13"}.issubset(result_ids))
        self.assertEqual(next(r for r in results if r["case_id"] == "ODM3-TC-ID-12")["status"], "BLOCKED")
        self.assertEqual(next(r for r in results if r["case_id"] == "ODM3-TC-ID-13")["status"], "BLOCKED")
        self.assertEqual(set(client.issued), set(client.revoked))
        serialized = json.dumps(results)
        self.assertNotIn("synthetic-private-credential", serialized)
        self.assertNotIn("synthetic-new-credential", serialized)
        self.assertNotIn(credentials["A"], serialized)
        self.assertNotIn(credentials["B"], serialized)

    def test_absent_state_observation_is_blocked_not_passed(self):
        client = _FakeClient()
        client = _FakeClient()
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {"A": "private-device-credential-A-123456", "B": "private-device-credential-B-123456"}
        with patch.object(identity_cases.time, "time", return_value=1000.0):
            results = identity_cases.execute_identity_http_cases(
                client, ids, credentials, observe=lambda _ids: None, sleep=lambda _seconds: None,
            )
        result = next(r for r in results if r["case_id"] == "ODM3-TC-ID-02")
        self.assertEqual(result["status"], "BLOCKED")

    def test_empty_or_malformed_state_inventory_is_blocked_not_passed(self):
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {"A": "private-device-credential-A-123456", "B": "private-device-credential-B-123456"}
        for malformed in ({}, {"A": {}, "B": {}},
                          {"A": {"device_id": "wrong", "camera_id": "camera-a", "sessions": ["s-a"],
                                 "publishers": ["p-a"], "readers": [], "commands": []},
                           "B": {"device_id": "device-b", "camera_id": "camera-b", "sessions": ["s-b"],
                                 "publishers": ["p-b"], "readers": [], "commands": []}}):
            with self.subTest(malformed=malformed):
                client = _FakeClient()
                results = identity_cases.execute_identity_http_cases(
                    client, ids, credentials, observe=lambda _ids, value=malformed: value,
                    sleep=lambda _seconds: None,
                )
                result = next(r for r in results if r["case_id"] == "ODM3-TC-ID-02")
                self.assertEqual(result["status"], "BLOCKED")

    def test_denial_requires_global_inventory_and_request_window_event_observer(self):
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {key: f"private-device-credential-{key}-123456" for key in ("A", "B")}
        runtime = {key: {"device_id": ids[key]["device_id"], "camera_id": ids[key]["camera_id"],
                         "sessions": [f"session-{key}"], "publishers": [f"publisher-{key}"],
                         "readers": [], "commands": []} for key in ("A", "B")}
        calls = 0
        first_watched = None

        def observer(watched):
            nonlocal calls, first_watched
            calls += 1
            if calls == 1:
                first_watched = watched
            value = {"device_ids": ["device-a", "device-b"], "credential_records": [],
                     "audit_events": [], "tickets": [], "sessions": [], "publishers": [],
                     "readers": [], "commands": [], "event_cursor": 4}
            if calls == 2:
                # A ticket was created and consumed within the request window;
                # final durable snapshots alone would show no difference.
                value.update({"event_cursor": 5, "event_window_start": 4, "events_since": [
                    {"event_id": 5, "device_id": first_watched[0], "kind": "ticket-created"}]})
            else:
                value.update({"event_window_start": 4, "events_since": []})
            return value

        client = _FakeClient()
        results = identity_cases.execute_identity_http_cases(
            client, ids, credentials, observe=lambda _ids: runtime,
            observe_global=observer, sleep=lambda _seconds: None,
        )
        unknown = next(item for item in results if item["case_id"] == "ODM3-TC-ID-02")
        self.assertEqual(unknown["status"], "FAIL")
        self.assertFalse(unknown["request_window_side_effect_free"])

    def test_unknown_and_admin_denials_detect_transient_external_identity_side_effects(self):
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {key: f"private-device-credential-{key}-123456" for key in ("A", "B")}
        runtime = {key: {"device_id": ids[key]["device_id"], "camera_id": ids[key]["camera_id"],
                         "sessions": [f"session-{key}"], "publishers": [f"publisher-{key}"],
                         "readers": [], "commands": []} for key in ("A", "B")}
        cursor = 0
        calls = 0
        transient_targets = {2: ("subpilot-probe-unknown-device", "subpilot-probe-unknown-camera"),
                             18: ("subpilot-probe-unauthorized-device", "subpilot-probe-unauthorized-camera")}

        def observer(_watched):
            nonlocal cursor, calls
            calls += 1
            before_cursor = cursor
            events = []
            if calls in transient_targets:
                device_id, camera_id = transient_targets[calls]
                cursor += 1
                events = [{"event_id": cursor, "device_id": device_id,
                           "camera_id": camera_id, "kind": "created-and-removed-ticket"}]
            return {"device_ids": ["device-a", "device-b"], "credential_records": [],
                    "audit_events": [], "tickets": [], "sessions": [], "publishers": [],
                    "readers": [], "commands": [], "event_cursor": cursor,
                    "event_window_start": before_cursor, "events_since": events}

        results = identity_cases.execute_identity_http_cases(
            _FakeClient(), ids, credentials, observe=lambda _ids: runtime,
            observe_global=observer, unknown_device_id="subpilot-probe-unknown-device",
            unknown_camera_id="subpilot-probe-unknown-camera",
            unauthorized_device_id="subpilot-probe-unauthorized-device",
            unauthorized_camera_id="subpilot-probe-unauthorized-camera",
            sleep=lambda _seconds: None,
        )
        by_id = {item["case_id"]: item for item in results}
        self.assertEqual(by_id["ODM3-TC-ID-02"]["status"], "FAIL")
        self.assertFalse(by_id["ODM3-TC-ID-02"]["request_window_side_effect_free"])
        self.assertEqual(by_id["ODM3-TC-ID-08"]["subcheck_status"], "FAIL")
        self.assertFalse(by_id["ODM3-TC-ID-08"]["request_window_side_effect_free"])

    def test_missing_global_observer_never_passes_unknown_or_admin_denial(self):
        ids = {key: {"device_id": f"device-{key.lower()}", "camera_id": f"camera-{key.lower()}"}
               for key in ("A", "B")}
        credentials = {key: f"private-device-credential-{key}-123456" for key in ("A", "B")}
        runtime = {key: {"device_id": ids[key]["device_id"], "camera_id": ids[key]["camera_id"],
                         "sessions": [f"session-{key}"], "publishers": [f"publisher-{key}"],
                         "readers": [], "commands": []} for key in ("A", "B")}
        results = identity_cases.execute_identity_http_cases(
            _FakeClient(), ids, credentials, observe=lambda _ids: runtime,
            sleep=lambda _seconds: None,
        )
        for case_id in ("ODM3-TC-ID-02", "ODM3-TC-ID-08"):
            with self.subTest(case_id=case_id):
                result = next(item for item in results if item["case_id"] == case_id)
                observed = result.get("subcheck_status", result["status"])
                self.assertEqual(observed, "BLOCKED")


if __name__ == "__main__":
    unittest.main()
