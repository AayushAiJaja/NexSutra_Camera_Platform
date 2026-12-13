#!/usr/bin/env python3
"""Full isolated two-camera acceptance for CAM-ODM-EMU-01B.2B."""

from __future__ import annotations

import argparse
import base64
import json
import os
import pathlib
import sys
import time
import urllib.error
import urllib.request

from playwright.sync_api import sync_playwright

sys.path.insert(0, "/opt/camera-h264-test")
from camera_acceptance_commands import CommandResultError, publisher_timeout_result, validate_command_result


def wait_until(label, action, timeout=45, interval=0.25):
    deadline = time.monotonic() + timeout
    last_error = None
    while time.monotonic() < deadline:
        try:
            result = action()
            if result:
                return result
        except Exception as exc:
            last_error = f"{type(exc).__name__}: {str(exc)[:200]}"
        time.sleep(interval)
    raise TimeoutError(f"timed out waiting for {label}; last error={last_error or 'not ready'}")


def api_request(url: str, *, method="GET", payload=None, raw_body=None, headers=None):
    body = raw_body if raw_body is not None else (json.dumps(payload).encode() if payload is not None else None)
    request_headers = {"Accept": "application/json"}
    if body is not None:
        request_headers["Content-Type"] = "application/json"
    request_headers.update(headers or {})
    request = urllib.request.Request(url, data=body, headers=request_headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=5) as response:
            raw = response.read()
            try:
                return response.status, json.loads(raw) if raw else {}
            except json.JSONDecodeError:
                return response.status, {}
    except urllib.error.HTTPError as exc:
        return exc.code, {}


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--evidence-dir", type=pathlib.Path, required=True)
    args = parser.parse_args()
    evidence = args.evidence_dir
    evidence.mkdir(parents=True, exist_ok=True)
    platform, media = "https://platform.test:8443", "https://media.test:8443"
    signaling = "http://camera-webrtc-server:8095"
    operator, control = os.environ["ODM_EMU_OPERATOR_TOKEN"], os.environ["ODM_EMU_CONTROL_TOKEN"]
    api_user, api_password = os.environ["ODM_EMU_API_USERNAME"], os.environ["ODM_EMU_API_PASSWORD"]
    fixtures = {"odm-camera-a": "odm-fixture-a", "odm-camera-b": "odm-fixture-b"}
    specs = {
        "odm-camera-a": {"profile": "camprof_odm_emu_a", "path": "odm-camera-a", "width": 320, "height": 240},
        "odm-camera-b": {"profile": "camprof_odm_emu_b", "path": "odm-camera-b", "width": 480, "height": 270},
    }
    checks: dict[str, object] = {}
    command_results: list[dict[str, object]] = []
    latest_commands: dict[str, dict[str, object]] = {}
    initial_video_packet_counts: dict[str, int] = {}

    def req(url, expected=200, **kwargs):
        status, payload = api_request(url, **kwargs)
        if status != expected:
            raise AssertionError(f"unexpected HTTP status {status}, expected {expected}")
        return payload

    def command(camera, name):
        request_id = f"b2b-{camera}-{name}-{time.monotonic_ns()}"
        status, payload = api_request(f"{platform}/internal/lab/cameras/{camera}/commands", method="POST",
                   payload={"command": name, "request_id": request_id},
                   headers={"Authorization": "Bearer " + operator})
        try:
            record = validate_command_result(camera, name, request_id, status, payload)
            command_results.append(record)
            latest_commands[camera] = record
            (evidence / "command-results.json").write_text(json.dumps(command_results, indent=2, sort_keys=True) + "\n")
            return payload
        except CommandResultError as exc:
            command_results.append(exc.result)
            latest_commands[camera] = exc.result
            (evidence / "command-results.json").write_text(json.dumps(command_results, indent=2, sort_keys=True) + "\n")
            capture_diagnostics(camera, exc.result)
            raise

    def signaling_status(camera):
        return req(f"{signaling}/v1/cameras/{camera}/status", 200,
                   headers={"Authorization": "Bearer " + control})

    def issue_grant(camera):
        spec = specs[camera]
        status, grant = api_request(f"{platform}/api/v1/cameras/{camera}/media-sessions", method="POST",
            payload={"profile_id": spec["profile"]}, headers={"X-Camera-Dev-Fixture": fixtures[camera]})
        if status != 201 or not grant.get("media_credential") or not grant.get("session_id"):
            raise AssertionError(f"platform media-session grant failed for {camera} with HTTP {status}")
        all_grants[camera].append(grant)
        return grant

    def revoke(camera, grant):
        session_id = grant["session_id"]
        if session_id in revoked_sessions:
            return 204
        status = api_request(f"{platform}/api/v1/media-sessions/{session_id}", method="DELETE",
                             headers={"X-Camera-Dev-Fixture": fixtures[camera]})[0]
        if status in (204, 404):
            revoked_sessions.add(session_id)
        return status

    def media_sessions():
        authorization = base64.b64encode(f"{api_user}:{api_password}".encode()).decode()
        items, expected_count, page_count = [], None, None
        for page in range(10):
            status, payload = api_request(f"http://mediamtx:9997/v3/webrtcsessions/list?page={page}&itemsPerPage=100",
                headers={"Authorization": "Basic " + authorization})
            if status != 200 or not isinstance(payload.get("items"), list):
                raise AssertionError(f"MediaMTX administrative session listing failed with HTTP {status}")
            if expected_count is None:
                expected_count, page_count = payload.get("itemCount"), payload.get("pageCount")
                if not isinstance(expected_count, int) or not isinstance(page_count, int) or page_count < 0 or page_count > 10:
                    raise AssertionError("MediaMTX returned invalid WebRTC session pagination metadata")
                if expected_count == 0:
                    if payload["items"] or page_count not in (0, 1):
                        raise AssertionError("MediaMTX returned inconsistent empty WebRTC session pagination")
                    return []
                if page_count < 1:
                    raise AssertionError("MediaMTX returned no pages for active WebRTC sessions")
            elif payload.get("itemCount") != expected_count or payload.get("pageCount") != page_count:
                raise AssertionError("MediaMTX WebRTC session list changed during bounded enumeration")
            items.extend(payload["items"])
            if page + 1 >= page_count:
                break
        if len(items) != expected_count:
            raise AssertionError("MediaMTX WebRTC session list is incomplete")
        return items

    def safe_fields(source, keys):
        return {key: source.get(key) for key in keys if isinstance(source, dict) and key in source}

    def capture_diagnostics(camera, terminal):
        """Write only bounded status/counter and publisher inventory fields."""
        diagnostic = {"camera_id": camera, "terminal_result": terminal}
        try:
            lab = req(f"{platform}/internal/lab/cameras/{camera}/status",
                      headers={"Authorization": "Bearer " + operator})
            diagnostic["device"] = safe_fields(lab, ("camera_id", "device_connectivity", "heartbeat_freshness",
                                                        "streaming", "stream_state", "stream_error", "last_seen_at"))
        except Exception as exc:
            diagnostic["device_error"] = type(exc).__name__
        try:
            status = signaling_status(camera)
            diagnostic["signaling"] = safe_fields(status, ("camera_id", "state", "streaming", "stream_state",
                "stream_error", "video_packets_received", "audio_packets_received", "connected_at", "last_seen_at"))
        except Exception as exc:
            diagnostic["signaling_error"] = type(exc).__name__
        try:
            diagnostic["publisher_inventory"] = [safe_fields(item, ("path", "state")) for item in media_sessions()]
        except Exception as exc:
            diagnostic["publisher_inventory_error"] = type(exc).__name__
        diagnostic["captured_at_monotonic_ns"] = time.monotonic_ns()
        (evidence / "runtime-diagnostics.json").write_text(json.dumps(diagnostic, indent=2, sort_keys=True) + "\n")

    def media_session_present(path, state):
        return any(item.get("path") == path and item.get("state") == state for item in media_sessions())

    def reader_present(path):
        return media_session_present(path, "read")

    def publisher_present(path):
        return media_session_present(path, "publish")

    wait_until("platform HTTPS readiness", lambda: api_request(platform + "/readyz")[0] == 200)
    for camera in specs:
        wait_until(f"{camera} HTTPS enrollment heartbeat", lambda: req(
            f"{platform}/internal/lab/cameras/{camera}/status", headers={"Authorization": "Bearer " + operator}
        ).get("device_connectivity") == "ONLINE")
        wait_until(f"{camera} authenticated WSS session", lambda: signaling_status(camera).get("state") == "online")
        for name in ("get_status", "get_capabilities"):
            if not command(camera, name):
                raise AssertionError(f"empty {name} response from {camera}")
        status = signaling_status(camera)
        packet_count = status.get("video_packets_received")
        if not isinstance(packet_count, int) or isinstance(packet_count, bool) or packet_count < 0:
            raise AssertionError(f"{camera} signaling status returned an invalid initial video packet counter")
        initial_video_packet_counts[camera] = packet_count
        command(camera, "start_stream")
    for camera, spec in specs.items():
        try:
            wait_until(f"{camera} active MediaMTX publisher session", lambda path=spec["path"]: publisher_present(path), timeout=20)
        except TimeoutError as exc:
            capture_diagnostics(camera, publisher_timeout_result(camera, latest_commands.get(camera, {}), str(exc)))
            raise
    checks["independent_enrollment_wss_and_control"] = "PASS"

    # Anonymous and cross-camera grant attempts must be denied by the platform-backed callback.
    for camera, spec in specs.items():
        status, _ = api_request(f"{media}/{spec['path']}/whep", method="POST", raw_body=b"v=0\r\n",
                                headers={"Content-Type": "application/sdp"})
        if status != 401:
            raise AssertionError(f"anonymous WHEP for {camera} returned HTTP {status}, expected 401")
        basic = base64.b64encode(f"{api_user}:{api_password}".encode()).decode()
        status, _ = api_request(f"{media}/{spec['path']}/whep", method="POST", raw_body=b"v=0\r\n",
                                headers={"Authorization": "Basic " + basic, "Content-Type": "application/sdp"})
        if status != 401:
            raise AssertionError(f"MediaMTX API Basic credentials authorized {camera} playback with HTTP {status}")
    checks["anonymous_whep_401_both_paths"] = "PASS"
    checks["mediamtx_basic_auth_not_accepted_for_playback"] = "PASS"

    setup_js = """async cfg => {
      const pc=new RTCPeerConnection({iceServers:[]}), video=document.createElement('video');
      video.autoplay=true;video.muted=true;video.playsInline=true;document.body.appendChild(video);
      pc.addTransceiver('video',{direction:'recvonly'});
      pc.ontrack=ev=>{video.srcObject=ev.streams[0];video.play().catch(()=>{});};
      const offer=await pc.createOffer();await pc.setLocalDescription(offer);
      if(pc.iceGatheringState!=='complete') await new Promise(resolve=>{
        const timer=setTimeout(resolve,10000);pc.addEventListener('icegatheringstatechange',()=>{
          if(pc.iceGatheringState==='complete'){clearTimeout(timer);resolve();}});});
      const response=await fetch(cfg.url,{method:'POST',headers:{'Authorization':'Bearer '+cfg.credential,'Content-Type':'application/sdp'},body:pc.localDescription.sdp});
      if(!response.ok) throw new Error('authorized WHEP request rejected');
      const location=response.headers.get('Location');
      await pc.setRemoteDescription({type:'answer',sdp:await response.text()});
      window.__odmViewer={pc,video,location,credential:cfg.credential};return true;
    }"""
    snapshot_js = """async () => {const v=window.__odmViewer.video,s=await window.__odmViewer.pc.getStats();
      const i=[...s.values()].find(x=>x.type==='inbound-rtp'&&(x.kind==='video'||x.mediaType==='video'));
      const c=i?s.get(i.codecId):null;const t=v.srcObject?.getVideoTracks()?.[0];
      return {width:v.videoWidth,height:v.videoHeight,time:v.currentTime,
        frames:v.getVideoPlaybackQuality?v.getVideoPlaybackQuality().totalVideoFrames:0,
        framesDecoded:i?.framesDecoded||0,bytesReceived:i?.bytesReceived||0,codec:c?.mimeType||'',
        state:window.__odmViewer.pc.connectionState,trackState:t?.readyState||'missing'};}"""

    outcomes: dict[str, object] = {
        "topology": "isolated internal Compose networks; no published ports; per-camera WSS proxies",
        "profiles": {"odm-camera-a": "generic-linux", "odm-camera-b": "illustrative reference profile"},
        "checks": checks,
    }
    grants = {}
    all_grants = {camera: [] for camera in specs}
    revoked_sessions: set[str] = set()
    pages = {}
    contexts = {}
    browser = None
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(headless=True, channel="chrome", args=["--no-sandbox"])
            for camera, spec in specs.items():
                grants[camera] = issue_grant(camera)
                context = browser.new_context(ignore_https_errors=False)
                contexts[camera] = context
                page = context.new_page()
                pages[camera] = page
                page.goto(platform + "/", wait_until="domcontentloaded", timeout=15000)
                page.evaluate(setup_js, {"url": f"{media}/{spec['path']}/whep", "credential": grants[camera]["media_credential"]})
                wait_until(f"{camera} decoded H.264 dimensions/frames", lambda: (lambda s: s if
                    s["width"] == spec["width"] and s["height"] == spec["height"] and s["framesDecoded"] >= 10 and
                    s["codec"].lower() == "video/h264" and s["state"] == "connected" else False)(page.evaluate(snapshot_js)), timeout=60)
            for camera, spec in specs.items():
                wait_until(f"{camera} active MediaMTX reader session", lambda path=spec["path"]: reader_present(path), timeout=15)
            for camera in specs:
                wrong_camera = "odm-camera-b" if camera == "odm-camera-a" else "odm-camera-a"
                status, _ = api_request(f"{media}/{specs[wrong_camera]['path']}/whep", method="POST", raw_body=b"v=0\r\n",
                    headers={"Authorization": "Bearer " + grants[camera]["media_credential"], "Content-Type": "application/sdp"})
                if status != 401:
                    raise AssertionError(f"{camera} grant authorized {wrong_camera} WHEP with HTTP {status}")
            for camera in specs:
                page = pages[camera]
                prior = page.evaluate(snapshot_js)["framesDecoded"]
                wait_until(f"{camera} concurrent frame advance", lambda p=page, n=prior: p.evaluate(snapshot_js)["framesDecoded"] > n)
            rtp_counters = {}
            for camera in specs:
                final_packets = wait_until(
                    f"{camera} advancing signaling video packet counter",
                    lambda c=camera: (
                        lambda value: value if isinstance(value, int) and not isinstance(value, bool)
                        and value > initial_video_packet_counts[c] else False
                    )(signaling_status(camera).get("video_packets_received")),
                )
                rtp_counters[camera] = {
                    "initial_video_packets_received": initial_video_packet_counts[camera],
                    "final_video_packets_received": final_packets,
                    "advanced": True,
                }
            checks["gate_a_two_camera_h264_browser_playback"] = {
                "result": "PASS", "cameras": {
                    c: {"path": specs[c]["path"], "grant_isolated": True,
                        "resolution": f"{pages[c].evaluate(snapshot_js)['width']}x{pages[c].evaluate(snapshot_js)['height']}",
                        "codec": "video/H264", "decoded_frames": pages[c].evaluate(snapshot_js)["framesDecoded"]}
                    for c in specs},
                "rtp_counters": rtp_counters,
            }

            # Keep A actively decoding while revoking its platform-issued grant.
            if revoke("odm-camera-a", grants["odm-camera-a"]) != 204:
                raise AssertionError("platform did not revoke Camera A grant")
            wait_until("active Camera A reader termination after revocation", lambda:
                not reader_present("odm-camera-a"), timeout=12)
            revoked_status, _ = api_request(f"{media}/odm-camera-a/whep", method="POST", raw_body=b"v=0\r\n",
                headers={"Authorization": "Bearer " + grants["odm-camera-a"]["media_credential"], "Content-Type": "application/sdp"})
            if revoked_status != 401:
                raise AssertionError(f"revoked Camera A grant reconnect returned HTTP {revoked_status}")
            b_before = pages["odm-camera-b"].evaluate(snapshot_js)["framesDecoded"]
            wait_until("Camera B continues after A grant revocation", lambda:
                pages["odm-camera-b"].evaluate(snapshot_js)["framesDecoded"] > b_before, timeout=15)
            if not reader_present("odm-camera-b"):
                raise AssertionError("Camera B's independent MediaMTX reader ended after A revocation")
            checks["gate_b_active_revocation_and_camera_b_continuity"] = {"result": "PASS", "reader_terminated": True,
                "revoked_reconnect_http": revoked_status, "camera_b_advanced": True, "bounded_seconds": 12}

            # Camera A stop/restart must not interrupt B's continuously decoding browser.
            if revoke("odm-camera-b", grants["odm-camera-b"]) != 204:
                raise AssertionError("could not cleanly revoke Camera B grant before restart isolation")
            wait_until("Camera B reader termination for isolated restart phase", lambda:
                not reader_present("odm-camera-b"), timeout=12)
            contexts["odm-camera-b"].close()
            del contexts["odm-camera-b"]
            del pages["odm-camera-b"]
            grant_b = issue_grant("odm-camera-b")
            context_b = browser.new_context(ignore_https_errors=False)
            contexts["odm-camera-b"], grants["odm-camera-b"] = context_b, grant_b
            page_b = context_b.new_page(); pages["odm-camera-b"] = page_b
            page_b.goto(platform + "/", wait_until="domcontentloaded", timeout=15000)
            page_b.evaluate(setup_js, {"url": f"{media}/odm-camera-b/whep", "credential": grant_b["media_credential"]})
            wait_until("Camera B restarted baseline browser decode", lambda: page_b.evaluate(snapshot_js)["framesDecoded"] >= 10, timeout=60)
            contexts["odm-camera-a"].close()
            if revoke("odm-camera-a", grants["odm-camera-a"]) not in (204, 404):
                raise AssertionError("failed to release Camera A grant before restart baseline")
            grant_a = issue_grant("odm-camera-a")
            context_a = browser.new_context(ignore_https_errors=False)
            contexts["odm-camera-a"], grants["odm-camera-a"] = context_a, grant_a
            page_a = context_a.new_page(); pages["odm-camera-a"] = page_a
            page_a.goto(platform + "/", wait_until="domcontentloaded", timeout=15000)
            page_a.evaluate(setup_js, {"url": f"{media}/odm-camera-a/whep", "credential": grant_a["media_credential"]})
            wait_until("Camera A restart baseline browser decode", lambda: page_a.evaluate(snapshot_js)["framesDecoded"] >= 10, timeout=60)
            b_before_stop = page_b.evaluate(snapshot_js)["framesDecoded"]
            command("odm-camera-a", "stop_stream")
            wait_until("Camera A stream stopped", lambda: signaling_status("odm-camera-a").get("streaming") is False, timeout=20)
            wait_until("Camera A MediaMTX publisher stopped", lambda: not publisher_present("odm-camera-a"), timeout=15)
            if not publisher_present("odm-camera-b"):
                raise AssertionError("Camera A stream stop terminated Camera B's MediaMTX publisher")
            b_during = wait_until("Camera B frames advance while A stopped", lambda:
                (lambda s: s if s["framesDecoded"] > b_before_stop else False)(page_b.evaluate(snapshot_js)), timeout=20)
            wait_until("Camera A browser reader ends on stream stop", lambda:
                not reader_present("odm-camera-a"), timeout=15)
            if not reader_present("odm-camera-b"):
                raise AssertionError("Camera A stream stop terminated Camera B's MediaMTX reader")
            context_a.close()
            if revoke("odm-camera-a", grants["odm-camera-a"]) not in (204, 404):
                raise AssertionError("failed to release Camera A grant after stream stop")
            command("odm-camera-a", "start_stream")
            wait_until("Camera A stream restarted", lambda: signaling_status("odm-camera-a").get("streaming") is True, timeout=30)
            wait_until("Camera A MediaMTX publisher restarted", lambda: publisher_present("odm-camera-a"), timeout=30)
            grant_a = issue_grant("odm-camera-a")
            context_a = browser.new_context(ignore_https_errors=False)
            contexts["odm-camera-a"], grants["odm-camera-a"] = context_a, grant_a
            page_a = context_a.new_page(); pages["odm-camera-a"] = page_a
            page_a.goto(platform + "/", wait_until="domcontentloaded", timeout=15000)
            page_a.evaluate(setup_js, {"url": f"{media}/odm-camera-a/whep", "credential": grant_a["media_credential"]})
            wait_until("Camera A decodes after restart", lambda: page_a.evaluate(snapshot_js)["framesDecoded"] >= 10, timeout=60)
            b_before = page_b.evaluate(snapshot_js)["framesDecoded"]
            wait_until("Camera B remains decoding after Camera A restart", lambda: page_b.evaluate(snapshot_js)["framesDecoded"] > b_before, timeout=15)
            checks["gate_c_camera_a_restart_isolated_from_b"] = {"result": "PASS", "a_resumed": True,
                "b_advanced_during_stop": b_during["framesDecoded"] > b_before_stop, "b_advanced_after_restart": True}

            # Host runner restarts only A's isolated WSS proxy after this barrier.
            (evidence / "wss-interrupt.request").write_text("ready\n", encoding="utf-8")
            wait_until("host completed Camera A WSS proxy interruption", lambda: (evidence / "wss-interrupt.done").exists(), timeout=75)
            wait_until("Camera A authenticated WSS reconnect", lambda: signaling_status("odm-camera-a").get("state") == "online", timeout=45)
            wait_until("Camera B WSS remains operational", lambda: signaling_status("odm-camera-b").get("state") == "online", timeout=15)
            command("odm-camera-a", "get_status")
            command("odm-camera-a", "start_stream")
            wait_until("Camera A control after WSS reconnect", lambda: signaling_status("odm-camera-a").get("streaming") is True, timeout=30)
            wait_until("Camera A publisher after WSS reconnect", lambda: publisher_present("odm-camera-a"), timeout=30)
            if not publisher_present("odm-camera-b"):
                raise AssertionError("Camera A WSS interruption ended Camera B's publisher")
            # The interrupted Pion session is replaced, so bind a fresh grant and verify decoded recovery.
            contexts["odm-camera-a"].close()
            if revoke("odm-camera-a", grants["odm-camera-a"]) not in (204, 404):
                raise AssertionError("failed to release Camera A playback before WSS recovery check")
            grant_a = issue_grant("odm-camera-a")
            context_a = browser.new_context(ignore_https_errors=False)
            contexts["odm-camera-a"], grants["odm-camera-a"] = context_a, grant_a
            page_a = context_a.new_page(); pages["odm-camera-a"] = page_a
            page_a.goto(platform + "/", wait_until="domcontentloaded", timeout=15000)
            page_a.evaluate(setup_js, {"url": f"{media}/odm-camera-a/whep", "credential": grant_a["media_credential"]})
            wait_until("Camera A browser frames after WSS recovery", lambda: page_a.evaluate(snapshot_js)["framesDecoded"] >= 10, timeout=60)
            b_before = page_b.evaluate(snapshot_js)["framesDecoded"]
            wait_until("Camera B continues through A WSS interruption", lambda: page_b.evaluate(snapshot_js)["framesDecoded"] > b_before, timeout=15)
            checks["gate_d_camera_a_wss_reconnect"] = {"result": "PASS", "a_reconnected": True,
                "post_reconnect_command": "PASS", "b_operational": True}

            # Stop both mock encoders through their device commands before browser teardown.
            command("odm-camera-a", "stop_stream")
            command("odm-camera-b", "stop_stream")
            wait_until("both agent stream states stopped", lambda:
                signaling_status("odm-camera-a").get("streaming") is False and
                signaling_status("odm-camera-b").get("streaming") is False, timeout=30)
            wait_until("both active media readers ended after stop", lambda:
                not reader_present("odm-camera-a") and not reader_present("odm-camera-b"), timeout=15)
            checks["both_active_readers_terminated_on_stream_stop"] = "PASS"
            wait_until("both MediaMTX publishers ended after stop", lambda:
                not publisher_present("odm-camera-a") and not publisher_present("odm-camera-b"), timeout=15)
            checks["both_publishers_terminated_on_stream_stop"] = "PASS"
            for camera in list(grants):
                # Active WHEP readers are explicitly terminated by the same platform grant mechanism.
                for grant in all_grants[camera]:
                    if revoke(camera, grant) not in (204, 404):
                        raise AssertionError(f"failed to revoke final grant for {camera}")
            if len(revoked_sessions) != sum(len(items) for items in all_grants.values()):
                raise AssertionError("one or more issued media grants were not revoked")
            checks["streams_stopped_and_grants_revoked_before_agent_shutdown"] = "PASS"
            checks["all_issued_media_grants_revoked"] = {"result": "PASS", "session_count": len(revoked_sessions)}
            outcomes["checks"] = checks
            (evidence / "full-acceptance.json").write_text(json.dumps(outcomes, indent=2, sort_keys=True) + "\n", encoding="utf-8")
            browser.close()
            browser = None
    finally:
        for camera, items in all_grants.items():
            for grant in items:
                try:
                    revoke(camera, grant)
                except Exception:
                    pass
        if browser:
            try:
                browser.close()
            except Exception:
                pass
        for context in contexts.values():
            try:
                context.close()
            except Exception:
                pass
    print(json.dumps({"result": "PASS", "evidence": str(evidence / "full-acceptance.json"), "checks": list(checks)}, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
