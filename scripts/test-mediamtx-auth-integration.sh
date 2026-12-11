#!/bin/sh
set -eu

root_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
suffix="$$"
network="camera-media-auth-${suffix}"
runner="camera-auth-test-${suffix}"
mediamtx="camera-mediamtx-test-${suffix}"

cleanup() {
  docker rm -f "$runner" "$mediamtx" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

docker network create "$network" >/dev/null
docker run -d --name "$runner" --network "$network" --network-alias camera-auth-test \
  -v "$root_dir:/workspace" -w /workspace \
  -e MEDIAMTX_INTEGRATION=1 \
  -e MEDIAMTX_INTEGRATION_URL=http://mediamtx:8889 \
  -e MEDIAMTX_INTEGRATION_API_URL=http://mediamtx:9997 \
  golang:1.25 go test ./internal/camera/api -run '^TestMediaMTXExternalAuthAndRevocation$' -count=1 -v
docker run -d --name "$mediamtx" --network "$network" --network-alias mediamtx \
  -v "$root_dir/testdata/mediamtx.auth-integration.yml:/mediamtx.yml:ro" \
  bluenviron/mediamtx:1.21.1-ffmpeg >/dev/null

status=$(docker wait "$runner")
docker logs "$runner"
if [ "$status" -ne 0 ]; then
	 docker logs "$mediamtx"
  exit "$status"
fi
