#!/bin/sh
# Sends the first delta, then waits for $HOME/continue before finishing.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
delta msg_1 "Hello, "
wait_for_file "$HOME/continue"
delta msg_1 "world"
usage
completed
stay_alive
