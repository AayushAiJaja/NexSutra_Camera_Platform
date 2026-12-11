"""End-to-end smoke test for the middleware-authorized Docker WebRTC camera."""
import json
import os
from pathlib import Path
import sys
import time

root = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(root / "virtual-devices/.test-deps"))
from playwright.sync_api import sync_playwright

with sync_playwright() as playwright:
    context = playwright.chromium.launch_persistent_context(
        "/private/tmp/techmind-webrtc-browser-profile",
        channel="chrome",
        headless=True,
        viewport={"width": 1280, "height": 1000},
        args=["--autoplay-policy=no-user-gesture-required"],
    )
    try:
        page = context.pages[0]
        errors, requests = [], []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.on("request", lambda request: requests.append(request.url))
        page.goto("http://localhost:18080/TechMind_Subscriber_Portal.html", wait_until="networkidle", timeout=20000)
        select = page.locator("#cpeSelect:not([disabled])")
        select.wait_for(timeout=15000)
        values = select.locator("option").evaluate_all("options => options.map(option => option.value)")
        if "TM-SUB-0003" not in values:
            raise AssertionError(f"demo camera subscriber is not available in portal accounts: {values}")
        select.select_option("TM-SUB-0003")
        page.locator("#cameraSection").wait_for(state="visible", timeout=15000)
        assignments = page.evaluate("""async () => window.TechMindMiddlewareAPI.listDemoSubscriberCameras("TM-SUB-0003")""")
        pion_camera = next((item["camera"] for item in assignments if item.get("camera", {}).get("camera_id") == "TM-CAM-0004"), None)
        if pion_camera is None:
            raise AssertionError(f"TM-CAM-0004 Pion camera is not assigned to TM-SUB-0003: {assignments}")
        camera_card = page.locator("#cameraList .card").filter(has_text=pion_camera.get("display_name", ""))
        camera_card.get_by_role("button", name="View Camera", exact=True).wait_for(timeout=10000)
        camera_card.get_by_role("button", name="View Camera", exact=True).click()
        page.locator("#cameraDialog[open]").wait_for()
        page.get_by_role("button", name="Start live video").click()
        frame = page.locator("#cameraPlayer iframe").element_handle().content_frame()
        frame.wait_for_function("document.querySelector('video')?.videoWidth > 0", timeout=30000)
        frame.locator("video").evaluate("video => video.play()")
        first = frame.locator("video").evaluate("video => ({time: video.currentTime, frames: video.getVideoPlaybackQuality().totalVideoFrames, width: video.videoWidth, height: video.videoHeight})")
        page.wait_for_timeout(2500)
        later = frame.locator("video").evaluate("video => ({time: video.currentTime, frames: video.getVideoPlaybackQuality().totalVideoFrames})")
        if later["time"] <= first["time"] + 1 or later["frames"] <= first["frames"]:
            raise AssertionError({"first": first, "later": later})
        assert any("/api/v1/cameras/TM-CAM-0004/media-sessions" in url for url in requests), requests
        assert any(":8889/tmcam-virtual" in url for url in requests), requests
        assert not any(":7557/" in url or ":7547/" in url or ":8554/" in url or url.startswith("rtsp://") for url in requests), requests
        assert not errors, errors
        print(json.dumps({"browserPlayback": "PASSED", "camera": "TM-CAM-0004", "firstFrame": first, "laterFrame": later, "pageErrors": errors}))
        # Optional hold keeps the actual producer active for manual resource
        # sampling; ordinary smoke runs remain short and deterministic.
        time.sleep(max(0, int(os.environ.get("CAMERA_TEST_HOLD_SECONDS", "0"))))
    finally:
        context.close()
