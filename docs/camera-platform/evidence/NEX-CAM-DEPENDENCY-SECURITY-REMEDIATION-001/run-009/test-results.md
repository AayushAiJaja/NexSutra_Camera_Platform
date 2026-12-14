# Run 009 verification results

- `go mod verify`: PASS, all modules verified.
- Serial Linux ARM64 Go suite, `-p 1 -parallel 1 -count=1 ./...`: PASS, exit 0. Full output is in [run-008/go-test-all-linux-arm64-internal-net.log](../run-008/go-test-all-linux-arm64-internal-net.log); this is the final Go source/dependency tree, unchanged since that successful run.
- Python camera tests after the serial-build harness correction: PASS, 15 tests, exit 0.
- Focused acceptance-runner tests after the serial-build harness correction: PASS, 13 tests, exit 0.
- `git diff --check`: PASS.
- Camera-agent image-boundary mutation test is included in the 15 Python camera tests; it verifies the default image excludes FFmpeg and the acceptance target includes it.
- Rebuilt `Dockerfile.camera-talkback-lab` `test` image suite: PASS, `ok isp_management_abstraction/internal/camera/talkback 0.017s`, exit 0. Container used Linux ARM64, no network, read-only root, 1 CPU/1 GiB memory and bounded executable tmpfs. The captured stdout and exit code are in [talkback-container-test.log](talkback-container-test.log) and [talkback-container-test.exit-code](talkback-container-test.exit-code).
- Full two-camera Phase B runtime: PASS. See [phase-b-runtime-final/full-acceptance.json](phase-b-runtime-final/full-acceptance.json), [cleanup.json](phase-b-runtime-final/cleanup.json), and [compose-security.json](phase-b-runtime-final/compose-security.json).

## Runtime harness attempts

- `phase-b-runtime/`: invalid invocation; a relative evidence bind path caused Compose config validation to fail before services started. This is not an acceptance result.
- `phase-b-runtime-attempt-002/`: interrupted before service startup after Compose began parallel multi-service builds; harness cleanup removed temporary credentials and left no project resources.
- `phase-b-runtime-attempt-003/` and `phase-b-runtime-attempt-004/`: interrupted before service startup after `COMPOSE_PARALLEL_LIMIT=1` and Compose global `--parallel 1` did not serialize Buildx's multi-service Bake graph. Cleanup was verified for each project.
- After a narrowly scoped runner correction to build each declared service separately, the 13 focused tests and 15 camera tests passed and `phase-b-runtime-final/` completed successfully. No acceptance criterion was relaxed.

## Scanner command correction

An initial exploratory Trivy command used `--ignore-unfixed`; its output was discarded and is not included as qualifying evidence. All run-009 qualifying scans use every severity and include unfixed findings. Trivy exits 0 on findings unless configured otherwise, so the JSON finding counts are the result oracle; actual scanner process exit codes are recorded separately.

An initial govulncheck attempt tried to execute a host Mach-O scanner binary inside Linux and failed with `exec format error`. No finding was inferred from that attempt. The pinned native ARM64 govulncheck executable then scanned each extracted ELF binary directly on the host; all six distinct Go executables completed with exit 0 and zero `finding` events.
