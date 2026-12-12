---
name: run-module
description: Run one verification module with recorded evidence, check for skips and run its fault controls. Use for any run whose result should count.
---

# Run a module

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. Check nothing else is running (one run at a time; two only for independent leaves with their own ports and database).
2. Check the tools exist (`test_status.md` "How to run"): Go 1.25.0, PostgreSQL 16, MediaMTX 1.21.1, the Playwright environment. If one is missing, record `BLOCKED` naming it. Do not install.
3. From `..`:
   `TMPDIR=$(cd "$TMPDIR" && pwd -P) GO=/opt/homebrew/opt/go@1.25/bin/go GOTOOLCHAIN=go1.25.0 VERIFY_EVIDENCE_DIR=<absolute path of this folder>/evidence verification/run.sh <module>`
4. Open the run folder's `output.txt`: look for skips (`SKIP`, `--- SKIP`). A skip is not a pass.
5. Run each fault control: the same command with `VERIFY_FAULT=<name>` and `VERIFY_EVIDENCE_DIR` set to a scratch folder, never `evidence/`. Each must give `FAIL` on its named checks.
6. A run of uncommitted code is kept but does not count. Say so when reporting it.
7. Report the run folder, the result per check, skips, and the control outcomes. Do not judge CAM cases here.
