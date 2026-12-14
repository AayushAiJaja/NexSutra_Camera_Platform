"""SIM-01 UI contract and optional real MediaMTX browser checks.

Stubbed tests verify only dashboard wiring. Live tests require actual camera,
middleware, MediaMTX, and browser playback; they never synthesize video frames.
"""
import json
import hashlib
import os
import re
import secrets
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import subprocess
import sys
import socket
import ssl
import stat
import threading
import time
import traceback
from datetime import datetime, timedelta, timezone
from urllib.request import Request, urlopen
from urllib.request import HTTPPasswordMgrWithDefaultRealm, HTTPBasicAuthHandler, build_opener
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qsl, urljoin, urlsplit
import unittest

ROOT = Path(__file__).resolve().parent
DEPS = None if os.environ.get("SIM01_INTERNAL_BROWSER", "").strip() == "1" else ROOT.parents[1] / "virtual-devices" / ".test-deps"
if DEPS is not None and DEPS.exists():
    import sys
    sys.path.insert(0, str(DEPS))
from playwright.sync_api import sync_playwright
from odm_acceptance_runtime import (post_subscriber_command, wait_for_authenticated_agent,
                                    wait_for_device_command_ready)

_SIM01_BROWSER_RUNTIME_EVENTS = []
_SIM01_CURRENT_CASE = "unscoped"


class QuietHandler(SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(ROOT), **kwargs)

    def log_message(self, *_args):
        pass


def chromium(playwright):
    args = ["--autoplay-policy=no-user-gesture-required"]
    authentik_origin = os.environ.get("SIM01_AUTHENTIK_ORIGIN", "").strip()
    if _internal_browser():
        pins = os.environ.get("SIM01_ACCEPTANCE_TLS_SPKI_HASHES", "").strip()
        hashes = [pin.strip() for pin in pins.split(",") if pin.strip()]
        try:
            import base64
            if not hashes or any(len(base64.b64decode(pin, validate=True)) != 32 for pin in hashes):
                raise ValueError("invalid SPKI digest")
        except Exception:
            raise AssertionError("SIM01_ACCEPTANCE_TLS_SPKI_HASHES must contain comma-separated base64 SHA-256 SPKI hashes") from None
        args.append(f"--ignore-certificate-errors-spki-list={','.join(hashes)}")
    elif authentik_origin:
        parsed = urlsplit(authentik_origin)
        if parsed.scheme != "https" or parsed.hostname != "authentik.test" or not parsed.port:
            raise AssertionError("SIM01_AUTHENTIK_ORIGIN must be an https://authentik.test:<port> origin")
        args.append("--host-resolver-rules=MAP authentik.test 127.0.0.1")
        spki_hash = os.environ.get("SIM01_AUTHENTIK_CERT_SPKI", "").strip()
        try:
            import base64
            if len(base64.b64decode(spki_hash, validate=True)) != 32:
                raise ValueError("invalid SPKI digest length")
        except Exception:
            raise AssertionError("SIM01_AUTHENTIK_CERT_SPKI must be the base64 SHA-256 SPKI hash for the isolated Authentik certificate") from None
        args.append(f"--ignore-certificate-errors-spki-list={spki_hash}")
    try:
        browser = playwright.chromium.launch(channel="chrome", headless=True, args=args)
    except Exception:
        browser = playwright.chromium.launch(headless=True, args=args)
    browser._sim01_close_requested = False
    browser.on("disconnected", lambda: _SIM01_BROWSER_RUNTIME_EVENTS.append({
        "case": _SIM01_CURRENT_CASE,
        "event": "chromium-process-disconnected",
        "intentional_close": browser._sim01_close_requested,
    }))
    close_browser = browser.close

    def close_with_event_marker(*close_args, **close_kwargs):
        browser._sim01_close_requested = True
        return close_browser(*close_args, **close_kwargs)

    browser.close = close_with_event_marker
    return browser


def _instrument_rtc(context):
    # Test-only instrumentation, injected into the existing MediaMTX player.
    # It observes Pion/MediaMTX's existing RTCPeerConnection; it adds no player.
    context.add_init_script("""
      (() => {
        const Native = window.RTCPeerConnection;
        if (!Native || Native.__sim01Observed) return;
        window.__sim01PeerConnections = [];
        function ObservedPeerConnection(...args) {
          const pc = new Native(...args);
          window.__sim01PeerConnections.push(pc);
          return pc;
        }
        ObservedPeerConnection.prototype = Native.prototype;
        Object.setPrototypeOf(ObservedPeerConnection, Native);
        ObservedPeerConnection.__sim01Observed = true;
        window.RTCPeerConnection = ObservedPeerConnection;
        window.__sim01WhepDiagnostics = window.__sim01WhepDiagnostics || [];
        window.addEventListener('message', event => {
          if (event.origin === location.origin && event.data?.type === 'SIM01_WHEP_DIAGNOSTIC') {
            window.__sim01WhepDiagnostics.push(event.data);
          }
        });
        if (!window.__sim01FetchObserved) {
          const nativeFetch = window.fetch.bind(window);
          window.fetch = async (...args) => {
            const response = await nativeFetch(...args);
            let requestURL;
            try { requestURL = new URL(typeof args[0] === 'string' ? args[0] : args[0].url, location.href); } catch (_) { return response; }
            if (requestURL.hostname === 'mediamtx.test' && requestURL.pathname.endsWith('/whep') && !response.ok) {
              const body = await response.clone().text().catch(() => '');
              const diagnostic = {type:'SIM01_WHEP_DIAGNOSTIC', status:response.status, body};
              if (window === window.top) window.__sim01WhepDiagnostics.push(diagnostic);
              else window.parent.postMessage(diagnostic, location.origin);
            }
            return response;
          };
          window.__sim01FetchObserved = true;
        }
      })();
    """)


def test_dashboard_has_four_independent_client_panels_and_controls(origin):
    with sync_playwright() as p:
        browser = chromium(p)
        page = browser.new_page()
        page.goto(origin, wait_until="load")
        assert page.locator(".client").count() == 4
        assert [page.locator(".client h2").nth(i).inner_text() for i in range(4)] == [f"Subscriber {letter}" for letter in "ABCD"]
        assert page.locator(".client [data-subscriber]").count() == 4
        assert page.locator(".client [data-camera]").count() == 4
        assert page.locator(".client [data-play]").count() == 4
        assert "sign in with authentik" in page.locator(".subhead").inner_text().lower()
        assert page.locator(".client .subscriber-auth-button").count() == 4
        assert page.locator(".client [data-camera]:visible").count() == 0
        assert page.locator(".client [data-play]:visible").count() == 0
        browser.close()


def test_authenticated_claim_form_uses_existing_csrf_route_and_clears_proof(origin):
    """The manual-only UI submits the secure claim API without exposing proof in a URL."""
    with sync_playwright() as p:
        browser = chromium(p)
        page = browser.new_page()
        camera_id = "TM-CAM-9001"
        claim_requests = []
        owned = False

        def api_route(route):
            nonlocal owned
            request = route.request
            path = request.url.split("?", 1)[0]
            if path.endswith("/api/v1/auth/session"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"subject": "subpilot-05", "csrf_token": "synthetic-csrf-token"}))
            elif path.endswith("/api/v1/demo-subscribers/subpilot-05/cameras"):
                items = [{"camera": {"camera_id": camera_id, "display_name": "Synthetic ODM camera"}}] if owned else []
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": items}))
            elif path.endswith(f"/api/v1/cameras/{camera_id}/claim"):
                claim_requests.append({"csrf": request.headers.get("x-csrf-token"), "body": request.post_data_json,
                                      "url_has_proof": "one-time-synthetic-proof" in request.url})
                if request.post_data_json == {"claim_secret": "one-time-synthetic-proof"}:
                    owned = True
                    route.fulfill(status=201, content_type="application/json", body=json.dumps({"camera_id": camera_id, "ownership": "CLAIMED"}))
                else:
                    route.fulfill(status=403, content_type="application/json", body=json.dumps({"error": {"message": "denied"}}))
            elif path.endswith("/api/v1/auth/logout"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"status": "signed_out"}))
            elif path.endswith(f"/api/v1/cameras/{camera_id}/capabilities"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": []}))
            elif path.endswith(f"/api/v1/demo-subscribers/subpilot-05/cameras/{camera_id}/runtime"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"state": "online"}))
            else:
                route.fulfill(status=404, content_type="application/json", body=json.dumps({"error": {"message": "not found"}}))

        page.route("**/api/**", api_route)
        page.goto(origin + "?subscriber1=subpilot-05", wait_until="load")
        panel = page.locator(".client").nth(0)
        claim_form = panel.locator(".claim-panel")
        claim_form.wait_for(state="visible")
        assert page.locator(".client").nth(1).locator(".claim-panel").is_hidden()
        claim_form.get_by_label("Camera ID to claim").fill(camera_id)
        claim_form.get_by_label("One-time camera claim proof").fill("one-time-synthetic-proof")
        claim_form.get_by_role("button", name="Claim camera").click()
        panel.locator(f'[data-camera] option[value="{camera_id}"]').wait_for(state="attached", timeout=5000)
        assert len(claim_requests) == 1
        assert claim_requests[0]["csrf"] == "synthetic-csrf-token"
        assert claim_requests[0]["body"] == {"claim_secret": "one-time-synthetic-proof"}
        assert claim_requests[0]["url_has_proof"] is False
        assert claim_form.get_by_label("One-time camera claim proof").input_value() == ""
        claim_form.get_by_label("One-time camera claim proof").fill("synthetic-denied-proof")
        claim_form.get_by_role("button", name="Claim camera").click()
        page.get_by_text("Claim was denied for this signed-in subscriber.").wait_for(timeout=5000)
        assert claim_form.get_by_label("One-time camera claim proof").input_value() == ""
        claim_form.get_by_label("One-time camera claim proof").fill("synthetic-logout-proof")
        panel.get_by_role("button", name="Sign out").click()
        assert claim_form.get_by_label("One-time camera claim proof").input_value() == ""
        browser.close()


def test_assignment_errors_are_client_specific_and_no_camera_stop_is_sent(origin):
    with sync_playwright() as p:
        browser = chromium(p)
        page = browser.new_page()
        requests = []
        page.on("request", lambda request: requests.append(request))
        page.route("**/api/v1/auth/session", lambda route: route.fulfill(status=200, content_type="application/json", body=json.dumps({"subject": "demo-one", "csrf_token": "test-csrf"})))
        page.route("**/api/v1/demo-subscribers/**/cameras", lambda route: route.fulfill(status=403, content_type="application/json", body=json.dumps({"error": {"message": "camera assignment denied"}})))
        page.goto(origin, wait_until="load")
        first = page.locator(".client").nth(0)
        first.locator("[data-subscriber]").fill("demo-one")
        first.locator("[data-subscriber]").press("Tab")
        first.locator("[data-state]").wait_for()
        page.wait_for_timeout(150)
        assert "camera assignment denied" in first.locator("[data-status]").inner_text()
        assert page.locator(".client").nth(1).locator("[data-state]").inner_text() == "SIGNED OUT"
        assert not any("stop_stream" in (request.post_data or "") for request in requests)
        browser.close()


def test_protected_api_401_stops_viewer_but_network_failure_keeps_session(origin):
    """Only a confirmed API 401 expires the browser session and local player."""
    with sync_playwright() as p:
        browser = chromium(p)
        page = browser.new_page()
        grant_created = False
        runtime_failure = ""
        camera_id = "TM-CAM-0004"

        def api_route(route):
            nonlocal grant_created
            path = route.request.url.split("?", 1)[0]
            if path.endswith("/api/v1/auth/session"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"subject": "basnet1", "csrf_token": "test-csrf"}))
            elif path.endswith("/api/v1/demo-subscribers/basnet1/cameras"):
                item = {"camera": {"camera_id": camera_id, "display_name": "401 test camera"}}
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": [item]}))
            elif path.endswith(f"/api/v1/demo-subscribers/basnet1/cameras/{camera_id}/runtime"):
                if grant_created and runtime_failure == "network":
                    route.abort("failed")
                elif grant_created and runtime_failure == "401":
                    route.fulfill(status=401, content_type="application/json", body=json.dumps({"error": {"code": "UNAUTHENTICATED"}}))
                else:
                    route.fulfill(status=200, content_type="application/json", body=json.dumps({"state": "online", "stream_state": "STREAMING"}))
            elif path.endswith("/commands"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"success": True}))
            elif path.endswith(f"/api/v1/cameras/{camera_id}/profiles"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": [{"camera_profile_id": "camprof_tm_virtual_main"}]}))
            elif path.endswith(f"/api/v1/cameras/{camera_id}/capabilities"):
                route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": []}))
            elif path.endswith(f"/api/v1/cameras/{camera_id}/media-sessions"):
                grant_created = True
                now = time.time()
                iso = lambda timestamp: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(timestamp))
                route.fulfill(status=201, content_type="application/json", body=json.dumps({
                    "session_id": "browser-401-session", "created_at": iso(now),
                    "expires_at": iso(now + 900), "media_credential": "test-only-grant-credential-0001",
                    "playback_url": "http://mediamtx.test/integration/whep",
                }))
            else:
                route.fulfill(status=404, content_type="application/json", body=json.dumps({"error": {"message": "not found"}}))

        page.route("**/api/**", api_route)
        page.route("**/whep-player.html", lambda route: route.fulfill(
            status=200, content_type="text/html", body="""<!doctype html><script>
              addEventListener('message', e => {
                if (e.data?.type === 'START') parent.postMessage({type:'READY'}, location.origin);
                if (e.data?.type === 'STOP') parent.postMessage({type:'STOPPED'}, location.origin);
              });
            </script>"""))
        page.goto(f"{origin}?apiBase={origin}", wait_until="load")
        panel = page.locator('.client[data-client="0"]')
        panel.locator("[data-play]").wait_for(state="visible")
        page.wait_for_function("document.querySelector('.client[data-client=\"0\"] [data-play]').disabled === false")
        panel.locator("[data-play]").click()
        deadline = time.monotonic() + 10
        while not grant_created and time.monotonic() < deadline:
            page.wait_for_timeout(50)
        assert grant_created, "browser did not create its protected media session"
        panel.locator("iframe[data-player]").wait_for(state="attached")

        runtime_failure = "network"
        panel.locator("[data-status]").filter(has_text="temporarily unavailable").wait_for(timeout=5000)
        assert panel.locator(".subscriber-auth-button").inner_text() == "Sign out"
        assert panel.locator("iframe[data-player]").count() == 1, "transient network failure should preserve the player"

        runtime_failure = "401"
        page.wait_for_function("document.querySelector('.client[data-client=\"0\"] .subscriber-auth-button').textContent === 'Sign in with Authentik'", timeout=10000)
        assert panel.locator("iframe[data-player]").count() == 0, "confirmed API 401 should stop local playback"
        assert panel.locator("[data-state]").inner_text() == "SIGNED OUT"
        browser.close()


def test_auth_ui_login_logout_stale_session_and_second_login(origin):
    """Exercise browser auth states against a deterministic mock camera API.

    This verifies the static UI and browser cookie behavior only; the backend
    OIDC callback, Authentik application, and token exchange are not involved.
    """
    with sync_playwright() as p:
        browser = chromium(p)
        context = browser.new_context()
        context.add_cookies([{
            "name": "idp_session", "value": "synthetic-existing-idp-cookie",
            "domain": "auth.test", "path": "/", "httpOnly": True,
            "secure": False, "sameSite": "Lax",
        }])
        page = context.new_page()
        active_session = None
        assignment_requests = []
        auth_requests = []
        auth_cookie_requests = []
        logout_requests = []

        def auth_session(route):
            if active_session:
                route.fulfill(status=200, content_type="application/json", body=json.dumps(active_session))
            else:
                route.fulfill(status=401, content_type="application/json", body=json.dumps({"error": {"message": "not authenticated"}}))

        def start_login(route):
            number = len(auth_requests) + 1
            auth_url = f"https://auth.test/application/o/authorize?client_id=sim01&state=synthetic-{number}"
            auth_requests.append({"url": auth_url, "number": number})
            route.fulfill(status=201, content_type="application/json", body=json.dumps({"authorization_url": auth_url}))

        def logout(route):
            nonlocal active_session
            active_session = None
            logout_requests.append(route.request.headers)
            # Older server responses may include an IdP logout URL. Ordinary
            # NexSutra application logout must ignore it and stay on this origin.
            route.fulfill(status=200, content_type="application/json", body=json.dumps({
                "logout_url": "https://auth.test/application/o/sim01/end-session/",
            }))

        page.route("**/api/v1/auth/session", auth_session)
        page.route("**/api/v1/auth/sessions", start_login)
        page.route("**/api/v1/auth/logout", logout)
        page.route("**/api/v1/demo-subscribers/**/cameras", lambda route: (assignment_requests.append(route.request.url), route.fulfill(status=200, content_type="application/json", body=json.dumps({"items": []}))))
        def mock_idp(route):
            auth_cookie_requests.append(route.request.headers.get("cookie", ""))
            route.fulfill(status=200, content_type="text/html", body="synthetic identity provider")

        context.route("https://auth.test/**", mock_idp)

        page.goto(origin, wait_until="load")
        panel = page.locator(".client").nth(0)
        button = panel.locator(".subscriber-auth-button")
        with page.expect_request("**/api/v1/auth/sessions"):
            button.click()
        page.wait_for_url("https://auth.test/application/o/authorize**")
        assert "prompt=" not in page.url, page.url

        # Model Authentik returning to the camera UI after its OIDC callback.
        active_session = {"subject": "basnet1", "csrf_token": "ui-test-csrf", "session_id": "session-1"}
        page.goto(origin, wait_until="load")
        with page.expect_response("**/api/v1/auth/session") as authenticated_check:
            page.evaluate("window.dispatchEvent(new Event('focus'))")
        assert authenticated_check.value.status == 200
        panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
        assert panel.locator("[data-camera]").is_visible()
        assert assignment_requests, "authenticated browser should load its assignment"

        with page.expect_request("**/api/v1/auth/logout"):
            panel.locator(".subscriber-auth-button").click()
        page.wait_for_function("document.querySelector('.client .subscriber-auth-button').textContent === 'Sign in with Authentik'")
        assert page.url.startswith(origin), f"application logout navigated away: {page.url}"
        assert len(logout_requests) == 1
        assert logout_requests[0].get("x-csrf-token") == "ui-test-csrf"
        assert panel.locator(".identity label").nth(1).evaluate("node => node.hidden")
        assert not panel.locator("[data-camera]").is_visible()

        # The next session check rejects the stale browser session and must not
        # issue another protected assignment request.
        assignment_count_after_logout = len(assignment_requests)
        with page.expect_response("**/api/v1/auth/session") as stale_check:
            page.evaluate("window.dispatchEvent(new Event('focus'))")
        assert stale_check.value.status == 401
        panel.locator(".subscriber-auth-status").get_by_text("Signed out", exact=True).wait_for()
        panel.locator(".subscriber-auth-button").get_by_text("Sign in with Authentik", exact=True).wait_for()
        assert len(assignment_requests) == assignment_count_after_logout

        # A second start uses the normal OIDC entry point; the mock IdP cookie
        # remains in this browser context, while app logout stays local.
        with page.expect_request("**/api/v1/auth/sessions"):
            panel.locator(".subscriber-auth-button").click()
        page.wait_for_url("https://auth.test/application/o/authorize**")
        assert "prompt=" not in page.url, page.url
        assert len(auth_requests) == 2
        assert len(auth_cookie_requests) == 2, auth_cookie_requests
        assert all("idp_session=synthetic-existing-idp-cookie" in headers for headers in auth_cookie_requests), auth_cookie_requests

        # Model the successful OIDC callback returning to the app. The second
        # BFF session is distinct and survives a dashboard refresh.
        active_session = {"subject": "basnet1", "csrf_token": "ui-test-csrf-2", "session_id": "session-2"}
        page.goto(origin, wait_until="load")
        with page.expect_response("**/api/v1/auth/session") as second_check:
            page.evaluate("window.dispatchEvent(new Event('focus'))")
        assert second_check.value.status == 200
        assert second_check.value.json()["session_id"] == "session-2"
        panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
        page.reload(wait_until="load")
        panel = page.locator(".client").nth(0)
        panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
        assert active_session["session_id"] == "session-2"

        # Exercise two more same-browser app logout / OIDC return cycles.
        # Each return is simulated at the dashboard boundary; this remains a
        # frontend contract test, not evidence of a real Authentik callback.
        for cycle in (3, 4):
            with page.expect_request("**/api/v1/auth/logout"):
                panel.locator(".subscriber-auth-button").click()
            panel.locator(".subscriber-auth-button").get_by_text("Sign in with Authentik", exact=True).wait_for()
            assert page.url.startswith(origin)
            active_session = {"subject": "basnet1", "csrf_token": f"ui-test-csrf-{cycle}", "session_id": f"session-{cycle}"}
            with page.expect_request("**/api/v1/auth/sessions"):
                panel.locator(".subscriber-auth-button").click()
            page.wait_for_url("https://auth.test/application/o/authorize**")
            page.goto(origin, wait_until="load")
            panel = page.locator(".client").nth(0)
            panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
            page.reload(wait_until="load")
            panel = page.locator(".client").nth(0)
            panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
            assert active_session["session_id"] == f"session-{cycle}"
        context.close()
        browser.close()


def test_auth_ui_logout_pending_and_unknown_failure_states(origin):
    """Known invalidation and unknown BFF logout failures have distinct UI states."""
    scenarios = [
        ("MEDIA_TERMINATION_PENDING", "logout incomplete", True),
        ("SESSION_STORE_UNAVAILABLE", "session deletion could not be confirmed", False),
    ]
    for error_code, message, session_invalidated in scenarios:
        with sync_playwright() as p:
            browser = chromium(p)
            context = browser.new_context()
            page = context.new_page()
            page.route("**/api/v1/auth/session", lambda route: route.fulfill(
                status=200, content_type="application/json",
                body=json.dumps({"subject": "basnet1", "csrf_token": "ui-test-csrf"}),
            ))
            page.route("**/api/v1/auth/logout", lambda route: route.fulfill(
                status=503, content_type="application/json",
                body=json.dumps({"error": {"code": error_code, "message": message}}),
            ))
            page.route("**/api/v1/demo-subscribers/**/cameras", lambda route: route.fulfill(
                status=200, content_type="application/json", body=json.dumps({"items": []}),
            ))
            page.goto(origin, wait_until="load")
            panel = page.locator(".client").nth(0)
            panel.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
            panel.locator(".subscriber-auth-button").click()
            if session_invalidated:
                panel.locator(".subscriber-auth-status").get_by_text("Signed out; media termination is pending.").wait_for()
                assert panel.locator(".subscriber-auth-button").inner_text() == "Sign in with Authentik"
                assert not panel.locator("[data-camera]").is_visible()
            else:
                panel.locator(".subscriber-auth-status").get_by_text(f"Could not confirm sign-out: {message}").wait_for()
                assert panel.locator(".subscriber-auth-button").inner_text() == "Sign out"
            assert page.url.startswith(origin)
            context.close()
            browser.close()


def test_second_client_can_start_login_while_first_client_is_signed_in(origin):
    """Each client card can initiate an OIDC login, even with another subject active.

    SIM-01 has one shared browser cookie: this checks sequential identity
    switching, not simultaneous per-card server sessions.
    """
    with sync_playwright() as p:
        browser = chromium(p)
        page = browser.new_page()
        requests = []

        page.route("**/api/v1/auth/session", lambda route: route.fulfill(
            status=200,
            content_type="application/json",
            body=json.dumps({"subject": "basnet1", "csrf_token": "ui-test-csrf"}),
        ))
        page.route("**/api/v1/demo-subscribers/**/cameras", lambda route: route.fulfill(
            status=200, content_type="application/json", body=json.dumps({"items": []}),
        ))

        def start_login(route):
            requests.append({"method": route.request.method, "body": route.request.post_data_json})
            route.fulfill(
                status=201,
                content_type="application/json",
                body=json.dumps({"authorization_url": "https://auth.test/application/o/authorize?state=second-client"}),
            )

        page.route("**/api/v1/auth/sessions", start_login)
        page.route("https://auth.test/**", lambda route: route.fulfill(status=200, content_type="text/html", body="synthetic identity provider"))
        page.goto(origin, wait_until="load")

        first = page.locator(".client").nth(0)
        first.locator(".subscriber-auth-status").get_by_text("Signed in as basnet1").wait_for()
        second = page.locator(".client").nth(1)
        button = second.locator(".subscriber-auth-button")
        assert button.inner_text() == "Sign in as basnet2"
        second.locator(".subscriber-auth-status").get_by_text(
            "Browser signed in as basnet1; selector does not switch identity. Sign in as basnet2 to start OIDC.",
            exact=True,
        ).wait_for()

        with page.expect_request("**/api/v1/auth/sessions") as start_request:
            button.click()
        assert start_request.value.method == "POST"
        assert requests == [{"method": "POST", "body": {"return_uri": origin + "/"}}]
        page.wait_for_url("https://auth.test/application/o/authorize**")
        assert "prompt=" not in page.url
        browser.close()


def _client_config(env_name, fixture_name):
    raw = os.environ.get(env_name, "")
    if not raw:
        fixture = ROOT / "fixtures" / fixture_name
        if fixture.is_file():
            raw = fixture.read_text()
        else:
            raise unittest.SkipTest(f"BLOCKED: {env_name} or {fixture} must contain four authorized assignments")
    try:
        entries = json.loads(raw)
    except json.JSONDecodeError as error:
        raise AssertionError(f"{env_name} is not valid JSON: {error}")
    if len(entries) != 4 or any(not item.get("subscriber_id") or not item.get("camera_id") for item in entries):
        raise AssertionError(f"{env_name} must contain exactly four objects with subscriber_id and camera_id")
    return entries


def _odm_client_config():
    raw = os.environ.get("SIM01_ODM_CLIENTS_JSON", "")
    if not raw:
        raise AssertionError("ODM acceptance cannot run without SIM01_ODM_CLIENTS_JSON")
    try:
        clients = json.loads(raw)
    except json.JSONDecodeError:
        raise AssertionError("SIM01_ODM_CLIENTS_JSON must be valid JSON; values are omitted from diagnostics") from None
    expected = {
        ("subpilot-05", "tenant-odm-01", "odm-device-9001", "TM-CAM-9001", "odm-agent-9001", "camprof_odm_001", 640, 360),
        ("subpilot-06", "tenant-odm-02", "odm-device-9002", "TM-CAM-9002", "odm-agent-9002", "camprof_odm_002", 800, 450),
    }
    if not isinstance(clients, list) or len(clients) != 2:
        raise AssertionError("SIM01_ODM_CLIENTS_JSON must contain exactly two ODM browser assignments")
    observed = []
    for item in clients:
        if not isinstance(item, dict):
            raise AssertionError("ODM browser assignments must be objects")
        if (not all(isinstance(item.get(key), str) and item.get(key).strip() for key in
                    ("subscriber_id", "tenant_id", "device_id", "camera_id", "path", "profile_id"))
                or type(item.get("width")) is not int or type(item.get("height")) is not int):
            raise AssertionError("ODM browser assignments contain invalid identity or dimension fields")
        observed.append((item.get("subscriber_id"), item.get("tenant_id"), item.get("device_id"), item.get("camera_id"), item.get("path"),
                         item.get("profile_id"), item.get("width"), item.get("height")))
    if len(set(observed)) != len(observed) or any(item not in expected for item in observed):
        raise AssertionError("ODM browser assignments must match the two distinct configured camera identities and profiles")
    if len({item["subscriber_id"] for item in clients}) != 2 or len({item["camera_id"] for item in clients}) != 2:
        raise AssertionError("ODM browser assignments must use independent subscribers and cameras")
    return clients


def test_odm_browser_assignment_contract(_origin):
    """The ODM browser selector fails closed for missing or misbound assignments."""
    name = "SIM01_ODM_CLIENTS_JSON"
    previous = os.environ.get(name)
    valid = [
        {"subscriber_id": "subpilot-05", "tenant_id": "tenant-odm-01", "device_id": "odm-device-9001", "camera_id": "TM-CAM-9001", "path": "odm-agent-9001",
         "profile_id": "camprof_odm_001", "width": 640, "height": 360},
        {"subscriber_id": "subpilot-06", "tenant_id": "tenant-odm-02", "device_id": "odm-device-9002", "camera_id": "TM-CAM-9002", "path": "odm-agent-9002",
         "profile_id": "camprof_odm_002", "width": 800, "height": 450},
    ]
    try:
        os.environ.pop(name, None)
        try:
            _odm_client_config()
        except AssertionError:
            pass
        else:
            raise AssertionError("ODM browser assignment validator accepted missing required configuration")
        os.environ[name] = json.dumps(valid)
        assert _odm_client_config() == valid
        for invalid in (valid[:1], [{**valid[0], "camera_id": "TM-CAM-9002"}, valid[1]],
                        [{**valid[0], "width": 800}, valid[1]]):
            os.environ[name] = json.dumps(invalid)
            try:
                _odm_client_config()
            except AssertionError:
                continue
            raise AssertionError("ODM browser assignment validator accepted missing or misbound identity data")
        print("ODM_BROWSER_ASSIGNMENT_CONTRACT " + json.dumps({"valid_mapping": "PASS",
              "missing_camera": "REJECTED", "duplicate_camera": "REJECTED",
              "wrong_dimensions": "REJECTED"}), flush=True)
    finally:
        if previous is None:
            os.environ.pop(name, None)
        else:
            os.environ[name] = previous


def _assert_unique_client_assignments(clients):
    subscribers = [item["subscriber_id"] for item in clients]
    cameras = [item["camera_id"] for item in clients]
    if len(clients) != 4 or len(set(subscribers)) != 4 or len(set(cameras)) != 4:
        raise AssertionError("secure SIM-01 acceptance requires four distinct subscribers and four distinct cameras")


def _sim01_api_base():
    base = os.environ.get("SIM01_API_BASE", "").strip()
    parsed = urlsplit(base)
    if _internal_browser():
        if parsed.scheme != "https" or parsed.hostname != "subscriber.test" or parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
            raise AssertionError("internal SIM01_API_BASE must be https://subscriber.test")
        return base.rstrip("/")
    if parsed.scheme != "http" or parsed.hostname not in {"localhost", "127.0.0.1", "::1"} or not parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        raise AssertionError("SIM01_API_BASE must be an explicit loopback HTTP origin for the isolated camera platform")
    return base.rstrip("/")


def _sim01_ui_origin():
    origin = os.environ.get("SIM01_UI_ORIGIN", "").strip()
    parsed = urlsplit(origin)
    if _internal_browser():
        if parsed.scheme != "https" or parsed.hostname != "subscriber.test" or parsed.port or parsed.username or parsed.password or parsed.path or parsed.query or parsed.fragment:
            raise AssertionError("internal SIM01_UI_ORIGIN must be https://subscriber.test")
        return origin.rstrip("/")
    if parsed.scheme != "http" or parsed.hostname != "localhost" or not parsed.port or parsed.username or parsed.password or parsed.path or parsed.query or parsed.fragment:
        raise AssertionError("SIM01_UI_ORIGIN must be an explicit http://localhost:<port> origin")
    return origin.rstrip("/")


def _sim01_oidc_users(clients):
    raw = os.environ.get("SIM01_OIDC_USERS_JSON", "")
    if not raw:
        raise unittest.SkipTest("BLOCKED: isolated SIM-01 synthetic OIDC users are not configured")
    try:
        users = json.loads(raw)
    except json.JSONDecodeError:
        raise AssertionError("SIM01_OIDC_USERS_JSON must be valid JSON; credential values are omitted from diagnostics") from None
    if not isinstance(users, dict) or any(
        not isinstance(users.get(client["subscriber_id"]), dict)
        or not users[client["subscriber_id"]].get("username")
        or not users[client["subscriber_id"]].get("password")
        for client in clients
    ):
        raise AssertionError("SIM01_OIDC_USERS_JSON must map each configured subscriber to username/password values")
    return users


def _sim01_claim_secrets(clients):
    return _claim_secrets_for(clients, "SIM01_CLAIM_SECRETS_FILE")


def _claim_secrets_for(clients, env_name):
    raw_path = os.environ.get(env_name, "").strip()
    if not raw_path:
        raise unittest.SkipTest(f"BLOCKED: isolated {env_name} is not configured")
    path = Path(raw_path)
    try:
        info = path.lstat()
        resolved = path.resolve(strict=True)
    except OSError:
        raise unittest.SkipTest(f"BLOCKED: isolated {env_name} is unavailable") from None
    # The project-owned browser container mounts the test module at /tests,
    # rather than the repository tree. On the host, keep the stronger check
    # against the actual repository root; in the container, ensure the private
    # evidence file stays outside the read-only test mount.
    repository = ROOT.parents[1].resolve() if len(ROOT.parents) > 1 else ROOT.resolve()
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode) or stat.S_IMODE(info.st_mode) != 0o600 or info.st_uid != os.getuid() or resolved == repository or repository in resolved.parents:
        raise AssertionError(f"{env_name} must be a regular mode-0600 file outside the repository")
    if info.st_size > 16384:
        raise AssertionError(f"{env_name} exceeds the allowed fixture size")
    try:
        secrets = json.loads(resolved.read_text())
    except (OSError, json.JSONDecodeError):
        raise AssertionError(f"{env_name} must contain valid camera_id-to-secret JSON; values are omitted") from None
    camera_ids = {item["camera_id"] for item in clients}
    if not isinstance(secrets, dict) or any(not isinstance(secrets.get(camera_id), str) or not secrets[camera_id] for camera_id in camera_ids):
        raise AssertionError(f"{env_name} must contain a claim secret for each configured camera")
    return secrets


def _sim01_authentik_origin():
    origin = os.environ.get("SIM01_AUTHENTIK_ORIGIN", "").strip()
    parsed = urlsplit(origin)
    if _internal_browser():
        if parsed.scheme != "https" or parsed.hostname != "authentik.test" or parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
            raise AssertionError("internal SIM01_AUTHENTIK_ORIGIN must be https://authentik.test")
        return origin.rstrip("/")
    if parsed.scheme != "https" or parsed.hostname != "authentik.test" or not parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        raise AssertionError("SIM01_AUTHENTIK_ORIGIN must be a loopback-routed https://authentik.test:<port> origin")
    return origin.rstrip("/")


def _internal_browser():
    return os.environ.get("SIM01_INTERNAL_BROWSER", "").strip() == "1"


def _remember_private_acceptance_values(values):
    path_value = os.environ.get("SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE", "").strip()
    runtime_value = os.environ.get("SIM01_ACCEPTANCE_RUNTIME_DIR", "").strip()
    if not path_value or (not runtime_value and not _internal_browser()):
        raise AssertionError("private acceptance secret registry is unavailable")
    path = Path(path_value)
    if _internal_browser():
        evidence_dir = Path("/run/acceptance-evidence")
        try:
            directory_info = evidence_dir.lstat()
        except OSError:
            raise AssertionError("private acceptance evidence directory is unavailable") from None
        if path.parent != evidence_dir or path.parent.resolve() != evidence_dir.resolve() or not stat.S_ISDIR(directory_info.st_mode) or stat.S_ISLNK(directory_info.st_mode) or stat.S_IMODE(directory_info.st_mode) & 0o077:
            raise AssertionError("private acceptance secret registry must be directly inside the mounted private evidence directory")
        if path.exists() or path.is_symlink():
            info = path.lstat()
            if not stat.S_ISREG(info.st_mode) or stat.S_ISLNK(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) != 0o600:
                raise AssertionError("private acceptance secret registry must be a mode-0600 regular file")
    else:
        runtime = Path(runtime_value).resolve()
        if path.resolve().parent != (runtime / "evidence").resolve():
            raise AssertionError("private acceptance secret registry is outside the disposable runtime")
    existing = []
    if path.is_file():
        try:
            existing = json.loads(path.read_text())
        except json.JSONDecodeError:
            raise AssertionError("private acceptance secret registry is invalid") from None
    if not isinstance(existing, list):
        raise AssertionError("private acceptance secret registry has an invalid shape")
    values_to_store = sorted({item for item in existing + list(values) if isinstance(item, str) and len(item) >= 8})
    temporary = Path(str(path) + ".tmp")
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        json.dump(values_to_store, stream, separators=(",", ":"))
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)
    path.chmod(0o600)


def _criterion_status(name, status):
    print(f"ACCEPTANCE_CRITERION {name} {status}", flush=True)


def _criterion_check(name, condition, detail):
    _criterion_status(name, "PASS" if condition else "FAIL")
    if not condition:
        raise AssertionError(detail)


def _criterion_run(name, action):
    try:
        result = action()
    except MediaMTXUnavailableError as error:
        raise unittest.SkipTest(f"BLOCKED: {error}") from None
    except unittest.SkipTest:
        raise
    except Exception:
        _criterion_status(name, "FAIL")
        raise
    _criterion_status(name, "PASS")
    return result


def _criterion_attempt(name, action):
    """Record a reached failure without prematurely passing an aggregate check."""
    try:
        return action()
    except MediaMTXUnavailableError as error:
        raise unittest.SkipTest(f"BLOCKED: {name} could not be observed ({type(error).__name__})") from None
    except unittest.SkipTest:
        raise
    except Exception:
        _criterion_status(name, "FAIL")
        raise


def _criterion_group(name, actions):
    for action in actions:
        _criterion_attempt(name, action)
    _criterion_status(name, "PASS")


def _await_oidc_terminal_transition(page, callback_responses, authentik_origin, timeout=5):
    """Let an already-issued callback/navigation settle before rejecting a challenge."""
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if 303 in callback_responses or urlsplit(page.url).hostname != urlsplit(authentik_origin).hostname:
            return True
        page.wait_for_timeout(100)
    return 303 in callback_responses or urlsplit(page.url).hostname != urlsplit(authentik_origin).hostname


def _sign_in_sim01_oidc(page, origin, subscriber_id, user):
    """Complete real OIDC login through the isolated Authentik provider."""
    authentik_origin = _sim01_authentik_origin()
    api_base = os.environ["SIM01_API_BASE"].rstrip("/")
    page.goto(f"{origin}/?apiBase={api_base}", wait_until="load")
    panel = page.locator(".client").nth(0)
    panel.locator("[data-subscriber]").fill(subscriber_id)
    panel.locator("[data-subscriber]").press("Tab")
    callback_responses = []
    executor_responses = []
    challenge_history = []
    browser_errors = {"page": [], "console": [], "requests": [], "responses": [], "authentik_network": [], "websockets": []}
    phase = "Authentik login flow"
    page.on("pageerror", lambda error: browser_errors["page"].append(str(error)[:160]))
    page.on("console", lambda message: browser_errors["console"].append(message.text[:160]) if message.type == "error" else None)
    page.on("requestfailed", lambda request: browser_errors["requests"].append((f"{urlsplit(request.url).scheme}://{urlsplit(request.url).netloc}{urlsplit(request.url).path}", (request.failure or "")[:100])))
    def record_authentik_request(request):
        parts = urlsplit(request.url)
        if parts.hostname != "authentik.test" or "/api/" not in parts.path:
            return
        query = parse_qsl(parts.query, keep_blank_values=True)
        browser_errors["authentik_network"].append((request.method, parts.path, {"query_keys": sorted({key for key, _ in query}), "query_value_lengths": sorted(len(value) for _, value in query)}))
    page.on("request", record_authentik_request)
    page.on("response", lambda response: browser_errors["responses"].append((response.status, urlsplit(response.url).hostname, urlsplit(response.url).path)) if response.status >= 400 and urlsplit(response.url).hostname in {"authentik.test", urlsplit(api_base).hostname, urlsplit(origin).hostname} else None)
    page.on("response", lambda response: browser_errors["authentik_network"].append((response.status, urlsplit(response.url).path)) if urlsplit(response.url).hostname == "authentik.test" and "/api/" in urlsplit(response.url).path else None)
    page.on("response", lambda response: callback_responses.append(response.status) if "/auth/callback" in response.url else None)
    page.on("response", lambda response: executor_responses.append(response.status) if urlsplit(response.url).hostname == "authentik.test" and "/api/v3/flows/executor/" in urlsplit(response.url).path else None)
    page.on("websocket", lambda ws: browser_errors["websockets"].append(urlsplit(ws.url).path))
    with page.expect_response("**/api/v1/auth/sessions") as begin_response:
        panel.locator(".subscriber-auth-button").click()
    begin_status = begin_response.value.status
    try:
        phase = "navigation to Authentik"
        page.wait_for_url(f"{authentik_origin}/**", timeout=30000)
    except Exception:
        # An existing Authentik SSO session may complete the provider hop and
        # return through the BFF callback before Playwright observes the
        # intermediate provider URL. The callback/session checks below remain
        # the authority for successful authentication.
        if 303 not in callback_responses:
            current = urlsplit(page.url)
            safe_origin = f"{current.scheme}://{current.netloc}"
            raise AssertionError(f"OIDC provider navigation timed out (session-start HTTP {begin_status}; browser at {safe_origin}{current.path})") from None
    page.wait_for_load_state("domcontentloaded", timeout=30000)
    password_selector = 'input[name="password"], input[autocomplete="current-password"]'
    try:
        for stage_index in range(4):
            phase = f"Authentik challenge {stage_index + 1}"
            terminal_transition = lambda: 303 in callback_responses or urlsplit(page.url).hostname != "authentik.test"
            if terminal_transition():
                break
            # Authentik renders its flow challenge asynchronously after the
            # initial page shell. Locator.count() is immediate, so poll for a
            # supported challenge before deciding the fixture is incompatible.
            uid_field = page.locator('input[name="uidField"]:visible')
            visible_username = page.locator('input[name="username"]:visible, input[autocomplete="username"]:visible')
            deadline = time.monotonic() + 30
            visible_password = page.locator('input[name="password"]:visible, input[autocomplete="current-password"]:visible')
            while (not uid_field.count() and not visible_username.count()
                   and not visible_password.count()
                   and time.monotonic() < deadline
                   and 303 not in callback_responses
                   and urlsplit(page.url).hostname == "authentik.test"):
                page.wait_for_timeout(100)
            if terminal_transition():
                break
            try:
                if uid_field.count():
                    uid_field.first.fill(user["username"], timeout=10000)
                elif visible_username.count():
                    visible_username.first.fill(user["username"], timeout=10000)
                if terminal_transition():
                    break
                password_field = visible_password
                if password_field.count():
                    password_field.first.fill(user["password"], timeout=10000)
                if terminal_transition():
                    break
                if not uid_field.count() and not visible_username.count() and not password_field.count():
                    if _await_oidc_terminal_transition(page, callback_responses, authentik_origin):
                        break
                    raise AssertionError("Authentik presented an unsupported login challenge")
                button = page.locator('button[type="submit"]:visible, input[type="submit"]:visible').first
                button.wait_for(timeout=10000)
                if terminal_transition():
                    break
                challenge = {"step": stage_index + 1, "username_field": bool(uid_field.count() or visible_username.count()), "password_field": bool(password_field.count())}
                with page.expect_response(lambda response: urlsplit(response.url).hostname == "authentik.test" and "/api/v3/flows/executor/" in urlsplit(response.url).path, timeout=20000) as executor_response:
                    button.click()
            except Exception:
                if terminal_transition():
                    break
                raise
            challenge["http_status"] = executor_response.value.status
            challenge_history.append(challenge)
            page.wait_for_timeout(300)
            # A successful BFF callback is the terminal OIDC flow transition.
            # Some Authentik versions leave the prior challenge document alive
            # briefly while the callback redirect is already completing.
            if 303 in callback_responses or urlsplit(page.url).hostname != "authentik.test":
                break
        if 303 not in callback_responses and urlsplit(page.url).hostname == "authentik.test":
            raise AssertionError("Authentik login did not complete within four supported challenges")
        phase = "return navigation to subscriber"
        # The callback's 303 can be observed before Playwright commits the
        # resulting top-level navigation. Wait for the registered BFF origin;
        # session verification below remains the final success condition.
        page.wait_for_function("expected => window.location.origin === expected", arg=origin, timeout=30000)
        _remember_private_acceptance_values([cookie.get("value", "") for cookie in page.context.cookies()])
    except Exception as exc:
        current = urlsplit(page.url)
        safe_origin = f"{current.scheme}://{current.netloc}"
        page_text = " ".join(page.locator("body").inner_text(timeout=3000).split())[:240]
        page_text = page_text.replace(user["username"], "[synthetic-user]").replace(user["password"], "[redacted]")
        form_errors = page.locator("[role=alert], .pf-m-error, [data-testid*=error]").evaluate_all("elements => elements.map(element => element.innerText.trim()).filter(Boolean).slice(0, 5)")
        form_errors = [message.replace(user["username"], "[synthetic-user]").replace(user["password"], "[redacted]") for message in form_errors]
        runtime_dir = os.environ.get("SIM01_ACCEPTANCE_RUNTIME_DIR", "").strip()
        screenshot = ""
        if runtime_dir:
            page.screenshot(path=str(Path(runtime_dir) / "oidc-flow-failure.png"), full_page=True)
            screenshot = "; private screenshot captured"
        reason = str(exc) if isinstance(exc, AssertionError) else type(exc).__name__
        raise AssertionError(f"OIDC staged login failed ({phase}: {reason}; stages {challenge_history}; executor statuses {executor_responses}; callback statuses {callback_responses}; browser at {safe_origin}{current.path}; visible text {page_text}; form errors {form_errors}; browser diagnostics {browser_errors}{screenshot})") from None
    if 303 not in callback_responses:
        raise AssertionError(f"Authentik callback redirect was not observed for synthetic subscriber {subscriber_id}")
    auth = page.evaluate("""async apiBase => {
      const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", api_base)
    if auth["status"] != 200 or auth["body"].get("subject") != subscriber_id or not auth["body"].get("csrf_token"):
        raise AssertionError(f"OIDC callback completed but BFF session verification failed (HTTP {auth['status']}; subject_matches={auth['body'].get('subject') == subscriber_id}; csrf_present={bool(auth['body'].get('csrf_token'))}; browser_error_responses={browser_errors['responses']})")
    print("OIDC_BFF_SESSION " + json.dumps({"callback_statuses": callback_responses, "session_status": auth["status"], "subject": auth["body"].get("subject")}), flush=True)
    _criterion_status("Authentik login", "PASS")
    try:
        panel.locator(".subscriber-auth-status").get_by_text(f"Signed in as {subscriber_id}", exact=True).wait_for(timeout=20000)
    except Exception:
        raise AssertionError(f"BFF session verified but subscriber dashboard did not render signed-in state (HTTP 200; browser_error_responses={browser_errors['responses']})") from None
    return panel, auth["body"]


def _claim_sim01_camera(page, camera_id, csrf_token, claim_secret):
    api_base = os.environ["SIM01_API_BASE"].rstrip("/")
    result = page.evaluate("""async ({apiBase, camera, csrf, secret}) => {
      const response = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}/claim`, {
        method: 'POST', credentials: 'include',
        headers: {'Content-Type': 'application/json', 'X-CSRF-Token': csrf},
        body: JSON.stringify({claim_secret: secret}),
      });
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", {"apiBase": api_base, "camera": camera_id, "csrf": csrf_token, "secret": claim_secret})
    if result.get("status") != 201 or result.get("body", {}).get("ownership") != "CLAIMED":
        # Never include the one-time claim secret, request body, or session data.
        code = result.get("body", {}).get("error", {}).get("code", "unknown")
        raise AssertionError(f"trusted SIM-01 camera claim failed for {camera_id} (HTTP {result.get('status')}, code {code})")


class MediaMTXObservationError(AssertionError):
    """The secured MediaMTX observer endpoint rejected or malformed a request."""


class MediaMTXUnavailableError(RuntimeError):
    """The configured MediaMTX observer endpoint could not be reached."""


def _acceptance_project():
    project = os.environ.get("SIM01_ACCEPTANCE_PROJECT", "").strip()
    if project == "sim01" or not project.startswith("subpilot-") or len(project) < len("subpilot-") + 8:
        raise AssertionError("SIM01_ACCEPTANCE_PROJECT must be a unique subpilot-* project name; shared sim01 is prohibited")
    if any(not (character.islower() or character.isdigit() or character == "-") for character in project):
        raise AssertionError("SIM01_ACCEPTANCE_PROJECT contains unsupported characters")
    return project


def _media_observer_opener(base_url=None):
    username = os.environ.get("SIM01_MEDIAMTX_OBSERVER_USERNAME", "").strip()
    password = os.environ.get("SIM01_MEDIAMTX_OBSERVER_PASSWORD", "")
    if not username or not password:
        raise MediaMTXObservationError("SIM01 MediaMTX observer credentials are required; values are never included in diagnostics")
    base = base_url or os.environ.get("SIM01_MEDIAMTX_API", "").strip()
    if not base:
        raise MediaMTXUnavailableError("SIM01_MEDIAMTX_API is required for secured MediaMTX observation")
    parsed = urlsplit(base)
    expected_hosts = {"mediamtx"} if _internal_browser() else {"localhost", "127.0.0.1", "::1"}
    if parsed.scheme != "http" or parsed.hostname not in expected_hosts or (_internal_browser() and parsed.port != 9997) or (not _internal_browser() and not parsed.port) or parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ("", "/"):
        requirement = "the internal mediamtx HTTP origin" if _internal_browser() else "a loopback HTTP origin"
        raise MediaMTXObservationError(f"SIM-01 MediaMTX observer URL must be {requirement} without embedded credentials")
    manager = HTTPPasswordMgrWithDefaultRealm()
    manager.add_password(None, base.rstrip("/"), username, password)
    return build_opener(HTTPBasicAuthHandler(manager))


def _media_request(url, timeout=5):
    opener = _media_observer_opener()
    try:
        with opener.open(url, timeout=timeout) as response:
            return json.load(response)
    except HTTPError as error:
        if error.code in (401, 403):
            raise MediaMTXObservationError(f"SIM-01 MediaMTX observer authorization failed (HTTP {error.code})") from None
        raise MediaMTXObservationError(f"SIM-01 MediaMTX observer request failed (HTTP {error.code})") from None
    except (OSError, TimeoutError) as error:
        raise MediaMTXUnavailableError(f"SIM-01 MediaMTX observer service is unavailable ({type(error).__name__})") from None
    except ValueError:
        raise MediaMTXObservationError("SIM-01 MediaMTX observer returned invalid JSON") from None


def test_live_mediamtx_observer_authorization_fail_closed(_origin):
    """Prove missing and incorrect observer credentials cannot inspect a live API."""
    base = os.environ.get("SIM01_MEDIAMTX_API", "").strip().rstrip("/")
    if not base:
        raise AssertionError("SIM01_MEDIAMTX_API is required for secured MediaMTX observation")
    username = os.environ.get("SIM01_MEDIAMTX_OBSERVER_USERNAME", "")
    password = os.environ.get("SIM01_MEDIAMTX_OBSERVER_PASSWORD", "")
    if not username or not password:
        raise AssertionError("live observer acceptance requires explicit observer credentials")
    def verify_observer_authorization():
        try:
            os.environ.pop("SIM01_MEDIAMTX_OBSERVER_USERNAME", None)
            os.environ.pop("SIM01_MEDIAMTX_OBSERVER_PASSWORD", None)
            try:
                _media_request(f"{base}/v3/paths/list")
            except MediaMTXObservationError as error:
                assert "credentials are required" in str(error)
            else:
                raise AssertionError("MediaMTX observation accepted missing credentials")
            os.environ["SIM01_MEDIAMTX_OBSERVER_USERNAME"] = username
            os.environ["SIM01_MEDIAMTX_OBSERVER_PASSWORD"] = "invalid-acceptance-observer-password"
            try:
                _media_request(f"{base}/v3/paths/list")
            except MediaMTXObservationError as error:
                assert "authorization failed (HTTP 401)" in str(error) or "authorization failed (HTTP 403)" in str(error)
            else:
                raise AssertionError("MediaMTX observation accepted an invalid password")
        finally:
            os.environ["SIM01_MEDIAMTX_OBSERVER_USERNAME"] = username
            os.environ["SIM01_MEDIAMTX_OBSERVER_PASSWORD"] = password
        result = _media_request(f"{base}/v3/paths/list")
        assert isinstance(result.get("items"), list), "valid observer credentials could not list MediaMTX paths"
        print("MEDIAMTX_OBSERVER_AUTH " + json.dumps({"missing": "rejected", "invalid": "rejected", "valid": "accepted"}), flush=True)
    _criterion_run("Observer authorization failures", verify_observer_authorization)


def _live_prerequisites(api_base):
    # This is a live acceptance suite. Missing observer configuration and
    # authorization denial are failures, never fixture-unavailable skips.
    _acceptance_project()
    _media_observer_opener()
    mtx_base = os.environ["SIM01_MEDIAMTX_API"].rstrip("/")
    try:
        if not _internal_browser():
            _assert_acceptance_project_isolated()
        if _internal_browser():
            _assert_project_url(api_base, "subscriber.test", 443, "https")
            _assert_project_url(authentik_origin := _sim01_authentik_origin(), "authentik-gateway", 443, "https")
            _assert_project_url(os.environ.get("SIM01_MEDIA_ORIGIN", "https://mediamtx.test"), "mediamtx.test", 443, "https")
        else:
            _assert_project_url(api_base, "camera-platform", 8080, "http")
            _assert_project_url(mtx_base, "mediamtx", 9997, "http")
            authentik_origin = _sim01_authentik_origin()
            _assert_project_url(authentik_origin, "authentik-gateway", urlsplit(authentik_origin).port, "https")
        with urlopen(f"{api_base}/healthz", timeout=3):
            pass
    except HTTPError as error:
        raise AssertionError(f"SIM-01 camera-platform health check failed (HTTP {error.code})") from None
    except URLError as error:
        if isinstance(error.reason, ssl.SSLError):
            raise AssertionError("SIM-01 TLS certificate verification failed for the disposable subscriber origin") from None
        raise unittest.SkipTest(f"BLOCKED: isolated SIM-01 camera-platform is unavailable ({type(error.reason).__name__})") from None
    except (OSError, TimeoutError) as error:
        raise unittest.SkipTest(f"BLOCKED: isolated SIM-01 camera-platform is unavailable ({type(error).__name__})") from None
    try:
        _media_request(f"{mtx_base}/v3/paths/list", timeout=3)
    except MediaMTXObservationError:
        raise
    except MediaMTXUnavailableError as error:
        raise unittest.SkipTest(f"BLOCKED: isolated SIM-01 MediaMTX is unavailable ({error})") from None


def _api_json(api_base, path, method="GET", body=None):
    data = json.dumps(body).encode() if body is not None else None
    request = Request(api_base.rstrip("/") + path, data=data, method=method, headers={"Content-Type": "application/json"})
    with urlopen(request, timeout=15) as response:
        return json.load(response)


def _safe_sdp_diagnostics(sdp):
    """Keep negotiation shape while removing ICE and network credentials."""
    if not isinstance(sdp, str) or not sdp.startswith("v="):
        return ""
    safe = []
    candidate_count = 0
    for line in sdp.splitlines():
        if line.startswith("a=candidate:"):
            candidate_count += 1
        elif line.startswith(("v=", "s=", "t=", "m=", "a=group:", "a=mid:", "a=rtcp-mux", "a=rtcp-rsize", "a=sendrecv", "a=sendonly", "a=recvonly", "a=inactive", "a=rtpmap:", "a=fmtp:", "a=rtcp-fb:")):
            safe.append(line[:240])
        elif line.startswith("a=ice-ufrag:"):
            safe.append("a=ice-ufrag:[redacted]")
        elif line.startswith("a=ice-pwd:"):
            safe.append("a=ice-pwd:[redacted]")
        elif line.startswith("a=fingerprint:"):
            safe.append("a=fingerprint:[redacted]")
        elif line.startswith("a=setup:"):
            safe.append(line[:80])
    if candidate_count:
        safe.append(f"candidate_count={candidate_count}")
    return " | ".join(safe[:80])


def _safe_whep_error_text(body):
    registry = os.environ.get("SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE", "")
    if not registry:
        return "unavailable:redaction-registry"
    try:
        private_values = json.loads(Path(registry).read_text())
    except (OSError, json.JSONDecodeError):
        return "unavailable:redaction-registry"
    if not isinstance(private_values, list) or any(not isinstance(value, str) for value in private_values):
        return "unavailable:redaction-registry"
    body = body.decode("utf-8", errors="replace") if isinstance(body, bytes) else str(body)
    if body.startswith("v="):
        return "SDP answer: " + _safe_sdp_diagnostics(body)
    for value in private_values:
        if value:
            body = body.replace(value, "[redacted]")
    body = re.sub(r"(?i)[\"']?(authorization|cookie|set-cookie|token|credential|grant)[\"']?\s*[:=]\s*(?:\"[^\"]*\"|'[^']*'|[^,\s;]+)", r"\1=[redacted]", body)
    body = re.sub(r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+", "Bearer [redacted]", body)
    body = re.sub(r"(?im)\ba=ice-(ufrag|pwd):[^\s|,;]+", r"a=ice-\1:[redacted]", body)
    body = re.sub(r"(?im)\ba=fingerprint:[^\s|,;]+(?:\s+[^\s|,;]+)?", "a=fingerprint:[redacted]", body)
    body = re.sub(r"(?im)\ba=candidate:[^\r\n|]+", "a=candidate:[redacted]", body)
    return " ".join(body.split())[:400]


def _safe_whep_error_body(response):
    try:
        return _safe_whep_error_text(response.body())
    except Exception as error:
        detail = " ".join(str(error).split())[:240]
        detail = re.sub(r"(?i)[\"']?(authorization|cookie|set-cookie|token|credential|grant)[\"']?\s*[:=]\s*(?:\"[^\"]*\"|'[^']*'|[^,\s;]+)", r"\1=[redacted]", detail)
        detail = re.sub(r"(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+", "Bearer [redacted]", detail)
        return f"unavailable:{type(error).__name__}:{detail}"


def _whep_diagnostic_events(page):
    events = [dict(event) for event in page._sim01_whep_events]
    try:
        browser_diagnostics = page.evaluate("window.__sim01WhepDiagnostics || []")
    except Exception:
        browser_diagnostics = []
    for diagnostic in browser_diagnostics:
        if not isinstance(diagnostic, dict):
            continue
        matching = next((event for event in reversed(events)
                         if event.get("method") == "POST" and event.get("status") == diagnostic.get("status")), None)
        if matching:
            matching["error_body"] = _safe_whep_error_text(diagnostic.get("body", ""))
    return events


def _record_page_events(page):
    page._sim01_sessions = []
    page._sim01_commands = []
    page._sim01_api_errors = []
    page._sim01_api_requests = []
    page._sim01_pending_api_requests = {}
    page._sim01_renewals = []
    page._sim01_renewal_events = []
    page._sim01_lifecycle_events = []
    page._sim01_active_session_ids = set()
    page._sim01_whep_events = []
    page._sim01_whep_error_responses = []

    def request_key(request):
        return id(getattr(request, "_impl_obj", request))

    page.on("crash", lambda *_args: _SIM01_BROWSER_RUNTIME_EVENTS.append({
        "case": _SIM01_CURRENT_CASE,
        "event": "chromium-page-crash",
        "intentional_close": False,
    }))

    def on_request(request):
        parsed_request_url = urlsplit(request.url)
        if "/api/" not in parsed_request_url.path:
            return
        event = {
            "method": request.method,
            "path": parsed_request_url.path.split("/api/", 1)[-1],
            "started_at_utc": datetime.now(timezone.utc).isoformat(),
            "_started_monotonic": time.monotonic(),
            "state": "pending",
        }
        page._sim01_api_requests.append(event)
        page._sim01_pending_api_requests[request_key(request)] = event

    def on_request_finished(request):
        event = page._sim01_pending_api_requests.pop(request_key(request), None)
        if event:
            event["elapsed_ms"] = round((time.monotonic() - event.pop("_started_monotonic")) * 1000)
            event["state"] = "completed"

    def on_request_failed(request):
        event = page._sim01_pending_api_requests.pop(request_key(request), None)
        if event:
            event["elapsed_ms"] = round((time.monotonic() - event.pop("_started_monotonic")) * 1000)
            event["state"] = "failed"

    page.on("request", on_request)
    page.on("requestfinished", on_request_finished)
    page.on("requestfailed", on_request_failed)

    def on_response(response):
        parsed_response_url = urlsplit(response.url)
        if "/api/" in parsed_response_url.path:
            event = page._sim01_pending_api_requests.get(request_key(response.request))
            if event:
                event["response_status"] = response.status
                event["response_at_utc"] = datetime.now(timezone.utc).isoformat()
        if parsed_response_url.hostname == "mediamtx.test" and "/whep" in parsed_response_url.path and response.request.method in {"OPTIONS", "POST", "DELETE"}:
            headers = response.headers
            if response.request.method == "POST":
                # Private in-memory only; the exported diagnostic uses the sanitized SDP summary below.
                page._sim01_latest_whep_offer_sdp = response.request.post_data or ""
            location = headers.get("location", "")
            location_origin = ""
            if location:
                resolved_location = urlsplit(urljoin(response.url, location))
                location_origin = f"{resolved_location.scheme}://{resolved_location.netloc}"
            page._sim01_whep_events.append({
                "observed_at_utc": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                "method": response.request.method,
                "status": response.status,
                "allow_origin": headers.get("access-control-allow-origin", ""),
                "expose_headers": headers.get("access-control-expose-headers", "").lower(),
                "location_origin": location_origin,
                "location_path": urlsplit(urljoin(response.url, location)).path if location else "",
                "error_body": "",
                "offer_sdp": _safe_sdp_diagnostics(response.request.post_data or "") if response.request.method == "POST" else "",
                "answer_sdp": "",
            })
            if response.status >= 400:
                page._sim01_whep_events[-1]["error_body"] = _safe_whep_error_body(response)
            elif response.request.method == "POST":
                body = _safe_whep_error_body(response)
                if body.startswith("SDP answer: "):
                    page._sim01_whep_events[-1]["answer_sdp"] = body.removeprefix("SDP answer: ")
        if response.status >= 400 and "/api/" in response.url:
            try:
                payload = response.json()
                message = payload.get("error", {}).get("message", "") if isinstance(payload, dict) else ""
            except Exception:
                message = ""
            page._sim01_api_errors.append({"observed_at_utc": datetime.now(timezone.utc).isoformat(), "status": response.status, "path": parsed_response_url.path.split("/api/", 1)[-1], "message": message})
        if response.request.method == "POST" and "/media-sessions" in response.url and response.status == 201:
            try:
                session = response.json()
            except Exception:
                session = None
            if isinstance(session, dict):
                if os.environ.get("SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"):
                    _remember_private_acceptance_values([session.get("media_credential", "")])
                page._sim01_sessions.append(session)
                page._sim01_active_session_ids.add(session["session_id"])
                page._sim01_lifecycle_events.append({"at_utc": datetime.now(timezone.utc).isoformat(), "event": "grant-issued", "session_id": session.get("session_id"), "camera_id": session.get("camera_id"), "created_at": session.get("created_at"), "expires_at": session.get("expires_at")})
        if response.request.method == "POST" and "/media-sessions/" in response.url and "/renew" in response.url:
            page._sim01_renewals.append(response.status)
            try:
                renewal_body = response.json()
            except Exception:
                renewal_body = {}
            session_id = response.url.split("/media-sessions/", 1)[1].split("/renew", 1)[0]
            message = renewal_body.get("error", {}).get("message", "") if isinstance(renewal_body, dict) else ""
            renewal_event = {"at_utc": datetime.now(timezone.utc).isoformat(), "event": "grant-renewal", "session_id": session_id, "status": response.status, "response_message": message[:200]}
            page._sim01_renewal_events.append(renewal_event)
            page._sim01_lifecycle_events.append(renewal_event)
            renewed = None
            if response.status == 200:
                renewed = renewal_body
            if isinstance(renewed, dict):
                if os.environ.get("SIM01_ACCEPTANCE_PRIVATE_SECRETS_FILE"):
                    _remember_private_acceptance_values([renewed.get("media_credential", "")])
                try:
                    session_id = response.url.split("/media-sessions/", 1)[1].split("/renew", 1)[0]
                except IndexError:
                    session_id = None
                for session in reversed(page._sim01_sessions):
                    if session.get("session_id") == session_id:
                        session.update(renewed)
                        break
        if response.request.method == "DELETE" and "/media-sessions/" in response.url and response.status in (200, 204):
            session_id = response.url.split("/media-sessions/", 1)[1].split("?", 1)[0]
            page._sim01_active_session_ids.discard(session_id)
            page._sim01_lifecycle_events.append({"at_utc": datetime.now(timezone.utc).isoformat(), "event": "grant-deleted", "session_id": session_id, "status": response.status})
        elif response.request.method == "DELETE" and "/media-sessions/" in response.url:
            session_id = response.url.split("/media-sessions/", 1)[1].split("?", 1)[0]
            page._sim01_lifecycle_events.append({"at_utc": datetime.now(timezone.utc).isoformat(),
                "event": "grant-delete-rejected", "session_id": session_id, "status": response.status})

    page.on("response", on_response)
    page.on("request", lambda request: page._sim01_commands.append(request.post_data or "") if request.method == "POST" else None)


def _start_client(page, origin, api_base, client):
    panel = _prepare_client_playback(page, origin, api_base, client)
    return _start_prepared_client(page, api_base, client, panel)


def _prepare_client_playback(page, origin, api_base, client):
    page.goto(f"{origin}/?apiBase={api_base}", wait_until="load")
    panel = page.locator(".client").nth(0)
    panel.locator("[data-subscriber]").fill(client["subscriber_id"])
    panel.locator("[data-subscriber]").press("Tab")
    option = panel.locator(f'[data-camera] option[value="{client["camera_id"]}"]')
    option.wait_for(state="attached", timeout=15000)
    panel.locator("[data-camera]").select_option(client["camera_id"])
    return panel


def _start_prepared_client(page, api_base, client, panel):
    panel.locator("[data-play]").click()
    player_deadline = time.monotonic() + 50
    while time.monotonic() < player_deadline and panel.locator("iframe[data-player]").count() == 0:
        page.wait_for_timeout(100)
    if panel.locator("iframe[data-player]").count() == 0:
        runtime = _api_json(api_base, f"/api/v1/demo-subscribers/{client['subscriber_id']}/cameras/{client['camera_id']}/runtime")
        raise AssertionError(json.dumps({"client": client, "status": panel.locator("[data-status]").inner_text(), "runtime": runtime, "api_errors": page._sim01_api_errors}))
    media_frame = page.frame_locator(".client iframe[data-player]").first
    media_frame.locator("video").wait_for(timeout=30000)
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline and not page._sim01_sessions:
        page.wait_for_timeout(100)
    if not page._sim01_sessions:
        raise AssertionError("media-session creation response was not observed")
    session = page._sim01_sessions[-1]
    _remember_private_acceptance_values([session.get("media_credential", "")])
    page._sim01_lifecycle_events.append({"at_utc": datetime.now(timezone.utc).isoformat(), "event": "video-element-ready", "session_id": session.get("session_id"), "subscriber_id": client.get("subscriber_id"), "camera_id": client.get("camera_id")})
    return panel, media_frame, session


def _sim01_subscriber_command(page, api_base, subscriber_id, camera_id, csrf_token, command):
    # Keep ordinary acceptance commands in the page request path so browser
    # telemetry and request-body assertions observe the actual command flow.
    return page.evaluate("""async ({apiBase, subscriber, camera, csrf, command}) => {
      const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(camera)}/commands`, {
        method: 'POST', credentials: 'include',
        headers: {'Content-Type': 'application/json', 'X-CSRF-Token': csrf},
        body: JSON.stringify({command}),
      });
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", {"apiBase": api_base, "subscriber": subscriber_id, "camera": camera_id, "csrf": csrf_token, "command": command})


def _sim01_bounded_subscriber_command(page, api_base, subscriber_id, camera_id, csrf_token,
                                      command, timeout_seconds):
    page_origin = urlsplit(page.url)
    if page_origin.scheme not in {"http", "https"} or not page_origin.netloc:
        raise RuntimeError("subscriber command request has no trusted browser origin")
    return post_subscriber_command(page.context.request, api_base=api_base,
        subscriber_id=subscriber_id, camera_id=camera_id, csrf_token=csrf_token,
        command=command, origin=f"{page_origin.scheme}://{page_origin.netloc}",
        timeout_seconds=timeout_seconds)


def _prepare_sim01_subscriber(page, context, origin, client, user, claim_secret):
    panel, auth = _sign_in_sim01_oidc(page, origin, client["subscriber_id"], user)
    owned = page.evaluate("""async ({apiBase, subscriber, camera}) => {
      const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras`, {credentials: 'include'});
      const body = await response.json();
      if (!response.ok) return {status: response.status, code: body.error?.code || "UNKNOWN", owns: false};
      return {status: response.status, code: "OK", owns: (body.items || []).some(item => item.camera?.camera_id === camera)};
    }""", {"apiBase": os.environ["SIM01_API_BASE"], "subscriber": client["subscriber_id"], "camera": client["camera_id"]})
    if owned.get("status") != 200:
        _criterion_status("Owned camera listing", "FAIL")
        raise AssertionError(f"ownership-backed camera listing failed before claim provisioning (HTTP {owned.get('status')}, code {owned.get('code')})")
    if not owned.get("owns"):
        _criterion_run("Owned camera listing", lambda: _claim_sim01_camera(page, client["camera_id"], auth["csrf_token"], claim_secret))
    # Refresh the signed-in dashboard so its ownership-filtered assignment list
    # is loaded through the ordinary subscriber API after the real claim flow.
    page.goto(f"{origin}/?apiBase={os.environ['SIM01_API_BASE']}", wait_until="load")
    page.wait_for_function(
        "({subject}) => document.querySelector('.client .subscriber-auth-status')?.textContent === `Signed in as ${subject}`",
        arg={"subject": client["subscriber_id"]}, timeout=20000,
    )
    panel = page.locator(".client").nth(0)
    selector = panel.locator("[data-camera]")
    try:
        selector.locator(f'option[value="{client["camera_id"]}"]').wait_for(state="attached", timeout=20000)
    except Exception:
        listing = page.evaluate("""async ({apiBase, subscriber}) => {
          const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras`, {credentials:'include'});
          const body = await response.json().catch(() => ({}));
          return {status: response.status, errorCode: body.error?.code || null,
            cameraIds: Array.isArray(body.items) ? body.items.map(item => item.camera?.camera_id).filter(Boolean) : []};
        }""", {"apiBase": os.environ["SIM01_API_BASE"], "subscriber": client["subscriber_id"]})
        options = panel.locator("[data-camera] option").evaluate_all("items => items.map(item => item.value).filter(Boolean)")
        _criterion_status("Owned camera listing", "FAIL")
        raise AssertionError("owned camera absent from authenticated listing after claim; " +
                             json.dumps({"status": listing.get("status"),
                                         "error_code": listing.get("errorCode"),
                                         "camera_ids": listing.get("cameraIds"),
                                         "selector_camera_id": client["camera_id"],
                                         "dashboard_camera_ids": options})) from None
    _criterion_status("Owned camera listing", "PASS")
    print("OWNERSHIP_LISTING " + json.dumps({"subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"], "status": 200, "owned": True}), flush=True)
    return panel, auth


def _frame_snapshot(frame):
    return frame.locator("video").evaluate("""async video => {
      const connections = window.__sim01PeerConnections || [];
      const statsPromise = Promise.all(connections.map(async pc => {
        const reports = await pc.getStats();
        const inbound = [];
        const byId = new Map();
        const selectedPairIds = new Set();
        reports.forEach(report => {
          byId.set(report.id, report);
          if (report.type === 'transport' && report.selectedCandidatePairId) selectedPairIds.add(report.selectedCandidatePairId);
        });
        reports.forEach(report => {
          if (report.type === 'inbound-rtp' && !report.isRemote) {
            const codec = byId.get(report.codecId);
            inbound.push({kind: report.kind || report.mediaType, bytesReceived: report.bytesReceived, packetsReceived: report.packetsReceived, packetsLost: report.packetsLost, framesDecoded: report.framesDecoded, framesPerSecond: report.framesPerSecond, codec: codec?.mimeType || null});
          }
        });
        const selectedCandidatePairs = [];
        reports.forEach(report => {
          if (report.type !== 'candidate-pair' || !(selectedPairIds.has(report.id) || (report.nominated && report.state === 'succeeded'))) return;
          const local = byId.get(report.localCandidateId), remote = byId.get(report.remoteCandidateId);
          selectedCandidatePairs.push({selected: selectedPairIds.has(report.id), state: report.state, nominated: report.nominated, localType: local?.candidateType, remoteType: remote?.candidateType, protocol: local?.protocol || remote?.protocol});
        });
        return {connectionState: pc.connectionState, iceConnectionState: pc.iceConnectionState, tracks: pc.getReceivers().map(receiver => receiver.track?.kind), inbound, selectedCandidatePairs};
      }));
      const rtc = await new Promise(resolve => {
        let settled = false;
        const finish = value => { if (settled) return; settled = true; clearTimeout(timer); resolve(value); };
        const timer = setTimeout(() => finish(null), 1500);
        statsPromise.then(finish, () => finish(null));
      });
      return {width: video.videoWidth, height: video.videoHeight, currentTime: video.currentTime, frames: video.getVideoPlaybackQuality?.().totalVideoFrames ?? null, audioBytes: video.webkitAudioDecodedByteCount ?? null, paused: video.paused, rtc: rtc || [], rtcStatsUnavailable: rtc === null};
    }""")


def _wait_video(page, frame):
    deadline = time.monotonic() + 35
    last = {}
    while time.monotonic() < deadline:
        try:
            frame.locator("video").evaluate("async video => { if (video.paused) { try { await video.play(); } catch (_) {} } }")
        except Exception:
            pass
        last = _frame_snapshot(frame)
        connected = any(peer["connectionState"] == "connected" and peer["iceConnectionState"] in ("connected", "completed") for peer in last["rtc"])
        media_observed = connected or last.get("rtcStatsUnavailable") or not last["rtc"]
        if last["width"] >= 160 and last["height"] >= 120 and last["frames"] is not None and last["frames"] > 1 and media_observed:
            if _internal_browser():
                selected = [pair for peer in last["rtc"] for pair in peer.get("selectedCandidatePairs", []) if pair.get("selected") and pair.get("state") == "succeeded"]
                if last["rtc"] and not last.get("rtcStatsUnavailable") and not selected:
                    page.wait_for_timeout(250)
                    continue
            return last
        page.wait_for_timeout(250)
    raise AssertionError(f"decoded video did not begin: {last}")


def _assert_advances(page, frame, before, *, timeout=6, label="client"):
    deadline = time.monotonic() + timeout
    last = before
    while time.monotonic() < deadline:
        page.wait_for_timeout(250)
        last = _frame_snapshot(frame)
        if last["frames"] is not None and before["frames"] is not None:
            if last["frames"] > before["frames"]:
                return last
        elif last["currentTime"] > before["currentTime"]:
            return last
    raise AssertionError(f"{label} did not advance decoded frames within {timeout}s: before={before}, after={last}")


def _media_path(name):
    base = os.environ.get("SIM01_MEDIAMTX_API", "").strip().rstrip("/")
    if not base:
        raise MediaMTXUnavailableError("SIM01_MEDIAMTX_API is required for secured MediaMTX observation")
    result = _media_request(f"{base}/v3/paths/list", timeout=5)
    return next((item for item in result.get("items", []) if item.get("name") == name), None)


def _compose_port(service, container_port):
    result = subprocess.run(_fixture_compose() + ["port", service, str(container_port)], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=20)
    if result.returncode:
        raise AssertionError(f"cannot verify isolated Compose port for {service}; no live test was started")
    values = [line.strip() for line in result.stdout.splitlines() if line.strip()]
    if len(values) != 1:
        raise AssertionError(f"isolated Compose service {service} has an ambiguous published port; no live test was started")
    parsed = urlsplit("//" + values[0])
    if parsed.hostname not in {"localhost", "127.0.0.1", "::1"} or not parsed.port:
        raise AssertionError(f"isolated Compose service {service} is not loopback-bound; no live test was started")
    return parsed.hostname, parsed.port


def _assert_project_url(raw, service, container_port, scheme):
    parsed = urlsplit(raw)
    if _internal_browser():
        expected = {
            "subscriber.test": ("subscriber.test", "https", 443),
            "authentik-gateway": ("authentik.test", "https", 443),
            "mediamtx.test": ("mediamtx.test", "https", 443),
        }
        hostname, expected_scheme, expected_port = expected.get(service, (None, None, None))
        if parsed.scheme != expected_scheme or parsed.hostname != hostname or parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment or scheme != expected_scheme or container_port != expected_port:
            raise AssertionError(f"internal SIM-01 {service} URL must use its project DNS HTTPS origin")
        return
    if parsed.scheme != scheme or parsed.hostname not in {"localhost", "127.0.0.1", "::1", "authentik.test"} or not parsed.port or parsed.username or parsed.password or parsed.path not in ("", "/") or parsed.query or parsed.fragment:
        raise AssertionError(f"SIM-01 {service} URL must be a loopback-only {scheme} origin")
    compose_host, compose_port = _compose_port(service, container_port)
    if parsed.port != compose_port or (parsed.hostname == "authentik.test" and compose_host not in {"localhost", "127.0.0.1", "::1"}):
        raise AssertionError(f"SIM-01 {service} URL does not target the isolated Compose port")


def _assert_acceptance_project_isolated():
    """Verify every project container, network, and volume is owned by this run."""
    project = _acceptance_project()
    compose = _fixture_compose()
    containers = subprocess.run(compose + ["ps", "-q"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=20)
    ids = [line.strip() for line in containers.stdout.splitlines() if line.strip()]
    if containers.returncode or not ids:
        raise AssertionError("disposable SIM-01 Compose project has no verifiable containers")
    if len(ids) != len(set(ids)):
        raise AssertionError("disposable SIM-01 Compose project returned duplicate containers")
    for container_id in ids:
        inspected = subprocess.run(["docker", "inspect", "--format={{json .Config.Labels}}", container_id], capture_output=True, text=True, timeout=15)
        if inspected.returncode:
            raise AssertionError("could not inspect disposable SIM-01 container ownership")
        try:
            labels = json.loads(inspected.stdout)
        except json.JSONDecodeError:
            raise AssertionError("disposable SIM-01 container ownership labels are invalid") from None
        if labels.get("com.docker.compose.project") != project or not labels.get("com.docker.compose.service"):
            raise AssertionError("SIM-01 Compose project includes a container not owned by this disposable run")

    for resource_type in ("network", "volume"):
        listed = subprocess.run(["docker", resource_type, "ls", "-q", "--filter", f"label=com.docker.compose.project={project}"], capture_output=True, text=True, timeout=15)
        resource_ids = [line.strip() for line in listed.stdout.splitlines() if line.strip()]
        if listed.returncode or not resource_ids:
            raise AssertionError(f"disposable SIM-01 {resource_type} resources are missing or cannot be verified")
        inspect_cmd = ["docker", resource_type, "inspect", *resource_ids]
        inspected = subprocess.run(inspect_cmd, capture_output=True, text=True, timeout=15)
        if inspected.returncode:
            raise AssertionError(f"could not inspect disposable SIM-01 {resource_type} ownership")
        try:
            resources = json.loads(inspected.stdout)
        except json.JSONDecodeError:
            raise AssertionError(f"disposable SIM-01 {resource_type} ownership data is invalid") from None
        if any(item.get("Labels", {}).get("com.docker.compose.project") != project for item in resources):
            raise AssertionError(f"SIM-01 Compose project includes a {resource_type} not owned by this disposable run")


READER_CLEANUP_DEADLINE_SECONDS = 15


def _reader_map(name):
    path = _media_path(name)
    return {reader.get("id", json.dumps(reader, sort_keys=True)): reader
            for reader in (path or {}).get("readers", [])}


def _new_reader_ids(current_readers, baseline_reader_ids):
    return set(current_readers) - set(baseline_reader_ids)


def _wait_new_reader(name, baseline, timeout=30):
    """Identify the reader created while a single test player is starting."""
    deadline = time.monotonic() + timeout
    last = {}
    while time.monotonic() < deadline:
        last = _reader_map(name)
        added = _new_reader_ids(last, baseline)
        if len(added) == 1:
            reader_id = added.pop()
            print("MEDIA_READER_OWNED " + json.dumps({"at_utc": datetime.now(timezone.utc).isoformat(), "path": name, "baseline_reader_ids": sorted(baseline), "owned_reader_id": reader_id}), flush=True)
            return reader_id
        if len(added) > 1:
            raise AssertionError(f"cannot attribute MediaMTX readers created during {name} player startup; baseline={sorted(baseline)}, added={sorted(added)}")
        time.sleep(0.2)
    raise AssertionError(f"test-owned MediaMTX reader did not appear on {name}; baseline={sorted(baseline)}, last={sorted(last)}")


def _wait_owned_readers_gone(name, owned_ids, *, baseline_ids=(), timeout=READER_CLEANUP_DEADLINE_SECONDS):
    """Poll only test-owned IDs; unrelated baseline readers may remain active."""
    deadline = time.monotonic() + timeout
    last = {}
    while time.monotonic() < deadline:
        last = _reader_map(name)
        remaining = set(owned_ids) & set(last)
        if not remaining:
            print("MEDIA_READER_CLEANUP " + json.dumps({"at_utc": datetime.now(timezone.utc).isoformat(), "path": name, "owned_reader_ids": sorted(owned_ids), "baseline_reader_ids": sorted(baseline_ids), "remaining_reader_ids": sorted(last), "deadline_seconds": timeout}), flush=True)
            return
        time.sleep(0.2)
    raise AssertionError(f"test-owned MediaMTX readers remained after {timeout}s on {name}; owned={sorted(owned_ids)}, remaining_owned={sorted(set(owned_ids) & set(last))}, all_remaining={sorted(last)}, baseline={sorted(baseline_ids)}")


def _wait_test_readers_gone(name, baseline_ids, timeout=READER_CLEANUP_DEADLINE_SECONDS):
    """At suite teardown, require every reader added after the initial snapshot to be gone."""
    deadline = time.monotonic() + timeout
    last = {}
    observed_test_ids = set()
    while time.monotonic() < deadline:
        last = _reader_map(name)
        test_ids = set(last) - set(baseline_ids)
        observed_test_ids.update(test_ids)
        if not test_ids:
            print("MEDIA_READER_TEST_CLEANUP " + json.dumps({"at_utc": datetime.now(timezone.utc).isoformat(), "path": name, "baseline_reader_ids": sorted(baseline_ids), "test_reader_ids_observed_during_cleanup": sorted(observed_test_ids), "remaining_reader_ids": sorted(last), "deadline_seconds": timeout}), flush=True)
            return
        time.sleep(0.2)
    raise AssertionError(f"test-created MediaMTX readers remained after {timeout}s on {name}; test_reader_ids={sorted(set(last) - set(baseline_ids))}, all_remaining={sorted(last)}, baseline={sorted(baseline_ids)}")


def _check_grants(api_base, pages):
    active_ids = [session_id for page in pages for session_id in page._sim01_active_session_ids]
    active = 0
    for session_id in active_ids:
        try:
            current = _api_json(api_base, f"/api/v1/media-sessions/{session_id}")
            if current.get("status") == "ISSUED":
                active += 1
        except Exception:
            pass
    print("SESSION_GRANTS " + json.dumps({"active_test_sessions": len(active_ids), "still_issued": active}), flush=True)
    return active_ids, active


def test_live_oidc_identity_and_owned_camera(origin):
    clients = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")
    _assert_unique_client_assignments(clients)
    client = clients[0]
    users = _sim01_oidc_users(clients)
    claim_secrets = _sim01_claim_secrets(clients)
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    with sync_playwright() as p:
        browser = chromium(p)
        context = browser.new_context(viewport={"width": 1420, "height": 1100})
        try:
            page = context.new_page()
            _record_page_events(page)
            panel, _auth = _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
            session = page.evaluate("""async apiBase => {
              const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
              return {status: response.status, body: await response.json().catch(() => ({}))};
            }""", api_base)
            assert session["status"] == 200 and session["body"].get("subject") == client["subscriber_id"], {"status": session["status"], "subject": session["body"].get("subject")}
            camera_options = panel.locator("[data-camera] option").evaluate_all("options => options.map(option => option.value).filter(Boolean)")
            assert client["camera_id"] in camera_options, {"owned_camera_options": camera_options}
            page.reload(wait_until="load")
            panel.locator(".subscriber-auth-status").get_by_text(f"Signed in as {client['subscriber_id']}", exact=True).wait_for(timeout=20000)
            restored = page.evaluate("""async ({apiBase, subscriber}) => {
              const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
              const body = await response.json().catch(() => ({}));
              const cameras = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras`, {credentials: 'include'});
              const cameraBody = await cameras.json().catch(() => ({}));
              return {sessionStatus: response.status, subject: body.subject, cameraStatus: cameras.status, cameraIds: (cameraBody.items || []).map(item => item.camera?.camera_id)};
            }""", {"apiBase": api_base, "subscriber": client["subscriber_id"]})
            _criterion_check("Persistent BFF session after navigation",
                             restored["sessionStatus"] == 200 and restored["subject"] == client["subscriber_id"], restored)
            _criterion_check("Owned camera listing",
                             restored["cameraStatus"] == 200 and client["camera_id"] in restored["cameraIds"], restored)
            print("BFF_NAVIGATION_SESSION " + json.dumps({"session_http": restored["sessionStatus"], "subject": restored["subject"]}), flush=True)
            print("IDENTITY_GATE " + json.dumps({"subscriber_id": client["subscriber_id"], "callback": "PASS", "session_http": restored["sessionStatus"], "session_after_navigation": "PASS", "camera_list_http": restored["cameraStatus"], "owned_camera": client["camera_id"]}), flush=True)
        finally:
            context.close()
            browser.close()


def _odm_video_observation(frame, client):
    snapshot = _frame_snapshot(frame)
    if (snapshot.get("width"), snapshot.get("height")) != (client["width"], client["height"]):
        raise AssertionError(f"ODM decoded dimensions do not match configured identity for {client['camera_id']}")
    inbound = [entry for peer in snapshot.get("rtc", []) for entry in peer.get("inbound", [])
               if entry.get("kind") == "video"]
    if not inbound or any(not isinstance(item.get("framesDecoded"), (int, float)) for item in inbound):
        raise AssertionError(f"ODM browser has no observable decoded video frame counter for {client['camera_id']}")
    codecs = [item.get("codec", "").lower() for item in inbound]
    if not codecs or any("vp8" not in codec for codec in codecs):
        raise AssertionError(f"ODM browser did not decode only the required VP8 feed for {client['camera_id']}")
    decoded = sum(int(item["framesDecoded"]) for item in inbound)
    if decoded <= 0 or snapshot.get("frames", 0) <= 1:
        raise AssertionError(f"ODM browser did not decode advancing frames for {client['camera_id']}")
    pixels = frame.locator("video").evaluate("""video => {
      const canvas = document.createElement('canvas');
      canvas.width = video.videoWidth; canvas.height = video.videoHeight;
      const ctx = canvas.getContext('2d', {willReadFrequently: true});
      ctx.drawImage(video, 0, 0);
      const points = [[0.10,0.10],[0.25,0.20],[0.50,0.10],[0.75,0.20],
                      [0.10,0.50],[0.33,0.50],[0.66,0.50],[0.90,0.50],
                      [0.10,0.85],[0.25,0.75],[0.50,0.90],[0.75,0.75],[0.90,0.85]];
      return points.map(([x,y]) => Array.from(ctx.getImageData(
        Math.min(canvas.width - 1, Math.floor(canvas.width*x)),
        Math.min(canvas.height - 1, Math.floor(canvas.height*y)), 1, 1).data).slice(0,3));
    }""")
    content_fingerprint = hashlib.sha256(json.dumps(pixels, separators=(",", ":")).encode()).hexdigest()
    return {"width": snapshot["width"], "height": snapshot["height"],
            "decoded_frames": decoded, "video_frames": snapshot["frames"],
            "current_time": snapshot["currentTime"], "codec": "VP8",
            "content_fingerprint": content_fingerprint}


def _odm_write_browser_result(result):
    directory = Path(os.environ.get("SIM01_ACCEPTANCE_EVIDENCE_DIR", "").strip())
    if not str(directory):
        raise AssertionError("private acceptance evidence directory is unavailable")
    try:
        info = directory.lstat()
    except OSError:
        raise AssertionError("private acceptance evidence directory is unavailable") from None
    # In the acceptance image ROOT is /tests, whose parent depth differs from
    # the source checkout. Evidence must stay outside the mounted test tree in
    # both layouts; indexing a fixed number of parents raises in the image.
    repository = ROOT.resolve()
    if (not stat.S_ISDIR(info.st_mode) or stat.S_ISLNK(info.st_mode)
            or stat.S_IMODE(info.st_mode) & 0o077 or directory.resolve() == repository
            or repository in directory.resolve().parents):
        raise AssertionError("ODM browser result directory is not a private external runtime mount")
    source_sha = result.get("source_sha")
    if not isinstance(source_sha, str) or not source_sha:
        raise AssertionError("ODM browser evidence lacks its source SHA")
    for case in result.get("cases", []):
        if isinstance(case, dict):
            case["source_sha"] = source_sha
    target = directory / "odm-browser-result.json"
    temporary = directory / "odm-browser-result.json.tmp"
    fd = os.open(temporary, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        json.dump(result, stream, sort_keys=True, separators=(",", ":"))
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, target)
    target.chmod(0o600)


def _odm_request_host_action(action, timeout=120):
    directory = Path(os.environ.get("SIM01_ACCEPTANCE_EVIDENCE_DIR", "").strip())
    request_path = Path(os.environ.get("SIM01_ODM_AGENT_TRANSITION_REQUEST_FILE", "").strip())
    complete_path = Path(os.environ.get("SIM01_ODM_AGENT_TRANSITION_COMPLETE_FILE", "").strip())
    if not directory or not request_path or not complete_path:
        raise AssertionError("ODM agent lifecycle control files are unavailable")
    for path in (request_path, complete_path):
        resolved = path.resolve()
        if resolved.parent != directory.resolve():
            raise AssertionError("ODM agent lifecycle control path escaped the private evidence mount")
    request_id = secrets.token_hex(16)
    complete_path.unlink(missing_ok=True)
    if action not in {"observe-agent-a-signaling", "observe-agent-a-media-path",
                      "restore-valid-agent-a"}:
        raise AssertionError("ODM host orchestration action is not permitted")
    request = {"request_id": request_id, "action": action}
    if action == "observe-agent-a-signaling":
        request["timeout_seconds"] = max(0.001, min(30.0, float(timeout)))
    fd = os.open(request_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as stream:
        json.dump(request, stream, sort_keys=True)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            complete = json.loads(complete_path.read_text())
        except (OSError, json.JSONDecodeError):
            time.sleep(0.1)
            continue
        if complete.get("request_id") != request_id:
            raise AssertionError("ODM agent lifecycle completion did not match its request")
        if complete.get("status") != "PASS":
            raise AssertionError("host runner rejected the bounded ODM orchestration request")
        return complete
    raise TimeoutError(f"bounded host orchestration did not complete {action}")


def test_live_odm_two_agent_secure_acceptance(origin):
    """Exercise two actual unified-agent feeds through independent OIDC sessions."""
    clients = _odm_client_config()
    users = _sim01_oidc_users(clients)
    if not os.environ.get("SIM01_ODM_CLAIM_SECRETS_FILE", "").strip():
        raise AssertionError("ODM acceptance cannot run without SIM01_ODM_CLAIM_SECRETS_FILE")
    try:
        claims = _claim_secrets_for(clients, "SIM01_ODM_CLAIM_SECRETS_FILE")
    except unittest.SkipTest as exc:
        raise AssertionError("ODM acceptance claim-secret evidence is unavailable") from exc
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    started_at = datetime.now(timezone.utc).isoformat()
    start_monotonic = time.monotonic()
    cycle = os.environ.get("SIM01_ACCEPTANCE_PROJECT", "")
    result = {
        "task_id": "NEX-ODM-ACCEPTANCE-HARNESS-003",
        "specification": "NEX-ODM-ACCEPTANCE-SPEC-001",
        "specification_version": os.environ.get("ODM_ACCEPTANCE_SPEC_VERSION", "1.1"),
        "harness_specification": "NEX-ODM-ACCEPTANCE-SPEC-003",
        "harness_specification_version": os.environ.get("ODM_HARNESS_SPEC_VERSION", ""),
        "slice_specification": os.environ.get("ODM_ACCEPTANCE_SLICE_SPEC", ""),
        "slice_specification_version": os.environ.get("ODM_ACCEPTANCE_SLICE_SPEC_VERSION", ""),
        "integrity_schema_version": os.environ.get("ODM_INTEGRITY_SCHEMA_VERSION", ""),
        "case_id": "ODM-ACC-TC-006-009-012-BROWSER",
        "requirements": ["ODM-ACC-IDENT-005", "ODM-ACC-IDENT-006", "ODM-ACC-SEC-001",
                          "ODM-ACC-SEC-005", "ODM-ACC-MEDIA-001", "ODM-ACC-MEDIA-002",
                          "ODM-ACC-MEDIA-003"],
        "project": cycle,
        "run_id": os.environ.get("SIM01_RUN_ID", ""),
        "source_sha": os.environ.get("SIM01_SOURCE_SHA", ""),
        "source_fingerprint": os.environ.get("SIM01_SOURCE_FINGERPRINT", ""),
        "started_at_utc": started_at,
        "status": "FAIL",
        "cases": [],
        "subscribers": [],
        "authorization_denials": [],
        "cleanup": {"status": "NOT RUN", "readers_removed": False},
    }
    contexts, pages, panels, auths, frames = [], [], [], [], []
    readers = {client["path"]: set() for client in clients}
    reader_baselines = {client["path"]: set() for client in clients}
    browser = None
    with sync_playwright() as p:
        try:
            browser = chromium(p)
            ownership_observations = []
            for client in clients:
                context = browser.new_context(viewport={"width": 1420, "height": 1100}, permissions=[])
                contexts.append(context)
                _instrument_rtc(context)
                page = context.new_page()
                pages.append(page)
                page._sim01_api_base = api_base
                _record_page_events(page)
                panel, auth = _prepare_sim01_subscriber(
                    page, context, origin, client, users[client["subscriber_id"]], claims[client["camera_id"]])
                options = panel.locator("[data-camera] option").evaluate_all("items => items.map(item => item.value).filter(Boolean)")
                if options != [client["camera_id"]]:
                    raise AssertionError(f"OIDC subscriber camera listing is not isolated for {client['subscriber_id']}")
                auths.append(auth)
                panels.append(panel)
                _criterion_status("ODM independent OIDC context and owned camera", "PASS")
                ownership_observations.append({"subscriber_id": client["subscriber_id"],
                    "camera_id": client["camera_id"], "owned_camera_count": 1})

            result["cases"].append({"id": "ODM-ACC-TC-006", "status": "PASS",
                                    "observations": ownership_observations})

            # Cross-tenant API checks use the real subscriber session and CSRF token.
            for index, (client, page, auth) in enumerate(zip(clients, pages, auths)):
                other = clients[1 - index]
                denial = page.evaluate("""async ({apiBase, subject, camera, profile, csrf}) => {
                  const listing = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subject)}/cameras`, {credentials:'include'});
                  const listingBody = await listing.json().catch(() => ({}));
                  const detail = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}`, {credentials:'include'});
                  const grant = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}/media-sessions`, {
                    method:'POST', credentials:'include', headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},
                    body:JSON.stringify({demo_subscriber_id:subject, profile_id:profile, preferred_protocol:'WEBRTC'})
                  });
                  const command = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subject)}/cameras/${encodeURIComponent(camera)}/commands`, {
                    method:'POST', credentials:'include', headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},
                    body:JSON.stringify({command:'start_stream'})
                  });
                  return {listingStatus:listing.status, otherCameraListed:(listingBody.items||[]).some(item=>item.camera?.camera_id===camera),
                    detailStatus:detail.status, grantStatus:grant.status, commandStatus:command.status};
                }""", {"apiBase": api_base, "subject": client["subscriber_id"],
                     "camera": other["camera_id"], "profile": other["profile_id"], "csrf": auth["csrf_token"]})
                if (denial["listingStatus"] != 200 or denial["otherCameraListed"]
                        or denial["detailStatus"] != 403 or denial["grantStatus"] != 403
                        or denial["commandStatus"] != 403):
                    raise AssertionError(f"cross-tenant discovery, playback grant, or command was not denied for {client['subscriber_id']}")
                result["authorization_denials"].append({"subscriber_id": client["subscriber_id"],
                    "other_subscriber_id": other["subscriber_id"],
                    "other_camera_id": other["camera_id"], "camera_id": other["camera_id"],
                    "camera_list_excluded": True,
                    "detail_status": denial["detailStatus"], "grant_status": denial["grantStatus"],
                    "command_status": denial["commandStatus"]})
            result["cases"].append({"id": "ODM-ACC-TC-009", "status": "PASS",
                                    "directions": len(result["authorization_denials"])})
            _criterion_status("ODM cross-tenant discovery, grant, and command denial", "PASS")

            # TC-002: agent A has a valid media token but the host started it
            # with a deliberately invalid enrollment credential. Always issue
            # the authorized owner's command, even when no media signaling
            # session was observed, then assert no publisher appears.
            client_a, page_a, auth_a = clients[0], pages[0], auths[0]
            a_before = set(_reader_map(client_a["path"]))
            negative_started = time.monotonic()
            negative_events = [{"event": "invalid-enrollment-observation-start", "at_utc": datetime.now(timezone.utc).isoformat(), "elapsed_seconds": 0.0}]
            signaling_observation = {}
            signal_deadline = time.monotonic() + 30
            while time.monotonic() < signal_deadline:
                signaling_observation = _odm_request_host_action("observe-agent-a-signaling", timeout=30)
                if (signaling_observation.get("camera_id") == client_a["camera_id"]
                        and (signaling_observation.get("agent_container_status") == "exited"
                             or signaling_observation.get("camera_state") in {"offline", "disconnected", "unauthenticated"})):
                    break
                page_a.wait_for_timeout(500)
            negative_events.append({"event": "media-signaling-status-observed", "at_utc": datetime.now(timezone.utc).isoformat(),
                "elapsed_seconds": round(time.monotonic() - negative_started, 3), "state": signaling_observation.get("camera_state")})
            negative_events.append({"event": "owner-start-stream-issued", "at_utc": datetime.now(timezone.utc).isoformat(),
                "elapsed_seconds": round(time.monotonic() - negative_started, 3),
                "camera_id": client_a["camera_id"]})
            invalid_command = _sim01_subscriber_command(page_a, api_base,
                client_a["subscriber_id"], client_a["camera_id"], auth_a["csrf_token"], "start_stream")
            negative_events.append({"event": "owner-command-returned", "at_utc": datetime.now(timezone.utc).isoformat(),
                "elapsed_seconds": round(time.monotonic() - negative_started, 3),
                "http_status": invalid_command.get("status"), "camera_id": client_a["camera_id"]})
            invalid_path_observation = _media_path(client_a["path"])
            negative_deadline = time.monotonic() + 30
            while time.monotonic() < negative_deadline:
                invalid_path_observation = _media_path(client_a["path"])
                if invalid_path_observation and invalid_path_observation.get("ready"):
                    result["cases"].append({"id": "ODM-ACC-TC-002", "status": "FAIL",
                        "failure_class": "SECURITY_DEFECT", "media_path_ready": True,
                        "events": negative_events})
                    break
                page_a.wait_for_timeout(200)
            if invalid_path_observation and invalid_path_observation.get("ready"):
                raise AssertionError("SECURITY DEFECT: agent A published with invalid enrollment and a valid media token")
            invalid_readers = _reader_map(client_a["path"])
            if _new_reader_ids(invalid_readers, a_before):
                result["cases"].append({"id": "ODM-ACC-TC-002", "status": "FAIL",
                    "failure_class": "SECURITY_DEFECT", "new_reader_observed": True,
                    "events": negative_events})
                raise AssertionError("SECURITY DEFECT: invalidly enrolled ODM agent created a MediaMTX reader")
            signaling_after_observation = _odm_request_host_action("observe-agent-a-signaling", timeout=30)
            allowed_invalid_states = {"offline", "disconnected", "unauthenticated"}
            if (signaling_observation.get("camera_id") == client_a["camera_id"]
                    and signaling_observation.get("camera_state") in {"signaling", "online"}):
                result["cases"].append({"id": "ODM-ACC-TC-002", "status": "FAIL",
                    "failure_class": "SECURITY_DEFECT", "camera_id": client_a["camera_id"],
                    "media_signaling_state": signaling_observation.get("camera_state"),
                    "agent_container_status": signaling_observation.get("agent_container_status"),
                    "events": negative_events})
                raise AssertionError("SECURITY DEFECT: agent with invalid enrollment established authenticated signaling")
            if (signaling_after_observation.get("camera_id") == client_a["camera_id"]
                    and signaling_after_observation.get("camera_state") in {"signaling", "online"}):
                result["cases"].append({"id": "ODM-ACC-TC-002", "status": "FAIL",
                    "failure_class": "SECURITY_DEFECT", "camera_id": client_a["camera_id"],
                    "media_signaling_state_after_window": signaling_after_observation.get("camera_state"),
                    "agent_container_status_after_window": signaling_after_observation.get("agent_container_status"),
                    "events": negative_events})
                raise AssertionError("SECURITY DEFECT: invalidly enrolled agent established signaling during observation window")
            if (signaling_observation.get("camera_id") != client_a["camera_id"]
                    or signaling_after_observation.get("camera_id") != client_a["camera_id"]
                    or signaling_observation.get("camera_state") not in allowed_invalid_states
                    or signaling_after_observation.get("camera_state") not in allowed_invalid_states
                    or signaling_after_observation.get("agent_container_status") not in {"running", "exited"}):
                result["cases"].append({"id": "ODM-ACC-TC-002", "status": "BLOCKED",
                    "failure_class": "HARNESS_PRECONDITION_NOT_MET",
                    "agent_container_status": signaling_observation.get("agent_container_status"),
                    "agent_container_status_after_window": signaling_after_observation.get("agent_container_status"),
                    "media_signaling_state": signaling_observation.get("camera_state"),
                    "media_signaling_state_after_window": signaling_after_observation.get("camera_state"),
                    "owner_command_issued": True, "events": negative_events})
                _criterion_status("ODM enrollment ordering", "BLOCKED")
                raise AssertionError("BLOCKED: TC-002 could not establish identity-bound status observations for the invalid-enrollment agent")
            host_media_observation = _odm_request_host_action("observe-agent-a-media-path", timeout=30)
            if (host_media_observation.get("camera_id") != client_a["camera_id"]
                    or host_media_observation.get("path") != client_a["path"]
                    or host_media_observation.get("ready") is not False
                    or host_media_observation.get("publisher") is not False
                    or host_media_observation.get("readers") != 0):
                raise AssertionError("BLOCKED: host-side MediaMTX inventory did not confirm the expected invalid-enrollment path")
            negative_events.append({"event": "publisher-reader-absence-confirmed", "at_utc": datetime.now(timezone.utc).isoformat(),
                "elapsed_seconds": round(time.monotonic() - negative_started, 3)})
            result["cases"].append({"id": "ODM-ACC-TC-002", "status": "PASS",
                "owner_command_status": invalid_command.get("status"),
                "signaling_camera_id_before": signaling_observation.get("camera_id"),
                "signaling_state_before_owner_command": signaling_observation.get("camera_state"),
                "signaling_camera_id_after": signaling_after_observation.get("camera_id"),
                "signaling_state_after_observation": signaling_after_observation.get("camera_state"),
                "agent_container_status_after_observation": signaling_after_observation.get("agent_container_status"),
                "publisher_absent_for_seconds": 30, "reader_set_unchanged": True,
                "media_path_camera_id": host_media_observation.get("camera_id"),
                "events": negative_events})
            _criterion_status("ODM enrollment ordering", "PASS")
            result["agent_a_valid_credential_restore"] = _odm_request_host_action("restore-valid-agent-a")
            restored_agent = result["agent_a_valid_credential_restore"]
            result["agent_a_authenticated_reconnect"] = wait_for_authenticated_agent(
                camera_id=client_a["camera_id"],
                observe=lambda remaining: _odm_request_host_action(
                    "observe-agent-a-signaling", timeout=min(30.0, remaining)),
                wait=lambda seconds: page_a.wait_for_timeout(max(1, int(seconds * 1000))),
                timeout_seconds=30,
                expected_agent_container_id=restored_agent.get("agent_container_id"),
                minimum_last_seen_at=restored_agent.get("replacement_started_at"),
            )

            # Media signaling and device-control WSS start independently. Confirm
            # the real subscriber-authorized command route before streaming.
            result["device_command_readiness"] = []
            for client, page, auth in zip(clients, pages, auths):
                result["device_command_readiness"].append(wait_for_device_command_ready(
                    camera_id=client["camera_id"],
                    probe=lambda remaining, client=client, page=page, auth=auth:
                        _sim01_bounded_subscriber_command(page, api_base, client["subscriber_id"],
                            client["camera_id"], auth["csrf_token"], "get_capabilities",
                            timeout_seconds=remaining),
                    wait=lambda seconds, page=page:
                        page.wait_for_timeout(max(1, int(seconds * 1000))),
                    timeout_seconds=30,
                ))

            # Start and observe both agent publishers before opening either browser player.
            for client, page, auth in zip(clients, pages, auths):
                baseline = set(_reader_map(client["path"]))
                reader_baselines[client["path"]] = baseline
                command = _sim01_subscriber_command(page, api_base, client["subscriber_id"],
                    client["camera_id"], auth["csrf_token"], "start_stream")
                response = _assert_correlated_command(command, client["camera_id"], "start_stream")
                if not response.get("payload", {}).get("streaming"):
                    raise AssertionError(f"canonical start_stream did not acknowledge {client['camera_id']}")
                deadline = time.monotonic() + 30
                path = None
                while time.monotonic() < deadline:
                    path = _media_path(client["path"])
                    if path and path.get("ready"):
                        break
                    page.wait_for_timeout(200)
                if not path or not path.get("ready"):
                    raise AssertionError(f"agent-originated publisher did not become ready for {client['camera_id']}")
            for client, page in zip(clients, pages):
                panel = _prepare_client_playback(page, origin, api_base, client)
                panels[pages.index(page)] = panel
                panel.locator("[data-play]").click()
            for client, page, panel in zip(clients, pages, panels):
                panel.locator("iframe[data-player]").wait_for(state="attached", timeout=50000)
                frame = page.frame_locator(".client iframe[data-player]").first
                frame.locator("video").wait_for(timeout=30000)
                frames.append(frame)
                deadline = time.monotonic() + 20
                while time.monotonic() < deadline and not page._sim01_sessions:
                    page.wait_for_timeout(100)
                if not page._sim01_sessions:
                    raise AssertionError(f"protected playback grant was not issued for {client['camera_id']}")
                reader = _wait_new_reader(client["path"], reader_baselines[client["path"]])
                readers[client["path"]].add(reader)
                video = _wait_video(page, frame)
                observed = _odm_video_observation(frame, client)
                result["subscribers"].append({"subscriber_id": client["subscriber_id"],
                    "tenant_id": client["tenant_id"], "device_id": client["device_id"],
                    "camera_id": client["camera_id"], "path": client["path"],
                    "reader_observed": True,
                    "initial": observed,
                    "grant_count": len(page._sim01_sessions), "grants": [], "renewals": []})
            result["cases"].append({"id": "ODM-ACC-TC-007", "status": "PASS",
                "observations": [{"subscriber_id": item["subscriber_id"],
                    "camera_id": item["camera_id"], "path": item["path"],
                    "decoded_frames": item["initial"]["decoded_frames"],
                    "content_fingerprint": item["initial"]["content_fingerprint"],
                    "codec": item["initial"]["codec"], "width": item["initial"]["width"],
                    "height": item["initial"]["height"]} for item in result["subscribers"]]})
            direct_playback_denials = []
            cross_grant_denials = []
            for index, (client, page) in enumerate(zip(clients, pages)):
                other = clients[1 - index]
                other_page = pages[1 - index]
                offer_sdp = getattr(page, "_sim01_latest_whep_offer_sdp", "")
                if not offer_sdp.startswith("v="):
                    raise AssertionError("WHEP negative checks lack a valid browser-generated offer")
                # Issue a fresh grant through the opposite subscriber's normal BFF
                # session so expiry cannot make this path-binding check pass.
                fresh_grant = other_page.evaluate("""async ({apiBase, subscriber, camera, profile, csrf}) => {
                  const response = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}/media-sessions`, {
                    method:'POST', credentials:'include',
                    headers:{'Content-Type':'application/json','X-CSRF-Token':csrf},
                    body:JSON.stringify({demo_subscriber_id:subscriber,profile_id:profile,preferred_protocol:'WEBRTC'})
                  });
                  return {status:response.status, body:await response.json().catch(() => ({}))};
                }""", {"apiBase":api_base, "subscriber":other["subscriber_id"],
                    "camera":other["camera_id"], "profile":other["profile_id"],
                    "csrf":auths[1 - index]["csrf_token"]})
                foreign_session = fresh_grant.get("body", {})
                if (fresh_grant.get("status") != 201
                        or foreign_session.get("camera_id") != other["camera_id"]
                        or not foreign_session.get("media_credential")
                        or not foreign_session.get("expires_at")):
                    raise AssertionError("opposite subscriber did not receive a camera-bound fresh playback grant")
                foreign_expires = datetime.fromisoformat(foreign_session["expires_at"].replace("Z", "+00:00"))
                if foreign_expires <= datetime.now(timezone.utc) + timedelta(seconds=15):
                    raise AssertionError("opposite subscriber playback grant lacks a fifteen-second validity margin")
                _remember_private_acceptance_values([foreign_session["media_credential"]])
                direct_readers_before = set(_reader_map(other["path"]))
                direct = page.evaluate("""async ({path, offer}) => {
                  try {
                    const response = await fetch(`https://mediamtx.test/${encodeURIComponent(path)}/whep`, {
                      method:'POST', headers:{'Content-Type':'application/sdp','Accept':'application/sdp'}, body:offer
                    });
                    return {status:response.status};
                  } catch (error) {
                    return {status:null, errorType:error?.name || 'Error'};
                  }
                }""", {"path": other["path"], "offer": offer_sdp})
                if direct.get("status") not in (401, 403) or set(_reader_map(other["path"])) != direct_readers_before:
                    raise AssertionError("anonymous cross-tenant WHEP access was not denied without a reader side-effect")
                direct_playback_denials.append({"subscriber_id": client["subscriber_id"],
                    "other_camera_id": other["camera_id"], "status": direct["status"],
                    "reader_set_unchanged": True})
                # Replay the other subscriber's grant against this subscriber's camera path.
                readers_before = set(_reader_map(client["path"]))
                if foreign_expires <= datetime.now(timezone.utc) + timedelta(seconds=5):
                    raise AssertionError("opposite subscriber playback grant expired before the path-mismatch replay")
                replay = page.evaluate("""async ({path, credential, offer}) => {
                  try {
                    const response = await fetch(`https://mediamtx.test/${encodeURIComponent(path)}/whep`, {
                      method:'POST', headers:{'Authorization':`Bearer ${credential}`,'Content-Type':'application/sdp','Accept':'application/sdp'},
                      body:offer
                    });
                    return {status:response.status};
                  } catch (error) {
                    return {status:null, errorType:error?.name || 'Error'};
                  }
                }""", {"path": client["path"], "credential": foreign_session["media_credential"], "offer": offer_sdp})
                if replay.get("status") not in (401, 403) or set(_reader_map(client["path"])) != readers_before:
                    raise AssertionError("cross-tenant WHEP request using the other subscriber's grant was not denied without a reader side-effect")
                cleanup_status = other_page.evaluate("""async ({apiBase, sessionId, csrf}) => {
                  const response = await fetch(`${apiBase}/api/v1/media-sessions/${encodeURIComponent(sessionId)}`, {
                    method:'DELETE', credentials:'include', headers:{'X-CSRF-Token':csrf}
                  });
                  return response.status;
                }""", {"apiBase": api_base,
                    "sessionId": foreign_session["session_id"], "csrf": auths[1 - index]["csrf_token"]})
                if cleanup_status != 204:
                    raise AssertionError("cross-tenant WHEP probe grant was not revoked by its owning subscriber")
                # The response callback may be dispatched after evaluate() returns.
                # A confirmed 204 is the server-side revocation observation; keep
                # the local tracker consistent with that observed response.
                other_page._sim01_active_session_ids.discard(foreign_session["session_id"])
                cross_grant_denials.append({"subscriber_id": client["subscriber_id"],
                    "camera_id": client["camera_id"], "grant_owner_subscriber_id": other["subscriber_id"],
                    "status": replay["status"],
                    "reader_set_unchanged": True, "grant_cleanup_status": cleanup_status})
            result["cross_grant_whep_denials"] = cross_grant_denials
            result["cases"].append({"id":"ODM-ACC-TC-009-FOREIGN-GRANT", "status":"PASS",
                "directions": len(cross_grant_denials)})
            if result["subscribers"][0]["initial"]["content_fingerprint"] == result["subscribers"][1]["initial"]["content_fingerprint"]:
                raise AssertionError("ODM agent feeds were not distinguishable by decoded content")

            hold_started = time.monotonic()
            baselines = [_odm_video_observation(frame, client) for frame, client in zip(frames, clients)]
            changed = [False, False]
            while time.monotonic() - hold_started < 60:
                pages[0].wait_for_timeout(5000)
                for index, (client, page, frame) in enumerate(zip(clients, pages, frames)):
                    current = _odm_video_observation(frame, client)
                    if current["decoded_frames"] <= baselines[index]["decoded_frames"]:
                        raise AssertionError(f"ODM decoded frame counter stalled for {client['camera_id']}")
                    if current["current_time"] <= baselines[index]["current_time"]:
                        raise AssertionError(f"ODM video playback time stalled for {client['camera_id']}")
                    changed[index] = changed[index] or current["content_fingerprint"] != baselines[index]["content_fingerprint"]
                    result["subscribers"][index]["final_60s"] = current
                    baselines[index] = current
            if not all(changed):
                raise AssertionError("ODM browser did not observe changing camera-specific video content")
            result["cases"].append({"id": "ODM-ACC-TC-007-60S", "status": "PASS",
                "advancing_seconds": round(time.monotonic() - hold_started, 1), "content_changed": changed})
            _criterion_status("ODM distinct VP8 feeds with 60 seconds of advancing decoded frames", "PASS")

            # Keep each protected player active until both browser-observed renewals succeed.
            renewal_deadline = time.monotonic() + 150
            while time.monotonic() < renewal_deadline and any(sum(event["status"] == 200 for event in page._sim01_renewal_events) < 2 for page in pages):
                pages[0].wait_for_timeout(1000)
                for client, page, frame in zip(clients, pages, frames):
                    _odm_video_observation(frame, client)
            for index, (client, page) in enumerate(zip(clients, pages)):
                successful = [event for event in page._sim01_renewal_events if event["status"] == 200]
                if len(successful) < 2:
                    raise AssertionError(f"two protected grant renewals were not observed for {client['subscriber_id']}")
                result["subscribers"][index]["renewals"] = [
                    {"at_utc": event["at_utc"], "status": event["status"]} for event in successful[:2]]
            _criterion_status("ODM two successful grant renewals per subscriber", "PASS")

            # Five independently verified stop/reader-cleanup/restart rounds per subscriber.
            for client, page, panel, auth in zip(clients, pages, panels, auths):
                current_frame = page.frame_locator(".client iframe[data-player]").first
                for round_number in range(1, 6):
                    current_session = page._sim01_sessions[-1]
                    panel.locator("[data-stop]").click()
                    panel.locator("iframe[data-player]").wait_for(state="detached", timeout=15000)
                    _wait_owned_readers_gone(client["path"], readers[client["path"]],
                        baseline_ids=reader_baselines[client["path"]])
                    deleted_deadline = time.monotonic() + 10
                    while time.monotonic() < deleted_deadline and current_session.get("session_id") in page._sim01_active_session_ids:
                        page.wait_for_timeout(100)
                    if current_session.get("session_id") in page._sim01_active_session_ids:
                        raise AssertionError(f"stopped playback grant remained active for {client['camera_id']}")
                    before_count = len(page._sim01_sessions)
                    panel.locator("[data-play]").click()
                    panel.locator("iframe[data-player]").wait_for(state="attached", timeout=30000)
                    current_frame = page.frame_locator(".client iframe[data-player]").first
                    current_frame.locator("video").wait_for(timeout=30000)
                    grant_deadline = time.monotonic() + 20
                    while time.monotonic() < grant_deadline and len(page._sim01_sessions) <= before_count:
                        page.wait_for_timeout(100)
                    if len(page._sim01_sessions) <= before_count:
                        raise AssertionError(f"restart did not issue a new media grant for {client['camera_id']}")
                    snapshot = _wait_video(page, current_frame)
                    observed = _odm_video_observation(current_frame, client)
                    if observed["content_fingerprint"] != result["subscribers"][clients.index(client)]["initial"]["content_fingerprint"]:
                        # Dynamic content may be on a different animation phase; dimensions and identity path remain authoritative.
                        pass
                    _assert_advances(page, current_frame, snapshot, label=f"ODM {client['camera_id']} restart {round_number}")
                    new_reader = _wait_new_reader(client["path"], reader_baselines[client["path"]])
                    readers[client["path"]] = {new_reader}
                    result["subscribers"][clients.index(client)].setdefault("restart_rounds", []).append({
                        "round": round_number, "decoded_frames": observed["decoded_frames"],
                        "reader_reacquired": True, "grant_issued": True})
                    if client is clients[0]:
                        _odm_video_observation(frames[1], clients[1])
                if len(result["subscribers"][clients.index(client)].get("restart_rounds", [])) != 5:
                    raise AssertionError(f"ODM five stop/restart rounds were not completed for {client['camera_id']}")
            result["cases"].append({"id": "ODM-ACC-TC-008", "status": "PASS",
                "restart_rounds_per_subscriber": 5, "reader_cleanup_each_stop": True})
            _criterion_status("ODM five stop/restart rounds per subscriber", "PASS")

            # Logout must revoke the BFF session/grant; a fresh OIDC flow must recover owned playback.
            for index, (client, page, panel, auth) in enumerate(zip(clients, pages, panels, auths)):
                old_session = page._sim01_sessions[-1]
                panel.locator(".subscriber-auth-button").click()
                panel.locator(".subscriber-auth-status").get_by_text("Signed out", exact=True).wait_for(timeout=15000)
                session_status = page.evaluate("""async apiBase => (await fetch(`${apiBase}/api/v1/auth/session`, {credentials:'include'})).status""", api_base)
                renew_status = page.evaluate("""async ({apiBase,id,csrf}) => (await fetch(`${apiBase}/api/v1/media-sessions/${encodeURIComponent(id)}/renew`, {
                  method:'POST', credentials:'include', headers:{'Content-Type':'application/json','X-CSRF-Token':csrf}, body:'{}'
                })).status""", {"apiBase": api_base, "id": old_session["session_id"], "csrf": auth["csrf_token"]})
                replay_status = page.evaluate("""async ({url,credential}) => {
                  const endpoint = new URL(url); endpoint.search = '';
                  if (!endpoint.pathname.replace(/\\/$/, '').endsWith('/whep')) endpoint.pathname = `${endpoint.pathname.replace(/\\/$/, '')}/whep`;
                  return (await fetch(endpoint, {method:'POST', mode:'cors', credentials:'omit', cache:'no-store',
                    headers:{'Authorization':`Bearer ${credential}`,'Content-Type':'application/sdp'}, body:'v=0\\r\\n'})).status;
                }""", {"url": old_session["playback_url"], "credential": old_session["media_credential"]})
                if session_status != 401 or renew_status != 401 or replay_status != 401:
                    raise AssertionError(f"logout did not revoke the BFF session, renewal, and WHEP grant for {client['subscriber_id']}")
                _wait_owned_readers_gone(client["path"], readers[client["path"]], baseline_ids=reader_baselines[client["path"]])
                _sign_in_sim01_oidc(page, origin, client["subscriber_id"], users[client["subscriber_id"]])
                new_panel = page.locator(".client").nth(0)
                new_panel.locator(f'[data-camera] option[value="{client["camera_id"]}"]').wait_for(state="attached", timeout=15000)
                new_panel.locator("[data-camera]").select_option(client["camera_id"])
                new_panel.locator("[data-play]").click()
                new_panel.locator("iframe[data-player]").wait_for(state="attached", timeout=30000)
                recovered_frame = page.frame_locator(".client iframe[data-player]").first
                recovered_frame.locator("video").wait_for(timeout=30000)
                _wait_video(page, recovered_frame)
                _odm_video_observation(recovered_frame, client)
                recovered_reader = _wait_new_reader(client["path"], reader_baselines[client["path"]])
                readers[client["path"]] = {recovered_reader}
                result["subscribers"][index]["logout_revocation"] = {"session_status": session_status,
                    "renewal_status": renew_status, "whep_replay_status": replay_status,
                    "relogin": "PASS", "playback_recovered": True}
                result["subscribers"][index]["grants"] = [
                    {"camera_id": item.get("camera_id"), "issued_at": item.get("created_at"),
                     "expires_at": item.get("expires_at")}
                    for item in page._sim01_sessions]
                result["subscribers"][index]["grant_count"] = len(result["subscribers"][index]["grants"])
                result["subscribers"][index]["whep_events"] = [
                    {key: event.get(key) for key in ("method", "status", "observed_at_utc", "allow_origin", "location_origin")}
                    for event in page._sim01_whep_events]
                panels[index] = new_panel
                if index == 0:
                    _odm_video_observation(frames[1], clients[1])
            result["cases"].append({"id": "ODM-ACC-TC-012", "status": "PASS",
                                    "logout_revoked_grants_and_relogin_recovered": True})
            _criterion_status("ODM logout revocation and fresh OIDC login recovery", "PASS")
            result["status"] = "PASS"
        except Exception as exc:
            result["failure"] = {"type": type(exc).__name__}
            _criterion_status("ODM two-agent browser acceptance", "FAIL")
            raise
        finally:
            result["ended_at_utc"] = datetime.now(timezone.utc).isoformat()
            result["duration_seconds"] = round(time.monotonic() - start_monotonic, 3)
            for index, page in enumerate(pages):
                if index < len(result["subscribers"]):
                    result["subscribers"][index]["active_session_ids_at_failure"] = sorted(
                        page._sim01_active_session_ids)
                    result["subscribers"][index]["session_lifecycle_events"] = [
                        {key: event.get(key) for key in ("event", "session_id", "camera_id", "status", "at_utc")}
                        for event in page._sim01_lifecycle_events]
            try:
                cleanup_errors = []
                for index, (client, page, panel) in enumerate(zip(clients, pages, panels)):
                    try:
                        if panel.locator("[data-stop]").count() and panel.locator("[data-stop]").is_enabled():
                            panel.locator("[data-stop]").click(timeout=5000)
                        _wait_owned_readers_gone(client["path"], readers[client["path"]],
                            baseline_ids=reader_baselines[client["path"]])
                    except Exception as cleanup_error:
                        cleanup_errors.append({"camera_id": client["camera_id"], "error_type": type(cleanup_error).__name__,
                            "diagnostic": _safe_whep_error_text(str(cleanup_error))})
                result["cleanup"] = {"status": "PASS" if not cleanup_errors else "FAIL",
                    "readers_removed": not cleanup_errors, "errors": cleanup_errors}
                if cleanup_errors:
                    result["status"] = "FAIL"
            except Exception as cleanup_error:
                result["cleanup"] = {"status": "FAIL", "readers_removed": False,
                                      "error_type": type(cleanup_error).__name__}
                result["status"] = "FAIL"
            for context in contexts:
                try:
                    context.close()
                except Exception:
                    result["status"] = "FAIL"
            if browser is not None:
                try:
                    browser.close()
                except Exception:
                    result["status"] = "FAIL"
            _odm_write_browser_result(result)
            print("ODM_ACCEPTANCE_RESULT " + json.dumps(result, sort_keys=True), flush=True)

def test_live_single_subscriber_media_lifecycle(origin):
    clients = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")
    client = clients[0]
    other_camera = clients[1]["camera_id"]
    users = _sim01_oidc_users(clients)
    claim_secrets = _sim01_claim_secrets(clients)
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    with sync_playwright() as p:
        browser = chromium(p)
        context = browser.new_context(viewport={"width": 1420, "height": 1100})
        page = None
        reader_id = None
        reader_cleanup_verified = False
        publisher_state = {}
        reader_baseline = set()
        try:
            _instrument_rtc(context)
            page = context.new_page()
            page._sim01_api_base = api_base
            _record_page_events(page)
            panel, _auth = _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
            denied = page.evaluate("""async ({apiBase, camera}) => {
              const response = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}`, {credentials: 'include'});
              return response.status;
            }""", {"apiBase": api_base, "camera": other_camera})
            _criterion_check("Cross-tenant denial", denied == 403, {"cross_tenant_camera": other_camera, "status": denied})
            path_name = "vlab-cam-001"
            reader_baseline = set(_reader_map(path_name))
            def start_protected_playback():
                nonlocal reader_id, publisher_state
                _frame_panel, frame, session_result = _start_client(page, origin, api_base, client)
                path_state = _media_path(path_name)
                source_state = path_state.get("source") if isinstance(path_state, dict) else None
                publisher_state = {
                    "path": path_name,
                    "ready": bool(path_state and path_state.get("ready")),
                    "source_type": source_state.get("type") if isinstance(source_state, dict) else None,
                    "tracks": path_state.get("tracks", []) if isinstance(path_state, dict) else [],
                }
                print("CAMERA_PUBLISHER_STATE " + json.dumps(publisher_state), flush=True)
                _criterion_check("Camera publisher ready before playback", publisher_state["ready"], publisher_state)
                try:
                    initial_result = _wait_video(page, frame)
                except Exception as error:
                    raise AssertionError(json.dumps({
                        "playback_observation": type(error).__name__,
                        "whep_events": _whep_diagnostic_events(page),
                        "publisher_state": publisher_state,
                        "player_status": panel.locator("[data-status]").inner_text(),
                        "api_errors": page._sim01_api_errors,
                    })) from None
                try:
                    reader_id = _wait_new_reader(path_name, reader_baseline)
                except AssertionError as error:
                    raise AssertionError(json.dumps({
                        "reader_observation": str(error),
                        "whep_events": _whep_diagnostic_events(page),
                        "player_status": panel.locator("[data-status]").inner_text(),
                        "initial_video": initial_result,
                        "api_errors": page._sim01_api_errors,
                    })) from None
                return frame, session_result, initial_result
            frame, session, initial = _criterion_run("Protected WebRTC playback", start_protected_playback)
            started = time.monotonic()
            hold_seconds = max(60, int(os.environ.get("SIM01_HOLD_SECONDS", "60")))
            previous = _frame_snapshot(frame)
            def hold_advancing_video():
                nonlocal previous
                while time.monotonic() - started < hold_seconds:
                    page.wait_for_timeout(5000)
                    current = _frame_snapshot(frame)
                    assert current["currentTime"] > previous["currentTime"], {"before": previous, "after": current}
                    if previous["frames"] is not None and current["frames"] is not None:
                        assert current["frames"] > previous["frames"], {"before": previous, "after": current}
                    previous = current
            _criterion_run("60-second advancing video", hold_advancing_video)
            renewals = sum(status == 200 for status in page._sim01_renewals)
            _criterion_check("Two media renewals", renewals >= 2, {"successful_media_renewals": renewals})
            panel.locator(".subscriber-auth-button").click()
            panel.locator(".subscriber-auth-status").get_by_text("Signed out", exact=True).wait_for(timeout=15000)
            session_status = page.evaluate("""async apiBase => (await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'})).status""", api_base)
            _criterion_check("Logout revocation", session_status == 401, {"logout_session_status": session_status})
            grant_status = page.evaluate("""async ({url, credential}) => {
              const endpoint = new URL(url);
              endpoint.search = '';
              if (!endpoint.pathname.replace(/\\/$/, '').endsWith('/whep')) endpoint.pathname = `${endpoint.pathname.replace(/\\/$/, '')}/whep`;
              return (await fetch(endpoint, {method:'POST', mode:'cors', credentials:'omit', cache:'no-store', headers:{'Authorization':`Bearer ${credential}`,'Content-Type':'application/sdp'},body:'v=0\\r\\n'})).status;
            }""", {"url": session["playback_url"], "credential": session["media_credential"]})
            _criterion_check("Logout revocation", grant_status == 401, {"revoked_media_grant_status": grant_status})
            _criterion_run("No leaked MediaMTX readers",
                           lambda: _wait_owned_readers_gone(path_name, {reader_id}, baseline_ids=reader_baseline))
            reader_cleanup_verified = True
            whep_events = list(page._sim01_whep_events)
            preflight = next((event for event in whep_events if event["method"] == "OPTIONS"), None)
            creation = next((event for event in whep_events if event["method"] == "POST" and event["status"] == 201), None)
            deletion = next((event for event in reversed(whep_events) if event["method"] == "DELETE"), None)
            _criterion_check("Protected WebRTC playback",
                             bool((preflight is None or (preflight["status"] == 204 and preflight["allow_origin"] == "https://subscriber.test"))
                                  and creation and creation["allow_origin"] == "https://subscriber.test"
                                  and "location" in creation["expose_headers"] and creation["location_origin"] == "https://mediamtx.test"
                                  and deletion and (deletion["status"] in (200, 204)
                                                    or (deletion["status"] == 404 and session_status == 401
                                                        and grant_status == 401 and reader_cleanup_verified))
                                  and deletion["allow_origin"] == "https://subscriber.test"),
                             {"whep_preflight": preflight, "whep_post": creation, "whep_delete": deletion})
            print("WHEP_PROXY_ACCEPTANCE " + json.dumps({"options_status": preflight["status"] if preflight else "not observed", "post_status": creation["status"], "location_origin": creation["location_origin"], "delete_status": deletion["status"], "cors_origin": creation["allow_origin"]}), flush=True)
            active_grant_ids, grants_alive = _check_grants(api_base, [page])
            _criterion_check("Logout revocation", grants_alive == 0,
                             {"observed_session_ids": len(active_grant_ids), "still_issued": grants_alive})
            print("MEDIA_GATE " + json.dumps({"cross_tenant_status": denied, "initial_video": {"width": initial["width"], "height": initial["height"]}, "advancing_seconds": round(time.monotonic() - started, 1), "successful_renewals": renewals, "logout_session_status": session_status, "revoked_grant_status": grant_status, "reader_cleanup": "PASS", "active_test_grants": grants_alive}), flush=True)
        finally:
            if page is not None and reader_id and not reader_cleanup_verified:
                try:
                    panels = page.locator(".client").first
                    if panels.locator("[data-stop]").count():
                        panels.locator("[data-stop]").click(timeout=1500)
                    _wait_owned_readers_gone("vlab-cam-001", {reader_id}, baseline_ids=reader_baseline, timeout=10)
                except MediaMTXUnavailableError as error:
                    raise unittest.SkipTest(f"BLOCKED: reader cleanup could not be observed ({type(error).__name__})") from None
                except Exception as error:
                    print("MEDIA_READER_CLEANUP_FAILURE " + json.dumps({"error": f"{type(error).__name__}: {error}", "path": "vlab-cam-001", "owned_reader_id": reader_id}), flush=True)
                    _criterion_status("No leaked MediaMTX readers", "FAIL")
                else:
                    _criterion_status("No leaked MediaMTX readers", "PASS")
            context.close()
            browser.close()


def _playback_restart_evidence(page, panel, client, path_name, cycle, phase):
    path = _media_path(path_name)
    session = page._sim01_sessions[-1] if page._sim01_sessions else {}
    try:
        player_status = panel.locator("[data-status]").inner_text()
    except Exception:
        player_status = "unavailable"
    return {
        "phase": phase,
        "cycle": cycle,
        "subscriber_id": client["subscriber_id"],
        "camera_id": client["camera_id"],
        "session_id": session.get("session_id"),
        "grant_expires_at": session.get("expires_at"),
        "active_session_ids": sorted(page._sim01_active_session_ids),
        "iframe_count": panel.locator("iframe[data-player]").count(),
        "player_status": player_status,
        "whep_events": page._sim01_whep_events[-4:],
        "lifecycle_events": page._sim01_lifecycle_events,
        "renewal_events": page._sim01_renewal_events,
        "api_errors": page._sim01_api_errors[-8:],
        "api_requests": _api_request_diagnostics(page),
        "media_path": {"ready": bool(path and path.get("ready")), "reader_ids": sorted(_reader_map(path_name))},
    }


def _api_request_diagnostics(page, limit=20):
    now = time.monotonic()
    events = []
    for source in page._sim01_api_requests[-limit:]:
        event = {key: value for key, value in source.items() if not key.startswith("_")}
        if "_started_monotonic" in source:
            event["elapsed_ms"] = round((now - source["_started_monotonic"]) * 1000)
        events.append(event)
    return events


def test_live_single_subscriber_playback_restart_cycles(origin):
    """Reproduce one restart and then five consecutive restarts with full lifecycle evidence."""
    client = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")[0]
    users = _sim01_oidc_users([client])
    claim_secrets = _sim01_claim_secrets([client])
    api_base = _sim01_api_base()
    path_name = "vlab-cam-001"
    _live_prerequisites(api_base)
    baseline_readers = set(_reader_map(path_name))
    with sync_playwright() as p:
        browser = chromium(p)
        context = browser.new_context(viewport={"width": 1420, "height": 1100}, permissions=[])
        page = None
        panel = None
        current_reader = None
        try:
            _instrument_rtc(context)
            page = context.new_page()
            page._sim01_api_base = api_base
            _record_page_events(page)
            panel, _auth = _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
            panel, frame, session = _start_client(page, origin, api_base, client)
            current_reader = _wait_new_reader(path_name, baseline_readers)
            initial = _wait_video(page, frame)
            initial_whep = [event for event in page._sim01_whep_events if event["method"] == "POST"]
            _criterion_check("Single-subscriber playback stop/restart cycles", bool(initial_whep) and initial_whep[-1]["status"] == 201,
                             {"subscriber": client["subscriber_id"], "camera": client["camera_id"], "initial_session_id": session.get("session_id"), "whep": initial_whep[-1] if initial_whep else None})

            for phase, cycle_count in (("single-cycle", 1), ("five-consecutive-cycles", 5)):
                for cycle in range(1, cycle_count + 1):
                    stopped_session = page._sim01_sessions[-1]
                    whep_event_start = len(page._sim01_whep_events)
                    grant_start = len(page._sim01_sessions)
                    try:
                        panel.locator("[data-stop]").click()
                        panel.locator("iframe[data-player]").wait_for(state="detached", timeout=10000)
                        _wait_owned_readers_gone(path_name, {current_reader}, baseline_ids=baseline_readers)
                        revoke_deadline = time.monotonic() + 10
                        while time.monotonic() < revoke_deadline and stopped_session.get("session_id") in page._sim01_active_session_ids:
                            page.wait_for_timeout(100)
                        if stopped_session.get("session_id") in page._sim01_active_session_ids:
                            raise AssertionError("BFF playback grant DELETE was not observed before restarting")

                        panel.locator("[data-play]").click()
                        panel.locator("iframe[data-player]").wait_for(state="attached", timeout=30000)
                        grant_deadline = time.monotonic() + 30
                        while time.monotonic() < grant_deadline and len(page._sim01_sessions) <= grant_start:
                            page.wait_for_timeout(100)
                        if len(page._sim01_sessions) <= grant_start:
                            raise AssertionError("restart did not issue a fresh BFF media grant")
                        frame = page.frame_locator(".client iframe[data-player]").first
                        restarted = _wait_video(page, frame)
                        whep_events = page._sim01_whep_events[whep_event_start:]
                        whep_posts = [event for event in whep_events if event["method"] == "POST"]
                        if not whep_posts or whep_posts[-1]["status"] != 201:
                            raise AssertionError("restart did not complete a protected WHEP negotiation")
                        new_reader = _wait_new_reader(path_name, baseline_readers)
                        _assert_advances(page, frame, restarted, label=f"{phase} {cycle} {client['subscriber_id']} after restart")
                        current_reader = new_reader
                        print("PLAYBACK_RESTART_CYCLE " + json.dumps({
                            "phase": phase, "cycle": cycle, "subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"],
                            "old_session_id": stopped_session.get("session_id"), "old_grant_expired_at": stopped_session.get("expires_at"),
                            "new_session_id": page._sim01_sessions[-1].get("session_id"), "new_grant_expires_at": page._sim01_sessions[-1].get("expires_at"),
                            "whep": whep_posts[-1], "reader_id": current_reader, "video_frames": restarted.get("frames"),
                        }), flush=True)
                    except Exception:
                        _criterion_status("Single-subscriber playback stop/restart cycles", "FAIL")
                        print("PLAYBACK_RESTART_FAILURE " + json.dumps(_playback_restart_evidence(page, panel, client, path_name, cycle, phase)), flush=True)
                        raise

            _criterion_status("Single-subscriber playback stop/restart cycles", "PASS")
        finally:
            context.close()
            browser.close()
            _wait_test_readers_gone(path_name, baseline_readers)


def test_live_four_camera_playback_independent_stop_restart_cycles_and_audio(origin):
    clients = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")
    _assert_unique_client_assignments(clients)
    users = _sim01_oidc_users(clients)
    claim_secrets = _sim01_claim_secrets(clients)
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    with sync_playwright() as p:
        browser = chromium(p)
        contexts, pages, panels, auths, frames, reader_ids, reader_baselines, initial_reader_baselines = [], [], [], [], [], [], [], []
        try:
            try:
                for client in clients:
                    context = browser.new_context(viewport={"width": 1420, "height": 1100}, permissions=[])
                    contexts.append(context)
                    _instrument_rtc(context)
                    page = context.new_page(); pages.append(page)
                    page._sim01_api_base = api_base
                    _record_page_events(page)
                    panel, auth = _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
                    camera_options = panel.locator("[data-camera] option").evaluate_all("options => options.map(option => option.value).filter(Boolean)")
                    assert camera_options == [client["camera_id"]], {"subscriber": client["subscriber_id"], "owned_camera_options": camera_options}
                    panels.append(panel); auths.append(auth)
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: four-camera context setup lost media observation ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Four independent browser contexts", "FAIL")
                raise
            _criterion_status("Four independent browser contexts", "PASS")
            playback_panels = []
            paths_and_baselines = []
            # Bring every publisher up before issuing any short-lived playback
            # grant, then prepare every browser and dispatch playback starts
            # before waiting on an individual WHEP exchange.
            for index, (client, page, auth) in enumerate(zip(clients, pages, auths)):
                path_name = f"vlab-cam-{int(client['camera_id'][-1]) - 4:03d}"
                baseline_ids = set(_reader_map(path_name))
                start_result = _sim01_subscriber_command(page, api_base, client["subscriber_id"], client["camera_id"], auth["csrf_token"], "start_stream")
                start_response = _assert_correlated_command(start_result, client["camera_id"], "start_stream")
                if not start_response.get("payload", {}).get("streaming"):
                    _criterion_check("Camera publisher ready before playback", False, {"subscriber": client["subscriber_id"], "camera": client["camera_id"], "start_response": start_response})
                deadline = time.monotonic() + 20
                path = None
                while time.monotonic() < deadline:
                    path = _media_path(path_name)
                    if path and path.get("ready"):
                        break
                    pages[0].wait_for_timeout(200)
                _criterion_check("Camera publisher ready before playback", bool(path and path.get("ready")), {"subscriber": client["subscriber_id"], "camera": client["camera_id"], "path": path_name})
                playback_panels.append(_prepare_client_playback(page, origin, api_base, client))
                paths_and_baselines.append((path_name, baseline_ids))
            for panel in playback_panels:
                panel.locator("[data-play]").click()
            for client, page, panel, (path_name, baseline_ids) in zip(clients, pages, playback_panels, paths_and_baselines):
                player_deadline = time.monotonic() + 50
                while time.monotonic() < player_deadline and panel.locator("iframe[data-player]").count() == 0:
                    page.wait_for_timeout(100)
                if panel.locator("iframe[data-player]").count() == 0:
                    raise AssertionError(f"concurrent playback did not create a player for {client['subscriber_id']}")
                frame = page.frame_locator(".client iframe[data-player]").first
                try:
                    frame.locator("video").wait_for(timeout=30000)
                except Exception as error:
                    print("FOUR_VIEWER_START_FAILURE " + json.dumps(_playback_restart_evidence(page, panel, client, path_name, 0, f"video-element-{type(error).__name__}")), flush=True)
                    raise
                session_deadline = time.monotonic() + 15
                while time.monotonic() < session_deadline and not page._sim01_sessions:
                    page.wait_for_timeout(100)
                if not page._sim01_sessions:
                    raise AssertionError(f"media grant was not observed for {client['subscriber_id']}")
                reader_id = _wait_new_reader(path_name, baseline_ids)
                frames.append(frame)
                reader_ids.append(reader_id); reader_baselines.append((path_name, baseline_ids))
                initial_reader_baselines.append((path_name, baseline_ids))
                print("FOUR_VIEWER_START_TIMELINE " + json.dumps({"subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"], "events": page._sim01_lifecycle_events, "whep": page._sim01_whep_events, "reader_id": reader_id, "reader_observed_at_utc": datetime.now(timezone.utc).isoformat()}), flush=True)
            for index, page in enumerate(pages):
                other = clients[(index + 1) % len(clients)]["camera_id"]
                denied = page.evaluate("""async ({apiBase, camera}) => {
                  const response = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(camera)}`, {credentials: 'include'});
                  return response.status;
                }""", {"apiBase": api_base, "camera": other})
                _criterion_check("Cross-tenant denial", denied == 403,
                                 {"subscriber": clients[index]["subscriber_id"], "cross_tenant_camera": other, "status": denied})
            try:
                initial = [_wait_video(page, frame) for page, frame in zip(pages, frames)]
                for index, snapshot in enumerate(initial):
                    pages[index]._sim01_lifecycle_events.append({"at_utc": datetime.now(timezone.utc).isoformat(), "event": "first-decoded-frame", "session_id": pages[index]._sim01_sessions[-1].get("session_id"), "subscriber_id": clients[index]["subscriber_id"], "camera_id": clients[index]["camera_id"], "decoded_frames": snapshot.get("frames"), "width": snapshot.get("width"), "height": snapshot.get("height")})
                    assert snapshot["width"] > 0 and snapshot["height"] > 0, snapshot
                    assert any(entry.get("framesDecoded", 0) > 0 for peer in snapshot["rtc"] for entry in peer["inbound"] if entry.get("kind") == "video") or snapshot["frames"] > 1, snapshot
                    path = _media_path(["vlab-cam-001", "vlab-cam-002", "vlab-cam-003", "vlab-cam-004"][index])
                    assert path is not None and path.get("ready"), path
                    whep_posts = [event for event in pages[index]._sim01_whep_events if event["method"] == "POST"]
                    _criterion_check("Protected WebRTC playback", bool(whep_posts) and whep_posts[-1]["status"] == 201, {"subscriber": clients[index]["subscriber_id"], "whep": whep_posts})
                    print("FOUR_VIEWER_START_TIMELINE " + json.dumps({"subscriber_id": clients[index]["subscriber_id"], "camera_id": clients[index]["camera_id"], "events": pages[index]._sim01_lifecycle_events, "whep": _whep_diagnostic_events(pages[index]), "reader_id": reader_ids[index]}), flush=True)
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: four-camera feeds could not be observed ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Four simultaneous advancing feeds", "FAIL")
                for index in range(len(pages)):
                    try:
                        path_name = f"vlab-cam-{index + 1:03d}"
                        print("FOUR_VIEWER_INITIAL_FAILURE " + json.dumps(_playback_restart_evidence(pages[index], panels[index], clients[index], path_name, 0, "initial-decode")), flush=True)
                    except Exception:
                        pass
                raise
            baseline = [_frame_snapshot(frame) for frame in frames]
            hold_seconds = max(60, int(os.environ.get("SIM01_HOLD_SECONDS", "60")))
            hold_started = time.monotonic()
            try:
                while time.monotonic() - hold_started < hold_seconds:
                    pages[0].wait_for_timeout(5000)
                    current = [_frame_snapshot(frame) for frame in frames]
                    for index, (before, after) in enumerate(zip(baseline, current)):
                        assert after["currentTime"] > before["currentTime"], {"client": index, "before": before, "after": after}
                        if before["frames"] is not None and after["frames"] is not None:
                            assert after["frames"] > before["frames"], {"client": index, "before": before, "after": after}
                    baseline = current
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: simultaneous feeds could not be observed ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Four simultaneous advancing feeds", "FAIL")
                raise
            marker_colors = (("red", lambda rgb: rgb[0] > 150 and rgb[1] < 110 and rgb[2] < 110),
                             ("lime", lambda rgb: rgb[1] > 150 and rgb[0] < 110 and rgb[2] < 110),
                             ("blue", lambda rgb: rgb[2] > 150 and rgb[0] < 110 and rgb[1] < 110),
                             ("yellow", lambda rgb: rgb[0] > 150 and rgb[1] > 150 and rgb[2] < 110))
            for index, (frame, (expected, matches)) in enumerate(zip(frames, marker_colors)):
                try:
                    pixel = frame.locator("video").evaluate("""video => {
                  const canvas = document.createElement('canvas'); canvas.width = video.videoWidth; canvas.height = video.videoHeight;
                  const context = canvas.getContext('2d'); context.drawImage(video, 0, 0);
                  return Array.from(context.getImageData(20, 20, 1, 1).data).slice(0, 3);
                    }""")
                except Exception as error:
                    _criterion_status("Four distinct camera feeds", "FAIL")
                    raise AssertionError(f"camera marker could not be sampled ({type(error).__name__})") from None
                _criterion_check("Four distinct camera feeds", matches(pixel), {"subscriber": clients[index]["subscriber_id"], "camera": clients[index]["camera_id"], "expected_marker": expected, "pixel_rgb": pixel})
            _criterion_status("Four distinct camera feeds", "PASS")
            _criterion_status("Four simultaneous advancing feeds", "PASS")
            _criterion_status("60-second advancing video", "PASS")
            final = [_frame_snapshot(frame) for frame in frames]
            print("LIVE_CLIENTS " + json.dumps([{"subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"], "video": snapshot, "rtc": snapshot["rtc"], "concurrent_seconds": round(time.monotonic() - hold_started, 1)} for client, snapshot in zip(clients, final)]), flush=True)
            for index, page in enumerate(pages):
                successful_renewals = sum(event["status"] == 200 for event in page._sim01_renewal_events)
                _criterion_check("Two media renewals", successful_renewals >= 2,
                                 {"subscriber": clients[index]["subscriber_id"], "successful_media_renewals": successful_renewals, "renewal_timeline": page._sim01_renewal_events})
            if os.environ.get("SIM01_FOUR_FEED_ONLY", "").strip() == "1":
                _criterion_status("Four-feed startup and renewal focus", "PASS")
                return
            # Five start/stop cycles per viewer, while checking all peers continue.
            try:
                for cycle in range(5):
                    for stopped in range(4):
                        client = clients[stopped]
                        path_name, baseline_ids = reader_baselines[stopped]
                        stopped_session = pages[stopped]._sim01_sessions[-1]
                        prior_session_count = len(pages[stopped]._sim01_sessions)
                        prior_whep_count = len(pages[stopped]._sim01_whep_events)
                        panels[stopped].locator("[data-stop]").click()
                        panels[stopped].locator("iframe[data-player]").wait_for(state="detached", timeout=10000)
                        _wait_owned_readers_gone(path_name, {reader_ids[stopped]}, baseline_ids=baseline_ids)
                        revoke_deadline = time.monotonic() + 10
                        while time.monotonic() < revoke_deadline and stopped_session.get("session_id") in pages[stopped]._sim01_active_session_ids:
                            pages[stopped].wait_for_timeout(100)
                        if stopped_session.get("session_id") in pages[stopped]._sim01_active_session_ids:
                            raise AssertionError(json.dumps(_playback_restart_evidence(pages[stopped], panels[stopped], client, path_name, cycle + 1, "four-viewer-stop")))
                        for index in range(4):
                            if index == stopped:
                                continue
                            before = _frame_snapshot(frames[index])
                            _assert_advances(pages[index], frames[index], before, label=f"cycle {cycle + 1} viewer {index} while viewer {stopped} stopped")
                        baseline_ids = set(_reader_map(path_name))
                        panels[stopped].locator("[data-play]").click()
                        panels[stopped].locator("iframe[data-player]").wait_for(timeout=30000)
                        frames[stopped] = pages[stopped].frame_locator(".client iframe[data-player]").first
                        grant_deadline = time.monotonic() + 30
                        while time.monotonic() < grant_deadline and len(pages[stopped]._sim01_sessions) <= prior_session_count:
                            pages[stopped].wait_for_timeout(100)
                        if len(pages[stopped]._sim01_sessions) <= prior_session_count:
                            raise AssertionError(json.dumps(_playback_restart_evidence(pages[stopped], panels[stopped], client, path_name, cycle + 1, "four-viewer-grant")))
                        if pages[stopped]._sim01_sessions[-1].get("session_id") == stopped_session.get("session_id"):
                            raise AssertionError("player restart reused its revoked media grant")
                        restarted = _wait_video(pages[stopped], frames[stopped])
                        whep_events = pages[stopped]._sim01_whep_events[prior_whep_count:]
                        whep_posts = [event for event in whep_events if event["method"] == "POST"]
                        if not whep_posts or whep_posts[-1]["status"] != 201:
                            raise AssertionError(json.dumps(_playback_restart_evidence(pages[stopped], panels[stopped], client, path_name, cycle + 1, "four-viewer-whep")))
                        reader_ids[stopped] = _wait_new_reader(path_name, baseline_ids)
                        reader_baselines[stopped] = (path_name, baseline_ids)
                        _assert_advances(pages[stopped], frames[stopped], restarted, label=f"cycle {cycle + 1} viewer {stopped} after restart")
                        print("PLAYBACK_RESTART_CYCLE " + json.dumps({
                            "observed_at_utc": whep_posts[-1]["observed_at_utc"], "cycle": cycle + 1,
                            "subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"],
                            "old_session_id": stopped_session.get("session_id"), "new_session_id": pages[stopped]._sim01_sessions[-1].get("session_id"),
                            "whep_status": whep_posts[-1]["status"], "location_path": whep_posts[-1]["location_path"],
                            "reader_id": reader_ids[stopped], "decoded_frames": restarted.get("frames"),
                        }), flush=True)
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: stop/restart readers could not be observed ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Five stop/restart cycles per viewer", "FAIL")
                try:
                    current = stopped if isinstance(stopped, int) and stopped < len(pages) else 0
                    path_name = f"vlab-cam-{current + 1:03d}"
                    print("PLAYBACK_RESTART_FAILURE " + json.dumps(_playback_restart_evidence(pages[current], panels[current], clients[current], path_name, cycle + 1, "four-viewer-cycle")), flush=True)
                except Exception:
                    pass
                raise
            _criterion_status("Five stop/restart cycles per viewer", "PASS")
            assert not any("stop_stream" in body for page in pages for body in page._sim01_commands)
            # Mute is client-local; dashboard reloads only that client’s player.
            before_audio = _frame_snapshot(frames[1])
            panels[1].locator("[data-mute]").click()
            assert panels[1].locator("[data-mute]").get_attribute("aria-pressed") == "true"
            assert panels[2].locator("[data-mute]").get_attribute("aria-pressed") == "false"
            # Mute is delivered to the cross-origin player by postMessage, so
            # wait for the iframe event loop to apply the client-local state.
            mute_deadline = time.monotonic() + 5
            while time.monotonic() < mute_deadline and frames[1].locator("video").evaluate("video => video.muted") is not True:
                pages[1].wait_for_timeout(50)
            assert frames[1].locator("video").evaluate("video => video.muted") is True
            assert frames[2].locator("video").evaluate("video => video.muted") is False
            audio_tracks = [track for peer in before_audio["rtc"] for track in peer["tracks"] if track == "audio"]
            audio_bytes = [entry.get("bytesReceived", 0) for peer in before_audio["rtc"] for entry in peer["inbound"] if entry.get("kind") == "audio"]
            assert audio_tracks and any(value > 0 for value in audio_bytes), {"tracks": audio_tracks, "audio_bytes": audio_bytes}
            assert frames[0].locator("video").evaluate("video => video.muted") is False
            assert frames[2].locator("video").evaluate("video => video.muted") is False
            print("AUDIO " + json.dumps({"received_audio_tracks": len(audio_tracks), "bytes_received": audio_bytes, "mute_is_client_local": True}), flush=True)
            # Exercise BFF logout while an authorized player and grant are live.
            logout_client = clients[0]
            logout_page = pages[0]
            logout_panel = panels[0]
            logout_session = logout_page._sim01_sessions[-1]
            logout_panel.locator(".subscriber-auth-button").click()
            logout_panel.locator(".subscriber-auth-status").get_by_text("Signed out", exact=True).wait_for(timeout=15000)
            auth_after_logout = logout_page.evaluate("""async apiBase => {
              const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
              return response.status;
            }""", api_base)
            _criterion_check("Logout revocation", auth_after_logout == 401, {"logout_session_status": auth_after_logout})
            reauthenticated_panel, reauthenticated_session = _sign_in_sim01_oidc(
                logout_page, origin, logout_client["subscriber_id"], users[logout_client["subscriber_id"]],
            )
            _criterion_check("Logout and subsequent login",
                             reauthenticated_session.get("subject") == logout_client["subscriber_id"],
                             {"subscriber": logout_client["subscriber_id"], "session_restored": reauthenticated_session.get("subject") == logout_client["subscriber_id"]})
            rejected = logout_page.evaluate("""async ({url, credential}) => {
              const response = await fetch(url, {method: 'POST', mode: 'cors', credentials: 'omit', cache: 'no-store',
                headers: {'Authorization': `Bearer ${credential}`, 'Content-Type': 'application/sdp'}, body: 'v=0\\r\\n'});
              return response.status;
            }""", {"url": logout_session["playback_url"], "credential": logout_session["media_credential"]})
            _criterion_check("Logout revocation", rejected in (401, 403, 404), {"revoked_media_grant_status": rejected, "denial_status": "PASS" if rejected in (401, 403, 404) else "FAIL"})
            _wait_owned_readers_gone("vlab-cam-001", {reader_ids[0]}, baseline_ids=reader_baselines[0][1])
            for index in (1, 2, 3):
                _criterion_attempt("Unaffected viewers continue", lambda index=index:
                                   _assert_advances(pages[index], frames[index], _frame_snapshot(frames[index]), label=f"viewer {index + 1} while subscriber A logged out"))
            for index, path_name in enumerate(["vlab-cam-001", "vlab-cam-002", "vlab-cam-003", "vlab-cam-004"]):
                if index == 0:
                    continue
                panels[index].locator("[data-stop]").click()
                panels[index].locator("iframe[data-player]").wait_for(state="detached", timeout=10000)
                _wait_owned_readers_gone(path_name, {reader_ids[index]}, baseline_ids=reader_baselines[index][1])
            try:
                for path_name, baseline_ids in initial_reader_baselines:
                    _wait_test_readers_gone(path_name, baseline_ids)
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: not all test-owned readers could be observed ({type(error).__name__})") from None
            except Exception:
                _criterion_status("No leaked MediaMTX readers", "FAIL")
                raise
            _criterion_status("No leaked MediaMTX readers", "PASS")
            active_grant_ids, grants_alive = _check_grants(api_base, pages)
            _criterion_check("Logout revocation", grants_alive == 0,
                             {"observed_test_grant_ids": len(active_grant_ids), "still_issued": grants_alive})
        finally:
            for context in contexts:
                context.close()
            browser.close()
            try:
                for path_name, baseline_ids in initial_reader_baselines:
                    _wait_test_readers_gone(path_name, baseline_ids)
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: reader cleanup could not be observed ({type(error).__name__})") from None
            except Exception:
                _criterion_status("No leaked MediaMTX readers", "FAIL")
                raise
            _criterion_status("No leaked MediaMTX readers", "PASS")


def test_live_shared_camera_viewers_are_independent(origin):
    clients = _client_config("SIM01_SHARED_CLIENTS_JSON", "clients-shared-camera.json")
    camera_ids = {item["camera_id"] for item in clients}
    if len(camera_ids) != 1:
        raise AssertionError("SIM01_SHARED_CLIENTS_JSON must assign the same camera to all four authorized demo identities")
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    with sync_playwright() as p:
        browser = chromium(p)
        contexts, pages, panels, frames, owned_readers = [], [], [], [], []
        initial_reader_ids = set(_reader_map("vlab-cam-001"))
        try:
            for client in clients:
                context = browser.new_context(viewport={"width": 1420, "height": 1100})
                contexts.append(context); _instrument_rtc(context); page = context.new_page(); pages.append(page)
                _record_page_events(page)
                baseline_ids = set(_reader_map("vlab-cam-001"))
                panel, frame, _ = _start_client(page, origin, api_base, client); panels.append(panel); frames.append(frame)
                owned_readers.append(_wait_new_reader("vlab-cam-001", baseline_ids))
            snapshots = [_wait_video(page, frame) for page, frame in zip(pages, frames)]
            assert all(item["width"] > 0 and item["height"] > 0 for item in snapshots), snapshots
            print("LIVE_SHARED_CLIENTS " + json.dumps([{"subscriber_id": client["subscriber_id"], "camera_id": client["camera_id"], "video": snapshot, "connection_state": "not exposed by cross-origin player"} for client, snapshot in zip(clients, snapshots)]), flush=True)
            path_before = _media_path("vlab-cam-001")
            path_before_reader_ids = set(_reader_map("vlab-cam-001"))
            panels[1].locator("[data-stop]").click()
            assert panels[1].locator("iframe[data-player]").count() == 0
            _wait_owned_readers_gone("vlab-cam-001", {owned_readers[1]}, baseline_ids=initial_reader_ids)
            for index in (0, 2, 3):
                before = _frame_snapshot(frames[index]); _assert_advances(pages[index], frames[index], before, label=f"shared viewer {index} while B stopped")
            reconnect_baseline = set(_reader_map("vlab-cam-001"))
            panels[1].locator("[data-play]").click()
            panels[1].locator("iframe[data-player]").wait_for(timeout=30000)
            frames[1] = pages[1].frame_locator(".client iframe[data-player]").first
            owned_readers[1] = _wait_new_reader("vlab-cam-001", reconnect_baseline)
            restarted = _wait_video(pages[1], frames[1])
            for index in (0, 2, 3):
                before = _frame_snapshot(frames[index]); _assert_advances(pages[index], frames[index], before, label=f"shared viewer {index} after B reconnect")
            path_after = _media_path("vlab-cam-001")
            print("SHARED_CAMERA " + json.dumps({"camera_id": "TM-CAM-0005", "viewers": [{"subscriber_id": c["subscriber_id"], "camera_id": c["camera_id"], "video": s} for c, s in zip(clients, snapshots)], "baseline_readers": sorted(set(path_before_reader_ids) - set(owned_readers)), "remaining_reader_ids": sorted(_reader_map("vlab-cam-001")), "viewer_b_reconnected": restarted["frames"]}), flush=True)
            assert not any("stop_stream" in body for page in pages for body in page._sim01_commands)
            _, grants_alive = _check_grants(api_base, pages)
            assert grants_alive == sum(len(page._sim01_sessions) for page in pages)
            for index, panel in enumerate(panels):
                if index == 1:
                    continue
                panel.locator("[data-stop]").click()
                _wait_owned_readers_gone("vlab-cam-001", {owned_readers[index]}, baseline_ids=initial_reader_ids)
            panels[1].locator("[data-stop]").click()
            _wait_owned_readers_gone("vlab-cam-001", {owned_readers[1]}, baseline_ids=initial_reader_ids)
            _wait_test_readers_gone("vlab-cam-001", initial_reader_ids)
            for reader_id in owned_readers:
                _wait_owned_readers_gone("vlab-cam-001", {reader_id})
        finally:
            for context in contexts:
                context.close()
            browser.close()


def _fixture_compose():
    repo = ROOT.parents[1]
    project = _acceptance_project()
    acceptance_file = ROOT / "fixtures/compose.acceptance.yml"
    if not acceptance_file.is_file():
        raise AssertionError("isolated acceptance Compose file is missing; shared SIM-01 Compose is not an acceptable fallback")
    return ["docker", "compose", "-p", project, "-f", str(repo / "isp_management_abstraction/docker-compose.camera.yml"), "-f", str(acceptance_file)]


def _assert_compose_service_owned(service):
    """Fail closed unless the selected service belongs to the named test project."""
    project = _acceptance_project()
    if service not in {"virtual-camera-lab", "camera-platform"}:
        raise AssertionError(f"refusing destructive access to unexpected Compose service: {service}")
    _assert_acceptance_project_isolated()
    compose = _fixture_compose()
    result = subprocess.run(compose + ["ps", "-q", service], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=20)
    container_ids = [line.strip() for line in result.stdout.splitlines() if line.strip()]
    if result.returncode or len(container_ids) != 1:
        raise AssertionError(f"isolated {service} container is unavailable or ambiguous; no service action was sent")
    inspect = subprocess.run(["docker", "inspect", "--format={{json .Config.Labels}}", container_ids[0]], capture_output=True, text=True, timeout=15)
    if inspect.returncode:
        raise AssertionError(f"could not verify isolated {service} ownership; no service action was sent")
    try:
        labels = json.loads(inspect.stdout)
    except json.JSONDecodeError:
        raise AssertionError(f"{service} ownership labels are invalid; no service action was sent") from None
    if labels.get("com.docker.compose.project") != project or labels.get("com.docker.compose.service") != service:
        raise AssertionError(f"{service} is not owned by the requested disposable project; no service action was sent")
    return container_ids[0]


def _set_camera_fault(camera_id, action):
    if action not in {"interrupt", "recover"} or not camera_id or any(not (character.isalnum() or character in "-_") for character in camera_id):
        raise AssertionError("invalid isolated camera fault request")
    if _internal_browser():
        token = os.environ.get("CAMERA_CONTROL_TOKEN", "")
        base = os.environ.get("SIM01_VIRTUAL_CAMERA_LAB_URL", "").strip().rstrip("/")
        parsed = urlsplit(base)
        if not token or parsed.scheme != "http" or parsed.hostname != "virtual-camera-lab" or parsed.port != 8096 or parsed.username or parsed.password or parsed.path or parsed.query or parsed.fragment:
            raise AssertionError("internal camera fault hook requires an authenticated virtual-camera-lab:8096 endpoint")
        request = Request(
            f"{base}/lab/v1/cameras/{camera_id}/fault",
            data=json.dumps({"action": action}).encode("utf-8"),
            method="POST",
            headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"},
        )
        try:
            with urlopen(request, timeout=20) as response:
                if response.status not in (200, 202, 204):
                    raise RuntimeError(f"camera test hook {action} failed (HTTP {response.status})")
        except HTTPError as error:
            if error.code in (401, 403):
                raise RuntimeError(f"camera test hook {action} authorization failed (HTTP {error.code})") from None
            raise RuntimeError(f"camera test hook {action} failed (HTTP {error.code})") from None
        except (OSError, TimeoutError) as error:
            raise RuntimeError(f"camera test hook {action} service unavailable ({type(error).__name__})") from None
        return
    container_id = _assert_compose_service_owned("virtual-camera-lab")
    shell = f'wget -qO- --header="Authorization: Bearer $CAMERA_CONTROL_TOKEN" --header="Content-Type: application/json" --post-data="{{\\"action\\":\\"{action}\\"}}" http://127.0.0.1:8096/lab/v1/cameras/{camera_id}/fault'
    result = subprocess.run(["docker", "exec", container_id, "sh", "-c", shell], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=20)
    if result.returncode:
        raise RuntimeError(f"camera test hook {action} failed (exit {result.returncode})")


def _request_platform_restart(timeout=90):
    """Ask the trusted host runner to restart only its already-verified service."""
    request_value = os.environ.get("SIM01_ACCEPTANCE_RESTART_REQUEST_FILE", "").strip()
    complete_value = os.environ.get("SIM01_ACCEPTANCE_RESTART_COMPLETE_FILE", "").strip()
    expected_dir = Path("/run/acceptance-evidence")
    request_path, complete_path = Path(request_value), Path(complete_value)
    if request_path != expected_dir / "platform-restart-request.json" or complete_path != expected_dir / "platform-restart-complete.json":
        raise AssertionError("isolated platform restart requires the private host-orchestrator evidence paths")
    try:
        evidence_dir_info = expected_dir.lstat()
    except OSError:
        raise AssertionError("private restart evidence directory is unavailable") from None
    if not stat.S_ISDIR(evidence_dir_info.st_mode) or stat.S_ISLNK(evidence_dir_info.st_mode) or stat.S_IMODE(evidence_dir_info.st_mode) & 0o077 or request_path.parent.resolve() != expected_dir.resolve():
        raise AssertionError("private restart evidence directory is unavailable")
    request_id = secrets.token_urlsafe(24)
    request = {"request_id": request_id, "project": _acceptance_project(), "service": "camera-platform"}
    try:
        descriptor = os.open(request_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    except FileExistsError:
        raise AssertionError("a platform restart request already exists; refusing to overwrite host evidence") from None
    with os.fdopen(descriptor, "w", encoding="utf-8") as stream:
        json.dump(request, stream, separators=(",", ":"))
        stream.flush()
        os.fsync(stream.fileno())
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            info = complete_path.lstat()
            if not stat.S_ISREG(info.st_mode) or stat.S_ISLNK(info.st_mode) or info.st_uid != os.getuid() or stat.S_IMODE(info.st_mode) & 0o077:
                raise AssertionError("host restart completion evidence must be a private regular file")
            completion = json.loads(complete_path.read_text(encoding="utf-8"))
        except FileNotFoundError:
            time.sleep(0.2)
            continue
        except (OSError, json.JSONDecodeError):
            raise AssertionError("host restart completion evidence is invalid") from None
        if completion.get("request_id") != request_id:
            time.sleep(0.2)
            continue
        if completion.get("status") != "PASS":
            raise RuntimeError("host orchestrator did not confirm the isolated platform restart")
        print("PLATFORM_RESTART_ORCHESTRATED " + json.dumps({"project": request["project"], "service": request["service"], "result": "PASS"}), flush=True)
        return
    raise TimeoutError("host orchestrator did not complete the isolated platform restart request")


def test_live_failure_isolation_and_recovery(origin):
    clients = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")
    _assert_unique_client_assignments(clients)
    users = _sim01_oidc_users(clients)
    claim_secrets = _sim01_claim_secrets(clients)
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    target_index = 1
    path_names = [f"vlab-cam-{index:03d}" for index in range(1, len(clients) + 1)]
    baseline_readers = {}
    interrupted_reader_ids = set()
    recovered_reader_ids = set()
    with sync_playwright() as p:
        browser = chromium(p)
        contexts, pages, panels, frames = [], [], [], []
        interrupted = False
        try:
            baseline_readers = {name: set(_reader_map(name)) for name in path_names}
            for client in clients:
                context = browser.new_context(viewport={"width": 1420, "height": 1100})
                contexts.append(context); _instrument_rtc(context); page = context.new_page(); pages.append(page)
                page._sim01_api_base = api_base
                _record_page_events(page)
                panel, _auth = _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
                panels.append(panel)
                _frame_panel, frame, _ = _start_client(page, origin, api_base, client)
                frames.append(frame)
            for page, frame in zip(pages, frames):
                _wait_video(page, frame)
            _criterion_status("Four independent browser contexts", "PASS")
            interrupted_path = path_names[target_index]
            interrupted_reader_ids = set(_reader_map(interrupted_path)) - baseline_readers[interrupted_path]
            if len(interrupted_reader_ids) != 1:
                raise AssertionError(f"cannot identify the affected test-owned reader before camera interruption on {interrupted_path}")
            try:
                _set_camera_fault(clients[target_index]["camera_id"], "interrupt")
                interrupted = True
                panels[target_index].locator("[data-status]").filter(has_text="Camera feed unavailable").wait_for(timeout=10000)
                _wait_owned_readers_gone(interrupted_path, interrupted_reader_ids, baseline_ids=baseline_readers[interrupted_path])
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: camera interruption could not be observed ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Camera interruption and recovery", "FAIL")
                raise
            _criterion_group("Unaffected viewers continue", [
                lambda index=index: _assert_advances(
                    pages[index], frames[index], _frame_snapshot(frames[index]),
                    label=f"unaffected viewer {index} during camera interruption",
                )
                for index in (0, 2, 3)
            ])
            try:
                _set_camera_fault(clients[target_index]["camera_id"], "recover")
                interrupted = False
                panels[target_index].locator("[data-reconnect]").click()
                iframe_deadline = time.monotonic() + 30
                while time.monotonic() < iframe_deadline and panels[target_index].locator("iframe[data-player]").count() == 0:
                    pages[target_index].wait_for_timeout(100)
                if panels[target_index].locator("iframe[data-player]").count() == 0:
                    runtime = pages[target_index].evaluate("""async ({apiBase, subscriber, camera}) => {
                      const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(camera)}/runtime`, {credentials: 'include'});
                      return {status: response.status, body: await response.json().catch(() => ({}))};
                    }""", {"apiBase": api_base, "subscriber": clients[target_index]["subscriber_id"], "camera": clients[target_index]["camera_id"]})
                    raise AssertionError(json.dumps({
                        "reconnect_status": panels[target_index].locator("[data-status]").inner_text(),
                        "runtime": runtime,
                        "api_errors": pages[target_index]._sim01_api_errors,
                        "api_requests": _api_request_diagnostics(pages[target_index]),
                        "media_sessions_created": len(pages[target_index]._sim01_sessions),
                    }))
                path_deadline = time.monotonic() + 20
                while time.monotonic() < path_deadline:
                    path = _media_path("vlab-cam-002")
                    if path and path.get("ready"):
                        break
                    pages[target_index].wait_for_timeout(250)
                if not path or not path.get("ready"):
                    raise AssertionError("recovered VirtualCamera publisher did not return to MediaMTX within 20 seconds")
                frames[target_index] = pages[target_index].frame_locator(".client iframe[data-player]").first
                recovered = _wait_video(pages[target_index], frames[target_index])
                assert recovered["width"] > 0 and recovered["height"] > 0
                recovered_reader_ids = set(_reader_map(interrupted_path)) - baseline_readers[interrupted_path]
                if len(recovered_reader_ids) != 1 or recovered_reader_ids & interrupted_reader_ids:
                    raise AssertionError(f"camera recovery did not create exactly one fresh test-owned reader on {interrupted_path}")
            except MediaMTXUnavailableError as error:
                raise unittest.SkipTest(f"BLOCKED: camera recovery could not be observed ({type(error).__name__})") from None
            except unittest.SkipTest:
                raise
            except Exception:
                _criterion_status("Camera interruption and recovery", "FAIL")
                raise
            _criterion_status("Camera interruption and recovery", "PASS")
            assert not any("stop_stream" in body for page in pages for body in page._sim01_commands)
            print("FAILURE_ISOLATION " + json.dumps({"interrupted_camera": clients[target_index]["camera_id"], "affected_client_error": panels[target_index].locator("[data-status]").inner_text(), "unaffected_clients": [clients[index]["subscriber_id"] for index in (0, 2, 3)], "recovered_video": recovered}), flush=True)
        finally:
            if interrupted:
                try:
                    _set_camera_fault(clients[target_index]["camera_id"], "recover")
                except Exception:
                    pass
            for panel in panels:
                stop_button = panel.locator("[data-stop]")
                player_frame = panel.locator("iframe[data-player]")
                if player_frame.count() and stop_button.is_enabled():
                    stop_button.click()
                    player_frame.wait_for(state="detached", timeout=10000)
            for context in contexts:
                context.close()
            browser.close()
            for name, baseline in baseline_readers.items():
                _wait_test_readers_gone(name, baseline)


def test_live_persistent_bff_session_after_platform_restart(origin):
    """Verify all four BFF sessions and protected playback survive platform replacement."""
    clients = _client_config("SIM01_CLIENTS_JSON", "clients-four-cameras.json")
    _assert_unique_client_assignments(clients)
    users = _sim01_oidc_users(clients)
    claim_secrets = _sim01_claim_secrets(clients)
    api_base = _sim01_api_base()
    _live_prerequisites(api_base)
    path_names = [f"vlab-cam-{index:03d}" for index in range(1, len(clients) + 1)]
    reader_baselines = {name: set(_reader_map(name)) for name in path_names}
    with sync_playwright() as p:
        browser = chromium(p)
        contexts, pages = [], []
        try:
            for client in clients:
                context = browser.new_context(viewport={"width": 1420, "height": 1100}, permissions=[])
                contexts.append(context)
                _instrument_rtc(context)
                page = context.new_page(); pages.append(page)
                _record_page_events(page)
                page._sim01_api_base = api_base
                _prepare_sim01_subscriber(page, context, origin, client, users[client["subscriber_id"]], claim_secrets[client["camera_id"]])
                session = page.evaluate("""async apiBase => {
                  const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
                  return {status: response.status, body: await response.json().catch(() => ({}))};
                }""", api_base)
                _criterion_check("Persistent BFF session after restart", session["status"] == 200 and session["body"].get("subject") == client["subscriber_id"], {"subscriber": client["subscriber_id"], "status": session["status"]})
                _start_client(page, origin, api_base, client)
            if _internal_browser():
                _request_platform_restart()
            else:
                container_id = _assert_compose_service_owned("camera-platform")
                restarted = subprocess.run(["docker", "restart", "--time", "20", container_id], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=45)
                if restarted.returncode:
                    raise RuntimeError("verified disposable camera-platform restart failed")
            deadline = time.monotonic() + 60
            ready = False
            while time.monotonic() < deadline:
                try:
                    with urlopen(api_base.rstrip("/") + "/readyz", timeout=2) as response:
                        ready = response.status == 200
                    if ready:
                        break
                except (HTTPError, OSError, TimeoutError):
                    page.wait_for_timeout(250)
            if not ready:
                _criterion_status("Persistent BFF session after restart", "FAIL")
                raise AssertionError("camera-platform did not recover after isolated restart")
            try:
                for index, (page, context, client) in enumerate(zip(pages, contexts, clients)):
                    page.reload(wait_until="load")
                    panel = page.locator(".client").nth(0)
                    panel.locator(".subscriber-auth-status").get_by_text(f"Signed in as {client['subscriber_id']}", exact=True).wait_for(timeout=20000)
                    denied_camera_id = next(item["camera_id"] for item in clients if item["subscriber_id"] != client["subscriber_id"])
                    after = page.evaluate("""async ({apiBase, subscriber, deniedCameraId}) => {
                  const session = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
                  const sessionBody = await session.json().catch(() => ({}));
                  const cameras = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras`, {credentials: 'include'});
                  const cameraBody = await cameras.json().catch(() => ({}));
                  const denied = await fetch(`${apiBase}/api/v1/cameras/${encodeURIComponent(deniedCameraId)}`, {credentials: 'include'});
                  return {sessionStatus: session.status, subject: sessionBody.subject, csrfPresent: Boolean(sessionBody.csrf_token), cameraStatus: cameras.status, cameras: (cameraBody.items || []).map(item => item.camera?.camera_id), crossTenantStatus: denied.status};
                    }""", {"apiBase": api_base, "subscriber": client["subscriber_id"], "deniedCameraId": denied_camera_id})
                    _criterion_check("Persistent BFF session after restart", after["sessionStatus"] == 200 and after["subject"] == client["subscriber_id"] and after["csrfPresent"] and after["cameraStatus"] == 200 and client["camera_id"] in after["cameras"], {"subscriber": client["subscriber_id"], **after})
                    _criterion_check("Cross-tenant denial", after["crossTenantStatus"] == 403, {"subscriber": client["subscriber_id"], "status": after["crossTenantStatus"]})
                    _start_client(page, origin, api_base, client)
                resumed = [_wait_video(page, page.frame_locator(".client iframe[data-player]").first) for page in pages]
                for index, (page, snapshot) in enumerate(zip(pages, resumed)):
                    whep_posts = [event for event in page._sim01_whep_events if event["method"] == "POST"]
                    _criterion_check("Protected playback after platform restart", bool(whep_posts) and whep_posts[-1]["status"] == 201 and snapshot["frames"] and snapshot["frames"] > 1, {"subscriber": clients[index]["subscriber_id"], "whep_status": whep_posts[-1]["status"] if whep_posts else None, "frames": snapshot["frames"]})
            except Exception:
                _criterion_status("Persistent BFF session after restart", "FAIL")
                raise
            _criterion_status("Persistent BFF session after restart", "PASS")
            print("PERSISTENT_BFF_SESSIONS " + json.dumps({"subscribers": [client["subscriber_id"] for client in clients], "platform_restarted": True, "sessions_restored": True, "protected_playback_resumed": True}), flush=True)
        finally:
            for page in pages:
                panel = page.locator(".client").nth(0)
                stop_button = panel.locator("[data-stop]")
                player_frame = panel.locator("iframe[data-player]")
                if player_frame.count() and stop_button.is_enabled():
                    stop_button.click()
                    player_frame.wait_for(state="detached", timeout=10000)
            for context in contexts:
                context.close()
            browser.close()
            for path_name, baseline in reader_baselines.items():
                _wait_test_readers_gone(path_name, baseline)


CAMEMU_CAMERA_FIXTURES = [
    {"subscriber_id": f"basnet{index}", "camera_id": f"TM-CAM-000{index + 4}",
     "path": f"tmcam-emu-000{index + 4}", "profile_id": f"camprof_camemu_000{index + 4}",
     "camera_token": f"camemu-fixture-token-000{index + 4}"}
    for index in range(1, 5)
]
CAMEMU_API_BASE = "http://localhost:18082"
CAMEMU_UI_ORIGIN = "http://localhost:28081"
CAMEMU_MEDIAMTX_API = "http://localhost:29997"
CAMEMU_SIGNALING_BASE = "http://localhost:28095"


def _camemu_compose():
    repo = ROOT.parents[1]
    return [
        "docker", "compose", "-p", "camemu",
        "--env-file", str(ROOT / "fixtures/authentik/.env"),
        "-f", str(repo / "isp_management_abstraction/docker-compose.camera.yml"),
        "-f", str(ROOT / "fixtures/compose.sim01.yml"),
        "-f", str(ROOT / "fixtures/compose.cam-emu.yml"),
    ]


def _env_file_values(path):
    values = {}
    if not path.is_file():
        return values
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        values[key.strip()] = value.strip().strip("\"'")
    return values


def _camemu_oidc_users():
    """Read isolated test logins without ever including credentials in output."""
    raw = os.environ.get("CAMEMU_OIDC_USERS_JSON", "")
    if not raw:
        raw = _env_file_values(ROOT / "fixtures/authentik/.env").get("CAMEMU_OIDC_USERS_JSON", "")
    if not raw:
        raise unittest.SkipTest("BLOCKED: provide CAMEMU_OIDC_USERS_JSON with four isolated OIDC test logins")
    try:
        users = json.loads(raw)
    except json.JSONDecodeError:
        raise AssertionError("CAMEMU_OIDC_USERS_JSON must be valid JSON (credential values are intentionally omitted from diagnostics)")
    if not isinstance(users, dict) or any(
        not isinstance(users.get(f"basnet{index}"), dict)
        or not users[f"basnet{index}"].get("username")
        or not users[f"basnet{index}"].get("password")
        for index in range(1, 5)
    ):
        raise AssertionError("CAMEMU_OIDC_USERS_JSON must map basnet1..basnet4 to username/password objects")
    return users


def _port_is_free(port):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        # Reuse permits a listener to bind when only stale TCP connections
        # remain in TIME_WAIT; active listeners still reject the bind.
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            sock.bind(("127.0.0.1", port))
            return True
        except OSError:
            return False


def _docker_port_reserved(port):
    """Catch Docker host bindings that a normal socket bind check may miss."""
    result = subprocess.run(
        ["docker", "ps", "-a", "--format", "{{.Ports}}"],
        capture_output=True, text=True, timeout=15,
    )
    if result.returncode:
        raise AssertionError("BLOCKED: unable to inspect Docker port reservations")
    return any(f":{port}->" in line or f"::{port}->" in line for line in result.stdout.splitlines())


def _assert_camemu_camera_path_alignment(media_mappings, relay_paths):
    api_paths = {item["camera_id"]: item["path"] for item in media_mappings}
    if api_paths != relay_paths:
        raise AssertionError("CAM-EMU camera-to-MediaMTX paths differ between the subscriber API and IF-015C relay")


def _camemu_assert_compose_path_alignment():
    result = subprocess.run(
        _camemu_compose() + ["config", "--format", "json"],
        cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30,
    )
    if result.returncode:
        raise AssertionError("BLOCKED: CAM-EMU Compose configuration could not be rendered")
    config = json.loads(result.stdout)
    api_environment = config["services"]["camera-platform"]["environment"]
    relay_environment = config["services"]["camera-webrtc-server"]["environment"]
    media_mappings = json.loads(api_environment["MEDIA_SESSION_MAPPINGS_JSON"])
    relay_paths = {}
    for entry in relay_environment["CAMERA_MEDIA_PATHS"].split(","):
        camera_id, path = entry.strip().split("=", 1)
        relay_paths[camera_id] = path
    _assert_camemu_camera_path_alignment(media_mappings, relay_paths)
    # Prove the check catches a transposition before any service starts.
    transposed = dict(relay_paths)
    first, second = list(transposed)[:2]
    transposed[first], transposed[second] = transposed[second], transposed[first]
    try:
        _assert_camemu_camera_path_alignment(media_mappings, transposed)
    except AssertionError:
        return
    raise AssertionError("CAM-EMU path-alignment check accepted a transposed relay mapping")


def _camemu_project_up():
    """Start only the isolated IF-015C project, never the shared sim01 project."""
    if os.environ.get("CAMEMU_AUTOSTART") != "1":
        raise unittest.SkipTest("BLOCKED: set CAMEMU_AUTOSTART=1 to start the isolated camemu Compose project")
    if not (ROOT / "fixtures/authentik/.env").is_file():
        raise unittest.SkipTest("BLOCKED: isolated Authentik fixture env file is missing")
    if not _port_is_free(18082) or _docker_port_reserved(18082):
        raise AssertionError("BLOCKED: localhost:18082 is occupied; the registered strict OIDC callback requires this port. The test will not stop or reconfigure the owner.")
    services = [
        "camera-platform", "camera-webrtc-server", "mediamtx",
        "camemu-camera-0005", "camemu-camera-0006", "camemu-camera-0007", "camemu-camera-0008",
    ]
    result = subprocess.run(
        _camemu_compose() + ["up", "-d", "--build", "--wait", *services],
        cwd=ROOT.parents[1], capture_output=True, text=True, timeout=600,
    )
    if result.returncode:
        # Avoid echoing Compose's expanded environment or auth configuration.
        subprocess.run(_camemu_compose() + ["down", "--remove-orphans"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=90)
        raise AssertionError(f"BLOCKED: isolated camemu Compose startup failed (exit {result.returncode}); inspect local Compose logs without sharing secrets")
    return True


def _camemu_container_id(service):
    result = subprocess.run(_camemu_compose() + ["ps", "-q", service], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=20)
    container_id = result.stdout.strip()
    if result.returncode or not container_id:
        raise AssertionError(f"CAM-EMU service container is unavailable: {service}")
    return container_id


def _camemu_camera_network(service):
    container_id = _camemu_container_id(service)
    result = subprocess.run(["docker", "inspect", container_id], capture_output=True, text=True, timeout=15)
    if result.returncode:
        raise AssertionError(f"CAM-EMU camera container inspection failed: {service}")
    networks = json.loads(result.stdout)[0].get("NetworkSettings", {}).get("Networks", {})
    names = list(networks)
    if len(names) != 1:
        raise AssertionError(f"expected one isolated CAM-EMU network for {service}, found {len(names)}")
    return container_id, names[0]


def _camemu_interrupt_camera_network(service, disconnect):
    container_id, network = _camemu_camera_network(service)
    action = "disconnect" if disconnect else "connect"
    result = subprocess.run(["docker", "network", action, network, container_id], capture_output=True, text=True, timeout=20)
    if result.returncode:
        raise AssertionError(f"CAM-EMU camera network {action} failed for {service}")


def _camemu_live_prerequisites():
    users = _camemu_oidc_users()
    _camemu_assert_compose_path_alignment()
    owned_project = _camemu_project_up() if os.environ.get("CAMEMU_AUTOSTART") == "1" else False
    try:
        with urlopen(f"{CAMEMU_API_BASE}/healthz", timeout=4):
            pass
        with urlopen(f"{CAMEMU_MEDIAMTX_API}/v3/paths/list", timeout=4):
            pass
    except Exception as exc:
        if owned_project:
            subprocess.run(_camemu_compose() + ["down", "--remove-orphans"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=60)
        raise unittest.SkipTest(f"BLOCKED: isolated camemu services are unavailable ({type(exc).__name__})")
    return users, owned_project


def _camemu_path(name):
    with urlopen(f"{CAMEMU_MEDIAMTX_API}/v3/paths/list", timeout=5) as response:
        result = json.load(response)
    return next((item for item in result.get("items", []) if item.get("name") == name), None)


def _subscriber_runtime(page, subscriber_id, camera_id):
    return page.evaluate("""async ({apiBase, subscriber, camera}) => {
      const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(camera)}/runtime`, {credentials: 'include'});
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", {"apiBase": CAMEMU_API_BASE, "subscriber": subscriber_id, "camera": camera_id})


def _camemu_reader_ids(path_name):
    path = _camemu_path(path_name)
    return {reader.get("id", json.dumps(reader, sort_keys=True)) for reader in (path or {}).get("readers", [])}


def _wait_camemu_reader(path_name, initial_ids, *, should_exist, timeout=20):
    deadline = time.monotonic() + timeout
    last = set()
    while time.monotonic() < deadline:
        last = _camemu_reader_ids(path_name)
        changed = last - initial_ids if should_exist else last & initial_ids
        if should_exist and len(changed) == 1:
            return changed.pop()
        if should_exist and len(changed) > 1:
            raise AssertionError(f"cannot attribute test-owned MediaMTX reader on {path_name}; newly observed IDs={sorted(changed)}")
        if not should_exist and not changed:
            return None
        time.sleep(0.2)
    raise AssertionError(f"MediaMTX reader state did not reach expected {'present' if should_exist else 'closed'} state for {path_name}; initial={sorted(initial_ids)}, current={sorted(last)}")


def _wait_camemu_test_readers_gone(path_name, baseline_ids, timeout=15):
    deadline = time.monotonic() + timeout
    last = set()
    while time.monotonic() < deadline:
        last = _camemu_reader_ids(path_name)
        if not (last - baseline_ids):
            return
        time.sleep(0.2)
    raise AssertionError(f"CAM-EMU test-created MediaMTX readers remained on {path_name}: {sorted(last - baseline_ids)}")


def _sign_in_oidc(page, context, subscriber_id, user):
    page.goto(CAMEMU_UI_ORIGIN, wait_until="load")
    panel = page.locator(".client").nth(0)
    panel.locator("[data-subscriber]").fill(subscriber_id)
    panel.locator("[data-subscriber]").press("Tab")
    callback_responses = []
    page.on("response", lambda response: callback_responses.append(response.status) if "/auth/callback" in response.url else None)
    page.evaluate("""() => {
      sessionStorage.removeItem('camemu-auth-flow');
      const originalFetch = window.fetch.bind(window);
      window.fetch = async (...args) => {
        const response = await originalFetch(...args);
        const target = typeof args[0] === 'string' ? args[0] : args[0].url;
        if (target.includes('/api/v1/auth/sessions')) {
          try { sessionStorage.setItem('camemu-auth-flow', JSON.stringify(await response.clone().json())); } catch (_) {}
        }
        return response;
      };
    }""")
    with page.expect_response("**/api/v1/auth/sessions"):
        panel.locator(".subscriber-auth-button").click()
    page.wait_for_url("http://authentik.localhost:9000/**", timeout=30000)
    if "prompt=" in page.url:
        raise AssertionError("camera API authorization URL unexpectedly supplied a prompt")
    page.wait_for_load_state("domcontentloaded", timeout=30000)
    if "localhost:18082/auth/callback" not in page.url:
        username_selector = 'input[name="uidField"], input[name="username"], input[autocomplete="username"]'
        password_selector = 'input[name="password"], input[autocomplete="current-password"]'
        page.locator(username_selector).first.fill(user["username"], timeout=30000)
        page.locator(password_selector).first.fill(user["password"], timeout=30000)
        page.locator('button[type="submit"]').first.click()
    page.wait_for_url(f"{CAMEMU_UI_ORIGIN}/**", timeout=30000)
    assert 303 in callback_responses, f"OIDC callback redirect was not observed for {subscriber_id}"
    flow = page.evaluate("JSON.parse(sessionStorage.getItem('camemu-auth-flow') || 'null')")
    if not flow or not flow.get("authorization_url"):
        raise AssertionError("camera API sign-in flow was not captured across the OIDC redirect")
    page.evaluate("window.dispatchEvent(new Event('focus'))")
    panel.locator(".subscriber-auth-status").get_by_text(f"Signed in as {subscriber_id}", exact=True).wait_for(timeout=20000)
    auth = page.evaluate("""async apiBase => {
      const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", CAMEMU_API_BASE)
    if auth["status"] != 200 or auth["body"].get("subject") != subscriber_id:
        raise AssertionError(f"OIDC session subject mismatch for {subscriber_id}; HTTP {auth['status']}")
    return panel, auth["body"]


def _subscriber_command(page, subscriber_id, camera_id, csrf_token, command):
    return page.evaluate("""async ({apiBase, subscriber, camera, csrf, command}) => {
      const response = await fetch(`${apiBase}/api/v1/demo-subscribers/${encodeURIComponent(subscriber)}/cameras/${encodeURIComponent(camera)}/commands`, {
        method: 'POST', credentials: 'include',
        headers: {'Content-Type': 'application/json', 'X-CSRF-Token': csrf},
        body: JSON.stringify({command}),
      });
      return {status: response.status, body: await response.json().catch(() => ({}))};
    }""", {"apiBase": CAMEMU_API_BASE, "subscriber": subscriber_id, "camera": camera_id, "csrf": csrf_token, "command": command})


def _camera_session_admission_status(camera_id, token):
    request = Request(
        f"{CAMEMU_SIGNALING_BASE}/v1/camera/session?camera_id={camera_id}",
        headers={"Authorization": f"Bearer {token}"},
    )
    try:
        with urlopen(request, timeout=4) as response:
            return response.status
    except HTTPError as exc:
        return exc.code


def _assert_correlated_command(result, camera_id, command):
    body = result.get("body", {})
    assert result.get("status") == 200, {"command": command, "status": result.get("status"), "error": body.get("error", {}).get("code")}
    assert body.get("type") == "command_response", {"command": command, "response_type": body.get("type")}
    assert body.get("camera_id") == camera_id and body.get("command") == command, {"command": command, "camera_id": camera_id, "response": body}
    assert body.get("request_id"), {"command": command, "response": "correlation ID missing"}
    assert body.get("success") is True, {"command": command, "error_code": body.get("error", {}).get("code")}
    return body


def test_live_camemu_four_if015c_cameras_and_oidc_subscribers(_unused_origin):
    """G1-G6 integration path: real IF-015C agents, OIDC, API, relay and SIM-01."""
    if not _port_is_free(28081):
        raise AssertionError("BLOCKED: localhost:28081 is occupied; CAM-EMU SIM-01 requires its configured same-site origin")
    users, owned_project = _camemu_live_prerequisites()
    try:
        static_server = ThreadingHTTPServer(("localhost", 28081), QuietHandler)
    except OSError as exc:
        if owned_project:
            subprocess.run(_camemu_compose() + ["down", "--remove-orphans"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=90)
        raise AssertionError(f"BLOCKED: could not bind CAM-EMU SIM-01 origin localhost:28081 ({type(exc).__name__})")
    static_thread = threading.Thread(target=static_server.serve_forever, daemon=True)
    static_thread.start()
    contexts, pages, panels, frames, oidc_sessions = [], [], [], [], []
    baseline_readers = {}
    owned_readers = {}
    try:
        baseline_readers = {camera["path"]: _camemu_reader_ids(camera["path"]) for camera in CAMEMU_CAMERA_FIXTURES}
        with sync_playwright() as p:
            browser = chromium(p)
            try:
                for camera in CAMEMU_CAMERA_FIXTURES:
                    context = browser.new_context(viewport={"width": 1420, "height": 1100})
                    contexts.append(context)
                    _instrument_rtc(context)
                    page = context.new_page()
                    pages.append(page)
                    page._sim01_api_base = CAMEMU_API_BASE
                    _record_page_events(page)
                    panel, auth = _sign_in_oidc(page, context, camera["subscriber_id"], users[camera["subscriber_id"]])
                    oidc_sessions.append(auth)
                    assert camera["camera_id"] in auth.get("camera_ids", []), f"OIDC principal lacks assigned fixture camera {camera['camera_id']}"
                    ready_deadline = time.monotonic() + 25
                    runtime = _subscriber_runtime(page, camera["subscriber_id"], camera["camera_id"])
                    while time.monotonic() < ready_deadline and (runtime.get("status") != 200 or runtime.get("body", {}).get("state") != "online"):
                        page.wait_for_timeout(200)
                        runtime = _subscriber_runtime(page, camera["subscriber_id"], camera["camera_id"])
                    assert runtime.get("status") == 200 and runtime.get("body", {}).get("state") == "online", {"camera": camera["camera_id"], "signaling_session_readiness": runtime}
                    wrong_token_status = _camera_session_admission_status(camera["camera_id"], "invalid-camemu-fixture-token")
                    duplicate_status = _camera_session_admission_status(camera["camera_id"], camera["camera_token"])
                    wrong_mapping_status = _camera_session_admission_status("TM-CAM-EMU-UNKNOWN", camera["camera_token"])
                    assert wrong_token_status == 401, {"camera": camera["camera_id"], "wrong_camera_token_status": wrong_token_status}
                    assert duplicate_status == 409, {"camera": camera["camera_id"], "duplicate_session_status": duplicate_status}
                    if camera["camera_id"] == CAMEMU_CAMERA_FIXTURES[0]["camera_id"]:
                        assert wrong_mapping_status == 401, {"camera": "TM-CAM-EMU-UNKNOWN", "wrong_camera_mapping_status": wrong_mapping_status}
                    assert not (_camemu_path(camera["path"]) or {}).get("ready"), f"rejected signaling request published {camera['path']}"
                    unsupported = _subscriber_command(page, camera["subscriber_id"], camera["camera_id"], auth["csrf_token"], "not_a_camera_command")
                    assert unsupported.get("status") == 400 and unsupported.get("body", {}).get("error", {}).get("code") == "UNSUPPORTED", {"camera": camera["camera_id"], "unsupported_response": unsupported}
                    assert not (_camemu_path(camera["path"]) or {}).get("ready"), f"unsupported command unexpectedly published {camera['path']}"
                    for command in ("get_status", "get_capabilities", "ping"):
                        response = _assert_correlated_command(_subscriber_command(page, camera["subscriber_id"], camera["camera_id"], auth["csrf_token"], command), camera["camera_id"], command)
                        if command == "get_status":
                            assert response.get("payload", {}).get("state") == "online", {"camera": camera["camera_id"], "status_response": response}
                    start_response = _assert_correlated_command(_subscriber_command(page, camera["subscriber_id"], camera["camera_id"], auth["csrf_token"], "start_stream"), camera["camera_id"], "start_stream")
                    assert start_response.get("payload", {}).get("streaming") is True, {"camera": camera["camera_id"], "start_response": start_response}
                    deadline = time.monotonic() + 20
                    while time.monotonic() < deadline and not (_camemu_path(camera["path"]) or {}).get("ready"):
                        page.wait_for_timeout(200)
                    assert (_camemu_path(camera["path"]) or {}).get("ready"), f"command-driven publisher did not make {camera['path']} ready"
                    stop_response = _assert_correlated_command(_subscriber_command(page, camera["subscriber_id"], camera["camera_id"], auth["csrf_token"], "stop_stream"), camera["camera_id"], "stop_stream")
                    assert stop_response.get("payload", {}).get("streaming") is False, {"camera": camera["camera_id"], "stop_response": stop_response}
                    stopped_deadline = time.monotonic() + 20
                    while time.monotonic() < stopped_deadline and (_camemu_path(camera["path"]) or {}).get("ready"):
                        page.wait_for_timeout(200)
                    assert not (_camemu_path(camera["path"]) or {}).get("ready"), f"stop_stream response preceded active WHIP publisher cleanup for {camera['path']}"
                    panel.locator("[data-camera]").wait_for(state="visible", timeout=20000)
                    panel.locator(f'[data-camera] option[value="{camera["camera_id"]}"]').wait_for(state="attached", timeout=20000)
                    panel.locator("[data-camera]").select_option(camera["camera_id"])
                    panel.locator("[data-play]").click()
                    iframe = panel.locator("iframe[data-player]")
                    iframe.wait_for(timeout=30000)
                    frames.append(page.frame_locator(".client iframe[data-player]").first)
                    panels.append(panel)
                    player_src = iframe.get_attribute("src") or ""
                    assert camera["path"] in player_src, {"expected_path": camera["path"], "player_src_path_match": camera["path"] in player_src}
                    owned_readers[camera["path"]] = _wait_camemu_reader(camera["path"], baseline_readers[camera["path"]], should_exist=True)

                snapshots = [_wait_video(page, frame) for page, frame in zip(pages, frames)]
                for index, (camera, snapshot) in enumerate(zip(CAMEMU_CAMERA_FIXTURES, snapshots)):
                    assert snapshot["width"] >= 160 and snapshot["height"] >= 120, {"camera": camera["camera_id"], "video": snapshot}
                    assert any(peer.get("connectionState") == "connected" for peer in snapshot["rtc"]), {"camera": camera["camera_id"], "rtc": snapshot["rtc"]}
                    media_path = _camemu_path(camera["path"])
                    assert media_path and media_path.get("ready"), {"camera": camera["camera_id"], "media_path": camera["path"], "path_state": media_path}
                    runtime = _subscriber_runtime(pages[index], camera["subscriber_id"], camera["camera_id"])
                    runtime_body = runtime.get("body", {})
                    assert runtime.get("status") == 200 and runtime_body.get("state") == "online", {"camera": camera["camera_id"], "runtime_status": runtime.get("status"), "runtime_state": runtime_body.get("state")}
                    assert runtime_body.get("streaming") is True and runtime_body.get("video_packets_received", 0) > 0, {"camera": camera["camera_id"], "streaming": runtime_body.get("streaming"), "if015c_video_packets_received": runtime_body.get("video_packets_received")}
                    video_codecs = [entry.get("codec") for peer in snapshot["rtc"] for entry in peer["inbound"] if entry.get("kind") == "video" and entry.get("codec")]
                    selected_pairs = [pair for peer in snapshot["rtc"] for pair in peer.get("selectedCandidatePairs", [])]
                    assert video_codecs, {"camera": camera["camera_id"], "subscriber_video_codec": "not exposed by browser stats"}
                    assert selected_pairs, {"camera": camera["camera_id"], "selected_ice_candidate_pair": "not exposed by browser stats"}
                    print("CAMEMU_MEDIA_PATH " + json.dumps({"camera_id": camera["camera_id"], "if015c_video_packets_received": runtime_body.get("video_packets_received"), "active_if016_whip_path_ready": media_path.get("ready") is True, "relay_source_type": (media_path.get("source") or {}).get("type"), "subscriber_video_codecs": sorted(set(video_codecs)), "selected_ice_candidate_pairs": selected_pairs}), flush=True)
                before = [_frame_snapshot(frame) for frame in frames]
                for index, (page, frame, snapshot) in enumerate(zip(pages, frames, before)):
                    _assert_advances(page, frame, snapshot, label=f"CAM-EMU viewer {index + 1}")

                # Cut camera 3 off the isolated Compose network while the
                # process remains alive, then reattach it and recover playback.
                network_camera = CAMEMU_CAMERA_FIXTURES[2]
                _camemu_interrupt_camera_network("camemu-camera-0007", disconnect=True)
                try:
                    offline_deadline = time.monotonic() + 30
                    network_runtime = {}
                    while time.monotonic() < offline_deadline:
                        network_runtime = _subscriber_runtime(pages[2], network_camera["subscriber_id"], network_camera["camera_id"])
                        if network_runtime.get("status") == 200 and network_runtime.get("body", {}).get("state") == "offline":
                            break
                        pages[2].wait_for_timeout(250)
                    assert network_runtime.get("status") == 200 and network_runtime.get("body", {}).get("state") == "offline", {"network_interrupted_camera": network_camera["camera_id"], "runtime": network_runtime}
                    path_deadline = time.monotonic() + 20
                    while time.monotonic() < path_deadline and (_camemu_path(network_camera["path"]) or {}).get("ready"):
                        pages[2].wait_for_timeout(200)
                    assert not (_camemu_path(network_camera["path"]) or {}).get("ready"), "camera network interruption left its WHIP publisher active"
                    for index in (0, 1, 3):
                        _assert_advances(pages[index], frames[index], _frame_snapshot(frames[index]), label=f"viewer {index + 1} during camera network interruption")
                finally:
                    _camemu_interrupt_camera_network("camemu-camera-0007", disconnect=False)
                online_deadline = time.monotonic() + 35
                network_runtime = {}
                while time.monotonic() < online_deadline:
                    network_runtime = _subscriber_runtime(pages[2], network_camera["subscriber_id"], network_camera["camera_id"])
                    if network_runtime.get("status") == 200 and network_runtime.get("body", {}).get("state") == "online":
                        break
                    pages[2].wait_for_timeout(250)
                assert network_runtime.get("status") == 200 and network_runtime.get("body", {}).get("state") == "online", {"reattached_camera": network_camera["camera_id"], "runtime": network_runtime}
                panels[2].locator("[data-reconnect]").click()
                frames[2] = pages[2].frame_locator(".client iframe[data-player]").first
                network_recovered = _wait_video(pages[2], frames[2])
                assert network_recovered["width"] > 0 and network_recovered["height"] > 0, network_recovered
                owned_readers[network_camera["path"]] = _wait_camemu_reader(network_camera["path"], baseline_readers[network_camera["path"]], should_exist=True)

                # Stop the deployed MediaMTX service to fail every live WHIP
                # publication, verify it is unavailable, then restore it and
                # observe all four relay paths recover without a mocked path.
                compose = _camemu_compose()
                stopped_media = subprocess.run(compose + ["stop", "mediamtx"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30)
                assert stopped_media.returncode == 0, "isolated MediaMTX service could not be stopped for WHIP failure injection"
                media_down_deadline = time.monotonic() + 15
                media_api_down = False
                while time.monotonic() < media_down_deadline:
                    try:
                        with urlopen(f"{CAMEMU_MEDIAMTX_API}/v3/paths/list", timeout=1):
                            pass
                    except Exception:
                        media_api_down = True
                        break
                    time.sleep(0.2)
                assert media_api_down, "MediaMTX API remained reachable after the deployed service was stopped"
                restored_media = subprocess.run(compose + ["up", "-d", "--wait", "mediamtx"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=90)
                assert restored_media.returncode == 0, "isolated MediaMTX service did not recover after WHIP failure injection"
                media_ready_deadline = time.monotonic() + 60
                recovered_paths = set()
                while time.monotonic() < media_ready_deadline:
                    recovered_paths = {camera["path"] for camera in CAMEMU_CAMERA_FIXTURES if (_camemu_path(camera["path"]) or {}).get("ready")}
                    if len(recovered_paths) == len(CAMEMU_CAMERA_FIXTURES):
                        break
                    time.sleep(0.25)
                assert len(recovered_paths) == len(CAMEMU_CAMERA_FIXTURES), {"whip_recovered_paths": sorted(recovered_paths), "expected_paths": [camera["path"] for camera in CAMEMU_CAMERA_FIXTURES]}
                for index, (camera, panel, page) in enumerate(zip(CAMEMU_CAMERA_FIXTURES, panels, pages)):
                    panel.locator("[data-reconnect]").click()
                    frames[index] = page.frame_locator(".client iframe[data-player]").first
                    recovered_frame = _wait_video(page, frames[index])
                    assert recovered_frame["width"] > 0 and recovered_frame["height"] > 0, {"camera": camera["camera_id"], "decoded_video_after_whip_recovery": recovered_frame}
                    owned_readers[camera["path"]] = _wait_camemu_reader(camera["path"], baseline_readers[camera["path"]], should_exist=True)

                # Negative subscriber checks use the actual OIDC browser session.
                unauthorized = pages[0].evaluate("""async apiBase => {
                  const response = await fetch(`${apiBase}/api/v1/demo-subscribers/basnet1/cameras/TM-CAM-0006/runtime`, {credentials: 'include'});
                  return response.status;
                }""", CAMEMU_API_BASE)
                assert unauthorized == 403, f"cross-camera subscriber request returned HTTP {unauthorized}, expected 403"
                unauth_context = browser.new_context()
                contexts.append(unauth_context)
                unauth_page = unauth_context.new_page()
                unauth_page.goto(CAMEMU_UI_ORIGIN, wait_until="load")
                anonymous_status = unauth_page.evaluate("""async apiBase => {
                  const response = await fetch(`${apiBase}/api/v1/auth/session`, {credentials: 'include'});
                  return response.status;
                }""", CAMEMU_API_BASE)
                assert anonymous_status == 401, f"anonymous auth-session request returned HTTP {anonymous_status}, expected 401"

                # Terminate camera 2 only; the remaining camera viewers must progress.
                compose = _camemu_compose()
                stopped = subprocess.run(compose + ["stop", "camemu-camera-0006"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30)
                assert stopped.returncode == 0, "isolated camera 2 process could not be stopped"
                runtime_deadline = time.monotonic() + 30
                runtime_state = None
                while time.monotonic() < runtime_deadline:
                    try:
                        runtime_response = _subscriber_runtime(pages[1], "basnet2", "TM-CAM-0006")
                        runtime_state = runtime_response.get("body")
                        if runtime_response.get("status") == 200 and runtime_state.get("state") == "offline":
                            break
                    except Exception:
                        pass
                    pages[1].wait_for_timeout(500)
                assert runtime_state and runtime_state.get("state") == "offline", f"camera 2 failure was not observed via subscriber runtime: {runtime_state}"
                for index in (0, 2, 3):
                    _assert_advances(pages[index], frames[index], _frame_snapshot(frames[index]), label=f"unaffected CAM-EMU viewer {index + 1}")

                resumed = subprocess.run(compose + ["up", "-d", "camemu-camera-0006"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=60)
                assert resumed.returncode == 0, "isolated camera 2 process could not be restarted"
                online_deadline = time.monotonic() + 30
                runtime_result = {}
                while time.monotonic() < online_deadline:
                    runtime_result = _subscriber_runtime(pages[1], "basnet2", "TM-CAM-0006")
                    if runtime_result.get("status") == 200 and runtime_result.get("body", {}).get("state") == "online":
                        break
                    pages[1].wait_for_timeout(250)
                assert runtime_result.get("status") == 200 and runtime_result.get("body", {}).get("state") == "online", f"restarted camera did not reconnect: {runtime_result}"
                reconnect_baseline = _camemu_reader_ids(CAMEMU_CAMERA_FIXTURES[1]["path"])
                panels[1].locator("[data-reconnect]").click()
                frames[1] = pages[1].frame_locator(".client iframe[data-player]").first
                recovered = _wait_video(pages[1], frames[1])
                owned_readers[CAMEMU_CAMERA_FIXTURES[1]["path"]] = _wait_camemu_reader(CAMEMU_CAMERA_FIXTURES[1]["path"], reconnect_baseline, should_exist=True)
                assert recovered["width"] > 0 and recovered["height"] > 0, recovered

                for camera, panel in zip(CAMEMU_CAMERA_FIXTURES, panels):
                    panel.locator("[data-stop]").click()
                    assert panel.locator("iframe[data-player]").count() == 0
                    owned_id = owned_readers.get(camera["path"])
                    if owned_id:
                        _wait_owned_readers_gone(camera["path"], {owned_id}, baseline_ids=baseline_readers[camera["path"]])
                    _wait_test_readers_gone(camera["path"], baseline_readers[camera["path"]])
                # SIGTERM one independent camera process after viewer cleanup.
                # The platform path is statically configured and may remain,
                # but its active publisher must disappear; other paths survive.
                terminated = subprocess.run(compose + ["stop", "camemu-camera-0005"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30)
                assert terminated.returncode == 0, "isolated camera process termination failed"
                cleanup_deadline = time.monotonic() + 30
                terminated_runtime = None
                while time.monotonic() < cleanup_deadline:
                    runtime_result = _subscriber_runtime(pages[0], "basnet1", "TM-CAM-0005")
                    terminated_runtime = runtime_result.get("body", {})
                    path_state = _camemu_path("tmcam-emu-0005")
                    if runtime_result.get("status") == 200 and terminated_runtime.get("state") == "offline" and not (path_state or {}).get("ready"):
                        break
                    pages[0].wait_for_timeout(250)
                assert terminated_runtime and terminated_runtime.get("state") == "offline", {"terminated_camera_runtime": terminated_runtime}
                assert not (_camemu_path("tmcam-emu-0005") or {}).get("ready"), "WHIP relay publisher remained active after camera process termination"
                for camera in CAMEMU_CAMERA_FIXTURES[1:]:
                    assert (_camemu_path(camera["path"]) or {}).get("ready"), f"camera termination affected independent WHIP path {camera['path']}"
                # Close the remaining relay publishers with the existing
                # stop_stream command, then terminate each independent agent.
                for index, camera in enumerate(CAMEMU_CAMERA_FIXTURES[1:], start=1):
                    stop_response = _assert_correlated_command(_subscriber_command(pages[index], camera["subscriber_id"], camera["camera_id"], oidc_sessions[index]["csrf_token"], "stop_stream"), camera["camera_id"], "stop_stream")
                    assert stop_response.get("payload", {}).get("streaming") is False, {"camera": camera["camera_id"], "stop_response": stop_response}
                    publish_deadline = time.monotonic() + 20
                    while time.monotonic() < publish_deadline and (_camemu_path(camera["path"]) or {}).get("ready"):
                        pages[index].wait_for_timeout(200)
                    assert not (_camemu_path(camera["path"]) or {}).get("ready"), f"stop_stream left active relay publisher {camera['path']}"
                    stopped = subprocess.run(compose + ["stop", f"camemu-camera-000{index + 5}"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30)
                    assert stopped.returncode == 0, f"camera process cleanup failed for {camera['camera_id']}"
                    runtime_deadline = time.monotonic() + 30
                    runtime_response = {}
                    while time.monotonic() < runtime_deadline:
                        runtime_response = _subscriber_runtime(pages[index], camera["subscriber_id"], camera["camera_id"])
                        if runtime_response.get("status") == 200 and runtime_response.get("body", {}).get("state") == "offline":
                            break
                        pages[index].wait_for_timeout(250)
                    assert runtime_response.get("status") == 200 and runtime_response.get("body", {}).get("state") == "offline", {"camera": camera["camera_id"], "runtime": runtime_response}
                assert all(not (_camemu_path(camera["path"]) or {}).get("ready") for camera in CAMEMU_CAMERA_FIXTURES), "active relay path remained after camera-process shutdown"
                print("CAMEMU_LIVE_ACCEPTANCE " + json.dumps({
                    "protocol": "IF-015C", "cameras": [
                        {"camera_id": camera["camera_id"], "subscriber_id": camera["subscriber_id"], "path": camera["path"], "decoded_frames": snapshot["frames"], "width": snapshot["width"], "height": snapshot["height"]}
                        for camera, snapshot in zip(CAMEMU_CAMERA_FIXTURES, snapshots)
                    ], "oidc_subjects_verified": [camera["subscriber_id"] for camera in CAMEMU_CAMERA_FIXTURES],
                    "unauthorized_assignment_status": unauthorized, "anonymous_session_status": anonymous_status,
                    "single_camera_failure_isolated": True, "recovered_camera": CAMEMU_CAMERA_FIXTURES[1]["camera_id"],
                    "camera_network_interruption_recovered": True, "mediamtx_whip_publication_failure_recovered": True,
                    "media_paths": [camera["path"] for camera in CAMEMU_CAMERA_FIXTURES],
                    "if015c_packets_received": [(_subscriber_runtime(page, camera["subscriber_id"], camera["camera_id"]).get("body") or {}).get("video_packets_received", 0) for page, camera in zip(pages, CAMEMU_CAMERA_FIXTURES)],
                    "active_relay_paths_before_cleanup": [camera["path"] for camera in CAMEMU_CAMERA_FIXTURES[1:]],
                    "terminated_agent_runtime_states": ["offline"] + ["offline" for _ in CAMEMU_CAMERA_FIXTURES[1:]],
                    "production_media_authorization_or_revocation_proven": False,
                }), flush=True)
            finally:
                for context in contexts:
                    context.close()
                browser.close()
                if not owned_project:
                    for camera in CAMEMU_CAMERA_FIXTURES:
                        _wait_camemu_test_readers_gone(camera["path"], baseline_readers[camera["path"]])
    finally:
        static_server.shutdown()
        static_thread.join(timeout=3)
        if owned_project:
            down = subprocess.run(_camemu_compose() + ["down", "--remove-orphans"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=90)
            remaining = subprocess.run(_camemu_compose() + ["ps", "-q"], cwd=ROOT.parents[1], capture_output=True, text=True, timeout=30)
            if down.returncode or remaining.returncode or remaining.stdout.strip():
                raise AssertionError("isolated camemu Compose cleanup failed or left project containers running; inspect only the camemu project")


def run_all():
    server = None
    thread = None
    if os.environ.get("SIM01_UI_ORIGIN", "").strip():
        # The isolated Compose project owns the browser dashboard port.
        origin = _sim01_ui_origin()
    else:
        # Standalone dashboard contract checks get a private ephemeral server.
        server = ThreadingHTTPServer(("127.0.0.1", 0), QuietHandler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        origin = f"http://127.0.0.1:{server.server_address[1]}"
    cases = [
        ("Browser contract: ODM assignment validation", test_odm_browser_assignment_contract),
        ("Browser functional: dashboard rendering", test_dashboard_has_four_independent_client_panels_and_controls),
        ("Browser functional: authenticated synthetic camera claim", test_authenticated_claim_form_uses_existing_csrf_route_and_clears_proof),
        ("Browser functional: client-specific API error isolation", test_assignment_errors_are_client_specific_and_no_camera_stop_is_sent),
        ("Browser functional: 401 stops viewer while network failure preserves session", test_protected_api_401_stops_viewer_but_network_failure_keeps_session),
        ("Browser functional: Authentik session lifecycle", test_auth_ui_login_logout_stale_session_and_second_login),
        ("Browser functional: logout pending and unknown failure states", test_auth_ui_logout_pending_and_unknown_failure_states),
        ("Browser functional: second client login while first is signed in", test_second_client_can_start_login_while_first_client_is_signed_in),
        ("Live lab: observer authorization fail-closed", test_live_mediamtx_observer_authorization_fail_closed),
        ("Live lab: identity and owned camera", test_live_oidc_identity_and_owned_camera),
        ("Live lab: single subscriber media lifecycle", test_live_single_subscriber_media_lifecycle),
        ("Live lab: single-subscriber playback restart cycles", test_live_single_subscriber_playback_restart_cycles),
        ("Live lab: four-feed startup and renewal" if os.environ.get("SIM01_FOUR_FEED_ONLY", "").strip() == "1" else "Live lab: four cameras, stop/restart, frames, mute", test_live_four_camera_playback_independent_stop_restart_cycles_and_audio),
        ("Live lab: shared camera viewers", test_live_shared_camera_viewers_are_independent),
        ("Live lab: ODM two-agent secure acceptance", test_live_odm_two_agent_secure_acceptance),
        ("Live lab: camera failure isolation and recovery", test_live_failure_isolation_and_recovery),
        ("Live lab: persistent BFF session after platform restart", test_live_persistent_bff_session_after_platform_restart),
        ("Live CAM-EMU: IF-015C OIDC, four cameras, recovery, cleanup", test_live_camemu_four_if015c_cameras_and_oidc_subscribers),
    ]
    if _internal_browser():
        # This legacy suite owns its own Compose project and Docker lifecycle;
        # only the host orchestrator may perform container operations.
        cases = [(label, case) for label, case in cases if not label.startswith("Live CAM-EMU:")]
    selection = sys.argv[1].lower() if len(sys.argv) > 1 else ""
    if selection:
        cases = [(label, case) for label, case in cases if selection in label.lower()]
        if not cases:
            raise SystemExit(f"No SIM-01 test label contains {selection!r}")
    failed = 0
    try:
        for label, case in cases:
            global _SIM01_CURRENT_CASE
            _SIM01_CURRENT_CASE = label
            event_start = len(_SIM01_BROWSER_RUNTIME_EVENTS)
            case_failed = False
            try:
                case(origin)
            except unittest.SkipTest as exc:
                if label == "Live lab: ODM two-agent secure acceptance":
                    failed += 1
                    case_failed = True
                    print(f"FAIL: {label}: required ODM acceptance observation was blocked: {exc}")
                else:
                    print(f"BLOCKED: {label}: {exc}")
            except Exception as exc:
                failed += 1
                case_failed = True
                print(f"FAIL: {label}: {type(exc).__name__}: {exc}\n{traceback.format_exc()}")
            events = _SIM01_BROWSER_RUNTIME_EVENTS[event_start:]
            page_crashes = sum(event["event"] == "chromium-page-crash" for event in events)
            unexpected_disconnects = sum(event["event"] == "chromium-process-disconnected" and not event["intentional_close"] for event in events)
            print("BROWSER_RUNTIME_EVENTS " + json.dumps({
                "case": label,
                "page_crash_events": page_crashes,
                "unexpected_process_disconnects": unexpected_disconnects,
                "intentional_process_disconnects": sum(event["event"] == "chromium-process-disconnected" and event["intentional_close"] for event in events),
            }), flush=True)
            if page_crashes or unexpected_disconnects:
                if not case_failed:
                    failed += 1
                case_failed = True
                print(f"FAIL: {label}: Chromium runtime crash events were observed")
            if not case_failed:
                print(f"PASS: {label}")
    finally:
        if server:
            server.shutdown()
            thread.join(timeout=3)
    raise SystemExit(1 if failed else 0)


if __name__ == "__main__":
    run_all()
