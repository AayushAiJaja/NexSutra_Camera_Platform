from dataclasses import dataclass
import os
from pathlib import Path
import re
from urllib.parse import urlsplit


def load_dotenv(path: Path, environ=None):
    """Load a small KEY=VALUE env file without shell evaluation."""
    env = os.environ if environ is None else environ
    if not path.exists():
        return
    for raw in path.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key, value = key.strip(), value.strip()
        if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
            value = value[1:-1]
        if key and key not in env:
            env[key] = value


@dataclass(frozen=True)
class Config:
    video_device: str
    width: int
    height: int
    fps: int
    onvif_bind: str
    public_host: str
    username: str
    password: str
    rtsp_target: str
    manufacturer: str
    model: str
    serial: str
    firmware: str
    hardware_id: str
    profile_token: str

    @property
    def onvif_url(self):
        return "http://{}/onvif/device_service".format(self.public_host)


def from_env(env=None):
    env = os.environ if env is None else env

    def integer(key, default, minimum, maximum):
        try:
            value = int(env.get(key, str(default)))
        except ValueError:
            raise ValueError("{} must be an integer".format(key))
        if value < minimum or value > maximum:
            raise ValueError("{} must be between {} and {}".format(key, minimum, maximum))
        return value

    bind = env.get("ONVIF_BIND", "0.0.0.0:8081").strip()
    if not _valid_bind(bind):
        raise ValueError("ONVIF_BIND must be a host:port address")

    public_host = env.get("ONVIF_PUBLIC_HOST", "127.0.0.1:8081").strip()
    parsed_public = urlsplit("http://" + public_host)
    if (not parsed_public.hostname or parsed_public.port is None or parsed_public.path
            or parsed_public.query or parsed_public.fragment or parsed_public.username):
        raise ValueError("ONVIF_PUBLIC_HOST must be a host:port authority without a scheme or path")

    target = env.get("RTSP_TARGET", "rtsp://127.0.0.1:8554/macbook-cam").strip()
    parsed_target = urlsplit(target)
    if parsed_target.scheme != "rtsp" or not parsed_target.hostname or not parsed_target.path or parsed_target.username:
        raise ValueError("RTSP_TARGET must be an RTSP URL without embedded credentials")

    username = env.get("VIRTUAL_CAMERA_USERNAME", "").strip()
    password = env.get("VIRTUAL_CAMERA_PASSWORD", "")
    if not username or not password or password == "REPLACE_WITH_A_LOCAL_SECRET":
        raise ValueError("set VIRTUAL_CAMERA_USERNAME and replace VIRTUAL_CAMERA_PASSWORD with a local secret")
    if len(username) > 256 or len(password) > 1024:
        raise ValueError("ONVIF credentials exceed the supported length")

    device = env.get("VIDEO_DEVICE", "").strip()
    if not device:
        raise ValueError("set VIDEO_DEVICE after running ./scripts/list-cameras.sh")
    if "\x00" in device or "\n" in device or "\r" in device:
        raise ValueError("VIDEO_DEVICE contains invalid characters")

    values = Config(
        video_device=device,
        width=integer("VIDEO_WIDTH", 1280, 160, 7680),
        height=integer("VIDEO_HEIGHT", 720, 120, 4320),
        fps=integer("VIDEO_FPS", 30, 1, 120),
        onvif_bind=bind,
        public_host=public_host,
        username=username,
        password=password,
        rtsp_target=target,
        manufacturer=env.get("CAMERA_MANUFACTURER", "TechMind Lab").strip(),
        model=env.get("CAMERA_MODEL", "MacBook Virtual Camera").strip(),
        serial=env.get("CAMERA_SERIAL", "MAC-CAMERA-001").strip(),
        firmware=env.get("CAMERA_FIRMWARE", "0.1").strip(),
        hardware_id=env.get("CAMERA_HARDWARE_ID", "MACBOOK-WEBCAM").strip(),
        profile_token=env.get("CAMERA_PROFILE_TOKEN", "main").strip(),
    )
    if not all((values.manufacturer, values.model, values.serial, values.firmware, values.hardware_id, values.profile_token)):
        raise ValueError("camera identity and profile settings must not be empty")
    if not re.match(r"^[A-Za-z0-9_.-]+$", values.profile_token):
        raise ValueError("CAMERA_PROFILE_TOKEN must use letters, digits, underscore, dot, or dash")
    return values


def _valid_bind(value):
    try:
        host, port = value.rsplit(":", 1)
        port = int(port)
        return bool(host) and 0 < port < 65536
    except (ValueError, AttributeError):
        return False
