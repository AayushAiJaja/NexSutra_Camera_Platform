# Runs and evidence

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

- One run at a time, except independent leaves (at most two, each with its own ports, database and evidence folder). Earlier, a run started while another was going held the port and blocked it.
- Run through `../verification/run.sh` (skill `run-module`). Commands and tool locations: `test_status.md` "How to run".
- Run Go checks with `-v` or `-json` and look for skips: they skip silently when PostgreSQL, MediaMTX or FFmpeg is missing.
- Each run writes `evidence/<module>/<run>/`: exact command, exit code, commit, worktree state, tool versions, environment, output. Never edit or delete evidence. Save output as `.txt`. Redact passwords, tokens, keys and signed URLs before saving.
- Fault controls (`VERIFY_FAULT=<name>`) write to a scratch folder, never to `evidence/`.
- Results across modules come only from the roll-up (skill `rollup`), on a clean tree at a recorded commit. Runs of uncommitted code are kept but never counted.
- Results made on `test/verification-infra` (product `c5dc51c`) count only after a rerun here at the baseline.
- If something needed is missing, the result is `BLOCKED`, naming what is missing. Do not install tools or start services unless the owner asks.
- Never stop the owner's own MediaMTX container. The media stand picks free ports; only `127.0.0.1:18080` is fixed.
