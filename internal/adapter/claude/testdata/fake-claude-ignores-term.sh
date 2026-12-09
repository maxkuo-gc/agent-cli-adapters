#!/bin/sh
# Ignores SIGTERM, like a CLI stuck in a system call; only SIGKILL stops it and its child.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
trap "" TERM
sleep 300 &
echo "$!" >> "$HOME/pids"
touch "$HOME/started"
while :; do sleep 1; done
