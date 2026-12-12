---
name: fetch-leaf
description: Bring a leaf tagged IMPORT, SPLIT, MERGE or EXTEND in NEX-VVR-SPEC-001 section 10.2 in from the earlier verification branch test/verification-infra, instead of writing it again. Use when starting any such leaf or fetching a part (core, rig, stand-in) it needs.
---

# Fetch a leaf from test/verification-infra

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. Find the leaf in `../docs/vvr/NEX-VVR-SPEC-001.md` section 10.2: its tag, the existing check IDs in "From", and the parts it needs.
2. Have `contract-mapper` confirm the tag against the code (log a `W` row). If the tag is wrong, correct it in the spec with the reason, and log it.
3. Check what is already here: `git ls-files ../verification/`. Fetch only what is missing, and only as far as this leaf needs (VVR-GOAL-006).
4. Fetch from the branch, unchanged: `git checkout test/verification-infra -- ../verification/<part>` (the branch is local to this repository), or read first with `git show test/verification-infra:verification/<file>`. The earlier worktree's uncommitted changes (for example in `core/record.go`) are not on the branch: never copy them without telling the owner.
5. Settle the review debt listed for the part in section 10.2 (fixes never re-reviewed, weak tests): have `test-reviewer` review it, and record the outcome.
6. By tag:
   - `IMPORT`: nothing to change. Keep the check ID as an alias of the leaf ID.
   - `SPLIT`: record each input as its own check result; keep the test logic.
   - `MERGE`: keep the check at the platform's boundary as the leaf; keep the other as supporting evidence.
   - `EXTEND`: add only the missing input, through `test-writer`, reviewed by `test-reviewer`.
7. Show its fault control fails it, run it at the baseline (skill `run-module`), and record the result (skill `record-result`).
8. Do not commit unless the owner asks. When asked, fetched code goes in its own commit, separate from the framework initialization commit.
