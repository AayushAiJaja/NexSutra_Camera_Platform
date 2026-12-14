# Manual NexSutra subscriber lab

This guide describes the isolated synthetic subscriber environment recovered by `NEX-CAM-SUBSCRIBER-RECOVERY-001`. It uses the current dashboard, Authentik/BFF ownership flow, and two mock-SDK ODM camera agents. It is for local engineering tests only; it is not pilot-ready or production-qualified.

The historical SIM-01 instructions using `sim01`, the VirtualCamera lab, RTSP video fixtures, or the broad legacy acceptance runner are retired. Do not start those configurations. The contained RTSP publisher and legacy virtual agent are excluded from this lab.

## Requirements and preparation

- macOS with Docker Desktop running and Google Chrome installed.
- Python 3 and OpenSSL available on `PATH`.
- The repository checkout and task helper at `scripts/run-camera-subscriber-lab.py`.
- A clean committed working tree; the helper records the exact source commit and refuses to build from modified or untracked source.
- Loopback ports `18443` (subscriber HTTPS), `18444` (Authentik HTTPS), `18445` (MediaMTX HTTPS), and `18189` (WebRTC ICE over UDP and TCP) available.
- Enough local disk and Docker memory for the Authentik and camera images. The helper uses serial image builds and a unique Compose project; it does not prune shared Docker resources.

Choose a new private runtime directory outside the repository. Example commands use `/private/tmp/nex-subscriber-manual-001`; change the suffix for every run if that directory already exists.

```sh
python3 scripts/run-camera-subscriber-lab.py prepare --runtime-dir /private/tmp/nex-subscriber-manual-001
python3 scripts/run-camera-subscriber-lab.py up --runtime-dir /private/tmp/nex-subscriber-manual-001
python3 scripts/run-camera-subscriber-lab.py status --runtime-dir /private/tmp/nex-subscriber-manual-001
```

`prepare` creates fresh synthetic login passwords, a two-day private CA and leaf certificates in mode-`0600`/`0700` task-owned paths. It renders and validates the complete Compose model without starting services. `up` creates isolated database volumes and, during provisioning, the one-time camera claim proofs. The helper starts only its fixed 15-service allowlist, validates ownership labels before cleanup, and automatically tears down owned containers/networks/volumes if startup fails.

The generated full Compose render and all credentials are private runtime material. Do not copy them into GitHub evidence, support tickets or logs. `credentials/manual-inputs.json` contains the synthetic login passwords and one-time camera claim proofs. Open that private file locally when needed; never paste credentials into a URL or shell command.

## Chrome certificate and name resolution

The lab uses strict HTTPS certificates for `subscriber.test`, `authentik.test`, and `mediamtx.test`. Chrome needs to trust that run's generated CA. The security review currently blocks runtime qualification pending owner approval of a narrowly scoped macOS trust method. **Do not bypass Chrome certificate warnings, install the CA in the System Keychain, or change global DNS settings.** Once the owner has approved the documented per-run user-login-keychain method, verify the CA's SHA-256 fingerprint printed by `prepare`, then add only that CA to the login Keychain:

```sh
security add-trusted-cert -r trustRoot \
  -k "$HOME/Library/Keychains/login.keychain-db" \
  /private/tmp/nex-subscriber-manual-001/runtime/ca.crt
```

Launch a fresh Chrome profile with resolver rules scoped to that process. These rules send only the three lab names to loopback; they do not edit `/etc/hosts` or system DNS.

```sh
open -na "Google Chrome" --args \
  --user-data-dir=/private/tmp/nex-subscriber-chrome-manual-001 \
  --host-resolver-rules="MAP subscriber.test 127.0.0.1,MAP authentik.test 127.0.0.1,MAP mediamtx.test 127.0.0.1" \
  https://subscriber.test:18443/
```

Use a new Chrome profile for each independent run. Do not add `--ignore-certificate-errors` or another TLS validation bypass.

## Subscriber journey

The two synthetic users are `subpilot-05` and `subpilot-06`; the synthetic cameras are `TM-CAM-9001` and `TM-CAM-9002`. Each user belongs to a different tenant and is authorized for its own camera only. Test Subscriber B first so the cross-tenant claim-denial check happens before Subscriber A claims camera A.

1. In a dashboard client, set **Subscriber identity** to `subpilot-06`; select **Sign in with Authentik** and use its generated password from `manual-inputs.json`.
2. Before A claims its camera, try to claim `TM-CAM-9001` with A's one-time proof while signed in as B. The BFF must deny it and the proof field must clear.
3. Claim `TM-CAM-9002` with B's proof. Load/select B's authorized camera and press **Play**. Confirm that video is visibly advancing in the embedded player. The dashboard intentionally labels decoded-frame counters as test-harness-only; it does not claim decoded-frame telemetry.
4. Press **Stop** and verify that this viewer closes. Sign out to revoke the BFF session and its media grants.
5. Sign in as `subpilot-05`, claim `TM-CAM-9001` with A's proof, and verify its playback independently. Stop and sign out when done.

### Cross-tenant negative checks

Sign in as `subpilot-06` before running these synthetic-only checks. The browser DevTools Console can send same-origin requests using the active BFF cookie and CSRF token; the expected results are `403` for listing/command/play on A's camera and `404` for using A's claim proof.

```js
const session = await fetch('/api/v1/auth/session', {credentials: 'include'}).then(r => r.json());
const headers = {'Content-Type': 'application/json', 'X-CSRF-Token': session.csrf_token};
const checks = await Promise.all([
  fetch('/api/v1/demo-subscribers/subpilot-05/cameras', {credentials: 'include'}),
  fetch('/api/v1/demo-subscribers/subpilot-06/cameras/TM-CAM-9001/commands', {
    method: 'POST', credentials: 'include', headers, body: JSON.stringify({command: 'ping'})
  }),
  fetch('/api/v1/cameras/TM-CAM-9001/media-sessions', {
    method: 'POST', credentials: 'include', headers,
    body: JSON.stringify({profile_id: 'camprof_odm_emu_a', preferred_protocol: 'webrtc'})
  })
]);
console.table(checks.map(r => ({url: new URL(r.url).pathname, status: r.status})));
```

Never use real camera credentials, tenant data or media.

## Stop and remove the lab

Close the lab Chrome window first. If the owner approved and installed this run's CA in the login Keychain, remove that exact run's uniquely named certificate before deleting its runtime directory:

```sh
security delete-certificate \
  -c "NexSutra subscriber lab <generated-project-id> CA" \
  "$HOME/Library/Keychains/login.keychain-db"
python3 scripts/run-camera-subscriber-lab.py down --runtime-dir /private/tmp/nex-subscriber-manual-001
```

`down` verifies the generated project identity and the custom task/run labels on every matching container, network and volume before removing them. It then verifies those resources are gone and removes the private runtime directory. Do not use global `docker system prune`, `docker volume prune`, or remove resources by broad name patterns.

## Scope and evidence limits

- Only subscriber, Authentik, MediaMTX WebRTC edge and ICE transport are published, all on `127.0.0.1`. Database, control, signaling, MediaMTX management and device administration remain internal.
- The camera agents use synthetic mock-SDK sources and authenticated device sessions. They use the existing `acceptance` image target so the synthetic H.264 encoder is present; this does not add FFmpeg to the default production image. This does not qualify physical ODM cameras, production identity operations, or pilot deployment.
- A visible Chrome playback session is a human observation. Automated decoded-frame, grant-renewal, cross-tenant denial, revocation and cleanup results must be reported separately and tied to the exact source/image run.
- G3-BLOCK-001, OBL-005 and RUNTIME-INPUTS-001 remain open. This task does not restore the blocked broad subscriber runner, close migration obligations, enable hosted CI, or authorize merge/deployment.
