#!/bin/sh
# Answers with the text pieces in $HOME/pieces, one per line, in one agent
# message. Then it completes the turn like fake-codex-answer.sh when
# $HOME/finish exists, fails when $HOME/fail exists, and otherwise keeps
# running, as a model that keeps writing would.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
while IFS= read -r piece; do
	delta msg_1 "$piece"
done < "$HOME/pieces"
if [ -e "$HOME/finish" ]; then
	usage
	completed
elif [ -e "$HOME/fail" ]; then
	fail '{"responseTooManyFailedAttempts":{"httpStatusCode":500}}'
fi
stay_alive
