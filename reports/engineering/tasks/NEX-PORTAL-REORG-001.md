# NEX-PORTAL-REORG-001 — Legacy Subscriber Portal Directory Reorganization

## Outcome

The three-file legacy portal inventory was moved from `web_acs_integration/TechMind_GenieACS_Integration_FIXED/` to `legacy_subscriber_portal/`. The source tree contained exactly the three contract-listed files; the destination was empty. No ACS implementation was recovered, removed or changed, and no new portal functionality was added.

`camera_service.py` has one documented path-only adaptation: its default registry path now traverses one fewer parent so it still resolves to the repository-root `virtual-devices/cameras.json`. This file remains absent from the published repository, as expected for the excluded fixture. The `cameras.js` implementation and `test_cameras.py` test source are byte-for-byte identical to their source blobs; all three files retain mode `100644`. Test assertions are unchanged.

## Source mapping and integrity

The machine-readable mapping, source and destination Git blob IDs, byte counts, SHA-256 digests, modes and adaptation rationale are in [`source-mapping.json`](../../../docs/camera-platform/evidence/NEX-PORTAL-REORG-001/source-mapping.json). Source identity is pinned to `main` commit `7e60c95d41d1513cb9e2893ed72ba59672492851`. The original extraction baseline and migration evidence were not modified.

| Source path | Destination path | Result |
|---|---|---|
| `web_acs_integration/TechMind_GenieACS_Integration_FIXED/camera_service.py` | `legacy_subscriber_portal/camera_service.py` | Same mode/size; only default registry root traversal adjusted for the new path |
| `web_acs_integration/TechMind_GenieACS_Integration_FIXED/cameras.js` | `legacy_subscriber_portal/cameras.js` | Exact content and mode preserved |
| `web_acs_integration/TechMind_GenieACS_Integration_FIXED/tests/test_cameras.py` | `legacy_subscriber_portal/tests/test_cameras.py` | Exact content and mode preserved; assertions unchanged |

## References and reverse dependencies

Active references were updated in the root README and AGENTS guidance, virtual-device runbook, review index, and current camera implementation/specification/traceability documents. `AGENTS.md` now explicitly records this authorized exception to the earlier frozen-directory guidance. The execution contract, migration evidence and prior migration reports remain unchanged. Dated review snapshots also retain the paths that were accurate when those reviews were written. Remaining mentions of the former path in current guidance identify it as the source location, not as the live destination.

Repository-wide searches found no product-source import or build dependency on the old directory. The moved test imports `test_status.server`, but `test_status.py` is absent from the target repository. The default registry resolves to `virtual-devices/cameras.json`, which is also absent. These pre-existing omitted dependencies are documented and were not reconstructed. The portal remains a legacy integration; this task did not make it an ACS-independent or standalone product.

## Validation

- Exact source inventory: 3 files; no unexpected files; destination initially empty.
- Source-to-destination SHA-256, Git blob and file-mode comparison: recorded in `source-mapping.json`; `cameras.js` and `test_cameras.py` exact matches; `camera_service.py` contains only the approved path adjustment.
- Python AST parsing for `camera_service.py` and `test_cameras.py`: PASS.
- JavaScript syntax check (`node --check legacy_subscriber_portal/cameras.js`): PASS.
- JSON syntax checks for the updated requirements, test traceability and contract inventory: PASS.
- Targeted unittest command from `legacy_subscriber_portal/`: BLOCKED before test execution by `ModuleNotFoundError: No module named 'test_status'`. No assertions were skipped or changed. The missing registry fixture is a further runtime limitation.
- `git diff --check`: PASS.
- No product build, full qualification, runtime integration or hosted CI was run.

## Independent review and publication

Architecture and verification reviews are required by the contract and are bound to the exact candidate commit and source-mapping digest in [`independent-review-receipt.json`](../../../docs/camera-platform/evidence/NEX-PORTAL-REORG-001/independent-review-receipt.json). No authentication or authorization boundary was changed, so the contract's conditional security review was not triggered. The execution branch is `codex/nex-portal-reorg-001`; its publication and pull request targeting `main` are recorded in the completion receipt after remote readback. The pull request is not to be merged before owner review.
