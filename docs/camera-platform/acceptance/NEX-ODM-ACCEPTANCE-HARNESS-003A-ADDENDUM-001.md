# NEX-ODM-ACCEPTANCE-HARNESS-003A — Scope and Evidence Addendum

Version: 1.0.1
Status: BASELINED after independent architecture, security, and verification specification review; implementation conditions recorded below
Parent contract: `NEX-ODM-ACCEPTANCE-HARNESS-003A` v1.0.0 at `303198e90038a87ee58e615b656c4bbeb01b8bcd`  
Normative parent: `NEX-ODM-ACCEPTANCE-SPEC-003` v1.0.1  
Scope: clarification and test mapping only; no parent requirement, security policy, or acceptance threshold is changed.

## 1. Purpose

This addendum maps the 003A verifier findings and canonical device credential cases to the existing platform paths and defines the additional evidence needed to make those cases independently evaluable. The parent specification remains authoritative. The addendum separates the distinct one-time artifacts used by camera ownership and device connectivity so a test cannot pass by confusing them.

## 2. Canonical identity and provisioning path

The production credential administration path is HTTPS `POST`, `PUT`, or `DELETE /device/admin/v1/devices/{deviceID}/credentials`, plus `POST /device/admin/v1/devices/{deviceID}/claim-secret`. Secure mode requires the persistent `CredentialStore` and the existing device-admin token/source-CIDR authorizer. The harness must use the isolated task-generated administrator identity, allowed source address, trusted test CA, required reason code, and correlation ID. It must not add an acceptance-only authorization bypass or expose the administrator credential to browser clients.

The artifacts are distinct:

1. A device enrollment credential is issued once by the admin credential API, stored as a hash, and presented to `POST /device/v1/enroll`. That operation returns a short-lived, single-use **device connection ticket**.
2. The connection ticket is consumed by `GET /device/v1/connect?device_id=...` over WSS. It is not the enrollment credential and is not the subscriber ownership proof.
3. A one-time subscriber ownership claim secret is issued through the admin `claim-secret` endpoint and consumed by the canonical BFF ownership claim route `POST /api/v1/cameras/{cameraID}/claim`. It is independent of device authentication and the connection ticket.
4. Media-signaling credentials are separate from device enrollment credentials and must remain separately labeled and bound to the corresponding camera-agent instance.

For `ODM3-TC-ID-06`, both replay properties are observed as distinct sub-observations under that existing case: replay of the consumed subscriber ownership claim must not change ownership, and replay of the consumed device connection ticket must not create another authenticated session. Replaying a still-valid long-lived device enrollment credential to obtain a new ticket is not a one-time-claim replay and must not be mislabeled as such.

## 3. H3 verifier finding closure criteria

All H3 negatives use the production browser-result validator, run-summary evaluator, and final acceptance decision. The host supplies expected source SHA/fingerprint, run/project/spec tuple, the two identity mappings, the intentionally invalidly enrolled target device/camera, and required case IDs independently of child evidence.

### H3-001 — Timeline corroboration

For `ODM-ACC-TC-002`, the exact ordered event sequence defined by SPEC-003 remains closed. The host-side evaluator requires every event's `elapsed_seconds` to be a finite JSON number (booleans excluded), nonnegative, and nondecreasing. UTC event timestamps must parse as timezone-aware RFC3339 timestamps and be nondecreasing. The duration that supports the publisher-absence claim is measured from the `owner-command-returned` event to `publisher-reader-absence-confirmed`, because the producer starts its bounded absence observation immediately after the owner command returns. The monotonic elapsed delta must be at least 30.0 seconds; the UTC interval must also be at least 30.0 seconds. The child's claimed duration must not exceed either corroborating interval. No additional clock-correlation tolerance is introduced. Any run-level clock discontinuity invalidates the run. `publisher_absent_for_seconds` must be a finite non-boolean number, at least 30.0, and no greater than the smaller corroborating interval. A missing, truncated, reordered, negative, nonfinite, inconsistent, or impossible timeline is non-PASS.

### H3-002 — Strict duration type and malformed evidence

The duration validator rejects absent, null, string, boolean, negative, NaN, positive/negative infinity, and out-of-range values without raising an unhandled exception. Invalid evidence must produce a controlled non-PASS in the final aggregate result. Positive controls include integer `30` and finite float `30.0` only when corroborated by the event intervals.

### H3-003 — Expected target identity binding

The host-provisioned invalid-enrollment target is explicitly passed to evaluation as a `{device_id, camera_id}` pair. Both signaling status observations, the `camera_id` on the owner-command issuance and return events, and the `media_path_camera_id` observed for the absence check must be bound to this same expected target. Membership in the set of two known cameras is insufficient. Swapped target, both-wrong target, missing, malformed, and contradictory identities are non-PASS. The positive control observes the configured invalidly enrolled agent A and its expected camera identity. These two additive evidence fields are defined in schema revision 1.2.0 of `NEX-ODM-VERIFIER-INTEGRITY-SCHEMA-001`; all existing closed-field and source/run binding rules remain in force.

## 4. Credential lifecycle case execution mapping

The existing case IDs and outcome criteria in SPEC-003 §5 are unchanged. The machine-readable record `NEX-ODM-ACCEPTANCE-HARNESS-003A-CASE-MAPPING.json` maps ID-01 through ID-18 to canonical requests and required evidence. Every case must include host-established device/camera identity, credential version (never credential value), run and source binding, monotonic activation/observation times, before/after session and media inventories, affected/unaffected peer result, controlled status/error class, sanitized side-effect result, and task-owned cleanup.

IDs 01–14 run through the isolated secure HTTPS admin and actual camera-agent enrollment/WSS paths using the persistent PostgreSQL credential store. ID-15–18 use a test-only decorator/barrier around the actual `CredentialStore` implementation so the canonical enrollment, command, session and error-classification paths execute. The decorator may fail or hold `Get`; it may not synthesize authorization decisions, alter stored credential verdicts, add production flags/routes, or be mounted in production containers. Its activation and restoration are recorded, and the real backing store remains the source of valid/revoked/expired records.

An additional ID-10 barrier subcase is required by independent review to investigate whether a command that passed its initial credential check can be written after credential expiry while waiting for the per-device write gate. The test pauses only through a deterministic in-process test seam, lets the real credential expiry and session lifecycle run, then releases the gate. The assertion follows the canonical expiry contract: no command dispatch after expiry, one terminal outcome, session/media invalidation, no stale pending command, and unaffected peer continuity. This subcase is a test-gap investigation; no production defect is presumed. A production correction is made only if the regression reproduces on the unmodified candidate.

ID-17 and ID-18 observe `errors.Is(context.Canceled)` and `errors.Is(context.DeadlineExceeded)` respectively through the authenticated canonical `Server.Command` path while its actual credential-store lookup is held by a test-only barrier. These Go error identities are not inferred from an HTTP response. The test-level bound is five seconds, as specified by COMMAND-RACE; the operation uses its configured single command-timeout budget. Enrollment-handler cancellation, if separately observed, is recorded as a distinct transport/client outcome and does not satisfy these error-class assertions.

## 5. Mutation and result rules

The eight canonical VI mutation IDs remain `VI-MUT-001` through `VI-MUT-008` and must be executed with the existing trusted bounded mutation runner. Each requires a passing unmodified baseline, one intended mutation, mapped test failure for the expected assertion, and restoration fingerprint. The H3 mutation cases are selected from the canonical M03 catalog only when the reviewed implementation path is changed; results are not counted as full M01–M19 qualification. Infrastructure, compilation, timeout, or unrelated test failures are not kills.

The slice verdict is independent of the parent harness verdict. Even if all 003A cases pass, 003A may report COMPLETE only when A01–A14 pass, and the parent HARNESS-003 remains INCOMPLETE until all other slices and parent gates are closed.

## 6. Review and configuration control

Independent specification reviews:

- `camera_architecture_odm`: v1.0.0 initial changes required (timeout drift, unsupported clock tolerance, ambiguous cancellation observation); re-review approved after correction. Reviewed v1.0.1/schema v1.2.0 and approved after the binding list was completed.
- `camera_security_privacy`: v1.0.0 approved with no policy drift. v1.0.1/schema v1.2.0 approved with implementation conditions: pin expected device/camera before child execution, derive the expected media identity from independent host inventory, and reject old evidence as current PASS while retaining it historically.
- `camera_testing_verification`: v1.0.0 confirmed COMMAND-RACE five-second test-level bound. v1.0.1/schema v1.2.0 approved with implementation conditions: enforce declarative bindings in the production evaluator, provide 30 seconds in the TC-002 positive UTC interval, and ensure the current evaluator supports v1.2.0 without accepting stale 1.1.0 evidence for this run.

Reviews covered the specification and mapping only; they did not inspect implementation or establish runtime evidence. Version 1.0.1 adds explicit owner-command and media-path identity observations required to enforce the already-reviewed H3-003 host-binding requirement. The schema must be interpreted consistently with its `events[index].camera_id` binding paths. The executable case mapping must match this addendum and the parent specification exactly. Any requirement or threshold change requires a new reviewed revision; none is proposed here.
