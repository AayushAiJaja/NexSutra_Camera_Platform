# Judging

- Result words: `PASS`, `FAIL`, `BLOCKED`, `NOT RUN`, `NOT APPLICABLE`. "Known gap" or "absent in code" goes in the reason.
- Scripts decide each check and run result. The session only judges whether results cover a CAM test case, and never overrides a script.
- A CAM case is `PASS` only when every step and expected result is covered with the evidence the contract asks for, and every covering result is `PASS`. Partial coverage is recorded under notes.
- A skipped test is not a pass.
- Never judge from a worker's summary: open the output and check the diff against the paths the worker was given. Model-generated output (from any delegated or automated worker) is `inferred` until checked against code or command output.
- Whoever writes a check does not judge it.
- A check must be able to fail, and must assert the contract's behaviour, not only that the code runs.
- Label evidence as unit, integration, simulated lab or physical hardware. Simulated never stands in for hardware, WAN or ODM.
- Claims carry a confidence: `verified` (checked against code, a run or command output), `reported`, `inferred`.
- **Time: features first, timing last** (VVR-MOD-016, 018, 020). In Level 0 and Phase A, timing is a stub: every timing plan is "required" at offset 0 with the seed recorded, and a check about time is one fixed-offset check per window the contract or leaf names, just past it. Margins inside a window, sweeps, early or delayed timings, races, and repeat or load runs (`-count`, `-cpu`) belong to Phase B, at the end: record them in the plan as Phase B items, do not build or fix them now. A repeat run is used in Phase A only to chase a flake that was actually seen, and only on that test.
- Where a contract disagrees with the plan, itself or the code, tell the owner; never settle it silently.
