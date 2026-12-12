# NEX-CAM-PILOT-READINESS-001 — Pilot engineering readiness
Owner-authorized assessment; no product implementation or decision approval.
Repository: rupesh007/NexSutra_Camera_Platform. Product baseline: 893552e009eb16d41634d1d1c86b39cb5fe305f9.
Instruction branch: docs/nex-cam-pilot-readiness-001. Execution branch: codex/nex-cam-pilot-readiness-001, based on the instruction commit. Open a reviewed PR to main; do not merge.

## Objective
Produce a practical, evidence-based path to a TechMind pilot, reusing existing engineering work. TechMind pilot willingness is not a paid commercial commitment. Migration is closed for engineering purposes, not proof of product equivalence.

## Work
1. Verify remote, baseline ancestry, clean worktree; read AGENTS.md, README, migration backlog, relevant specs/contracts, task reports and code. Inspect imported hooks/config before any use.
2. Inventory pilot capabilities against actual code and existing evidence: identity, device enrollment/credentials, ownership, tenant isolation, media grants/revocation, persistence/audit, simulator and ODM agent, subscriber UI, WAN/TURN, talkback, recording and operational readiness. Distinguish implemented and historically tested, implemented but unverified at current HEAD, partial, missing, and unknown. Cite exact repository paths, symbols and evidence commits where available; do not equate historical PASS with current qualification.
3. Find exact wording and source of OD-03, OD-06, OD-12, OD-21; map each to current implementation, existing decisions and acceptance evidence. Identify contradictions, genuine blockers, recommended disposition, alternatives and impact. Do not silently approve or rewrite decisions; if not found, report unknown.
4. Map all 23 backlog entries and OBL-001–010 to pilot-critical, parallel, deferred or non-pilot work, with rationale. Preserve open status. Specifically assess A05/A06, ID-01–14, TC-002, HARNESS-003B–F, four-subscriber reliability, physical ODM and SDK rights, VVR runner/state/reviews and draft approvals, mutation/security testing, blocked Python suites, CI and runtime inputs. Do not recreate missing artifacts.
5. Propose minimum pilot scope: white-label Wi-Fi cameras (indoor PTZ and outdoor candidates), ISP-branded subscriber UI, secure onboarding, live view, two-way audio, SD recording/playback and basic cloud recording. These are candidate scope, not approved requirements. Explicitly identify whether legacy RTSP/ONVIF/NVR/DVR integration belongs in initial pilot or parallel track; AI face recognition and advanced anti-theft are candidates for later phases. Surface owner choices only where needed.
6. Build a prioritized dependency-aware roadmap with bounded task IDs, deliverables, acceptance criteria, evidence, estimated effort ranges and uncertainty, and parallel workstreams (cloud, ODM, subscriber, independent VVR; legacy if appropriate). Identify earliest useful end-to-end acceptance slice and whether a targeted runtime baseline is needed, with exact proposed checks and rationale; avoid rerunning everything by default. Separate simulator, physical hardware and field pilot gates. Include negative security checks, cross-tenant denial, revocation, restart recovery and WAN reliability where relevant. Recommend immediate next task and what can proceed before owner decisions.

## Deliverables
- reports/engineering/tasks/NEX-CAM-PILOT-READINESS-001.md — assessment, evidence matrix, backlog mapping, limitations and recommendation.
- docs/camera-platform/PILOT-ENGINEERING-ROADMAP.md — ordered tasks, dependencies, acceptance and effort.
- docs/camera-platform/PILOT-OWNER-DECISIONS.md — concise unresolved owner choices, source, options, recommendation, consequences; distinguish proposed from approved.
Reuse existing documents by reference; avoid duplicate specifications. If existing canonical locations conflict, explain and use them rather than creating duplicate sources.

## Boundaries
Read-only assessment of product source; only task documentation may change. No source/config changes, runtime/test execution, containers, dependency installs, migration reopening, original TechMind repo access, module rename, Docker redesign, NEAF dependency, or CI enable/dispatch. No secrets, subscriber data or restricted assets. Do not require all 453 draft VVR leaves before development; do not waive pilot-critical verification. G3/G5 partial and G4 deferred remain unchanged. No obligation closure or claims of pilot readiness without evidence.

## Review and publication
Check document links, traceability, internal consistency and git diff --check; report actual checks and blockers. Seek independent architecture/verification review if available and authorized, distinguish unavailable review from acceptance; do not fabricate independence. Commit and push execution branch, open draft PR to main for owner review. Report exact head SHA, PR URL, document links, checks, unresolved decisions and recommended next task. Verify remote readback. Stop before merge or implementation.
