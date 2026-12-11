# Commercial Readiness and Unit Economics

## Commercial offer boundary

The initial offer may be a live-view camera service. Cloud recording, advanced event analytics, premium support, and higher concurrency are separate features and require separate entitlement, cost and retention decisions. No price, margin, SLA, maximum viewer count or availability commitment is approved by this specification.

## Parameterized cost worksheet

For each low/base/high scenario, record input source, date, confidence, unit, region and measured versus quoted status. Do not fill values by assumption.

| Cost family | Suggested model inputs/formula | Evidence source |
|---|---|---|
| Camera supply | BOM + ODM license/royalty + packaging/import/tax + warranty/returns + MOQ financing | Signed ODM quote, BOM and market/legal review |
| Manufacturing onboarding | Per-device credential injection, identity registration, QR/claim material, QA and rejected unit cost | ODM/manufacturing process quote and audit |
| Control plane | Device count × heartbeat/control/API resources × compute/database/HA allocation | Measured deployment utilization and provider quote |
| Camera uplink | Active camera-hours × video+audio bitrate × protocol overhead; camera-side viewer mode affects uplink duplication | Selected hardware/WAN measurement |
| Media egress | Viewer-hours × negotiated bitrate × protocol overhead × egress unit price | MediaMTX/provider counters and region quote |
| TURN | Viewer-hours × relay fraction × relayed bitrate/bytes × TURN/egress unit price | Candidate-pair telemetry and provider quote |
| Storage (optional) | Recording duration × encoded bitrate ÷ 8 × retention/replication factor × GB-month + retrieval | Explicit recording profile, retention and storage quote |
| Events/notifications | Events per device × notification retry/provider charge + retention | Event fixture, provider contract and retention rule |
| OTA | Rollout size × firmware artifact bytes × retry/region distribution + engineering validation | ODM artifact size and measured rollout |
| Support/operations | Expected incidents × handling time + on-call/tooling/vendor escalation + training | Pilot ticket/time study and support plan |
| ISP integration | One-time adapter effort + ongoing schema/API maintenance + reconciliation/settlement | ISP interface docs and implementation quote |
| Compliance/product | Counsel, certification, privacy, security assessment and market launch costs | Local professional/vendor quotes |

`Gross contribution` may be modeled only after pricing and cost inputs are approved. Model occupancy distribution (idle/active, viewer count, relay share, recording enabled) rather than assuming every camera has the same use. Identify confidence intervals and sensitivities; do not hide support, taxes, codec patent, ODM, app-store, or bandwidth obligations.

## Commercial blockers

- Signed firmware modification, endpoint configuration, key provisioning, OTA signing and vulnerability support rights.
- Selected deployment region and data residency/privacy review.
- Costed TURN/media egress and provider/service support model.
- Per-tenant quota and usage reconciliation semantics.
- Operational support hours, RACI, incident communication, hardware replacement and supplier escalation.
- Contracted service boundaries, camera warranty, firmware EOL, vendor continuity and security patch cadence.
- Customer consent/notice and retention policy; legal review for Nepal and each new market.
- Mobile application scope and support lifecycle if advertised as a mobile product.

## Sellability checklist

Before Gate 4, the product owner SHALL approve: supported hardware/firmware matrix; deployment and upgrade guide; release/SBOM/licensing package; tenant isolation evidence; measured capacity and abuse limits; data processing/retention notices; lawful support access; incident and vulnerability response; supplier continuity plan; price and unit-economics worksheet; SLA exclusions; and escalation/support commitments. No commercial claim follows solely from passing CI or a local four-client lab.

