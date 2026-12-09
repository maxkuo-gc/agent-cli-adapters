#!/bin/sh
# Input too long. Not observed; built from the error info names.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
fail '"contextWindowExceeded"'
stay_alive
