# Proposed Implementation Roadmap

This roadmap is a proposal, not an implementation authorization. It supplements but does not amend the existing provisional camera ADR or frozen ISP middleware specs. No delivery estimates are given because ODM, identity provider, cloud topology and capacity baselines are unresolved.

| Phase | Contracts | Reusable baseline | Missing work / critical dependency | Parallel tracks | Entry and exit evidence |
|---|---|---|---|---|---|
| 0. Contract and vendor decision | CAM-07, 26, 29, 32, 35, 36 | Canonical model, provisional ADR, existing CI | Select candidate ODM/firmware access, settle first media topology, identity ownership, data and legal questions | Product, architecture, security, vendor procurement | Entry: review this contract set. Exit: signed product boundary, ODM evidence packet, approved non-production phase plan, threat model, explicit open-decision dispositions. |
| 1. Device trust/onboarding foundation | CAM-01, 02, 03, 04, 22, 24 | Ticketed WSS and heartbeat prototype, ONVIF reads | Manufacturer/device credentials, persistent identity, Wi-Fi claim/recovery, durable registry, real firmware integration | Device firmware/ODM and Go registry/API can proceed against approved interfaces | Exit: physical camera claim, outbound TLS, credential revoke/rotate, restart-safe registry; no vendor cloud dependence demonstrated. |
| 2. Protected media and subscriber authorization | CAM-08, 09, 15, 16, 23, 26, 29 | MediaMTX, WHEP/WHIP lab, API/session code | Production identity, ownership, media-plane scoped grants, active reader revocation, production-safe MediaMTX config | IdP adapter and media authorization design in parallel after threat model | Exit: cross-user/API/path denial, direct media bypass blocked, active revocation measured, separate viewer teardown. Pilot exposure remains prohibited before this phase. |
| 3. Remote network proof and reliability | CAM-10, 11, 25, 27, 28, 31, 32 | SIM-01, VirtualCamera faults, Compose modes, recovery tests | Public deployment, real residential WAN/CGNAT, TURN, session limits, observability and recovery runbooks | Browser/client tests, network tests, deployment/reliability hardening | Exit: approved workload matrix, selected ICE-path evidence, tested failure isolation, capacity and operational limits. ADR provisional viewer/media targets need approval/measurement. |
| 4. Real TechMind pilot candidate | CAM-05, 06, 12, 17, 19, 21, 33, 36 | UI and control prototypes, synthetic audio POCs | Secure control/OTA ownership, two-way physical audio per ADR, privacy/legal/support model, tenant admin | OTA/control and mobile/web experience with qualified hardware | Exit: selected physical ODM on supported firmware; cohort, incident and consent process approved; all Gate 2/3 blockers closed. No production scale claim. |
| 5. Pilot and commercial hardening | CAM-13, 14, 18, 20, 30, 34, 35, 36 | Existing ISP adapters and web frontend patterns | Recording/event product policy, mobile apps, billing/tenant packaging, support commitments, unit economics | Optional recording/events/billing may be parallel if identity/tenant model stable | Exit: production pilot evidence and Gate 4 commercial package with approved prices, capacity, obligations, release operations and legal review. |
| Optional legacy camera track | CAM-04, 08, 22, 27, 31 | Read-only ONVIF and RTSP lab | Edge gateway identity, local credential protection, device compatibility, OTA and separate support | Can proceed after architecture/security requirements are approved | Exit: independently approved legacy product qualification; it never blocks direct ODM camera product. |

## Critical path

ODM access/rights and device trust → claim/control → authenticated media ingest → trusted subscriber identity/ownership → media-boundary authorization and revocation → WAN/TURN → physical-device pilot operations. Keep optional ISP SSO/BSS adapters off this core critical path. The first implementation work should begin with CAM-07 evidence acquisition and CAM-01/CAM-15/CAM-16/CAM-26 interface approval, not a new media stack.

## Phase verification rules

- Work may be parallel only after shared identifiers, trust, schema and error contracts are agreed.
- A phase does not pass because a dependency starts or an HTTP response is 2xx; require end effect evidence.
- Keep simulated, physical LAN, public-WAN and production operational evidence separately labeled.
- Do not run a public pilot while the anonymous MediaMTX read/publish configuration remains reachable or demo IDs are treated as identity.
- Do not introduce direct P2P/hybrid orchestration until approved by ADR/roadmap owners and backed by separate real-network evidence.

