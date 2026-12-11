"""Optional end-to-end smoke test for the middleware-authorized subscriber player."""
import json
from pathlib import Path
import sys

root = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(root / 'virtual-devices/.test-deps'))
from playwright.sync_api import sync_playwright


with sync_playwright() as playwright:
    browser = playwright.chromium.launch(channel='chrome', headless=True,
        args=['--autoplay-policy=no-user-gesture-required'])
    page = browser.new_page(viewport={'width': 1280, 'height': 1000})
    page_errors = []
    requests = []
    page.on('pageerror', lambda error: page_errors.append(str(error)))
    page.on('request', lambda request: requests.append(request.url))
    try:
        page.goto('http://localhost:18080/TechMind_Subscriber_Portal.html', wait_until='networkidle', timeout=20000)
        page.locator('#cpeSelect:not([disabled])').wait_for(timeout=15000)
        page.locator('#cameraSection').wait_for(state='visible', timeout=15000)
        accounts = page.locator('#cpeSelect option').evaluate_all('options => options.map(option => option.value)')
        assignments = page.evaluate('''async (ids) => Promise.all(ids.map(async id => {
          try { return {id, status: 200, items: await window.TechMindMiddlewareAPI.listDemoSubscriberCameras(id)}; }
          catch (error) { return {id, status: error.status || 0, items: [], error: error.message}; }
        }))''', accounts)
        assigned = next((entry for entry in assignments if entry['status'] == 200 and entry['items']), None)
        if not assigned:
            raise AssertionError(f'no configured demo camera is available: {assignments}')
        selected = next((item for item in assigned['items'] if item['camera'].get('manufacturer') == 'TechMind Lab'), assigned['items'][0])
        camera_id = selected['camera']['camera_id']
        page.select_option('#cpeSelect', assigned['id'])
        page.get_by_text('DEMO_CONFIGURED', exact=False).wait_for(timeout=10000)
        page.locator('#cameraList .card').filter(has_text=selected['camera'].get('display_name', '')).get_by_role('button', name='View Camera', exact=True).click()
        page.locator('#cameraDialog[open]').wait_for()
        page.get_by_role('button', name='Start live video').click()
        frame = page.locator('#cameraPlayer iframe').element_handle().content_frame()
        frame.wait_for_function('document.querySelector("video")?.videoWidth > 0', timeout=30000)
        frame.locator('video').evaluate('(video) => video.play()')
        first = frame.locator('video').evaluate('(video) => ({time: video.currentTime, frames: video.getVideoPlaybackQuality().totalVideoFrames, width: video.videoWidth, height: video.videoHeight})')
        page.wait_for_timeout(2500)
        later = frame.locator('video').evaluate('(video) => ({time: video.currentTime, frames: video.getVideoPlaybackQuality().totalVideoFrames})')
        assert later['time'] > first['time'] + 1, (first, later)
        assert later['frames'] > first['frames'], (first, later)
        assert 'DEMO CONFIGURED ASSIGNMENT' in page.locator('#cameraDetails').inner_text()
        unassigned = next((entry for entry in assignments if entry['status'] == 200 and not entry['items']), None)
        if unassigned:
            page.select_option('#cpeSelect', unassigned['id'])
            page.get_by_text('No cameras are configured for this demo account.', exact=True).wait_for(timeout=10000)
        assert any(f'/api/v1/demo-subscribers/{assigned["id"]}/cameras' in url for url in requests), requests
        assert any(f'/api/v1/cameras/{camera_id}' in url for url in requests), requests
        assert any(f'/api/v1/cameras/{camera_id}/media-sessions' in url for url in requests), requests
        assert any(':8889/' in url for url in requests), requests
        assert not any(any(port in url for port in (':7557/', ':7547/', ':8081/', ':8554/')) or '/subscriber/cameras' in url or url.startswith('rtsp://') for url in requests), requests
        assert not page_errors, page_errors
        print(json.dumps({'browserPlayback': 'PASSED', 'demoSubscriber': assigned['id'], 'camera': camera_id,
            'firstFrame': first, 'laterFrame': later, 'unassignedSubscriber': 'no camera access' if unassigned else 'not configured', 'pageErrors': page_errors}))
    finally:
        browser.close()
