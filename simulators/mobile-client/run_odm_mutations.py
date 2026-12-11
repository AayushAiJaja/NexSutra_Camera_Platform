#!/usr/bin/env python3
"""Deterministic, disposable-copy targeted mutation runner.

Each manifest entry must provide a literal one-time source replacement and a
bounded test command. The source commit is exported with ``git archive``; the
developer checkout is never modified. Infrastructure/unrelated failures are
classified INVALID, not KILLED.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import selectors
import signal
import time
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import tarfile
import tempfile
from datetime import datetime, timezone
from typing import Any

from odm_acceptance_verifier import classify_mutation, find_unredacted_secrets


MAX_OUTPUT = 1024 * 1024
MAX_CASE_SECONDS = 600
MAX_ARCHIVE_BYTES = 64 * 1024 * 1024
REQUIRED_VI_MUTATIONS = tuple(f"VI-MUT-{index:03d}" for index in range(1, 9))


def sanitized_environment() -> dict[str, str]:
    allowed = ("PATH", "LANG", "LC_ALL", "TMPDIR", "TMP", "TEMP")
    return {key: os.environ[key] for key in allowed if os.environ.get(key)}


def sensitive_environment_values() -> list[str]:
    markers = ("SECRET", "TOKEN", "PASSWORD", "CREDENTIAL", "PRIVATE_KEY", "API_KEY")
    return [value for key, value in os.environ.items()
            if any(marker in key.upper() for marker in markers) and len(value) >= 8]


def _process_group_empty(process_group: int) -> bool:
    try:
        probe = subprocess.run(["ps", "-axo", "pgid=,stat="], stdout=subprocess.PIPE,
                               stderr=subprocess.DEVNULL, timeout=2, check=False,
                               env=sanitized_environment())
        if probe.returncode == 0:
            states = []
            for line in probe.stdout.decode("ascii", errors="ignore").splitlines():
                fields = line.split()
                if len(fields) == 2 and fields[0].isdigit() and int(fields[0]) == process_group:
                    states.append(fields[1])
            return not states or all(state.startswith("Z") for state in states)
    except (OSError, subprocess.SubprocessError):
        pass
    try:
        os.killpg(process_group, 0)
    except ProcessLookupError:
        return True
    except PermissionError:
        return False
    return False


def _process_snapshot() -> dict[int, tuple[int, int, str]] | None:
    try:
        probe = subprocess.run(["ps", "-axo", "pid=,ppid=,pgid=,stat="], stdout=subprocess.PIPE,
                               stderr=subprocess.DEVNULL, timeout=2, check=False,
                               env=sanitized_environment())
        if probe.returncode != 0:
            return None
        result = {}
        for line in probe.stdout.decode("ascii", errors="ignore").splitlines():
            fields = line.split()
            if len(fields) == 4 and all(field.isdigit() for field in fields[:3]):
                result[int(fields[0])] = (int(fields[1]), int(fields[2]), fields[3])
        return result
    except (OSError, subprocess.SubprocessError):
        return None


def _escaped_descendants(root_pid: int) -> tuple[dict[int, int], bool]:
    snapshot = _process_snapshot()
    if snapshot is None:
        return {}, False
    descendants = {root_pid}
    escaped = {}
    changed = True
    while changed:
        changed = False
        for pid, (parent, group, state) in snapshot.items():
            if parent in descendants and pid not in descendants:
                descendants.add(pid)
                changed = True
                if group != root_pid and not state.startswith("Z"):
                    escaped[pid] = group
    return escaped, True


def _terminate_escaped_descendants(escaped: dict[int, int]) -> bool:
    """Terminate only process groups observed beneath the task-owned child."""
    for pid, group in escaped.items():
        snapshot = _process_snapshot()
        current = snapshot.get(pid) if snapshot else None
        if current is None or current[1] != group or current[2].startswith("Z"):
            continue
        try:
            if group == pid:
                os.killpg(group, signal.SIGTERM)
            else:
                os.kill(pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        except PermissionError:
            return False
    deadline = time.monotonic() + 0.3
    while time.monotonic() < deadline:
        snapshot = _process_snapshot()
        if snapshot is None:
            return False
        live = [(pid, group) for pid, group in escaped.items()
                if pid in snapshot and snapshot[pid][1] == group and not snapshot[pid][2].startswith("Z")]
        if not live:
            return True
        time.sleep(0.02)
    snapshot = _process_snapshot()
    if snapshot is None:
        return False
    for pid, group in escaped.items():
        current = snapshot.get(pid)
        if current is None or current[1] != group or current[2].startswith("Z"):
            continue
        try:
            if group == pid:
                os.killpg(group, signal.SIGKILL)
            else:
                os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        except PermissionError:
            return False
    time.sleep(0.05)
    snapshot = _process_snapshot()
    return snapshot is not None and all(
        pid not in snapshot or snapshot[pid][1] != group or snapshot[pid][2].startswith("Z")
        for pid, group in escaped.items())


def _terminate_group(process: subprocess.Popen[bytes]) -> tuple[int | None, bool]:
    try:
        os.killpg(process.pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    except PermissionError:
        pass
    deadline = time.monotonic() + 0.25
    while time.monotonic() < deadline and not _process_group_empty(process.pid):
        time.sleep(0.01)
    if not _process_group_empty(process.pid):
        try:
            os.killpg(process.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        except PermissionError:
            pass
    try:
        exit_code = process.wait(timeout=1)
    except subprocess.TimeoutExpired:
        process.kill()
        exit_code = process.wait(timeout=1)
    deadline = time.monotonic() + 0.5
    while time.monotonic() < deadline and not _process_group_empty(process.pid):
        time.sleep(0.01)
    return exit_code, _process_group_empty(process.pid)


def sha256_bytes(value: bytes) -> str:
    return hashlib.sha256(value).hexdigest()


def run_bounded(argv: list[str], cwd: Path, timeout: int, *, secret_values: list[str] | None = None) -> dict[str, Any]:
    if not isinstance(argv, list) or not argv or not all(isinstance(item, str) for item in argv):
        raise ValueError("command must be a non-empty argv array")
    if type(timeout) is not int or timeout < 1 or timeout > MAX_CASE_SECONDS:
        raise ValueError("mutation command timeout is outside the allowed bound")
    process = subprocess.Popen(argv, cwd=cwd, stdin=subprocess.DEVNULL,
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=sanitized_environment(),
        start_new_session=True, close_fds=True)
    assert process.stdout is not None
    output = bytearray()
    selector = selectors.DefaultSelector()
    selector.register(process.stdout, selectors.EVENT_READ)
    os.set_blocking(process.stdout.fileno(), False)
    started = time.monotonic()
    deadline = started + timeout
    timed_out = output_limited = False
    escaped_processes: dict[int, int] = {}
    untracked_pipe_holder = False
    process_snapshot_verified = False
    next_process_probe = started
    try:
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                timed_out = True
                break
            ready = selector.select(min(remaining, 0.1))
            for key, _ in ready:
                chunk = os.read(key.fd, 65536)
                if not chunk:
                    selector.unregister(key.fileobj)
                    continue
                available = MAX_OUTPUT - len(output)
                if len(chunk) > available:
                    output.extend(chunk[:max(available, 0)])
                    output_limited = True
                    break
                output.extend(chunk)
            # A command that has exited may leave its captured pipe inherited
            # by another process. Probe the nonblocking pipe directly: EOF
            # proves all writers closed, bytes are still buffered output, and
            # BlockingIOError means an untracked writer remains alive.
            if not ready and process.poll() is not None and selector.get_map():
                key = next(iter(selector.get_map().values()))
                try:
                    chunk = os.read(key.fd, 65536)
                except BlockingIOError:
                    untracked_pipe_holder = True
                    break
                if not chunk:
                    selector.unregister(key.fileobj)
                else:
                    available = MAX_OUTPUT - len(output)
                    output.extend(chunk[:max(available, 0)])
                    if len(chunk) > available:
                        output_limited = True
            if output_limited:
                break
            if process.poll() is not None and not selector.get_map():
                break
            if time.monotonic() >= next_process_probe:
                found, verified = _escaped_descendants(process.pid)
                process_snapshot_verified = process_snapshot_verified or verified
                escaped_processes.update(found)
                next_process_probe = time.monotonic() + 0.05
        if timed_out or output_limited:
            exit_code, group_clean = _terminate_group(process)
        else:
            exit_code = process.wait(timeout=max(0.1, deadline - time.monotonic()))
            group_clean = _process_group_empty(process.pid)
            if not group_clean:
                exit_code, group_clean = _terminate_group(process)
        raw_output = output.decode("utf-8", errors="replace")
        leaked_labels = find_unredacted_secrets(
            raw_output, sensitive_environment_values() if secret_values is None else secret_values)
        if process.poll() is None or not selector.get_map():
            found, verified = _escaped_descendants(process.pid)
            process_snapshot_verified = process_snapshot_verified or verified
            escaped_processes.update(found)
        escaped_cleanup_verified = (
            _terminate_escaped_descendants(escaped_processes) if escaped_processes
            else not untracked_pipe_holder
        )
        escaped_detected = bool(escaped_processes) or untracked_pipe_holder
        containment_verified = process_snapshot_verified and not escaped_detected and escaped_cleanup_verified
        return {"exit_code": exit_code, "output": "" if leaked_labels else raw_output,
                "secret_output_rejected": bool(leaked_labels),
                "secret_output_labels": leaked_labels,
                "timed_out": timed_out, "output_limited": output_limited,
                "elapsed_seconds": round(time.monotonic() - started, 3),
                "process_group_clean": group_clean, "environment_sanitized": True,
                "escaped_descendant_detected": escaped_detected,
                "escaped_descendant_cleanup_verified": escaped_cleanup_verified,
                "containment_verified": containment_verified}
    finally:
        selector.close()
        process.stdout.close()


def safe_relative_path(value: str) -> PurePosixPath:
    path = PurePosixPath(value)
    if path.is_absolute() or not path.parts or ".." in path.parts:
        raise ValueError("mutation source path must be relative to repository root")
    return path


def export_source(repo: Path, source_sha: str, destination: Path) -> None:
    archive = subprocess.Popen(["git", "-C", str(repo), "archive", "--format=tar", source_sha],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, stdin=subprocess.DEVNULL,
        env=sanitized_environment(), start_new_session=True, close_fds=True)
    assert archive.stdout is not None and archive.stderr is not None
    archive_path = destination.parent / (destination.name + ".source.tar")
    total = 0
    started = time.monotonic()
    selector = selectors.DefaultSelector()
    selector.register(archive.stdout, selectors.EVENT_READ, "archive")
    selector.register(archive.stderr, selectors.EVENT_READ, "stderr")
    stderr = bytearray()
    try:
        with archive_path.open("wb") as stream:
            while selector.get_map():
                if time.monotonic() - started > MAX_CASE_SECONDS:
                    raise TimeoutError("source archive exceeded wall deadline")
                for key, _ in selector.select(0.1):
                    chunk = os.read(key.fd, 65536)
                    if not chunk:
                        selector.unregister(key.fileobj)
                        continue
                    if key.data == "archive":
                        total += len(chunk)
                        if total > MAX_ARCHIVE_BYTES:
                            raise ValueError("source archive exceeds byte limit")
                        stream.write(chunk)
                    elif len(stderr) < MAX_OUTPUT:
                        stderr.extend(chunk[:MAX_OUTPUT - len(stderr)])
            if archive.wait(timeout=1) != 0:
                raise RuntimeError("git archive failed")
            if not _process_group_empty(archive.pid):
                raise RuntimeError("git archive left process-group members")
        with tarfile.open(archive_path, mode="r:*") as tar:
            tar.extractall(destination, filter="data")
    finally:
        selector.close()
        archive.stdout.close()
        archive.stderr.close()
        if archive.poll() is None or not _process_group_empty(archive.pid):
            _terminate_group(archive)
        archive_path.unlink(missing_ok=True)


def run_one(repo: Path, source_sha: str, mutation: dict[str, Any]) -> dict[str, Any]:
    started = datetime.now(timezone.utc).isoformat()
    mutation_id = mutation.get("id", "UNKNOWN")
    result: dict[str, Any] = {
        "mutation_id": mutation_id,
        "source_sha": source_sha,
        "started_at_utc": started,
        "classification": "INVALID",
        "evidence": {},
    }
    required_strings = ("source_path", "before", "after", "expected_failure_pattern")
    if any(not isinstance(mutation.get(key), str) or not mutation[key] for key in required_strings):
        result["diagnostic"] = "mutation lacks literal patch or expected failure signature"
        result["classification"] = "NOT RUN"
        return result
    if not isinstance(mutation.get("baseline_command"), list) or not isinstance(mutation.get("mutated_command"), list):
        result["diagnostic"] = "mutation commands must be explicit argv arrays"
        result["classification"] = "NOT RUN"
        return result

    original_fingerprint = None
    with tempfile.TemporaryDirectory(prefix=f"odm-mutation-{mutation_id.lower()}-") as temporary:
        source_copy = Path(temporary) / "source"
        source_copy.mkdir(mode=0o700)
        try:
            export_source(repo, source_sha, source_copy)
            relative = safe_relative_path(mutation["source_path"])
            target = source_copy.joinpath(*relative.parts)
            if not target.is_file():
                result["diagnostic"] = "mutation target file is absent in exported source"
                return result
            original = target.read_bytes()
            original_fingerprint = sha256_bytes(original)
            before = mutation["before"].encode("utf-8")
            after = mutation["after"].encode("utf-8")
            if original.count(before) != 1 or before == after:
                result["diagnostic"] = "mutation anchor is not unique or replacement is equivalent"
                return result

            baseline = run_bounded(mutation["baseline_command"], source_copy, mutation.get("timeout_seconds", 180))
            result["evidence"]["baseline"] = {key: value for key, value in baseline.items() if key != "output"}
            result["evidence"]["baseline"]["output_sha256"] = sha256_bytes(baseline["output"].encode())
            if (baseline["exit_code"] != 0 or baseline["timed_out"]
                    or baseline.get("secret_output_rejected") or not baseline.get("process_group_clean")
                    or not baseline.get("containment_verified")):
                result["diagnostic"] = "unmutated mapped test did not pass; mutation is not interpretable"
                return result

            target.write_bytes(original.replace(before, after, 1))
            mutated_bytes = target.read_bytes()
            result["evidence"]["original_file_sha256"] = original_fingerprint
            result["evidence"]["mutated_file_sha256"] = sha256_bytes(mutated_bytes)
            result["evidence"]["mutation_applied"] = mutated_bytes != original
            test = run_bounded(mutation["mutated_command"], source_copy, mutation.get("timeout_seconds", 180))
            signature = mutation["expected_failure_pattern"]
            expected_failure = bool(re.search(signature, test["output"], re.MULTILINE))
            result["evidence"]["test"] = {
                "exit_code": test["exit_code"],
                "timed_out": test["timed_out"],
                "expected_failure_signature_observed": expected_failure,
                "output_sha256": sha256_bytes(test["output"].encode()),
                "output_line_count": len(test["output"].splitlines()),
            }
            target.write_bytes(original)
            restored = target.read_bytes()
            restored_matches = sha256_bytes(restored) == original_fingerprint
            result["evidence"]["restored_file_sha256"] = sha256_bytes(restored)
            result["evidence"]["restored_fingerprint_matches"] = restored_matches
            result["classification"] = classify_mutation(
                applied=result["evidence"]["mutation_applied"],
                test_exit_code=test["exit_code"],
                expected_failure_signature_observed=expected_failure,
                infrastructure_error=(test["timed_out"] or test["output_limited"]
                                       or test.get("secret_output_rejected")
                                       or not test.get("process_group_clean")
                                       or not test.get("containment_verified")),
                restored_fingerprint_matches=restored_matches,
            )
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as exc:
            result["diagnostic"] = f"{type(exc).__name__}: mutation execution failed"
            result["classification"] = "INVALID"
    result["ended_at_utc"] = datetime.now(timezone.utc).isoformat()
    return result


def run_manifest(repo: Path, source_sha: str, manifest: dict[str, Any]) -> dict[str, Any]:
    if not isinstance(manifest, dict):
        raise ValueError("mutation manifest root must be an object")
    profile = manifest.get("profile")
    if profile == "verifier-integrity-remediation":
        if (set(manifest) != {"schema_version", "profile", "mutations"}
                or manifest.get("schema_version") != "1.0.0"):
            raise ValueError("VI remediation manifest root has missing, unexpected, or unsupported fields")
    mutations = manifest.get("mutations")
    if not isinstance(mutations, list) or not mutations:
        raise ValueError("manifest must contain a mutations list")
    ids = [item.get("id") for item in mutations if isinstance(item, dict)]
    if (len(ids) != len(mutations) or any(not isinstance(item, str) or not item for item in ids)
            or len(set(ids)) != len(ids)):
        raise ValueError("mutation IDs must be unique objects")
    if profile == "verifier-integrity-remediation":
        validate_vi_manifest(mutations)
        mutations = [{**item, "baseline_command": item["baseline_argv"],
                      "mutated_command": item["mutated_argv"]} for item in mutations]
    started_at = datetime.now(timezone.utc).isoformat()
    # Deliberately sequential: Docker/Go mutation runs share a constrained host.
    results = [run_one(repo, source_sha, item) for item in mutations]
    ended_at = datetime.now(timezone.utc).isoformat()
    executable = [item for item in results if item["classification"] in {"KILLED", "SURVIVED"}]
    killed = sum(item["classification"] == "KILLED" for item in executable)
    return {
        "schema_version": "1.0",
        "profile": profile,
        "source_sha": source_sha,
        "started_at_utc": started_at,
        "ended_at_utc": ended_at,
        "mutations": results,
        "score": {"killed": killed, "denominator": len(executable),
                  "ratio": killed / len(executable) if executable else None},
        "status": ("PASS" if profile == "verifier-integrity-remediation"
                   and set(ids) == set(REQUIRED_VI_MUTATIONS)
                   and len(results) == len(REQUIRED_VI_MUTATIONS)
                   and all(item["classification"] == "KILLED" for item in results)
                   else "BLOCKED"),
    }


def validate_vi_manifest(mutations: list[dict[str, Any]]) -> None:
    """Require the complete canonical remediation inventory and entry schema."""
    expected = [f"VI-MUT-{index:03d}" for index in range(1, 9)]
    expected_mapping = {f"VI-MUT-{index:03d}": (f"VI-00{index}", f"VI-TC-00{index}")
                        for index in range(1, 9)}
    ids = [item.get("id") for item in mutations if isinstance(item, dict)]
    if (len(ids) != len(mutations) or any(not isinstance(item, str) for item in ids)
            or len(set(ids)) != len(ids)):
        raise ValueError("VI remediation mutation IDs are malformed or duplicated")
    if set(ids) != set(expected) or len(ids) != len(expected):
        raise ValueError("VI remediation mutation inventory is incomplete or unexpected")
    for item in mutations:
        if not isinstance(item, dict):
            raise ValueError("VI mutation entry must be an object")
        mutation_id = item.get("id")
        if set(item) != {"id", "requirement_id", "test_id", "source_path", "before", "after",
                         "baseline_argv", "mutated_argv", "expected_failure_pattern",
                         "timeout_seconds", "evidence_fields"}:
            raise ValueError("VI mutation entry has missing or unexpected fields")
        requirement_id, test_id = expected_mapping[mutation_id]
        try:
            safe_relative_path(item.get("source_path"))
            path_valid = True
        except (TypeError, ValueError):
            path_valid = False
        if (not path_valid
                or item.get("requirement_id") != requirement_id
                or item.get("test_id") != test_id
                or not isinstance(item.get("before"), str) or not item["before"]
                or not isinstance(item.get("after"), str) or not item["after"]
                or item["before"] == item["after"]
                or not isinstance(item.get("baseline_argv"), list) or not item["baseline_argv"]
                or not all(isinstance(value, str) and value for value in item["baseline_argv"])
                or not isinstance(item.get("mutated_argv"), list) or not item["mutated_argv"]
                or not all(isinstance(value, str) and value for value in item["mutated_argv"])
                or not isinstance(item.get("expected_failure_pattern"), str) or not item["expected_failure_pattern"]
                or not isinstance(item.get("evidence_fields"), list) or not item["evidence_fields"]
                or not all(isinstance(value, str) and value for value in item["evidence_fields"])
                or type(item.get("timeout_seconds")) is not int
                or not 1 <= item["timeout_seconds"] <= MAX_CASE_SECONDS):
            raise ValueError("VI mutation entry does not match the canonical entry schema")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", type=Path, required=True)
    parser.add_argument("--source-sha", required=True)
    parser.add_argument("--manifest", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    try:
        manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
        report = run_manifest(args.repository, args.source_sha, manifest)
        args.output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        args.output.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
        print(json.dumps({"status": report["status"], "mutations": len(report["mutations"]), "score": report["score"]}))
        return 0 if report["status"] == "PASS" else 2
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(json.dumps({"status": "FAIL", "error": f"{type(exc).__name__}: invalid input"}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())

