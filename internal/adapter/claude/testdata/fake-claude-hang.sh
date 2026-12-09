#!/bin/sh
# Records its PID and a child's PID, then runs until it is stopped.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
sleep 300 &
echo "$!" >> "$HOME/pids"
touch "$HOME/started"
wait
