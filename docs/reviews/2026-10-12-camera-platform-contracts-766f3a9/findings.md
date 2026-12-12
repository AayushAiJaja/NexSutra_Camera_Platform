# Findings

No new code or test behavior was changed in the review target; therefore there are no actionable implementation findings introduced by this documentation task.

## Risks and deferred requirements (not confirmed defects)

1. **Deferred production requirement — media authorization:** `mediamtx.camera-only.yml` has lab `user:any` access and media grants expire only in the Go in-memory registry. Public exposure requires media-plane enforcement and active reader revocation. Evidence: `internal/media/service.go`, `mediamtx.camera-only.yml`, camera ADR D1/D5. Attribution: independent media/security and architecture reviews.
2. **Deferred production requirement — subscriber identity:** current `demo_subscriber_id`/path values are caller supplied and not authenticated identity. Evidence: `internal/cameraapi/http.go`, `internal/media/service.go`. Attribution: independent media/security and control/client reviews.
3. **Operational risk — camera-wide stop:** existing subscriber portal viewer teardown can call `stop_stream`, whose implementation stops the publisher; this can interrupt other viewers. Evidence: portal `cameras.js`, VirtualCamera control path. The SIM-01 iframe teardown has separate behavior. Attribution: independent control/client review.
4. **External blocker — ODM/OTA:** no selected physical ODM, firmware modification rights, secure-element evidence, or signed OTA implementation was found. Attribution: independent device/ODM/ISP review.
5. **Unverified assumption — WAN/TURN and scale:** local Compose, VirtualCamera and four-client test definitions do not prove public WAN/CGNAT, TURN behavior/cost, or commercial concurrency. Attribution: independent QA/reliability and architecture reviews.
6. **Decision ambiguity:** provisional ADR hybrid strategy and roadmap sequencing differ on MediaMTX-first versus direct-P2P preference. Preserve both sources and resolve through an approved decision before implementation. Attribution: architecture review.
7. **Test gap:** CI includes Go/race/vet, Compose and talkback integration, but not SIM-01 live browser E2E, production media authorization, WAN, ODM, OTA or load/soak. Attribution: independent QA review.

These items are captured in the contract set's risk/open-decision registers. They are not findings that new code in this documentation change introduced a defect.
