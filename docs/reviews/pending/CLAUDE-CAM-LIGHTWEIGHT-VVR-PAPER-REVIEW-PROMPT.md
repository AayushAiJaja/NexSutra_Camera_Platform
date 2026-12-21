# Claude prompt: paper review of the camera lightweight verification report (PR #13)

Repository: rupesh007/NexSutra_Camera_Platform
Task (proposed): NEX-CAM-LIGHTWEIGHT-VVR-001-PAPER-REVIEW
Subject: draft PR #13, branch `codex/nex-cam-lightweight-vvr-001`, head `4514b3635998c405079869fbc95b0a49e6573b0c`.
Product baseline `v0.1.0-engineering.1` / `099d0828f252b6aba60d37204c8ba69734218da8` (`main`). NEAF pin `v0.1.0-operational.2` / `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
This prompt is not an execution grant, an independent review or an acceptance.

## Role and limits
You support the appointed reviewer under their supervision. The report was produced by Codex. Treat its claims as hypotheses. This is a **paper review**: do not run Go, Python tests, Docker, the runner or any service, do not install anything, and do not change the PR or the product.

## Preflight
Fetch refs. Verify the PR head and the baseline commit. Report any difference; work from the pinned commits.

## Read (top files first)
`reports/engineering/tasks/NEX-CAM-LIGHTWEIGHT-VVR-001.md` (disposition "PARTIAL / NOT QUALIFIED"), `...-RUNNER-FIX.md`, the Gate C3 resume report, `docs/camera-platform/verification/LIGHTWEIGHT-VERIFICATION-PLAN.md`, `lightweight-test-inventory.json`, and the owner decision records under `docs/camera-platform/tasks/NEX-CAM-LIGHTWEIGHT-VVR-001-*`.

## Questions
1. **Is the disposition honest?** The report says 283 Go test functions and 17 Python files (284 test-named definitions); four Python suites passed (32 tests); 282 Go tests blocked because Go 1.26.0 is missing; one MediaMTX test excluded. Check each number against the inventory and the evidence files. Mark VERIFIED ON PAPER, REPORTED ONLY or CONTRADICTED.
2. **What is the real coverage?** Of the 182 "priority" Go tests (credentials and connectivity 57, subscriber identity 19, ownership 7, media and API grants 27, device-agent signaling and recovery 72), none has run. State what is therefore not known about security-relevant behavior.
3. **Gate logic.** Do Gate A, B, C1, C2 and C3 and the runner v1 to v2 correction fit together? Was a threshold or policy changed to get a result? (The report says no; check.)
4. **Resource claims.** The report cites an 8 GiB host, about 9 GiB free disk, 33 to 36 percent free memory. Check that the stop conditions match the recorded measurements.
5. **Authorization chain.** For each gate, is the owner approval recorded, within its expiry and risk level (LOW)?
6. **Smallest path forward.** What must exist (Go toolchain, offline module cache, a better-resourced host) before the 282 blocked tests can run, and who decides?

## Output (`CAM-LIGHTWEIGHT-VVR-PAPER-REVIEW.md`)
Answers with evidence (path, line, commit), confidence (verified / reported / inferred), findings with severity, and a plain-language summary a beginner can follow.

## Open items (do not block)
Anything you cannot establish on paper goes in `OPEN-ITEMS.md`: what is missing, who can resolve it, when or on what trigger, and a suggested disposition (close with follow-up, defer, keep open). Execution of the blocked tests is recorded there with the trigger "after the framework and the dedicated test branch are operational and the owner authorizes a run". Do not close anything on anyone's behalf.

## Stop
Return the memo to the appointed reviewer. Do not post to GitHub, edit the repository, approve, merge or run anything.
