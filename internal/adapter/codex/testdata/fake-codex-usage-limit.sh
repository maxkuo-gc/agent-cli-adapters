#!/bin/sh
# Usage limit reached. Not observed; built from the error info names.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"method":"account/rateLimits/updated","params":{"rateLimits":{"primary":{"usedPercent":100,"windowDurationMins":300,"resetsAt":1767225600},"secondary":null}}}'
fail '"usageLimitExceeded"'
stay_alive
