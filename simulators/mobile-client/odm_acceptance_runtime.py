"""Bounded runtime synchronization for the isolated ODM acceptance harness."""

import math
import time
from datetime import datetime, timezone
import re
from urllib.parse import quote


def post_subscriber_command(request, *, api_base, subscriber_id, camera_id, csrf_token,
                            command, origin, timeout_seconds):
    """Issue one bounded same-origin command request using a browser context request."""
    if (request is None or not callable(getattr(request, "post", None))
            or not isinstance(api_base, str) or not api_base
            or not isinstance(subscriber_id, str) or not subscriber_id
            or not isinstance(camera_id, str) or not camera_id
            or not isinstance(csrf_token, str) or not csrf_token
            or not isinstance(command, str) or not command
            or not isinstance(origin, str) or not origin
            or not isinstance(timeout_seconds, (int, float))
            or isinstance(timeout_seconds, bool)
            or not math.isfinite(timeout_seconds)
            or timeout_seconds <= 0 or timeout_seconds > 30):
        raise ValueError("bounded subscriber command request arguments are invalid")
    response = request.post(
        f"{api_base}/api/v1/demo-subscribers/{quote(subscriber_id, safe='')}/cameras/"
        f"{quote(camera_id, safe='')}/commands",
        data={"command": command},
        headers={"Origin": origin, "X-CSRF-Token": csrf_token},
        timeout=max(1, math.ceil(timeout_seconds * 1000)),
    )
    try:
        body = response.json()
    except Exception:
        body = {}
    return {"status": response.status, "body": body if isinstance(body, dict) else {}}


def wait_for_authenticated_agent(*, camera_id, observe, wait, timeout_seconds=30,
                                 expected_agent_container_id,
                                 minimum_last_seen_at,
                                 monotonic=time.monotonic):
    """Wait for host-observed authenticated connectivity before issuing commands.

    The observation callback receives the remaining wall budget and must query
    task-owned platform state, binding it to the configured camera, replacement
    container, and a heartbeat newer than the replacement. The wait callback
    only controls polling cadence; passing a wait duration never counts as readiness.
    """
    if (not isinstance(camera_id, str) or not camera_id
            or not callable(observe) or not callable(wait)
            or not isinstance(expected_agent_container_id, str)
            or not re.fullmatch(r"[0-9a-f]{64}", expected_agent_container_id)
            or not isinstance(minimum_last_seen_at, str)
            or not isinstance(timeout_seconds, (int, float))
            or isinstance(timeout_seconds, bool)
            or not math.isfinite(timeout_seconds)
            or timeout_seconds <= 0 or timeout_seconds > 30):
        raise ValueError("ODM authenticated-agent readiness arguments are invalid")

    try:
        minimum_seen = datetime.fromisoformat(minimum_last_seen_at.replace("Z", "+00:00"))
    except ValueError:
        raise ValueError("ODM authenticated-agent restart timestamp is invalid") from None
    if minimum_seen.tzinfo is None:
        raise ValueError("ODM authenticated-agent restart timestamp must include a timezone")
    minimum_seen = minimum_seen.astimezone(timezone.utc)

    started = monotonic()
    deadline = started + timeout_seconds
    observations = []
    while True:
        remaining = deadline - monotonic()
        if remaining <= 0:
            raise TimeoutError(
                "ODM agent did not establish authenticated signaling before command dispatch; "
                f"camera_id={camera_id} observations={observations[-4:]}"
            )
        observed = observe(remaining)
        observed_at = monotonic()
        if not isinstance(observed, dict):
            raise RuntimeError("ODM authenticated-agent observation is malformed")
        last_seen_value = observed.get("last_seen_at")
        try:
            last_seen = datetime.fromisoformat(last_seen_value.replace("Z", "+00:00")) \
                if isinstance(last_seen_value, str) else None
        except ValueError:
            last_seen = None
        record = {
            "elapsed_seconds": round(max(0.0, observed_at - started), 3),
            "camera_id": observed.get("camera_id"),
            "camera_state": observed.get("camera_state"),
            "agent_container_status": observed.get("agent_container_status"),
            "agent_container_id": observed.get("agent_container_id"),
            "last_seen_at": last_seen_value,
        }
        observations.append(record)
        if observed_at >= deadline:
            raise TimeoutError(
                "ODM authenticated-agent observation completed after its deadline; "
                f"camera_id={camera_id} observations={observations[-4:]}"
            )
        if (record["camera_id"] == camera_id
                and record["camera_state"] == "online"
                and record["agent_container_status"] == "running"
                and record["agent_container_id"] == expected_agent_container_id
                and last_seen is not None and last_seen.tzinfo is not None
                and last_seen.astimezone(timezone.utc) > minimum_seen):
            return {"status": "PASS", "camera_id": camera_id,
                    "elapsed_seconds": record["elapsed_seconds"],
                    "observations": observations}

        remaining = deadline - observed_at
        wait(min(0.25, remaining))


def wait_for_device_command_ready(*, camera_id, probe, wait, timeout_seconds=30,
                                  monotonic=time.monotonic):
    """Use a read-only authorized command to observe the device WSS route.

    Only the canonical transient CAMERA_COMMAND_UNAVAILABLE response is retried.
    Authentication, authorization, malformed results, and other errors fail closed.
    """
    if (not isinstance(camera_id, str) or not camera_id
            or not callable(probe) or not callable(wait)
            or not isinstance(timeout_seconds, (int, float))
            or isinstance(timeout_seconds, bool)
            or not math.isfinite(timeout_seconds)
            or timeout_seconds <= 0 or timeout_seconds > 30):
        raise ValueError("ODM device-command readiness arguments are invalid")

    started = monotonic()
    deadline = started + timeout_seconds
    observations = []
    while True:
        remaining = deadline - monotonic()
        if remaining <= 0:
            raise TimeoutError(
                "ODM authenticated device command route did not become ready before deadline; "
                f"camera_id={camera_id} observations={observations[-4:]}"
            )
        result = probe(remaining)
        observed_at = monotonic()
        if (not isinstance(result, dict)
                or isinstance(result.get("status"), bool)
                or not isinstance(result.get("status"), int)
                or not isinstance(result.get("body"), dict)):
            raise RuntimeError("ODM device-command readiness observation is malformed")
        body = result["body"]
        error = body.get("error")
        error_code = error.get("code") if isinstance(error, dict) else None
        record = {"elapsed_seconds": round(max(0.0, observed_at - started), 3),
                  "http_status": result["status"], "error_code": error_code,
                  "response_type": body.get("type"), "camera_id": body.get("camera_id"),
                  "command": body.get("command"), "request_id_present": bool(body.get("request_id"))}
        observations.append(record)
        if observed_at >= deadline:
            raise TimeoutError(
                "ODM device-command readiness probe completed after its deadline; "
                f"camera_id={camera_id} observations={observations[-4:]}"
            )
        if (result["status"] == 200 and body.get("type") == "command_response"
                and body.get("camera_id") == camera_id
                and body.get("command") == "get_capabilities"
                and isinstance(body.get("request_id"), str) and body["request_id"]
                and body.get("success") is True
                and isinstance(body.get("payload"), dict)):
            return {"status": "PASS", "camera_id": camera_id,
                    "elapsed_seconds": record["elapsed_seconds"],
                    "observations": observations}
        if result["status"] != 503 or error_code != "CAMERA_COMMAND_UNAVAILABLE":
            raise RuntimeError(
                "ODM device-command readiness failed closed; "
                f"camera_id={camera_id} observation={record}"
            )
        remaining = deadline - observed_at
        wait(min(0.25, remaining))
