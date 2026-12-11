"""Fail-closed evaluation primitives for ODM acceptance evidence.

This module intentionally has no Docker or platform side effects. Runtime
orchestration can use these functions to evaluate independently collected
observations without coupling result validity to process exit status.
"""

from __future__ import annotations

import hashlib
import json
import math
import os
import re
import secrets
import stat
import subprocess
import time
from collections import Counter
from datetime import datetime
from pathlib import Path
from typing import Any


VALID_STATUSES = {"PASS", "FAIL", "BLOCKED", "SKIPPED", "NOT RUN"}
REPOSITORY_ROOT = Path(__file__).resolve().parents[2]
INTEGRITY_SCHEMA = REPOSITORY_ROOT / "docs/camera-platform/acceptance/NEX-ODM-VERIFIER-INTEGRITY-SCHEMA-001.json"
REQUIRED_VI_MUTATIONS = tuple(f"VI-MUT-{index:03d}" for index in range(1, 9))
CANONICAL_IDENTITY_LIFECYCLE_CASES = tuple(f"ODM3-TC-ID-{index:02d}" for index in range(1, 15))
IDENTITY_CASE_EXPECTED_OUTCOMES = {
    **{f"ODM3-TC-ID-{number:02d}": "canonical-denial-with-zero-side-effects"
       for number in (2, 3, 5, 7, 8, 9, 11, 13)},
    "ODM3-TC-ID-01": "canonical-enrollment-with-authenticated-session-binding",
    "ODM3-TC-ID-04": "mismatched-identity-denied-without-rebinding",
    "ODM3-TC-ID-06": "claim-and-ticket-replay-denied",
    "ODM3-TC-ID-10": "active-credential-expiry-invalidates-session",
    "ODM3-TC-ID-12": "rotation-accepts-new-and-invalidates-old-session",
    "ODM3-TC-ID-14": "barrier-ordered-rotation-reconnect-uses-current-version",
}
ARTIFACT_PROFILES = {
    "odm-acceptance": {"host-summary", "browser-result", "source-provenance", "cleanup-record"},
    "odm-acceptance-full": {"host-summary", "browser-result", "source-provenance", "cleanup-record", "identity-lifecycle-results"},
    "subscriber-acceptance": {"host-summary", "source-provenance", "cleanup-record"},
    "mutation-qualification": {"mutation-results"},
    "verifier-self-test": {"self-test-results"},
}
MAX_SUBPROCESS_SECONDS = 600
MAX_SUBPROCESS_OUTPUT = 1024 * 1024
MAX_ARCHIVE_BYTES = 64 * 1024 * 1024


class EvidenceError(ValueError):
    """Evidence is absent, malformed, contradictory, or not bound to this run."""


def load_integrity_schema(path: Path = INTEGRITY_SCHEMA) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise EvidenceError("verification integrity schema is unavailable or malformed") from exc
    if not isinstance(value, dict) or value.get("schema_id") != "NEX-ODM-VERIFIER-INTEGRITY-SCHEMA-001":
        raise EvidenceError("verification integrity schema identity is invalid")
    if value.get("schema_version") != "1.2.0":
        raise EvidenceError("unsupported verification integrity schema version")
    return value


def _json_type_matches(value: Any, declared: str) -> bool:
    if declared == "identifier":
        return isinstance(value, str) and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._:-]{0,127}", value) is not None
    if declared == "rfc3339-utc":
        if not isinstance(value, str) or not re.fullmatch(
                r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z", value):
            return False
        try:
            datetime.fromisoformat(value.replace("Z", "+00:00"))
            return True
        except ValueError:
            return False
    if declared == "rfc3339-utc-offset":
        if not isinstance(value, str) or not re.fullmatch(
                r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|\+00:00)", value):
            return False
        try:
            datetime.fromisoformat(value.replace("Z", "+00:00"))
            return True
        except ValueError:
            return False
    if declared in {"nonempty-string", "nonempty-regex-string"}:
        return isinstance(value, str) and bool(value.strip()) and not any(ord(ch) < 32 for ch in value)
    if declared in {"integer", "nonnegative-integer", "positive-integer"}:
        return type(value) is int and (declared != "nonnegative-integer" or value >= 0) and (declared != "positive-integer" or value > 0)
    if declared == "number":
        return type(value) in (int, float) and math.isfinite(value)
    if declared == "boolean":
        return type(value) is bool
    if declared == "git-object-id":
        return isinstance(value, str) and re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", value) is not None
    if declared == "required-array":
        return isinstance(value, list)
    if declared == "required-object":
        return isinstance(value, dict)
    if declared == "boolean-array":
        return isinstance(value, list) and all(type(item) is bool for item in value)
    if declared == "nonnegative-integer":
        return type(value) is int and value >= 0
    if declared == "positive-integer":
        return type(value) is int and value > 0
    return False


def _validate_closed_object(value: Any, required: dict[str, Any], allowed: list[str], label: str) -> list[str]:
    if not isinstance(value, dict):
        return [f"{label} must be an object"]
    errors = []
    extra = sorted(set(value) - set(allowed))
    missing = sorted(set(required) - set(value))
    if extra:
        errors.append(f"{label} has unexpected properties: {', '.join(extra)}")
    if missing:
        errors.append(f"{label} is missing required properties: {', '.join(missing)}")
    for key, rule in required.items():
        if key not in value:
            continue
        item = value[key]
        if isinstance(rule, dict) and "const" in rule:
            if item != rule["const"]:
                errors.append(f"{label}.{key} has an unexpected value")
        elif isinstance(rule, dict) and "enum" in rule:
            if item not in rule["enum"]:
                errors.append(f"{label}.{key} has an unsupported value")
        elif isinstance(rule, dict) and rule.get("type") == "ordered-event-array":
            errors.extend(_validate_ordered_event_array(item, rule, f"{label}.{key}"))
        elif isinstance(rule, str) and not _json_type_matches(item, rule):
            errors.append(f"{label}.{key} has an invalid type or value")
    return errors


def _validate_ordered_event_array(value: Any, schema: dict[str, Any], label: str) -> list[str]:
    events_schema = schema.get("items")
    if not isinstance(value, list) or not isinstance(events_schema, list) or len(value) != len(events_schema):
        return [f"{label} is missing, malformed, or incomplete"]
    errors = []
    elapsed = []
    for index, (event, declared) in enumerate(zip(value, events_schema)):
        if not isinstance(declared, dict):
            return [f"{label} schema is malformed"]
        errors.extend(_validate_closed_object(event, declared.get("required", {}),
            declared.get("allowed_properties", []), f"{label}[{index}]"))
        if isinstance(event, dict):
            observed_elapsed = event.get("elapsed_seconds")
            if type(observed_elapsed) in (int, float) and math.isfinite(observed_elapsed):
                elapsed.append(float(observed_elapsed))
            if event.get("event") != declared.get("id"):
                errors.append(f"{label} event order is invalid")
    if len(elapsed) != len(events_schema) or elapsed != sorted(elapsed):
        errors.append(f"{label} elapsed times are invalid or not nondecreasing")
    return errors


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def source_tree_fingerprint(repository: Path, commit: str, *, require_clean: bool = True) -> str:
    """Hash tracked tree paths, modes, and bytes using the VI-001 framed form."""
    if not isinstance(commit, str) or not re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", commit):
        raise EvidenceError("expected source commit object ID is malformed")
    status = subprocess.run(["git", "-C", str(repository), "status", "--porcelain=v1", "--untracked-files=normal"],
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10, check=False)
    if status.returncode or (require_clean and status.stdout):
        raise EvidenceError("source tree must be clean before fingerprinting")
    listed = subprocess.run(["git", "-C", str(repository), "ls-tree", "-rz", "--full-tree", commit],
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10, check=False)
    if listed.returncode:
        raise EvidenceError("cannot enumerate expected source tree")
    entries = []
    for record in listed.stdout.split(b"\0"):
        if not record:
            continue
        metadata, raw_path = record.split(b"\t", 1)
        mode, kind, object_id = metadata.split(b" ", 2)
        if kind != b"blob" or mode not in {b"100644", b"100755", b"120000"}:
            continue
        entries.append((raw_path, int(mode, 8), object_id.decode("ascii")))
    digest = hashlib.sha256()
    digest.update(b"NEX-VI-SOURCE-v1\0")
    for raw_path, mode, object_id in sorted(entries, key=lambda item: item[0]):
        blob = subprocess.run(["git", "-C", str(repository), "cat-file", "blob", object_id],
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10, check=False)
        if blob.returncode:
            raise EvidenceError("cannot read expected source blob")
        digest.update(len(raw_path).to_bytes(8, "big"))
        digest.update(raw_path)
        digest.update(mode.to_bytes(4, "big"))
        digest.update(len(blob.stdout).to_bytes(8, "big"))
        digest.update(blob.stdout)
    return digest.hexdigest()


def new_run_id() -> str:
    return secrets.token_hex(16)


def load_json(path: Path) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError as exc:
        raise EvidenceError(f"required evidence is missing: {path.name}") from exc
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise EvidenceError(f"required evidence is unreadable: {path.name}") from exc
    if not isinstance(value, dict):
        raise EvidenceError("evidence root must be a JSON object")
    return value


def validate_case_results(
    cases: list[dict[str, Any]],
    required_case_ids: list[str],
    *,
    expected_source_sha: str,
) -> dict[str, Any]:
    """Validate complete, unique, passing mandatory cases for one exact source."""
    if not isinstance(cases, list):
        raise EvidenceError("cases must be a list")
    strict_odm = any(isinstance(item, str) and item.startswith("ODM-ACC-") for item in required_case_ids)
    if (not isinstance(expected_source_sha, str) or not expected_source_sha
            or (strict_odm and not re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", expected_source_sha))):
        raise EvidenceError("expected source SHA is required")
    if not isinstance(required_case_ids, list) or not required_case_ids or any(not isinstance(item, str) or not item for item in required_case_ids):
        raise EvidenceError("required case ID inventory must be nonempty and well-formed")
    if len(set(required_case_ids)) != len(required_case_ids):
        raise EvidenceError("required case ID inventory contains duplicates")

    ids = []
    status_by_id = {}
    errors = []
    for index, case in enumerate(cases):
        if not isinstance(case, dict):
            errors.append(f"case[{index}] is not an object")
            continue
        case_id = case.get("id")
        status = case.get("status")
        source_sha = case.get("source_sha")
        if not isinstance(case_id, str) or not case_id.strip():
            errors.append(f"case[{index}] has no case identifier")
            continue
        ids.append(case_id)
        if not isinstance(status, str) or status not in VALID_STATUSES:
            errors.append(f"{case_id}: unsupported status")
        elif status != "PASS":
            errors.append(f"{case_id}: status is {status}")
        status_by_id[case_id] = status
        if source_sha != expected_source_sha:
            errors.append(f"{case_id}: source SHA mismatch")
        if not isinstance(source_sha, str) or not source_sha:
            errors.append(f"{case_id}: source SHA is missing")
        if case.get("required_observations_complete") is False:
            errors.append(f"{case_id}: required observations are incomplete")
        case_schema = load_integrity_schema()["case_schemas"].get(case_id) if strict_odm else None
        if case_schema:
            errors.extend(validate_case_schema(case, case_schema, case_id))
        elif case_id.startswith("ODM-ACC-"):
            errors.append(f"{case_id}: no mandatory registry schema exists")

    duplicate_ids = sorted(case_id for case_id, count in Counter(ids).items() if count > 1)
    missing_ids = sorted(set(required_case_ids) - set(ids))
    unexpected_ids = sorted(set(ids) - set(required_case_ids))
    if duplicate_ids:
        errors.append("duplicate case IDs: " + ", ".join(duplicate_ids))
    if missing_ids:
        errors.append("missing required case IDs: " + ", ".join(missing_ids))
    if unexpected_ids:
        errors.append("unexpected case IDs: " + ", ".join(unexpected_ids))

    return {
        "status": "PASS" if not errors else (
            "FAIL" if any(status == "FAIL" for status in status_by_id.values()) else "BLOCKED"
        ),
        "errors": errors,
        "required_case_ids": list(required_case_ids),
        "observed_case_ids": ids,
        "case_statuses": status_by_id,
        "missing_case_ids": missing_ids,
        "non_pass_case_ids": sorted(case_id for case_id, status in status_by_id.items()
                                     if status != "PASS"),
    }


def validate_case_schema(case: dict[str, Any], schema: dict[str, Any], case_id: str) -> list[str]:
    """Apply the versioned closed case schema before any semantic evaluation."""
    errors = []
    allowed = schema.get("allowed_properties")
    required = schema.get("case_required")
    if not isinstance(allowed, list) or not isinstance(required, dict):
        return [f"{case_id}: registry case schema is malformed"]
    errors.extend(_validate_closed_object(case, required, allowed, case_id))
    event_rule = schema.get("required", {}).get("events")
    if isinstance(event_rule, dict) and event_rule.get("type") == "ordered-event-array":
        errors.extend(_validate_ordered_event_array(case.get("events"), event_rule, f"{case_id}.events"))
    semantic = schema.get("semantic_constraints", {})
    if not isinstance(semantic, dict):
        return [*errors, f"{case_id}: registry semantic constraints are malformed"]
    for field, expected in semantic.items():
        if field in case and case[field] != expected:
            errors.append(f"{case_id}: semantic observation {field} does not meet its required value")
    shape = schema.get("observation_shape")
    if shape == "array":
        observations = case.get("observations")
        item_required = schema.get("item_required")
        item_allowed = schema.get("allowed_item_properties")
        if not isinstance(observations, list) or len(observations) < schema.get("minimum_items", 0):
            errors.append(f"{case_id}: observations are missing or incomplete")
        elif not isinstance(item_required, dict) or not isinstance(item_allowed, list):
            errors.append(f"{case_id}: registry observation schema is malformed")
        else:
            for index, observed in enumerate(observations):
                errors.extend(_validate_closed_object(observed, item_required, item_allowed,
                                                      f"{case_id}.observations[{index}]"))
    elif shape == "object":
        for field, declared in schema.get("required", {}).items():
            if field not in case:
                errors.append(f"{case_id}: required observation {field} is missing")
            elif isinstance(declared, str) and not _json_type_matches(case[field], declared):
                errors.append(f"{case_id}: required observation {field} has invalid type")
    else:
        errors.append(f"{case_id}: registry observation shape is invalid")
    return errors


def evaluate_browser_result(
    result: dict[str, Any],
    *,
    required_case_ids: list[str],
    expected_source_sha: str,
    expected_project: str,
    expected_source_fingerprint: str | None = None,
    expected_run_id: str | None = None,
    expected_task_id: str | None = None,
    expected_specifications: dict[str, str] | None = None,
    expected_identities: list[dict[str, str]] | None = None,
    expected_invalid_enrollment_target: dict[str, str] | None = None,
    expected_media_path: str | None = None,
    host_media_path_observation: dict[str, Any] | None = None,
    browser_exit_code: int = 0,
) -> dict[str, Any]:
    """Reconcile browser process semantics, case results and cleanup."""
    errors = []
    is_odm = any(isinstance(item, str) and item.startswith("ODM-ACC-") for item in required_case_ids)
    if result.get("source_sha") != expected_source_sha:
        errors.append("browser result source SHA mismatch")
    if not expected_project or result.get("project") != expected_project:
        errors.append("browser result project mismatch")
    fingerprint = result.get("source_fingerprint")
    if is_odm and (not isinstance(fingerprint, str) or not re.fullmatch(r"[0-9a-f]{64}", fingerprint)
            or not isinstance(expected_source_fingerprint, str)
            or fingerprint != expected_source_fingerprint):
        errors.append("browser result source fingerprint is missing, malformed, or mismatched")
    if is_odm and (not isinstance(result.get("run_id"), str) or not re.fullmatch(r"[0-9a-f]{32}", result["run_id"])
            or not isinstance(expected_run_id, str) or result.get("run_id") != expected_run_id):
        errors.append("browser result run identity is missing or mismatched")
    if is_odm and (not isinstance(expected_identities, list) or len(expected_identities) != 2
            or any(not isinstance(item, dict) for item in expected_identities)):
        errors.append("host-established expected device/subscriber identity map is missing")
    if is_odm:
        metadata = {
            "task_id": expected_task_id,
            "specification": (expected_specifications or {}).get("specification"),
            "specification_version": (expected_specifications or {}).get("specification_version"),
            "harness_specification": (expected_specifications or {}).get("harness_specification"),
            "harness_specification_version": (expected_specifications or {}).get("harness_specification_version"),
            "slice_specification": (expected_specifications or {}).get("slice_specification"),
            "slice_specification_version": (expected_specifications or {}).get("slice_specification_version"),
            "integrity_schema_version": (expected_specifications or {}).get("integrity_schema_version"),
        }
        if any(not isinstance(value, str) or not value.strip() for value in metadata.values()):
            errors.append("host-established task and specification metadata is missing")
        elif any(result.get(key) != value for key, value in metadata.items()):
            errors.append("browser task or specification metadata is missing or mismatched")
    if browser_exit_code != 0:
        errors.append("browser process did not exit successfully")
    overall = result.get("status")
    if overall not in VALID_STATUSES:
        errors.append("browser result has unsupported overall status")
    elif overall != "PASS":
        errors.append(f"browser result overall status is {overall}")

    cleanup = result.get("cleanup")
    if (not isinstance(cleanup, dict) or cleanup.get("status") != "PASS"
            or cleanup.get("readers_removed") is not True):
        errors.append("browser cleanup is missing or not PASS")

    try:
        case_result = validate_case_results(
            result.get("cases"), required_case_ids, expected_source_sha=expected_source_sha
        )
    except EvidenceError as exc:
        errors.append(str(exc))
        case_result = {"status": "BLOCKED", "errors": [str(exc)],
                       "case_statuses": {}, "missing_case_ids": list(required_case_ids),
                       "non_pass_case_ids": []}
    errors.extend(case_result["errors"])
    if any(isinstance(case_id, str) and case_id.startswith("ODM-ACC-")
           for case_id in required_case_ids):
        errors.extend(validate_odm_browser_observations(
            result, expected_identities=expected_identities,
            expected_invalid_enrollment_target=expected_invalid_enrollment_target,
            expected_media_path=expected_media_path,
            host_media_path_observation=host_media_path_observation,
            expected_source_sha=expected_source_sha,
            expected_source_fingerprint=expected_source_fingerprint,
            expected_run_id=expected_run_id, expected_project=expected_project))
    cases = result.get("cases")
    if not isinstance(cases, list):
        cases = []
    non_pass_case_ids = [case.get("id") for case in cases
                         if isinstance(case, dict) and case.get("status") != "PASS"]
    if non_pass_case_ids:
        errors.append("browser result contains non-PASS case results")
    subscribers = result.get("subscribers")
    if not isinstance(subscribers, list) or len(subscribers) != 2:
        errors.append("browser result must contain two subscriber observations")
    else:
        subscriber_ids = [item.get("subscriber_id") for item in subscribers if isinstance(item, dict)]
        tenant_ids = [item.get("tenant_id") for item in subscribers if isinstance(item, dict)]
        device_ids = [item.get("device_id") for item in subscribers if isinstance(item, dict)]
        if (len(subscriber_ids) != 2 or not all(isinstance(item, str) and item.strip() for item in subscriber_ids)
                or len(set(subscriber_ids)) != 2
                or (is_odm and (len(tenant_ids) != 2 or not all(isinstance(item, str) and item.strip() for item in tenant_ids)
                or len(set(tenant_ids)) != 2
                or len(device_ids) != 2 or not all(isinstance(item, str) and item.strip() for item in device_ids)
                or len(set(device_ids)) != 2))):
            errors.append("browser subscriber identities are not independent")
        for item in (subscribers if is_odm else []):
            if not isinstance(item, dict):
                continue
            rounds = item.get("restart_rounds")
            grants = item.get("grants")
            renewals = item.get("renewals")
            if not isinstance(rounds, list) or [r.get("round") for r in rounds if isinstance(r, dict)] != [1, 2, 3, 4, 5]:
                errors.append("browser restart rounds are missing, malformed, or duplicated")
            if not isinstance(grants, list) or item.get("grant_count") != len(grants):
                errors.append("browser grant count does not match grant observations")
            if not isinstance(renewals, list) or len([r for r in renewals if isinstance(r, dict) and r.get("status") == 200]) < 2:
                errors.append("browser evidence has fewer than two successful renewals")
    hard_failure = (
        result.get("status") == "FAIL"
        or browser_exit_code != 0
        or (isinstance(cleanup, dict) and cleanup.get("status") == "FAIL")
        or any(status == "FAIL" for status in case_result["case_statuses"].values())
    )
    return {
        "status": "PASS" if not errors else ("FAIL" if hard_failure else "BLOCKED"),
        "errors": errors,
        "case_result": case_result,
        "cleanup_status": cleanup.get("status") if isinstance(cleanup, dict) else None,
        "valid": not errors,
    }


def validate_odm_browser_observations(result: dict[str, Any], *,
                                      expected_identities: list[dict[str, str]] | None = None,
                                      expected_invalid_enrollment_target: dict[str, str] | None = None,
                                      expected_media_path: str | None = None,
                                      host_media_path_observation: dict[str, Any] | None = None,
                                      expected_source_sha: str | None = None,
                                      expected_source_fingerprint: str | None = None,
                                      expected_run_id: str | None = None,
                                      expected_project: str | None = None) -> list[str]:
    """Check security/media semantics in the same schema the host accepts."""
    errors: list[str] = []
    subscribers = result.get("subscribers")
    cases = result.get("cases")
    if not isinstance(subscribers, list) or not isinstance(cases, list):
        return ["browser subscriber/case observations are missing"]
    if len(subscribers) != 2 or any(not isinstance(item, dict) for item in subscribers):
        return ["browser must include two subscriber observation objects"]
    subscriber_ids = [item.get("subscriber_id") for item in subscribers]
    camera_ids = [item.get("camera_id") for item in subscribers]
    if (not all(isinstance(value, str) and value for value in subscriber_ids)
            or len(set(subscriber_ids)) != 2):
        errors.append("subscriber identities are not independent")
    if (not all(isinstance(value, str) and value for value in camera_ids)
            or len(set(camera_ids)) != 2):
        errors.append("camera identities are not independent")
    identity_fields = ("subscriber_id", "tenant_id", "device_id", "camera_id")
    if (not isinstance(expected_identities, list) or len(expected_identities) != 2
            or any(not isinstance(item, dict) or any(not _json_type_matches(item.get(key), "identifier")
                for key in identity_fields) for item in expected_identities)):
        errors.append("host identity bindings are malformed")
    elif any(any(observed.get(key) != expected.get(key) for key in identity_fields)
             for observed, expected in zip(subscribers, expected_identities)):
        errors.append("subscriber, tenant, device, or camera identity does not match host expectation")
    target_fields = ("device_id", "camera_id")
    if (not isinstance(expected_invalid_enrollment_target, dict)
            or set(expected_invalid_enrollment_target) != set(target_fields)
            or any(not _json_type_matches(expected_invalid_enrollment_target.get(key), "identifier")
                   for key in target_fields)):
        errors.append("host-pinned invalid-enrollment target is missing or malformed")
        expected_target = None
    else:
        expected_target = expected_invalid_enrollment_target
        if (not isinstance(expected_identities, list) or not expected_identities
                or expected_identities[0].get("device_id") != expected_target["device_id"]
                or expected_identities[0].get("camera_id") != expected_target["camera_id"]):
            errors.append("host-pinned invalid-enrollment target does not match host identity mapping")
    case_by_id = {item.get("id"): item for item in cases
                  if isinstance(item, dict) and isinstance(item.get("id"), str)}

    ownership = case_by_id.get("ODM-ACC-TC-006", {}).get("observations")
    if not isinstance(ownership, list) or len(ownership) != 2:
        errors.append("owned-camera case lacks two subscriber observations")
    else:
        for subscriber, observed in zip(subscribers, ownership):
            if (not isinstance(observed, dict)
                    or observed.get("subscriber_id") != subscriber.get("subscriber_id")
                    or observed.get("camera_id") != subscriber.get("camera_id")
                    or observed.get("owned_camera_count") != 1):
                errors.append("owned-camera evidence is missing or bound to the wrong identity")
                break

    playback = case_by_id.get("ODM-ACC-TC-007", {}).get("observations")
    if not isinstance(playback, list) or len(playback) != 2:
        errors.append("initial playback case lacks two feed observations")
    else:
        for subscriber, observed in zip(subscribers, playback):
            if (not isinstance(observed, dict)
                    or observed.get("subscriber_id") != subscriber.get("subscriber_id")
                    or observed.get("camera_id") != subscriber.get("camera_id")
                    or observed.get("codec") != "VP8"
                    or not isinstance(observed.get("decoded_frames"), int)
                    or observed.get("decoded_frames", 0) <= 0
                    or not isinstance(observed.get("content_fingerprint"), str)
                    or not observed.get("content_fingerprint")):
                errors.append("initial playback evidence is frozen, missing, or bound to the wrong feed")
                break
        fingerprints = [item.get("content_fingerprint") for item in playback if isinstance(item, dict)]
        if len(fingerprints) != 2 or fingerprints[0] == fingerprints[1]:
            errors.append("camera feed content is not distinct")

    sustained = case_by_id.get("ODM-ACC-TC-007-60S", {})
    changed = sustained.get("content_changed")
    if (not _json_type_matches(sustained.get("advancing_seconds"), "number")
            or sustained.get("advancing_seconds", 0) < 60
            or not isinstance(changed, list) or len(changed) != 2
            or not all(value is True for value in changed)):
        errors.append("60-second advancing decoded video evidence is incomplete")
    for subscriber in subscribers:
        initial = subscriber.get("initial")
        final = subscriber.get("final_60s")
        if (not isinstance(initial, dict) or not isinstance(final, dict)
                or not _json_type_matches(initial.get("decoded_frames"), "nonnegative-integer")
                or not _json_type_matches(final.get("decoded_frames"), "nonnegative-integer")
                or final.get("decoded_frames", 0) <= initial.get("decoded_frames", 0)
                or not _json_type_matches(initial.get("current_time"), "number")
                or not _json_type_matches(final.get("current_time"), "number")
                or final.get("current_time", 0) <= initial.get("current_time", 0)):
            errors.append("per-subscriber decoded frame or media time did not advance for 60 seconds")
            break

    denials = result.get("authorization_denials")
    tenant_case = case_by_id.get("ODM-ACC-TC-009", {})
    if (tenant_case.get("directions") != 2 or not isinstance(denials, list) or len(denials) != 2
            or any(not isinstance(item, dict) or item.get("camera_list_excluded") is not True
                   or item.get("detail_status") != 403 or item.get("grant_status") != 403
                   or item.get("command_status") != 403 for item in denials)):
        errors.append("cross-tenant discovery, playback, or command denial evidence is incomplete")
    elif any(
        item.get("subscriber_id") != subscriber.get("subscriber_id")
        or item.get("other_subscriber_id") != subscribers[1 - index].get("subscriber_id")
        or item.get("camera_id") != subscribers[1 - index].get("camera_id")
        or item.get("other_camera_id") != subscribers[1 - index].get("camera_id")
        for index, (subscriber, item) in enumerate(zip(subscribers, denials))
    ):
        errors.append("cross-tenant denial evidence is not bound to the opposite subscriber and camera")
    foreign = case_by_id.get("ODM-ACC-TC-009-FOREIGN-GRANT", {})
    foreign_denials = result.get("cross_grant_whep_denials")
    if (foreign.get("directions") != 2 or not isinstance(foreign_denials, list)
            or len(foreign_denials) != 2 or any(
                not isinstance(item, dict) or item.get("status") not in (401, 403)
                or item.get("reader_set_unchanged") is not True
                or item.get("grant_cleanup_status") != 204 for item in foreign_denials)):
        errors.append("cross-tenant WHEP grant denial evidence is incomplete")
    elif any(
        item.get("subscriber_id") != subscribers[index].get("subscriber_id")
        or item.get("camera_id") != subscribers[index].get("camera_id")
        or item.get("grant_owner_subscriber_id") != subscribers[1 - index].get("subscriber_id")
        or item.get("subscriber_id") == item.get("grant_owner_subscriber_id")
        for index, item in enumerate(foreign_denials)
    ):
        errors.append("cross-tenant WHEP denial evidence is not bound to the requester, opposite grant owner, and camera")

    enrollment = case_by_id.get("ODM-ACC-TC-002", {})
    permitted_enrollment_states = {"offline", "disconnected", "unauthenticated"}
    enrollment_events = enrollment.get("events")
    expected_enrollment_events = ["invalid-enrollment-observation-start",
        "media-signaling-status-observed", "owner-start-stream-issued",
        "owner-command-returned", "publisher-reader-absence-confirmed"]
    observed_enrollment_events = []
    elapsed_values = []
    utc_values = []
    if isinstance(enrollment_events, list):
        for event in enrollment_events:
            if not isinstance(event, dict):
                continue
            observed_enrollment_events.append(event.get("event"))
            elapsed = event.get("elapsed_seconds")
            if _json_type_matches(elapsed, "number") and elapsed >= 0:
                elapsed_values.append(float(elapsed))
            at_utc = event.get("at_utc")
            if _json_type_matches(at_utc, "rfc3339-utc-offset"):
                utc_values.append(datetime.fromisoformat(at_utc.replace("Z", "+00:00")))
    command_event = next((event for event in enrollment_events if isinstance(event, dict)
                          and event.get("event") == "owner-command-returned"), None) \
        if isinstance(enrollment_events, list) else None
    signaling_event = next((event for event in enrollment_events if isinstance(event, dict)
                            and event.get("event") == "media-signaling-status-observed"), None) \
        if isinstance(enrollment_events, list) else None
    claimed_absence = enrollment.get("publisher_absent_for_seconds")
    timeline_valid = False
    if (len(elapsed_values) == len(expected_enrollment_events)
            and len(utc_values) == len(expected_enrollment_events)
            and elapsed_values == sorted(elapsed_values)
            and utc_values == sorted(utc_values)):
        monotonic_interval = elapsed_values[4] - elapsed_values[3]
        utc_interval = (utc_values[4] - utc_values[3]).total_seconds()
        timeline_valid = (monotonic_interval >= 30.0 and utc_interval >= 30.0
                          and _json_type_matches(claimed_absence, "number")
                          and claimed_absence >= 30.0
                          and claimed_absence <= monotonic_interval
                          and claimed_absence <= utc_interval)
    expected_target_camera = expected_target.get("camera_id") if expected_target else None
    target_bound = bool(expected_target_camera) and (
        enrollment.get("signaling_camera_id_before") == expected_target_camera
        and enrollment.get("signaling_camera_id_after") == expected_target_camera
        and isinstance(enrollment_events, list) and len(enrollment_events) == 5
        and isinstance(enrollment_events[2], dict)
        and enrollment_events[2].get("camera_id") == expected_target_camera
        and isinstance(enrollment_events[3], dict)
        and enrollment_events[3].get("camera_id") == expected_target_camera
        and enrollment.get("media_path_camera_id") == expected_target_camera)
    host_media_valid = (
        isinstance(host_media_path_observation, dict)
        and host_media_path_observation.get("status") == "PASS"
        and host_media_path_observation.get("camera_id") == expected_target_camera
        and host_media_path_observation.get("path") == expected_media_path
        and bool(expected_media_path)
        and host_media_path_observation.get("ready") is False
        and host_media_path_observation.get("publisher") is False
        and type(host_media_path_observation.get("readers")) is int
        and host_media_path_observation.get("readers") == 0
        and host_media_path_observation.get("project") == expected_project
        and host_media_path_observation.get("run_id") == expected_run_id
        and host_media_path_observation.get("source_sha") == expected_source_sha
        and host_media_path_observation.get("source_fingerprint") == expected_source_fingerprint)
    if not timeline_valid:
        errors.append("invalid-enrollment publisher absence duration is not corroborated by the ordered monotonic and UTC timeline")
    if not target_bound or not host_media_valid:
        errors.append("invalid-enrollment signaling, owner command, or host media path is not bound to the host-pinned target")
    if (not _json_type_matches(claimed_absence, "number")
            or not timeline_valid
            or enrollment.get("reader_set_unchanged") is not True
            or type(enrollment.get("owner_command_status")) is not int
            or not isinstance(enrollment.get("events"), list) or not enrollment.get("events")
            or observed_enrollment_events != expected_enrollment_events
            or len(elapsed_values) != len(expected_enrollment_events)
            or elapsed_values != sorted(elapsed_values)
            or not isinstance(command_event, dict)
            or command_event.get("http_status") != enrollment.get("owner_command_status")
            or not isinstance(signaling_event, dict)
            or signaling_event.get("state") != enrollment.get("signaling_state_before_owner_command")
            or enrollment.get("agent_container_status_after_observation") not in {"running", "exited"}
            or not target_bound or not host_media_valid
            or enrollment.get("signaling_state_before_owner_command") not in permitted_enrollment_states
            or enrollment.get("signaling_state_after_observation") not in permitted_enrollment_states):
        errors.append("invalid-enrollment publication-denial evidence is incomplete")

    for subscriber in subscribers:
        rounds = subscriber.get("restart_rounds")
        if not isinstance(rounds, list) or len(rounds) != 5 or any(
            not isinstance(item, dict) or type(item.get("round")) is not int or item.get("round") != index
            or item.get("reader_reacquired") is not True
            or item.get("grant_issued") is not True
            or type(item.get("decoded_frames")) is not int
            or item.get("decoded_frames", 0) <= 0
            for index, item in enumerate(rounds, start=1)
        ):
            errors.append("five playback stop/restart observations are incomplete")
            break
        logout = subscriber.get("logout_revocation")
        if (not isinstance(logout, dict) or logout.get("session_status") != 401
                or logout.get("renewal_status") != 401 or logout.get("whep_replay_status") != 401
                or logout.get("relogin") != "PASS" or logout.get("playback_recovered") is not True):
            errors.append("logout revocation and fresh-login recovery evidence is incomplete")
            break
    restart_case = case_by_id.get("ODM-ACC-TC-008", {})
    if (restart_case.get("restart_rounds_per_subscriber") != 5
            or restart_case.get("reader_cleanup_each_stop") is not True):
        errors.append("stop/restart reader cleanup evidence is incomplete")
    cleanup = result.get("cleanup")
    if not isinstance(cleanup, dict) or cleanup.get("readers_removed") is not True:
        errors.append("media reader cleanup evidence is incomplete")
    return errors


def aggregate_mandatory_results(results: list[dict[str, Any]]) -> str:
    """Aggregate mandatory results without treating missing/unknown as success."""
    if not isinstance(results, list) or not results:
        return "BLOCKED"
    statuses = []
    for result in results:
        if not isinstance(result, dict) or not isinstance(result.get("status"), str):
            statuses.append("BLOCKED")
        elif result["status"] == "FAIL":
            statuses.append("FAIL")
        elif result["status"] == "PASS":
            statuses.append("PASS")
        else:
            statuses.append("BLOCKED")
    if "FAIL" in statuses:
        return "FAIL"
    return "PASS" if statuses and all(status == "PASS" for status in statuses) else "BLOCKED"


def evaluate_odm_run_summary(
    summary: dict[str, Any], *, expected_source_sha: str,
    expected_project: str, required_gates: list[str],
    expected_run_id: str | None = None,
    expected_source_fingerprint: str | None = None,
    expected_media_paths: list[str] | None = None,
    artifact_root: Path | None = None,
    expected_identity_case_ids: list[str] | None = None,
    expected_identity_map: dict[str, dict[str, str]] | None = None,
) -> dict[str, Any]:
    """Evaluate the production host-run summary before it can report PASS."""
    errors: list[str] = []
    strict_integrity = expected_run_id is not None
    if (not isinstance(expected_source_sha, str)
            or not re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", expected_source_sha)
            or summary.get("source_sha") != expected_source_sha):
        errors.append("run summary source SHA mismatch")
    if strict_integrity and (not isinstance(expected_source_fingerprint, str)
            or not re.fullmatch(r"[0-9a-f]{64}", expected_source_fingerprint)
            or summary.get("source_fingerprint") != expected_source_fingerprint):
        errors.append("run summary source fingerprint is missing or mismatched")
    if summary.get("source_dirty") is not False:
        errors.append("run summary source tree is dirty")
    if (not isinstance(expected_project, str) or not expected_project
            or summary.get("project") != expected_project
            or (strict_integrity and (not isinstance(expected_run_id, str)
                or not re.fullmatch(r"[0-9a-f]{32}", expected_run_id)
                or summary.get("run_id") != expected_run_id))
            or (not strict_integrity and summary.get("run_id") != expected_project)):
        errors.append("run summary project/run identifier mismatch")
    if summary.get("error") is not None:
        errors.append("run summary contains an execution error")
    if summary.get("resource_gate") != "PASS":
        errors.append("resource preflight did not pass")
    if summary.get("isolation") != "PASS":
        errors.append("runtime isolation did not pass")
    cleanup = summary.get("cleanup")
    if not isinstance(cleanup, dict) or cleanup.get("status") != "PASS":
        errors.append("task-owned cleanup did not pass")
    else:
        remaining = cleanup.get("owned_resources_after")
        required_resources = (("containers", "networks", "volumes", "agent_processes", "media_readers", "media_publishers")
                              if strict_integrity else ("containers", "networks", "volumes"))
        if (not isinstance(remaining, dict)
                or set(remaining) != set(required_resources)
                or any(type(remaining.get(key)) is not int or remaining[key] != 0 for key in required_resources)):
            errors.append("task-owned containers, networks, or volumes remain")
        if strict_integrity:
            inventory = cleanup.get("media_inventory")
            paths = inventory.get("paths") if isinstance(inventory, dict) else None
            if (not isinstance(inventory, dict) or inventory.get("status") != "PASS"
                    or not isinstance(paths, dict) or not paths
                    or any(not isinstance(item, dict) or item.get("ready") is not False
                           or type(item.get("readers")) is not int or item["readers"] != 0
                           or item.get("publisher") is not False for item in paths.values())):
                errors.append("direct MediaMTX inventory did not prove zero readers and publishers")
            if (not isinstance(expected_media_paths, list) or not expected_media_paths
                    or any(not isinstance(path, str) or not path for path in expected_media_paths)
                    or len(set(expected_media_paths)) != len(expected_media_paths)
                    or isinstance(paths, dict) and set(paths) != set(expected_media_paths)):
                errors.append("direct MediaMTX inventory path set differs from independently expected paths")
    matrix = summary.get("acceptance")
    if not isinstance(matrix, dict):
        errors.append("acceptance matrix is missing")
    else:
        missing = [gate for gate in required_gates if matrix.get(gate) != "PASS"]
        if missing:
            errors.append("required acceptance gates are not PASS: " + ", ".join(missing))
    # Full ODM qualification requires a host-pinned identity-lifecycle slice.
    # Smoke runs intentionally do not claim this gate and remain independent.
    if "ODM credential lifecycle and revocation" in required_gates:
        lifecycle = summary.get("identity_lifecycle")
        lifecycle_artifact = None
        if artifact_root is not None:
            try:
                lifecycle_artifact = load_json(artifact_root / "identity-lifecycle-results.json")
            except EvidenceError:
                lifecycle_artifact = None
        raw_cases = (lifecycle_artifact.get("results")
                     if isinstance(lifecycle_artifact, dict)
                     and lifecycle_artifact.get("schema_version") == "1.0.0" else None)
        errors.extend(validate_identity_lifecycle_bundle(
            lifecycle,
            expected_case_ids=expected_identity_case_ids,
            expected_source_sha=expected_source_sha,
            expected_source_fingerprint=expected_source_fingerprint,
            expected_run_id=expected_run_id,
            expected_project=expected_project,
            expected_identity_map=expected_identity_map,
            raw_case_evidence=raw_cases,
        ))
    snapshots = summary.get("resource_snapshots")
    if not isinstance(snapshots, list) or not snapshots:
        errors.append("no task-owned runtime resource samples were recorded")
    elif any(
        not isinstance(snapshot, dict) or snapshot.get("stats_status") != "PASS"
        or not isinstance(snapshot.get("stats"), list) or not snapshot["stats"]
        for snapshot in snapshots
    ):
        errors.append("one or more task-owned runtime resource samples were incomplete")
    if isinstance(snapshots, list) and any(
        isinstance(container, dict) and container.get("oom_killed") is True
        for snapshot in snapshots if isinstance(snapshot, dict)
        for container in snapshot.get("containers", [])
    ):
        errors.append("a task-owned container was OOM-killed")
    manifest = summary.get("artifacts")
    if strict_integrity and not isinstance(manifest, dict):
        errors.append("host artifact manifest is missing")
    elif manifest is not None:
        if artifact_root is None:
            errors.append("host artifact root is unavailable")
        else:
            artifact_profile = ("odm-acceptance-full"
                if "ODM credential lifecycle and revocation" in required_gates else "odm-acceptance")
            errors.extend(validate_artifact_manifest(
                manifest, artifact_root, profile=artifact_profile,
                expected_run_id=expected_run_id, expected_source_sha=expected_source_sha,
                expected_source_fingerprint=expected_source_fingerprint, expected_project=expected_project))
    harness_integrity = summary.get("harness_integrity")
    required_fixture_ids = set(load_integrity_schema()["harness_negative_fixtures"])
    observed_fixture_ids = (set(harness_integrity.get("fixture_ids", []))
                             if isinstance(harness_integrity, dict)
                             and isinstance(harness_integrity.get("fixture_ids"), list)
                             and all(isinstance(item, str) for item in harness_integrity["fixture_ids"])
                             else set())
    if ((strict_integrity and not isinstance(harness_integrity, dict))
            or (isinstance(harness_integrity, dict) and (harness_integrity.get("status") != "PASS"
                or observed_fixture_ids != required_fixture_ids))):
        errors.append("harness negative-verification integrity is missing, incomplete, or failed")
    cases = summary.get("cases")
    if not isinstance(cases, list) or not cases:
        errors.append("no browser acceptance case result was recorded")
    elif any(
        not isinstance(case, dict) or case.get("exit_code") != 0
        or not isinstance(case.get("structured_result"), dict)
        or case["structured_result"].get("valid") is not True
        for case in cases
    ):
        errors.append("browser process/result evidence is incomplete or invalid")
    return {"status": "PASS" if not errors else "BLOCKED", "errors": errors}


def validate_identity_lifecycle_bundle(
    bundle: Any, *, expected_case_ids: list[str] | None,
    expected_source_sha: str, expected_source_fingerprint: str | None,
    expected_run_id: str | None, expected_project: str,
    expected_identity_map: dict[str, dict[str, str]] | None = None,
    raw_case_evidence: Any = None,
) -> list[str]:
    """Validate complete ID-01..14 evidence against host-established run identity.

    The producer's PASS field is only one observation. The evaluator independently
    checks exact inventory, binding, monotonic interval, activation/observation,
    side-effect accounting, and peer-continuity fields before accepting it.
    """
    errors: list[str] = []
    effective_run_id = expected_run_id if expected_run_id is not None else expected_project
    if expected_case_ids != list(CANONICAL_IDENTITY_LIFECYCLE_CASES):
        return ["host-required identity case inventory differs from canonical ID-01..14"]
    if (not isinstance(expected_identity_map, dict)
            or set(expected_identity_map) != set(expected_case_ids)
            or any(not isinstance(value, dict) or set(value) != {"device_id", "camera_id"}
                   or any(not isinstance(value.get(key), str) or not value[key].strip()
                          for key in ("device_id", "camera_id"))
                   for value in expected_identity_map.values())):
        return ["host-established per-case identity bindings are missing or malformed"]
    required_keys = {
        "case_id", "status", "source_sha", "source_fingerprint", "run_id", "project",
        "device_id", "camera_id", "started_monotonic", "ended_monotonic",
        "activation_observed", "expected_outcome", "observed_outcome",
        "unexpected_side_effects", "unaffected_peer_status", "cleanup_status", "evidence_sha256",
    }
    if not isinstance(bundle, dict) or set(bundle) != {
            "schema_version", "source_sha", "source_fingerprint", "run_id", "project", "cases"}:
        return ["identity lifecycle evidence bundle is missing or malformed"]
    if (bundle.get("schema_version") != "1.0.0"
            or bundle.get("source_sha") != expected_source_sha
            or bundle.get("source_fingerprint") != expected_source_fingerprint
            or bundle.get("run_id") != effective_run_id
            or bundle.get("project") != expected_project):
        errors.append("identity lifecycle bundle provenance does not match host expectations")
    cases = bundle.get("cases")
    if not isinstance(cases, list):
        return [*errors, "identity lifecycle case inventory is missing"]
    ids = [item.get("case_id") if isinstance(item, dict) else None for item in cases]
    if ids != expected_case_ids:
        errors.append("identity lifecycle case inventory is incomplete, duplicated, reordered, or unexpected")
    if not isinstance(raw_case_evidence, list):
        errors.append("identity lifecycle raw case artifact is missing or malformed")
        raw_by_id = {}
    else:
        raw_ids = [item.get("case_id") if isinstance(item, dict) else None for item in raw_case_evidence]
        if (len(raw_ids) != len(expected_case_ids) or len(set(raw_ids)) != len(raw_ids)
                or set(raw_ids) != set(expected_case_ids)):
            errors.append("identity lifecycle raw artifact inventory is incomplete or unexpected")
        raw_by_id = {item.get("case_id"): item for item in raw_case_evidence
                     if isinstance(item, dict) and isinstance(item.get("case_id"), str)}
    for index, case in enumerate(cases):
        label = f"identity lifecycle case {index + 1}"
        if not isinstance(case, dict) or set(case) != required_keys:
            errors.append(f"{label} has missing or unexpected fields")
            continue
        if (case.get("source_sha") != expected_source_sha
                or case.get("source_fingerprint") != expected_source_fingerprint
                or case.get("run_id") != effective_run_id
                or case.get("project") != expected_project):
            errors.append(f"{label} provenance is stale or cross-run")
        start, end = case.get("started_monotonic"), case.get("ended_monotonic")
        if (type(start) not in (int, float) or type(end) not in (int, float)
                or not math.isfinite(start) or not math.isfinite(end) or start < 0 or end < start):
            errors.append(f"{label} monotonic interval is malformed")
        case_id = case.get("case_id")
        timeout_seconds = 60.0 if case_id in {"ODM3-TC-ID-09", "ODM3-TC-ID-10", "ODM3-TC-ID-12", "ODM3-TC-ID-14"} else 30.0
        if case.get("status") == "PASS" and (end <= start or end - start > timeout_seconds):
            errors.append(f"{label} successful execution interval is empty or exceeds its case deadline")
        if (case.get("status") != "PASS" or case.get("activation_observed") is not True
                or case.get("expected_outcome") != case.get("observed_outcome")
                or type(case.get("unexpected_side_effects")) is not int
                or case.get("unexpected_side_effects") != 0
                or case.get("unaffected_peer_status") != "PASS"
                or case.get("cleanup_status") != "PASS"):
            errors.append(f"{label} failed an independent lifecycle acceptance predicate")
        for field in ("device_id", "camera_id"):
            if not isinstance(case.get(field), str) or not case[field].strip():
                errors.append(f"{label} host identity binding is missing")
        expected_identity = expected_identity_map.get(case_id) if isinstance(case_id, str) else None
        if (not isinstance(expected_identity, dict)
                or case.get("device_id") != expected_identity.get("device_id")
                or case.get("camera_id") != expected_identity.get("camera_id")):
            errors.append(f"{label} identity does not match the host-pinned case target")
        if not isinstance(case.get("evidence_sha256"), str) or not re.fullmatch(r"[0-9a-f]{64}", case["evidence_sha256"]):
            errors.append(f"{label} evidence digest is missing or malformed")
        else:
            raw_case = raw_by_id.get(case.get("case_id"))
            if not isinstance(raw_case, dict):
                errors.append(f"{label} raw artifact record is missing")
            else:
                raw_observations = raw_case.get("observations")
                raw_identity_records = raw_observations if isinstance(raw_observations, list) else [raw_case]
                allowed_raw_targets = ([expected_identity, expected_identity_map.get("ODM3-TC-ID-03")]
                    if case_id == "ODM3-TC-ID-05" and isinstance(expected_identity_map, dict)
                    else [expected_identity])
                if (not isinstance(expected_identity, dict) or not raw_identity_records
                        or any(not isinstance(record, dict)
                            or record.get("target_identity") not in allowed_raw_targets
                            for record in raw_identity_records)):
                    errors.append(f"{label} raw observation target does not match the host-pinned identity")
                if case_id == "ODM3-TC-ID-05":
                    expected_a = expected_identity_map.get("ODM3-TC-ID-03")
                    expected_b = expected_identity_map.get("ODM3-TC-ID-05")
                    swapped_pairs = [
                        (expected_b, expected_a.get("device_id") if isinstance(expected_a, dict) else None),
                        (expected_a, expected_b.get("device_id") if isinstance(expected_b, dict) else None),
                    ]
                    if (len(raw_identity_records) != 2 or any(
                            not isinstance(target, dict)
                            or record.get("target_identity") != target
                            or record.get("credential_source_device_id") != source_device
                            for record, (target, source_device) in zip(raw_identity_records, swapped_pairs))):
                        errors.append(f"{label} swapped-credential source and target bindings are incomplete")
                raw_start, raw_end = raw_case.get("started_monotonic"), raw_case.get("ended_monotonic")
                if (type(raw_start) not in (int, float) or type(raw_end) not in (int, float)
                        or not math.isfinite(raw_start) or not math.isfinite(raw_end)
                        or raw_start != start or raw_end != end):
                    errors.append(f"{label} timing is not bound to raw case observations")
                encoded = json.dumps(raw_case, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()
                if hashlib.sha256(encoded).hexdigest() != case["evidence_sha256"]:
                    errors.append(f"{label} raw artifact digest mismatch")
                expected_outcome = IDENTITY_CASE_EXPECTED_OUTCOMES.get(case_id)
                observed_outcome, satisfied = evaluate_identity_lifecycle_case(case_id, raw_case)
                if (case.get("expected_outcome") != expected_outcome
                        or case.get("observed_outcome") != observed_outcome
                        or case.get("status") == "PASS" and not satisfied):
                    errors.append(f"{label} case-specific outcome is unsupported by raw observations")
    return errors


def evaluate_identity_lifecycle_case(case_id: str, raw_case: Any) -> tuple[str, bool]:
    """Derive a case outcome from raw observations; child PASS fields are not proof."""
    if not isinstance(raw_case, dict) or case_id not in IDENTITY_CASE_EXPECTED_OUTCOMES:
        return "insufficient-or-contradictory-evidence", False
    observations = raw_case.get("observations")
    records = observations if isinstance(observations, list) else [raw_case]
    expected_statuses = {
        "ODM3-TC-ID-02": {401}, "ODM3-TC-ID-03": {401}, "ODM3-TC-ID-05": {401},
        "ODM3-TC-ID-07": {400}, "ODM3-TC-ID-08": {401, 403},
        "ODM3-TC-ID-09": {401}, "ODM3-TC-ID-11": {401}, "ODM3-TC-ID-13": {401},
    }
    if case_id in expected_statuses:
        checks = [
            isinstance(item, dict)
            and item.get("status") == "PASS"
            and type(item.get("http_status")) is int
            and item.get("http_status") in expected_statuses[case_id]
            and type(item.get("request_window_side_effect_free")) is bool
            and item.get("request_window_side_effect_free")
            and type(item.get("side_effect_inventory_unchanged")) is bool
            and item.get("side_effect_inventory_unchanged")
            for item in records
        ]
        if case_id == "ODM3-TC-ID-08":
            checks = [bool(checks) and all(isinstance(item, dict)
                and item.get("principal_class") == "subscriber"
                and type(item.get("subscriber_session_active")) is bool
                and item.get("subscriber_session_active")
                and isinstance(item.get("tenant_id"), str) and bool(item["tenant_id"])
                for item in records)]
        if case_id == "ODM3-TC-ID-05":
            checks = [len(records) == 2 and all(checks)]
        if case_id == "ODM3-TC-ID-07":
            checks = [len(records) >= 4 and all(checks)]
        extra_boolean_fields = {
            "ODM3-TC-ID-09": ("credential_expired", "session_not_created", "peer_continuity_verified"),
            "ODM3-TC-ID-11": ("expired_reconnect_denied", "publisher_not_created", "peer_continuity_verified"),
            "ODM3-TC-ID-13": ("old_credential_rejected", "publisher_not_created", "peer_continuity_verified"),
        }.get(case_id, ())
        if extra_boolean_fields:
            checks = [bool(checks) and all(type(raw_case.get(field)) is bool and raw_case[field] is True
                                           for field in extra_boolean_fields)]
        return ("canonical-denial-with-zero-side-effects", bool(checks) and all(checks)) if all(checks) else ("insufficient-or-contradictory-evidence", False)
    required_true_fields = {
        "ODM3-TC-ID-01": ("authenticated_wss", "identity_binding_verified"),
        "ODM3-TC-ID-04": ("identity_mismatch_denied", "ownership_unchanged", "no_session_created"),
        "ODM3-TC-ID-06": ("claim_replay_denied", "ticket_replay_denied", "session_generation_unchanged"),
        "ODM3-TC-ID-10": ("active_expiry_enforced", "command_denied_after_expiry", "media_stopped_after_expiry"),
        "ODM3-TC-ID-12": ("new_credential_accepted", "old_session_invalidated", "peer_continuity_verified"),
        "ODM3-TC-ID-14": ("current_version_only_accepted", "peer_continuity_verified"),
    }.get(case_id, ())
    typed_true = all(type(raw_case.get(field)) is bool and raw_case[field] is True
                     for field in required_true_fields)
    if case_id == "ODM3-TC-ID-01":
        typed_true = typed_true and type(raw_case.get("session_generation")) is int and raw_case["session_generation"] > 0
    if case_id == "ODM3-TC-ID-06":
        typed_true = typed_true and type(raw_case.get("session_generation")) is int and raw_case["session_generation"] > 0
    if case_id == "ODM3-TC-ID-10":
        typed_true = (typed_true and type(raw_case.get("credential_version")) is int
                      and raw_case["credential_version"] > 0
                      and type(raw_case.get("command_http_status")) is int
                      and raw_case["command_http_status"] in {401, 403}
                      and type(raw_case.get("decoded_frames_after_expiry")) is int
                      and raw_case["decoded_frames_after_expiry"] == 0)
    if case_id == "ODM3-TC-ID-12":
        old_version, new_version = raw_case.get("old_credential_version"), raw_case.get("credential_version")
        typed_true = (typed_true and type(old_version) is int and type(new_version) is int
                      and old_version > 0 and new_version == old_version + 1
                      and type(raw_case.get("active_session_generation")) is int
                      and raw_case["active_session_generation"] > 0)
    if case_id == "ODM3-TC-ID-14":
        old_version, new_version = raw_case.get("ticket_version"), raw_case.get("credential_version")
        typed_true = (typed_true and raw_case.get("barrier_order") in {
            "rotation-committed-before-reconnect-read", "reconnect-read-before-rotation-commit"}
            and type(old_version) is int and type(new_version) is int
            and old_version > 0 and new_version > 0)
    if required_true_fields and typed_true:
        return IDENTITY_CASE_EXPECTED_OUTCOMES[case_id], True
    return "insufficient-or-contradictory-evidence", False


def evaluate_synthetic_observation(scenario: str, observed: dict[str, Any]) -> dict[str, Any]:
    """Evaluate one harness negative fixture using explicit, fail-closed predicates."""
    checks: dict[str, bool] = {
        "no-start": observed.get("started") is True,
        "frozen-feed": observed.get("decoded_frames_increased") is True
        and observed.get("content_changed") is True,
        "identical-feeds": observed.get("feed_a_fingerprint")
        != observed.get("feed_b_fingerprint"),
        "wrong-camera": observed.get("observed_camera_id")
        == observed.get("expected_camera_id"),
        "cross-tenant-allow": observed.get("authorization_denied") is True
        and observed.get("side_effects") == 0,
        "ineffective-revocation": observed.get("revocation_enforced") is True,
        "leaked-reader": observed.get("owned_readers_after") == 0,
        "leaked-publisher": observed.get("owned_publishers_after") == 0,
        "orphan-agent": observed.get("owned_agent_processes_after") == 0,
        "orphan-container": observed.get("owned_containers_after") == 0,
        "missing-evidence": observed.get("missing_required_evidence") == [],
        "invalid-result": observed.get("result_schema_valid") is True,
        "runner-exception": observed.get("runner_exception") is None,
        "skipped-mandatory": observed.get("skipped_mandatory_cases") == [],
        "stale-report": observed.get("run_id_matches") is True,
        "wrong-source-sha": observed.get("source_sha_matches") is True,
        "partial-cycle": observed.get("cycle_complete") is True,
        "mutation-false-success": observed.get("mutation_status") == "KILLED"
        and observed.get("expected_failure_signature_observed") is True,
    }
    if scenario not in checks:
        return {"status": "FAIL", "errors": ["unknown synthetic scenario"]}
    passed = checks[scenario]
    return {
        "status": "PASS" if passed else "FAIL",
        "errors": [] if passed else [f"negative predicate rejected: {scenario}"],
    }


def evaluate_negative_fixture_chain(browser_result: dict[str, Any], manifest: dict[str, Any],
                                   artifact_root: Path, summary: dict[str, Any], *,
                                   required_case_ids: list[str], expected_source_sha: str,
                                   expected_source_fingerprint: str, expected_run_id: str,
                                   expected_project: str, required_gates: list[str],
                                   expected_identities: list[dict[str, str]],
                                   expected_invalid_enrollment_target: dict[str, str],
                                   expected_media_path: str,
                                   host_media_path_observation: dict[str, Any],
                                   expected_task_id: str,
                                   expected_specifications: dict[str, str],
                                   expected_media_paths: list[str]) -> dict[str, Any]:
    """Route synthetic negative evidence through the same acceptance gates."""
    browser = evaluate_browser_result(browser_result, required_case_ids=required_case_ids,
        expected_source_sha=expected_source_sha, expected_project=expected_project,
        expected_source_fingerprint=expected_source_fingerprint, expected_run_id=expected_run_id,
        expected_identities=expected_identities, expected_task_id=expected_task_id,
        expected_invalid_enrollment_target=expected_invalid_enrollment_target,
        expected_media_path=expected_media_path,
        host_media_path_observation=host_media_path_observation,
        expected_specifications=expected_specifications)
    artifact_errors = validate_artifact_manifest(manifest, artifact_root,
        profile="odm-acceptance", expected_run_id=expected_run_id,
        expected_source_sha=expected_source_sha,
        expected_source_fingerprint=expected_source_fingerprint, expected_project=expected_project)
    host_summary = dict(summary)
    host_summary["artifacts"] = manifest
    host_summary["cases"] = [{"exit_code": 0, "structured_result": {"valid": browser["valid"]}}]
    integrity = evaluate_odm_run_summary(host_summary, expected_source_sha=expected_source_sha,
        expected_project=expected_project, required_gates=required_gates,
        expected_run_id=expected_run_id, expected_source_fingerprint=expected_source_fingerprint,
        expected_media_paths=expected_media_paths, artifact_root=artifact_root)
    aggregate = aggregate_mandatory_results([
        {"status": browser["status"]},
        {"status": "BLOCKED" if artifact_errors else "PASS"},
        {"status": integrity["status"]},
    ])
    return {"status": aggregate, "browser": browser, "artifact_errors": artifact_errors,
            "run_summary": integrity}


def classify_mutation(
    *,
    applied: bool,
    test_exit_code: int | None,
    expected_failure_signature_observed: bool,
    infrastructure_error: bool,
    restored_fingerprint_matches: bool,
) -> str:
    """Classify a targeted mutation without counting unrelated failure as a kill."""
    if not restored_fingerprint_matches:
        return "BLOCKED"
    if not applied or infrastructure_error or test_exit_code is None:
        return "INVALID"
    if test_exit_code == 0:
        return "SURVIVED"
    if expected_failure_signature_observed:
        return "KILLED"
    return "INVALID"


def _hash_relative_file(root_fd: int, relative_path: str) -> tuple[str, int]:
    parts = Path(relative_path).parts
    if not parts or Path(relative_path).is_absolute() or any(part in {"", ".", ".."} for part in parts):
        raise EvidenceError("artifact path is not a safe relative path")
    current_fd = os.dup(root_fd)
    try:
        for component in parts[:-1]:
            next_fd = os.open(component, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0) | getattr(os, "O_NOFOLLOW", 0), dir_fd=current_fd)
            os.close(current_fd)
            current_fd = next_fd
        name = parts[-1]
        before_entry = os.stat(name, dir_fd=current_fd, follow_symlinks=False)
        if not stat.S_ISREG(before_entry.st_mode) or before_entry.st_nlink != 1:
            raise EvidenceError("artifact must be a regular, singly linked file")
        file_fd = os.open(name, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0), dir_fd=current_fd)
        try:
            before = os.fstat(file_fd)
            if not stat.S_ISREG(before.st_mode) or before.st_nlink != 1:
                raise EvidenceError("artifact is not a regular singly linked file")
            digest = hashlib.sha256()
            length = 0
            while True:
                block = os.read(file_fd, 1024 * 1024)
                if not block:
                    break
                length += len(block)
                digest.update(block)
            after = os.fstat(file_fd)
            after_entry = os.stat(name, dir_fd=current_fd, follow_symlinks=False)
            identity_before = (before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns)
            identity_after = (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns)
            entry_identity = (after_entry.st_dev, after_entry.st_ino, after_entry.st_size, after_entry.st_mtime_ns)
            if identity_before != identity_after or identity_after != entry_identity or length != after.st_size:
                raise EvidenceError("artifact changed while hashing")
            return digest.hexdigest(), length
        finally:
            os.close(file_fd)
    finally:
        os.close(current_fd)


def build_artifact_manifest(root: Path, profile: str, *, run_id: str,
                            source_sha: str, source_fingerprint: str, project: str,
                            files_by_id: dict[str, str]) -> dict[str, Any]:
    required = ARTIFACT_PROFILES.get(profile)
    if required is None or set(files_by_id) != required:
        raise EvidenceError("host artifact inventory does not match the required profile")
    root_info = root.lstat()
    if (not stat.S_ISDIR(root_info.st_mode) or stat.S_ISLNK(root_info.st_mode)
            or stat.S_IMODE(root_info.st_mode) & 0o077):
        raise EvidenceError("artifact root must be a private task-owned directory")
    root_fd = os.open(root, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0) | getattr(os, "O_NOFOLLOW", 0))
    try:
        entries = []
        seen_paths = set()
        for artifact_id in sorted(required):
            path = files_by_id[artifact_id]
            if path in seen_paths:
                raise EvidenceError("host artifact paths must be unique")
            seen_paths.add(path)
            digest, length = _hash_relative_file(root_fd, path)
            entries.append({"artifact_id": artifact_id, "path": path,
                            "byte_length": length, "sha256": digest})
    finally:
        os.close(root_fd)
    return {"schema_version": "1.0.0", "profile": profile, "run_id": run_id,
            "source_sha": source_sha, "source_fingerprint": source_fingerprint,
            "project": project, "artifacts": entries}


def validate_artifact_manifest(manifest: dict[str, Any], root: Path, *, profile: str | None = None,
                               expected_run_id: str | None = None,
                               expected_source_sha: str | None = None,
                               expected_source_fingerprint: str | None = None,
                               expected_project: str | None = None) -> list[str]:
    """Validate complete host inventory with descriptor-relative, no-follow hashing."""
    errors = []
    artifacts = manifest.get("artifacts") if isinstance(manifest, dict) else None
    if not isinstance(artifacts, list) or not artifacts:
        return ["artifact manifest must contain a nonempty artifacts list"]
    if profile is not None:
        required = ARTIFACT_PROFILES.get(profile)
        if required is None:
            return ["artifact profile is unknown"]
        if set(manifest) != {"schema_version", "profile", "run_id", "source_sha", "source_fingerprint", "project", "artifacts"}:
            errors.append("artifact manifest has missing or unexpected fields")
        if (manifest.get("profile") != profile or manifest.get("schema_version") != "1.0.0"
                or manifest.get("run_id") != expected_run_id
                or manifest.get("source_sha") != expected_source_sha
                or manifest.get("source_fingerprint") != expected_source_fingerprint
                or manifest.get("project") != expected_project):
            errors.append("artifact manifest provenance does not match host expectations")
    ids, paths = [], []
    root_fd = None
    try:
        root_fd = os.open(root, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0) | getattr(os, "O_NOFOLLOW", 0))
        for entry in artifacts:
            if not isinstance(entry, dict) or not isinstance(entry.get("path"), str):
                errors.append("artifact entry is malformed")
                continue
            if profile is not None:
                if set(entry) != {"artifact_id", "path", "byte_length", "sha256"}:
                    errors.append("artifact entry has missing or unexpected fields")
                    continue
                artifact_id = entry.get("artifact_id")
                ids.append(artifact_id)
                if not isinstance(artifact_id, str) or not artifact_id.strip():
                    errors.append("artifact ID is malformed")
            path = entry["path"]
            paths.append(path)
            try:
                digest, length = _hash_relative_file(root_fd, path)
            except (OSError, EvidenceError):
                errors.append("artifact path is unsafe, missing, or changed")
                continue
            if profile is not None and (type(entry.get("byte_length")) is not int or entry["byte_length"] != length):
                errors.append("artifact byte length mismatch")
            expected = entry.get("sha256")
            if not isinstance(expected, str) or digest != expected:
                errors.append("artifact digest mismatch")
    except OSError:
        errors.append("evidence root is unavailable or unsafe")
    finally:
        if root_fd is not None:
            os.close(root_fd)
    if len(set(ids)) != len(ids) or len(set(paths)) != len(paths):
        errors.append("artifact IDs and paths must be unique")
    if profile is not None and set(ids) != ARTIFACT_PROFILES[profile]:
        errors.append("artifact inventory does not exactly match the required profile")
    return errors


def validate_traceability(requirements: list[str], mapping: dict[str, list[str]]) -> list[str]:
    """Require every normative requirement to map to one or more executable IDs."""
    errors = []
    if not isinstance(mapping, dict):
        return ["traceability mapping must be an object"]
    for requirement in requirements:
        cases = mapping.get(requirement)
        if not isinstance(cases, list) or not cases or any(
            not isinstance(case_id, str) or not case_id.strip() for case_id in cases
        ):
            errors.append(f"{requirement}: missing executable case mapping")
    return errors


def find_unredacted_secrets(text: str, secret_values: list[str]) -> list[str]:
    """Return only secret labels for synthetic canaries found in output."""
    leaked = []
    for index, value in enumerate(secret_values):
        if value and value in text:
            leaked.append(f"synthetic-secret-{index + 1}")
    return leaked

