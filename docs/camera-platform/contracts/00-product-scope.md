# Product Scope and Boundaries

## Product outcome

NexSutra is a reusable platform that lets a regional ISP offer its own branded camera service. The first intended partner is TechMind in Nepal. A customer can securely claim a camera, connect it to home Wi-Fi, view live media, invite authorized viewers, and use only hardware-supported controls. Operators can support the service while each ISP's identities, data, branding, quotas, and media remain isolated.

The initial product direction is an ODM camera that opens secure outbound connections to the platform. A gateway/NVR is optional for a separate legacy ONVIF/RTSP product path; it is not a prerequisite for newly branded cameras. CAMERA_ONLY, ISP_ONLY, and COMBINED deployment modes remain intended. The camera core must not require ACS, OSS/BSS, OLT, BNG, RADIUS, or TechMind-specific identity.

## Product invariants

1. Device identity, device control, signaling, media transport, media relay/fan-out, viewer identity, camera ownership, configuration, and firmware lifecycle are distinct interfaces.
2. Capability is not authorization; a visible device feature is not proof that an actor may use it.
3. API authorization alone is insufficient if a viewer can directly reach a media path.
4. A viewer disconnect must not stop a shared camera publisher or other viewer sessions.
5. `accepted` means accepted by an API/dependency, not observed physical completion.
6. Demo subscriber identifiers, VirtualCamera, synthetic audio/video, local Docker NAT, and loopback ports are lab evidence only.
7. Recording is a separate, explicit commercial entitlement with retention and deletion controls; it is not bundled implicitly with live viewing.
8. Core camera service is independently deployable. ISP billing and identity federation are optional adapters.

## Scope by release horizon

### Pilot critical path

One ODM model/firmware with documented rights; secure manufacturing identity; reliable claim and Wi-Fi onboarding; outbound TLS control; authenticated media publishing; authenticated subscriber and ownership model; path/session-scoped media authorization and active revocation; live browser playback; status, support diagnostics, OTA ownership, recovery, privacy controls, and a bounded TechMind pilot operating model.

### Later/optional product capabilities

Native mobile applications, multi-ODM expansion, multi-region HA, cloud recording, event notifications, advanced analytics, legacy gateway/NVR, direct P2P optimization, and hybrid path orchestration. Two-way audio is marked a first commercial product requirement by the provisional ADR, so it remains a pilot gate unless the product owner explicitly changes that decision.

## Explicit exclusions from this contract set

This document set does not implement code, choose a cloud vendor or ODM, claim legal compliance, promise performance/SLOs, assert vendor firmware support, add mandatory ISP middleware dependencies, or authorize public exposure of current lab services. The current ADR's unresolved hybrid topology and pilot decisions remain open.

## Actors and trust classes

| Actor | Trust source | Authority |
|---|---|---|
| Camera device | Device-bound credential and registry state | Own device heartbeat, telemetry, and allowlisted commands/media publish |
| Subscriber | Native NexSutra or configured ISP identity provider | Owned/shared cameras and permitted actions |
| ISP operator | Tenant-scoped admin identity and role | Tenant fleet/support actions within policy |
| Platform service | Workload identity/secret manager | Explicit service-to-service scopes |
| ODM | Contractual firmware, signing, and support evidence | No implicit production access to subscriber media |
| Simulator | Test-only identity and fixture configuration | No production authentication or authorization proof |

