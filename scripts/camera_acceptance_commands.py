"""Semantic command-result checks shared by the isolated acceptance harness."""

from __future__ import annotations


class CommandResultError(AssertionError):
    def __init__(self, kind: str, message: str, result: dict[str, object]):
        super().__init__(message)
        self.kind = kind
        self.result = result


def publisher_timeout_result(camera: str, command_result: dict[str, object], message: str) -> dict[str, object]:
    return {
        "camera_id": camera,
        "command": "start_stream",
        "request_id": command_result.get("request_id"),
        "result": "FAIL",
        "kind": "publisher_timeout",
        "message": message[:240],
    }


def validate_command_result(camera: str, command: str, request_id: str,
                            status: int, payload: object) -> dict[str, object]:
    """Require transport, correlation and semantic success, returning a safe record."""
    record: dict[str, object] = {
        "camera_id": camera, "command": command, "request_id": request_id,
        "http_status": status,
    }
    if status != 200:
        record.update(result="FAIL", kind="transport", message="command HTTP request failed")
        raise CommandResultError("transport", f"{camera} {command} returned HTTP {status}", record)
    if not isinstance(payload, dict):
        record.update(result="FAIL", kind="malformed", message="command response was not a JSON object")
        raise CommandResultError("malformed", f"{camera} {command} returned a malformed response", record)
    response_id = payload.get("request_id")
    if isinstance(response_id, str):
        record["response_request_id"] = response_id
    execution = payload.get("execution") if isinstance(payload.get("execution"), dict) else None
    state = execution.get("state") if execution else None
    if response_id != request_id:
        record.update(result="FAIL", kind="correlation", message="command response correlation did not match request")
        raise CommandResultError("correlation", f"{camera} {command} response correlation mismatch", record)
    if not isinstance(payload.get("accepted"), bool) or state not in {"COMPLETED", "FAILED", "REJECTED"}:
        record.update(result="FAIL", kind="malformed", message="command response omitted accepted/execution state")
        raise CommandResultError("malformed", f"{camera} {command} response omitted semantic result", record)
    if payload["accepted"] is not True or state != "COMPLETED":
        error = execution.get("error") if execution and isinstance(execution.get("error"), dict) else {}
        code = error.get("code") if isinstance(error.get("code"), str) else "UNKNOWN"
        message = error.get("message") if isinstance(error.get("message"), str) else "command rejected"
        # Bound and allowlist-free text is used only for the synthetic command error;
        # credentials are never expected here and the evidence collector redacts them.
        record.update(result="FAIL", kind="semantic_rejection", accepted=payload["accepted"], execution_state=state,
                      error_code=code[:80], error_message=message[:240])
        raise CommandResultError("semantic_rejection", f"{camera} {command} rejected: {code}", record)
    record.update(result="PASS", accepted=True, execution_state=state)
    nested = execution.get("result") if execution else None
    if isinstance(nested, dict):
        record["result_state"] = {field: nested[field] for field in
            ("streaming", "stream_state", "stream_error") if field in nested}
    if command == "start_stream" and (not isinstance(nested, dict) or
            nested.get("streaming") is not True or nested.get("stream_state") != "STREAMING"):
        record.update(result="FAIL", kind="semantic_state", accepted=True, execution_state=state,
                      message="start_stream completed without STREAMING state")
        raise CommandResultError("semantic_state", f"{camera} start_stream completed without STREAMING state", record)
    return record
