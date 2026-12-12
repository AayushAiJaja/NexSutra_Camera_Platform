#!/bin/sh
# Print the NexSutra verification summary. --write also refreshes test_status.md.
exec python3 -I "$(dirname "$0")/tools/status.py" "$@"
