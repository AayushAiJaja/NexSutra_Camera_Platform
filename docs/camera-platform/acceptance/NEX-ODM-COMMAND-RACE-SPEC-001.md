# NEX-ODM-COMMAND-RACE-SPEC-001 — Command Cancellation and Device Disconnection

**Version:** 1.0.0  
**Status:** Baselined after independent architecture, lifecycle and security review.  
**Task:** NEX-ODM-COMMAND-RACE-001

## Purpose and scope

This specification defines command outcomes in the authenticated device WebSocket control path when caller cancellation, deadlines, device disconnection, acknowledgements and command results compete. It applies to `connectivity.Server.Command` and its pending-command/session lifecycle. Subscriber authentication, tenant authorization, device credential policy, supported commands, replay protection, wire protocol, and public endpoint shape remain governed by their existing contracts and are not changed here. Full ODM acceptance is out of scope.

The contract distinguishes the original intermittent test observation from verified behavior. The hosted failure reported `camera device is disconnected` where the test expected `context.Canceled`; the same commit passed on retry. A bounded race-enabled repetition on baseline `616747b29de154abc3327a8b566d923952ed98a2` reproduced the failure at least once in 100 invocations. That test cancels before invoking `Command` and uses a one-second heartbeat timeout; therefore it does not establish that cancellation occurred during a write, nor does the reproduction establish the precise competing event. Source inspection independently confirms the caller context is used for persistent credential lookup and any lookup error currently enters the device invalidation branch. The historical event ordering remains undetermined.

## Terms and command lifecycle

- **Registered:** the command has passed prerequisites and has a request-ID entry in its selected session's pending map; it may still be waiting for write serialization or a transport write.
- **Dispatched:** the WebSocket write has returned successfully for a registered command.
- **Pending:** a registered command that has not reached a terminal state; pending does not imply that transport dispatch succeeded.
- **Terminal:** a command outcome selected once and only once: caller cancellation, caller deadline, command timeout, device/session unavailability, device rejection, or device result.
- **Session generation:** the concrete `deviceSession` object authenticated for a device. A replacement connection is a different generation even when its device identifier is identical.
- **Terminal linearization point:** the first terminal transition committed while holding that pending command's owning session mutex. Later competing terminal events cannot overwrite it.

An accepted acknowledgement is an intermediate state, not completion. A negative acknowledgement is terminal. A positive acknowledgement permits a result; a result before positive acknowledgement remains invalid under the existing protocol. Once dispatch succeeds, cancellation cannot retract a command already delivered to the device; it terminates the caller's wait and retires local pending state, while the result is no longer returned to that caller.

## Normative requirements

### CR-001 — Caller cancellation

Static request syntax and supported-command validation SHALL retain first precedence. For a syntactically valid supported command, an already-canceled or expired caller context SHALL be returned before session lookup, credential lookup or side effects. The command timeout starts at this point. It also covers session-dependent command allowlist authorization; if the timeout expires during a prerequisite, `context.DeadlineExceeded` is returned. Otherwise absent/stale session and credential errors retain their existing fail-closed classifications, and per-device command allowlist denial remains `ErrForbidden`. This ordering does not bypass authorization; it only decides which error is observable when the caller has already terminated its request.

Cancellation committed before the atomic `WAITING_FOR_WRITE -> WRITING` claim SHALL prevent transport writing. Waiting for write serialization SHALL be interruptible by the combined caller/command context, with a context recheck after acquiring the gate so a ready gate cannot mask a completed context. After acquiring serialization, the command SHALL atomically claim `WAITING_FOR_WRITE -> WRITING` under the session mutex, rechecking that no terminal state exists, the session is open, and the selected generation remains current. This transition is the logical start of writing; a terminal event that commits afterward may race with the subsequent syscall, so peer delivery can be indeterminate. The bounded write context SHALL be canceled by caller cancellation, caller deadline, command timeout, or session disconnection. Once a pending command is registered, these events may commit a terminal outcome even while waiting for the write gate or while transport writing is in progress. `Command` SHALL join the bounded write operation before releasing write serialization. If `Write` returns successfully, dispatch is considered accepted unless a terminal outcome has already committed; local cancellation/disconnection during writing cannot prove that no bytes reached the peer. If `Write` returns an error, the write-error handler SHALL acquire the same session mutex and commit an outcome only if none is already terminal: a context-derived error (caller or command deadline) if present, otherwise `ErrUnavailable`. A previously committed disconnection or cancellation remains authoritative. No independent write-error precedence exists. `ctx.Err()` identity SHALL remain discoverable with `errors.Is` through adapters. Cancellation of a request SHALL NOT invalidate an otherwise valid device session or credential.

### CR-002 — Deadline expiration

Caller deadline expiration SHALL be distinguishable from explicit cancellation as `context.DeadlineExceeded`. The configured command timeout SHALL also terminate a command as `context.DeadlineExceeded`. It SHALL be bounded while awaiting server lifecycle lock acquisition, session and credential checks, per-device authorization, write serialization, transport writing, acknowledgement and result. A deadline SHALL NOT be converted to device disconnection solely because a credential lookup or another context-aware prerequisite returned due to that caller or command deadline.

One command-timeout budget SHALL begin immediately after static syntax and supported-command validation and cover context-aware server lifecycle lock acquisition, session/credential verification, per-device allowlist authorization, pending registration, write serialization, transport write, acknowledgement, and final result. Implementations SHALL NOT restart the full timeout after dispatch or acknowledgement. The caller deadline and command timeout are independent limits; either is represented as `context.DeadlineExceeded`. Any context-derived credential lookup failure, including expiration of the internally created command-timeout context, SHALL NOT invalidate credentials, tickets, or the authenticated session. If the transport write returns success after cancellation/disconnection has committed during the write, delivery may have occurred but the committed terminal outcome remains authoritative to the caller. If the write fails without another terminal event committed, its handler commits the observed caller/command context error or `ErrUnavailable` under the same session mutex. The implementation SHALL NOT automatically retry a command whose delivery may be indeterminate.

### CR-003 — Device disconnection

If the selected session is absent, closed, stale under the existing heartbeat policy, or replaced before transport writing begins, `Command` SHALL fail closed with `ErrUnavailable` and SHALL NOT dispatch. A disconnect can commit a terminal unavailable outcome while waiting for or performing the write. If the write is already in progress, peer receipt may be indeterminate. A successful write after disconnection has committed does not change the terminal outcome and SHALL NOT be redirected to a replacement. Any later acknowledgement/result SHALL be ignored. Authoritatively revoked, expired, missing, mismatched, or malformed credentials SHALL continue to invalidate the relevant session and reject dispatch.

### CR-004 — Competing terminal events

Cancellation, caller deadline, command timeout, session disconnection, transport write failure, negative acknowledgement and final result SHALL use one serialized terminal transition per registered command. A context cancellation/deadline callback and session-disconnect handler SHALL attempt to commit through the owning session mutex. The terminal event is considered to occur when its handler commits the transition, not when an unsynchronized external condition first becomes ready. The first committed terminal transition SHALL win; event readiness in a Go `select` SHALL NOT choose the externally visible outcome. Concurrent events without an established synchronization order are resolved by commit order, not by an unstated blanket priority. Positive acknowledgement is nonterminal. A negative acknowledgement remains a successful command-response value with the existing `accepted:false` and `execution.state:"REJECTED"` shape, not a transport error. Before pending registration, prerequisite failures use the precedence in CR-001/002/003/008; after registration all terminal events use the same arbitration, including during write synchronization and transport writing. The context-cancel callback SHALL be stopped after terminal cleanup and SHALL NOT outlive the command/session owner.

### CR-005 — Command lifecycle integrity

Each command SHALL have at most one terminal state and one caller completion. Pending entries SHALL be removed exactly once on every terminal path. A matching acknowledgment/result received while a command is registered but before `Write` succeeds SHALL be staged, not allowed to complete the command; it becomes eligible for normal protocol processing only after successful write return. If the write fails or another terminal event commits first, staged messages SHALL be discarded. Duplicate, late, mismatched or post-terminal protocol messages SHALL NOT complete another command or mutate its result. Existing request-ID replay protection and bounded pending/replay limits SHALL remain effective.

### CR-006 — Resource lifecycle

Cancellation, deadline, timeout and disconnect SHALL release command-owned waiters and pending state within the applicable operation deadline plus at most one second of test-observed cleanup latency after the controlling barrier is released. No command SHALL wait indefinitely on a mutex, channel, socket write or device response. Session shutdown SHALL wake all pending callers. Tests SHALL verify bounded goroutine/pending cleanup without arbitrary sleep-based ordering, using explicit completion signals for goroutines owned by the test rather than global goroutine-count deltas.

### CR-007 — Device reconnection and replacement

Every command SHALL remain bound to the exact authenticated session generation selected for dispatch. The `WAITING_FOR_WRITE -> WRITING` claim SHALL atomically check the current device-session map entry and the selected session's terminal/closed state relative to removal and replacement. The synchronization order between that claim and session removal/replacement SHALL be explicit and deadlock-free. If removal/replacement commits first, the command fails unavailable without writing; if the writing claim commits first, the command remains bound to that old generation, and later removal may terminate it while delivery is indeterminate. Cleanup of an older connection SHALL NOT delete, close, cancel, or complete commands owned by a newer generation. A command SHALL NOT be silently redirected or replayed to the replacement.

### CR-008 — Security invariants

Existing camera/device identity binding, tenant authorization, credential expiry/revocation, command allowlists, request-ID replay protection and fail-closed dispatch SHALL remain unchanged. Cancellation or reconnect SHALL NOT authorize a command, replay a command, or route it to another device. Credential-store uncertainty remains fail-closed for dispatch. Caller cancellation, caller deadline, or the internal command deadline returned by a context-aware credential lookup SHALL NOT be treated as evidence that the credential is invalid or revoked. A non-context operational credential-store read failure SHALL fail the command closed without treating the failure as authoritative credential invalidity or tearing down a currently authenticated device session. Authoritative evidence of missing, expired, revoked, mismatched, or malformed credentials retains existing invalidation behavior.

### CR-009 — External error compatibility

The API's existing mapping SHALL remain: cancellation to HTTP 408, deadline/command timeout to HTTP 504, and unavailable device/session to HTTP 503. Authorization errors and unsupported commands retain their existing mappings. This task SHALL NOT introduce a new public error type or retry policy. Internal wrapping MAY change only if `errors.Is` and the established API mapping remain intact.

### CR-010 — Verification determinism

Tests SHALL use controllable barriers, fake stores and connection/write hooks or equivalent synchronization to establish event ordering. Arbitrary sleeps SHALL NOT be used to cause a race. Tests SHALL cover cancellation before dispatch, while awaiting serialization, during write, after dispatch; caller and command deadlines; disconnection before/during/after dispatch; both established event orders and simultaneous arbitration; concurrent same/different device commands; reconnect/replacement cleanup; duplicate disconnect; pending/goroutine cleanup; and authorization/revocation preservation. The test for CR-007 SHALL prove an old generation's cleanup cannot affect the replacement.

## State and invariants

```text
VALIDATED -> PREREQUISITES -> REGISTERED -> WAITING_FOR_WRITE -> WRITING -> DISPATCHED -> ACKNOWLEDGED -> TERMINAL
    |              |              |              |             |              |
    +-- error -----+--------------+--------------+-------------+--------------+
                                           terminal winner
DISPATCHED -> TERMINAL: negative acknowledgement / disconnect / cancel / timeout / result
WRITING -> DISPATCHED or TERMINAL: write result / already committed event
```

Before registration, cancellation/deadline and session state are checked at each prerequisite boundary. After registration, successful WebSocket write is the dispatch boundary but terminal arbitration is active both before and after that boundary. Cancellation/disconnect during a write can commit while delivery remains indeterminate; the write is still joined before its serialization resource is released. After a successful write, ack/result/disconnect/context/timeout events continue the same single terminal commit. A positive ack is an intermediate transition only; a negative ack is terminal. All transitions are scoped to a request ID in one session generation.

Invariants:

1. No command is written after a pre-dispatch cancellation/deadline or stale-generation decision has committed.
2. No event overwrites a committed terminal result.
3. Session removal affects global device routing only if the removed session pointer is still current.
4. A caller context error from prerequisite I/O does not alter credential/session state.
5. Credential-store uncertainty still prevents dispatch.
6. Every pending entry is retired on terminal completion, and stale messages are inert.

## Requirements-to-test traceability

| Requirement | Verification cases |
|---|---|
| CR-001 | CR-TC-001, 002, 003, 007 |
| CR-002 | CR-TC-004 |
| CR-003 | CR-TC-005, 006, 008 |
| CR-004 | CR-TC-007, 008, 009 |
| CR-005 | CR-TC-009, 014, 015 |
| CR-006 | CR-TC-002, 003, 004, 006, 015 |
| CR-007 | CR-TC-012, 013 |
| CR-008 | CR-TC-016 |
| CR-009 | CR-TC-001, 004, 005, 016 and API mapping regression |
| CR-010 | All applicable CR-TC-001..016 |

## Verification case contract

Every case below requires a fresh authenticated fixture unless stated otherwise. Each test must assert the returned error with `errors.Is`, command write count, pending count after completion, and absence of unauthorized side effects. Tests use explicit channels/barriers to establish the described ordering. Each case has a 5-second test-level bound; operation-specific contexts use the configured command timeout. Timeout of the test itself is FAIL, not PASS.

| Test ID | Preconditions and execution | Expected result / failure criteria | Evidence |
|---|---|---|---|
| CR-TC-001 | Subtests: unsupported command with canceled context; supported command with canceled context and no session; supported command with canceled context and a session. | Unsupported retains static validation error; supported command returns `context.Canceled` before lookup, regardless of session presence; zero command writes and no state mutation. | input, error class, lookup/write counters and session/pending snapshot |
| CR-TC-002 | Hold lifecycle lock and per-session write serialization in separate subtests; invoke command; cancel only after the relevant acquisition waiter is established. | Prompt `context.Canceled`; no command write; pending entry retired if registered; no unbounded mutex wait. | barrier order, elapsed, lock/write and pending counts |
| CR-TC-003 | Block controllable write; cancel after write begins; separately force successful and failed write returns. | Context event commits while write is blocked; the bounded write is joined; successful late write cannot overwrite terminal result and may have delivered; failed write follows the same commit rule. | write-enter/release ordering, commit notification, write result, terminal result |
| CR-TC-004 | Set caller deadline while waiting/processing; separately exhaust the configured end-to-end command budget at synchronization, write, ack and result boundaries. | `context.DeadlineExceeded`, never collapsed to `ErrUnavailable`; the single budget is not restarted at stage boundaries. | deadlines, stage barriers, total elapsed time, error class, pending snapshot |
| CR-TC-005 | No current authenticated session before dispatch. | `ErrUnavailable`; zero writes. | session state and write count |
| CR-TC-006 | Disconnect selected session while controlled write is blocked; release write as success and then as failure in separate subtests; separately order replacement before/after writing claim. | Disconnect commits unavailable while write is in flight; later successful write cannot overwrite it and peer receipt may be indeterminate; failed write also cannot overwrite it. Replacement-before-claim prevents writing; claim-before-replacement remains bound to old generation. | session generation, claim/removal barriers, write barrier/result, terminal commit sequence, outcome |
| CR-TC-007 | Block event handlers at a test barrier; allow cancellation handler to commit terminal state under session mutex, observe commit, then release disconnect handler. | `context.Canceled`/`DeadlineExceeded`; later disconnect cannot overwrite. | explicit terminal-commit notification and state |
| CR-TC-008 | Block event handlers at a test barrier; allow disconnect handler to commit terminal state under session mutex, observe commit, then release cancellation handler. | `ErrUnavailable`; later cancellation cannot overwrite. | explicit terminal-commit notification and state |
| CR-TC-009 | Establish separate ordered cancel-first/disconnect-first subtests using test-controlled handler barriers; add a simultaneous-readiness subtest. Run during write and after dispatch. | Ordered subtests' observed API outcome matches the independently released first handler; simultaneous readiness yields exactly one permitted terminal result and no overwrite, with no asserted winner. Do not use implementation-reported winner as the test oracle. | test-controlled handler release order, handler-entry/commit observation, write outcome, returned error, completion count |
| CR-TC-010 | Dispatch two distinct commands to one device with controlled acks/results; separately deliver a response before write success. | Each correlates only to its own request; a pre-success response is staged and only processed after successful write; write failure discards it. | request IDs, write completion barrier, staged/processed response and pending counts |
| CR-TC-011 | Dispatch independent commands to two devices. | Progress/completion on one device does not serialize or complete the other. | per-device barriers/results |
| CR-TC-012 | Leave old-generation command pending; authenticate replacement. | Old command is unavailable or terminal by old-session contract; never replayed to new connection. | generation IDs and writes per connection |
| CR-TC-013 | Install replacement, then run old session cleanup. | Replacement remains current and usable; old cleanup cannot finish replacement command. | session pointer/generation and replacement command |
| CR-TC-014 | Repeatedly deliver disconnect/cleanup notifications. | One terminal completion and no panic/duplicate completion. | completion count and pending state |
| CR-TC-015 | Cancel, time out and disconnect controlled commands; wait on explicit done signals for test-owned goroutines. | Pending map returns to zero and owned goroutines finish within bound. | before/after counts, per-goroutine done signals and pending snapshot |
| CR-TC-016 | Deny command, revoke credential, cancel persistent-store lookup, expire the internal command budget during store lookup, and inject non-context credential-store read failure. | Denied/revoked commands never write; caller or internal timeout lookup error returns context error without session mutation; operational store failure returns fail-closed unavailable without session mutation; authoritative invalid credentials retain invalidation behavior. | authorization decision, error class, session/write/pending/credential snapshots |

## Failure classification and reporting

Failures are classified as implementation defect, test assumption defect, infrastructure limitation, security defect or unresolved. Historical reports and reproduced baseline behavior must be described separately. Passing repetitions do not prove absence of all races. Do not claim a historical root cause unless an event timeline is directly observed or the specific causal path is reproduced.

## Qualification and change control

The specification must receive independent architecture/lifecycle and security review before it is committed as the normative baseline and before executable implementation begins. Any change to authorization policy, public API error contract, device protocol or trust boundary is outside this task's routine implementation scope and requires human approval. A reviewed specification commit precedes executable changes. Final qualification additionally requires focused and expanded race testing, at least 100 uncached repetitions of the original regression, applicable repository tests, targeted non-equivalent mutations, independent final-candidate review, and exact-candidate hosted CI. This task does not authorize full Docker acceptance, merge, or changes to main.

## Limitations

The specification does not claim physical device semantics beyond the existing WSS protocol. A successful write proves transport dispatch, not physical command execution. A command timeout after dispatch does not prove whether the device performed the operation; callers must preserve existing timeout/unknown semantics and must not blindly retry non-idempotent operations.
