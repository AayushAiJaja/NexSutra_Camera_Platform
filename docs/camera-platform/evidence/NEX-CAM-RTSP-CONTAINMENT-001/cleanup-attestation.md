# Cleanup attestation

- Go verification used ephemeral ARM64 containers with `--rm`; no test container was retained.
- The standalone Python tests used temporary directories and marker files registered for cleanup. The Mac publisher test subprocess completed or was terminated and reaped within the test.
- No MediaMTX, camera platform, virtual-camera-lab, or acceptance environment was started. No network, named volume, or task-owned image was created.
- The unrelated pre-existing `ollama` container was observed and left unchanged.
- Post-test Docker inventory contained no task-owned container. No hosted CI job was enabled or dispatched.

The environment had approximately 25 GiB free disk before checks. Docker Desktop exposed an ARM64 VM with 8 CPUs and about 4.1 GiB RAM; Go checks were limited to 1 CPU and 1536 MiB. Host swap availability was approximately 1.2 GiB at the measured preflight. Resource intensive runtime acceptance was intentionally not attempted.
