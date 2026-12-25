# Architecture Plan: Edge Motion Gating & Cloud AI Frame Inference (`NEX-LG-EDGE-MOTION-CLOUD-AI-001`)

> **Status:** Draft Proposal — Revision 2 (Post-Review Remediation; Pending Independent Re-Review & Owner Decisions)
> **Repository:** `NexSutra/NexSutra_Camera_Platform` (PR #22, branch `docs/nex-lg-edge-motion-cloud-ai-plan`)
> **Reviewed Candidate:** `5a1886c3ec94b5ef133f94d7c2192b88897d50ec`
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
- **Capacity reservation:** Live-view streaming slots (`maxConcurrentStreams`) are accounted separately from analytics consumers so enabled analytics cannot exhaust live-view capacity.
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
| Target motion-to-upload latency | `<= 5.0 s` (p95) | Measured from keyframe arrival to cloud upload completion |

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
- **Concurrent decoders:** `1` persistent decoder worker per gateway on constrained ARM64 CPU (round-robin across enabled cameras), preventing per-frame process spawning.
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

### 7.3 Upload Grant Binding & Rules
Every upload grant is strictly bound to:
`(grant_id, gateway_id, cert_fingerprint_sha256, session_id, auth_epoch, child_id, binding_revision, event_id, max_bytes, expires_at, single_use=true)`.
- **`tenant_id` and `site_id` are NEVER trusted from the gateway** — always derived from the authoritative current binding row in PostgreSQL.
- **Atomic single-use consumption:** `UPDATE gateway_snapshot_upload_grants SET consumed_at = now() WHERE grant_hash = $1 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > now() RETURNING ...`.
- **Concurrent replay:** Only one concurrent upload succeeds; all others fail with `401/409` (`GRANT_USED`).
- **Duplicate events & ambiguous responses:** Duplicate `event_id` returns the existing event status idempotently without minting a second grant or overwriting an uploaded snapshot.
- **Final acceptance recheck:** Before committing the snapshot object & queueing inference, re-verify: credential active, `binding_revision` unchanged, `analytics_enabled == true`, `tenant_id` unchanged, not expired, and `sha256`/`image/jpeg`/`<= max_bytes`.
- **Revocation / reassignment:**
  - *Policy disable:* cancels queued uploads, rejects in-flight uploads (`POLICY_DISABLED`).
  - *Child revoke / tenant reassignment:* revokes child grants, cancels queued/in-flight inference, increments `binding_revision`.
  - *Gateway / credential revoke:* revokes all gateway grants matching scope/fingerprint, tears down WSS, cancels queued uploads & inference.
  - *Gateway reconnect:* old `session_id` grants fail fencing check (`STALE_SESSION`).

### 7.4 Backward Compatibility & Capability Negotiation
- Add optional capability flags in `hello` / gateway handshake: `"capabilities": ["analytics_v1"]`.
- Existing WP1-C v0.4 gateways (without `analytics_v1`) and native `/device/v1/*` sessions receive **no** new message types or fields and behave identically.
- Closed negative error codes: `ANALYTICS_DISABLED`, `STALE_SESSION`, `STALE_BINDING`, `QUOTA_EXCEEDED`, `GRANT_EXPIRED`, `GRANT_USED`, `GRANT_REVOKED`, `PAYLOAD_INVALID`, `TENANT_MISMATCH`, `MASK_POLICY_INVALID`.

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

- **Policy versioning:** Each mask policy carries `mask_policy_version` and normalized `[0.0, 1.0]` rectangles mapped accurately across rotation/aspect ratio.
- **Fail-closed:** If a mandatory privacy mask policy is missing, corrupt, stale, or fails to apply, **drop the frame** and report `degraded: mask_policy_invalid`. Never upload an unmasked frame.

### 8.2 Retention, Read-Time Expiry & Consistency
- **Server-authoritative `expires_at`:** Computed exclusively by Platform clock across `gateway_motion_events`, `gateway_snapshot_objects`, and `gateway_event_detections`.
- **Read-time expiry enforcement:** Every API read enforces `WHERE expires_at > now() AND deleted_at IS NULL`, independent of periodic deletion lag.
- **DB / object-store consistency:**
  - Write object to staging key -> commit DB row atomically -> promote/mark `state = stored` -> on DB failure delete staging object immediately.
  - Periodic sweeper removes: (a) expired rows + objects, (b) orphaned staging objects older than `10 min`, (c) interrupted uploads.
  - Crash recovery reconciles `UPLOAD_IN_PROGRESS` and orphaned `INFERENCE_QUEUED` records on startup.
- **In-flight inference:** Worker checks revocation & `expires_at > now()` **before starting** and **before writing detections**; discards results if revoked or expired mid-job.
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

- **Retry & outage policy:** Max `2` retries with jittered exponential backoff; drop oldest pending snapshots older than `60 s`. Zero unbounded disk/RAM buffering during prolonged outages.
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

## 10. Verification & Acceptance Matrix (R08)

Absolute "zero performance impact" claims are replaced with **measurable regression thresholds**
(to be confirmed by the owner in Phase 0).

| Gate | Requirement / Scenario | Proposed Verification | Target / Threshold (Provisional) |
|---|---|---|---|
| **Functional** | Analytics active with 0 viewers | Unit + integration test (`SourceManager`) | Events fire with `live_consumers == 0` |
| **Functional** | Simultaneous analytics + 2 live streams | Cross-repo synthetic E2E | All 3 consumers healthy; no deadlock |
| **Functional** | Live start/stop while analytics stays on | `SourceManager` lifecycle test | Analytics stays `ACTIVE`, RTSP not closed |
| **Functional** | Missing/irregular IDR frames | Synthetic GOP=`1s,2s,5s` clips | Reports `degraded: idr_interval_exceeded` at `> 4 s` |
| **Performance** | Live-view regression with analytics on | Benchmark vs. baseline (`v0.1.0-engineering.1`) | Startup latency delta `<= 250 ms`, drop rate `< 1%` increase, CPU delta measured |
| **Performance** | CPU & RAM saturation | Stress test (burst + slow upload) | Live WHIP continues within threshold; analytics sheds oldest cleanly |
| **Robustness** | Malformed/oversized H.264 & JPEG | Fuzz/negative unit tests | Rejected cleanly; zero panic, zero OOM |
| **Robustness** | Decoder crash & recovery | Kill decoder subprocess mid-stream | Live WHIP unaffected; decoder restarts with backoff |
| **Security** | Concurrent single-use grant replay | Race test (`N=10` concurrent POSTs) | Exactly `1` succeeds; `9` fail (`GRANT_USED`) |
| **Security** | Cross-tenant access denial | Negative API tests | `404` on foreign event/snapshot/policy |
| **Security** | Stale session & binding revision | Negative grant/upload tests | Rejected (`STALE_SESSION` / `STALE_BINDING`) |
| **Security** | Revocation during upload & inference | Mid-flight revoke test | Upload denied; inference result discarded |
| **Privacy** | Privacy-mask sentinel test | High-contrast sentinel inside masked box | Zero unmasked sentinel pixels in uploaded JPEG |
| **Privacy** | Retention expiry & orphan cleanup | Clock-advance + failure-injection test | Read returns `404` immediately at `expires_at`; sweeper removes orphan |
| **Resilience** | Inference timeout/overload/crash | Fault-injection test | Bounded queue sheds safely; reconciles on restart |
| **Regression** | Native `/device/v1/*` & WP1-C v0.4 | Existing full test suites (`-race`) | 100% pass; no breaking wire changes |
| **Real-AI Gate (Phase 4)** | Real model accuracy on labeled dataset | Separate qualification suite | Measure latency, precision, recall, false-positive rate (thresholds set by owner) |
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

## 12. Owner Decision Register (Unresolved — Recommendations Only)

| ID | Decision | Options | Recommended Direction (Pending Owner Approval) |
|---|---|---|---|
| **D01** | Edge hardware class | (A) Constrained ARM64 CPU; (B) NPU-equipped gateway (Hailo/Jetson) | **(A)** Constrained ARM64 CPU baseline; optional NPU expansion later |
| **D02** | Snapshot upload transport | (A) Direct mTLS HTTPS to Platform; (B) Presigned object-storage URLs | **(A)** Direct mTLS HTTPS for Phases 2–3 |
| **D03** | Default retention & limits | TTL `24h` vs `7d`; cooldown `5s` vs `10s`; rate caps | Start evaluating **`24h` TTL** & **`10s` cooldown**; finalize via Phase 0 benchmark |
| **D04** | Edge H.264 decoder | (A) Persistent LGPL FFmpeg subprocess; (B) CGO `libavcodec`; (C) Pure-Go | Benchmark **(A)** in Phase 0 before selection |
| **D05** | Cloud AI backend | (A) Self-hosted ISP-hosted ONNX/YOLO; (B) Managed cloud API | **(A)** Self-hosted, vendor-independent inference service |
| **D06** | Live-view regression thresholds | Define exact startup latency, drop-rate, CPU/RAM deltas | Owner sign-off during Phase 0 before Phase 1 exit |
| **D07** | Real-AI accuracy thresholds | Precision, recall, false-positive rate per class | Owner sign-off prior to Phase 4 qualification |

---

## 13. Revised Phased Implementation Roadmap

- **Phase 0 — Architecture Remediation, Feasibility & Owner Decisions:** Resolve D01–D07, run persistent FFmpeg LGPL ARM64/host decoder benchmark (RSS, CPU, decode time, licensing), lock provisional budgets.
- **Phase 1 — Independent Edge Analytics Lifecycle (`NexSutra_Legacy_Gateway`):** Implement `SourceManager` (ref-counted fan-out), `internal/analytics/` motion gate, privacy redaction, bounded RAM `SnapshotQueue`, and synthetic tests.
- **Phase 2 — Versioned Cloud Event Contract & Ingest (`NexSutra_Camera_Platform`):** WP1-C v0.5 capability negotiation (`analytics_v1`), `migrations/006_gateway_events.sql` (including `gateway_analytics_audit_events`), atomic single-use upload grants, direct mTLS HTTPS ingest, quotas, `EventSnapshotStore`, and read-time expiry + sweeper.
- **Phase 3 — Synthetic Cross-Repo Integration & Dev Viewer:** Async `InferenceWorker` (synthetic dev adapter), full-stack synthetic E2E covering R01–R09 scenarios, optional `gateway-viewer` recent-events panel.
- **Phase 4 — Real AI & Physical ARM64 Validation:** Labeled dataset evaluation (precision/recall/FP/latency), physical RTSP cameras, target ARM64 gateway RSS/CPU/thermal testing, IR/night false-positive tuning.
- **Phase 5 — Future Security Features (Planning Only):** Intrusion detection, loitering, notifications, and active theft deterrence. *Outside immediate implementation scope.*

---

## 14. Finding-by-Finding Remediation Matrix (`R01`–`R10`)

*Dispositions are **proposed** by the author; closure is reserved for independent re-review.*

| Finding | Original Issue | Proposed Resolution | Revised Section | Supporting Evidence | Remaining Assumptions / Decisions | Proposed Disposition |
|---|---|---|---|---|---|---|
| **R01** | Analytics tied to `MediaBridge` live `RTSPFrameSource` | Defined ref-counted `SourceManager` with independent live & analytics consumers, fan-out isolation, separate capacity | §2, §3 | `internal/media/bridge.go:73-92, 304-325, 421-460, 476-528` | Implementation deferred to Phase 1 | `ADDRESSED` |
| **R02** | IDR-only 1 fps assumption & missed motion | Added IDR interval envelope, `degraded` states, SPS/PPS+IDR requirement, alternative substream/ONVIF inputs, non-intrusion boundary | §4 | Camera GOP variability; existing `ValidateAccessUnit` | Threshold tuning in Phase 4 lab | `ADDRESSED` |
| **R03** | Unsubstantiated 2–4 MiB decoder budget & pure-Go risk | Separated provisional budgets (`~24–40 MiB`), persistent FFmpeg comparison, crash isolation, ARM64/Buildroot/LGPL check, Phase 0 benchmark | §5 | Existing `FrameQueue` (`2/4 MiB`), `maxAccessUnitBytes` (`1 MiB`) | Actual RSS/CPU numbers require Phase 0 benchmark (D04) | `ADDRESSED` |
| **R04** | Motion thumbnail conflated with cloud inference image | Separated `160x90` motion grid from `640x360`/`1280x720` evaluation targets, JPEG/EXIF/bbox contract, Phase 4 suitability | §6 | Normalized `[0,1]` bbox + `reference_width/height` | Final resolution targets need D07 / Phase 4 | `ADDRESSED` |
| **R05** | Incomplete upload grant state machine & fencing | Added full state machine, atomic single-use consume, binding tuple, final recheck, revocation/reconnect rules, `analytics_v1` negotiation, error codes | §7.2–7.4 | Existing WP1-C v0.4 fencing patterns | Wire JSON schema authoring in Phase 2 | `ADDRESSED` |
| **R06** | Privacy masking conflated with motion exclusion & retention gaps | Separated exclusion vs. redaction masks, fail-closed masking, read-time expiry, staging/orphan reconciliation, in-flight cancellation, AI no-train rule | §8 | `gateway_snapshot_objects` + sweeper design | Legal/provider DPA review before prod | `ADDRESSED` |
| **R07** | Per-camera cooldown insufficient for storms | Added multi-level quotas, hysteresis, bandwidth cap, tenant fairness, drop priority, max age `60 s`, metrics, 100/1k/10k capacity table | §9 | Illustrative math @ `128 KiB` avg JPEG | Final limits require benchmark (D03) | `ADDRESSED` |
| **R08** | Weak "zero impact" & synthetic-only acceptance criteria | Replaced with measurable thresholds, 16-row verification matrix, separate Real-AI & Hardware qualification gates | §10 | Synthetic vs. lab/prod separation | Owner approval on D06/D07 thresholds | `ADDRESSED` |
| **R09** | `005_gateway_v1.sql` fixed `event_type` `CHECK` | Added dedicated `gateway_analytics_audit_events` table in `006_gateway_events.sql` preserving `005` untouched | §7.5 | `migrations/005_gateway_v1.sql:84-94` | Exact SQL migration in Phase 2 | `ADDRESSED` |
| **R10** | Presigned URL query-string / replay conflict | Added transport comparison; recommended direct mTLS HTTPS (D02) and strict requirements if signed URLs ever revisited | §7.1 | Existing zero-query-secret rule | Owner confirmation of D02 | `ADDRESSED` |
