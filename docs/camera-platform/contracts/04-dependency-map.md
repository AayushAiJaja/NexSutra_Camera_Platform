# Dependency Map and Component Inventory

## Implementation dependency DAG

`A --> B` means B has a hard implementation prerequisite on A. Related contracts and interface coordination are recorded separately and are not hard edges. Optional integrations/features do not block camera-only live viewing.

```mermaid
flowchart TD
  CAM-01[[CAM-01]]
  CAM-02[[CAM-02]]
  CAM-03[[CAM-03]]
  CAM-04[[CAM-04]]
  CAM-05[[CAM-05]]
  CAM-06[[CAM-06]]
  CAM-07[[CAM-07]]
  CAM-08[[CAM-08]]
  CAM-09[[CAM-09]]
  CAM-10[[CAM-10]]
  CAM-11[[CAM-11]]
  CAM-12[[CAM-12]]
  CAM-13[[CAM-13]]
  CAM-14[[CAM-14]]
  CAM-15[[CAM-15]]
  CAM-16[[CAM-16]]
  CAM-17[[CAM-17]]
  CAM-18[[CAM-18]]
  CAM-19[[CAM-19]]
  CAM-20[[CAM-20]]
  CAM-21[[CAM-21]]
  CAM-22[[CAM-22]]
  CAM-23[[CAM-23]]
  CAM-24[[CAM-24]]
  CAM-25[[CAM-25]]
  CAM-26[[CAM-26]]
  CAM-27[[CAM-27]]
  CAM-28[[CAM-28]]
  CAM-29[[CAM-29]]
  CAM-30[[CAM-30]]
  CAM-31[[CAM-31]]
  CAM-32[[CAM-32]]
  CAM-33[[CAM-33]]
  CAM-34[[CAM-34]]
  CAM-35[[CAM-35]]
  CAM-36[[CAM-36]]
  CAM-07 --> CAM-01
  CAM-01 --> CAM-02
  CAM-15 --> CAM-02
  CAM-16 --> CAM-02
  CAM-22 --> CAM-02
  CAM-01 --> CAM-03
  CAM-22 --> CAM-03
  CAM-07 --> CAM-04
  CAM-22 --> CAM-04
  CAM-04 --> CAM-05
  CAM-16 --> CAM-05
  CAM-29 --> CAM-05
  CAM-01 --> CAM-06
  CAM-07 --> CAM-06
  CAM-22 --> CAM-06
  CAM-01 --> CAM-08
  CAM-04 --> CAM-08
  CAM-23 --> CAM-08
  CAM-08 --> CAM-09
  CAM-10 --> CAM-09
  CAM-15 --> CAM-09
  CAM-16 --> CAM-09
  CAM-23 --> CAM-09
  CAM-29 --> CAM-09
  CAM-09 --> CAM-11
  CAM-16 --> CAM-11
  CAM-04 --> CAM-12
  CAM-09 --> CAM-12
  CAM-16 --> CAM-12
  CAM-09 --> CAM-13
  CAM-16 --> CAM-13
  CAM-24 --> CAM-13
  CAM-36 --> CAM-13
  CAM-04 --> CAM-14
  CAM-22 --> CAM-14
  CAM-24 --> CAM-14
  CAM-25 --> CAM-14
  CAM-19 --> CAM-15
  CAM-26 --> CAM-15
  CAM-29 --> CAM-15
  CAM-15 --> CAM-16
  CAM-19 --> CAM-16
  CAM-22 --> CAM-16
  CAM-26 --> CAM-16
  CAM-29 --> CAM-16
  CAM-09 --> CAM-17
  CAM-15 --> CAM-17
  CAM-16 --> CAM-17
  CAM-29 --> CAM-17
  CAM-09 --> CAM-18
  CAM-12 --> CAM-18
  CAM-15 --> CAM-18
  CAM-16 --> CAM-18
  CAM-29 --> CAM-18
  CAM-15 --> CAM-20
  CAM-19 --> CAM-20
  CAM-29 --> CAM-20
  CAM-19 --> CAM-21
  CAM-22 --> CAM-21
  CAM-25 --> CAM-21
  CAM-29 --> CAM-21
  CAM-01 --> CAM-22
  CAM-24 --> CAM-22
  CAM-23 --> CAM-27
  CAM-24 --> CAM-27
  CAM-25 --> CAM-27
  CAM-22 --> CAM-28
  CAM-24 --> CAM-28
  CAM-25 --> CAM-28
  CAM-27 --> CAM-28
  CAM-11 --> CAM-30
  CAM-19 --> CAM-30
  CAM-20 --> CAM-30
  CAM-24 --> CAM-30
  CAM-25 --> CAM-30
  CAM-26 --> CAM-32
  CAM-29 --> CAM-32
  CAM-31 --> CAM-32
  CAM-25 --> CAM-33
  CAM-27 --> CAM-33
  CAM-28 --> CAM-33
  CAM-32 --> CAM-33
  CAM-19 --> CAM-34
  CAM-27 --> CAM-34
  CAM-29 --> CAM-34
  CAM-35 --> CAM-34
  CAM-25 --> CAM-35
  CAM-30 --> CAM-35
```

The machine-readable source of these edges is `contract-inventory.json`. The graph is acyclic. CAM-07 provides ODM qualification evidence before device integration; CAM-19 is a deployable tenant boundary independent of subscriber identity implementation; CAM-20 billing, CAM-13 recording and CAM-14 events are optional extensions. CAM-29 schema approval is a prerequisite only where explicitly listed.

## Current repository component mapping

| Logical component | Go package / runtime | Deployment or external boundary | Notes |
|---|---|---|---|
| Canonical camera model | `internal/domain` | Camera platform process | Data types/validation; not persistent twin. |
| ONVIF adapter | `internal/adapters/onvif` | Optional legacy camera/gateway | Read-only inventory/profile/capability. |
| Camera catalog | `internal/cameras` | Camera platform process | Composite providers; does not infer ownership. |
| Camera API/media grant | `internal/cameraapi`, `internal/media` | `cmd/camera-platform` | Demo identity and in-memory grants. |
| Device connectivity | `internal/cameraconnectivity` | camera-platform listener | Ticketed WebSocket prototype; static provisioning and development security modes. |
| Camera media link | `internal/cameralink` | camera-webrtc-server / virtual-camera-agent | Pion lab signaling and WHIP integration. |
| Camera control | `internal/cameras/control.go` and connectivity adapter | camera platform + device/lab agent | Narrow lab command set. |
| Camera simulator | `internal/virtualcamera`, `internal/virtualcameralab` | virtual-camera-lab, MediaMTX, FFmpeg | Test environment, not branded ODM. |
| Media router | MediaMTX | container now; future managed media plane | Lab configuration only. |
| Talkback | `internal/cameratalkback` + browser PoC | isolated MediaMTX/Pion | Synthetic/local proof only. |
| Subscriber UI | existing portal and `simulators/mobile-client` | browser | Demo identity and iframe limits. |
| ISP persistence | `internal/repository/postgres` | PostgreSQL | Not evidence of camera registry persistence. |
| ISP management | `cmd/isp-platform`, web integration | separate process/profile | Optional adapter, not camera core. |

## Deployment component classification

| Thing | Type | Present state |
|---|---|---|
| `isp_management_abstraction` | Go module/repository boundary | Shared module; camera-only binary/profile exists. |
| `camera-platform` | Deployable Go process | API/catalog/media-grant/control composition. |
| `mediamtx` | Third-party runtime service | Lab configuration permits broad local access; not production. |
| `virtual-camera-lab` | Test-only service | FFmpeg publisher manager and test fault hooks. |
| `camera-device-agent` | Go process | Development bridge, not ODM firmware. |
| Optional legacy edge | Future deployable gateway | Not implemented; separate qualification. |
| ISP IdP/OSS/BSS | External integration | Optional; not implemented for camera product. |
| TURN | External infrastructure | No production deployment evidence. |
