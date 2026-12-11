import base64
from datetime import datetime, timezone
import hashlib
import json
import threading
import urllib.request
import unittest
import xml.etree.ElementTree as ET

from virtual_camera.onvif import DEVICE, MEDIA, SCHEMA, SOAP, UsernameTokenVerifier, ONVIFApplication, WSSE, WSU, make_server


class Settings:
    username = "lab-user"
    password = "test-password"
    public_host = "host.docker.internal:8081"
    manufacturer = "TechMind Lab"
    model = "MacBook Virtual Camera"
    firmware = "0.1"
    serial = "MAC-CAMERA-001"
    hardware_id = "MACBOOK-WEBCAM"
    profile_token = "main"
    width = 1280
    height = 720
    fps = 30


class ONVIFProtocolTests(unittest.TestCase):
    def setUp(self):
        self.now = datetime(2026, 10, 4, 12, 0, 0, tzinfo=timezone.utc)
        self.verifier = UsernameTokenVerifier(Settings.username, Settings.password, clock=lambda: self.now)
        self.app = ONVIFApplication(Settings(), self.verifier)

    def request(self, operation, namespace, username=None, password=None, created=None, nonce=None):
        envelope = ET.Element("{%s}Envelope" % SOAP)
        header = ET.SubElement(envelope, "{%s}Header" % SOAP)
        if username is not None:
            security = ET.SubElement(header, "{%s}Security" % WSSE)
            token = ET.SubElement(security, "{%s}UsernameToken" % WSSE)
            ET.SubElement(token, "{%s}Username" % WSSE).text = username
            ET.SubElement(token, "{%s}Nonce" % WSSE).text = base64.b64encode(nonce).decode("ascii")
            created = created or self.now.isoformat().replace("+00:00", "Z")
            ET.SubElement(token, "{%s}Created" % WSU).text = created
            digest = base64.b64encode(hashlib.sha1(nonce + created.encode() + (password or "").encode()).digest()).decode()
            ET.SubElement(token, "{%s}Password" % WSSE, {"Type": "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest"}).text = digest
        body = ET.SubElement(envelope, "{%s}Body" % SOAP)
        ET.SubElement(body, "{%s}%s" % (namespace, operation))
        return ET.tostring(envelope)

    def send(self, operation, namespace, path, nonce=b"unique-nonce-123456"):
        body = self.request(operation, namespace, Settings.username, Settings.password, nonce=nonce)
        return self.app.handle(path, body)

    def test_device_information(self):
        status, body = self.send("GetDeviceInformation", DEVICE, "/onvif/device_service")
        self.assertEqual(status, 200)
        root = ET.fromstring(body)
        self.assertEqual(root.findtext(".//{%s}Manufacturer" % DEVICE), Settings.manufacturer)
        self.assertEqual(root.findtext(".//{%s}Model" % DEVICE), Settings.model)
        self.assertEqual(root.findtext(".//{%s}FirmwareVersion" % DEVICE), Settings.firmware)
        self.assertEqual(root.findtext(".//{%s}SerialNumber" % DEVICE), Settings.serial)
        self.assertEqual(root.findtext(".//{%s}HardwareId" % DEVICE), Settings.hardware_id)

    def test_capabilities_advertise_only_real_device_and_media_services(self):
        status, body = self.send("GetCapabilities", DEVICE, "/onvif/device_service")
        self.assertEqual(status, 200)
        root = ET.fromstring(body)
        media = root.find(".//{%s}Media" % SCHEMA)
        device = root.find(".//{%s}Device" % SCHEMA)
        self.assertIsNotNone(media)
        self.assertIsNotNone(device)
        self.assertEqual(media.findtext("{%s}XAddr" % SCHEMA), "http://host.docker.internal:8081/onvif/media_service")
        self.assertEqual(device.findtext("{%s}XAddr" % SCHEMA), "http://host.docker.internal:8081/onvif/device_service")
        self.assertIsNone(root.find(".//{%s}PTZ" % SCHEMA))
        self.assertIsNone(root.find(".//{%s}Events" % SCHEMA))

    def test_profiles_report_configured_h264_dimensions_and_rate(self):
        status, body = self.send("GetProfiles", MEDIA, "/onvif/media_service")
        self.assertEqual(status, 200)
        root = ET.fromstring(body)
        profile = root.find(".//{%s}Profiles" % MEDIA)
        self.assertEqual(profile.attrib["token"], "main")
        self.assertEqual(profile.findtext("{%s}Name" % SCHEMA), "main")
        self.assertEqual(profile.findtext(".//{%s}Encoding" % SCHEMA), "H264")
        self.assertEqual(profile.findtext(".//{%s}Width" % SCHEMA), "1280")
        self.assertEqual(profile.findtext(".//{%s}Height" % SCHEMA), "720")
        self.assertEqual(profile.findtext(".//{%s}FrameRateLimit" % SCHEMA), "30")

    def test_password_digest_auth_rejects_missing_invalid_stale_and_replayed_tokens(self):
        missing = self.app.handle("/onvif/device_service", self.request("GetDeviceInformation", DEVICE))
        self.assertEqual(missing[0], 401)
        wrong = self.app.handle("/onvif/device_service", self.request("GetDeviceInformation", DEVICE, Settings.username, "wrong", nonce=b"wrong-nonce-12345"))
        self.assertEqual(wrong[0], 401)
        old_created = "2020-01-01T00:00:00Z"
        stale = self.app.handle("/onvif/device_service", self.request("GetDeviceInformation", DEVICE, Settings.username, Settings.password, created=old_created, nonce=b"stale-nonce-123456"))
        self.assertEqual(stale[0], 401)
        valid_body = self.request("GetDeviceInformation", DEVICE, Settings.username, Settings.password, nonce=b"replay-nonce-123456")
        self.assertEqual(self.app.handle("/onvif/device_service", valid_body)[0], 200)
        self.assertEqual(self.app.handle("/onvif/device_service", valid_body)[0], 401)

    def test_password_digest_accepts_go_rfc3339nano_timestamp(self):
        created = "2026-10-04T12:00:00.123456789Z"
        body = self.request("GetDeviceInformation", DEVICE, Settings.username, Settings.password,
                            created=created, nonce=b"go-rfc3339nano-1234")
        status, _ = self.app.handle("/onvif/device_service", body)
        self.assertEqual(status, 200)

    def test_unsupported_operation_returns_soap_fault_without_execution(self):
        status, body = self.send("GetStreamUri", MEDIA, "/onvif/media_service")
        self.assertEqual(status, 500)
        self.assertIsNotNone(ET.fromstring(body).find(".//{%s}Fault" % SOAP))

    def test_service_origin_and_path_must_match(self):
        status, _ = self.send("GetProfiles", MEDIA, "/onvif/device_service")
        self.assertEqual(status, 404)

    def test_http_server_serves_soap_and_separate_status(self):
        config = Settings()
        server = make_server("127.0.0.1:0", ONVIFApplication(config, self.verifier), lambda: b'{"capture":{"state":"STOPPED"},"onvif":{"state":"AVAILABLE"},"rtsp":{"state":"UNAVAILABLE"}}')
        config.public_host = "127.0.0.1:{}".format(server.server_address[1])
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            url = "http://{}/onvif/device_service".format(config.public_host)
            request = urllib.request.Request(url, data=self.request("GetDeviceInformation", DEVICE, Settings.username, Settings.password, nonce=b"http-transport-1234"), method="POST", headers={"Content-Type":"application/soap+xml"})
            with urllib.request.urlopen(request, timeout=2) as response:
                info = ET.fromstring(response.read())
            self.assertEqual(info.findtext(".//{%s}Model" % DEVICE), Settings.model)
            with urllib.request.urlopen("http://{}/status".format(config.public_host), timeout=2) as response:
                status = json.load(response)
            self.assertEqual(status["capture"]["state"], "STOPPED")
            self.assertEqual(status["onvif"]["state"], "AVAILABLE")
            self.assertEqual(status["rtsp"]["state"], "UNAVAILABLE")
        finally:
            server.shutdown()
            server.server_close()
            thread.join(timeout=2)


if __name__ == "__main__":
    unittest.main()
