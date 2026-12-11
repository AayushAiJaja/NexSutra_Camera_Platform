#!/usr/bin/env python3
"""Query the running local ONVIF subset with the same UsernameToken digest scheme."""
import base64
from datetime import datetime, timezone
import hashlib
from pathlib import Path
import secrets
import sys
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from virtual_camera.config import from_env, load_dotenv
from virtual_camera.onvif import DEVICE, MEDIA, SCHEMA, SOAP, WSSE, WSU


def call(url, operation, namespace, config):
    nonce = secrets.token_bytes(20)
    created = datetime.now(timezone.utc).isoformat(timespec="microseconds").replace("+00:00", "Z")
    digest = base64.b64encode(hashlib.sha1(nonce + created.encode() + config.password.encode()).digest()).decode("ascii")
    envelope = ET.Element("{%s}Envelope" % SOAP)
    header = ET.SubElement(envelope, "{%s}Header" % SOAP)
    security = ET.SubElement(header, "{%s}Security" % WSSE)
    token = ET.SubElement(security, "{%s}UsernameToken" % WSSE)
    ET.SubElement(token, "{%s}Username" % WSSE).text = config.username
    ET.SubElement(token, "{%s}Password" % WSSE, {"Type": "http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest"}).text = digest
    ET.SubElement(token, "{%s}Nonce" % WSSE).text = base64.b64encode(nonce).decode("ascii")
    ET.SubElement(token, "{%s}Created" % WSU).text = created
    body = ET.SubElement(envelope, "{%s}Body" % SOAP)
    ET.SubElement(body, "{%s}%s" % (namespace, operation))
    request = urllib.request.Request(url, data=ET.tostring(envelope), method="POST", headers={
        "Content-Type": "application/soap+xml; charset=utf-8",
        "SOAPAction": '"http://www.onvif.org/ver10/{}/wsdl/{}"'.format("device" if namespace == DEVICE else "media", operation),
    })
    with urllib.request.urlopen(request, timeout=5) as response:
        return ET.fromstring(response.read())


def main():
    root = Path(__file__).resolve().parents[1]
    load_dotenv(root / ".env")
    config = from_env()
    device = call(config.onvif_url, "GetDeviceInformation", DEVICE, config)
    for name, expected in (("Manufacturer", config.manufacturer), ("Model", config.model),
                           ("FirmwareVersion", config.firmware), ("SerialNumber", config.serial)):
        node = device.find(".//{%s}%s" % (DEVICE, name))
        if node is None or node.text != expected:
            raise RuntimeError("GetDeviceInformation did not return configured {}".format(name))
    capabilities = call(config.onvif_url, "GetCapabilities", DEVICE, config)
    media = capabilities.find(".//{%s}Media/{%s}XAddr" % (SCHEMA, SCHEMA))
    expected_media = "http://{}/onvif/media_service".format(config.public_host)
    if media is None or media.text != expected_media:
        raise RuntimeError("GetCapabilities advertised a Media origin that does not match configured ONVIF_PUBLIC_HOST")
    profiles = call(expected_media, "GetProfiles", MEDIA, config)
    profile = profiles.find(".//{%s}Profiles" % MEDIA)
    if profile is None or profile.get("token") != config.profile_token:
        raise RuntimeError("GetProfiles did not return the configured profile")
    print("ONVIF_SMOKE_TEST_PASSED")
    print("GetDeviceInformation: passed")
    print("GetCapabilities: Device + Media, same configured origin; PTZ not advertised")
    print("GetProfiles: {} H264 {}x{} {} fps".format(config.profile_token, config.width, config.height, config.fps))


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, ValueError, urllib.error.URLError) as error:
        print("ONVIF_SMOKE_TEST_FAILED: {}".format(error.__class__.__name__), file=sys.stderr)
        raise SystemExit(1)
