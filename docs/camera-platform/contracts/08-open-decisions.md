# Open Decision Register

No decision below is silently closed by this contract proposal. Owners are roles and must be assigned by the product sponsor.

| ID | Decision | Options / current evidence | Recommendation for approval | Owner / trigger | Blocking |
|---|---|---|---|---|---|
| OD-01 | First pilot media topology: MediaMTX-first or direct P2P preference with fallback | ADR provisionally adopts hybrid-capable design and says direct P2P may be preferred in suitable cases; roadmap schedules MediaMTX-first WAN proof before P2P feasibility. | Approve a staged MediaMTX-first pilot proof, preserve P2P as separately gated optimization; amend ADR only through its owner. | Product + Architecture; before WAN implementation | Yes |
| OD-02 | Trusted subscriber identity source | Native NexSutra identity; TechMind federation; optional others. No camera production identity currently. | Native camera identity is authoritative; federation is an adapter, not an account-ID trust shortcut. | Product + Security; Phase 0 | Yes |
| OD-03 | Camera claiming and ownership transfer policy | QR/claim secret, purchase/account mapping, support override and factory reset are not defined. | One-time device-bound claim plus audited break-glass transfer process. | Product + ISP; before onboarding build | Yes |
| OD-04 | ODM model, SoC, firmware and update rights | None selected/evidenced. | No production commitment until signed SDK/endpoint/signing/update/security/redistribution terms and hardware proof. | Procurement + Device; before Gate 2 | Yes |
| OD-05 | Device control protocol and firmware transport | WSS JSON prototype; MQTT/HTTPS polling candidates; ODM APIs unknown. | Keep device-control protocol abstract; reuse current message model only after threat/firmware fit review. | Architecture + ODM; Phase 0 | Yes |
| OD-06 | Subscriber media grant enforcement mechanism | MediaMTX auth callback, signed grant/token, trusted internal proxy/session layer, or alternative. Current lab media path anonymous. | Choose path-scoped short-lived grant validated at media reader establishment, with active reader termination; test bypass before public exposure. | Security + Media; before CAM-09 implementation | Yes |
| OD-07 | Active media revocation timing | ADR proposes 5s target (not validated). | Retain as provisional test target; measure and approve tolerance including already-in-flight packets. | Security + Product; Gate 2 | Yes |
| OD-08 | P2P vs MediaMTX viewer policy | ADR hybrid decision vs staged roadmap. | Record policy only after public WAN and camera resource measurements. No orchestration before phase approval. | Architecture; after WAN proof | Yes |
| OD-09 | TURN provider/deployment, UDP/TCP/TLS listeners and credential service | No deployed production TURN or quote. | Compare managed and self-hosted coturn/provider options; short-lived credentials and relay metering required. | Network + Finance; before Gate 2 | Yes |
| OD-10 | Talkback and maximum simultaneous talkers | ADR requires two-way audio; AUD-02B calls for later authorization/arbitration phase. | Treat talkback as mandatory Gate 2/3 unless product sponsor explicitly revises the ADR; choose exclusive talker policy. | Product + Security + ODM | Yes |
| OD-11 | Recording and historical playback commercial status | ADR says not implicit; no implementation. | Exclude from initial live-only plan unless separately priced/consented and CAM-13 approved. | Product + Legal | Non-blocking for live pilot |
| OD-12 | Persistent database and session state technology | PostgreSQL exists for ISP metrics; no camera database decision. | Reuse existing deployment DB only after ownership/transaction and HA needs assessed; avoid new infrastructure until needed. | Architecture + Platform | Phase 1 |
| OD-13 | Single-region cloud/provider and data residency | Unselected. | Pilot region chosen only after latency, egress, privacy and support review. | Product + Operations + Legal | Yes |
| OD-14 | Tenant boundary representation and deployment model | Separate deployments per ISP vs shared multi-tenant runtime. | Pilot may use single-tenant isolated deployment; require tenant-safe model before any shared deployment. | Architecture + Product | Gate 2/4 |
| OD-15 | Supported mobile application route | Browser portal only; native apps absent. | Decide whether pilot may use responsive browser-only; do not represent as full commercial mobile offering. | Product + TechMind | Gate 3/4 |
| OD-16 | ONVIF role / profile claims | Current implementation read-only; formal conformance requires product/firmware scope and process. | Describe tested interfaces precisely; do not use conformance/mark claims without qualification review. | Product + Legal + Device | Before marketing |
| OD-17 | Numeric targets / SLOs | ADR provisional: two viewers/camera, ~720p/~1.5 Mbps, ~3 Mbps uplink, 5s startup; no SLO approval. | Baseline on selected hardware/network then product-owner approve targets per percentile/window. | Product + SRE | Gate 2/3 |
| OD-18 | Nepal-specific privacy, consumer, radio/import and cross-border obligations | No legal analysis in repository. | Commission local qualified counsel; this specification is not legal advice or compliance claim. | Legal + TechMind | Before customer data collection |
| OD-19 | Product pricing and support model | Costs, bandwidth and 24/7 support not measured. | Complete scenario-based model and responsibilities before pricing/SLA. | Product + Finance + Ops | Gate 4 |
| OD-20 | Resolve existing portal camera-wide stop semantics | UI calls stop_stream on viewer stop paths; this can stop shared publishing. | Migrate only in approved implementation phase to per-viewer session teardown; preserve command semantics for true publisher lifecycle. | Camera product owner | Before multi-viewer release |
| OD-21 | Sensitive-operation acknowledgment and durable audit semantics | Existing proposal identifies audit destination but not whether response waits for durable audit or a durable outbox guarantee. | Approve one reliability contract: audit-before-ack, or transactional outbox with persistence/dispatch/retry/visibility guarantees; define fail-closed behavior and test oracle. | Product Security + Operations | Before CAM-01/09/12/16 mutation implementation |
| OD-22 | ODM talkback receive endpoint and proof of speaker delivery | AUD-02A/02B prove synthetic WHIP→MediaMTX→simulated sink only; no physical device protocol or acknowledgment is evidenced. | Require supported audio codec/receive path and fixture/physical sink oracle from selected ODM; do not equate WHIP 201 with audible output. | Procurement + Device Engineering + ODM | Before physical talkback acceptance; blocking if audio stays P0 |
| OD-23 | Camera-to-tenant binding before shipment and its transfer lifecycle | Current `cameraconnectivity.Provision` has device/camera credentials but no tenant authority; caller-supplied tenant/camera IDs cannot fill that boundary. | Assign tenant in an authoritative provisioning/registry record and define authenticated transfer/unclaim handling; bind IF-015A and claim flow to that record. | Product + Security + ODM/fulfilment | Before physical device enrollment |
| OD-24 | Finite talkback lease maximum and browser status-poll/revocation bound | A client-requested talk duration could retain the per-camera lease indefinitely, and a reachable browser needs a defined maximum delay before it receives terminal revocation state and stops its local microphone track. IF-028 omits client duration; IF-033 proposes owner-scoped status polling. | Approve a finite server policy and measurable polling/revocation bounds; reject lease creation when no finite policy is configured. Local track stop is asserted only after terminal status is received or the browser detects its own transport/page failure. | Product + Security + Operations | Before AUD-03/talkback implementation handoff and pilot audio acceptance |

## CAM-OWN-05A approved dispositions (2026-10-20)

The owner approved tenant-bound claim-secret provisioning for the single-instance
implementation. The authorized device administrator allocates the intended
tenant when issuing a claim secret; the subscriber claim API accepts only the
secret and derives tenant/subscriber from the verified BFF session. PostgreSQL
persists the assignment and consumes the proof atomically with the claim and
audit event. A cross-tenant attempt does not consume the proof.

This resolves the CAM-OWN-05A implementation choices within the milestone scope:

- **OD-03:** one-time high-entropy proof, owner release, and fresh-proof re-claim
  are implemented. Purchase/account matching, physical reset semantics, and an
  authorized transfer/support workflow remain open.
- **OD-12:** PostgreSQL is selected for ownership/claim/audit persistence. Durable
  media grants, talk leases, and a general audit outbox remain open.
- **OD-23:** trusted operator allocation supplies the intended tenant for this
  implementation. Automated ISP inventory/order and factory fulfillment binding
  remain external dependencies.

See the [CAM-OWN-05A design and implementation record](../design-proposals/CAM-OWN-05A.md)
and [engineering status](../ENGINEERING-STATUS.md). These scoped dispositions do
not close the remaining product/physical-device decisions in the table.

