#!/bin/sh
set -eu

IFS= read -r url || [ -n "${url:-}" ] || exit 2
case "$url" in
  *'?'*|*'#'*)
    echo 'RTSP URLs with query or fragment components are disabled in this simulator' >&2
    exit 1
    ;;
esac
case "$url" in
  rtsp://*) authority=${url#rtsp://} ;;
  rtsps://*) authority=${url#rtsps://} ;;
  *) exit 2 ;;
esac
authority=${authority%%/*}
case "$authority" in
  *@*)
    echo 'credential-bearing RTSP URLs are disabled in this simulator' >&2
    exit 1
    ;;
esac
