# NEX-CAM-SUBSCRIBER-RECOVERY-001 — Phase B

**Disposition: BLOCKED / NOT QUALIFIED.** The repeatable lab implementation and static topology checks are prepared. Runtime qualification has not started: the owner decision required to trust the run-specific HTTPS CA in Chrome is pending, and this work will not alter Keychain trust without explicit approval. No containers were started, and no owner manual test is claimed.

## Authorization and exact baseline

- Accountable owner: Rupesh Basnet; risk: HIGH; authorization expiry: `2026-12-15T22:00:00Z`.
- Instruction commit: `e96177a2e344a414b6daac43a5a8ce32e0473310`.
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
| Exact authorization commit, branch and baseline | PASS | Exact instruction commit is the execution branch base; branch remains `codex/nex-cam-subscriber-recovery-phase-b`. |
| Helper policy unit tests | PASS | `python3 scripts/test_run_camera_subscriber_lab.py`: 10 tests passed, including fail-closed public-bind, management-port, RTSP adapter, forbidden-service, production image-target rejection, dirty-source rejection, and prepare cleanup cases. |
| Python syntax | PASS | `python3 -m py_compile` on helper, focused tests, provisioner and subscriber test module. |
| Subscriber JavaScript syntax | PASS | `node --check simulators/mobile-client/app.js`. |
| Whitespace/error check | PASS | `git diff --cached --check` against the staged report/evidence and `git diff --check` for the implementation commit. |
| Compose rendered service closure and exposure policy | PASS | Source commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`; rendered model SHA-256 `5bce90c63c16916f54e3c14c0f87e72926eea707c3f118bd0a08402ae2aa6bf7`. Sanitized evidence is `reports/engineering/tasks/evidence/NEX-CAM-SUBSCRIBER-RECOVERY-001/phase-b-compose-security.json`. It validates exactly 15 approved services, no forbidden active/profile services, internal networks, empty VirtualCamera adapter, and host-to-container bindings `127.0.0.1:18443 -> 443/tcp` (subscriber), `127.0.0.1:18444 -> 18444/tcp` (Authentik), `127.0.0.1:18445 -> 443/tcp` (MediaMTX edge), `127.0.0.1:18189 -> 18189/tcp+udp` (WebRTC ICE). |
| Certificate generation and hostname/issuer validation | PASS | `prepare` generated the private CA and leaf set and validated hostnames and chain for source commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`. CA SHA-256: `01e6c084d7d0a2f495fb6cd8397068e23cbac458721666b051beb39e5450597a`. This CA is not trusted and is not included in the repository. The private key and full Compose render are not published. |
| Browser claim UI test | BLOCKED | `python3 simulators/mobile-client/test_simulator.py claim` cannot run because Python Playwright is unavailable in the system and pre-existing browser virtual environments. The test now covers successful claim submission, denial, proof clearing after either outcome, and logout clearing, but those assertions remain unexecuted. |
| Go regression tests | NOT RUN | Go toolchain is not installed (`go` unavailable). No Go source was modified. |
| Chrome HTTPS/WebRTC runtime | NOT RUN | Runtime remains stopped pending owner direction on trusting only the generated run CA in the macOS login Keychain. No TLS bypass is allowed. |
| Authentik login, camera claim, independent publishing, decoded H.264 frames, grant renewal, cross-tenant denial, revocation and cleanup | NOT RUN | Require the blocked runtime and must be repeated against the final committed source/image. |
| Owner manual journey | NOT RUN | No manual owner testing is claimed. |

The first in-sandbox `prepare` attempt was blocked by sandbox network-bind permissions (not evidence of an occupied host port). Multiple authorized non-container `prepare` runs passed outside the sandbox. The final render was generated only after clean source commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`; helper source guards now reject dirty trees or a changed HEAD before preparation/building. The render validated configuration only; it did not build images or start containers. The temporary CA is not trusted and is not included in the repository.

## Resource preflight

The most recent host preflight showed 10 GiB available on the host volume, 8 GiB host memory, and Docker Desktop configured with 8 CPUs and about 3.8 GiB guest memory. Existing cached service images are available; no prune was run. Docker showed only the pre-existing `ollama` container. Resource usage is adequate for a bounded sequential runtime attempt, subject to a fresh check immediately before any build/start. No lab containers or persistent runtime volumes have been created.

## Chrome trust gate and operator instructions

The lab uses strict certificates for `subscriber.test`, `authentik.test`, and `mediamtx.test`. Chrome requires the generated CA to be trusted. The spec forbids global trust changes, and independent architecture/security review blocks runtime until the owner approves a bounded trust method. A requested option is temporary trust of only this run's two-day CA in the macOS **login** Keychain, followed by removal of the exact CA by its unique label during cleanup. The System Keychain, global DNS and TLS validation bypasses are prohibited. No trust change has been made.

If the owner approves that method, the README gives the exact `prepare`, trust, `up`, Chrome resolver-rule, login/claim/play, negative-check, `status`, and `down` commands. It directs users to verify the printed SHA-256 fingerprint, use a fresh Chrome profile, and remove only the run-specific CA. If the owner declines, the lab remains blocked pending another security-reviewed browser trust path.

## Independent reviews

- **Architecture/security:** Final independent design review passed the service allowlist/dependency closure, internal networks, loopback-only host bindings, TLS names/origins, ownership checks, cleanup behavior, secret boundaries, and claim flow. It confirmed the Authentik gateway listens on container port `18444` and the `127.0.0.1:18444 -> container:18444` mapping is correct; an earlier contrary finding was retracted after rereading the current config. The review still blocks Chrome/runtime until the owner decides the run-specific CA trust method.
- **Verification:** Independent verification review confirms that BLOCKED / NOT QUALIFIED is the correct disposition while live runtime acceptance is NOT RUN. The clean-source guard, source SHA/model digest, README phase wording, and claim success/denial/logout proof-clearing assertions were verified by review. Source-bound evidence was regenerated after implementation commit `120029a271cd6e7bc8ea5e768fc301551f8b3674`; staged-tree whitespace validation passed. Browser execution remains blocked by missing Playwright.

## Open blockers and qualification

1. Owner decision on temporary, per-run CA trust in the login Keychain (or another approved method) is required before Chrome runtime.
2. Focused Playwright is unavailable in this environment; the browser claim regression and all browser/media/security runtime acceptance cases remain BLOCKED or NOT RUN. Go tests were not run because no Go source changed and the toolchain is unavailable.
3. Independent architecture/security and verification reviews passed their bounded static scope. Their PASS does not qualify runtime behavior or resolve the owner trust decision.

Publication of this work, if completed as a draft PR, does not qualify the subscriber lab or authorize merge. OBL-005, G3-BLOCK-001 and RUNTIME-INPUTS-001 remain open. No merge, deployment, hosted CI, or pilot qualification is authorized.
