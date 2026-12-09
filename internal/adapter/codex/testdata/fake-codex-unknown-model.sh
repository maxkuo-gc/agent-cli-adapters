#!/bin/sh
# Unknown model (observed: codex-cli 0.170.0 signed in with a ChatGPT account).
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
fail '"modelNotFound"'
stay_alive
