#!/bin/sh
# Calls the caller's tools, in the order Claude Code 2.1.337 prints the events
# with --max-turns 1 and --permission-mode dontAsk. $HOME/scenario says what
# the model does.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
scenario="$(cat "$HOME/scenario")"

status=connected
[ "$scenario" = not-connected ] && status=failed
emit "{\"type\":\"system\",\"subtype\":\"init\",\"tools\":[],\"mcp_servers\":[{\"name\":\"t\",\"status\":\"$status\"}],\"model\":\"claude-example\"}"
emit '{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_example","role":"assistant","content":[]}}}'

# call <index> <id> <name> <input piece>...: one tool call. The assistant line
# comes before content_block_stop, and the refusal of the call after it.
call() {
	index=$1 id=$2 name=$3
	shift 3
	emit "{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_start\",\"index\":$index,\"content_block\":{\"type\":\"tool_use\",\"id\":\"$id\",\"name\":\"$name\",\"input\":{}}}}"
	for piece in "$@"; do
		emit "{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_delta\",\"index\":$index,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"$piece\"}}}"
	done
	emit "{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"tool_use\",\"id\":\"$id\",\"name\":\"$name\",\"input\":{}}]}}"
	emit "{\"type\":\"stream_event\",\"event\":{\"type\":\"content_block_stop\",\"index\":$index}}"
	emit "{\"type\":\"system\",\"subtype\":\"permission_denied\",\"tool_name\":\"$name\",\"tool_use_id\":\"$id\"}"
	emit "{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":[{\"type\":\"tool_result\",\"tool_use_id\":\"$id\",\"is_error\":true,\"content\":\"refused\"}]}}"
}

tool_turn_end() {
	emit '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":9}}}'
	[ "$scenario" = no-result ] && exit 1
	emit '{"type":"stream_event","event":{"type":"message_stop"}}'
	emit '{"type":"result","subtype":"error_max_turns","is_error":true,"num_turns":2,"stop_reason":"tool_use","usage":{"input_tokens":3,"cache_creation_input_tokens":4,"cache_read_input_tokens":5,"output_tokens":9}}'
	exit 1
}

case "$scenario" in
text-only)
	emit_text "No tool needed."
	emit_success '"end_turn"'
	;;
text-first)
	emit '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Hm."}}}'
	emit_text "Let me check."
	emit '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
	call 2 toolu_1 mcp__t__get_weather '' '{\"city\":' ' \"Taipei\"}'
	tool_turn_end
	;;
two)
	call 0 toolu_1 mcp__t__get_weather '' '{\"city\": \"Taipei\"}'
	call 1 toolu_2 mcp__t__get_weather '{\"city\": \"Tokyo\"}'
	tool_turn_end
	;;
no-arguments)
	call 0 toolu_1 mcp__t__now ''
	tool_turn_end
	;;
foreign)
	call 0 toolu_1 Bash '{}'
	tool_turn_end
	;;
undefined)
	call 0 toolu_1 mcp__t__missing '{}'
	tool_turn_end
	;;
*)
	call 0 toolu_1 mcp__t__get_weather '{\"city\": \"Taipei\"}'
	tool_turn_end
	;;
esac
