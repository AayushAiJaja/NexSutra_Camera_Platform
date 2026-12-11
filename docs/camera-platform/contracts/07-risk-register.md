# Risk Register

Probability and impact are qualitative planning estimates, not measured probabilities. Owner names are roles. “Blocking” means a blocker for the stated readiness gate, not necessarily for lab work.

| ID | Risk / evidence | Probability / impact | Mitigation / owner | Trigger or decision milestone | Blocking |
|---|---|---|---|---|---|
| R-01 | ODM firmware/SDK access, endpoint control and cloud independence are unknown. | High / Critical | Obtain written capability/rights packet and physical sample; Product + ODM | Before ODM selection | Gate 2 |
| R-02 | Proprietary P2P/cloud may remain required despite protocol claims. | High / High | Block vendor cloud endpoints and validate each feature on hardware; Device + Security | ODM selection | Gate 2 |
| R-03 | Device identity provisioning/rotation/revocation is static/in-memory in lab. | High / Critical | Device-bound cert/credential lifecycle and secure manufacturing; Security + ODM | Before field shipment | Gate 2 |
| R-04 | Hardware secure storage and anti-rollback unavailable/unknown. | Medium / Critical | ODM evidence, physical inspection/test and contractual requirement; Security + ODM | Before production firmware freeze | Gate 2/3 |
| R-05 | Firmware OTA rights/signing/recovery absent. | High / Critical | Establish signing authority, staged rollout, fail-safe recovery, vendor warranty terms; Device owner | Before pilot camera fleet | Gate 2 |
| R-06 | WebRTC interoperability differs across ODM/browser/MediaMTX codecs. | Medium / High | Hardware/browser matrix, codec negotiation and sustained playback tests; Media | Before candidate approval | Gate 2 |
| R-07 | CGNAT, symmetric NAT, UDP restrictions or public TLS path prevents control/media. | High / High | Separate WAN matrix; explicit TCP/TLS/relay fallback policy; Network owner | Before remote pilot | Gate 2 |
| R-08 | TURN relay can materially increase variable cost and egress. | Medium / High | Deploy only after design approval; collect relay minutes/bytes and region pricing; Finance + Platform | Before pilot pricing | Gate 3/4 |
| R-09 | Multi-viewer camera uplink/decoder limits differ from four-viewer lab results. | High / High | Hardware-specific fan-out, bitrate and thermal test; Product + Media | Before viewer entitlement | Gate 2/3 |
| R-10 | Media API authorization can be bypassed by direct path access; current lab uses anonymous `user:any`. | Confirmed lab limitation / Critical | Authenticated path-scoped media grant and active reader termination; Security + Media | Before any public media endpoint | Gate 2 |
| R-11 | Revoking an owner/share may leave active readers connected. | High / Critical | Session registry, media callback/token validation, reader close, reconnect denial and timing test; Security + Media | Before external subscribers | Gate 2 |
| R-12 | Cross-tenant leakage through APIs, media paths, caches or support tools. | Medium / Critical | Trusted tenant context at every lookup/path; automated cross-tenant negative suite; Security | Before multi-ISP | Gate 2/4 |
| R-13 | Credential compromise exposes camera control/media. | Medium / Critical | Unique device credentials, scoped rotation/revocation, rate limits, secure-element review and audit; Security | Before field pilot | Gate 2 |
| R-14 | Browser portal is not sufficient for mobile background, push and audio focus requirements. | High / Medium | Native app decision and OS lifecycle proof; Product + Mobile | Before commercial launch | Gate 4 (pilot scope decision) |
| R-15 | Video/audio privacy, retention, consent or data residency expectations unclear. | Medium / Critical | Data inventory, tenant policy, legal review, deletion evidence; Privacy + Legal | Before subscriber enrollment | Gate 2/3 |
| R-16 | ISP OSS/BSS identity/billing APIs vary and can be unavailable. | High / Medium | Optional adapter contract, idempotent lifecycle and native standalone fallback; ISP integration | Before integrated ISP billing | Gate 4; not core pilot blocker |
| R-17 | Cloud region, egress, managed DB and backup cost unknown. | High / High | Scenario-based measurement with vendor quotes; Finance + Platform | Before capacity/pricing | Gate 3/4 |
| R-18 | Regional hosting/latency and jurisdictional transfers unresolved. | Medium / High | Compare regional options, latency paths and legal/residency requirements; Product + Legal | Before public pilot region selection | Gate 2/3 |
| R-19 | 24/7 operational support and supplier escalation burden uncosted. | High / High | Support hours, on-call ownership, RACI and runbook/tabletop; Operations | Before pilot cohort | Gate 3 |
| R-20 | ODM supplier discontinuity, firmware backdoor, or component end-of-life. | Medium / High | Contract source/notice/patch commitments, alternate supply and vulnerability response; Procurement + Security | ODM contract | Gate 2/4 |
| R-21 | Manufacturing, certification, radio/cybersecurity and import obligations vary by market. | Medium / High | Market-specific product/legal/certification review; Product + Legal | Before commercial shipment | Gate 4 |
| R-22 | No supported cost/pricing assumptions for device, viewer hour, TURN, storage or support. | High / High | CAM-35 model with confidence/sensitivity and measured trial; Product + Finance | Before plan pricing | Gate 4 |
| R-23 | Provisional ADR media strategy conflicts in ordering with roadmap's MediaMTX-first WAN proof and later direct P2P feasibility. | Confirmed decision ambiguity / Medium | Preserve ADR; approve an explicit phase decision and record options; Architecture owner | Before CAM-10/CAM-23 implementation | Phase 0 |
| R-24 | Talkback is first-commercial mandatory per provisional ADR but current evidence is synthetic and lacks real-device authorization/arbitration. | High / High | Keep as pilot gate unless product owner formally changes ADR; Audio + ODM + Security | Before Gate 2 | Gate 2/3 |
| R-25 | Camera portal start/stop commands can affect camera-wide streaming rather than one viewer. | Confirmed existing caller risk / High | Separate publisher lifecycle from reader/session lifecycle; regression tests; UI + Media | Before multi-viewer product | Gate 2 |
| R-26 | In-memory grants/device sessions lose state or stale state after restart. | Confirmed limitation / High | Durable state and restart reconciliation; Platform | Before pilot | Gate 2/3 |
| R-27 | ONVIF conformance/brand claims and test tooling have membership/trademark requirements. | Medium / Medium | Avoid unsupported profile/conformance claims; legal/membership review; Product + Legal | Marketing release | Gate 4 |

