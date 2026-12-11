"""Exercises real publisher failure/recovery and simulated RF edits; restores both."""
import json
from pathlib import Path
import subprocess
import sys
import urllib.request

root = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(root / 'virtual-devices/.test-deps'))
from playwright.sync_api import sync_playwright
compose = ['docker', 'compose', '-f', str(root / 'virtual-devices/docker-compose.yml')]
registry = root / 'virtual-devices/cameras.json'
original = registry.read_text()
with sync_playwright() as p:
    context = p.chromium.launch_persistent_context(
        str(root / 'virtual-devices/.browser-profile'), channel='chrome', headless=True,
        viewport={'width': 1440, 'height': 1100})
    try:
        page = context.pages[0]
        page.goto('http://localhost:8080/TechMind_ACS_Operations_Lab.html')
        page.select_option('#dataMode', 'acs')
        page.locator('.customer').filter(has_text='Rupesh').click()
        page.get_by_role('button', name='View Camera', exact=True).click()
        frame = page.locator('#cameraPlayer iframe').element_handle().content_frame()
        frame.wait_for_function('document.querySelector("video")?.videoWidth > 0', timeout=30000)
        subprocess.run([sys.executable, str(root / 'virtual-devices/set-rssi.py'), 'TM-CAM-0001', '-85'], check=True)
        page.wait_for_function('document.querySelector("#cameraDetails").textContent.includes("-85 dBm")')
        subprocess.run(compose + ['stop', 'virtual-camera-001'], check=True, capture_output=True)
        page.wait_for_function('document.querySelector("#cameraDetails").textContent.startsWith("OFFLINE")', timeout=20000)
        assert page.locator('#cameraPlayer iframe').count() == 0
        assert page.get_by_role('button', name='View Camera', exact=True).is_disabled()
        with urllib.request.urlopen('http://localhost:8080/api/health', timeout=8) as r:
            assert json.load(r)['devices'] == 3
        subprocess.run(compose + ['start', 'virtual-camera-001'], check=True, capture_output=True)
        page.locator('#cameraPlayer iframe').wait_for(timeout=20000)
        frame = page.locator('#cameraPlayer iframe').element_handle().content_frame()
        frame.wait_for_function('document.querySelector("video")?.videoWidth > 0', timeout=30000)
        print('PASS: simulated RSSI, publisher offline UI, ACS unaffected, automatic live-video recovery')
    finally:
        registry.write_text(original)
        subprocess.run(compose + ['start', 'virtual-camera-001'], check=True, capture_output=True)
        context.close()
