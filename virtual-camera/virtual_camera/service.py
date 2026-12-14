import json
from pathlib import Path
import platform
import shutil
import signal
import subprocess
import threading
import time

from .onvif import ONVIFApplication, UsernameTokenVerifier, make_server


class CaptureWorker:
    def __init__(self, config, log_path, ffmpeg="ffmpeg"):
        self.config = config
        self.log_path = Path(log_path)
        self.ffmpeg = ffmpeg
        self._state = "STOPPED"
        self._process = None
        self._lock = threading.Lock()
        self._stop = threading.Event()
        self._thread = None

    def command(self):
        c = self.config
        return [
            self.ffmpeg, "-hide_banner", "-loglevel", "warning", "-nostdin",
            "-f", "avfoundation", "-framerate", str(c.fps), "-video_size", "{}x{}".format(c.width, c.height),
            "-i", "{}:none".format(c.video_device), "-an",
            "-c:v", "libx264", "-profile:v", "baseline", "-pix_fmt", "yuv420p",
            "-preset", "veryfast", "-tune", "zerolatency", "-bf", "0",
            "-g", str(c.fps), "-keyint_min", str(c.fps), "-b:v", "1800k",
            "-maxrate", "2200k", "-bufsize", "2200k", "-threads", "2",
            "-f", "rtsp", "-rtsp_transport", "tcp", c.rtsp_target,
        ]

    def start(self):
        self.log_path.parent.mkdir(parents=True, exist_ok=True)
        self._thread = threading.Thread(target=self._run, name="webcam-capture", daemon=True)
        self._thread.start()

    def stop(self):
        self._stop.set()
        with self._lock:
            process = self._process
        if process is not None and process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
        if self._thread is not None:
            self._thread.join(timeout=6)
        with self._lock:
            self._state = "STOPPED"

    def state(self):
        with self._lock:
            process = self._process
            if process is not None and process.poll() is None:
                return "PROCESS_RUNNING_UNVERIFIED"
            return self._state

    def _run(self):
        while not self._stop.is_set():
            try:
                with self.log_path.open("ab") as capture_log:
                    process = subprocess.Popen(self.command(), stdin=subprocess.DEVNULL,
                                               stdout=subprocess.DEVNULL, stderr=capture_log,
                                               env={})
            except OSError as error:
                with self._lock:
                    self._state = "START_FAILED"
                print("capture_start_failed {}".format(error.__class__.__name__), flush=True)
                if self._stop.wait(5):
                    break
                continue
            with self._lock:
                self._process = process
                self._state = "PROCESS_RUNNING_UNVERIFIED"
            result = process.wait()
            with self._lock:
                self._process = None
                self._state = "RETRYING" if not self._stop.is_set() else "STOPPED"
            if not self._stop.is_set():
                print("capture_process_exited code={} retry_seconds=3; inspect logs/capture.log".format(result), flush=True)
                if self._stop.wait(3):
                    break


def probe_rtsp(url, timeout=6):
    ffprobe = shutil.which("ffprobe")
    if not ffprobe:
        return {"state": "UNKNOWN", "reason": "ffprobe unavailable"}
    command = [ffprobe, "-v", "error", "-rtsp_transport", "tcp", "-i", url,
               "-select_streams", "v:0", "-show_entries", "stream=codec_name,width,height,r_frame_rate",
               "-of", "json"]
    try:
        result = subprocess.run(command, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, timeout=timeout, check=False, text=True,
                                env={})
    except subprocess.TimeoutExpired:
        return {"state": "UNAVAILABLE", "reason": "probe timed out"}
    if result.returncode != 0:
        return {"state": "UNAVAILABLE", "reason": "no readable RTSP video stream"}
    try:
        streams = json.loads(result.stdout).get("streams", [])
    except (ValueError, AttributeError):
        streams = []
    if not streams:
        return {"state": "UNAVAILABLE", "reason": "no video track reported"}
    return {"state": "AVAILABLE", "video": streams[0]}


class CachedRTSPProbe:
    def __init__(self, url, interval=5):
        self.url = url
        self.interval = interval
        self._lock = threading.Lock()
        self._checked_at = 0.0
        self._result = {"state": "UNKNOWN", "reason": "not probed yet"}

    def __call__(self):
        with self._lock:
            now = time.monotonic()
            if now - self._checked_at >= self.interval:
                self._result = probe_rtsp(self.url)
                self._checked_at = time.monotonic()
            return dict(self._result)


def run(config, root):
    if platform.system() != "Darwin":
        raise RuntimeError("virtual-camera capture must run natively on macOS, not in a Linux container")
    ffmpeg = shutil.which("ffmpeg")
    if not ffmpeg:
        raise RuntimeError("FFmpeg is required; install it with: brew install ffmpeg")
    if not shutil.which("ffprobe"):
        raise RuntimeError("ffprobe is required; install it with: brew install ffmpeg")

    worker = CaptureWorker(config, root / "logs" / "capture.log", ffmpeg)
    application = ONVIFApplication(config, UsernameTokenVerifier(config.username, config.password))
    rtsp_probe = CachedRTSPProbe(config.rtsp_target)

    def status_payload():
        return json.dumps({"capture": {"state": worker.state()},
                           "onvif": {"state": "AVAILABLE"},
                           "rtsp": rtsp_probe()}, separators=(",", ":")).encode("utf-8")

    server = make_server(config.onvif_bind, application, status_payload)
    install_signal_handlers(server)
    print("virtual_camera_starting", flush=True)
    print("camera={} device={}".format(config.model, config.video_device), flush=True)
    print("video=H264 {}x{} {}fps".format(config.width, config.height, config.fps), flush=True)
    print("onvif={}".format(config.onvif_url), flush=True)
    print("rtsp_target={}".format(config.rtsp_target), flush=True)
    print("capture_log=logs/capture.log", flush=True)

    worker.start()
    try:
        server.serve_forever(poll_interval=0.25)
    finally:
        worker.stop()
        server.server_close()
        print("virtual_camera_stopped", flush=True)


def install_signal_handlers(server):
    def stop_handler(_signum, _frame):
        threading.Thread(target=server.shutdown, daemon=True).start()
    signal.signal(signal.SIGTERM, stop_handler)
    signal.signal(signal.SIGINT, stop_handler)
