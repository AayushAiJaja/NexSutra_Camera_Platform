#!/usr/bin/env python3
"""Run a local Chrome synthetic-microphone → MediaMTX → WHEP sink smoke test."""

import argparse
import base64
import http.server
import json
import os
import platform
import queue
import secrets
import shutil
import signal
import socket
import subprocess
import tempfile
import threading
import time
import urllib.request
from pathlib import Path
from urllib.parse import urlsplit


ROOT = Path(__file__).resolve().parents[1]
PAGE_DIR = ROOT / "lab" / "camera-talkback-browser"
PUBLISH_USER = "talkback-publisher"
READER_USER = "talkback-camera"
PUBLISH_PORT = 18890
ICE_PORT = 18190
PAGE_PORT = 38080


class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, directory=str(PAGE_DIR), **kwargs)

    def log_message(self, _format, *_args):
        pass


class DevTools:
    def __init__(self, websocket_url):
        parsed = urlsplit(websocket_url)
        self.socket = socket.create_connection((parsed.hostname, parsed.port), timeout=8)
        self.socket.settimeout(8)
        key = base64.b64encode(secrets.token_bytes(16)).decode("ascii")
        request = (
            f"GET {parsed.path} HTTP/1.1\r\nHost: {parsed.hostname}:{parsed.port}\r\n"
            "Upgrade: websocket\r\nConnection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n"
            "Origin: http://localhost\r\n\r\n"
        )
        self.socket.sendall(request.encode("ascii"))
        response = bytearray()
        while not response.endswith(b"\r\n\r\n"):
            part = self.socket.recv(1)
            if not part or len(response) > 8192:
                raise RuntimeError("Chrome DevTools WebSocket handshake failed")
            response.extend(part)
        if b" 101 " not in response.split(b"\r\n", 1)[0]:
            status = response.split(b"\r\n", 1)[0].decode("ascii", errors="replace")
            raise RuntimeError(f"Chrome rejected its local DevTools WebSocket connection ({status})")
        self.next_id = 0

    def close(self):
        self.socket.close()

    def _send(self, payload, opcode=1):
        data = payload if isinstance(payload, bytes) else payload.encode("utf-8")
        first = bytes([0x80 | opcode])
        mask = secrets.token_bytes(4)
        size = len(data)
        if size < 126:
            header = first + bytes([0x80 | size])
        elif size < 65536:
            header = first + bytes([0x80 | 126]) + size.to_bytes(2, "big")
        else:
            header = first + bytes([0x80 | 127]) + size.to_bytes(8, "big")
        masked = bytes(value ^ mask[index % 4] for index, value in enumerate(data))
        self.socket.sendall(header + mask + masked)

    def _read_exact(self, size):
        chunks = bytearray()
        while len(chunks) < size:
            part = self.socket.recv(size - len(chunks))
            if not part:
                raise RuntimeError("Chrome closed the DevTools connection")
            chunks.extend(part)
        return bytes(chunks)

    def _receive(self):
        while True:
            header = self._read_exact(2)
            opcode = header[0] & 0x0F
            size = header[1] & 0x7F
            if size == 126:
                size = int.from_bytes(self._read_exact(2), "big")
            elif size == 127:
                size = int.from_bytes(self._read_exact(8), "big")
            mask = self._read_exact(4) if header[1] & 0x80 else None
            payload = self._read_exact(size)
            if mask:
                payload = bytes(value ^ mask[index % 4] for index, value in enumerate(payload))
            if opcode == 9:
                self._send(payload, opcode=10)
                continue
            if opcode == 8:
                raise RuntimeError("Chrome closed the DevTools WebSocket")
            if opcode == 1:
                return json.loads(payload.decode("utf-8"))

    def command(self, method, params=None):
        self.next_id += 1
        command_id = self.next_id
        self._send(json.dumps({"id": command_id, "method": method, "params": params or {}}))
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            response = self._receive()
            if response.get("id") == command_id:
                if "error" in response:
                    raise RuntimeError(f"Chrome DevTools {method} failed: {response['error'].get('message', 'unknown error')}")
                return response.get("result", {})
        raise TimeoutError(f"Chrome DevTools {method} timed out")

    def evaluate(self, expression):
        result = self.command("Runtime.evaluate", {
            "expression": expression,
            "returnByValue": True,
            "awaitPromise": True,
        })
        if "exceptionDetails" in result:
            raise RuntimeError("Browser evaluation failed")
        return result.get("result", {}).get("value")


def run(command, env, *, timeout=120, capture=False):
    result = subprocess.run(
        command, cwd=ROOT, env=env, text=True,
        stdout=subprocess.PIPE if capture else None,
        stderr=subprocess.PIPE if capture else None,
        timeout=timeout, check=False,
    )
    if result.returncode != 0:
        detail = "\n".join(line for line in (result.stderr or "").splitlines() if line.strip())
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(command)}\n{detail[-5000:]}")
    return result.stdout or ""


def chrome_binary(explicit):
    if explicit:
        return explicit
    candidates = [
        shutil.which("google-chrome"),
        shutil.which("chromium"),
        "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
        "/usr/bin/google-chrome",
        "/usr/bin/chromium",
    ]
    for candidate in candidates:
        if candidate and Path(candidate).is_file():
            return candidate
    raise RuntimeError("Chrome/Chromium not found; pass --chrome /path/to/chrome")


def assert_port_available(port, socktype):
    with socket.socket(socket.AF_INET, socktype) as probe:
        probe.bind(("127.0.0.1", port))


def devtools_target(port, process):
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError("Chrome exited before opening its local DevTools endpoint")
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/json/list", timeout=1) as response:
                targets = json.load(response)
            for target in targets:
                if target.get("type") == "page" and target.get("webSocketDebuggerUrl"):
                    return target["webSocketDebuggerUrl"]
        except Exception:
            time.sleep(0.2)
    raise TimeoutError("Chrome did not expose its local DevTools endpoint")


def browser_snapshot(devtools):
    value = devtools.evaluate("JSON.stringify(window.__talkbackSnapshot())")
    if not isinstance(value, str):
        raise RuntimeError("Browser status page did not return a state snapshot")
    return json.loads(value)


def wait_for_browser(devtools, predicate, description, timeout=15, allow_error=False):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = browser_snapshot(devtools)
        if predicate(last):
            return last
        if last.get("error") and not allow_error:
            raise RuntimeError(f"browser publish failed: {last['error']}")
        time.sleep(0.25)
    raise TimeoutError(f"browser did not reach {description}; last state: {last}")


class SpeakerObserver:
    """Read JSONL snapshots while retaining host-monotonic observation times."""

    def __init__(self, compose, env, duration="45s"):
        self.process = subprocess.Popen(
            compose + ["--profile", "poc", "run", "--rm", "-T", "camera-talkback-poc",
                       "observe", "--duration", duration, "--interval", "50ms"],
            cwd=ROOT, env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            bufsize=1,
        )
        self.samples = []
        self.lines = queue.Queue()
        self.lock = threading.Lock()
        self.stdout_thread = threading.Thread(target=self._read_stdout, daemon=True)
        self.stderr_lines = []
        self.stderr_thread = threading.Thread(target=self._read_stderr, daemon=True)
        self.stdout_thread.start()
        self.stderr_thread.start()

    def _read_stdout(self):
        for line in self.process.stdout:
            observed_at = time.monotonic()
            try:
                sample = json.loads(line)
            except json.JSONDecodeError:
                self.lines.put((observed_at, {"diagnostic": line.rstrip()}))
                continue
            sample["host_observed_at"] = observed_at
            with self.lock:
                self.samples.append(sample)
            self.lines.put((observed_at, sample))

    def _read_stderr(self):
        for line in self.process.stderr:
            self.stderr_lines.append(line.rstrip())

    def wait(self, predicate, description, *, after=0, timeout=8):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            with self.lock:
                candidates = self.samples[after:]
            for sample in candidates:
                if predicate(sample):
                    return sample
            if self.process.poll() is not None:
                raise RuntimeError(f"speaker observer exited before {description}: {self.stderr_lines[-10:]}")
            time.sleep(0.01)
        raise TimeoutError(f"speaker did not reach {description}; process={self.process.poll()}, stderr={self.stderr_lines[-10:]}, last metrics: {self.latest()}")

    def latest(self):
        with self.lock:
            return self.samples[-1] if self.samples else None

    def count(self):
        with self.lock:
            return len(self.samples)

    def stop_cleanly(self):
        if self.process.poll() is None:
            self.process.send_signal(signal.SIGINT)
        try:
            exit_code = self.process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.process.terminate()
            try:
                exit_code = self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.kill()
                exit_code = self.process.wait(timeout=5)
        finally:
            self.stdout_thread.join(timeout=2)
            self.stderr_thread.join(timeout=2)
        cleanup_error = next((line for line in self.stderr_lines if "WHEP observer cleanup failed" in line), "")
        if cleanup_error:
            raise RuntimeError(cleanup_error)
        return {"exit_code": exit_code, "context_cancelled": any("context canceled" in line for line in self.stderr_lines), "cleanup_error": ""}


def snapshot_signal(sample):
    return sample["stats"]["speaker"]["window_rms"]


def wait_browser_state(devtools, state, description, timeout=10):
    return wait_for_browser(devtools, lambda value: value.get("state") == state, description, timeout=timeout, allow_error=state == "ERROR")


def talk_button_point(devtools):
    return devtools.evaluate(
        "(() => { const r = document.querySelector('#talk').getBoundingClientRect(); "
        "return {x: r.x + r.width / 2, y: r.y + r.height / 2}; })()"
    )


def pointer_press(devtools):
    point = talk_button_point(devtools)
    devtools.command("Input.dispatchMouseEvent", {"type": "mouseMoved", **point})
    devtools.command("Input.dispatchMouseEvent", {"type": "mousePressed", "button": "left", "clickCount": 1, **point})
    native = browser_snapshot(devtools).get("state") == "TALKING"
    if not native:
        devtools.evaluate("window.__talkbackTestPointer('pointerdown')")
    return native


def pointer_release(devtools):
    point = talk_button_point(devtools)
    devtools.command("Input.dispatchMouseEvent", {"type": "mouseReleased", "button": "left", "clickCount": 1, **point})
    if browser_snapshot(devtools).get("state") == "TALKING":
        devtools.evaluate("window.__talkbackTestPointer('pointerup')")


def keyboard_press(devtools):
    devtools.evaluate("document.querySelector('#talk').focus()")
    return bool(devtools.command("Input.dispatchKeyEvent", {"type": "keyDown", "key": " ", "code": "Space", "windowsVirtualKeyCode": 32}))


def keyboard_release(devtools):
    devtools.command("Input.dispatchKeyEvent", {"type": "keyUp", "key": " ", "code": "Space", "windowsVirtualKeyCode": 32})


def talk_interval(devtools, observer, cycle, activation, release, *, duplicate=False, hold_ms=250):
    start_index = observer.count()
    devtools.evaluate("window.__talkbackRefreshStats()")
    packets_before = browser_snapshot(devtools).get("packets", 0)
    press_started = time.monotonic()
    native_pointer = activation()
    talking = wait_browser_state(devtools, "TALKING", f"TALKING state for interval {cycle}")
    transitions_before_duplicate = len(talking.get("transitions", []))
    if duplicate:
        devtools.evaluate("window.__talkbackTestPointer('pointerdown')")
        duplicate_state = browser_snapshot(devtools)
        if duplicate_state.get("state") != "TALKING" or len(duplicate_state.get("transitions", [])) != transitions_before_duplicate:
            raise RuntimeError("duplicate press caused an extra talk-state transition")
    active = observer.wait(lambda sample: snapshot_signal(sample) > 500, f"decoded non-silent PCM in interval {cycle}", after=start_index)
    if active["stats"]["malformed_packets"] or active["stats"]["sequence_loss"]:
        raise RuntimeError(f"invalid/lost RTP in talk interval {cycle}: {active['stats']}")
    press_to_audio_ms = (active["host_observed_at"] - press_started) * 1000
    devtools.evaluate("window.__talkbackRefreshStats()")
    packets_active = browser_snapshot(devtools).get("packets", 0)
    if packets_active <= packets_before:
        raise RuntimeError(f"browser outbound RTP counters did not advance during talk interval {cycle}")
    time.sleep(hold_ms / 1000)
    last_before_release = observer.latest()
    last_release_samples = last_before_release["stats"]["speaker"]["samples"]
    silence_start_index = observer.count()
    release_started = time.monotonic()
    release()
    ready = wait_browser_state(devtools, "READY", f"READY state after interval {cycle}")
    if ready.get("trackEnabled"):
        raise RuntimeError("microphone track remained enabled after talk release")
    def silence_observed(sample):
        speaker = sample["stats"]["speaker"]
        silent_pcm = speaker["window_samples"] >= 160 and speaker["window_rms"] < 100
        no_new_pcm = sample["host_observed_at"] - release_started >= 0.2 and speaker["samples"] == last_release_samples
        return silent_pcm or no_new_pcm
    silent = observer.wait(silence_observed, f"decoded silence after interval {cycle}", after=silence_start_index)
    release_to_silence_ms = (silent["host_observed_at"] - release_started) * 1000
    return {
        "cycle": cycle,
        "native_pointer_input": bool(native_pointer) if native_pointer is not None else None,
        "activation": talking.get("lastTalkSource"),
        "release_reason": ready.get("transitions", [{}])[-1].get("reason"),
        "talk_state": ready["state"],
        "codec": ready["codec"],
        "press_to_first_non_silent_observation_ms_upper_bound": round(press_to_audio_ms, 2),
        "release_to_silent_window_observation_ms_upper_bound": round(release_to_silence_ms, 2),
        "speaker_active_window_rms": round(snapshot_signal(active), 2),
        "speaker_idle_window_rms": round(snapshot_signal(silent), 2),
        "speaker_pcm_sample_total_at_release": last_release_samples,
        "speaker_pcm_sample_total_at_silence": silent["stats"]["speaker"]["samples"],
        "silent_window_confirmed": silent["stats"]["speaker"]["window_samples"] >= 160 and snapshot_signal(silent) < 100,
        "no_new_decoded_samples_confirmed": silent["stats"]["speaker"]["samples"] == last_release_samples,
        "receiver_packets_at_active": active["stats"]["receiver_packets"],
        "receiver_packets_at_silence": silent["stats"]["receiver_packets"],
        "browser_outbound_packets_before": packets_before,
        "browser_outbound_packets_during_talk": packets_active,
    }


def media_path_ready(compose, env, expected_ready):
    command = compose + [
        "exec", "-T", "mediamtx-talkback", "wget", "-q", "-O-",
        "http://127.0.0.1:9997/v3/paths/list",
    ]
    deadline = time.monotonic() + 8
    last = None
    while time.monotonic() < deadline:
        output = run(command, env, timeout=10, capture=True)
        last = json.loads(output)
        item = next((row for row in last.get("items", []) if row.get("name") == "lab-talkback/TM-CAM-0004"), None)
        if item is not None and bool(item.get("ready")) == expected_ready:
            return item
        time.sleep(0.2)
    raise TimeoutError(f"MediaMTX talkback path did not reach ready={expected_ready}: {last}")


def verify_browser_cors():
    origin = f"http://127.0.0.1:{PAGE_PORT}"
    request = urllib.request.Request(
        f"http://127.0.0.1:{PUBLISH_PORT}/lab-talkback/TM-CAM-0004/whip",
        method="OPTIONS",
        headers={
            "Origin": origin,
            "Access-Control-Request-Method": "POST",
            "Access-Control-Request-Headers": "authorization,content-type",
        },
    )
    with urllib.request.urlopen(request, timeout=5) as response:
        headers = {key.lower(): value.lower() for key, value in response.headers.items()}
        if response.status != 204:
            raise RuntimeError(f"MediaMTX CORS preflight returned HTTP {response.status}, want 204")
        if headers.get("access-control-allow-origin") not in (origin.lower(), "*"):
            raise RuntimeError("MediaMTX CORS preflight did not allow the loopback browser origin")
        if "post" not in headers.get("access-control-allow-methods", ""):
            raise RuntimeError("MediaMTX CORS preflight did not allow WHIP POST")
        allowed_headers = headers.get("access-control-allow-headers", "")
        if not all(header in allowed_headers for header in ("authorization", "content-type")):
            raise RuntimeError("MediaMTX CORS preflight did not allow Authorization and Content-Type")
        return response.status


def legacy_main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", help="Chrome/Chromium executable path")
    parser.add_argument("--cycles", type=int, default=5, help="push-to-talk intervals on one persistent session; minimum 5")
    parser.add_argument("--hold-ms", type=int, default=250, help="hold duration after decoded audio is observed")
    args = parser.parse_args()
    if args.cycles < 5 or args.cycles > 10:
        parser.error("--cycles must be between 5 and 10")
    if args.hold_ms < 20 or args.hold_ms > 1000:
        parser.error("--hold-ms must be between 20 and 1000")
    chrome = chrome_binary(args.chrome)
    project = f"nexsutra-aud02b-{os.getpid()}"
    env = os.environ.copy()
    env["TALKBACK_PUBLISH_PASSWORD"] = secrets.token_hex(24)
    env["TALKBACK_READER_PASSWORD"] = secrets.token_hex(24)
    compose = [
        "docker", "compose", "-p", project,
        "-f", "docker-compose.talkback-poc.yml",
        "-f", "docker-compose.talkback-browser.yml",
    ]
    assert_port_available(PAGE_PORT, socket.SOCK_STREAM)
    assert_port_available(PUBLISH_PORT, socket.SOCK_STREAM)
    assert_port_available(ICE_PORT, socket.SOCK_DGRAM)
    assert_port_available(ICE_PORT, socket.SOCK_STREAM)

    server = None
    server_thread = None
    browser = None
    devtools = None
    observer = None
    with tempfile.TemporaryDirectory(prefix="nexsutra-aud02b-chrome-") as profile:
        try:
            # The first uncached Go container compile was measured at 127.7s;
            # allow that observed cold-build duration with a bounded margin.
            run(compose + ["--profile", "poc", "build", "camera-talkback-poc"], env, timeout=180)
            run(compose + ["up", "-d", "--wait", "mediamtx-talkback"], env, timeout=90)
            cors_status = verify_browser_cors()
            server = http.server.ThreadingHTTPServer(("127.0.0.1", PAGE_PORT), QuietHandler)
            server_thread = threading.Thread(target=server.serve_forever, daemon=True)
            server_thread.start()
            debug_port = socket.socket()
            debug_port.bind(("127.0.0.1", 0))
            port = debug_port.getsockname()[1]
            debug_port.close()
            command = [
                chrome,
                "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
                "--use-fake-device-for-media-stream",
                "--remote-allow-origins=http://localhost",
                "--autoplay-policy=no-user-gesture-required", f"--remote-debugging-port={port}",
                f"--user-data-dir={profile}", f"http://127.0.0.1:{PAGE_PORT}/",
            ]
            if platform.system() == "Linux":
                command.insert(1, "--no-sandbox")
            browser = subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            devtools = DevTools(devtools_target(port, browser))
            devtools.command("Runtime.enable")
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                if devtools.evaluate("document.readyState === 'complete' && !!window.__talkbackSnapshot"):
                    break
                time.sleep(0.1)
            else:
                raise TimeoutError("browser microphone test page did not finish loading")
            resource_checks = devtools.evaluate(
                "(() => { const resolved = new URL(window.__talkbackResolveSessionURL('whip/session-check')); "
                "let crossOriginRejected = false; try { window.__talkbackResolveSessionURL('http://example.invalid/session'); } "
                "catch (_) { crossOriginRejected = true; } "
                "return {relativePath: resolved.pathname, crossOriginRejected}; })()"
            )
            if not resource_checks.get("relativePath", "").endswith("/whip/session-check") or not resource_checks.get("crossOriginRejected"):
                raise RuntimeError(f"WHIP session Location resolution checks failed: {resource_checks}")
            origin = f"http://127.0.0.1:{PAGE_PORT}"
            devtools.command("Browser.setPermission", {
                "origin": origin,
                "permission": {"name": "microphone"},
                "setting": "denied",
            })
            denied_password = json.dumps(env["TALKBACK_PUBLISH_PASSWORD"])
            devtools.evaluate(
                "(() => { document.querySelector('#password').value = " + denied_password +
                "; document.querySelector('#start').click(); return true; })()"
            )
            denied = wait_for_browser(
                devtools,
                lambda state: state.get("publishing") == "failed" and state.get("permission") == "denied",
                "explicit microphone permission denial",
                allow_error=True,
            )
            if not denied.get("error"):
                raise RuntimeError("browser microphone denial did not report an actionable error")
            devtools.command("Browser.setPermission", {
                "origin": origin,
                "permission": {"name": "microphone"},
                "setting": "granted",
            })
            devtools.evaluate(
                "(() => { document.querySelector('#password').value = 'invalid-disposable-credential'; "
                "document.querySelector('#start').click(); return true; })()"
            )
            rejected = wait_for_browser(
                devtools,
                lambda state: state.get("publishing") == "failed" and "HTTP 401" in state.get("error", ""),
                "visible WHIP authentication rejection",
                allow_error=True,
            )
            if not rejected.get("sessionDeleted"):
                raise RuntimeError("failed WHIP publish did not release local browser resources")
            media_path_ready(compose, env, False)
            evidence = []
            for cycle in range(1, args.cycles + 1):
                credential = json.dumps(env["TALKBACK_PUBLISH_PASSWORD"])
                devtools.evaluate(
                    "(() => { document.querySelector('#password').value = " + credential +
                    "; document.querySelector('#start').click(); return true; })()"
                )
                active = wait_for_browser(
                    devtools,
                    lambda state: state.get("publishing") == "active" and state.get("connection") == "connected" and state.get("packets", 0) > 0 and state.get("codec", "").lower().startswith("audio/pcmu"),
                    "connected audio publish with outgoing RTP",
                )
                if active.get("sessionResourcePath", "").endswith("/whip") or "/whip/" not in active.get("sessionResourcePath", ""):
                    raise RuntimeError(f"WHIP Location did not identify a separate session resource: {active.get('sessionResourcePath')}")
                media_path_ready(compose, env, True)
                receiver = run(
                    compose + ["--profile", "poc", "run", "--rm", "camera-talkback-poc",
                               "receive", "--duration", duration, "--minimum-rms", "100"],
                    env, timeout=90, capture=True,
                )
                report = next((json.loads(line) for line in reversed(receiver.splitlines()) if line.strip().startswith("{") and '"stats"' in line), None)
                if report is None:
                    raise RuntimeError("receiver did not emit its JSON signal report")
                if not report.get("receiver_cleanup_verified"):
                    raise RuntimeError("receiver did not confirm stop cleanup without further speaker samples")
                stats = report["stats"]
                if stats["codec"].lower() != "audio/pcmu" or stats["sample_rate_hz"] != 8000 or stats["channels"] != 1 or stats["speaker"]["samples"] < 800 or stats["speaker"]["rms"] < 100 or stats["malformed_packets"]:
                    raise RuntimeError(f"decoded browser audio failed signal checks: {stats}")
                final_browser = wait_for_browser(
                    devtools,
                    lambda state: state.get("publishing") == "active" and state.get("packets", 0) > active.get("packets", 0) and state.get("codec", "").lower().startswith("audio/pcmu"),
                    "advancing browser audio sender statistics",
                )
                stopped = devtools.evaluate("document.querySelector('#stop').click(); true")
                del stopped
                closed = wait_for_browser(devtools, lambda state: state.get("publishing") == "stopped" and state.get("sessionDeleted"), "publisher cleanup")
                path = media_path_ready(compose, env, False)
                evidence.append({
                    "cycle": cycle,
                    "browser_permission": active["permission"],
                    "browser_connection": active["connection"],
                    "browser_ice_state": active["ice"],
                    "browser_outgoing_codec": final_browser["codec"],
                    "whip_session_resource_path": active["sessionResourcePath"],
                    "browser_outgoing_packets": final_browser["packets"],
                    "browser_outgoing_bytes": final_browser["bytes"],
                    "browser_packets_during_receiver_capture": final_browser["packets"] - active["packets"],
                    "browser_bytes_during_receiver_capture": final_browser["bytes"] - active["bytes"],
                    "receiver_codec": stats["codec"],
                    "receiver_sample_rate_hz": stats["sample_rate_hz"],
                    "receiver_packets": stats["receiver_packets"],
                    "receiver_bytes": stats["receiver_bytes"],
                    "malformed_packets": stats["malformed_packets"],
                    "sequence_loss": stats["sequence_loss"],
                    "decoded_samples": stats["speaker"]["samples"],
                    "decoded_audio_duration_seconds": stats["speaker"]["samples"] / stats["sample_rate_hz"],
                    "decoded_rms": stats["speaker"]["rms"],
                    "receiver_cleanup_verified": report["receiver_cleanup_verified"],
                    "session_deleted": closed["sessionDeleted"],
                    "mediamtx_path_ready_after_stop": path["ready"],
                })
            print(json.dumps({
                "input": "Chrome synthetic microphone device; not a physical microphone",
                "permission_denial_test": {"permission": denied["permission"], "error_reported": bool(denied["error"])},
                "whip_auth_failure_test": {"http_status": 401, "permission": rejected["permission"], "local_resources_released": rejected["sessionDeleted"]},
                "cors_preflight_http_status": cors_status,
                "whip_location_resolution": resource_checks,
                "media_path": "lab-talkback/TM-CAM-0004",
                "cycles": evidence,
            }, indent=2))
        finally:
            if devtools:
                try:
                    devtools.close()
                except OSError:
                    pass
            if browser and browser.poll() is None:
                browser.terminate()
                try:
                    browser.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    browser.kill()
                    browser.wait(timeout=5)
            if server:
                server.shutdown()
                server.server_close()
            if server_thread:
                server_thread.join(timeout=3)
            run(compose + ["down", "--remove-orphans"], env, timeout=45, capture=True)


def main():
    parser = argparse.ArgumentParser(description="Run Chrome synthetic-microphone push-to-talk validation through MediaMTX and Pion.")
    parser.add_argument("--chrome", help="Chrome/Chromium executable path")
    parser.add_argument("--cycles", type=int, default=7, help="talk/release intervals on one retained WHIP session")
    parser.add_argument("--hold-ms", type=int, default=250, help="hold after decoded audio is observed")
    args = parser.parse_args()
    if args.cycles < 5 or args.cycles > 10:
        parser.error("--cycles must be between 5 and 10")
    if args.hold_ms < 20 or args.hold_ms > 1000:
        parser.error("--hold-ms must be between 20 and 1000")
    chrome = chrome_binary(args.chrome)
    project = f"nexsutra-aud02b-{os.getpid()}"
    env = os.environ.copy()
    env["TALKBACK_PUBLISH_PASSWORD"] = secrets.token_hex(24)
    env["TALKBACK_READER_PASSWORD"] = secrets.token_hex(24)
    compose = ["docker", "compose", "-p", project, "-f", "docker-compose.talkback-poc.yml", "-f", "docker-compose.talkback-browser.yml"]
    for port, kind in ((PAGE_PORT, socket.SOCK_STREAM), (PUBLISH_PORT, socket.SOCK_STREAM), (ICE_PORT, socket.SOCK_DGRAM), (ICE_PORT, socket.SOCK_STREAM)):
        assert_port_available(port, kind)

    server = server_thread = browser = devtools = observer = None
    with tempfile.TemporaryDirectory(prefix="nexsutra-aud02b-chrome-") as profile:
        try:
            # The first uncached Go image build took 127.7 seconds in this lab.
            run(compose + ["--profile", "poc", "build", "camera-talkback-poc"], env, timeout=180)
            run(compose + ["up", "-d", "--wait", "mediamtx-talkback"], env, timeout=90)
            cors_status = verify_browser_cors()
            server = http.server.ThreadingHTTPServer(("127.0.0.1", PAGE_PORT), QuietHandler)
            server_thread = threading.Thread(target=server.serve_forever, daemon=True)
            server_thread.start()
            debug_port = socket.socket()
            debug_port.bind(("127.0.0.1", 0))
            port = debug_port.getsockname()[1]
            debug_port.close()
            command = [chrome, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--window-size=1024,1000", "--use-fake-device-for-media-stream", "--remote-allow-origins=http://localhost", "--autoplay-policy=no-user-gesture-required", f"--remote-debugging-port={port}", f"--user-data-dir={profile}", f"http://127.0.0.1:{PAGE_PORT}/"]
            if platform.system() == "Linux":
                command.insert(1, "--no-sandbox")
            browser = subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            devtools = DevTools(devtools_target(port, browser))
            devtools.command("Runtime.enable")
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline and not devtools.evaluate("document.readyState === 'complete' && !!window.__talkbackSnapshot"):
                time.sleep(0.1)
            resource_checks = devtools.evaluate(
                "(() => { const u = new URL(window.__talkbackResolveSessionURL('whip/session-check')); "
                "let rejected=false; try { window.__talkbackResolveSessionURL('http://example.invalid/x'); } catch (_) { rejected=true; } "
                "return {relativePath:u.pathname,crossOriginRejected:rejected}; })()"
            )
            if not resource_checks.get("crossOriginRejected") or not resource_checks.get("relativePath", "").endswith("/whip/session-check"):
                raise RuntimeError(f"WHIP Location URL checks failed: {resource_checks}")

            origin = f"http://127.0.0.1:{PAGE_PORT}"
            devtools.command("Browser.setPermission", {"origin": origin, "permission": {"name": "microphone"}, "setting": "denied"})
            devtools.evaluate("document.querySelector('#password').value='invalid'; document.querySelector('#start').click()")
            denied = wait_for_browser(devtools, lambda s: s["state"] == "ERROR" and s["permission"] == "denied", "permission denial", allow_error=True)
            devtools.command("Browser.setPermission", {"origin": origin, "permission": {"name": "microphone"}, "setting": "granted"})
            devtools.evaluate("document.querySelector('#password').value='invalid-disposable-credential'; document.querySelector('#start').click()")
            rejected = wait_for_browser(devtools, lambda s: s["state"] == "ERROR" and "HTTP 401" in s["error"], "WHIP authentication rejection", allow_error=True)
            if not rejected.get("localResourcesReleased"):
                raise RuntimeError("WHIP authentication failure left browser resources active")

            devtools.evaluate("document.querySelector('#password').value=" + json.dumps(env["TALKBACK_PUBLISH_PASSWORD"]) + "; window.__talkbackInitialize(); window.__talkbackStop()")
            cancelled = wait_browser_state(devtools, "IDLE", "release during initialization")
            time.sleep(0.3)
            if cancelled.get("trackEnabled"):
                raise RuntimeError("initialization cancellation left microphone track enabled")
            media_path_ready(compose, env, False)

            run(compose + ["stop", "mediamtx-talkback"], env, timeout=20, capture=True)
            devtools.evaluate("window.__talkbackInitialize()")
            unavailable = wait_browser_state(devtools, "ERROR", "MediaMTX unavailable", timeout=12)
            if not unavailable.get("error") or not unavailable.get("localResourcesReleased"):
                raise RuntimeError(f"MediaMTX outage was not visible and fail-closed: {unavailable}")
            run(compose + ["up", "-d", "--wait", "mediamtx-talkback"], env, timeout=90, capture=True)

            init_started = time.monotonic()
            devtools.evaluate("window.__talkbackInitialize()")
            ready = wait_browser_state(devtools, "READY", "connected persistent session")
            init_ms = round((time.monotonic() - init_started) * 1000, 2)
            if ready["connection"] != "connected" or ready["ice"] != "connected" or ready["trackEnabled"] or not ready["codec"].lower().startswith("audio/pcmu / 8000"):
                raise RuntimeError(f"persistent session did not reach muted PCMU READY state: {ready}")
            resource_path = ready["sessionResourcePath"]
            media_path_ready(compose, env, True)
            observer = SpeakerObserver(compose, env)
            idle = observer.wait(lambda _sample: True, "initial speaker observation", timeout=15)
            if idle["stats"]["codec"].lower() != "audio/pcmu" or idle["stats"]["sample_rate_hz"] != 8000 or (idle["stats"]["speaker"]["samples"] > 0 and snapshot_signal(idle) >= 100):
                raise RuntimeError(f"initial idle speaker was not silent PCMU/8000: {idle['stats']}")

            modes = [
                ("pointer", lambda: pointer_press(devtools), lambda: pointer_release(devtools), False, args.hold_ms),
                ("keyboard", lambda: keyboard_press(devtools), lambda: keyboard_release(devtools), False, args.hold_ms),
                ("rapid_duplicate", lambda: pointer_press(devtools), lambda: pointer_release(devtools), True, 40),
                ("touch_pointer", lambda: (devtools.evaluate("window.__talkbackTestPointer('pointerdown')"), False)[1], lambda: devtools.evaluate("window.__talkbackTestPointer('pointerup')"), False, args.hold_ms),
                ("pointer_cancel", lambda: pointer_press(devtools), lambda: (devtools.evaluate("window.__talkbackTestPointer('pointercancel')"), pointer_release(devtools)), False, args.hold_ms),
                ("window_blur", lambda: pointer_press(devtools), lambda: devtools.evaluate("window.dispatchEvent(new Event('blur'))"), False, args.hold_ms),
                ("visibility_hidden", lambda: keyboard_press(devtools), lambda: devtools.evaluate("Object.defineProperty(document,'hidden',{configurable:true,value:true}); document.dispatchEvent(new Event('visibilitychange')); delete document.hidden"), False, args.hold_ms),
            ]
            intervals = []
            for index in range(args.cycles):
                name, activation, release, duplicate, hold_ms = modes[index % len(modes)]
                evidence = talk_interval(devtools, observer, index + 1, activation, release, duplicate=duplicate, hold_ms=hold_ms)
                evidence["input_event"] = name
                intervals.append(evidence)
            idle_after = observer.latest()
            snapshot = browser_snapshot(devtools)
            last_interval = intervals[-1]
            silence_confirmed = last_interval["silent_window_confirmed"] or last_interval["no_new_decoded_samples_confirmed"]
            if snapshot["state"] != "READY" or snapshot["sessionResourcePath"] != resource_path or not silence_confirmed:
                raise RuntimeError(f"release did not leave the same session reusable and silent: {snapshot}, {idle_after}")

            pointer_press(devtools)
            observer.wait(lambda s: snapshot_signal(s) > 500, "signal before disconnect", after=observer.count())
            observer_exit = observer.stop_cleanly()
            observer = None
            devtools.evaluate("window.__talkbackStop()")
            stopped = wait_browser_state(devtools, "IDLE", "stop while TALKING")
            if not stopped["sessionDeleted"] or stopped["trackEnabled"]:
                raise RuntimeError(f"stop while TALKING failed to delete/mute: {stopped}")
            inactive_path = media_path_ready(compose, env, False)

            devtools.evaluate("window.__talkbackInitialize()")
            restarted = wait_browser_state(devtools, "READY", "reinitialize after cleanup")
            observer = SpeakerObserver(compose, env)
            observer.wait(lambda s: s["stats"]["speaker"]["window_samples"] >= 160, "reinitialized receiver")
            keyboard_press(devtools)
            observer.wait(lambda s: snapshot_signal(s) > 500, "audio after session reinitialization", after=observer.count())
            observer_track_exit = observer.stop_cleanly()
            observer = None
            devtools.evaluate("window.__talkbackEndTrack()")
            track_error = wait_browser_state(devtools, "ERROR", "unexpected microphone end")
            if not track_error["sessionDeleted"] or track_error["trackEnabled"]:
                raise RuntimeError(f"unexpected microphone end did not fail closed: {track_error}")
            track_path = media_path_ready(compose, env, False)

            devtools.evaluate("window.__talkbackInitialize()")
            final_ready = wait_browser_state(devtools, "READY", "final session reinitialization")
            observer = SpeakerObserver(compose, env)
            observer.wait(lambda s: s["stats"]["speaker"]["window_samples"] >= 160, "final receiver")
            pointer_press(devtools)
            observer.wait(lambda s: snapshot_signal(s) > 500, "audio before peer disconnect", after=observer.count())
            observer_peer_exit = observer.stop_cleanly()
            observer = None
            devtools.evaluate("window.__talkbackDisconnectPeer()")
            peer_error = wait_browser_state(devtools, "ERROR", "unexpected peer disconnection")
            if not peer_error["sessionDeleted"] or peer_error["trackEnabled"]:
                raise RuntimeError(f"peer disconnection did not fail closed: {peer_error}")
            peer_path = media_path_ready(compose, env, False)

            devtools.evaluate("window.__talkbackInitialize()")
            wait_browser_state(devtools, "READY", "pagehide lifecycle session")
            observer = SpeakerObserver(compose, env)
            observer.wait(lambda _sample: True, "pagehide observer", timeout=12)
            pointer_press(devtools)
            observer.wait(lambda s: snapshot_signal(s) > 500, "audio before pagehide", after=observer.count())
            devtools.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide'))")
            pagehide_state = wait_browser_state(devtools, "IDLE", "pagehide cleanup")
            if not pagehide_state["sessionDeleted"] or pagehide_state["trackEnabled"]:
                raise RuntimeError(f"pagehide did not clean up the active publisher: {pagehide_state}")
            observer_pagehide_exit = observer.stop_cleanly()
            observer = None
            pagehide_path = media_path_ready(compose, env, False)

            print(json.dumps({
                "input": "Chrome synthetic microphone; no physical microphone used",
                "architecture": "persistent WHIP per initialized session; MediaStreamTrack.enabled gates microphone audio; idle RTP is expected to carry silent PCMU",
                "microphone_permission_denied": {"state": denied["state"], "permission": denied["permission"], "error_visible": bool(denied["error"])},
                "wrong_publisher_credentials": {"state": rejected["state"], "http_401": "HTTP 401" in rejected["error"], "local_resources_released": rejected["localResourcesReleased"]},
                "release_during_initialization": {"state": cancelled["state"], "track_enabled": cancelled["trackEnabled"]},
                "mediamtx_unavailable": {"state": unavailable["state"], "error_visible": bool(unavailable["error"])},
                "cors_preflight_status": cors_status,
                "whip_location_checks": resource_checks,
                "session_initialization_upper_bound_ms": init_ms,
                "connection": ready["connection"], "ice": ready["ice"], "codec": ready["codec"],
                "whip_resource_retained_across_intervals": resource_path,
                "initial_idle_decoded_samples": idle["stats"]["speaker"]["samples"],
                "initial_idle_window_rms": round(snapshot_signal(idle), 2),
                "talk_intervals": intervals,
                "idle_after_talk_receiver_packets": idle_after["stats"]["receiver_packets"],
                "idle_after_talk_window_rms": round(snapshot_signal(idle_after), 2),
                "final_release_silence_evidence": {"silent_pcm_window": last_interval["silent_window_confirmed"], "no_new_pcm_samples": last_interval["no_new_decoded_samples_confirmed"]},
                "stop_while_talking": {"state": stopped["state"], "whip_deleted": stopped["sessionDeleted"], "mediamtx_ready": inactive_path["ready"], "observer_exit": observer_exit},
                "unexpected_microphone_end": {"state": track_error["state"], "whip_deleted": track_error["sessionDeleted"], "mediamtx_ready": track_path["ready"], "observer_exit": observer_track_exit},
                "unexpected_peer_disconnect": {"state": peer_error["state"], "whip_deleted": peer_error["sessionDeleted"], "mediamtx_ready": peer_path["ready"], "observer_exit": observer_peer_exit},
                "pagehide_while_talking": {"state": pagehide_state["state"], "whip_deleted": pagehide_state["sessionDeleted"], "mediamtx_ready": pagehide_path["ready"], "observer_exit": observer_pagehide_exit},
                "reinitialized_codec": final_ready["codec"],
            }, indent=2))
        finally:
            if observer:
                observer.stop_cleanly()
            if devtools:
                try:
                    devtools.close()
                except OSError:
                    pass
            if browser and browser.poll() is None:
                browser.terminate()
                try:
                    browser.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    browser.kill()
                    browser.wait(timeout=5)
            if server:
                server.shutdown()
                server.server_close()
            if server_thread:
                server_thread.join(timeout=3)
            run(compose + ["down", "--remove-orphans"], env, timeout=45, capture=True)


if __name__ == "__main__":
    main()
