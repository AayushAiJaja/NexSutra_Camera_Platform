#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

: "${TALKBACK_PUBLISH_PASSWORD:=$(openssl rand -hex 24)}"
: "${TALKBACK_READER_PASSWORD:=$(openssl rand -hex 24)}"
export TALKBACK_PUBLISH_PASSWORD TALKBACK_READER_PASSWORD
PROJECT=${COMPOSE_PROJECT_NAME:-nexsutra-talkback-poc}
COMPOSE="docker compose -p $PROJECT -f docker-compose.talkback-poc.yml"

cleanup() {
	status=$?
	if [ "$status" -ne 0 ]; then
		$COMPOSE logs --tail=80 mediamtx-talkback >&2 || true
	fi
	$COMPOSE down --remove-orphans
	exit "$status"
}
trap cleanup EXIT INT TERM

$COMPOSE up -d --wait mediamtx-talkback
$COMPOSE --profile poc run --build --rm camera-talkback-poc run --duration 5s
$COMPOSE --profile poc run --build --rm camera-talkback-poc auth-check
$COMPOSE --profile test run --build --rm camera-talkback-test

