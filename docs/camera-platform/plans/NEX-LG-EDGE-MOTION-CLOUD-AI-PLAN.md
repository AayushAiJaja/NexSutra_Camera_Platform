# Architecture Plan: Edge Motion Gating & Cloud AI Frame Inference (`NEX-LG-EDGE-MOTION-CLOUD-AI-001`)

> **Status:** Draft Proposal — Revision 4 (Final Architecture Closure Correction; Owner Decisions D01–D07 Approved; Pending Focused Independent Closure Review)
> **Repository:** `NexSutra/NexSutra_Camera_Platform` (PR #22, branch `docs/nex-lg-edge-motion-cloud-ai-plan`)
> **Reviewed Candidate:** `cc94d18240ec5cc3d68e7d6c7f8304fda2d87833`
> **Baselines:**
> - `NexSutra_Camera_Platform`: `v0.1.0-engineering.2` (`a62e946a60f1933af708e7a9786d091089362488`)
> - `NexSutra_Legacy_Gateway`: `v0.1.0-engineering.1` (`2f830611e709d94821ff82049f85aabce864b9a6`)
>
> **Evidence Boundary:** Documentation-only architecture proposal. Does **not** claim
> implementation completion, physical camera validation, ARM64 hardware qualification,
> real AI accuracy qualification, production readiness, or ISP pilot readiness.

---

## 1. Objective & Scope

Add a **two-stage motion detection and cloud AI inference** pipeline to the NexSutra
Legacy Camera Solution while keeping the existing H.264 live-view passthrough path,
WP1-C v0.4 gateway contract, and native `/device/v1/*` sessions intact:

1. **Stage 1 — Edge Gateway (`NexSutra_Legacy_Gateway`):** Opt-in, lightweight motion
   gating running independently of active subscriber viewing, extracting sparse
   privacy-masked JPEG snapshots strictly in RAM (no local or continuous disk recording).
2. **Stage 2 — Cloud Platform (`NexSutra_Camera_Platform`):** Authenticated,
   fenced, single-use HTTPS snapshot ingest, tenant-scoped TTL-bounded storage,
   and a pluggable, vendor-independent asynchronous AI inference service returning
   structured detections (`person`, `vehicle`, `package`, `motion`).

*Out of scope for initial phases:* continuous recording, edge NPU object detection
(optional future hardware path), active theft deterrence/siren control, loitering
workflows, and production Kubernetes/cloud deployment automation.

---

## 2. Revised Architecture Diagram

```text
+-------------------+
| Local RTSP Camera |
+---------+---------+
          | RTSP/TCP (single pull per compatible source+profile;
          | separate substream allowed where justified)
          v
+----------------------------------------------------------------------+
| NexSutra Legacy Gateway (ARM64 Edge)                                 |
|                                                                      |
|  +----------------------------------------------------------------+  |
|  | SourceManager (ref-counted, owner-isolated, recovery-managed)  |  |
|  |   - owns rtsp.Session & FrameQueue (2 MiB/src, 4 MiB agg)      |  |
|  |   - independent fan-out to Live Consumer & Analytics Consumer  |  |
|  +---------------+------------------------------+-----------------+  |
|                  |                              |                    |
|                  v                              v                    |
|  +-------------------------------+  +-----------------------------+  |
|  | Live Consumer (UNCHANGED)     |  | Analytics Consumer (opt-in) |  |
|  | MediaBridge -> H.264 pass-    |  | - bounded drop-oldest tap   |  |
|  | through -> WHIP (Edge Proxy)  |  | - persistent decoder pool   |  |
|  +---------------+---------------+  |   (separate mem/CPU budget) |  |
|                  |                  | - 160x90 luma motion gate   |  |
|                  |                  |   + motion exclusion zones  |  |
|                  |                  |   + hysteresis & cooldown   |  |
|                  |                  | - pixel privacy redaction   |  |
|                  |                  |   (fail-closed before JPEG) |  |
|                  |                  | - inference JPEG (RAM only) |  |
|                  |                  | - bounded SnapshotQueue     |  |
|                  |                  +------+---------------+------+  |
+------------------|-------------------------|---------------|---------+
                   |                         |               |
      WHIP (HTTPS) |        mTLS WSS (meta)  |  mTLS HTTPS   | (single-use
      Bearer grant |    child_motion_event   |  JPEG upload  |  upload grant)
                   v                         v               v
+------------------+-------------------------+---------------+---------+
| NexSutra Camera Platform (Cloud / ISP-Hosted)                        |
|                                                                      |
|  +-------------------+   +----------------------------------------+  |
|  | MediaMTX v1.12.2  |   | Gateway Control & Event Ingest API     |  |
|  | + Sidecar + Edge  |   | - capability negotiation (v0.5 opt-in) |  |
|  |   (live view)     |   | - authoritative binding/tenant check   |  |
|  +-------------------+   | - atomic single-use upload grant store |  |
|                          | - final auth/revocation recheck        |  |
|                          | - per-cam/gw/tenant/global rate limits |  |
|                          +-----+--------------------+-------------+  |
|                                |                    |                |
|                                v                    v                |
|              +-------------------------+  +----------------------+   |
|              | PostgreSQL 16           |  | EventSnapshotStore   |   |
|              | - 005_gateway_v1.sql    |  | (encrypted, TTL,     |   |
|              | - 006_gateway_events.sql|  |  read-time expiry,   |   |
|              | - extended audit events |  |  orphan sweeper)     |   |
|              +------------+------------+  +----------+-----------+   |
|                           |                          |               |
|                           v                          v               |
|              +---------------------------------------------------+   |
|              | Async InferenceWorker Queue (bounded, fair)       |   |
|              | - pluggable vendor-independent AI backend         |   |
|              | - rechecks revocation & expiry before/after infer |   |
|              | - writes {label, confidence, bbox, ref_dims}      |   |
|              +---------------------------------------------------+   |
+----------------------------------------------------------------------+
```

---

## 3. Source, Analytics & Event Lifecycles (R01)

### 3.1 Verified Baseline Gap
In `NexSutra_Legacy_Gateway @ 2f83061`, `MediaBridge` owns `RTSPFrameSource` exclusively
per active live stream:
- `internal/media/bridge.go:73-92` — `activeStream.finish()` unconditionally closes `src`.
- `internal/media/bridge.go:304-325` — `StartStream()` invokes `sourceFactory(...)` to open RTSP.
- `internal/media/bridge.go:421-460` — `pumpStream()` calls `finish()` when the viewer stops or disconnects.
- `internal/media/bridge.go:476-528` — `StopStream()` tears down the sole `FrameSource`.

Consequently, an analytics tap attached solely inside `MediaBridge.StartStream()` cannot
run when no subscriber is viewing the camera.

### 3.2 Proposed `SourceManager` Lifecycle
Introduce a dedicated `internal/media/source_manager.go` (Phase 1) owning RTSP pulls
independently of `MediaBridge`:
- **Source key:** `(local_source_id, local_profile_id, endpoint_url_hash)`.
- **Reference counting:**
  - `consumers` tracks named attachments (`live:<stream_id>` and `analytics:<child_id>`).
  - Compatible consumers sharing the same source + profile reuse **one** RTSP/TCP connection via a non-blocking fan-out hub.
  - Separate RTSP connections are permitted when justified (e.g., main stream for live viewing and a low-resolution substream for analytics).
- **Lifecycle states:** `IDLE -> OPENING -> ACTIVE -> DEGRADED -> RECOVERING -> CLOSING -> CLOSED`.
- **Consumer isolation & backpressure:**
  - Each consumer receives its own bounded ring/queue.
  - If the analytics consumer falls behind, its queue drops oldest frames (incrementing `analytics_dropped_frames`) and **never** blocks the source reader or live consumer.
  - Analytics failures/panics/decoder crashes cannot stop or starve live WHIP sessions.
- **Independent teardown:**
  - Stopping a live stream releases only `live:<stream_id>`. If `analytics:<child_id>` remains attached and `analytics_enabled=true`, the RTSP source stays `ACTIVE`.
  - Disabling analytics releases only `analytics:<child_id>`.
  - `revoke_child` detaches **both** `live` and `analytics` consumers for that child and zeros pending RAM snapshots.
  - `revoke_gateway` tears down **all** sources, consumers, decoders, and RAM buffers immediately.
  - The RTSP connection closes only when `refCount == 0`.
- **Capacity reservation & admission control (`M01`):**
  - Distinguish **RTSP source capacity** (`maxRTSPSources`, shared source queue memory, uplink budget) from **live publishing session capacity** (`maxConcurrentStreams`).
  - Reserve dedicated headroom for authorized live viewing so analytics-only sources can never exhaust RTSP connections, source queue memory, or network slots needed for a new `start_stream`.
  - When a live-view request arrives under source saturation: throttle, suspend, or preempt the lowest-priority analytics-only source (oldest/longest-running idle motion source first), then admit the live request.
  - When live viewing ends and capacity returns, resume suspended analytics fairly (FIFO / round-robin by longest suspension time).
  - **Late-joining live consumers:** Newly attached live consumers wait for a valid complete **SPS + PPS + IDR** access unit (re-emitting cached matching SDP/inline parameter sets ahead of the IDR) before transitioning to `publishing` — never forwarding mid-GOP P-frames.
  - **Credential changes, rebinding & lease expiry:** Credential rotation or rebinding updates/reopens the affected `SourceManager` entry atomically; revoked authorization or **control-session lease expiry** (`LEASE_EXPIRED` / loss of trusted cloud control) suspends/stops affected analytics consumers and zeros pending RAM snapshots.
- **Compatibility:** Existing WHIP publishing, `MediaAuthAuthority`, and RTSP/TCP security policies remain unchanged.

---

## 4. Motion Detection Inputs, IDR Limitations & Capabilities (R02)

### 4.1 IDR-Only Limitations
Max sampling at `1 fps` does **not** guarantee a camera emits an IDR keyframe every second.
Real IP cameras commonly use GOP lengths of 1–10 seconds (or irregular dynamic GOPs), so
an intrusion occurring between widely spaced keyframes can be missed under IDR-only gating.

### 4.2 Operating Envelope & Degraded States
| Parameter | Provisional Target | Notes |
|---|---|---|
| Preferred IDR interval | `<= 1.0 s` | Best coverage for IDR-only edge motion gating |
| Supported IDR interval | `<= 2.0 s` | Acceptable for basic motion alerts (higher latency) |
| Maximum sampling gap before `DEGRADED` | `> 4.0 s` | Triggers `analytics_state: degraded` (`reason: idr_interval_exceeded`) |
| Target keyframe-arrival-to-upload latency (`M06-A`) | `<= 5.0 s` (p95) | Measured from complete IDR keyframe arrival at gateway to cloud upload completion (excludes GOP wait) |
| Target motion-onset-to-upload latency (`M06-A`) | `<= GOP + 5.0 s` (p95) | Includes sampling wait for the next IDR keyframe (`<= 6.0 s` @ 1 s GOP, `<= 7.0 s` @ 2 s GOP) |

- **2 s – 4 s IDR gap band (`M06-A`):** Intervals in `(2.0 s, 4.0 s]` remain `active` with a warning telemetry counter (`idr_gap_warn`); intervals `> 4.0 s` transition to `degraded: idr_interval_exceeded` and recover back to `active` after 3 consecutive keyframes with interval `<= 2.0 s`.

- **Complete access units required:** Only complete, sequence-continuous Annex-B H.264
  access units with matching **SPS + PPS + IDR** (from inline parameter sets or SDP
  `sprop-parameter-sets`) are passed to the decoder. Corrupt/truncated AUs are dropped.
- **Degraded capability reporting:** Analytics status reports closed states:
  `disabled | active | degraded | unavailable` with explicit reason codes
  (`idr_interval_exceeded`, `decoder_unavailable`, `decoder_crashed`,
  `source_unreachable`, `mask_policy_invalid`, `budget_exceeded`).
- **Alternative inputs (evaluated in Phase 0/4):**
  1. **Low-resolution RTSP substream** (e.g., `640x360` or `320x180`, 1–2 fps) — preferred when the camera exposes a compatible H.264 substream.
  2. **Camera-native ONVIF motion/analytics events** (PullPoint/Subscription) — optional trigger hint to reduce edge CPU; never trusted without rate limits and validation.
  3. **Full frame decode of substream** (Phase 4 evaluation only if IDR spacing is unacceptable).
- **Measurable event-coverage criteria:** Synthetic evaluation defines scripted moving-object
  durations (`1 s`, `2 s`, `5 s`) and records recall/miss rate as a function of GOP length.
- **Scope boundary:** Prototype motion gating is **best-effort event alerting**, explicitly
  **not** security-qualified or UL/EN-grade intrusion detection.

---

## 5. Decoder Feasibility & Edge Resource Budgets (R03)

> **Important:** All budgets below are **provisional estimates** until measured by the
> Phase 0 ARM64 benchmark. Producing a `160x90` thumbnail does **not** avoid decoding at
> the source bitstream resolution (e.g., `1920x1080` DPB reference buffers still apply).

### 5.1 Separated Provisional Memory Budgets (Per Gateway)
| Pool | Provisional Budget | Accounting / Notes |
|---|---|---|
| Live RTSP `FrameQueue` (existing) | `2 MiB` / source, `4 MiB` agg | Unchanged; isolated from analytics |
| Encoded IDR tap buffer | `1 MiB` / camera, `2 MiB` agg | Holds complete Annex-B AU pending decode |
| Decoder working memory (native/DPB) | `16–32 MiB` / active decoder | Sized for `1920x1080` YUV420p reference frames + native heap/subprocess RSS |
| Decoded full-res frame buffer | `3.1 MiB` / `1080p` YUV420p | Immediately downscaled & released (zero queuing) |
| Intermediate `160x90` luma + bg model | `64 KiB` / camera | 2–4 small luma grids for rolling background + mask |
| Encoded JPEG `SnapshotQueue` (RAM only) | `256 KiB` / snap, `2 MiB` agg | Drops oldest on overflow; zeroed on close/revoke |
| **Total provisional analytics envelope** | **`~24–40 MiB` (1 active decoder)** | **Must be validated on target ARM64 RAM before Phase 1 merge** |

### 5.2 Hard Processing Limits (Provisional)
- **Max source resolution:** `1920x1080` (reject higher resolutions with `degraded: resolution_unsupported`).
- **Max access unit size:** `1 MiB` (matches existing `maxAccessUnitBytes`).
- **Concurrent decoders & context isolation (`M02`):**
  - Provisional baseline is `1` persistent LGPL-only FFmpeg subprocess on constrained ARM64 CPU, **strictly subject to Phase 0 benchmarking** (if the benchmark disproves safe/fast source switching in a single shared process, allow a bounded alternative such as per-camera reset/restart or bounded worker pool within the RAM envelope).
  - **Per-camera context isolation:** Maintain camera-specific SPS/PPS parameter sets, resolution metadata, and decoder state. Never feed frames from camera B into an unreset camera A decoder context. Flush/reset decoder context (or rotate worker instance) cleanly whenever `(local_source_id, profile_id, sps_pps_hash, resolution)` changes.
  - **Strict output correlation:** Tag every decoded frame job with an immutable correlation tuple `(request_seq, gateway_id, child_id, local_source_id, profile_id, binding_revision, input_au_sha256, pts_ts)`. Any output whose tag or dimensions do not match the in-flight job is discarded and triggers worker recycle — preventing cross-camera attribution or cross-tenant exposure.
  - **Max enabled cameras & fairness:** Bound enabled analytics cameras per gateway (`maxAnalyticsCameras`, provisional; finalized at Phase 0 exit) and schedule round-robin with starvation avoidance; shed lowest-priority/most-recently-sampled camera under overload.
- **Per-frame decode deadline:** `250 ms` (timeout kills/recycles worker and emits `decoder_crashed` / `degraded`).
- **Saturation behavior:** Drop pending analytics frames cleanly under CPU/RAM pressure; never throttle or disrupt live WHIP viewing.
- **Crash isolation:** Decoder crash restarts with bounded backoff (`1s -> 5s -> 30s`, max 5 restarts/min -> `degraded: decoder_unavailable`).

### 5.3 Decoder Option Comparison (Phase 0 Benchmark Required)
| Option | Pros | Cons / Risks |
|---|---|---|
| **Persistent FFmpeg subprocess (`libav` via pipe, cleared env, no shell)** | Mature, battle-tested H.264 parser, hard process crash/memory isolation (`RLIMIT_AS`/cgroup), no CGO cross-compile headaches | Higher baseline RSS (~15–30 MiB/proc), pipe IPC overhead, **licensing review required** (LGPL vs. GPL build flags — exclude `--enable-gpl` / `libx264`) |
| **In-process native library (`libavcodec` via CGO)** | Lower IPC overhead, tighter buffer control | Complex ARM64 Buildroot/CGO cross-compile, native crash takes down entire gateway process (violates live-view isolation) |
| **Custom pure-Go H.264 decoder** | Zero native deps | **Rejected:** impractical maintenance, security parser risk, and slow ARM64 decode |

**Recommended direction (D04):** Benchmark a **single persistent, sandboxed FFmpeg subprocess**
(LGPL-only build, cleared env, no shell, strict pipe bounds) in Phase 0 before locking in
the decoder choice. **Never** spawn a new decoder process per frame.

---

## 6. Image Quality, Resolution & Bounding-Box Reference (R04)

Separate the **motion-scoring image** from the **cloud AI inference image**:

| Purpose | Evaluation Target Resolution | Format / Quality | Size Cap | Notes |
|---|---|---|---|---|
| Edge motion scoring | `160x90` (grayscale luma) | Raw RAM grid | `14.4 KiB` | Never uploaded |
| Basic cloud AI inference | `640x360` (evaluation target) | JPEG `q=75–82`, 4:2:0 | `<= 128 KiB` typ., `<= 256 KiB` hard | Candidate for nearby person/vehicle |
| High-detail inference (future eval) | `1280x720` (where justified) | JPEG `q=75–80`, 4:2:0 | `<= 256 KiB` hard | Candidate for distant objects / small packages |

*All resolutions above are **evaluation targets**, not qualified requirements.*

- **Orientation & aspect ratio:** Preserve original display aspect ratio (apply EXIF/rotation
  metadata consistently; strip unnecessary camera EXIF/GPS/serial metadata before upload).
- **Privacy masking order:** Apply pixel redaction masks **before** JPEG encoding and **before**
  any cloud upload (see Section 8).
- **Canonical bounding-box contract:** Cloud detections return normalized coordinates
  `bbox: { x, y, w, h }` in `[0.0, 1.0]` **plus** explicit `reference_width`, `reference_height`,
  and `coordinate_space: "redacted_snapshot"` so downstream UIs map boxes accurately across
  resized thumbnails.
- **Image suitability criteria (Phase 4):** Person, vehicle, and package detection require
  minimum apparent pixel height thresholds validated against real-model recall (e.g., evaluate
  `>= 48–64 px` apparent object height for reliable small-object/package detection).

---

## 7. Event Authorization, Fencing, Wire Contract & Audit Schema (R05, R09, R10)

### 7.1 Upload Transport Comparison (R10)
| Criterion | Direct mTLS HTTPS to Platform (Recommended — D02) | Presigned Object-Storage URLs |
|---|---|---|
| Query-string secrets | **None** — uses `Authorization: Bearer <grant>` header + mTLS | **Conflict:** standard presigned URLs embed signatures in `?X-Amz-Signature=...` query strings |
| Single-use enforcement | **Strong:** atomic DB/store consumption at Platform before storing | **Weak:** ordinary presigned PUT URLs are replayable until expiry |
| Final revocation recheck | **Strong:** Platform rechecks active binding, epoch, and revocation at upload commit | **Weak:** object store does not know about Platform revocation state |
| Log redaction & SSRF | Existing Platform redaction + no extra egress host on gateway | Extra external egress destination + strict URL/query redaction required |
| Scale at very high volume | Platform handles bytes (bounded by proxy/worker pool) | Offloads bytes directly to object store |

**Recommendation (D02):** Use **direct mTLS HTTPS upload to Camera Platform** for Phases 2–3.
If presigned URLs are ever revisited at scale, a separate ADR must specify replay prevention,
zero-query-log proxies, strict egress allowlisting, short TTL (`<= 30 s`), and post-upload
quarantine until Platform verifies authorization.

### 7.2 Versioned Event & Upload State Machine (R05)
```text
EVENT_CREATED (edge RAM)
  -> METADATA_SENT (mTLS WSS: child_motion_event, idempotent by event_id)
  -> GRANT_ISSUED (cloud atomic tx: validates session, binding_revision, epoch, quotas)
  |    \-> REJECTED (STALE_SESSION | STALE_BINDING | POLICY_DISABLED | QUOTA_EXCEEDED | REVOKED)
  -> UPLOAD_IN_PROGRESS (edge mTLS HTTPS POST, Authorization: Bearer <upload_grant>)
  -> UPLOAD_VERIFIED (cloud atomic single-use consume + final auth/revocation recheck + JPEG/size/sha256 check)
  |    \-> UPLOAD_DENIED (GRANT_EXPIRED | GRANT_USED | GRANT_REVOKED | PAYLOAD_INVALID | STALE_BINDING)
  -> INFERENCE_QUEUED (bounded fair queue)
  -> INFERENCE_COMPLETED | INFERENCE_FAILED | CANCELLED_REVOKED | EXPIRED
  -> DELETED (retention sweeper removes object + metadata/detections)
```

### 7.3 Upload Grant Binding, Atomic Fencing & Retry Semantics (`M03-B`, `M03-C`)
Every upload grant is strictly bound to:
`(grant_id, gateway_id, cert_fingerprint_sha256, session_id, auth_epoch, child_id, binding_revision, event_id, mask_policy_version, max_bytes, expires_at, single_use=true)`.
- **`tenant_id` and `site_id` are NEVER trusted from the gateway** — always derived from the authoritative current binding row in PostgreSQL.
- **Common authoritative serialization invariant (`M03-B` — Mandatory Phase 2 Entry Requirement):**
  > **Verified baseline constraint:** `NexSutra_Camera_Platform` (`internal/camera/gateway/server.go:64-104, 347-375`) currently maintains `sessions` and `leaseUntil` in process memory, independent of PostgreSQL. **PostgreSQL row locking alone must NOT be assumed sufficient** to serialize changes to an independent in-memory session registry.

  All state mutations and authorization decisions affecting:
  - gateway session fencing and active lease state,
  - credential revocation,
  - binding changes (`binding_revision`, tenant/site assignment),
  - authorization epochs (`auth_epoch`),
  - mandatory privacy policy revisions (`mask_policy_version`), and
  - snapshot availability transitions (`COMMITTED -> AVAILABLE`)

  **must** be coordinated through a **single common authoritative serialization mechanism**.
  The exact technical mechanism (e.g., migrating the authoritative session/lease state to a
  persistent serialized registry or an equivalent single-writer coordination mechanism) shall be
  designed, specified, and independently reviewed during Phase 2. **Phase 2 implementation
  authorization remains BLOCKED** until the detailed security and protocol contract demonstrates
  how these invariants are satisfied.
- **Transactional commit-time authorization (`M03-B`):** Do **not** perform an auth check before an unprotected storage commit. Serialize final upload acceptance through the common authoritative serialization mechanism alongside the authoritative `gateway_credentials`, active `gateway_bindings`, session/lease state, and `gateway_snapshot_upload_grants` — verifying simultaneously:
  1. mTLS `cert_fingerprint_sha256` matches active credential,
  2. `session_id` matches live session with unexpired control-session lease (`lease_until > now()`),
  3. `auth_epoch` and `binding_revision` match current binding,
  4. `analytics_enabled == true` and `mask_policy_version` matches current mandatory policy revision (`M04-A`),
  5. `tenant_id` unchanged, grant unconsumed/unrevoked/unexpired, and payload passes `image/jpeg`, `<= max_bytes`, `sha256`.
  Only if **all** checks pass under that serialized authorization boundary may the grant be marked `consumed_at = now()` and the snapshot advance through `STAGED -> COMMITTED -> AVAILABLE` per §8.2.
- **Concurrent replay:** Only one concurrent upload succeeds; all others fail with `401/409` (`GRANT_USED`).
- **Event idempotency & retry matrix (`M03-C`):**
  - Idempotency scope: `(gateway_id, child_id, binding_revision, event_id)` with request payload hash.
  - Duplicate `event_id` with **conflicting payload hash** → reject `409 CONFLICT` (`IDEMPOTENCY_CONFLICT`).
  - Retryable failures (network drop before server commit, `503`/`429` before `consumed_at` is set) → gateway queries `event_status` lookup first on ambiguous response; if still `GRANT_ISSUED` and within event max age (`60 s`), retry with the same unconsumed grant.
  - **Replacement grants:** Permitted **only** when the prior grant expired unconsumed (`consumed_at IS NULL`) and event age `< 60 s` and current authorization/policy still passes — immediately revoking the superseded grant so single-use guarantees are never weakened.
  - Terminal failures (`GRANT_USED`, `GRANT_REVOKED`, `STALE_SESSION`, `STALE_BINDING`, `POLICY_DISABLED`, `MASK_POLICY_INVALID`, `PAYLOAD_INVALID`) → drop snapshot immediately; **zero** retries, zero duplicate storage, zero duplicate inference jobs.
- **Revocation / reassignment / lease expiry:**
  - *Policy disable:* cancels queued uploads, rejects in-flight uploads (`POLICY_DISABLED`).
  - *Mask policy update:* invalidates queued/pending snapshots tagged with older `mask_policy_version` (`MASK_POLICY_STALE`).
  - *Child revoke / tenant reassignment:* revokes child grants, cancels queued/in-flight inference, increments `binding_revision`.
  - *Gateway / credential revoke:* revokes all gateway grants matching scope/fingerprint, tears down WSS, cancels queued uploads & inference.
  - *Gateway reconnect / lease expiry:* old `session_id` grants fail fencing check (`STALE_SESSION` / `LEASE_EXPIRED`).

### 7.4 Backward-Compatible Capability Negotiation (`M03-A`)
> **Verified baseline constraint:** `NexSutra_Camera_Platform` (`internal/camera/gateway/server.go:377-390`) sends `hello` before receiving gateway messages, and `NexSutra_Legacy_Gateway` (`internal/cloud/parser.go:406-412`) enforces `requireExactKeys` (`heartbeat_interval_s`, `session_lease_s`, `max_children`). Adding new fields directly to `v1` `hello` **would break existing v0.4 gateways**.

- **Selected mechanism:** Negotiate v0.5 analytics support via **WebSocket subprotocol selection** on `GET /gateway/v1/connect` — advertise `nexsutra.gateway.v2` (supporting `analytics_v1`) alongside existing `nexsutra.gateway.v1` — **before** sending `hello` or any extended messages. (Alternative: explicit `protocol_version` negotiation in `/gateway/v1/enroll` response, rejected unless paired with subprotocol check.)
- **Fallback behavior:** If the gateway requests only `nexsutra.gateway.v1`, Platform negotiates `v1`, omits all analytics messages/fields, and leaves `analytics_enabled` inactive — zero weakening of mTLS, token auth, or fencing.
- **Native `/device/v1/*`:** Completely unchanged.
- **Compatibility matrix:**

| Platform \ Gateway | Gateway v0.4 (`v1` only) | Gateway v0.5 (`v2` + `v1`) |
|---|---|---|
| **Platform v0.4** (`v1` only) | `v1` negotiated; live view works, analytics inactive | Falls back to `v1`; live view works, analytics inactive |
| **Platform v0.5** (`v2` + `v1`) | Falls back to `v1`; strict `hello` keys preserved, analytics inactive | `v2` negotiated; `analytics_v1` enabled per child policy |

- **Closed negative error codes:** `ANALYTICS_DISABLED`, `STALE_SESSION`, `LEASE_EXPIRED`, `STALE_BINDING`, `QUOTA_EXCEEDED`, `GRANT_EXPIRED`, `GRANT_USED`, `GRANT_REVOKED`, `PAYLOAD_INVALID`, `IDEMPOTENCY_CONFLICT`, `TENANT_MISMATCH`, `MASK_POLICY_INVALID`, `MASK_POLICY_STALE`.

### 7.5 Existing Audit Schema Restriction (`R09`)
In `migrations/005_gateway_v1.sql:84-94`, `gateway_audit_events.event_type` has a strict
`CHECK` constraint allowing only 7 values (`binding.proposed`, `binding.approved`,
`binding.rebound`, `binding.revoked`, `gateway_credential.issued`,
`gateway_credential.rotated`, `gateway_credential.revoked`).

**Remediation in `migrations/006_gateway_events.sql`:**
- Add a **dedicated append-only `gateway_analytics_audit_events` table** (leaving `005_gateway_v1.sql`
  and existing `gateway_audit_events` constraints untouched for 100% backward compatibility),
  with closed `event_type` values:
  - `analytics.policy_updated`
  - `analytics.upload_grant_issued`
  - `analytics.snapshot_accepted`
  - `analytics.snapshot_denied`
  - `analytics.snapshot_deleted`
  - `analytics.inference_completed`
  - `analytics.inference_cancelled`
- **Strict sanitization:** Audit rows store IDs, hashes, sizes, outcome, and reason codes
  only — **never** raw images, JPEG bytes, credentials, bearer tokens, or query strings.

---

## 8. Privacy Masking & Retention Guarantees (R06)

### 8.1 Motion Exclusion vs. Privacy Masking
| Control | Purpose | Effect on Uploaded JPEG |
|---|---|---|
| **Motion exclusion zone** | Ignore trees, roads, flags | Pixels remain visible; only excluded from motion score |
| **Privacy redaction mask** | Hide sensitive areas (windows, neighbor property, public sidewalk) | Pixels **irreversibly filled** (solid black) **before** JPEG encoding and upload |

- **Policy versioning & stale-mask fencing (`M04-A`):** Each mask policy carries `mask_policy_version` and normalized `[0.0, 1.0]` rectangles mapped accurately across rotation/aspect ratio. Every snapshot and upload grant binds `mask_policy_version`:
  - If a mandatory privacy policy updates from `v1` to `v2` while a `v1` snapshot is captured or queued in RAM, the gateway **discards** the `v1` snapshot immediately.
  - At final upload commit, the Platform checks `grant.mask_policy_version == current_binding.mask_policy_version` inside the commit transaction and rejects mismatches with `MASK_POLICY_STALE`.
- **Fail-closed:** If a mandatory privacy mask policy is missing, corrupt, stale, or fails to apply, **drop the frame** and report `degraded: mask_policy_invalid`. Never upload an unmasked frame.

### 8.2 Snapshot Object States, Retention & Consistency (`M04-B`)
- **Explicit object states:** `STAGED -> COMMITTED -> AVAILABLE -> EXPIRED -> DELETED`.
  - **Strict visibility invariant:** **No snapshot** may be accessible to subscribers or eligible for inference before its successful transition to `AVAILABLE` (and while `expires_at > now()` and `deleted_at IS NULL`). `STAGED` and `COMMITTED` objects are strictly invisible.
- **Server-authoritative `expires_at`:** Computed exclusively by Platform clock; all derived inference detections **inherit** the exact parent event's absolute `expires_at` (never extending retention).
- **Read-time expiry enforcement:** Every API read enforces `WHERE state = 'AVAILABLE' AND expires_at > now() AND deleted_at IS NULL`, independent of periodic deletion lag.
- **Authoritative `COMMITTED -> AVAILABLE` transition & crash recovery:**
  - Write bytes to staging key -> enter authoritative serialized commit check (§7.3) verifying auth, session/lease, policy version, grant, and expiry -> mark `COMMITTED` -> promote object to final key.
  - Before marking `AVAILABLE`, execute an **authoritative, serialized recheck** through the common serialization mechanism (§7.3) confirming all six conditions still hold:
    1. current gateway authorization,
    2. active session and unexpired control-session lease,
    3. current `binding_revision` and `auth_epoch`,
    4. current mandatory `mask_policy_version`,
    5. unrevoked status (credential, gateway, and child), and
    6. snapshot not expired (`expires_at > now()`).
  - **Inference queue publication invariant:** Enqueue inference work **only after** the transition to `AVAILABLE` succeeds, using reliable and idempotent coordination (e.g., transactional outbox or equivalent).
  - **Concurrent-mutation fail-closed invariant:** Any concurrent revocation, mandatory privacy policy change, session fence, lease expiry, or snapshot expiry during staging, promotion, or transition **must** prevent the snapshot from becoming `AVAILABLE` and prevent subsequent inference execution.
  - On service restart or sweeper tick: delete `STAGED` objects older than `10 min`, retry incomplete `COMMITTED -> AVAILABLE` promotions only after passing the full serialized recheck above (else discard and delete), and reconcile orphaned objects with bounded retries/backoff.
- **In-flight inference:** Worker checks revocation, `mask_policy_version`, and `expires_at > now()` **before starting** and inside a **serialized commit transaction** before writing detections; discards results if revoked or expired mid-job.
- **AI provider data-governance guardrail:** Prohibit external AI providers from retaining, training on, or onward-transferring subscriber snapshots (D05 strongly favors ISP-hosted / self-hosted inference).

---

## 9. Aggregate Quotas, Overload Protection & Capacity Model (R07)

### 9.1 Multi-Level Rate Limits & Suppression (Provisional)
| Level | Provisional Limit | Purpose |
|---|---|---|
| Per camera | `cooldown >= 10 s`, max `6 snap/min` | Suppress persistent motion bursts |
| Motion hysteresis | Separate enter/exit thresholds + min duration | Avoid flapping at threshold edge |
| Per gateway | Max `20 snap/min`, outbound cap `<= 512 KiB/s` | Protect uplink & gateway CPU |
| Per tenant | Fair-share token bucket + bounded inference share | Prevent noisy-neighbor starvation |
| Global cloud ingest | Bounded worker pool + queue depth + max snap age `60 s` | Shed load gracefully under storm |

- **Persistent-motion suppression & burst semantics (`M06-B`):**
  - **Burst start:** Motion score exceeds `enter_threshold` for `>= min_enter_frames` (triggers immediately subject to cooldown; highest drop-retention priority).
  - **Ongoing burst:** While score remains above `exit_threshold` (lower than `enter_threshold` for hysteresis), emit at most one periodic keepalive update every `ongoing_interval` (provisional: `30–60 s`, disabled by default until Phase 0 tuning) to prevent continuous motion from flooding cloud AI inference.
  - **Burst end & rearm:** Motion score remains below `exit_threshold` for `>= quiet_rearm_duration` (provisional: `10 s`); resets state to idle so the next genuine motion event fires promptly.
- **Retry & outage policy:** Max `2` retries (only for retryable failures per §7.3) with jittered exponential backoff; drop oldest pending snapshots older than `60 s`. Zero unbounded disk/RAM buffering during prolonged outages.
- **Drop priority:** Drop low-score duplicate `motion` events first; preserve first event of each new burst and control-plane traffic (WSS heartbeats, live WHIP) at highest priority.
- **Observability metrics:** `analytics_events_received`, `analytics_events_dropped{reason}`, `analytics_queue_depth`, `analytics_upload_latency_ms`, `analytics_inference_latency_ms`, `analytics_decoder_crashes`, `analytics_orphan_deleted`.

### 9.2 Example Capacity Calculations (Illustrative, `~128 KiB` avg JPEG)
| Fleet Size | Normal (`0.2 snap/cam/hr`) | Sustained Event (`6 snap/cam/min` on 10% cams) | Storage (`24 h` TTL, Normal) |
|---|---|---|---|
| **100 cams** | `~0.006 snap/s` (`~0.8 KiB/s`) | `1 snap/s` (`~128 KiB/s`) | `~60 MiB` |
| **1,000 cams** | `~0.056 snap/s` (`~7 KiB/s`) | `10 snap/s` (`~1.25 MiB/s`) | `~600 MiB` |
| **10,000 cams** | `~0.56 snap/s` (`~72 KiB/s`) | `100 snap/s` (`~12.5 MiB/s`) | `~6 GiB` |

*Sustained-event storm at 10,000 cameras illustrates why global quotas, tenant fairness, and event suppression are mandatory before scale.*

---

## 10. Verification & Acceptance Matrix (`R08`, `M05`)

Absolute "zero performance impact" claims are replaced with **measurable regression thresholds**.
**Gate timing (`M05`):** Owner-approved **numeric** live-view performance and edge resource
thresholds (D06) are required at **Phase 0 exit** (prior to authorizing Phase 1 implementation).
Phase 4 real-AI accuracy targets (D07) are required **prior to Phase 4 qualification testing**.
Phase 0 decoder feasibility may use synthetic input on target ARM64 hardware without
constituting physical-camera, real-AI, or production qualification.

| Gate | Requirement / Scenario | Proposed Verification | Target / Threshold (Provisional) |
|---|---|---|---|
| **Functional** | Analytics active with 0 viewers | Unit + integration test (`SourceManager`) | Events fire with `live_consumers == 0` |
| **Functional** | Source capacity contention (`M01`) | Analytics-only fill + new live `start_stream` | Analytics preempted/throttled; live admits + gets SPS/PPS+IDR; analytics resumes |
| **Functional** | Simultaneous analytics + 2 live streams | Cross-repo synthetic E2E | All 3 consumers healthy; no deadlock |
| **Functional** | Live start/stop while analytics stays on | `SourceManager` lifecycle test | Analytics stays `ACTIVE`, RTSP not closed |
| **Functional** | Missing/irregular IDR frames (`M06-A`) | Synthetic GOP=`1s,2s,3s,5s` clips | Warns in `(2s,4s]`; `degraded` at `> 4 s`; recovers after 3 keyframes `<= 2 s` |
| **Functional** | Persistent motion & flapping (`M06-B`) | Synthetic continuous/oscillating clips | Fires burst start once, suppresses spam, rearms after quiet window |
| **Compat (`M03-A`)** | 2×2 protocol matrix (`v1`/`v2`) | Positive/negative WSS integration tests | All 4 cells pass; strict `v1` `hello` keys intact for v0.4 gateways |
| **Isolation (`M02`)** | Cross-camera decoder contamination | Distinct colored/labeled synthetic fixtures | Zero mismatched frames or cross-camera attributions |
| **Performance** | Live-view regression vs. baseline | Benchmark vs. `v0.1.0-engineering.1` (CPU, RAM, startup, drop rate, stability) | Owner-locked at **Phase 0 exit** (D06) |
| **Performance** | CPU & RAM saturation | Stress test (burst + slow upload) | Live WHIP continues within D06 threshold; analytics sheds oldest cleanly |
| **Robustness** | Malformed/oversized H.264 & JPEG | Fuzz/negative unit tests | Rejected cleanly; zero panic, zero OOM |
| **Robustness** | Decoder crash & recovery | Kill decoder subprocess mid-stream | Live WHIP unaffected; decoder restarts with backoff |
| **Security** | Concurrent single-use grant replay (`M03-B/C`) | Race test (`N=10` concurrent POSTs) + conflicting dup `event_id` | Exactly `1` succeeds; `9` fail (`GRANT_USED`); conflict `409` |
| **Security** | Cross-tenant access denial | Negative API tests | `404` on foreign event/snapshot/policy |
| **Security** | Stale session, lease expiry & binding rev | Negative grant/upload tests | Rejected (`STALE_SESSION` / `LEASE_EXPIRED` / `STALE_BINDING`) |
| **Security** | Revocation during upload & inference | Mid-flight revoke + race test | Upload denied at commit tx; inference result discarded |
| **Concurrency (`M03-B/M04-B`)** | Concurrent session fence, revoke, policy bump, or expiry during `COMMITTED -> AVAILABLE` | Deterministic barrier / race test across session registry and snapshot promoter | Serialized recheck prevents `AVAILABLE` transition; zero unauthorized visibility or inference enqueue |
| **Crash Recovery (`M04-B`)** | Process crash between object promotion, `AVAILABLE` commit, and inference enqueue | Fault-injection kill + restart reconciliation | Zero pre-`AVAILABLE` reads; idempotent enqueue after `AVAILABLE` only; expired/revoked items discarded and orphans cleaned |
| **Privacy (`M04-A`)** | Privacy-mask sentinel + stale policy update | Sentinel inside mask + update `v1->v2` during queue/upload | Zero unmasked pixels; `v1` snapshot discarded / `MASK_POLICY_STALE` |
| **Privacy (`M04-B`)** | Object states, expiry & orphan cleanup | Clock-advance + crash between commit/promote | `STAGED` invisible; read `404` at `expires_at`; orphan cleaned |
| **Resilience** | Inference timeout/overload/crash | Fault-injection test | Bounded queue sheds safely; reconciles on restart |
| **Regression** | Native `/device/v1/*` & WP1-C v0.4 | Existing full test suites (`-race`) | 100% pass; no breaking wire changes |
| **Real-AI Gate (Phase 4)** | Real model accuracy on labeled dataset | Separate qualification suite | Latency, precision, recall, FP rate (D07 locked before Phase 4) |
| **Hardware Gate (Phase 4)** | Target ARM64 gateway + real cameras | Isolated lab run | Validated RSS, CPU, thermals, IR/night false positives |

*Phases 0–3 produce **synthetic-only** evidence and do not qualify real AI accuracy, ARM64 hardware, or pilot readiness.*

---

## 11. Revised Risk Register

| ID | Risk | Severity | Mitigation |
|---|---|---|---|
| `RSK-01` | Analytics blocks or starves live WHIP viewing | High | Independent `SourceManager`, separate queues/budgets, non-blocking drop-oldest fan-out |
| `RSK-02` | Decoder OOM / native crash on constrained ARM64 | High | Phase 0 benchmark, persistent sandboxed subprocess, hard `1080p` & `1 MiB` AU limits |
| `RSK-03` | Missed intrusions due to large camera GOP/IDR interval | High | Degraded reporting (`> 4 s`), substream evaluation, explicit non-intrusion scope |
| `RSK-04` | Privacy leak (unmasked pixel or retained image) | High | Pre-JPEG solid redaction, fail-closed policy check, read-time expiry, sentinel tests |
| `RSK-05` | Event storm / noisy-neighbor cloud overload | High | Multi-level rate limits, hysteresis, fairness, `60 s` max age, drop priorities |
| `RSK-06` | Upload grant replay / cross-tenant exposure | High | Atomic single-use DB consume, full binding tuple, final acceptance recheck |
| `RSK-07` | FFmpeg GPL/licensing contamination in firmware | Medium | Verify LGPL-only build flags in Phase 0 before adoption |

---

## 12. Owner Decision Register (Recorded `2026-12-25`)

| ID | Decision | Approved Direction | Status |
|---|---|---|---|
| **D01** | Edge hardware class | Constrained ARM64 CPU baseline; optional NPU expansion later | `OWNER_APPROVED` |
| **D02** | Snapshot upload transport | Direct mTLS HTTPS upload to Camera Platform (Phases 2–3) | `OWNER_APPROVED` |
| **D03** | Default retention & limits | Start evaluating **`24h` TTL** & **`10s` cooldown**; finalize exact caps via Phase 0 benchmark | `OWNER_APPROVED` |
| **D04** | Edge H.264 decoder | Benchmark a persistent LGPL-only FFmpeg subprocess (cleared env, no shell) in Phase 0 before locking in | `OWNER_APPROVED` |
| **D05** | Cloud AI backend | Self-hosted, vendor-independent ISP-hosted inference service | `OWNER_APPROVED` |
| **D06** | Live-view regression thresholds | Use measurable startup latency, drop-rate, and CPU/RAM deltas; finalize exact numeric values at **Phase 0 exit** (before Phase 1 authorization) | `OWNER_APPROVED` |
| **D07** | Real-AI accuracy thresholds | Precision, recall, and false-positive rate per class; finalize exact numeric values prior to Phase 4 qualification | `OWNER_APPROVED` |

---

## 13. Revised Phased Implementation Roadmap & Lifecycle Boundaries

> **Lifecycle Boundaries (Mandatory):**
> - **Architecture acceptance != implementation completion.** Accepting this document establishes the design baseline only.
> - **Phase 0** decoder feasibility and resource benchmarking may proceed **only after** architecture acceptance and applicable task authorization.
> - **Phase 1** implementation requires successful Phase 0 verification **and** owner-approved numeric live-view performance and resource thresholds (`D06`).
> - **Phase 2** implementation authorization remains **BLOCKED** until an accepted, independently reviewed detailed security and protocol contract demonstrates how the common authoritative serialization and `COMMITTED -> AVAILABLE` invariants (§7.3, §8.2) are satisfied.
> - **Phase 4** real-AI qualification requires owner-approved numeric per-class accuracy thresholds (`D07`) locked prior to qualification testing.
> - **Physical hardware qualification, real-AI accuracy, production readiness, and ISP pilot readiness remain unverified.**

- **Phase 0 — Architecture Remediation, Feasibility & Owner Decisions:** Resolve D01–D07, run persistent FFmpeg LGPL ARM64/host decoder benchmark (RSS, CPU, decode time, licensing), lock numeric D06 thresholds & provisional budgets.
- **Phase 1 — Independent Edge Analytics Lifecycle (`NexSutra_Legacy_Gateway`):** Implement `SourceManager` (ref-counted fan-out), `internal/analytics/` motion gate, privacy redaction, bounded RAM `SnapshotQueue`, and synthetic tests. *(Gate: Phase 0 complete + numeric D06 thresholds approved.)*
- **Phase 2 — Versioned Cloud Event Contract & Ingest (`NexSutra_Camera_Platform`):** WP1-C v0.5 capability negotiation (`analytics_v1`), common authoritative serialization design & review (§7.3), `migrations/006_gateway_events.sql` (including `gateway_analytics_audit_events`), atomic single-use upload grants, direct mTLS HTTPS ingest, quotas, `EventSnapshotStore` (`COMMITTED -> AVAILABLE` invariant, §8.2), and read-time expiry + sweeper. *(Gate: **BLOCKED** pending accepted detailed security & protocol contract satisfying §7.3 and §8.2.)*
- **Phase 3 — Synthetic Cross-Repo Integration & Dev Viewer:** Async `InferenceWorker` (synthetic dev adapter), full-stack synthetic E2E covering R01–R09 scenarios, optional `gateway-viewer` recent-events panel.
- **Phase 4 — Real AI & Physical ARM64 Validation:** Labeled dataset evaluation (precision/recall/FP/latency), physical RTSP cameras, target ARM64 gateway RSS/CPU/thermal testing, IR/night false-positive tuning.
- **Phase 5 — Future Security Features (Planning Only):** Intrusion detection, loitering, notifications, and active theft deterrence. *Outside immediate implementation scope.*

---

## 14. Finding-by-Finding Remediation Matrix (`R01`–`R10` & Round 2 `M01`–`M06`)

*Recorded document-level closures (`R01`–`R04`, `R07`–`R10`) are preserved unchanged.
For the two residual items updated in Revision 4 (`M03-B`/`R05` and `M04-B`/`R06`),
dispositions are **proposed** only — closure is reserved for focused independent review.*

### 14.1 Round 2 Correction Matrix (`M01`–`M06`)

| Correction ID | Original Finding | Resolution | Exact Revised Section | Evidence | Remaining Limitation | Proposed Disposition |
|---|---|---|---|---|---|---|
| **M01** | `R01` | Added `SourceManager` admission control separating RTSP vs. live slots, preemption/throttling/fair resume, late-join SPS/PPS+IDR, credential/lease handling | §3.2, §10 | `internal/media/bridge.go:73-92, 304-325, 421-460, 476-528` | Implementation deferred to Phase 1 | `CLOSED` (document level) |
| **M02** | `R03` | Defined per-camera decoder context isolation/reset, strict output correlation tuple, bounded fallback if shared process fails benchmark, contamination tests | §5.2, §10 | D04 preserved (Phase 0 benchmark) | ARM64 RSS/CPU unmeasured until Phase 0 | `CLOSED` (document level) |
| **M03-A** | `R05` | Switched negotiation from `hello` field to WebSocket subprotocol (`nexsutra.gateway.v2` vs `v1`) with 2×2 compatibility matrix & fallback | §7.4, §10 | `server.go:377-390`, `parser.go:406-412` | Wire schema authored in Phase 2 | `CLOSED` (document level) |
| **M03-B** | `R05` | Established mandatory common authoritative serialization invariant covering session/lease registry (`server.go:64-104, 347-375`), revocation, bindings, epochs, privacy policy, and snapshot availability; explicitly barred assuming PG row locks alone suffice; gated Phase 2 entry (**BLOCKED**) on reviewed contract | §7.3, §10, §13 | `internal/camera/gateway/server.go:64-104, 347-375` | Exact mechanism designed/reviewed in Phase 2 | `ADDRESSED` (proposed for closure) |
| **M03-C** | `R05` | Added event idempotency scope, conflicting payload `409`, retry vs. terminal matrix, ambiguous status lookup, unconsumed-only replacement grants | §7.3, §10 | D02 preserved (direct mTLS HTTPS) | Implementation deferred to Phase 2 | `CLOSED` (document level) |
| **M04-A** | `R06` | Bound `mask_policy_version` to snapshots & grants; discard queued stale snapshots; commit-time `MASK_POLICY_STALE` check | §7.3, §8.1, §10 | Fail-closed redaction invariant | Implementation deferred to Phase 1–2 | `CLOSED` (document level) |
| **M04-B** | `R06` | Required authoritative serialized recheck of all 6 conditions before `COMMITTED -> AVAILABLE`, barred pre-`AVAILABLE` visibility/inference, mandated post-`AVAILABLE` reliable/idempotent inference enqueue, and added concurrency + crash-recovery test rows | §8.2, §10, §13 | Object-store/DB consistency invariant | Fault-injection tests implemented in Phase 2–3 | `ADDRESSED` (proposed for closure) |
| **M05** | `R08` | Moved D06 numeric sign-off to **Phase 0 exit**; added contention, isolation, compat, privacy-policy, and Phase 4 pre-test accuracy gates | §10, §12 | D06/D07 preserved | Numeric thresholds set at Phase 0 exit | `CLOSED` (document level) |
| **M06-A** | `R02` | Split `keyframe-arrival->upload` vs. `motion-onset->upload`; clarified `(2s,4s]` warning band and recovery hysteresis | §4.2, §10 | Camera GOP variability | Lab tuning in Phase 4 | `CLOSED` (document level) |
| **M06-B** | `R07` | Defined burst start, ongoing keepalive, hysteresis exit, quiet rearm window, and flapping/storm tests | §9.1, §10 | Provisional caps (D03) | Final numbers set in Phase 0 | `CLOSED` (document level) |
| **M06-C** | Docs | Aligned header, decisions (D01–D07 `OWNER_APPROVED`), matrix, and PR #22 description | Header, §12, §14 | Git diff on PR #22 | None | `CLOSED` (document level) |

### 14.2 Original Finding Traceability (`R01`–`R10`)

| Finding | Status | Notes |
|---|---|---|
| **R01** | `CLOSED` (document level) | Preserved from Round 2 closure review (`M01`) |
| **R02** | `CLOSED` (document level) | Preserved from Round 2 closure review (`M06-A`) |
| **R03** | `CLOSED` (document level) | Preserved from Round 2 closure review (`M02`) |
| **R04** | `CLOSED` (document level) | Preserved from Round 1 re-review |
| **R05** | `ADDRESSED` (Round 4 `M03-B`) | Mandatory common serialization invariant & Phase 2 entry gate added; proposed for final independent closure review |
| **R06** | `ADDRESSED` (Round 4 `M04-B`) | Serialized `COMMITTED -> AVAILABLE` recheck & post-`AVAILABLE` enqueue invariant added; proposed for final independent closure review |
| **R07** | `CLOSED` (document level) | Preserved from Round 2 closure review (`M06-B`) |
| **R08** | `CLOSED` (document level) | Preserved from Round 2 closure review (`M05`) |
| **R09** | `CLOSED` (document level) | Preserved from Round 1 re-review |
| **R10** | `CLOSED` (document level) | Preserved from Round 1 re-review |
