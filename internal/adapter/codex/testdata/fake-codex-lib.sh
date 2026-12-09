# Shared by the fake `codex app-server` scripts; sourced, not run.
#
# Every fake records how it was called in $HOME, which the tests point at a
# temporary directory: argv (one argument per line), env, its own PID appended
# to pids, and every JSON-RPC line it receives appended to rpc-in.jsonl. The
# lines it prints are written by hand in the shape codex-cli 0.170.0 sends.
# Request IDs are fixed: the adapter sends initialize, thread/start and
# turn/start as 1, 2 and 3.

record_call() {
	printf '%s\n' "$@" > "$HOME/argv"
	env > "$HOME/env"
	echo "$$" >> "$HOME/pids"
}

emit() {
	printf '%s\n' "$1"
}

# read_rpc reads one line from the adapter and records it.
read_rpc() {
	IFS= read -r line || exit 0
	printf '%s\n' "$line" >> "$HOME/rpc-in.jsonl"
}

# expect_rpc <text>...: read one line and exit 9 unless it contains every text.
# The real app-server rejects requests out of order and unknown thread IDs.
expect_rpc() {
	read_rpc
	for want in "$@"; do
		case "$line" in
		*"$want"*) ;;
		*)
			echo "fake app-server: expected $want in: $line" >&2
			exit 9
			;;
		esac
	done
}

handshake() {
	expect_rpc '"id":1,"method":"initialize"'
	emit '{"id":1,"result":{"userAgent":"codex_example/0.170.0"}}'
	expect_rpc '"method":"initialized"'
	expect_rpc '"id":2,"method":"thread/start"'
	emit '{"id":2,"result":{"thread":{"id":"thr_example"},"model":"gpt-example"}}'
	emit '{"method":"thread/started","params":{"thread":{"id":"thr_example"}}}'
	expect_rpc '"id":3,"method":"turn/start"' '"threadId":"thr_example"'
	emit '{"id":3,"result":{"turn":{"id":"turn_example","status":"inProgress"}}}'
	emit '{"method":"turn/started","params":{"threadId":"thr_example","turn":{"id":"turn_example"}}}'
}

# delta <itemId> <text>
delta() {
	emit "{\"method\":\"item/agentMessage/delta\",\"params\":{\"threadId\":\"thr_example\",\"turnId\":\"turn_example\",\"itemId\":\"$1\",\"delta\":\"$2\"}}"
}

usage() {
	emit '{"method":"thread/tokenUsage/updated","params":{"threadId":"thr_example","turnId":"turn_example","tokenUsage":{"last":{"inputTokens":20,"cachedInputTokens":0,"outputTokens":4,"reasoningOutputTokens":0,"totalTokens":24},"total":{"inputTokens":20,"cachedInputTokens":0,"outputTokens":4,"reasoningOutputTokens":0,"totalTokens":24}}}}'
}

completed() {
	emit '{"method":"turn/completed","params":{"threadId":"thr_example","turn":{"id":"turn_example","status":"completed","error":null}}}'
}

# fail <codexErrorInfo JSON>: the error notification and the failed turn that
# follows it, as observed for modelNotFound.
fail() {
	emit "{\"method\":\"error\",\"params\":{\"error\":{\"message\":\"example failure\",\"codexErrorInfo\":$1,\"additionalDetails\":null},\"willRetry\":false,\"threadId\":\"thr_example\",\"turnId\":\"turn_example\"}}"
	emit "{\"method\":\"turn/completed\",\"params\":{\"threadId\":\"thr_example\",\"turn\":{\"id\":\"turn_example\",\"status\":\"failed\",\"error\":{\"message\":\"example failure\",\"codexErrorInfo\":$1}}}}"
}

# stay_alive keeps running like app-server, which does not exit after a turn.
stay_alive() {
	while IFS= read -r line; do
		printf '%s\n' "$line" >> "$HOME/rpc-in.jsonl"
	done
}

wait_for_file() {
	while [ ! -e "$1" ]; do
		sleep 0.05
	done
}
