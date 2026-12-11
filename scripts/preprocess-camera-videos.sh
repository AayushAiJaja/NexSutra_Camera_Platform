#!/bin/bash
set -euo pipefail

input_dir=${1:-"$(cd "$(dirname "$0")/../../sim_videos" && pwd)"}
output_dir=${2:-"$input_dir/optimized"}
force=0
selected=()
for argument in "${@:3}"; do
  if [[ "$argument" == "--force" ]]; then force=1; else selected+=("$argument"); fi
done

if [[ ! -d "$input_dir" ]]; then
  echo "Input directory not found: $input_dir" >&2
  exit 2
fi
command -v ffmpeg >/dev/null || { echo "ffmpeg is required" >&2; exit 2; }
command -v ffprobe >/dev/null || { echo "ffprobe is required" >&2; exit 2; }
mkdir -p "$output_dir"

found=0
for source in "$input_dir"/*; do
  [[ -f "$source" ]] || continue
  case "${source##*.}" in
    [mM][oO][vV]) ;;
    *) continue ;;
  esac
  if [[ ${#selected[@]} -gt 0 ]]; then
    include=0
    for requested in "${selected[@]}"; do [[ "$requested" == "$(basename "$source")" ]] && include=1; done
    [[ "$include" -eq 1 ]] || continue
  fi
  found=1
  name=$(basename "$source")
  stem=${name%.*}
  destination="$output_dir/$stem.mkv"
  if [[ -e "$destination" && "$force" -ne 1 ]]; then
    echo "SKIP existing optimized asset: $destination"
    continue
  fi
  temporary="$output_dir/.${stem}.tmp.$$.mkv"
  audio=$(ffprobe -v error -select_streams a:0 -show_entries stream=index -of csv=p=0 "$source" || true)
  common=( -hide_banner -loglevel warning )
  video=( -map 0:v:0 -vf 'scale=640:360:force_original_aspect_ratio=decrease,pad=640:360:(ow-iw)/2:(oh-ih)/2,fps=15,format=yuv420p' -c:v libvpx -deadline good -cpu-used 4 -threads 2 -b:v 600k )
  if [[ -n "$audio" ]]; then
    ffmpeg "${common[@]}" -y -i "$source" "${video[@]}" -map 0:a:0 -af 'aresample=async=1:first_pts=0' -ar 8000 -ac 1 -c:a pcm_mulaw -f matroska "$temporary"
  else
    ffmpeg "${common[@]}" -y -i "$source" -f lavfi -i 'anullsrc=r=8000:cl=mono' "${video[@]}" -map 1:a:0 -shortest -ar 8000 -ac 1 -c:a pcm_mulaw -f matroska "$temporary"
  fi
  mv -f "$temporary" "$destination"
  echo "CREATED $destination"
done

if [[ "$found" -eq 0 ]]; then
  echo "No MOV files found in: $input_dir" >&2
  exit 1
fi
