#!/bin/sh
# Calls the caller's tools, in the order codex-cli 0.170.0 to 0.178.0 send the
# messages. $HOME/scenario says what happens.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
scenario="$(cat "$HOME/scenario")"

expect_rpc '"id":1,"method":"initialize"'
emit '{"id":1,"result":{"userAgent":"codex_example/0.170.0"}}'
expect_rpc '"method":"initialized"'
expect_rpc '"id":2,"method":"thread/start"' '"experimentalRawEvents":true' '"dynamicTools":[{"type":"function","name":"get_weather"'
emit '{"id":2,"result":{"thread":{"id":"thr_example"},"model":"gpt-example"}}'

# raw <call_id> <name> <arguments>: the model made a call.
raw() {
	emit "{\"method\":\"rawResponseItem/completed\",\"params\":{\"threadId\":\"thr_example\",\"turnId\":\"turn_example\",\"item\":{\"type\":\"function_call\",\"name\":\"$2\",\"arguments\":\"$3\",\"call_id\":\"$1\"}}}"
}

# request <id> <call_id> <name> <arguments>: Codex asks for the result.
request() {
	emit "{\"id\":$1,\"method\":\"item/tool/call\",\"params\":{\"threadId\":\"thr_example\",\"turnId\":\"turn_example\",\"callId\":\"$2\",\"tool\":\"$3\",\"arguments\":$4}}"
}

raw_completed() {
	emit '{"method":"rawResponse/completed","params":{"threadId":"thr_example","turnId":"turn_example","usage":{"totalTokens":133,"inputTokens":111,"cachedInputTokens":0,"outputTokens":22}}}'
}

# With history, thread/inject_items comes first, and Codex repeats the calls in
# it as raw items.
next=3
read_rpc
case "$line" in
*'"method":"thread/inject_items"'*)
	emit '{"id":3,"result":{}}'
	raw a1 get_weather '{\"city\":\"Taipei\"}'
	next=4
	read_rpc
	;;
esac
case "$line" in
*"\"id\":$next,\"method\":\"turn/start\""*) ;;
*)
	echo "fake app-server: expected turn/start as request $next in: $line" >&2
	exit 9
	;;
esac
emit "{\"id\":$next,\"result\":{\"turn\":{\"id\":\"turn_example\",\"status\":\"inProgress\"}}}"
emit '{"method":"rawResponseItem/completed","params":{"item":{"type":"message","role":"user","content":[]}}}'

case "$scenario" in
text-only)
	delta msg_1 "No tool needed."
	raw_completed
	usage
	completed
	;;
text-first)
	delta msg_1 "Let me check."
	raw c1 get_weather '{\"city\":\"Taipei\"}'
	request 0 c1 get_weather '{"city":"Taipei"}'
	raw_completed
	;;
late-request)
	# The last item/tool/call comes after the response has completed.
	raw c1 get_weather '{\"city\":\"Taipei\"}'
	raw c2 get_weather '{\"city\":\"Tokyo\"}'
	request 0 c1 get_weather '{"city":"Taipei"}'
	raw_completed
	request 1 c2 get_weather '{"city":"Tokyo"}'
	;;
no-raw-events)
	request 0 c1 get_weather '{"city":"Taipei"}'
	;;
no-raw-events-bad-input)
	request 0 c1 get_weather '[1]'
	;;
disconnected)
	raw c1 get_weather '{\"city\":\"Taipei\"}'
	request 0 c1 get_weather '{"city":"Taipei"}'
	;;
exits)
	raw c1 get_weather '{\"city\":\"Taipei\"}'
	exit 1
	;;
undefined)
	raw c1 missing '{}'
	;;
not-an-object)
	raw c1 get_weather '[1]'
	;;
not-json)
	raw c1 get_weather ''
	;;
esac
stay_alive
