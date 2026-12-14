# NEX-CAM-PILOT-SLICE-001 evidence index

This evidence is bounded synthetic acceptance on instruction commit `e1b93f45521b10de067a9b71d952618ce438fffd`; the run-003 Compose fixture candidate additionally has SHA-256 `6e86a799d0c5bfca8d4c4a4d5e3b703c978a8c0c7fc876ccf4e7b941d7d90a65`. It is not a product qualification result.

- [`odm-emu-run-001`](odm-emu-run-001/): Compose setup validation stopped before startup; relative evidence mount was parsed as undefined named volume.
- [`odm-emu-run-002`](odm-emu-run-002/): baseline agents idled in legacy mode; heartbeat oracle timed out.
- [`odm-emu-run-003`](odm-emu-run-003/): corrected unified-mode fixture started services; both agents exited because unified mode did not receive the H.264 synthetic codec configuration.
- [Post-run resource inventory](post-run-resource-inventory.md): exact project-label container/network readback for all runs.
- [Engineering report](../../../../reports/engineering/tasks/NEX-CAM-PILOT-SLICE-001.md): detailed gate/case dispositions, environment, findings and proposed next task.

All status snapshots are explicitly pre-teardown and sanitized. Cleanup receipts are runner-produced; final project-label inventory checks found no task-owned containers or networks. Run 003’s receipt does not attest graceful agent shutdown or a positive agent-log scan.
