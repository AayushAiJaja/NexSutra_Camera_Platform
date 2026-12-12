import io
import json
import unittest
from unittest.mock import patch
import camera_service
from test_status import server


class CameraTests(unittest.TestCase):
    def test_explicit_mapping(self):
        self.assertEqual(camera_service.cpe_id_for_device('001122-Generic-TM%2DCPE%2D0001'), 'TM-CPE-0001')
        self.assertIsNone(camera_service.cpe_id_for_device('unknown'))
        self.assertEqual(camera_service.cameras_for_cpe('TM-CPE-0002'), [])
        self.assertIsNone(camera_service.cameras_for_cpe('unknown'))

    def test_stream_ready_and_offline(self):
        for ready in (True, False):
            payload = {'items': [{'name': 'cam001', 'ready': ready}]}
            with patch.object(camera_service.urllib.request, 'urlopen', return_value=io.BytesIO(json.dumps(payload).encode())):
                camera = next(c for c in camera_service.cameras_for_cpe('TM-CPE-0001')
                              if c['cameraId'] == 'TM-CAM-0001')
            self.assertEqual(camera['status'], 'online' if ready else 'offline')
            self.assertEqual(camera['associatedCpe'], 'TM-CPE-0001')
            self.assertTrue(camera['wifiSimulated'])
            self.assertTrue(camera['playerUrl'].startswith('http://localhost:8889/cam001?'))
            self.assertNotIn('rtsp', json.dumps(camera))
            self.assertNotIn('acsDeviceId', camera)

    def test_gateway_failure_is_not_camera_offline(self):
        with patch.object(camera_service.urllib.request, 'urlopen', side_effect=OSError('down')):
            camera = next(c for c in camera_service.cameras_for_cpe('TM-CPE-0001')
                          if c['cameraId'] == 'TM-CAM-0001')
        self.assertEqual(camera['status'], 'unknown')

    def test_api_does_not_call_acs(self):
        h = object.__new__(server.H)
        h.path = '/api/cpes/TM-CPE-0002/cameras'
        h.sendj = lambda code, body: (code, body)
        with patch.object(server, 'acs', side_effect=AssertionError('Media must not call ACS')):
            self.assertEqual(h.do_GET(), (200, []))
            h.path = '/api/cpes/not-found/cameras'
            self.assertEqual(h.do_GET()[0], 404)

    def test_management_survives_missing_registry(self):
        with patch.object(camera_service, 'registry', side_effect=OSError('missing')):
            self.assertIsNone(camera_service.cpe_id_for_device('anything'))

    def test_dlink_camera_is_added_without_replacing_existing_fixtures(self):
        cameras = {item['cameraId']: item for item in camera_service.registry()['cameras']}
        self.assertTrue({'TM-CAM-0001', 'TM-CAM-0002', 'TM-CAM-0003'}.issubset(cameras))
        dlink = cameras['TM-CAM-0003']
        self.assertEqual(dlink['associatedCpe'], 'TM-CPE-0003')
        self.assertEqual(dlink['streamPath'], 'dlink-cam')
        self.assertFalse(dlink['addressSimulated'])
        payload = {'items': [{'name': 'dlink-cam', 'ready': True}]}
        with patch.object(camera_service.urllib.request, 'urlopen', return_value=io.BytesIO(json.dumps(payload).encode())):
            visible = next(c for c in camera_service.cameras_for_cpe('TM-CPE-0003')
                           if c['cameraId'] == 'TM-CAM-0003')
        self.assertEqual(visible['status'], 'online')
        self.assertEqual(visible['playerUrl'], 'http://localhost:8889/dlink-cam?autoplay=true&muted=true&playsInline=true')
        self.assertNotIn('rtsp://', json.dumps(visible))
        self.assertNotIn('password', json.dumps(visible).lower())
