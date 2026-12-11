#!/usr/bin/env python3
"""Browser-side H.264 acceptance checks on the disposable internal networks."""

from __future__ import annotations

import argparse
import base64
import http.server
import json
import os
import pathlib
import socket
import threading
import time
import urllib.error
import urllib.parse
import urllib.request


def wait_until(label, action, timeout=30, interval=0.25):
    deadline, last = time.monotonic() + timeout, None
    while time.monotonic() < deadline:
        try:
            last = action()
            if last:
                return last
        except Exception as exc:  # bounded retry for local service readiness
            last = str(exc)
        time.sleep(interval)
    raise TimeoutError(f"timed out waiting for {label}; last result={last!r}")


def basic_auth(username: str, password: str) -> str:
    return "Basic " + base64.b64encode(f"{username}:{password}".encode()).decode()


class BrowserPage(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"<!doctype html><meta charset=utf-8><title>H264 internal test</title>"
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_args):
        pass


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--evidence-dir", type=pathlib.Path, required=True)
    args = parser.parse_args()
    evidence = args.evidence_dir
    evidence.mkdir(parents=True, exist_ok=True)
    project = os.environ["H264_PROJECT"]
    secrets = {
        "camera_a": os.environ["H264_CAMERA_TOKEN_A"],
        "camera_b": os.environ["H264_CAMERA_TOKEN_B"],
        "control": os.environ["H264_CONTROL_TOKEN"],
        "viewer_user": os.environ["H264_VIEWER_USERNAME"],
        "viewer_password": os.environ["H264_VIEWER_PASSWORD"],
        "api_user": os.environ["H264_API_USERNAME"],
        "api_password": os.environ["H264_API_PASSWORD"],
    }
    origin = "http://127.0.0.1:18765"
    server_base = "http://webrtc:8095"
    mtx_api = "http://mediamtx:9997"
    whep_base = "http://mediamtx:8889"
    outcomes: dict[str, object] = {
        "project": project,
        "camera_profiles": {"h264-camera-a": "320x240@15", "h264-camera-b": "480x270@15"},
        "codec_target": "Constrained Baseline profile-level-id=42c01f; packetization-mode=1; no B-frames",
        "signaling_security": "explicit development-only WS on internal control network",
        "tests": {},
    }
    browser_server = http.server.ThreadingHTTPServer(("127.0.0.1", 18765), BrowserPage)
    browser_thread = threading.Thread(target=browser_server.serve_forever, daemon=True)
    browser_thread.start()
    contexts = []

    def request(url: str, *, method="GET", payload=None, auth=None):
        data = json.dumps(payload).encode() if payload is not None else None
        headers = {"Content-Type": "application/json"} if data is not None else {}
        if auth:
            headers["Authorization"] = auth
        req = urllib.request.Request(url, data=data, headers=headers, method=method)
        with urllib.request.urlopen(req, timeout=4) as response:
            body = response.read()
            return response.status, json.loads(body) if body else {}

    api_auth = basic_auth(secrets["api_user"], secrets["api_password"])
    viewer_auth = basic_auth(secrets["viewer_user"], secrets["viewer_password"])

    def path_ready(path: str) -> bool:
        url = mtx_api + "/v3/paths/get/" + urllib.parse.quote(path, safe="")
        try:
            _, body = request(url, auth=api_auth)
            return bool(body.get("ready"))
        except urllib.error.HTTPError as exc:
            if exc.code == 404:
                return False
            raise

    def camera_status(camera_id: str) -> dict:
        _, result = request(f"{server_base}/v1/cameras/{camera_id}/status", auth="Bearer " + secrets["control"])
        return result

    def camera_command(camera_id: str, command: str) -> dict:
        _, result = request(
            f"{server_base}/v1/cameras/{camera_id}/commands", method="POST",
            payload={"command": command, "request_id": project + "-" + str(time.monotonic_ns())},
            auth="Bearer " + secrets["control"],
        )
        return result

    js_setup = """
    async cfg => {
      const pc = new RTCPeerConnection({iceServers: []});
      const video = document.createElement('video');
      video.autoplay = true; video.muted = true; video.playsInline = true;
      document.body.appendChild(video);
      pc.addTransceiver('video', {direction: 'recvonly'});
      pc.ontrack = ev => { video.srcObject = ev.streams[0]; video.play().catch(() => {}); };
      const offer = await pc.createOffer(); await pc.setLocalDescription(offer);
      if (pc.iceGatheringState !== 'complete') await new Promise(resolve => {
        const timer = setTimeout(resolve, 10000);
        pc.addEventListener('icegatheringstatechange', () => {
          if (pc.iceGatheringState === 'complete') { clearTimeout(timer); resolve(); }
        });
      });
      const auth = 'Basic ' + btoa(cfg.user + ':' + cfg.password);
      const response = await fetch(cfg.url, {method:'POST',headers:{'Authorization':auth,'Content-Type':'application/sdp'},body:pc.localDescription.sdp});
      if (!response.ok) throw new Error('WHEP HTTP ' + response.status + ': ' + (await response.text()));
      const location = response.headers.get('Location');
      await pc.setRemoteDescription({type:'answer',sdp:await response.text()});
      window.__h264Viewer = {pc,video,location,auth}; return true;
    }
    """
    js_snapshot = """
    async () => {
      const v=window.__h264Viewer.video, stats=await window.__h264Viewer.pc.getStats();
      const inbound=[...stats.values()].find(s=>s.type==='inbound-rtp'&&(s.kind==='video'||s.mediaType==='video'));
      const codec=inbound?stats.get(inbound.codecId):null;
      return {width:v.videoWidth,height:v.videoHeight,time:v.currentTime,
        frames:v.getVideoPlaybackQuality?v.getVideoPlaybackQuality().totalVideoFrames:0,
        framesDecoded:inbound?.framesDecoded||0,bytesReceived:inbound?.bytesReceived||0,
        codec:codec?.mimeType||'',fmtp:codec?.sdpFmtpLine||'',connectionState:window.__h264Viewer.pc.connectionState};
    }
    """

    def start_viewer(browser, path: str, width: int, height: int):
        context = browser.new_context()
        page = context.new_page()
        page.goto(origin)
        page.evaluate(js_setup, {"url": f"{whep_base}/{path}/whep", "user": secrets["viewer_user"], "password": secrets["viewer_password"]})
        state = wait_until(path + " browser decoded frames", lambda: (
            lambda value: value if value["width"] == width and value["height"] == height and value["framesDecoded"] >= 8 and value["codec"].lower() == "video/h264" else False
        )(page.evaluate(js_snapshot)), timeout=45)
        contexts.append(context)
        return page, state, context

    def wait_for_advanced_frames(page, baseline: dict, label: str) -> dict:
        return wait_until(label, lambda: (
            lambda value: value if value["framesDecoded"] > baseline["framesDecoded"] else False
        )(page.evaluate(js_snapshot)), timeout=15)

    try:
        from playwright.sync_api import sync_playwright

        egress_probe_ip = os.environ["H264_EGRESS_PROBE_IP"]
        try:
            probe = socket.create_connection((egress_probe_ip, 80), timeout=2)
        except OSError as exc:
            outcomes["tests"]["separate_network_probe"] = {
                "sentinel_on_disjoint_network": "unreachable",
                "evidence_scope": "network separation only; not a general external-egress test",
                "error": type(exc).__name__,
            }
        else:
            probe.close()
            raise AssertionError("browser runner unexpectedly reached the sentinel on a disjoint network")

        wait_until("camera A signaling online", lambda: camera_status("h264-camera-a").get("state") == "online", timeout=45)
        wait_until("camera B signaling online", lambda: camera_status("h264-camera-b").get("state") == "online", timeout=25)
        camera_command("h264-camera-a", "start_stream")
        camera_command("h264-camera-b", "start_stream")
        wait_until("MediaMTX path A ready", lambda: path_ready("h264-camera-a"), timeout=45)
        wait_until("MediaMTX path B ready", lambda: path_ready("h264-camera-b"), timeout=45)

        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                channel="chrome", headless=True,
                args=["--autoplay-policy=no-user-gesture-required", "--disable-gpu", "--disable-dev-shm-usage"],
            )
            outcomes["browser"] = {"name": "Google Chrome", "version": browser.version}
            try:
                page_a, initial_a, context_a = start_viewer(browser, "h264-camera-a", 320, 240)
                page_b, initial_b, _ = start_viewer(browser, "h264-camera-b", 480, 270)
                advanced_a = wait_for_advanced_frames(page_a, initial_a, "camera A decoded frames advance")
                advanced_b = wait_for_advanced_frames(page_b, initial_b, "camera B decoded frames advance")
                outcomes["tests"]["two_publishers_browser_decode"] = {
                    "camera_a": {"initial": initial_a, "advanced": advanced_a},
                    "camera_b": {"initial": initial_b, "advanced": advanced_b},
                    "distinct_dimensions_confirm_no_cross_camera_contamination": advanced_a["width"] != advanced_b["width"],
                }
                for state in (advanced_a, advanced_b):
                    fmtp = state["fmtp"].lower()
                    compatible_profile = any(profile in fmtp for profile in ("profile-level-id=42c01f", "profile-level-id=42e01f"))
                    if "packetization-mode=1" not in fmtp or not compatible_profile:
                        raise AssertionError(f"browser negotiated incompatible H.264 parameters: {state}")

                context_a.close()
                contexts.remove(context_a)
                stopped = camera_command("h264-camera-a", "stop_stream")
                wait_until("path A removed after interruption", lambda: not path_ready("h264-camera-a"), timeout=15)
                camera_b_during_stop = wait_for_advanced_frames(page_b, advanced_b, "camera B keeps decoding while A is stopped")
                if not path_ready("h264-camera-b") or not camera_status("h264-camera-b").get("streaming"):
                    raise AssertionError("camera B lost its active MediaMTX path while camera A was stopped")
                assert_camera_b_identity(camera_b_during_stop)

                restarted = camera_command("h264-camera-a", "start_stream")
                wait_until("path A republished after recovery", lambda: path_ready("h264-camera-a"), timeout=45)
                recovered_page, recovered, _ = start_viewer(browser, "h264-camera-a", 320, 240)
                resumed = wait_for_advanced_frames(recovered_page, recovered, "camera A decodes after restart")
                if resumed["connectionState"] != "connected":
                    raise AssertionError(f"camera A browser was not connected after recovery: {resumed}")
                camera_b_after_recovery = wait_for_advanced_frames(page_b, camera_b_during_stop, "camera B keeps decoding after A recovery")
                if not path_ready("h264-camera-b") or not camera_status("h264-camera-b").get("streaming"):
                    raise AssertionError("camera B lost its active MediaMTX path during camera A recovery")
                assert_camera_b_identity(camera_b_after_recovery)
                outcomes["tests"]["interruption_recovery"] = {
                    "stop": stopped, "restart": restarted, "recovered": recovered, "advanced": resumed,
                    "camera_b_during_a_stop": camera_b_during_stop,
                    "camera_b_after_a_recovery": camera_b_after_recovery,
                    "camera_b_remained_connected": True,
                }
                outcomes["result"] = "PASS"
            finally:
                for context in contexts:
                    try:
                        context.close()
                    except Exception:
                        pass
                browser.close()
    except Exception as exc:
        outcomes["result"] = "FAIL"
        outcomes["error"] = f"{type(exc).__name__}: {exc}"
    finally:
        browser_server.shutdown()
        browser_thread.join(timeout=2)

    (evidence / "browser-result.json").write_text(json.dumps(outcomes, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(json.dumps(outcomes, indent=2, sort_keys=True))
    return 0 if outcomes.get("result") == "PASS" else 1


def assert_camera_b_identity(state: dict) -> None:
    if (state["width"] != 480 or state["height"] != 270 or state["codec"].lower() != "video/h264"
            or state["connectionState"] != "connected"):
        raise AssertionError(f"camera B switched streams or lost H.264 decode: {state}")


if __name__ == "__main__":
    raise SystemExit(main())
