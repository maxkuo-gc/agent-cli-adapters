#!/bin/sh
# Answers with the text pieces in $HOME/pieces, one per line. Then it ends the
# answer like fake-claude-answer.sh when $HOME/finish exists, fails when
# $HOME/fail exists, and otherwise waits until it is stopped, as a model that
# keeps writing would.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
while IFS= read -r piece; do
	emit_text "$piece"
done < "$HOME/pieces"
if [ -e "$HOME/finish" ]; then
	emit_success '"end_turn"'
elif [ -e "$HOME/fail" ]; then
	emit_failure "API Error: 500 Internal server error"
fi
wait_for_file "$HOME/never"
