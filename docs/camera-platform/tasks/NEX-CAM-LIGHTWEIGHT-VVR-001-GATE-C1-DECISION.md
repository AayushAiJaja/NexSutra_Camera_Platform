# NEX-CAM-LIGHTWEIGHT-VVR-001 — Gate C1 smoke-test decision

**Status: PROPOSED — NOT AUTHORIZED.** The owner must explicitly approve D-C1 before any compilation or Go test. Created 2026-12-14 on PR13 exact evidence head `d3d7b1ac5440a3e23a94735320ecb40d7774c5f1`. Risk LOW proposed; existing absolute expiry `2026-12-15T22:00:00Z`; no extension. PR13 remains draft and unmerged, and source baseline `099d0828f252b6aba60d37204c8ba69734218da8` remains unchanged. NEAF `v0.1.0-operational.2`.

## Gate B verified checkpoint

Approved D-B1 archive `go1.27.5.darwin-arm64.tar.gz`, expected/observed SHA256 `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0`; isolated Go 1.27.5 darwin/arm64 under `/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go`. Gate B resource evidence reports after 9,346,832 KiB free disk, 37% memory-pressure free and 344,824 KiB task-owned footprint. Swap/process enumeration denied; module cache completeness not proven. No Go compilation or test run yet.

## Proposed exact action: single smoke only

Run one `internal/domain` test `^TestEntityIdentifierIsSourceScoped$` with Go 1.27.5, serial compilation and offline resolution. This test and direct package imports were inspected as standard-library only, but the Go command still compiles the package and may build additional package files. No expansion to other packages or tests without separate approval.

Before starting, validate exact execution branch remains clean, and product baseline/tests are unchanged. Recheck exact Go executable/hash/version and task-owned paths. Set `GOENV=off GOWORK=off GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOROOT=/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go GOMODCACHE=/private/tmp/nex-cam-lightweight-vvr-001/gomod GOCACHE=/private/tmp/nex-cam-lightweight-vvr-001/gocache GOMAXPROCS=2`. Restrict task-owned go module/build cache combined footprint to 512 MiB; no module download or any network. No `go.mod` or `go.sum` edits.

Run exact command `/private/tmp/nex-cam-lightweight-vvr-001/toolchain/go/bin/go test -p=1 -count=1 -timeout=90s -run '^TestEntityIdentifierIsSourceScoped$' ./internal/domain`. Wrap whole command, including compilation, in 120-second wall limit. **Do not use the prior `subprocess.run(timeout=120)` wrapper unmodified** because it cannot guarantee child-process cleanup. Use a task-owned new process session/group (`subprocess.Popen(..., start_new_session=True)` on macOS), `communicate(timeout=120)`; on timeout signal that exact process group SIGTERM, wait up to 5s, then SIGKILL surviving members of *that group only*, wait/reap, verify no task-owned descendants remain. Never kill unrelated processes. Avoid process-group ID reuse: signal only while original group leader is still alive or record a safe stable group identity; if verification or targeted cleanup cannot be performed under host permissions, stop and label cleanup INCONCLUSIVE. Review wrapper's error/exception paths and absence of shell injection before use. Resource watcher must sample disk/memory throughout the command; if lower limits reached stop and apply same scoped cleanup. Any unavailable monitoring or cleanup guarantees require stopping before execution rather than assuming success.

## Resource gates

Start only with >= 8 GiB free disk (>= 8,388,608 KiB) and >= 35% free memory pressure. Stop if disk <5 GiB free (<5,242,880 KiB), memory-pressure free <30%, cache >512 MiB, unexpected child/external service/network, unapproved module need, or task expiry. Existing swap/proc readbacks were denied; record this as observability limitation and do not claim swap or process-wide assurances. Stop if observable resource pressure is inexplicable. Preserve pre/during/post resource data and exact test stdout/stderr/exit/timeout. Do not start Docker or subscriber B1/B2/B3.

## Gate C1 outcome and next boundary

Deliver append-only Gate C1 evidence and continuation report in same draft PR13 with test command, revision, Go version, verified dependencies, timings, resource peaks, any failures/skips/blocked paths and targeted descendant cleanup verification. Require independent review. Gate C1 PASS only if the single test completes with exit 0 and resource/cleanup conditions pass; failures cannot be recast as infrastructure successes. Stop before Gate C2 or module downloads, new tests, code fixes, service runs, CI or merge. No product qualification.

Owner choice: **D-C1** approve the above exact bounded smoke with process-group cleanup under LOW risk through `2026-12-15T22:00:00Z`, or **D-C2** defer. Publication does not constitute execution approval.
