# D-Link DCS-8350LH physical validation checkpoint

## Status

The owner reported viewing the physical D-Link feed in `gateway-viewer` through the Raspberry Pi gateway. This is an operator-viewer observation. It is not evidence of subscriber login-to-playback or production qualification.

| Check | Status |
| --- | --- |
| Physical camera playback in gateway-viewer | OBSERVED BY OWNER |
| Sustained playback and resource measurements | PENDING EVIDENCE |
| Camera disconnect and reconnect | PENDING EVIDENCE |
| Gateway restart with persisted state | PENDING EVIDENCE |
| Stream revocation and session termination | PENDING EVIDENCE |
| Subscriber login, authorization and playback | NOT RUN |
| Cross-tenant and expired-grant denial | NOT RUN |

The local lab implementation and reported automated checks have not been independently reproduced in this checkpoint. No release or pilot qualification is claimed.

## Resume plan

1. Preserve the working lab configuration and record the exact revisions of the platform and gateway, local changes, and sanitized environment details. Verify the isolated stack and existing services before making changes.
2. Run a sustained operator playback test. Record duration, decoded frames, resolution, dropped frames, and Pi CPU, RSS and temperature. Verify actual H.264 parameter sets and keyframes from the stream.
3. Test camera disconnect/reconnect, gateway restart with persisted state, and revocation. Record recovery times and verify active sessions terminate after revocation.
4. Integrate subscriber playback with the existing Authentik/BFF session. Resolve camera and tenant authorization before issuing a short-lived, scoped gateway WHEP read grant through the subscriber media-session flow.
5. Log in through the actual subscriber Web UI and verify playback of the physical camera without an admin token or gateway-viewer. Test unauthorized and cross-tenant access, expired grants, logout and revocation.

## Evidence and boundaries

Record pass/fail results with the exact source revisions, test commands, timestamps and sanitized measurements. Keep unexecuted checks marked NOT RUN. Keep operator and subscriber evidence separate. Do not commit credentials, private keys, tokens, camera recordings, or identifying network details. Keep lab isolation and TLS verification in place.
