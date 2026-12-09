#!/bin/sh
# Usage limit reached. The wording is a guess; no real output has been seen.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1767225600,"rateLimitType":"five_hour"}}'
emit_failure "Claude AI usage limit reached"
