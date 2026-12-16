#!/bin/sh
# Answers `codex debug models` with $HOME/catalog-answer and the exit code in
# $HOME/catalog-exit, or never when $HOME/catalog-hang exists. Anything else is
# the answer fake.
if [ "${1:-}" = debug ]; then
	echo "$$" >> "$HOME/pids"
	if [ -e "$HOME/catalog-hang" ]; then
		while :; do sleep 1; done
	fi
	cat "$HOME/catalog-answer"
	exit "$(cat "$HOME/catalog-exit")"
fi
. "$(dirname "$0")/fake-codex-answer.sh"
