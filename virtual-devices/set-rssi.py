#!/usr/bin/env python3
"""Change only simulated camera RF metadata; never changes the video transport."""
import argparse
import json
from pathlib import Path

parser = argparse.ArgumentParser()
parser.add_argument('camera_id')
parser.add_argument('rssi', type=int, choices=(-57, -75, -85))
args = parser.parse_args()
path = Path(__file__).resolve().with_name('cameras.json')
data = json.loads(path.read_text())
camera = next((c for c in data['cameras'] if c['cameraId'] == args.camera_id), None)
if camera is None:
    parser.error('Unknown camera ID')
camera['rssi'] = args.rssi
replacement = path.with_suffix('.json.new')
replacement.write_text(json.dumps(data, indent=2) + '\n')
replacement.replace(path)
print('Simulated RSSI updated; the UI refreshes within 5 seconds.')
