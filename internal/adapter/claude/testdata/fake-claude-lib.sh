# Shared by the fake claude scripts; sourced, not run.
#
# Every fake records how it was called in $HOME, which the tests point at a
# temporary directory: argv (one argument per line), env, stdin, the system
# prompt, MCP, tools and history files it was given, and its own PID appended to
# pids. The stdout lines
# are written by hand in the shape Claude Code 2.1.x prints with
# --output-format stream-json --verbose --include-partial-messages.

record_call() {
	printf '%s\n' "$@" > "$HOME/argv"
	env > "$HOME/env"
	echo "$$" >> "$HOME/pids"
	while [ $# -gt 0 ]; do
		case "$1" in
		--system-prompt-file) cp "$2" "$HOME/system-prompt" ;;
		--mcp-config)
			cp "$2" "$HOME/mcp.json"
			cp "$(dirname "$2")/tools.json" "$HOME/tools.json"
			;;
		--resume) cp "$2" "$HOME/history.jsonl" ;;
		esac
		shift
	done
	cat > "$HOME/stdin"
}

emit() {
	printf '%s\n' "$1"
}

emit_init() {
	emit '{"type":"system","subtype":"init","cwd":"/tmp/example","session_id":"00000000-0000-0000-0000-000000000000","tools":[],"mcp_servers":[],"model":"claude-example"}'
	emit '{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_example","role":"assistant","content":[],"usage":{"input_tokens":3,"cache_creation_input_tokens":4,"cache_read_input_tokens":5,"output_tokens":1}}}}'
}

emit_text() {
	emit "{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"$1\"}}}"
}

# emit_success finishes the answer. $1, when given, is the stop_reason of the
# message_delta event as a JSON value, such as "end_turn" or null; without it
# no message_delta is printed.
emit_success() {
	emit '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
	if [ $# -gt 0 ]; then
		emit "{\"type\":\"stream_event\",\"event\":{\"type\":\"message_delta\",\"delta\":{\"stop_reason\":$1,\"stop_sequence\":null},\"usage\":{\"input_tokens\":3,\"cache_creation_input_tokens\":4,\"cache_read_input_tokens\":5,\"output_tokens\":3}}}"
	fi
	emit '{"type":"stream_event","event":{"type":"message_stop"}}'
	emit '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Hello, world"}]}}'
	emit '{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1767225600,"rateLimitType":"five_hour"}}'
	emit '{"type":"result","subtype":"success","is_error":false,"num_turns":1,"result":"Hello, world","session_id":"00000000-0000-0000-0000-000000000000","usage":{"input_tokens":3,"cache_creation_input_tokens":4,"cache_read_input_tokens":5,"output_tokens":3}}'
}

# emit_failure prints the result line Claude Code prints for a failed request
# and exits 1, as Claude Code does.
emit_failure() {
	emit "{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":true,\"num_turns\":1,\"result\":\"$1\",\"session_id\":\"00000000-0000-0000-0000-000000000000\"}"
	exit 1
}

# wait_for_file polls for a file the test creates.
wait_for_file() {
	while [ ! -e "$1" ]; do
		sleep 0.05
	done
}
