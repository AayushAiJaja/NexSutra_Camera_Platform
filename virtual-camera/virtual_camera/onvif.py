"""A small authenticated ONVIF Device/Media SOAP subset for the lab."""
import base64
from datetime import datetime, timedelta, timezone
import hashlib
import hmac
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import re
import threading
import time
import xml.etree.ElementTree as ET


SOAP = "http://www.w3.org/2003/05/soap-envelope"
DEVICE = "http://www.onvif.org/ver10/device/wsdl"
MEDIA = "http://www.onvif.org/ver10/media/wsdl"
SCHEMA = "http://www.onvif.org/ver10/schema"
WSSE = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"
WSU = "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"
MAX_REQUEST_BYTES = 1024 * 1024
MAX_CLOCK_SKEW = timedelta(minutes=5)
RFC3339_TIMESTAMP = re.compile(r"^(.+?)(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})$")

ET.register_namespace("s", SOAP)
ET.register_namespace("tds", DEVICE)
ET.register_namespace("trt", MEDIA)
ET.register_namespace("tt", SCHEMA)


def _tag(namespace, name):
    return "{{{}}}{}".format(namespace, name)


def _find(node, namespace, name):
    return node.find(".//" + _tag(namespace, name))


def _text(node, namespace, name):
    value = _find(node, namespace, name)
    return "" if value is None or value.text is None else value.text.strip()


def _envelope(operation_namespace, operation_name):
    root = ET.Element(_tag(SOAP, "Envelope"))
    ET.SubElement(root, _tag(SOAP, "Header"))
    body = ET.SubElement(root, _tag(SOAP, "Body"))
    return root, ET.SubElement(body, _tag(operation_namespace, operation_name))


def _fault(reason):
    root = ET.Element(_tag(SOAP, "Envelope"))
    body = ET.SubElement(root, _tag(SOAP, "Body"))
    fault = ET.SubElement(body, _tag(SOAP, "Fault"))
    code = ET.SubElement(fault, _tag(SOAP, "Code"))
    ET.SubElement(code, _tag(SOAP, "Value")).text = "s:Sender"
    detail = ET.SubElement(fault, _tag(SOAP, "Reason"))
    ET.SubElement(detail, _tag(SOAP, "Text"), {"{http://www.w3.org/XML/1998/namespace}lang": "en"}).text = reason
    return ET.tostring(root, encoding="utf-8", xml_declaration=True)


class UsernameTokenVerifier:
    def __init__(self, username, password, clock=None):
        self.username = username
        self.password = password
        self.clock = clock or (lambda: datetime.now(timezone.utc))
        self._seen = {}
        self._lock = threading.Lock()

    def verify(self, root):
        token = _find(root, WSSE, "UsernameToken")
        if token is None:
            return False
        username = _text(token, WSSE, "Username")
        digest = _text(token, WSSE, "Password")
        password_node = _find(token, WSSE, "Password")
        password_type = "" if password_node is None else password_node.attrib.get("Type", "")
        nonce_text = _text(token, WSSE, "Nonce")
        created = _text(token, WSU, "Created")
        if username != self.username or not digest or not nonce_text or not created or not password_type.endswith("#PasswordDigest"):
            return False
        try:
            nonce = base64.b64decode(nonce_text, validate=True)
            if len(nonce) < 16 or len(nonce) > 64:
                return False
            timestamp = RFC3339_TIMESTAMP.fullmatch(created)
            if timestamp is None:
                return False
            whole_seconds, fraction, zone = timestamp.groups()
            normalized_created = whole_seconds
            if fraction is not None:
                normalized_created += "." + fraction[:6].ljust(6, "0")
            normalized_created += "+00:00" if zone == "Z" else zone
            created_at = datetime.fromisoformat(normalized_created)
            if created_at.tzinfo is None:
                return False
            now = self.clock().astimezone(timezone.utc)
            if abs(now - created_at.astimezone(timezone.utc)) > MAX_CLOCK_SKEW:
                return False
            expected = base64.b64encode(hashlib.sha1(nonce + created.encode("utf-8") + self.password.encode("utf-8")).digest()).decode("ascii")
        except (ValueError, TypeError, OverflowError):
            return False
        if not hmac.compare_digest(expected, digest):
            return False
        nonce_key = (username, nonce_text)
        now_epoch = time.time()
        with self._lock:
            self._seen = {key: expiry for key, expiry in self._seen.items() if expiry > now_epoch}
            if nonce_key in self._seen:
                return False
            self._seen[nonce_key] = now_epoch + MAX_CLOCK_SKEW.total_seconds() * 2
        return True


class ONVIFApplication:
    def __init__(self, config, verifier=None):
        self.config = config
        self.verifier = verifier or UsernameTokenVerifier(config.username, config.password)

    def handle(self, path, body):
        try:
            root = ET.fromstring(body)
        except ET.ParseError:
            return 400, _fault("Malformed XML request")
        if not self.verifier.verify(root):
            return 401, b""
        body_node = root.find(".//" + _tag(SOAP, "Body"))
        operation = next(iter(body_node), None) if body_node is not None else None
        if operation is None:
            return 400, _fault("SOAP Body is required")
        name = operation.tag.rsplit("}", 1)[-1]
        expected_path = "/onvif/device_service" if name in ("GetDeviceInformation", "GetCapabilities") else "/onvif/media_service"
        if path != expected_path:
            return 404, _fault("Operation is not available at this service endpoint")
        if name == "GetDeviceInformation":
            return 200, self._device_information()
        if name == "GetCapabilities":
            return 200, self._capabilities()
        if name == "GetProfiles":
            return 200, self._profiles()
        return 500, _fault("The requested ONVIF operation is not implemented")

    def _device_information(self):
        root, result = _envelope(DEVICE, "GetDeviceInformationResponse")
        for name, value in (("Manufacturer", self.config.manufacturer), ("Model", self.config.model),
                            ("FirmwareVersion", self.config.firmware), ("SerialNumber", self.config.serial),
                            ("HardwareId", self.config.hardware_id)):
            ET.SubElement(result, _tag(DEVICE, name)).text = value
        return ET.tostring(root, encoding="utf-8", xml_declaration=True)

    def _capabilities(self):
        root, result = _envelope(DEVICE, "GetCapabilitiesResponse")
        capabilities = ET.SubElement(result, _tag(DEVICE, "Capabilities"))
        device = ET.SubElement(capabilities, _tag(SCHEMA, "Device"))
        ET.SubElement(device, _tag(SCHEMA, "XAddr")).text = "http://{}/onvif/device_service".format(self.config.public_host)
        media = ET.SubElement(capabilities, _tag(SCHEMA, "Media"))
        ET.SubElement(media, _tag(SCHEMA, "XAddr")).text = "http://{}/onvif/media_service".format(self.config.public_host)
        # PTZ, Events, and Imaging are deliberately absent: they are not implemented.
        return ET.tostring(root, encoding="utf-8", xml_declaration=True)

    def _profiles(self):
        root, result = _envelope(MEDIA, "GetProfilesResponse")
        profile = ET.SubElement(result, _tag(MEDIA, "Profiles"), {"token": self.config.profile_token})
        ET.SubElement(profile, _tag(SCHEMA, "Name")).text = "main"
        encoder = ET.SubElement(profile, _tag(SCHEMA, "VideoEncoderConfiguration"))
        ET.SubElement(encoder, _tag(SCHEMA, "Encoding")).text = "H264"
        resolution = ET.SubElement(encoder, _tag(SCHEMA, "Resolution"))
        ET.SubElement(resolution, _tag(SCHEMA, "Width")).text = str(self.config.width)
        ET.SubElement(resolution, _tag(SCHEMA, "Height")).text = str(self.config.height)
        rate = ET.SubElement(encoder, _tag(SCHEMA, "RateControl"))
        ET.SubElement(rate, _tag(SCHEMA, "FrameRateLimit")).text = str(self.config.fps)
        return ET.tostring(root, encoding="utf-8", xml_declaration=True)


def make_handler(application, status_provider):
    class Handler(BaseHTTPRequestHandler):
        server_version = "TechMindVirtualCamera/0.1"
        sys_version = ""

        def log_message(self, fmt, *args):
            # Keep standard HTTP logs free of headers, request XML, and secrets.
            print("onvif_http {} {}".format(self.address_string(), fmt % args), flush=True)

        def do_GET(self):
            if self.path == "/status":
                payload = status_provider()
                self.send_response(200)
                self.send_header("Content-Type", "application/json; charset=utf-8")
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)
                return
            self.send_error(404)

        def do_POST(self):
            if self.path not in ("/onvif/device_service", "/onvif/media_service"):
                self.send_error(404)
                return
            try:
                length = int(self.headers.get("Content-Length", "-1"))
            except ValueError:
                length = -1
            if length < 0 or length > MAX_REQUEST_BYTES:
                self.send_error(413 if length > MAX_REQUEST_BYTES else 400)
                return
            status, response = application.handle(self.path, self.rfile.read(length))
            self.send_response(status)
            self.send_header("Content-Type", "application/soap+xml; charset=utf-8")
            self.send_header("Content-Length", str(len(response)))
            self.end_headers()
            if response:
                self.wfile.write(response)

        def do_PUT(self):
            self.send_error(405)

        def do_DELETE(self):
            self.send_error(405)

    return Handler


def make_server(bind, application, status_provider):
    host, port = bind.rsplit(":", 1)
    return ThreadingHTTPServer((host, int(port)), make_handler(application, status_provider))
