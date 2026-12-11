# ISP Readiness Gates

Gates are cumulative. Passing a gate requires a named approver, dated evidence and disposition of all blockers. Numeric SLOs and cohort limits must be approved, not inferred.

| Gate | Required capabilities | Mandatory evidence | Blockers | Sign-off |
|---|---|---|---|---|
| **1 — Functional Prototype** | Lab camera inventory, VirtualCamera, API-mediated grant creation, browser live playback, device/control/media lifecycle prototype | Reproducible local setup; decoded video frames; test traceability; lifecycle/failure tests; versioned configuration | No real ODM/WAN/auth claims; simulator identities and anonymous local media config are acceptable only in isolated loopback lab | Camera engineering + QA acknowledge prototype limitations |
| **2 — Integrated Pilot Candidate** | One selected real ODM camera/firmware; device identity and secure claim; outbound TLS; authenticated subscriber; tenant ownership; path-scoped publisher/viewer grants; active revocation; OTA plan; privacy policy | ODM rights/API packet; physical device enrollment; authorized and unauthorized API/media tests; direct-path bypass denial; real subscriber flow; failure/recovery; rollback and support runbooks; evidence that all SIM-01 test identities and credentials have been removed and credentials rotated | Any demo identity authority, any remaining SIM-01 test account (`basnet1`–`basnet4`) or shared test credential, `user:any` public media, absent active revocation, unsigned/unsupported firmware ownership, no WAN plan | Product owner, security, ODM/vendor, ISP integration, operations |
| **3 — Production Pilot** | Bounded real TechMind cohort; monitored operations; recovery, escalation, incident and support procedures; measured WAN/ICE, media and device behavior; two-way audio if ADR remains unchanged | Pilot acceptance plan; cohort records; separate-network tests; ICE path and TURN cost; security review; backup/restore; OTA canary/rollback; privacy/consent; measured uptime and support outcomes | Unresolved high/critical security risk, no named service owner, no incident response, unsupported device failures, unapproved SLO | TechMind ISP sponsor + NexSutra product/security/operations |
| **4 — Commercially Sellable Release** | Repeatable multi-ISP deployment, tenant isolation, branded package, supported mobile clients, quotas/metering, documented service boundaries, release lifecycle and unit economics | Clean-room second-ISP deployment; cross-tenant tests; capacity/soak and cost model; signed supplier and licensing terms; support and SLA package; legal/privacy review; upgrade/rollback/recovery evidence | Uncosted TURN/bandwidth/storage/support, single-ISP assumptions, unbounded supplier dependence, missing contractual responsibilities, unvalidated compliance claims | Business/product leadership, legal, security, operations and each ISP buyer |

## Gate interpretation

- **Pre-pilot identity cleanup is a hard Gate 2 blocker:** delete the SIM-01 Authentik test accounts `basnet1`, `basnet2`, `basnet3`, and `basnet4`; remove their local blueprint/secret material; rotate any credential or client secret used by the lab; and verify the accounts cannot authenticate. Record sanitized evidence of deletion and failed login attempts. The shared test password is intentionally not recorded in this gate document. These accounts and credentials are for isolated local simulation only and must never be reused for a pilot cohort.

- Gate 1 may be achieved with simulations only and cannot establish ODM compatibility or security certification.
- Gate 2 requires physical ODM and real subscriber identity, but it is not authorization for broad public sale.
- Gate 3 is a controlled and monitored pilot; state its cohort, geography, supported firmware and hours/support limits.
- Gate 4 includes non-software obligations: vendor supply continuity, firmware rights, legal/privacy, taxes, bandwidth, support, pricing and SLA approval.
- Existing provisional ADR targets (2 viewers/camera, ~720p/~1.5 Mbps and 5-second startup) are **test targets requiring validation**, not signed contractual SLOs.

