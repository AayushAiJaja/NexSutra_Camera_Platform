# Production-Readiness Checklist

This checklist is not satisfied by the current repository evidence. Mark each item with `PASS`, `FAIL`, `BLOCKED`, `NOT RUN`, or `NOT APPLICABLE`, attach evidence and approver, and carry unresolved risks forward.

## Product and supplier

- [ ] Supported ODM model/hardware/firmware matrix and signed customization, endpoint, key-injection, OTA, redistribution, security-patch, warranty and continuity rights.
- [ ] Physical-device capability qualification for codec, audio, PTZ, privacy, concurrent viewers, resource/thermal limits and factory reset.
- [ ] Camera-only core works with ISP adapters unavailable; CAMERA_ONLY/ISP_ONLY/COMBINED boundaries validated.
- [ ] Optional legacy gateway support is explicitly scoped and cannot become a mandatory dependency for new branded cameras.

## Identity, authorization, and privacy

- [ ] Device identity is unique, hardware-protected where available, rotated/revoked, auditable and restart-safe.
- [ ] Subscriber/admin identities come from trusted authentication, not request body/path IDs.
- [ ] Camera ownership, household roles, tenant isolation, transfer and deletion are persistent and tested.
- [ ] Media publish/read is authenticated at the media boundary; direct URL/path bypass tests deny anonymous and cross-tenant access.
- [ ] Active session revocation closes readers and prevents reconnect within an approved measured target.
- [ ] Secrets, SDP/ICE credentials, Wi-Fi values and media content are excluded from logs/URLs by verified tests.
- [ ] Consent, privacy mode, retention, lawful access, export/deletion and data residency are approved for the target jurisdiction.

## Media, device and resilience

- [ ] Public-WAN/CGNAT/restrictive-network matrix passes on intended geography/ISPs; selected ICE path and TURN usage are measured.
- [ ] Device process, publisher process, MediaMTX path, WebRTC connection and decoded frame health are distinguished.
- [ ] Audio/talkback and PTZ pass physical hardware tests if included in release scope; simulation-only evidence is not substituted.
- [ ] Quotas, overload, fairness and abuse controls are measured at declared tenant/camera/viewer limits.
- [ ] Failure isolation, duplicate request, timeout/UNKNOWN reconciliation, stop/restart, platform restart, cleanup and backup/restore pass.
- [ ] SLOs, RPO/RTO, capacity margins, retention limits and support thresholds have named approval.

## Deployment, operations and commercial

- [ ] Production network and TLS design has no public anonymous MediaMTX publish/read or unauthenticated management API.
- [ ] Secrets are injected from approved store; production defaults reject insecure development switches.
- [ ] Release images/dependencies have pinned digests and SBOM/license/codec/ODM review.
- [ ] Monitoring, alert routing, 24/7 (or stated) support window, incident and vulnerability response, escalation and rollback are staffed.
- [ ] Data backups are encrypted; restore and deletion/backup expiry behaviors are demonstrated.
- [ ] Multi-ISP clean deployment, tenant noninterference, branding/domain lifecycle and adapter outage behavior pass.
- [ ] Scenario-based unit economics include hardware, egress, TURN, OTA, storage, support, legal and supplier costs; pricing/SLA boundaries approved.
- [ ] Local counsel reviews privacy, consumer, radio/import, certification, data transfer and lawful process obligations; no unreviewed compliance claims.
- [ ] Gate 2/3/4 sign-offs and unresolved decision/risk ownership are recorded.

