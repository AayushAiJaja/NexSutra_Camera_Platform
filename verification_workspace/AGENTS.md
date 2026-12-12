# NexSutra VVR verification workspace

This folder is the NexSutra verification work as one self-contained unit: its own instructions
(this file, `CLAUDE.md`), its own agents (`.claude/agents/`), its own ignore rules
(`.gitignore`), its own records and tools. **Open agent sessions in this folder.** Paths are
relative to it; `../` is the repository root (a `vvr/*` branch of the product repo).

## What is here

| Item | What it is | In git |
|---|---|---|
| `AGENTS.md`, `CLAUDE.md` | Instructions for every agent (this file) and for Claude | yes |
| `.claude/agents/` | The only agents: `contract-mapper`, `test-writer`, `code-formatter`, `test-reviewer` (project memory on) | yes |
| `.claude/rules/` | Binding rules, loaded every session: session, goal tree, judging, runs and evidence, delegation, verification code, security handling, git | yes |
| `.claude/skills/` | Procedures: `fetch-leaf`, `run-module`, `rollup`, `delegate-leaf`, `record-result`, `refresh-pages`, `format-code` (with `invariants.py`), `uvm-component` (the component model and factory) | yes |
| `.claude/commands/` | Slash commands: `/status`, `/next-leaf`, `/fetch-leaf`, `/run`, `/rollup`, `/handoff`, `/record`, `/log`, `/pages`, `/format` | yes |
| `.claude/agent-memory/` | Each agent's memory, seeded with lessons from the earlier work | yes |
| `.claude/hooks/`, `.claude/settings.json` | Hooks that enforce the mechanical rules (status at session start; guards on git, evidence, MediaMTX, runs, product code; personal details in tracked files; gofmt on verification code). See `.claude/hooks/README.md` | yes |
| `.claude/settings.local.json` | Personal Claude settings, if any | no |
| `agents.local.md` | The owner's local constraints; loaded by Claude through `CLAUDE.local.md`. Follow it if present | no |
| `test_plan.md` | The one plan: roadmap, change log, Delegation log, goal-tree state | no |
| `test_status.md`, `verification_state.json` | Status, how to run, saved state | no |
| `verification_rules.md` | How a session works | no |
| `verification_inventory.md` | Map of everything done and planned; read it first | no |
| `evidence/` | Run records (earlier runs came from `test/verification-infra`) | no |
| `status.sh`, `tools/` | Session summary, goal-tree and delegation state (`tools/state.py`), plan and contracts page generators, the on-demand Level 0 page generator (`tools/level0_view.py` and its template) | yes |
| `README.md` | Short description of the folder | yes |

The records are kept out of git because they hold machine paths and security-candidate details.

## Outside this folder, used from here

- `../docs/vvr/NEX-VVR-SPEC-001.md`: the specification. Provisionally approved by the VVR lead
  (2026-12-08); product-owner approval (D1 to D11) pending; it changes first when real input arrives.
- `../reports/vvr/`: the audit (NEX-VV-AUDIT-001) and task records.
- `../verification/`: the verification code, built leaf by leaf (spec
  section 10). It must sit inside the Go module it tests.
- `../docs/camera-platform/contracts/`: the CAM contracts that decide expected behaviour.
- `../../nexsutra_verification/` (branch `test/verification-infra`): the earlier code, to fetch from.
- `verification_htmls/`: the owner's private pages (git-ignored), opened from its `index.html`; `tools/` writes the generated ones.

## Start of a session

Run `./status.sh` and show its output unchanged. Then read `verification_inventory.md` and
follow `verification_rules.md`.

## Rules that shape all work

- **Goal tree (spec 10.1):** one goal per leaf; work only on leaves; a parent only after all its
  children are complete; independent leaves in parallel when load allows (at most two workers).
- **Fetch before writing (VVR-GOAL-011):** reuse the earlier work, as tagged in spec section 10.2.
- **Records:** every delegation is a `W` row in the plan's Delegation log. Model-generated output is
  `inferred` until checked. Results count only from a clean tree at a recorded commit.
- Do not change production code or CI without the owner's approval. Candidate security findings
  never go into the repository.
- Refresh the pages with `python3 -B tools/plan_view.py` and `python3 -B tools/contracts_view.py`. `tools/level0_view.py` only when the owner asks.
