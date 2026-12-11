# ODM Integration and Certification Prerequisites

No ODM or physical device is confirmed by the inspected repository. This list is a procurement and qualification contract, not a claim that any candidate meets it.

## Minimum vendor evidence packet

1. Exact legal manufacturer, product model, hardware revision, SoC, memory/storage, radio configuration, and current/target firmware version.
2. Firmware source or documented SDK/API sufficient to remove/disable vendor cloud/P2P dependency, configure NexSutra endpoints, expose diagnostics/capabilities, and support security fixes. State what is binary-only and what rights NexSutra receives.
3. Written rights to customize firmware, sign and distribute ISP-branded firmware, provision unique device credentials at manufacturing, replace endpoints, operate OTA, and support rollback/recovery. Include territory, term, fees, source escrow/continuity and termination rights.
4. Device identity and secure storage: per-device key generation/injection, hardware-backed key storage claim and evidence, secure boot/anti-rollback behavior, credential rotation/revocation, factory reset and RMA/decommission handling.
5. Connectivity: supported outbound TLS versions/ciphers/root stores, DNS/time/bootstrap behavior, reconnect behavior, proxy/NAT constraints, certificate renewal and failure semantics. No inbound port forwarding requirement for newly supported camera.
6. Media: actual WebRTC/WHIP, RTSP or alternative support; H.264/other codec profiles, resolution/FPS/bitrate, audio codecs/tracks, hardware encoder limits, concurrent peer/publisher limits, encryption and selected ICE candidate support. Distinguish standards implementation from vendor-cloud-only SDK.
7. Control: status, capability, configuration, privacy mode, reboot, PTZ, speaker/microphone, events and storage API schemas; auth, idempotency, acknowledgments, timeout and error codes. Unsupported functions are declared unsupported rather than simulated.
8. OTA: artifact format, signer, manifest, partition/slot behavior, atomicity, power-loss recovery, downgrade policy, canary/rollback control, update bandwidth, warranty and security response SLA.
9. Product obligations: radio/safety/environmental certification by market, privacy/security documentation, component origin, support term, defect handling, supply continuity, MOQ/lead time, replacement/returns and end-of-life notice.
10. Commercial/legal: SDK/firmware royalties, per-device/cloud licenses, third-party codecs, redistribution limits, data processing, subcontractors, telemetry/cloud endpoint behavior, trademark/conformance claims, export/import and right-to-audit as applicable.

## Qualification sequence

1. **Paper screen:** reject candidates lacking endpoint/cloud-independence rights, identity model, OTA control, or supply support.
2. **Bench bring-up:** confirm exact SKU/firmware, safe update and recovery, network endpoint capture, logs and hardware identity without vendor cloud.
3. **Trust test:** clone/replay attempt, credential rotate/revoke, reset/reclaim, wrong tenant/camera and factory recovery.
4. **Media test:** codec negotiation, decoded frames, track evidence, bitrate, reconnect, multiple viewers, camera resource/thermal/uplink use.
5. **Network test:** controlled LAN, ordinary NAT, CGNAT/restrictive WAN, DNS/certificate rotation, IPv4/IPv6, TURN where approved.
6. **Control/privacy test:** all claimed operations independently authorized; privacy mode blocks media; unsupported actions fail accurately.
7. **OTA test:** signed valid/invalid artifact, interrupted power/network, canary pause and recovery on exact hardware.
8. **Operational/commercial gate:** support escalation, vulnerability notification, costs, firmware rights, certification and continuity signed by owners.

## Acceptance record

Every candidate record SHALL include model/hardware/firmware, test rig, configuration hash, test date, evidence artifacts, pass/fail/block status, known limits, vendor witness/signature where appropriate, and reviewer approval. A VirtualCamera, ONVIF read, or Pion simulation cannot satisfy a physical ODM criterion. “ONVIF protocol used” must not be marketed as ONVIF profile conformance; use the official conformance process if a mark/claim is desired.

