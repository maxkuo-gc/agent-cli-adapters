#!/bin/sh
# A failure that fits no other kind.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
fail '{"responseTooManyFailedAttempts":{"httpStatusCode":500}}'
stay_alive
