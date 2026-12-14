# NEX-CAM-AGENT-CODEC-FIX-001 evidence index

Runtime candidate: implementation commit `180f4450274d439d65e46cbaaa78ac34071acec1`, with parent Compose fixture SHA-256 `6e86a799d0c5bfca8d4c4a4d5e3b703c978a8c0c7fc876ccf4e7b941d7d90a65`.

- [`odm-emu-run-001`](odm-emu-run-001/): successful service build/readiness and online device/WSS oracles; publisher readiness timed out before decoded playback checks.
- [Regression results](regression-results.txt): focused Go tests, vet and formatting results for the implementation candidate.
- [Post-run resource inventory](post-run-resource-inventory.md): project-filtered container/network/volume readback.
- [Engineering report](../../../../reports/engineering/tasks/NEX-CAM-AGENT-CODEC-FIX-001.md): code diagnosis, test matrix, runtime acceptance dispositions, limits and follow-up task.

`compose-status.json` is a sanitized startup health summary from captured Compose output, not a current inventory. The cleanup receipt does not attest graceful agent shutdown or a positive agent-log secret scan. `compose-logs.redacted.txt` and `browser-failure.redacted.txt` contain the runner’s redacted failure evidence.
