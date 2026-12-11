"""Repeat start/stop commands and verify runtime/MediaMTX cleanup."""
import json
from pathlib import Path
import sys
import time
import urllib.request

root = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(root / "virtual-devices/.test-deps"))
from playwright.sync_api import sync_playwright

subscriber_id = "TM-SUB-0003"
camera_id = "TM-CAM-0004"
cycles = 20


def media_path_state(path):
    with urllib.request.urlopen("http://127.0.0.1:9997/v3/paths/list", timeout=5) as response:
        body = json.load(response)
    return next((item for item in body.get("items", []) if item.get("name") == path), None)


with sync_playwright() as playwright:
    browser = playwright.chromium.launch(channel="chrome", headless=True)
    page = browser.new_page()
    try:
        page.goto("http://localhost:18080/TechMind_Subscriber_Portal.html", wait_until="networkidle", timeout=20000)
        page.locator("#cpeSelect:not([disabled])").wait_for(timeout=15000)
        page.select_option("#cpeSelect", subscriber_id)
        for index in range(cycles):
            start = page.evaluate("async ({subscriber, camera}) => window.TechMindMiddlewareAPI.sendCameraCommand(subscriber, camera, 'start_stream')", {"subscriber": subscriber_id, "camera": camera_id})
            if not start.get("success") or not start.get("payload", {}).get("streaming"):
                raise AssertionError({"cycle": index + 1, "phase": "start", "result": start})
            deadline = time.monotonic() + 5
            runtime = {}
            while time.monotonic() < deadline:
                runtime = page.evaluate("async ({subscriber, camera}) => window.TechMindMiddlewareAPI.getCameraRuntime(subscriber, camera)", {"subscriber": subscriber_id, "camera": camera_id})
                if runtime.get("video_packets_received", 0) >= 1 and runtime.get("audio_packets_received", 0) >= 1:
                    break
                time.sleep(0.1)
            if runtime.get("video_packets_received", 0) < 1 or runtime.get("audio_packets_received", 0) < 1:
                raise AssertionError({"cycle": index + 1, "phase": "media reception", "runtime": runtime})
            deadline = time.monotonic() + 5
            path = None
            while time.monotonic() < deadline:
                path = media_path_state("tmcam-virtual")
                tracks = set(path.get("tracks", [])) if path else set()
                if path and path.get("ready") and {"VP8", "G711"}.issubset(tracks):
                    break
                time.sleep(0.1)
            if not path or not path.get("ready") or not {"VP8", "G711"}.issubset(set(path.get("tracks", []))):
                raise AssertionError({"cycle": index + 1, "phase": "MediaMTX audio/video ingress", "path": path})
            stop = page.evaluate("async ({subscriber, camera}) => window.TechMindMiddlewareAPI.sendCameraCommand(subscriber, camera, 'stop_stream')", {"subscriber": subscriber_id, "camera": camera_id})
            if not stop.get("success") or stop.get("payload", {}).get("streaming"):
                raise AssertionError({"cycle": index + 1, "phase": "stop", "result": stop})
            path = media_path_state("tmcam-virtual")
            if path and (path.get("ready") or path.get("online") or path.get("source") is not None):
                raise AssertionError({"cycle": index + 1, "phase": "WHIP cleanup", "message": "MediaMTX retained an active virtual-camera publisher"})
        print(json.dumps({"lifecycle": "PASSED", "cycles": cycles, "mediaMTXTracks": ["VP8 video", "G711/PCMU audio"], "orphaned_publishers": 0}))
    finally:
        browser.close()
