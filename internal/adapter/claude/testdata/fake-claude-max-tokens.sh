#!/bin/sh
# Reaches the output limit the way Claude Code 2.1.329 does with
# CLAUDE_CODE_MAX_OUTPUT_TOKENS=20: the message ends with max_tokens, then
# Claude Code asks again on its own, prints more text, and finally reports a
# failure. With $HOME/scenario set to tool, the limit falls inside a tool call.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
scenario="$(cat "$HOME/scenario" 2>/dev/null || true)"
status=failed
[ "$scenario" = tool ] && status=connected
emit "{\"type\":\"system\",\"subtype\":\"init\",\"tools\":[],\"mcp_servers\":[{\"name\":\"t\",\"status\":\"$status\"}],\"model\":\"claude-example\"}"
emit '{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_example","role":"assistant","content":[],"usage":{"input_tokens":2,"cache_creation_input_tokens":581,"cache_read_input_tokens":0,"output_tokens":6}}}}'
if [ "$scenario" = tool ]; then
	emit '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"mcp__t__get_weather","input":{}}}}'
	emit '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\": \"Tai"}}}'
else
	emit_text "Hello"
fi
emit '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"max_tokens","stop_sequence":null},"usage":{"input_tokens":2,"cache_creation_input_tokens":581,"cache_read_input_tokens":0,"output_tokens":20}}}'
emit '{"type":"stream_event","event":{"type":"message_stop"}}'
emit '{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_example_2","role":"assistant","content":[],"usage":{"input_tokens":4,"cache_creation_input_tokens":84,"cache_read_input_tokens":580,"output_tokens":2}}}}'
emit_text " again"
emit '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"max_tokens","stop_sequence":null},"usage":{"output_tokens":20}}}'
emit_failure "API Error: Claude's response exceeded the 20 output token maximum. To configure this behavior, set the CLAUDE_CODE_MAX_OUTPUT_TOKENS environment variable."
