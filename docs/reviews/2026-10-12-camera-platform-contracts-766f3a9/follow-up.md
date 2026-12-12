# Follow-up

## Remediation tasks

| Finding ID | Action for separate implementation task | Suggested owner/component | Depends on |
|---|---|---|---|
| N/A — deferred requirement | Select ODM and secure firmware/custom endpoint/credential/OTA rights; qualify physical hardware | Product + Device/ODM | Product approval and vendor evidence |
| N/A — deferred requirement | Implement trusted subscriber identity, tenant ownership and server-derived authorization | Identity + Security | OD-02, CAM-15/16/19/26/29 approval |
| N/A — deferred requirement | Enforce scoped media grants at MediaMTX/media boundary and terminate active readers on revoke | Media + Security | OD-06/07, CAM-08/09/16/23/26 |
| N/A — risk | Separate viewer teardown from publisher control in existing portal and preserve shared readers | Subscriber UI + Media | CAM-09/11/28 and reviewed caller behavior |
| N/A — deferred requirement | Validate public WAN/CGNAT and choose TURN provider/path after cost and policy evidence | Network + Media + Finance | OD-01/09 |
| N/A — deferred requirement | Persist identity/ownership/session state and reconcile after restart | Platform | CAM-22/24/28 |
| N/A — decision | Reconcile provisional ADR media preference with roadmap's staged MediaMTX-first proof | Product + Architecture | OD-01 |
| N/A — decision | Approve talkback as first-product gate or formally revise provisional ADR; verify real mic/speaker | Product + Security + ODM | OD-10 |

## Unresolved findings

No code findings were introduced by the documentation change. Risks/deferred requirements listed in `findings.md` remain open platform work and must not be marked fixed by this contract set.

## Deferred production requirements

Physical ODM/firmware validation, production device and subscriber identity, tenant isolation, media-plane access control, active revocation, TURN/WAN, OTA, native mobile, cloud recording, data governance/legal review, commercial capacity/cost, production observability, support/SLA, and multi-ISP clean-room deployment remain unimplemented or unverified per the contracts.
