# test-writer memory

Seeded 2026-12-08 from the earlier work on `test/verification-infra`.

- Reviews by mutation found real defects in nearly every module written so far (core, media, media_live, platform_flow, roll-up, device_admin). Write every check expecting a reviewer to mutate the product. (inventory "Lessons")
- In device_admin (S8d), mutated products still passed D02, D12 and D16 until the checks asserted exact values. Assert exact status codes, audit fields, counts and event order the contract names, not only success. (plan W38)
- Go tests skip silently when PostgreSQL, MediaMTX or FFmpeg is missing. Run with `-v`/`-json` and report every skip. (inventory "Lessons")
- A second run started while one was going held a port and blocked it. Never start a run while another is going, unless the leaves are independent with their own ports and database. (status notes, S8c)
- The existing Go tests need `TMPDIR` without a symlink: `TMPDIR=$(cd "$TMPDIR" && pwd -P)`. (test_status "How to run")
- Gap checks that record `BLOCKED` (G2 to G4 earlier) do not count as complete; an expected gap must record a `FAIL` with the reason "known gap". (spec 10.2)
- One leaf = one input and one expected outcome. Table-driven checks must record each input as its own result. (spec VVR-GOAL-001)
- Output saved as `.txt`; `*.log` is ignored by git. Redact secrets before saving; register test secrets in the Vault so D14-style searches can find leaks. (rules)
- 2026-12-08: the owner chose a UVM-style component model with a factory (spec VVR-MOD-040 to 049, skill `uvm-component`). In the earlier code the same ideas exist by hand: `core.Scoreboard` is the scoreboard; the media module's `catalog` and `terminator` stand-ins implement product interfaces; fault controls are `if fault == ...` branches read from `VERIFY_FAULT`. New code turns those into registered components and overrides.
- [Hook blocks git words](hook_blocks_git_words.md) — the git guard refuses any Bash text naming branch joining, even read-only; use record.json / Write tool
