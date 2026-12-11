# Contract Index

Current source-to-contract discrepancies and closure of the three pilot-slice findings are recorded in [Contract Reconciliation and Pilot Handoff](21-contract-reconciliation.md). The selected operation schemas, pilot lifecycle states, and detailed acceptance procedures are in [Pilot Interface, Lifecycle, and Acceptance Completion](22-pilot-contract-completion.md). Neither document upgrades a lab status to implementation or production verification.

All contracts are proposed v1.0.0 supplements pending review. Current implementation statuses are evidence classifications, not readiness approvals. Each file has three requirement IDs and three test IDs.

| Contract | Title | Current status | Owner | Dependencies | File |
|---|---|---|---|---|---|
| CAM-01 | Device Identity and Trust | PROTOTYPE_ONLY | Device firmware + identity | CAM-07 | [Contract](functional/CAM-01-device-identity.md) |
| CAM-02 | Device Bootstrap and Onboarding | NOT_IMPLEMENTED | Device firmware + onboarding | CAM-01, CAM-15, CAM-16, CAM-22 | [Contract](functional/CAM-02-device-onboarding.md) |
| CAM-03 | Secure Cloud Connectivity | PROTOTYPE_ONLY | Device connectivity | CAM-01, CAM-22 | [Contract](functional/CAM-03-secure-connectivity.md) |
| CAM-04 | Device Capability Discovery | IMPLEMENTED_PARTIALLY_VERIFIED | Capability registry | CAM-07, CAM-22 | [Contract](functional/CAM-04-capability-discovery.md) |
| CAM-05 | Camera Configuration and Control | PROTOTYPE_ONLY | Control plane | CAM-04, CAM-16, CAM-29 | [Contract](functional/CAM-05-camera-control.md) |
| CAM-06 | Firmware and OTA Management | NOT_IMPLEMENTED | Firmware service | CAM-01, CAM-07, CAM-22 | [Contract](functional/CAM-06-firmware-ota.md) |
| CAM-07 | ODM Integration and Certification | CONTRACT_ONLY | Product engineering + ODM | None | [Contract](functional/CAM-07-odm-integration.md) |
| CAM-08 | Media Ingestion and Publishing | IMPLEMENTED_PARTIALLY_VERIFIED | Media ingress | CAM-01, CAM-04, CAM-23 | [Contract](functional/CAM-08-media-ingestion.md) |
| CAM-09 | Remote Live Viewing | IMPLEMENTED_PARTIALLY_VERIFIED | Subscriber playback + signaling | CAM-08, CAM-10, CAM-15, CAM-16, CAM-23, CAM-29 | [Contract](functional/CAM-09-live-viewing.md) |
| CAM-10 | NAT Traversal and Media Relay | PROTOTYPE_ONLY | ICE/TURN operations | None | [Contract](functional/CAM-10-nat-traversal.md) |
| CAM-11 | Multi-Camera and Multi-Viewer Sessions | IMPLEMENTED_PARTIALLY_VERIFIED | Media session coordinator | CAM-09, CAM-16 | [Contract](functional/CAM-11-multi-viewer.md) |
| CAM-12 | Two-Way Audio | PROTOTYPE_ONLY | Audio transport + device speaker | CAM-04, CAM-09, CAM-16 | [Contract](functional/CAM-12-two-way-audio.md) |
| CAM-13 | Recording and Playback | NOT_IMPLEMENTED | Recording service + storage | CAM-09, CAM-16, CAM-24, CAM-36 | [Contract](functional/CAM-13-recording.md) |
| CAM-14 | Events, Motion Detection, and Notifications | NOT_IMPLEMENTED | Event ingestion + notification adapters | CAM-04, CAM-22, CAM-24, CAM-25 | [Contract](functional/CAM-14-events-notifications.md) |
| CAM-15 | Subscriber Identity and Authentication | IMPLEMENTED_PARTIALLY_VERIFIED | Identity gateway | CAM-19, CAM-26, CAM-29 | [Contract](functional/CAM-15-subscriber-identity.md) |
| CAM-16 | Camera Ownership and Authorization | IMPLEMENTED_PARTIALLY_VERIFIED | Ownership/authorization service | CAM-15, CAM-19, CAM-22, CAM-26, CAM-29 | [Contract](functional/CAM-16-ownership-authorization.md) |
| CAM-17 | Subscriber Camera Portal | IMPLEMENTED_PARTIALLY_VERIFIED | Subscriber web application | CAM-09, CAM-15, CAM-16, CAM-29 | [Contract](functional/CAM-17-subscriber-portal.md) |
| CAM-18 | Mobile Application Integration | NOT_IMPLEMENTED | Mobile client SDK/API | CAM-09, CAM-12, CAM-15, CAM-16, CAM-29 | [Contract](functional/CAM-18-mobile-app.md) |
| CAM-19 | ISP Tenant Management | NOT_IMPLEMENTED | Tenant control plane | None | [Contract](functional/CAM-19-tenant-management.md) |
| CAM-20 | ISP Subscriber and Billing Integration | NOT_IMPLEMENTED | Optional OSS/BSS adapter | CAM-15, CAM-19, CAM-29 | [Contract](functional/CAM-20-isp-billing.md) |
| CAM-21 | ISP Administrative Console | NOT_IMPLEMENTED | Tenant admin UI/API | CAM-19, CAM-22, CAM-25, CAM-29 | [Contract](functional/CAM-21-admin-console.md) |
| CAM-22 | Device Registry and Digital Twin | IMPLEMENTED_PARTIALLY_VERIFIED | Device registry | CAM-01, CAM-24 | [Contract](functional/CAM-22-device-registry.md) |
| CAM-23 | Control Plane and Media Plane Separation | IMPLEMENTED_PARTIALLY_VERIFIED | Platform architecture | None | [Contract](functional/CAM-23-plane-separation.md) |
| CAM-24 | Platform Persistence and State Management | IMPLEMENTED_PARTIALLY_VERIFIED | Persistence layer | None | [Contract](functional/CAM-24-persistence.md) |
| CAM-25 | Observability and Diagnostics | IMPLEMENTED_PARTIALLY_VERIFIED | Platform observability | None | [Contract](functional/CAM-25-observability.md) |
| CAM-26 | Security and Privacy | IMPLEMENTED_PARTIALLY_VERIFIED | Security architecture | None | [Contract](functional/CAM-26-security-privacy.md) |
| CAM-27 | Deployment and Infrastructure | IMPLEMENTED_PARTIALLY_VERIFIED | Platform engineering | CAM-23, CAM-24, CAM-25 | [Contract](functional/CAM-27-deployment.md) |
| CAM-28 | Reliability and Lifecycle Management | IMPLEMENTED_PARTIALLY_VERIFIED | Platform reliability | CAM-22, CAM-24, CAM-25, CAM-27 | [Contract](functional/CAM-28-reliability.md) |
| CAM-29 | API and SDK Contracts | IMPLEMENTED_PARTIALLY_VERIFIED | API governance | None | [Contract](functional/CAM-29-api-sdk.md) |
| CAM-30 | Metering, Quotas, and Commercial Usage | NOT_IMPLEMENTED | Usage service | CAM-11, CAM-19, CAM-20, CAM-24, CAM-25 | [Contract](functional/CAM-30-metering-quotas.md) |
| CAM-31 | Camera Simulation and Test Infrastructure | IMPLEMENTED_PARTIALLY_VERIFIED | Test engineering | None | [Contract](functional/CAM-31-simulation.md) |
| CAM-32 | End-to-End Verification and Acceptance | IMPLEMENTED_PARTIALLY_VERIFIED | Quality engineering | CAM-26, CAM-29, CAM-31 | [Contract](functional/CAM-32-e2e-verification.md) |
| CAM-33 | ISP Pilot Deployment and Operations | CONTRACT_ONLY | Pilot operations | CAM-25, CAM-27, CAM-28, CAM-32 | [Contract](functional/CAM-33-isp-pilot.md) |
| CAM-34 | White-Label Product Packaging | NOT_IMPLEMENTED | Product/release engineering | CAM-19, CAM-27, CAM-29, CAM-35 | [Contract](functional/CAM-34-white-label.md) |
| CAM-35 | Commercial Unit Economics and Capacity Planning | CONTRACT_ONLY | Product + finance + platform engineering | CAM-25, CAM-30 | [Contract](functional/CAM-35-unit-economics.md) |
| CAM-36 | Compliance and Data Governance | NOT_IMPLEMENTED | Privacy/legal + product security | None | [Contract](functional/CAM-36-data-governance.md) |

### Contract-local IDs

For every `CAM-XX`, the numbered functional requirements are `CAM-XX-FR-001` through `003`, and the current test inventory uses `CAM-XX-TC-001` through `003`. Each contract also defines one numbered NFR. See `requirements.json` (144 rows: 108 FR and 36 NFR) and `test-traceability.json` (108 test entries) at this directory level for the complete inventories. A mapped test is not evidence that the test ran or that its stimulus is sufficiently specific.
