# VVR migration continuity note

This file supplements the published VVR materials without changing their status or content. The source set was taken from `rupesh007/techmind_project_docker_space`, branch `vvr/nex-vv-audit-001`, commit `a9353a2479f945165e92bc0d542f024af7d70c97`, also identified by tag `nex-camera-baseline-vvr-a9353a2`.

`NEX-VVR-SPEC-001.md` remains revision 0.4 **DRAFT — not approved** and carries 453 proposed leaves. Neither the published Claude prompt nor the Codex review prompt is itself a completed review. The source ref snapshot contains no `vvr/nex-vvr-spec-002` or `vvr/nex-vvr-spec-003` result branch; the SPEC-002 prompt and its report/branch status remain unresolved as described by the draft. No VVR leaf or product qualification result is promoted by this migration.

The VVR branch is a divergent published collateral baseline: the source repository's current `main`, extraction publication, and component-reconciliation publication do not contain the VVR spec/workspace paths. This migration retains the pinned VVR branch content alongside the already-extracted camera specifications and product implementation; it does not merge the VVR branch or change the default branch.

The tracked `verification_workspace/` scaffold is included. Its tracked files refer to local state/evidence files which were intentionally ignored by Git and were absent from the source worktree inspected for this task. The source README also points to a separate `nexsutra_verification` checkout and `test/verification-infra`; no such local checkout or source-repository branch was present, and GitHub did not resolve the named repository. The README in `verification/` is documentation only: the VVR runner, modules, UVM implementation, and prior run records are not included. Recover those assets from an owner-confirmed, pinned, accessible source before starting VVR runs.

Mechanical workspace path adaptations are listed in the migration evidence ledger. The draft specification, historical reports, and prompts are preserved byte-for-byte because their old paths describe their source baseline. No hook, agent, skill, or verification code was executed during inspection.
