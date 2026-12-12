# Verification code

- Lives in `../verification/` (it must sit inside the Go module it tests), build tag `verification`.
- Component model (spec VVR-MOD-040 to 049, skill `uvm-component`): UVM-style test, env, agent, sequence, hand-off ports, scoreboard, typed configuration, a factory with type and instance overrides, and phases. Faults are factory overrides. Construct through the factory only. Fetched `IMPORT` code stays as is.
- Use the shared core (check, scoreboard, record, evidence). One check per action: expected, observed, result, reason, `cleared_at`. Never set a CAM test case result in code.
- Every check has a fault control (`VERIFY_FAULT=<name>`) with a deliberately broken stand-in that must give `FAIL`.
- Assert exact values the contract names (status codes, audit fields, counts), plus state, audit records, dependency calls and sanitized logs where the contract asks. Earlier reviews found mutated products passing checks that asserted too little.
- Existing checks keep their IDs (M01, O04, D17, …) as aliases of the leaf IDs (L2-T05-S10, …).
- Use the Go toolchain and the `TMPDIR` fix from `test_status.md`.
- Never change production code or the CI workflow without the owner's approval.
- Readability standard: `gofmt -s` (the `format_go` hook applies it after each edit); names for what things mean in the contract; one named table row per input; a comment above each check naming its leaf ID and contract requirement. `code-formatter` applies it (skill `format-code`) and proves with `invariants.py` that no literal, record field or check list changed.
