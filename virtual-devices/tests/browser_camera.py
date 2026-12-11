"""Optional end-to-end test using local Chrome; no browser dependency in the app."""
import json
from pathlib import Path
import sys
import time

root = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(root / 'virtual-devices/.test-deps'))
from playwright.sync_api import sync_playwright

artifacts = root / 'virtual-devices/test-artifacts'
artifacts.mkdir(exist_ok=True)
with sync_playwright() as p:
    context = p.chromium.launch_persistent_context(
        str(root / 'virtual-devices/.browser-profile'), channel='chrome', headless=True,
        viewport={'width': 1440, 'height': 1100},
        args=['--autoplay-policy=no-user-gesture-required'])
    try:
        page = context.pages[0]
        errors = []
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.goto('http://localhost:8080/TechMind_ACS_Operations_Lab.html')
        page.select_option('#dataMode', 'acs')
        page.locator('.customer').filter(has_text='Rupesh').click()
        page.get_by_role('button', name='View Camera', exact=True).wait_for()
        page.get_by_role('button', name='View Camera', exact=True).click()
        page.locator('#cameraDialog[open]').wait_for()
        frame = page.locator('#cameraPlayer iframe').element_handle().content_frame()
        frame.wait_for_function('document.querySelector("video")?.videoWidth > 0', timeout=30000)
        first = frame.locator('video').evaluate('(v)=>({time:v.currentTime,width:v.videoWidth,height:v.videoHeight,frames:v.getVideoPlaybackQuality().totalVideoFrames})')
        page.wait_for_timeout(3000)
        second = frame.locator('video').evaluate('(v)=>({time:v.currentTime,frames:v.getVideoPlaybackQuality().totalVideoFrames})')
        assert second['time'] > first['time'] + 1, (first, second)
        assert second['frames'] > first['frames'], (first, second)
        page.screenshot(path=str(artifacts / 'camera-live.png'), full_page=True)
        # The existing 15-second ACS inventory poll must not restart playback.
        page.wait_for_timeout(16000)
        third = frame.locator('video').evaluate('(v)=>v.currentTime')
        assert third > second['time'] + 10
        page.get_by_role('button', name='Close camera', exact=True).click()
        page.locator('.customer').filter(has_text='Ryan').click()
        page.get_by_text('No cameras associated with this CPE.', exact=True).wait_for()
        assert page.locator('#cameraPlayer iframe').count() == 0
        page.select_option('#dataMode', 'simulation')
        assert not page.locator('#cameraSection').is_visible()
        assert not errors, errors
        print(json.dumps({'liveVideo': first, 'later': second, 'afterInventoryPoll': third,
                          'subscriberIsolation': True, 'simulationModePreserved': True, 'pageErrors': errors}))
    finally:
        context.close()
