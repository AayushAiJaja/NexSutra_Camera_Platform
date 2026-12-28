# Project Context — NexSutra_Camera_Platform

> Agents and specialist subagents must read this file before planning, editing, or reviewing in `NexSutra_Camera_Platform`.

## 1. Repository & Pinned Baselines

- **Repository:** `rupesh007/NexSutra_Camera_Platform`
- **Tier-1 NEAF pin (`.neaf/neaf`):** `v0.3.0` (`f01db22`) — owner-approved pin update
- **Tier-2 Agent Kits pin (`.agent_kits/nexsutra-agent-kits`):** `v1.0.0_iot_camera_kits` (`1f2bc93`)
- **Accountable owner:** Rupesh Basnet (`rupesh007`)

## 2. Write Boundaries

### Currently Authorized Write Paths
- `.agents/`, `AGENTS.md`, `CLAUDE.md` (onboarding/config)
- Scoped `cmd/`, `internal/`, `migrations/`, `docs/`, `verification/`, `docker-compose*.yml`, `mediamtx*.yml` only within an approved task specification/dossier

### Planned / Forbidden Paths (Do Not Edit Without Explicit Human Approval)
- `.neaf/neaf/` and `.agent_kits/nexsutra-agent-kits/` (pinned submodules)
- `legacy_subscriber_portal/` (preserve without broadening; never make core camera functionality depend on ACS or the portal)
- `.github/workflows/` (do not enable or dispatch GitHub Actions without separate authorization)

## 3. Module Invariants & Product Boundaries

- Preserve existing source paths and Go module name `isp_management_abstraction`.
- Keep the camera platform vendor-independent and decoupled from ACS, CPE management, and unrelated ISP services.
- Preserve backward compatibility with native `/device/v1/*` sessions; use distinct per-session publish/reader grants; fail closed with `UNSUPPORTED_CODEC`.
- Treat G3 and G5 as PARTIAL migration evidence; G4 equivalence is deferred; do not claim product/pilot/release qualification.

## 4. Authoritative Specifications & Contracts

- Repository `AGENTS.md`, `README.md`, and pinned specs under `docs/`.

## 5. Approved Verification Commands

- Formatting / whitespace: `git diff --check`
- Go tests: `go test -race ./...`
- Tier-1 NEAF starter check: `python3 .neaf/neaf/verification/starter-kit/quality_check.py`
- Tier-2 Agent Kits validation: `python3 .agent_kits/nexsutra-agent-kits/scripts/validate_kits.py`
- **Synthetic fixtures only:** never commit secrets, subscriber data, physical camera fixtures, or restricted vendor assets.
