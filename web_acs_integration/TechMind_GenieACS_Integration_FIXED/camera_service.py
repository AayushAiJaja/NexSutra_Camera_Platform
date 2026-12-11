"""Camera inventory and media status; deliberately independent of the ACS adapter."""
import json
import os
import re
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

REGISTRY = Path(os.environ.get('TECHMIND_CAMERA_REGISTRY',
    Path(__file__).resolve().parents[2] / 'virtual-devices' / 'cameras.json'))
MEDIA_API = os.environ.get('TECHMIND_MEDIA_API', 'http://127.0.0.1:9997').rstrip('/')
PLAYER_BASE = os.environ.get('TECHMIND_MEDIA_PUBLIC_URL', 'http://localhost:8889').rstrip('/')
PUBLIC_FIELDS = ('cameraId', 'name', 'associatedCpe', 'ip', 'mac', 'connectionType',
                 'ssid', 'band', 'channel', 'rssi', 'snr', 'wifiSimulated',
                 'addressSimulated', 'sourceType', 'sourceDescription', 'streamPath')


def registry():
    with REGISTRY.open() as f:
        data = json.load(f)
    cpes = data['cpes']
    cameras = data['cameras']
    for field, records in [('cpeId', cpes), ('acsDeviceId', cpes), ('cameraId', cameras), ('streamPath', cameras)]:
        values = [r[field] for r in records]
        if len(set(values)) != len(values):
            raise ValueError('Duplicate camera registry identity: ' + field)
    known = {c['cpeId'] for c in cpes}
    for camera in cameras:
        if camera['associatedCpe'] not in known:
            raise ValueError('Camera references unknown CPE')
        if not re.fullmatch(r'[A-Za-z0-9_-]+', camera['streamPath']):
            raise ValueError('Invalid camera stream path')
    return data


def cpe_id_for_device(acs_device_id):
    # A missing optional camera registry must not take down management APIs.
    try:
        return next((c['cpeId'] for c in registry()['cpes'] if c['acsDeviceId'] == acs_device_id), None)
    except (OSError, ValueError, KeyError, TypeError):
        return None


def cameras_for_cpe(cpe_id):
    data = registry()
    if not any(c['cpeId'] == cpe_id for c in data['cpes']):
        return None
    cameras = [c for c in data['cameras'] if c['associatedCpe'] == cpe_id]
    if not cameras:
        return []
    ready = set()
    media_error = None
    try:
        page = 0
        while True:
            with urllib.request.urlopen(MEDIA_API + '/v3/paths/list?itemsPerPage=100&page=' + str(page), timeout=2) as response:
                paths = json.load(response)
            ready.update(p['name'] for p in paths['items'] if p.get('ready'))
            page += 1
            if page >= paths.get('pageCount', 1):
                break
    except (OSError, ValueError, KeyError, TypeError):
        media_error = 'Media gateway unavailable'
    result = []
    for camera in cameras:
        entry = {key: camera.get(key) for key in PUBLIC_FIELDS}
        entry['status'] = 'unknown' if media_error else 'online' if camera['streamPath'] in ready else 'offline'
        entry['statusSource'] = 'MediaMTX stream readiness'
        entry['statusMessage'] = media_error or ('Stream ready' if entry['status'] == 'online' else 'No camera publisher')
        entry['playerUrl'] = PLAYER_BASE + '/' + urllib.parse.quote(camera['streamPath'], safe='') + '?autoplay=true&muted=true&playsInline=true'
        result.append(entry)
    return result
