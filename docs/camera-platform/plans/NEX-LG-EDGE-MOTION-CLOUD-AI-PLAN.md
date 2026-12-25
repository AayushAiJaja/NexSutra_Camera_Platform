# Plan: Edge Motion Gating & Cloud AI Frame Inference (`NEX-LG-EDGE-MOTION-CLOUD-AI-001`)

> **Status:** Draft Proposal (Pending Independent Review & Owner Decisions)
> **Baselines:**
> - `NexSutra_Camera_Platform`: `v0.1.0-engineering.2` (`a62e946`)
> - `NexSutra_Legacy_Gateway`: `v0.1.0-engineering.1` (`2f83061`)
>
> **Scope Note:** Synthetic-first design proposal. Does not claim production,
> physical-device, ARM64 hardware, or pilot qualification.

---

## 1. Objective

Add **two-stage motion/object detection** to the NexSutra Legacy Camera Solution:
1. **Stage 1 (Edge Gateway):** Lightweight, opt-in **IDR keyframe motion gating** that extracts sparse meaningful frames in memory only (no continuous recording, no heavy CNN/YOLO on constrained ARM64 CPUs, zero impact on live H.264 passthrough).
2. **Stage 2 (Cloud Platform):** Authenticated, TTL-bounded snapshot ingest with a **pluggable, vendor-independent async AI inference worker** emitting structured detections (`person`, `vehicle`, `package`, `motion`) with bounding boxes and confidence scores.

---

## 2. Target Architecture

```text
RTSP Camera ─► Legacy Gateway (NexSutra_Legacy_Gateway)
                 ├─► Live Path (UNCHANGED): H.264 passthrough ─► WHIP ─► MediaMTX ─► Browser
                 └─► Analytics Tap (opt-in, IDR keyframes only, RAM only):
                       decode 160x90 luma ─► zone mask + motion score + cooldown
                       ─► encode JPEG (<= 256 KiB, bounded in-memory queue, NO disk writes)
                       ─► emit metadata over mTLS WSS (child_motion_event)
                       ─► upload JPEG using short-lived, single-use upload grant
                                               │
                                               ▼
                                      Camera Platform (NexSutra_Camera_Platform)
                                        ├─► 006_gateway_events.sql (tenant_id, expires_at TTL)
                                        ├─► EventSnapshotStore (encrypted object store + TTL)
                                        └─► Async InferenceWorker (pluggable AI adapter)
                                              └─► detections {label, confidence, bbox}
```

---

## 3. Non-Negotiable Security, Privacy & Coupling Guardrails

| Guardrail | Requirement |
|---|---|
| **Live stream untouched** | Tap Annex-B IDR keyframes directly from `RTSPFrameSource` (single RTSP pull per camera; zero transcoding added to live WHIP path). |
| **Opt-in & privacy-first** | `analytics_enabled: false` per child by default. Support optional privacy mask zones so masked regions never trigger motion or leave the gateway. |
| **No local/continuous recording** | Extracted JPEG snapshots live strictly in a bounded in-memory queue until uploaded or dropped. Never write footage to local gateway disk. |
| **Distinct per-event upload grants** | Never use static cloud credentials. Upload each event snapshot via a short-lived, single-use, `(gateway_id, child_id, event_id, expiry)`-bound upload grant (mirroring publish/read grant isolation). |
| **Zero raw images over WSS** | Control channel carries metadata only (`event_id`, `child_id`, `binding_revision`, `occurred_at`, `motion_score`, `reason_code`). |
| **Strict rate & memory bounds** | Enforce per-camera cooldown (proposed: 1 frame / 5–10 s), `max_frames_per_min`, `max_bytes_per_frame <= 256 KiB`, and a bounded aggregate analytics memory budget separate from `FrameQueue` (`2 MiB` / `4 MiB`). |
| **Mandatory cloud retention TTL** | Every event row and snapshot object requires `expires_at` and automated cleanup; no indefinite storage. |
| **Tenant isolation & coupling** | Enforce `tenant_id`, `site_id`, and `child_id` scoping on all queries, grants, and uploads. Keep camera analytics independent of ACS/CPE/ISP services and `legacy_subscriber_portal/`. |
| **Zero credential leaks** | Preserve all RTSP/HTTP URL sanitization rules; never log tokens, raw query strings, or snapshot bytes. |
| **Synthetic fixtures only** | Phase 1–3 tests use generated synthetic `ffmpeg` clips only; never commit real camera footage or subscriber data. |

---

## 4. Proposed Component Changes

### 4.1 Edge (`NexSutra_Legacy_Gateway`)
- **New optional package `internal/analytics/`** (disabled by default):
  - `MotionGate`: consumes Annex-B IDR keyframes tapped from `RTSPFrameSource`, decodes luma thumbnails (`160x90`), applies optional privacy mask rectangles, computes motion score against a rolling background estimate, and enforces cooldown + `max_frames_per_min`.
  - `SnapshotQueue`: bounded RAM-only FIFO queue (drops oldest or rejects on overflow; zeroes buffers on close/revoke).
  - `Uploader`: uploads JPEG snapshots using the single-use upload grant over verified TLS (`>= 1.2`, no redirects, no query-string secrets, strict `Content-Type: image/jpeg`, `<= 256 KiB`).
- **Backpressure invariant:** Slow/failing analytics decoding or uploading **must never block** `RTSPFrameSource.ReadFrame()` or `MediaBridge.pumpStream()`.
- **Revocation behavior:** `revoke_child` / `revoke_gateway` immediately clears pending snapshots in RAM and stops analytics for the revoked scope.

### 4.2 Cloud Contract & Platform (`NexSutra_Camera_Platform`)
- **WP1-C v0.5 additive extensions** (backward-compatible with v0.4 and native `/device/v1/*`):
  - Per-child policy field: `analytics_enabled` (default `false`), optional `motion_cooldown_s`, `privacy_masks`.
  - Gateway → Platform WSS event: `child_motion_event` (metadata only, rate-limited).
  - Single-use snapshot upload grant (bound to `gateway_id`, `child_id`, `event_id`, `binding_revision`, `expires_at`, `max_bytes`).
- **Migration `migrations/006_gateway_events.sql`:**
  - `gateway_motion_events` (`event_id`, `tenant_id`, `site_id`, `gateway_id`, `child_id`, `binding_revision`, `occurred_at`, `motion_score`, `inference_status`, `expires_at`).
  - `gateway_event_detections` (`detection_id`, `event_id`, `label`, `confidence`, `bbox_json`, `model_ref`, `created_at`, `expires_at`).
  - `gateway_snapshot_objects` (`event_id`, `object_key`, `content_type`, `byte_size`, `sha256_hex`, `expires_at`, `deleted_at`).
  - Append-only audit events reusing `gateway_audit_events` for grant issuance, policy toggle, and retention deletion.
- **Pluggable interfaces (vendor-independent):**
  - `EventSnapshotStore`: `Put`, `Get`, `DeleteExpired` (in-memory/temp-dir adapter for synthetic dev tests; encrypted S3-compatible adapter for deployments).
  - `InferenceWorker`: `Classify(ctx, snapshotBytes) ([]Detection, error)` (deterministic synthetic dev worker first; swap in ONNX/YOLO/SageMaker/Bedrock adapter behind the same interface).
- **Retention sweeper:** Periodic background cleanup deleting expired snapshots and metadata rows.
- **Dev UI (`cmd/gateway-viewer/`):** Optional recent-events panel showing timestamp, camera, motion score, thumbnail (served via authenticated same-origin proxy with `Cache-Control: no-store`), and AI detection labels.

---

## 5. Phased Implementation Plan

| Phase | Repository | Deliverable | Exit Criteria (Synthetic) |
|---|---|---|---|
| **Phase 1** | `NexSutra_Legacy_Gateway` | `internal/analytics/` motion gate + IDR tap + RAM queue + unit/benchmark tests | Detects synthetic motion vs. static scene; respects cooldown & `<= 256 KiB` cap; zero disk writes; zero regression on live WHIP `-race` tests. |
| **Phase 2** | `NexSutra_Camera_Platform` | WP1-C v0.5 contract + `006_gateway_events.sql` + upload grant & ingest route + `EventSnapshotStore` + retention sweeper | Single-use grant replay denied; cross-tenant read/upload denied (`404`); expired snapshots deleted; `postgres:16-alpine` integration test passes (`-race`). |
| **Phase 3** | Both | Async `InferenceWorker` (synthetic dev adapter) + cross-repo E2E + optional `gateway-viewer` events panel | End-to-end synthetic moving clip → edge motion event → grant upload → cloud detection stored → visible in `gateway-viewer`. |
| **Phase 4** | Lab Hardware | Isolated physical camera + target ARM64 gateway validation | Measured CPU/RAM envelope, IR/night false-positive tuning, zero live-stream impact. *(Not part of Phase 1–3 synthetic PRs.)* |

---

## 6. Open Decisions for Owner & Independent Reviewers

1. **Edge hardware class:** Constrained ARM64 CPU (motion-only on edge, recommended) vs. NPU-equipped gateway (e.g., Hailo/Jetson for edge object detection)?
2. **Snapshot upload transport:** Direct mTLS upload to `camera-platform` (simpler for Phase 2) vs. presigned S3-compatible object-storage URLs?
3. **Default limits & retention:** Default `expires_at` TTL (`24h` vs. `7d`), cooldown (`5s` vs. `10s`), and `max_frames_per_min` per camera?
4. **H.264 IDR decoder choice on edge:** Pure-Go constrained decoder vs. bounded external decoder subprocess (cleared env, no shell, strict memory/CPU limit)? *(Must preserve zero-transcoding on the live WHIP path and avoid introducing heavy CGO dependencies if cross-compiling for ARM64.)*
5. **Cloud AI backend target (Phase 3+):** Self-hosted ONNX/YOLO container vs. managed cloud API (e.g., AWS Bedrock / SageMaker)?

---

## 7. Risks & Mitigations

- **Edge OOM / CPU starvation:** Separate bounded memory budget, decode IDR keyframes only (`<= 1 fps`), non-blocking drop-on-full tap from `RTSPFrameSource`.
- **False-positive storm (rain, headlights, IR noise):** Per-child cooldown, `max_frames_per_min`, privacy/motion zone masks, rolling background adaptation.
- **Privacy over-collection:** Default-off `analytics_enabled`, RAM-only edge buffer, encrypted cloud store with mandatory `expires_at` deletion.
- **Upload replay / cross-tenant leak:** Single-use `(gateway_id, child_id, event_id, expiry)` upload grants + `tenant_id` enforcement on every read/write/delete path.
