# NEX-CAM-SUBSCRIBER-RECOVERY-001 — Phase A discovery

**Disposition: Phase A discovery and reviews complete; published as draft PR #11. Phase B is not authorized or started.** The current repository contains the subscriber UI and most platform-side identity/media components, but does not contain a runnable, end-to-end secure manual browser lab. The smallest coherent recovery is to connect the existing UI and secure Authentik/BFF fixture to the accepted two-agent ODM-emulator path, then expose only the required TLS/media endpoints on loopback. Do not revive the historical VirtualCamera RTSP-publishing route: its publisher was contained under NEX-CAM-RTSP-CONTAINMENT-001.

This report records read-only inspection. No files were restored from the historical repository, no product configuration was changed, and no containers, image builds, runtime tests or Python suites were run.

## Authorization and immutable baselines

| Item | Verified value |
|---|---|
| Accountable owner / authorizer | Rupesh Basnet |
| Risk | LOW; read-only discovery and documentation-only publication |
| Authorization expiry | `2026-12-14T22:00:00Z` |
| Product repository | `rupesh007/NexSutra_Camera_Platform` |
| Product baseline | `v0.1.0-engineering.1`, `099d0828f252b6aba60d37204c8ba69734218da8` |
| Instruction branch / commit | `docs/nex-cam-subscriber-recovery-001` / `34800fec362a4273104d2b0b080a9734e76d0bd5` (parent is the exact product baseline) |
| Execution branch | `codex/nex-cam-subscriber-recovery-001`, created at the instruction commit |
| NEAF | `v0.1.0-operational.2`, `fe35da4d1180d7b1fb17bf0cec0f1dc025c41854`; clean detached read-only checkout |
| Historical repository | `rupesh007/techmind_project_docker_space`, inspected through a separate read-only clone; no source files copied |

Applicable NEAF requirements were checked in `AGENTS.md` and `docs/operations/ENGINEERING-TASK-LIFECYCLE.md`. The grant has a named owner, repository/baselines, bounded actions, risk, absolute expiry and phase closure. It closes after Phase A; Phase B needs fresh owner authorization. The relevant pinned skills applied were specification, architecture/design, Git isolation, secure engineering and software verification. NEAF is procedural guidance here, not executable enforcement.

## What exists in the product baseline

| Capability | Current paths/evidence | Discovery result |
|---|---|---|
| Browser subscriber UI | `simulators/mobile-client/{index.html,app.js,app.css}` | Available. The dashboard implements Authentik sign-in, session-subject matching, assignment loading, stream start, WHEP player creation, grant renewal, per-viewer stop and logout. It is a test UI, not production qualification. The UI obtains video-frame evidence from Playwright because the cross-origin player iframe cannot report decoded frames to the dashboard. |
| Subscriber identity/BFF | `internal/camera/identity/{http.go,oidc.go,config.go}`, `internal/camera/identity/postgresstore/`, `migrations/` | Secure OIDC/session code and persistent session store are present. Secure sessions are server-side, CSRF/origin checked and use fixed idle/absolute limits. Runtime requires explicit issuer, client, mappings, encryption key and database inputs. No local runtime credentials were used or inspected. |
| Ownership, API and media authorization | `internal/camera/api/`, ownership packages, `CAM-15`, `CAM-16`, `CAM-17`, `CAM-09` contracts | Camera listing and media/command routes use the authenticated principal and camera authorization checks. Device ownership/claim APIs and persistent ownership infrastructure exist. Secure assignment must be provisioned by the authorized claim flow; a demo mapping alone is not an ownership grant. |
| Secure subscriber Compose scaffold | `simulators/mobile-client/fixtures/compose.acceptance.yml`, `compose.odm.acceptance.yml`, `fixtures/acceptance/provision.py`, `identity_cases.py`, `authentik/subpilot-oidc.yaml` | Substantial pieces are present: Authentik, separate PostgreSQL stores, secure camera profile, internal networks, edge proxies, synthetic provisioning and an ODM overlay. The scaffold is acceptance-oriented, has no host-published manual browser entrypoint, and is not runnable as checked in without recovery/adaptation. |
| Accepted camera emulation | `docker-compose.odm-emu-acceptance.yml`, `scripts/run-camera-odm-emu-acceptance.py`, ODM acceptance code and run evidence | A current camera-only, two-agent mock-SDK topology and lifecycle runner exist. The accepted pilot-slice report says its run-003 topology had no Authentik/BFF subscriber profile and that the browser flow was not run. The separate `compose.odm.acceptance.yml` is a secure subscriber-stack overlay candidate but has the stale path dependencies listed below. |
| Legacy portal | `legacy_subscriber_portal/{camera_service.py,cameras.js,tests/test_cameras.py}` | Three optional legacy ACS-integration files remain under the authorized portal reorganization. They are not the current subscriber UI, do not provide the secure OIDC/BFF lab, and must not become a core camera dependency. The historical `TechMind_Subscriber_Portal.html` is not present at this path. |
| Current default camera Compose | `docker-compose.camera.yml`, `mediamtx.camera-only.yml` | Useful local camera services bind selected ports to loopback, but the default development/demo configuration is not the secure subscriber profile. The camera-only MediaMTX config is explicitly not for a public/pilot topology. It cannot substitute for the secure OIDC/ownership setup. |

The current acceptance overlay has concrete stale/missing dependencies: it binds/builds from `${SUBPILOT_REPO_ROOT}/isp_management_abstraction`, but this baseline has `go.mod`, `internal/` and Dockerfiles at repository root and no `isp_management_abstraction/` directory. The overlay also references absent `Dockerfile.acceptance-tests`, `fixtures/acceptance/Dockerfile.playwright`, `subscriber-edge.conf`, `mediamtx-edge.conf`, `authentik/gateway.conf.template`, and `fixtures/virtual-cameras.sim01.json`. Its profile has no loopback-published subscriber or Authentik edge for a host Chrome session. The SIM-01 Compose file and its MediaMTX/camera mapping files are also absent. These are static path findings only; no Compose validation or start was attempted.

## Historical subscriber implementation and evidence provenance

The historical record is useful as a recovery source, not as current-baseline qualification:

| Historical scope | Exact source/evidence identity | What the record supports / limitation |
|---|---|---|
| Initial OIDC subscriber login | Commit `c5dc51c1b2918278c567811c0d68de26193c42f2`, subject “subscriber login with oidc working” | Historical subscriber UI and identity integration existed. |
| Secure MediaMTX subscriber playback authorization | Commit `d418837bb9f418834128ff72ded2d21db03bd56a` | Historical authorization path was tightened; this is not evidence that the present migrated tree starts or passes. |
| SIM-01 single-subscriber acceptance | Commit `5af6006d18e05df69c5dcad7ac80aafb28cacdd2` (tree `4a204e37a5c70e3cb2821eae094da831e19d9c58`) | Commit records closure of SUB-PILOT-02A and includes the browser harness changes. It is not a standalone portable evidence bundle. |
| SIM-01 final integrated executable source | `c773eae0cdd5416230cefc3667125ae27bf1b65f` (tree `5f44ebd4cfc018f336baeb55f1c00bea4c85c0ba`) | The historical integration report identifies this as the live-qualified source. Its SIM-01 profile used the static dashboard, Authentik, a camera database, VirtualCamera lab and MediaMTX. The historical profile depends on the contained RTSP-publishing capability and contains development fallback credentials; it must not be copied unchanged. |
| SUB-PILOT-02B report | Report commit `3dface68248f5026d9280ccb310245f13211e0cd`; reliability merge `8a3e8505a70b35991c5be0a15057dbf198e90f69` | The report records three four-subscriber cycles on its `b5155ffe…` source. The later integration report rebinds the single-subscriber baseline and three reliability cycles to integrated source `c773eae…`, with advancing video, renewals, restart/recovery, cross-tenant denial, logout revocation and cleanup. |
| Historical integration closure/evidence summary | `reports/engineering/tasks/NEX-SUB-INTEGRATION-001.md` at `21b147ae0047d9bdd42f851a7a9a8c03721dc79b` | Records the final single-subscriber baseline and three reliability cycles on `c773eae…`; the corresponding raw JSON artifacts were retained privately under `/private/tmp` and are not committed in that historical repository. The report also says the original sleep-gap cause remained probable rather than conclusively reproduced. |

Path/blob comparison at the approved product baseline shows selective omission and older file versions. `README.md`, `index.html` and `app.js` retain the same blobs as historical integrated source `c773eae0cdd5416230cefc3667125ae27bf1b65f` (`3770495be77981a82374910daa6ba5ce911b3dfe`, `9f527a459f8afe61bdf49dd5e4d2f45c5d90a32b`, `784e5c30ac511c87d9f2a77b36c98da29df24668`). The current `test_simulator.py`, secure acceptance Compose, provisioner and OIDC blueprint differ from that same historical source (`3d9c0c8d3e87d2adfe76265e53dbd118897b574d` vs `b30e7a64a22eec3a260f70aa77e000fee560662d`; `e6f778b42318358f39a773a178aa0dc36dffc749` vs `bc7b5c7d9dfacf86f3a0bd1239a20a6ae6fdc336`; `16a2062afe279eb8250926e5172578730a730569` vs `497c8edc79d5d794e625b901003a20c297a5061b`; `5e97c6f11e8ae58c93b9ede407bf9dd329022a07` vs `9f25b3ca9894e90fafe65cedb9bee87325ac01eb`). Historical SIM-01 files such as `compose.sim01.yml`, `mediamtx.sim01.yml`, `virtual-cameras.sim01.json` and the three browser-edge configuration files are not tracked at the current baseline. The moved legacy portal files are not a substitute for SIM-01; the historical `TechMind_Subscriber_Portal.html` explicitly describes demo account loading without subscriber sign-in or production account authorization.

The broad historical runner `isp_management_abstraction/scripts/run-subscriber-acceptance.py` is absent. Both tracked blocked suites, `simulators/mobile-client/test_acceptance_runner.py` and `test_odm_acceptance_verifier.py`, load that exact path; the latter imports the former. `reports/engineering/tasks/NEX-MIG-DEPENDENCY-001.md` records that G3 could not run these suites because the runner was excluded from the approved extraction and expected the old shared ISP root. Restoring it verbatim would reintroduce a broad legacy boundary. Preserve the suites and assertions, but resolve the runner boundary through a separately scoped camera-only harness decision; do not make that missing runner a prerequisite for the first manual browser slice.

No historical ignored Authentik `.env`, local SIM-01 secrets, device credentials, private acceptance JSON or external `sim_videos/IMG_1304.MOV` was found in the product baseline. The old profile’s media provenance is not established by the tracked source. Do not copy that media. A later authorized task should use generated synthetic video or the current mock-SDK synthetic camera source, with provenance tied to the exact run.

## Recovery recommendation

Use the existing subscriber UI and secure Authentik/BFF/ownership implementation with the current accepted two-agent mock-SDK ODM emulator. That topology publishes from authenticated camera agents over WSS/WebRTC/WHIP and does not require the contained VirtualCamera RTSP publisher. This is the smallest coherent route to a real Chrome subscriber journey: it avoids restoring the historical weak-default SIM-01 Compose configuration, avoids an unauthenticated media workaround, and exercises separate synthetic device identities and camera paths.

Keep the runtime isolated and temporary: unique Compose project and database volumes per run; only subscriber HTTPS, Authentik HTTPS and the minimum WebRTC/ICE transport bound to `127.0.0.1`; internal camera-control/media/persistence networks; no Docker socket in agents; no public MediaMTX/admin/control API; no Internet egress from runtime networks; generated synthetic users, tenant claims, device credentials, certificates and secrets in private mode-`0600`/`0700` task-owned paths; no credentials in command arguments, browser URLs, Git or logs. Chrome must trust the lab certificate and resolve its two web origins to loopback without weakening TLS validation; choose and test the narrow local trust/name-resolution method in Phase B. A manual browser profile should be separate from headless automated acceptance. Because root `docker-compose.camera.yml` still defines the VirtualCamera lab and legacy virtual agent and sets `VIRTUAL_CAMERA_LAB_URL`, the manual topology must use an explicit service allowlist, neutralize that adapter URL and verify the fully resolved service/dependency/network set so a broad `compose up` cannot start the contained publishing path. Verify resolved host bindings, certificate names/trust, hostname resolution and browser-to-media reachability without expanding access beyond loopback.

### Proposed Phase B file scope (not authorized by this report)

1. Add `simulators/mobile-client/fixtures/compose.manual-subscriber.yml` as a minimal manual overlay on root `docker-compose.camera.yml`, `compose.acceptance.yml` and `compose.odm.acceptance.yml`. Use an explicit allowlist of secure subscriber, Authentik, database, MediaMTX edge, camera WebRTC server, provisioner and the two ODM agent services; exclude the disabled RTSP lab, legacy virtual agent, headless acceptance runner and Go test service. Explicitly set `VIRTUAL_CAMERA_LAB_URL` empty and confirm no lab adapter or forbidden service remains in the resolved config/service graph. Bind only the required browser endpoints to loopback.
2. Update stale root-relative build/mount paths in `simulators/mobile-client/fixtures/compose.acceptance.yml` and `compose.odm.acceptance.yml`; add only the missing edge files needed by this profile: `fixtures/acceptance/authentik/gateway.conf.template`, `subscriber-edge.conf` and `mediamtx-edge.conf`. Reuse current `provision.py`, `identity_cases.py`, OIDC blueprint and current UI after their interface compatibility is checked; do not restore the full shared-ISP runner.
3. Add a small camera-only manual lifecycle helper, proposed `scripts/run-camera-subscriber-lab.py`, with `prepare`, `up`, `status` and `down` operations, bounded ownership checks and cleanup receipts. Reuse the current per-run credential/certificate generation patterns only after review; never put secrets in command arguments or terminal output. Add focused helper tests in `scripts/` rather than silently changing the two G3 suites’ oracle.
4. Update `simulators/mobile-client/README.md` with the exact secure manual Chrome flow, safe synthetic inputs, loopback HTTPS/ICE setup, limitations and exact cleanup. Only change `app.js` if an interface check demonstrates a real mismatch with current secure endpoints; preserve principal binding, ownership checks, grant renewal and logout/revocation.

This is a small-to-medium scoped lab recovery: primarily Compose wiring, private runtime-input generation, HTTPS/WebRTC browser access and documentation. No core product behavior change is indicated by the static inspection. If compatibility checks reveal a product defect, split it into a separately authorized implementation task.

## Open obligations, runtime inputs and resource limits

| Obligation | Baseline status | Phase A disposition |
|---|---|---|
| OBL-005 — subscriber acceptance/reliability | `OPEN_CONTINUITY` | Historical subscriber evidence is traced above, but does not qualify the current tree or close the obligation. |
| G3-BLOCK-001 — blocked subscriber Python acceptance/verifier suites | `OPEN_POST_MIGRATION` | The runner import boundary is identified; both suites remain unexecuted and their assertions remain untouched. Resolve separately with a camera-only harness decision. |
| RUNTIME-INPUTS-001 — secure runtime configuration and simulator media | `OPEN_BEFORE_RUNTIME_QUALIFICATION` | Generated credentials, certificates, device claim proofs and synthetic media provenance remain prerequisites for runtime qualification. No local secrets or media were used or copied. |

The secure acceptance Compose currently expects external, task-local inputs: Authentik/client and database credentials, BFF encryption key, MediaMTX callback/API/publisher credentials, synthetic subscriber passwords, device credentials/claim outputs, certificate material, and media/config mappings. These are placeholders or generated files, not committed runtime values. Historical SIM-01 instructions point to `sim_videos/IMG_1304.MOV`, but that source is not tracked and its provenance is unknown; use generated synthetic frames or the mock-SDK synthetic source in an authorized run. Never substitute customer footage or copy that historical path as a fixture.

Static limits in the current two-agent overlay are 1 CPU and 512 MiB per agent, plus 32 MiB `/tmp`; Authentik workers are reduced to one process/thread. The historical four-viewer report records an 8-CPU/3.826-GiB Docker VM and roughly 563–757 MiB browser samples, which is not a measurement of this MacBook or of the proposed manual topology. No host/Docker resource preflight was performed. Phase B must check actual available memory, CPU and disk before any image build/start, start resources sequentially, monitor Chrome and containers, and stop if capacity is insufficient.

### Proposed commands and acceptance oracle (not run)

Proposed future interface only; these commands do not exist yet:

```text
python3 scripts/run-camera-subscriber-lab.py prepare --runtime-dir <private-task-directory>
python3 scripts/run-camera-subscriber-lab.py up --project <unique-task-project> --runtime-dir <private-task-directory>
# Open the printed HTTPS loopback origin in Chrome and perform the manual cases below.
python3 scripts/run-camera-subscriber-lab.py down --project <unique-task-project> --runtime-dir <private-task-directory>
```

Phase B should capture sanitized, source-bound evidence for each case: (1) synthetic user A completes OIDC login and the secure BFF reports the expected subject; (2) a synthetic device claim is established through the authorized claim flow and only the tenant-owned camera is listed; (3) the owner starts playback and browser-decoded frame counters advance from the synthetic publisher; (4) the session renews the media grant and the same player continues; (5) a second tenant cannot list, claim, command or play tenant A’s camera; (6) logout/revocation invalidates the BFF session/grant and stops the viewer; (7) stop/down removes only task-owned containers, networks and volumes, and no task-owned MediaMTX readers or synthetic identities remain. Also verify the resolved Compose service/dependency set excludes both virtual-lab publisher services and their registered adapter, host port bindings are exactly the approved loopback endpoints, and Chrome TLS/hostname/media reachability work without certificate-warning bypasses. A login page, API 200, player iframe, publisher health or open port alone is not playback evidence.

Keep human manual lab availability separate from automated acceptance qualification. The two Python suites remain blocked until the runner boundary is separately resolved; no G3 obligation or migration backlog item closes here. No current runtime result is claimed. Resource preflight, image/source provenance, Chrome certificate/name resolution, and live playback all remain NOT RUN and are required before Phase B runtime checks.

## Review and documentation checks

### Independent architecture/security review

**CONDITIONAL for Phase B; no objection to publishing this Phase A discovery.** The reviewer agreed that the mock-SDK → authenticated WSS/WebRTC/WHIP route avoids the contained RTSP publisher, preserves the Authentik/BFF and ownership boundaries, and does not overstate historical results or physical ODM qualification. The reviewer required the manual topology to use an explicit allowlisted service set, neutralize `VIRTUAL_CAMERA_LAB_URL`, and inspect the resolved Compose dependency/network set so the contained lab publisher and legacy virtual agent cannot start. Since loopback browser access adds a boundary absent from the internal-only acceptance topology, the reviewer also required exact `127.0.0.1` host bindings, no admin/control/MediaMTX management exposure, and verification of browser hostname resolution, certificate trust, TLS validation and media reachability. These requirements were added above. The review did not authorize implementation.

### Independent verification review

**PASS for Phase A report integrity and requirement coverage.** The reviewer confirmed the task, product baseline, instruction commit and NEAF pins; checked historical commit/tree identities and missing-path/stale-Compose findings; and agreed runtime/test results are correctly marked NOT RUN. The reviewer identified a mis-mapped historical blob comparison. I resolved each path again at product baseline `099d0828…` and historical source `c773eae…`, corrected the matrix and clarified that `app.js` is unchanged. The reviewer confirmed the correction and found no remaining Phase A provenance blocker. Phase B runtime acceptance remains NOT RUN.

Documentation checks: `git diff --cached --check` PASS; changed-file review confirms this is the single report file. Referenced current paths were checked against the baseline; absent paths are explicitly identified as gaps; no Markdown links are present to validate. No hosted CI will be enabled or dispatched.

## Owner decision requested

Review this discovery and authorize or reject the exact proposed Phase B file scope. In particular, confirm the mock-SDK two-agent route as the preferred synthetic publisher, and approve a loopback-only Chrome HTTPS/WebRTC setup. Phase A closes here; no Phase B actions are authorized by publication of this report.
