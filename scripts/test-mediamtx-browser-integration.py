#!/usr/bin/env python3
"""Exercise the committed WHEP player against isolated real MediaMTX."""

from __future__ import annotations

import base64
import datetime
import http.cookies
import http.server
import json
import os
import pathlib
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[1].parent
IMAGE = "bluenviron/mediamtx:1.21.1-ffmpeg"
API_USER, API_PASSWORD = "browser-test-api", "browser-test-api-password"
PUB_USER, PUB_PASSWORD = "browser-test-publisher", "browser-test-publisher-password"
CALLBACK_SECRET = "browser-test-callback-secret-32-bytes-minimum"
AUTH_STATE_LOCK = threading.RLock()
LOGGED_OUT = set()
TOKEN_SESSION_IDS = {}
TOKEN_OWNERS = {}
CURRENT_TOKENS = {}
GRANTS = {}
RENEWAL_COUNTS = {}
REVOKED_TOKENS = set()
API_PORT = 0
TEST_GRANT_TTL_SECONDS = 8
TOKEN_HISTORY = {}


def iso_time(value):
    return datetime.datetime.fromtimestamp(value, datetime.timezone.utc).isoformat().replace("+00:00", "Z")


class AuthHandler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        parsed = urllib.parse.urlsplit(self.path)
        if parsed.path != "/authorize" or urllib.parse.parse_qs(parsed.query).get("secret") != [CALLBACK_SECRET]:
            self.send_error(401)
            return
        try:
            payload = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
        except (ValueError, json.JSONDecodeError):
            self.send_error(400)
            return
        action = payload.get("action")
        allowed = (
            action == "api" and payload.get("user") == API_USER and payload.get("password") == API_PASSWORD
        ) or (
            action == "publish" and payload.get("user") == PUB_USER and
            payload.get("password") == PUB_PASSWORD and payload.get("path") == "integration"
        ) or (
            action == "read" and payload.get("protocol") == "webrtc" and
            payload.get("path") == "integration" and payload.get("token") in TOKEN_OWNERS and
            payload.get("token") == CURRENT_TOKENS.get(TOKEN_OWNERS.get(payload.get("token"))) and
            payload.get("token") not in REVOKED_TOKENS
        )
        if action == "read" and allowed:
            with AUTH_STATE_LOCK:
                TOKEN_SESSION_IDS[payload["token"]] = payload["id"]
        self.send_response(200 if allowed else 401)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, _format, *_args):
        pass


class StaticHandler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(ROOT), **kwargs)

    def log_message(self, _format, *_args):
        pass

    def _json(self, status, payload):
        body = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _principal(self):
        cookie = http.cookies.SimpleCookie(self.headers.get("Cookie", ""))
        morsel = cookie.get("test_principal")
        return morsel.value if morsel else ""

    def do_GET(self):
        parsed = urllib.parse.urlsplit(self.path)
        path = parsed.path
        principal = self._principal()
        if path == "/api/v1/auth/session":
            with AUTH_STATE_LOCK:
                if principal and principal not in LOGGED_OUT:
                    self._json(200, {"subject": principal, "csrf_token": "browser-test-csrf"})
                else:
                    self._json(401, {"error": {"message": "session required"}})
            return
        if path.startswith("/api/v1/demo-subscribers/") and path.endswith("/cameras"):
            subscriber = urllib.parse.unquote(path.split("/")[4])
            if principal != subscriber:
                self._json(403, {"error": {"message": "subscriber mismatch"}})
            else:
                self._json(200, {"items": [{"camera": {"camera_id": "TM-CAM-0004", "display_name": "Browser test camera"}}]})
            return
        if path.endswith("/runtime"):
            self._json(200, {"state": "online", "stream_state": "STREAMING"})
            return
        if path == "/api/v1/cameras/TM-CAM-0004/profiles":
            self._json(200, {"items": [{"camera_profile_id": "camprof_tm_virtual_main"}]})
            return
        if path.endswith("/capabilities"):
            self._json(200, {"items": []})
            return
        if path.startswith("/api/"):
            self._json(404, {"error": {"message": "not found"}})
        else:
            super().do_GET()

    def do_POST(self):
        parsed = urllib.parse.urlsplit(self.path)
        principal = self._principal()
        try:
            payload = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))) or b"{}")
        except (ValueError, json.JSONDecodeError):
            self._json(400, {"error": {"message": "invalid JSON"}})
            return
        if parsed.path == "/api/v1/auth/logout":
            with AUTH_STATE_LOCK:
                LOGGED_OUT.add(principal)
                token = CURRENT_TOKENS.get(principal, "")
                REVOKED_TOKENS.add(token)
                active_session = TOKEN_SESSION_IDS.get(token, "")
            if active_session:
                try:
                    active = active_session in session_ids(f"http://127.0.0.1:{API_PORT}")
                    if active:
                        api_request(f"http://127.0.0.1:{API_PORT}",
                                    f"/v3/webrtcsessions/kick/{active_session}", method="POST")
                except Exception as error:
                    self._json(503, {"error": {"code": "MEDIA_TERMINATION_PENDING", "message": f"test media revocation failed: {error}"}})
                    return
            self._json(200, {})
            return
        if parsed.path.endswith("/commands"):
            self._json(200, {"success": True})
            return
        if parsed.path == "/api/v1/cameras/TM-CAM-0004/media-sessions":
            if principal not in {"basnet1", "basnet2"} or payload.get("demo_subscriber_id") != principal:
                self._json(403, {"error": {"message": "camera access denied"}})
                return
            token = issue_token(principal)
            issued_at = time.time()
            session_id = f"browser-test-session-{principal}"
            with AUTH_STATE_LOCK:
                GRANTS[session_id] = {"principal": principal, "created_at": issued_at, "expires_at": issued_at + TEST_GRANT_TTL_SECONDS}
                RENEWAL_COUNTS[session_id] = 0
            self._json(200, {"session_id": session_id, "created_at": iso_time(issued_at),
                             "expires_at": iso_time(GRANTS[session_id]["expires_at"]), "media_credential": token,
                             "playback_url": f"http://127.0.0.1:{WHEP_PORT}/integration/whep"})
            return
        if parsed.path.startswith("/api/v1/media-sessions/") and parsed.path.endswith("/renew"):
            session_id = parsed.path.split("/")[-2]
            with AUTH_STATE_LOCK:
                grant = GRANTS.get(session_id)
                if not grant or grant["principal"] != principal or principal in LOGGED_OUT or time.time() >= grant["expires_at"]:
                    self._json(403, {"error": {"message": "playback renewal denied"}})
                    return
                old_token = CURRENT_TOKENS.get(principal, "")
                REVOKED_TOKENS.add(old_token)
                token = issue_token_locked(principal)
                reader_id = TOKEN_SESSION_IDS.get(old_token, "")
                if reader_id:
                    TOKEN_SESSION_IDS[token] = reader_id
                grant["expires_at"] = time.time() + TEST_GRANT_TTL_SECONDS
                RENEWAL_COUNTS[session_id] += 1
                expires_at = grant["expires_at"]
            self._json(200, {"media_credential": token, "expires_at": iso_time(expires_at)})
            return
        self._json(404, {"error": {"message": "not found"}})


WHEP_PORT = 0


def issue_token_locked(principal):
    token = "browser-test-grant-" + principal + "-" + uuid.uuid4().hex
    CURRENT_TOKENS[principal] = token
    TOKEN_OWNERS[token] = principal
    TOKEN_HISTORY.setdefault(principal, []).append(token)
    return token


def issue_token(principal):
    with AUTH_STATE_LOCK:
        return issue_token_locked(principal)


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def run(command, *, capture=False, check=True):
    print("+", " ".join(map(str, command)), flush=True)
    return subprocess.run(command, check=check, text=True,
                          stdout=subprocess.PIPE if capture else None,
                          stderr=subprocess.STDOUT if capture else None)


def request(url, *, method="GET", data=None, headers=None, timeout=3):
    req = urllib.request.Request(url, data=data, headers=headers or {}, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()


def api_request(api_url, endpoint, method="GET"):
    authorization = base64.b64encode(f"{API_USER}:{API_PASSWORD}".encode()).decode()
    status, body = request(api_url + endpoint, method=method,
                           headers={"Authorization": f"Basic {authorization}"})
    if status < 200 or status >= 300:
        raise AssertionError(f"MediaMTX API {method} {endpoint} returned HTTP {status}: {body[:400]!r}")
    return json.loads(body) if body else None


def session_ids(api_url):
    data = api_request(api_url, "/v3/webrtcsessions/list?page=0&itemsPerPage=100")
    return {item["id"] for item in data.get("items", [])
            if item.get("path") == "integration" and item.get("state") != "publish"}


def wait_until(description, predicate, timeout=25, interval=0.25):
    deadline = time.monotonic() + timeout
    last_error = None
    while time.monotonic() < deadline:
        try:
            value = predicate()
            if value:
                return value
        except Exception as error:
            last_error = error
        time.sleep(interval)
    raise AssertionError(f"timed out waiting for {description}" + (f": {last_error}" if last_error else ""))


def chrome_path():
    configured = os.environ.get("CAMERA_TEST_CHROME")
    candidates = [configured] if configured else []
    candidates += ["/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
                   shutil.which("google-chrome"), shutil.which("chromium"), shutil.which("chromium-browser")]
    return next((path for path in candidates if path and pathlib.Path(path).exists()), None)


def main():
    sys.path.insert(0, str(ROOT / "virtual-devices" / ".test-deps"))
    from playwright.sync_api import sync_playwright

    executable = chrome_path()
    if not executable:
        raise RuntimeError("Chrome/Chromium not found; set CAMERA_TEST_CHROME to its executable path")
    tag = uuid.uuid4().hex[:10]
    network, container = f"mediamtx-browser-{tag}", f"mediamtx-browser-{tag}"
    callback_port, web_port, api_port, whep_port, ice_port = [free_port() for _ in range(5)]
    global WHEP_PORT, API_PORT
    WHEP_PORT = whep_port
    API_PORT = api_port
    callback_server = http.server.ThreadingHTTPServer(("0.0.0.0", callback_port), AuthHandler)
    web_server = http.server.ThreadingHTTPServer(("127.0.0.1", web_port), StaticHandler)
    threads = [threading.Thread(target=server.serve_forever, daemon=True)
               for server in (callback_server, web_server)]
    for thread in threads:
        thread.start()

    yaml = "\n".join([
        "logLevel: info", "api: yes", "apiAddress: :9997", "authMethod: http",
        f"authHTTPAddress: http://host.docker.internal:{callback_port}/authorize?secret={CALLBACK_SECRET}",
        "rtsp: yes", "rtspAddress: :8554", "rtspTransports: [tcp]", "rtmp: no", "hls: no", "srt: no", "moq: no",
        "webrtc: yes", "webrtcAddress: :8889", f"webrtcLocalUDPAddress: :{ice_port}", f"webrtcLocalTCPAddress: :{ice_port}",
        "webrtcIPsFromInterfaces: no", "webrtcAdditionalHosts: [127.0.0.1]", "webrtcAllowOrigins: ['*']",
        "webrtcICEServers2: []", "paths:", "  integration:", "    source: publisher",
        "    runOnInit: ffmpeg -hide_banner -loglevel error -re -f lavfi -i testsrc=size=320x240:rate=15 -f lavfi -i sine=frequency=1000 -c:v libx264 -preset ultrafast -tune zerolatency -pix_fmt yuv420p -c:a aac -f rtsp -rtsp_transport tcp " +
        f"rtsp://{PUB_USER}:{PUB_PASSWORD}@127.0.0.1:8554/integration",
        "    runOnInitRestart: yes", "",
    ])

    with tempfile.TemporaryDirectory(prefix="mediamtx-browser-") as temp_dir:
        config_path = pathlib.Path(temp_dir) / "mediamtx.yml"
        config_path.write_text(yaml, encoding="utf-8")
        try:
            run(["docker", "network", "create", network], capture=True)
            run(["docker", "run", "-d", "--name", container, "--network", network,
                 "-p", f"127.0.0.1:{api_port}:9997/tcp", "-p", f"127.0.0.1:{whep_port}:8889/tcp",
                 "-p", f"127.0.0.1:{ice_port}:{ice_port}/udp", "-p", f"127.0.0.1:{ice_port}:{ice_port}/tcp",
                 "-v", f"{config_path}:/mediamtx.yml:ro", IMAGE], capture=True)
            api_url = f"http://127.0.0.1:{api_port}"
            wait_until("MediaMTX source path readiness",
                       lambda: api_request(api_url, "/v3/paths/get/integration").get("ready"))
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(headless=True, executable_path=executable,
                                                     args=["--autoplay-policy=no-user-gesture-required"])
                try:
                    contexts = []
                    pages = []
                    delete_events = [[], []]
                    for principal in ("basnet1", "basnet2"):
                        context = browser.new_context()
                        context.add_cookies([{"name": "test_principal", "value": principal,
                                              "url": f"http://127.0.0.1:{web_port}"}])
                        page = context.new_page()
                        events = delete_events[len(pages)]
                        page.on("request", lambda req, events=events: events.append({"event": "started", "url": req.url}) if req.method == "DELETE" and "/whep/" in req.url else None)
                        page.on("requestfinished", lambda req, events=events: events.append({"event": "finished", "url": req.url, "status": req.response().status if req.response() else None}) if req.method == "DELETE" and "/whep/" in req.url else None)
                        page.on("requestfailed", lambda req, events=events: events.append({"event": "failed", "url": req.url, "error": req.failure}) if req.method == "DELETE" and "/whep/" in req.url else None)
                        response = page.goto(f"http://127.0.0.1:{web_port}/simulators/mobile-client/index.html?apiBase=http%3A%2F%2F127.0.0.1%3A{web_port}&subscriber1={principal}")
                        if not response or response.status != 200:
                            raise AssertionError(f"subscriber app did not load for {principal}: {response.status if response else None}")
                        contexts.append(context)
                        pages.append(page)

                    for page, principal in zip(pages, ("basnet1", "basnet2")):
                        card = page.locator('.client[data-client="0"]')
                        card.locator("[data-camera]").wait_for(state="visible")
                        wait_until(f"{principal} authenticated camera assignment", lambda: card.locator("[data-play]").is_enabled())
                        card.locator("[data-play]").click()

                    def video(page):
                        frame = page.frame_locator('.client[data-client="0"] iframe[data-player]')
                        return frame.locator("video").evaluate(
                            "v => ({width:v.videoWidth,height:v.videoHeight,time:v.currentTime,frames:v.getVideoPlaybackQuality?.().totalVideoFrames ?? 0})")

                    def frames(page):
                        state = video(page)
                        return state if state["width"] == 320 and state["height"] == 240 and state["frames"] >= 8 else False

                    def advanced(page, previous):
                        state = video(page)
                        return state if state["time"] > previous["time"] and state["frames"] > previous["frames"] else False

                    def rejected_bearer(token, reader_id):
                        body = json.dumps({"action": "read", "protocol": "webrtc", "path": "integration",
                                           "id": reader_id, "token": token}).encode()
                        status, _ = request(f"http://127.0.0.1:{callback_port}/authorize?secret={CALLBACK_SECRET}",
                                            method="POST", data=body,
                                            headers={"Content-Type": "application/json"})
                        return status

                    def renewal_count_at_least(required):
                        count = RENEWAL_COUNTS.get(first_grant, 0)
                        return count if count >= required else False

                    first_start = wait_until("viewer A decoded frames", lambda: frames(pages[0]), timeout=45)
                    second_start = wait_until("viewer B decoded frames", lambda: frames(pages[1]), timeout=45)
                    wait_until("two separate MediaMTX viewer sessions", lambda: len(session_ids(api_url)) == 2)

                    first_grant = "browser-test-session-basnet1"
                    owner_session = TOKEN_SESSION_IDS.get(CURRENT_TOKENS["basnet1"])
                    boundary_evidence = []
                    previous_a = first_start
                    reader_ids_before_renewal = session_ids(api_url)
                    for boundary in (1, 2):
                        observed_renewals = wait_until(f"subscriber A grant renewal boundary {boundary}",
                                                       lambda boundary=boundary: renewal_count_at_least(boundary),
                                                       timeout=12, interval=0.1)
                        wait_until(f"subscriber A advancing frames after renewal {boundary}",
                                   lambda previous=previous_a: advanced(pages[0], previous),
                                   timeout=8)
                        current_a = video(pages[0])
                        if current_a["time"] <= previous_a["time"] or current_a["frames"] <= previous_a["frames"]:
                            raise AssertionError(f"viewer A frames did not advance across renewal {boundary}: before={previous_a}, after={current_a}")
                        with AUTH_STATE_LOCK:
                            current_token = CURRENT_TOKENS["basnet1"]
                            mapped_reader = TOKEN_SESSION_IDS.get(current_token)
                            previous_token = TOKEN_HISTORY["basnet1"][-2]
                        old_token_status = rejected_bearer(previous_token, owner_session)
                        if mapped_reader != owner_session or old_token_status != 401:
                            raise AssertionError(f"renewal {boundary} changed viewer binding or retained an old token: reader_match={mapped_reader == owner_session}, old_bearer_http={old_token_status}")
                        if session_ids(api_url) != reader_ids_before_renewal:
                            raise AssertionError(f"renewal {boundary} created or removed a MediaMTX viewer session")
                        boundary_evidence.append({"boundary": boundary, "renewals": observed_renewals,
                                                  "frames": current_a["frames"], "playback_time": current_a["time"],
                                                  "reader_unchanged": mapped_reader == owner_session})
                        previous_a = current_a

                    time.sleep(0.5)
                    first_progress, second_progress = video(pages[0]), video(pages[1])
                    if first_progress["time"] <= previous_a["time"] or first_progress["frames"] <= previous_a["frames"] or second_progress["time"] <= second_start["time"]:
                        raise AssertionError(f"video time did not advance after renewals: A={first_progress}, B={second_progress}")
                    print(f"PASS real browser playback advanced across two grant renewals on one WHEP reader: {boundary_evidence}; final A={first_progress}; B={second_progress}", flush=True)

                    before_stop = session_ids(api_url)
                    owner_session = TOKEN_SESSION_IDS.get(CURRENT_TOKENS["basnet1"])
                    other_session = TOKEN_SESSION_IDS.get(CURRENT_TOKENS["basnet2"])
                    if not owner_session or not other_session or owner_session == other_session:
                        raise AssertionError("auth callback did not bind distinct grants to distinct viewer sessions")
                    pages[0].locator('.client[data-client="0"] .subscriber-auth-button').click()
                    wait_until("real app logout action completion", lambda: pages[0].locator('.client[data-client="0"] .subscriber-auth-button').inner_text() == "Sign in with Authentik")
                    wait_until("viewer A logout to remove its MediaMTX session", lambda: len(session_ids(api_url)) == 1)
                    wait_until("app logout to send player WHEP DELETE", lambda: any(e["event"] in {"finished", "failed"} for e in delete_events[0]), timeout=8)
                    if not any(e["event"] == "started" for e in delete_events[0]):
                        raise AssertionError(f"logout did not attempt WHEP resource deletion: {delete_events[0]}")
                    remaining = session_ids(api_url)
                    if len(before_stop) != 2 or remaining != {other_session} or owner_session in remaining:
                        raise AssertionError(f"unexpected sessions after logout: before={before_stop}, after={remaining}")
                    live_b = wait_until("viewer B remains active", lambda: frames(pages[1]), timeout=15)
                    time.sleep(0.8)
                    if video(pages[1])["time"] <= live_b["time"]:
                        raise AssertionError("viewer B stopped when viewer A logged out")
                    print(f"PASS mocked BFF logout revoked/kicked viewer A only; viewer B kept advancing; child DELETE outcome={delete_events[0]}", flush=True)

                    before_restart = video(pages[1])
                    killer = run(["docker", "exec", container, "sh", "-c",
                                  'found=0; for p in /proc/[0-9]*; do [ -r "$p/comm" ] || continue; read name < "$p/comm"; if [ "$name" = ffmpeg ]; then kill -TERM "${p##*/}"; found=1; fi; done; [ "$found" = 1 ] && echo publisher-terminated'],
                                 capture=True)
                    if "publisher-terminated" not in (killer.stdout or ""):
                        raise AssertionError("isolated test container had no ffmpeg publisher process to restart")

                    def source_ready():
                        try:
                            return bool(api_request(api_url, "/v3/paths/get/integration").get("ready"))
                        except Exception:
                            return False

                    wait_until("test publisher disconnect after isolated termination", lambda: not source_ready(), timeout=10)
                    wait_until("runOnInit publisher reconnect", source_ready, timeout=30)
                    resumed = wait_until("active viewer B frame decode after publisher reconnect",
                                         lambda: frames(pages[1]), timeout=30)
                    time.sleep(1.0)
                    after_restart = video(pages[1])
                    if after_restart["frames"] <= before_restart["frames"] or after_restart["time"] <= before_restart["time"]:
                        raise AssertionError(f"viewer B did not resume advancing after publisher reconnect: before={before_restart}, resumed={resumed}, after={after_restart}")
                    print("PASS active viewer recovered advancing frames after isolated publisher restart", flush=True)
                    for context in contexts:
                        context.close()
                finally:
                    browser.close()
        finally:
            logs = run(["docker", "logs", container], capture=True, check=False)
            if logs.stdout:
                print("--- isolated MediaMTX logs ---\n" + logs.stdout[-12000:], file=sys.stderr, flush=True)
            run(["docker", "rm", "-f", container], capture=True, check=False)
            run(["docker", "network", "rm", network], capture=True, check=False)
            callback_server.shutdown()
            web_server.shutdown()


if __name__ == "__main__":
    main()
