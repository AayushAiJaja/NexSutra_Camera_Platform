# B1 blocked verification checkpoint — owner decision

Accountable owner: Rupesh Basnet. Decision date: 2026-12-14. Owner explicitly accepts the recommendation to preserve B1 as a valid blocked verification checkpoint and suspend integrated subscriber runtime testing on the MacBook until the Hetzner engineering environment is ready.

## Immutable restart reference
- PR #12: open draft, not authorized for merge.
- Execution branch: codex/nex-cam-subscriber-recovery-phase-b.
- Accepted evidence head: af3929bfd5ab299743295c6c854e49b5100edc0f.
- Phase A parent: 10ffa893cfaed1c2c309c6d133edff337b3f8e9a.
- Product baseline: v0.1.0-engineering.1 / 099d0828f252b6aba60d37204c8ba69734218da8.
- NEAF: v0.1.0-operational.2 / fe35da4d1180d7b1fb17bf0cec0f1dc025c41854.
- Report: reports/engineering/tasks/NEX-CAM-SUBSCRIBER-RECOVERY-001-PHASE-B.md.
- Evidence: reports/engineering/tasks/evidence/NEX-CAM-SUBSCRIBER-RECOVERY-001/b1-runtime-attempts.json.

## Disposition
Accept the report, bounded static/helper verification (12/12 reported), and documented cleanup as checkpoint evidence only. B1 BLOCKED / NOT QUALIFIED: first startup failure cause unknown, second subnet overlap, third stopped before launch due to resource margin. Subnet correction is not runtime-qualified. No minimum hardware requirement established. B2 NOT RUN; B3 deferred; no host trust changes. Suspend integrated MacBook runtime work immediately; no further runtime launches under the previous authorization. No merge, deployment, hosted CI, production or pilot qualification. OBL-005, G3-BLOCK-001 and RUNTIME-INPUTS-001 remain open. Other separately authorized development may continue.

## Resume on Hetzner
Require fresh explicit owner runtime authorization with risk, absolute UTC expiry, exact source and environment identity. Verify secured Ubuntu/Docker host, available capacity, isolation, architecture (AMD64 if AX42 selected), dependency/image provenance, license and vulnerability evidence for actual architecture, no public lab ports, and task-only cleanup. Do not assume ARM64 acceptance evidence qualifies AMD64. Validate Docker subnet allocation and preserve sanitized startup diagnostics; diagnose first failure rather than assume resource cause. Re-render exact topology and repeat focused tests. Resume B1 backend readiness, provisioning, authenticated independent publishing and explicit CA-validated API checks; measure resources and inspect ICE. B2 only after B1 PASS and resource gate; use isolated browser trust and pinned Playwright, preserve all original acceptance criteria. B3 requires separate approved secure remote HTTPS/WebRTC access and trust method; ordinary SSH TCP forwarding alone does not establish UDP ICE connectivity. No host Keychain changes authorized. Preserve existing PR #12 and evidence lineage; stop on drift or product defects requiring separate authorization.

This record is an owner acceptance of a blocked checkpoint, not a runtime authorization or release tag.
