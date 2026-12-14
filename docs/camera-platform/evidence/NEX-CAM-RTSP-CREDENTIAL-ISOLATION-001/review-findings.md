# Independent review findings

Both reviewers performed read-only diagnosis/design review from the exact task instruction commit. They made no edits and ran no tests.

## Architecture/security review

- Confirmed `Manager.Start` inserts publisher credentials into RTSP URL user-info and `launchFFmpeg` passes that URL as argv.
- Confirmed PR #6 empty child environment does not cure argv visibility; application error paths redact URLs but that does not cure argv visibility.
- Confirmed FFmpeg 9.0.2 RTSP muxer options do not define a separate username/password option, and no existing in-process RTSP client/libavformat binding is present in `go.mod`.
- Confirmed MediaMTX callback preserves exact configured publisher credential and path authorization.
- **Disposition:** no supported in-scope mechanism; stop implementation and present owner alternatives. Do not select `-user/-password`, a secret file, new proxy, or protocol replacement without an approved design.

## Verification review

- Confirmed current argv exposure, inherited PR #6 environment isolation, callback credential/path test coverage, and no code edits or runtime evidence in this task.
- **P2:** `Dockerfile.virtual-camera-lab` installs unpinned FFmpeg from Alpine 3.22; exact runtime FFmpeg version must be identified before a future implementation compatibility claim.
- **Phase B reachability:** the virtual-lab service is started as part of the Compose stack, but the approved Phase B runner's synthetic H.264 path feeds `pipe:1` into the Pion/WHIP path and does not invoke `virtual-lab.Manager.Start`. Report distinguishes stack inclusion from actual acceptance-path exercise.
- **Disposition:** secure remediation and authenticated runtime checks are blocked until the owner selects and approves an architecture/credential channel. No corrected-candidate PASS is claimed.

## Review conclusion

Both reviewers agree that URL/log redaction, credential environment variables, and unsupported CLI options do not satisfy the requested oracle. The owner must select a new scoped design before product implementation. Phase B's specific acceptance runner does not exercise this RTSP callsite, although the separate virtual-lab service is included in its Compose stack.
