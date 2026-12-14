# Independent review findings — NEX-CAM-RTSP-CONTAINMENT-001

## Architecture and security review

The independent reviewer confirmed that `Manager.Start` and the lower-level FFmpeg launcher both fail closed before process creation, and that no API, environment or runtime configuration enables publishing. MediaMTX authentication/path checks, separate RTSP ingestion and ODM H.264→Pion/WHIP publishing remain unchanged.

- **P2, Mac device-listing child environment:** initial review found `--list-devices` launched FFmpeg before clearing inherited `RTSP_URL`. Closed by unsetting the variable before the branch and launching FFmpeg with `env -i PATH=...`; regression now covers user-info, query and fragment sentinels.
- **P2, standalone query credential bypass:** verification review found raw query strings passed the initial user-info-only guard. Closed by rejecting raw query and fragment components in the shared standalone validator; regression covers user-info, query and fragment forms for publish, healthcheck and Mac listing/publisher paths. Removing the guard was a targeted mutation and caused the query cases to fail.
- **Disposition:** no remaining material architecture/security defect. The restricted standalone URL forms and disabled virtual-lab publisher are documented. No media architecture redesign was introduced.

## Verification review

The independent verification reviewer confirmed the query/fragment guard closes the identified bypass and that the manager and lower-level launch checks prevent direct API/configuration bypass. The reviewer asked for Mac `--list-devices` query coverage and explicit evidence of standalone guard mutation; both were added. The final report/evidence now records user-info, query and fragment coverage plus the observed mutation failure.

- **P2, standalone query coverage:** closed by adding query and fragment sentinels to publisher, healthcheck, Mac publisher and Mac device-listing tests.
- **P2, mutation evidence:** closed by removing standalone query/fragment validation temporarily; the camera publisher, healthcheck and Mac publisher query cases failed as expected. The validator was restored and the final full standalone suite passed.
- **P2, REST capability discovery:** final review found `/v1/cameras/{id}/capabilities` still advertised MEDIA support while publishing was disabled. Closed by marking MEDIA unsupported and adding an authenticated REST regression alongside the command `streaming:false` assertion.
- **Disposition:** focused Go and Python regressions, script syntax, diff validation and mutation outcomes are recorded in `test-results.md`. Full runtime/Phase B qualification remains NOT RUN by task design. No unresolved verification finding remains.

## Disposition

No unresolved material review finding remains. Human owner acceptance of the exact published correction remains pending.
