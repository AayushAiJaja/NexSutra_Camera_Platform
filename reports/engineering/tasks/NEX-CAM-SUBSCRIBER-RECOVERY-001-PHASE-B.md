# NEX-CAM-SUBSCRIBER-RECOVERY-001 — Phase B

**Disposition: BLOCKED / NOT QUALIFIED.** Static topology checks pass. Two B1 startup attempts were stopped and cleaned up before Authentik provisioning or the backend acceptance oracle could run. A third launch was not started because the fresh host preflight showed insufficient resource margin. B1 remains authorized without host trust changes; B2 and B3 were not run. No host Keychain changes or owner manual test are claimed.

## Authorization and exact baseline

- Accountable owner: Rupesh Basnet; risk: HIGH; authorization expiry: `2026-12-15T22:00:00Z`.
- Instruction commit: `e96177a2e344a414b6daac43a5a8ce32e0473310`.
- Runtime-gates authorization commit: `8e3f293ef953a301917dd35aefe8fa1d696ffcbf`.
- Product baseline: `v0.1.0-engineering.1` at `099d0828f252b6aba60d37204c8ba69734218da8`.
- Phase A parent: `10ffa893cfaed1c2c309c6d133edff337b3f8e9a`.
- NEAF: `v0.1.0-operational.2` at `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`.
- Execution branch: `codex/nex-cam-subscriber-recovery-phase-b`.
- Intended stacked draft PR base: `codex/nex-cam-subscriber-recovery-001`.

The authorization and task expiry/risk conditions were verified. This report follows the pinned NEAF lifecycle and applies the Docker, Linux, secure engineering, architecture, verification and recovery guidance. The historical RTSP publisher, broad legacy subscriber runner and ACS integration remain excluded.

## Implementation

- Added `compose.manual-subscriber.yml` with an explicit 15-service runtime allowlist, isolated internal networks, per-run labels, and only loopback HTTPS/ICE publications. The historical virtual-camera services and broad acceptance runners remain inactive/excluded; `VIRTUAL_CAMERA_LAB_URL` is empty.
- The two mock-SDK camera agents use the already approved `acceptance` Dockerfile target, which supplies the synthetic H.264 encoder. The default production target remains unchanged and FFmpeg is not introduced into it.
- Added TLS edges for subscriber HTTPS, Authentik HTTPS, and MediaMTX WebRTC HTTPS. Authentik's internal gateway and host mapping use the same approved `18444` port used by the issuer URL.
- Added `scripts/run-camera-subscriber-lab.py` with `prepare`, `up`, `status` and `down`. It generates synthetic secrets and a per-run two-day CA/leaf set in private task-owned storage; requires a clean source tree and exact source commit before preparation/building; validates the rendered service closure, forbidden services, loopback bindings, internal networks, labels, certificate names and ownership before cleanup; serializes image builds; and cleans up task-owned resources after partial startup failure.
- Updated provisioning for two independent mock-SDK camera identities and manual mode without provisioning extra acceptance identities. Fixed the active Compose source paths after the authorized portal reorganization.
- Updated the dashboard's HTTPS API origin to same-origin, and added the authenticated claim flow using the current BFF route and CSRF token. The one-time proof clears after success, error or logout. This is limited to the UI mismatch authorized by the Phase A report.
- Added focused policy tests and a manual Chrome guide in `simulators/mobile-client/README.md`.

No product service/API authentication, ownership, grant, or historical RTSP publishing behavior was weakened. No physical camera, ACS, production identity, or real media input is used.

## Verification results

| Check | Result | Evidence / limitation |
|---|---|---|
| Authorization and execution lineage | PASS | The exact runtime-gates authorization commit `8e3f293…` was fetched and verified from `docs/nex-cam-subscriber-runtime-gates`; the existing Phase B branch remains `codex/nex-cam-subscriber-recovery-phase-b`, rooted at the previously authorized instruction commit `e96177a…`. |
| Helper policy unit tests | PASS | `python3 scripts/test_run_camera_subscriber_lab.py`: 12 tests passed, including fail-closed public-bind, management-port, RTSP adapter, forbidden-service, production image-target rejection, dirty-source rejection, secret redaction, Docker subnet overlap, and prepare cleanup cases. |
| Python syntax | PASS | `python3 -m py_compile` on helper, focused tests, provisioner and subscriber test module. |
| Subscriber JavaScript syntax | PASS | `node --check simulators/mobile-client/app.js`. |
| Whitespace/error check | PASS | `git diff --cached --check` against the staged report/evidence and `git diff --check` for the implementation commit. |
| Compose rendered service closure and exposure policy | PASS | Source commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`; rendered model SHA-256 `5bce90c63c16916f54e3c14c0f87e72926eea707c3f118bd0a08402ae2aa6bf7`. Sanitized evidence is `reports/engineering/tasks/evidence/NEX-CAM-SUBSCRIBER-RECOVERY-001/phase-b-compose-security.json`. It validates exactly 15 approved services, no forbidden active/profile services, internal networks, empty VirtualCamera adapter, and host-to-container bindings `127.0.0.1:18443 -> 443/tcp` (subscriber), `127.0.0.1:18444 -> 18444/tcp` (Authentik), `127.0.0.1:18445 -> 443/tcp` (MediaMTX edge), `127.0.0.1:18189 -> 18189/tcp+udp` (WebRTC ICE). |
| Certificate generation and hostname/issuer validation | PASS | `prepare` generated the private CA and leaf set and validated hostnames and chain for source commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`. CA SHA-256: `01e6c084d7d0a2f495fb6cd8397068e23cbac458721666b051beb39e5450597a`. This CA is not trusted and is not included in the repository. The private key and full Compose render are not published. |
| Browser claim UI test | BLOCKED | `python3 simulators/mobile-client/test_simulator.py claim` cannot run because Python Playwright is unavailable in the system and pre-existing browser virtual environments. The test now covers successful claim submission, denial, proof clearing after either outcome, and logout clearing, but those assertions remain unexecuted. |
| Go regression tests | NOT RUN | Go toolchain is not installed (`go` unavailable). No Go source was modified. |
| B1 backend runtime | BLOCKED | Two infrastructure startup attempts failed before provisioning/agents and were safely cleaned up. A third attempt was stopped at preflight because swap free had fallen to 483.25 MiB and memory pressure showed 33% free. No third runtime launch, provisioning or backend oracle ran. No host trust change was made. |
| Chrome HTTPS/WebRTC runtime | NOT RUN | B3 host trust changes and owner Chrome journey are explicitly deferred by the runtime-gates authorization. No TLS bypass is allowed. |
| Authentik login, camera claim, independent publishing, decoded H.264 frames, grant renewal, cross-tenant denial, revocation and cleanup | NOT RUN | Require the blocked runtime and must be repeated against the final committed source/image. |
| Owner manual journey | NOT RUN | No manual owner testing is claimed. |

The first in-sandbox `prepare` attempt was blocked by sandbox network-bind permissions (not evidence of an occupied host port). Authorized non-container renders passed outside the sandbox. The source guards reject dirty trees or a changed HEAD before preparation/building. Temporary CAs are not trusted and are not included in the repository.

### B1 startup attempts and resource measurements

| Attempt | Source / project | Result | Resource and cleanup evidence |
|---|---|---|---|
| 1 — FAIL | `9f2566d2858618f6fb9f9359aa8e262bd080c93a` / `subpilot-d1d424a3ea` | Compose infrastructure `up --wait` exited 1 after partial startup. The first helper suppressed Compose diagnostics, so the exact cause is unknown. Docker events showed `camera-platform` exited 1 four times before a later health check passed; no provisioner or agents ran. | 29 samples over 200.8 seconds: minimum disk free 10,367,963,136 bytes; host memory pressure minimum 31% free; swap free minimum 796.25 MiB; peak Docker container memory total about 1,109.7 MiB; aggregate Docker-related process CPU peak 578.9% (host process aggregate peak 639.2%). Helper cleanup verified no task-owned resources remained. |
| 2 — FAIL | `46ccf73a0bf5f3c573b02a6e764dfbfd521c3ff0` / `subpilot-6ac22b0390` | Compose failed creating `camera-control`: `invalid pool request: Pool overlaps with other one on this address space`. The selected `172.30.240.0/24` was within the Docker daemon’s broader 172.16/12 automatic allocation range. Failure occurred before provisioning or agent startup. | 9 samples over 57.6 seconds: minimum disk free 9,925,992,448 bytes; host memory pressure minimum 32% free; swap free minimum 805.44 MiB; aggregate host process CPU peak 663.7%, Docker-related process CPU peak 585.4%. No task containers, networks or volumes remained on readback; only the pre-existing Ollama container remained running. Built task image/cache layers were retained; no prune was run. |
| 3 — BLOCKED | `a036ba46bf2179b39063d2979e937194e76a4f41` / `subpilot-8ddc2b7347` | No build or runtime launch was attempted. The fresh resource preflight did not support a safe additional startup, so the run was stopped before the backend checks. | At 2026-12-14 19:38:41 +0200: 9.2 GiB disk free, 33% host memory pressure free, 483.25 MiB swap free; Docker Desktop has 4,108,632,064 bytes (3.826 GiB) and 8 CPUs. The prepared run was removed through the task helper; no task containers, networks or volumes remained and private inputs were removed. |

The second failure root cause was reviewed independently. The task helper now selects the checked `10.253.240.0/24`–`10.253.254.0/24` range, outside the observed Docker default pool, while still rejecting overlaps against currently allocated Docker networks. Regression coverage models the reported `172.30.0.0/16` pool. The Docker Engine reported `DefaultAddressPools: null`; this evidence does not claim safety against arbitrary custom daemon pools that include `10.253/16`.

Sanitized per-attempt measurements and cleanup receipts are recorded in [B1 runtime attempt evidence](evidence/NEX-CAM-SUBSCRIBER-RECOVERY-001/b1-runtime-attempts.json).

## Resource preflight

At 2026-12-14 19:38:41 +0200, immediately before the proposed third B1 launch, host preflight measured 9.2 GiB disk free, 8 GiB physical memory, 8 CPUs, memory pressure free at 33%, and 483.25 MiB swap free (6,684.75 MiB used of 7,168 MiB). Docker Desktop 29.6.2 is aarch64 with 8 CPUs and 4,108,632,064 bytes (3.826 GiB) memory; `DefaultAddressPools` was null. Only the pre-existing `ollama` container was active. The previous failed startup reached about 1.11 GiB container memory and 578.9% aggregate Docker process CPU. No third launch was attempted. The prepared, unstarted run was removed using the task helper; cleanup reported no remaining containers, networks or volumes and removed private inputs. B1 needs a better-resourced host or a later fresh preflight with adequate headroom; exact minimum hardware requirements are not inferred from these failed attempts. B2 remains gated on B1 success and its own resource assessment. No global prune was run; cached build images/layers remain.

## Chrome trust gate and operator instructions

The lab uses strict certificates for `subscriber.test`, `authentik.test`, and `mediamtx.test`. B1 backend verification uses the run CA explicitly inside the approved verification paths and makes no macOS trust changes. B3 host Chrome trust changes and the owner Chrome journey are deferred by the runtime-gates authorization. The System Keychain, global DNS changes and TLS-warning bypasses remain prohibited.

The README retains the exact future Chrome steps, but they are not part of B1. B2 requires a disposable browser trust environment and passes its own resource gate; B3 remains deferred.

## Independent reviews

- **Architecture/security:** The independent architecture/security review of the B1 follow-up passed. It confirmed the resource stop is consistent with the measured decline and prior observed startup footprint, while avoiding a fabricated universal threshold. It also checked task-only cleanup, retained Ollama/cache distinction, no trust changes or prune, and the limitation that custom Docker pools containing 10.253/16 were not tested. No runtime qualification is inferred.
- **Verification:** The independent verification review confirmed attempts 1/2 are failures, attempt 3 is blocked before launch, source identities and sample totals match, and B1/B2/B3 remain unqualified or deferred. It found and the report/evidence now corrects the Docker memory byte transcription and explicit attempt status labels. No backend runtime PASS is claimed.

## Open blockers and qualification

1. B1 backend readiness and acceptance have not passed. Two infrastructure startups failed before provisioning/agents; the corrected subnet is covered by regression tests, but another runtime attempt is blocked by current Mac resource pressure. A better-resourced host or a fresh preflight showing materially improved headroom is required.
2. Focused Playwright is unavailable in this environment; browser claim regression and all browser/media/security runtime acceptance cases remain BLOCKED or NOT RUN. Go tests were not run because no Go source changed and the toolchain is unavailable.
3. Independent architecture/security and verification reviews passed their bounded static scope and reviewed the subnet correction. Their PASS does not qualify backend runtime behavior.

Publication of this work, if completed as a draft PR, does not qualify the subscriber lab or authorize merge. OBL-005, G3-BLOCK-001 and RUNTIME-INPUTS-001 remain open. No merge, deployment, hosted CI, or pilot qualification is authorized.
