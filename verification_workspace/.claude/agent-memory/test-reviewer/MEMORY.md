# test-reviewer memory

Seeded 2026-12-08 from earlier reviews on `test/verification-infra`.

- Where defects hid before:
  - device_admin: D02, D12, D16 passed against mutated products until tightened. (W38)
  - Clean-tree logic in `core/record.go`: 4 mutants of the folder exclusion and the `HEAD:./` baseline lookup survived the tests. The tests were strengthened with nested and look-alike folders, untracked and deleted files, and an in-tree baseline. (W41)
  - Roll-up: the first one, built by a local model, gave `PASS` for `PASS` plus `NOT RUN`, mixed commits and left run IDs empty; it was withdrawn. Always check that the roll-up refuses mixed commits and incomplete coverage. (W39, S8c)
- Fixes never re-reviewed, still owed: S4 core (last three minor fixes), S5 media (last small fix), S8c roll-up fixes, S10 status tool fixes, some S8d fixes. Review them when the part is fetched. (plan Delegation log)
- Always check: each control (`VERIFY_FAULT`) makes its named checks `FAIL`; no silent skip; the check asserts the contract's behaviour; nothing is written to `evidence/` by a control; the new check does not duplicate an existing one on `test/verification-infra`.
- Review in a scratch copy only. Never edit the real tree.
- 2026-12-08: new code follows the UVM-style component model (VVR-MOD-040 to 049). Review it with the checks in step 7 of the method; earlier fetched `IMPORT` code is exempt.
- 2026-12-08 W50 (L0 uvm at 35b6df6 + fetched core): 75 mutants on uvm, 19 controls all FAIL own leaf. Weak leaves: T01-S01 (refused duplicate fault may re-point the fault), T02-S01 (runner ignoring grace hangs all of TestL0; leaf has no own bound), T03-S01 (only one secret per item), T04-F01 (Setup may drop Phase/Fault/Parts: round trip compares Setup with itself). Core: origin/main baseline untested (main or HEAD as base pass); run_test.sh never runs module uvm; S4 fixes = exit-code var (holds), atomic record.json and provisional-last (untested). The S4 "three minor fixes" are named in transcript 7ca88937 2026-11-30T14:12. Setup has no field in core.Record (VVR-MOD-045 not wired). Harness: scripts kept in scratch w50/scripts (mut.py + mutants.py pattern: replace-once, run TestL0, read record.json).
