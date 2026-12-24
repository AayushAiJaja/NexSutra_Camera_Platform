# Engineering guidance

## Framework & Agent Kits (Read Before Work)
- Tier-1 NEAF governance: `.neaf/neaf/AGENTS.md` and `.neaf/neaf/docs/WORKFLOW.md` (`v1.0.0_simple_neaf_adoption`).
- Tier-2 Agent Kits: `.agent_kits/nexsutra-agent-kits/plugins/` via `.agents/plugins.json` (`nexsutra-iot-core`, `nexsutra-camera-kit`) and `.agents/skills.json` (`v1.0.0_iot_camera_kits`).
- Tier-3 Project Context: `.agents/project-context.md`. Dispatch specialist subagents (`cloud-media-engineer`, `infra-integration-engineer`, and read-only `contract-architect`, `security-reviewer`, `vvr-verifier`) via `iot-subagent-dispatch` with `builder != reviewer`.

## Repository Invariants

- Work on the NexSutra camera platform only. Keep the product vendor-independent and independent of ACS, CPE management and unrelated ISP services.
- Preserve the existing source paths and Go module name `isp_management_abstraction`. Avoid broad refactors, module renames, NEAF dependencies and Docker management redesign unless a separately approved product task requires them.
- The three legacy subscriber portal files formerly under `web_acs_integration/TechMind_GenieACS_Integration_FIXED/` are now in `legacy_subscriber_portal/` under the authorized NEX-PORTAL-REORG-001 move. Preserve this legacy implementation without broadening it; do not make core camera functionality depend on ACS or the portal. Other migration-era references remain historical unless explicitly updated by a scoped task.
- Treat G3 and G5 as **PARTIAL** migration evidence. G4 equivalence is deferred. Do not describe this repository as product-qualified, pilot-ready or release-qualified.
- Keep all 23 backlog entries and original obligations OBL-001–OBL-010 open until their own acceptance evidence closes them. VVR 0.4 remains draft; the published workspace scaffold does not include its runner or historical ignored state.
- Use scoped task branches and reviewed pull requests. Preserve source, tree, blob, mode and evidence provenance when selecting or changing files.
- Never commit secrets, subscriber data, physical camera fixtures or restricted vendor assets. Use synthetic, non-deliverable test values and sanitized evidence.
- Read imported scripts, review hooks and agent configuration before use. They are executable code; do not invoke them merely because they are present. Do not enable or dispatch GitHub Actions without separate authorization.
- Before changing behavior, read the relevant camera specifications, execution contracts and open review findings. Run only the checks in the authorized task scope and report blocked or unavailable checks accurately.
- Use the G3 report for the last recorded build/test commands and environment. Its blocked SUB-PILOT Python suites, optional D-Link limitation and hosted CI limitation remain open.
