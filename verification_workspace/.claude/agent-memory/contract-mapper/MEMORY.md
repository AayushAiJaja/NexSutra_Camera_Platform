# contract-mapper memory

Seeded 2026-12-08 from the audit and spec work.

- All 36 functional CAM contracts share, word for word, the same "Failure scenarios" table, threat list, logging restrictions and tenant-isolation rule; every CAM test case lists the same failure conditions and required evidence. Map these once (VVR-SEC-L2-01 to 07), not per contract. (verified at `21b147a`, 2026-12-07)
- Each contract has 3 requirements (FR-001 to 003) and 3 test cases (TC-001 to 003) at `../docs/camera-platform/contracts/functional/`; machine-readable rows in `requirements.json` (144 rows).
- `test-traceability.json` and `contract-inventory.json` list all 108 cases as NOT RUN and still call CAM-16 "demo allowlist only": stale, do not use as evidence. (audit A3)
- Existing checks and what each judges: check tables in `test_plan.md` (M, V, O, P, D, G). Their results were made at product `c5dc51c`; device_admin (D) was never in a roll-up.
- The import tags in spec 10.2 are `inferred` from those tables, not from the code. Confirm each against the code before its leaf starts; correct the spec with the reason when wrong.
- Where a contract is silent, MediaMTX's or the product's documented behaviour may be the basis, marked `reported`.
- Platform facts checked in code: the Go platform handles JSON only; MediaMTX handles all media and asks `/internal/media/authorize` once per publish or read start; the device session limit (128) is fixed in code; identity windows are constants; there is no sharing (G2), no command idempotency key, and no privacy-mode command.
