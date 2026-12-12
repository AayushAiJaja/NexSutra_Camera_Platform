# Verification code (NEX-VVR-SPEC-001)

The verification code for Levels 2 and 3 of NEX-VVR-SPEC-001. Same layout as on
`test/verification-infra`: `core/` (records, scoreboard, roll-up), `rigs/` (program, PostgreSQL,
media stand), `modules/` (checks by task), `cmd/` (roll-up), `reference/`.

Layout (component model, spec VVR-MOD-040 to 049):

| Folder | What | When it appears |
|---|---|---|
| `uvm/` | Testbench base: factory with type and instance overrides, runner and phases, hand-off ports, configuration and run matrix, Phase A timing plan | Level 0 (L0-T01 to T05), first |
| `core/`, `cmd/rollup/`, `run.sh` | Check, scoreboard, record, evidence, roll-up | Fetched from `test/verification-infra` with the first leaf that records a run |
| `rigs/` | Program, PostgreSQL, media stand | Fetched with the first leaf that needs each |
| `agents/<injector>/` | One agent per injector (INJ-01 … 13): driver, monitor, sequencer; its sequences (variants) and faults, registered in the factory | With the first leaf that needs the injector |
| `envs/<task>/` | One environment per task module (L2-T01 … T15, L3-T01 … T10) and its tests, one test per leaf | With the task's first leaf |
| `modules/` | Earlier modules fetched as `IMPORT`, unchanged; wrapped by adapters for `SPLIT`, `MERGE`, `EXTEND` | With their leaves |

Order of work: spec section 10.1 "Order of work" (Level 0, then Level 2 by chain, then Level 3);
`verification_workspace/tools/state.py goals order` lists it.

Self-tests of the base: `go test -tags verification -race ./verification/uvm/` (one test per Level 0 leaf,
named after it).

Code arrives one leaf at a time (spec section 10.1):

- A leaf tagged `IMPORT`, `SPLIT`, `MERGE` or `EXTEND` (section 10.2) is fetched from
  `test/verification-infra`, never rewritten (VVR-GOAL-011). Its open review debt is settled
  when it is fetched.
- A part (core, rig, stand-in, injector) is fetched or built only as far as the current leaf needs it
  (VVR-GOAL-006).
- A leaf tagged `LOCAL` is written here, using parts that have been fetched.

Build tag `verification`, as on `test/verification-infra`. No product code or CI is changed
from here.
