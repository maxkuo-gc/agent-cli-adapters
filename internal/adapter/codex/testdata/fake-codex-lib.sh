# Shared by the fake `codex app-server` scripts; sourced, not run.
#
# Every fake records how it was called in $HOME, which the tests point at a
# temporary directory: argv (one argument per line), env, its own PID appended
# to pids, and every JSON-RPC line it receives appended to rpc-in.jsonl. The
# lines it prints are written by hand in the shape codex-cli 0.170.0 sends.
# Request IDs are fixed: the adapter sends initialize, thread/start and
# turn/start as 1, 2 and 3; with history, thread/inject_items is 3 and
# turn/start 4.
#
# Before app-server the adapter runs `codex debug models`. This file answers it
# for every fake, with one model in the shape of the real catalog plus a field
# the adapter does not know. The catalog app-server is then given is copied to
# $HOME/catalog.json, because the adapter deletes its run directory.

if [ "${1:-}" = debug ]; then
	printf '%s\n' "$@" > "$HOME/debug-argv"
	env > "$HOME/debug-env"
	echo '{"models":[{"slug":"gpt-example","context_window":272000,"tool_mode":"code_mode_only","multi_agent_version":"v2","shell_type":"unified_exec","apply_patch_tool_type":"freeform","experimental_supported_tools":["clock"],"supports_search_tool":true,"use_responses_lite":true,"future_field":{"x":1}},{"slug":"gpt-example-2"}]}'
	exit 0
fi

record_call() {
	printf '%s\n' "$@" > "$HOME/argv"
	env > "$HOME/env"
	echo "$$" >> "$HOME/pids"
	for arg in "$@"; do
		case "$arg" in
		model_catalog_json=*)
			catalog="${arg#model_catalog_json=\"}"
			cp "${catalog%\"}" "$HOME/catalog.json"
			;;
		esac
	done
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
	expect_turn_start
	emit '{"method":"turn/started","params":{"threadId":"thr_example","turn":{"id":"turn_example"}}}'
}

# expect_turn_start reads turn/start, and thread/inject_items before it when the
# conversation has history, and answers both. The real app-server rejects an
# empty items list.
expect_turn_start() {
	next=3
	read_rpc
	case "$line" in
	*'"method":"thread/inject_items"'*'"items":[{'*)
		emit '{"id":3,"result":{}}'
		next=4
		read_rpc
		;;
	esac
	case "$line" in
	*"\"id\":$next,\"method\":\"turn/start\",\"params\":{\"threadId\":\"thr_example\""*) ;;
	*)
		echo "fake app-server: expected turn/start as request $next in: $line" >&2
		exit 9
		;;
	esac
	emit "{\"id\":$next,\"result\":{\"turn\":{\"id\":\"turn_example\",\"status\":\"inProgress\"}}}"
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
