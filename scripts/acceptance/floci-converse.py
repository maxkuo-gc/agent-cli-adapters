#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = ["boto3>=1.40"]
# ///
"""Call Floci's Bedrock Runtime with boto3 the way an application would.

Checks Converse, ConverseStream, a two-turn conversation and a tool loop
through Converse, ConverseStream and InvokeModel against a Floci whose cli
backend runs agent-cli-adapters, and exits non-zero unless every answer is
right. With --expect-timeout it instead checks that Floci's
request timeout fires. Steps: docs/runbook/runbook-acceptance.md.
"""

import argparse
import json
import sys
import time

import boto3
from botocore.config import Config


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--endpoint", default="http://localhost:4566")
    parser.add_argument("--model-id", required=True)
    parser.add_argument(
        "--expect-timeout",
        action="store_true",
        help="ask for an answer too long to finish within a short Floci request timeout, "
        "and pass only if Floci returns ModelTimeoutException",
    )
    args = parser.parse_args()

    client = boto3.client(
        "bedrock-runtime",
        endpoint_url=args.endpoint,
        region_name="us-east-1",
        aws_access_key_id="test",  # EXAMPLE: Floci does not check credentials
        aws_secret_access_key="test",  # EXAMPLE
        # Above Floci's 300 s request timeout, and no retry that would start the CLI again.
        config=Config(read_timeout=330, retries={"total_max_attempts": 1}),
    )
    if args.expect_timeout:
        return expect_timeout(client, args.model_id)
    failures = 0

    response = client.converse(
        modelId=args.model_id,
        system=[{"text": "Answer in one short sentence."}],
        messages=[{"role": "user", "content": [{"text": "What color is the sky on a clear day?"}]}],
    )
    text = response["output"]["message"]["content"][0]["text"]
    status = response["ResponseMetadata"]["HTTPStatusCode"]
    ok = status == 200 and text.strip() != ""
    failures += not ok
    print(f"converse: {'ok' if ok else 'FAILED'} (HTTP {status}, usage {response.get('usage')}): {text!r}")

    deltas, stopped = 0, False
    stream = client.converse_stream(
        modelId=args.model_id,
        messages=[{"role": "user", "content": [{"text": "Count from one to five in words."}]}],
    )
    for event in stream["stream"]:
        deltas += "contentBlockDelta" in event
        stopped = stopped or "messageStop" in event
    ok = deltas >= 1 and stopped
    failures += not ok
    print(f"converse_stream: {'ok' if ok else 'FAILED'} ({deltas} deltas, messageStop {stopped})")

    response = client.converse(
        modelId=args.model_id,
        messages=[
            {"role": "user", "content": [{"text": "Remember the number 7316. Reply only with OK."}]},
            {"role": "assistant", "content": [{"text": "OK"}]},
            {"role": "user", "content": [{"text": "Which number did I ask you to remember? Reply with the number only."}]},
        ],
    )
    text = response["output"]["message"]["content"][0]["text"]
    ok = "7316" in text
    failures += not ok
    print(f"multi-turn: {'ok' if ok else 'FAILED'}: {text!r}")

    invoke = openai_turn if "openai." in args.model_id else anthropic_turn
    for name, turn in (("converse", converse_turn), ("converse_stream", stream_turn), ("invoke_model", invoke)):
        failures += not tool_loop(name, lambda *a, turn=turn: turn(client, args.model_id, *a))
    return 1 if failures else 0


QUESTION = "What is the weather in Taipei? Use the tool, then tell me the station code."
SCHEMA = {"type": "object", "properties": {"city": {"type": "string"}}, "required": ["city"]}
DESCRIPTION = "Get the current weather for one city."


def tool_loop(name: str, turn) -> bool:
    """Run two turns: the model calls the tool, gets a result with a marker, and answers with it.

    turn takes the earlier calls and their results, and returns the stop
    reason, the text and the calls as (id, name, input).
    """
    reason, _, calls = turn([], [])
    if reason != "tool_use" or not calls or any(c[1] != "get_weather" or "city" not in c[2] for c in calls):
        print(f"tools, {name}: FAILED (first turn: {reason}, calls {calls})")
        return False
    reason, text, again = turn(calls, ["25C and sunny, station QX-7316"] * len(calls))
    ok = reason == "end_turn" and not again and "QX-7316" in text
    print(f"tools, {name}: {'ok' if ok else 'FAILED'} ({len(calls)} call, then {reason}): {text!r}")
    return ok


def converse_request(model_id: str, calls, results) -> dict:
    messages = [{"role": "user", "content": [{"text": QUESTION}]}]
    if calls:
        uses = [{"toolUse": {"toolUseId": i, "name": n, "input": a}} for i, n, a in calls]
        answers = [
            {"toolResult": {"toolUseId": c[0], "content": [{"text": r}]}} for c, r in zip(calls, results, strict=True)
        ]
        messages += [{"role": "assistant", "content": uses}, {"role": "user", "content": answers}]
    tool = {"name": "get_weather", "description": DESCRIPTION, "inputSchema": {"json": SCHEMA}}
    return {"modelId": model_id, "messages": messages, "toolConfig": {"tools": [{"toolSpec": tool}]}}


def converse_turn(client, model_id: str, calls, results):
    response = client.converse(**converse_request(model_id, calls, results))
    content = response["output"]["message"]["content"]
    uses = [b["toolUse"] for b in content if "toolUse" in b]
    text = "".join(b.get("text", "") for b in content)
    return response["stopReason"], text, [(u["toolUseId"], u["name"], u["input"]) for u in uses]


def stream_turn(client, model_id: str, calls, results):
    reason, text, uses = None, "", []
    for event in client.converse_stream(**converse_request(model_id, calls, results))["stream"]:
        if "contentBlockStart" in event:
            use = event["contentBlockStart"]["start"]["toolUse"]
            uses.append([use["toolUseId"], use["name"], ""])
        elif "contentBlockDelta" in event:
            delta = event["contentBlockDelta"]["delta"]
            text += delta.get("text", "")
            if "toolUse" in delta:
                uses[-1][2] += delta["toolUse"]["input"]
        elif "messageStop" in event:
            reason = event["messageStop"]["stopReason"]
    return reason, text, [(i, n, json.loads(a)) for i, n, a in uses]


def anthropic_turn(client, model_id: str, calls, results):
    messages = [{"role": "user", "content": QUESTION}]
    if calls:
        uses = [{"type": "tool_use", "id": i, "name": n, "input": a} for i, n, a in calls]
        answers = [
            {"type": "tool_result", "tool_use_id": c[0], "content": r} for c, r in zip(calls, results, strict=True)
        ]
        messages += [{"role": "assistant", "content": uses}, {"role": "user", "content": answers}]
    body = {
        "anthropic_version": "bedrock-2023-05-31",
        "max_tokens": 1000,
        "messages": messages,
        "tools": [{"name": "get_weather", "description": DESCRIPTION, "input_schema": SCHEMA}],
    }
    answer = json.loads(client.invoke_model(modelId=model_id, body=json.dumps(body))["body"].read())
    uses = [b for b in answer["content"] if b["type"] == "tool_use"]
    text = "".join(b.get("text", "") for b in answer["content"])
    return answer["stop_reason"], text, [(u["id"], u["name"], u["input"]) for u in uses]


def openai_turn(client, model_id: str, calls, results):
    messages = [{"role": "user", "content": QUESTION}]
    if calls:
        uses = [
            {"id": i, "type": "function", "function": {"name": n, "arguments": json.dumps(a)}} for i, n, a in calls
        ]
        messages += [{"role": "assistant", "tool_calls": uses}]
        messages += [{"role": "tool", "tool_call_id": c[0], "content": r} for c, r in zip(calls, results, strict=True)]
    function = {"name": "get_weather", "description": DESCRIPTION, "parameters": SCHEMA}
    body = {"messages": messages, "tools": [{"type": "function", "function": function}]}
    choice = json.loads(client.invoke_model(modelId=model_id, body=json.dumps(body))["body"].read())["choices"][0]
    uses = [(u["id"], u["function"]) for u in choice["message"].get("tool_calls") or []]
    reason = {"tool_calls": "tool_use", "stop": "end_turn"}.get(choice["finish_reason"], choice["finish_reason"])
    return reason, choice["message"].get("content") or "", [(i, f["name"], json.loads(f["arguments"])) for i, f in uses]


def expect_timeout(client, model_id: str) -> int:
    """Check that Floci's request timeout fires and returns ModelTimeoutException.

    A short prompt can finish within a 2 s timeout, so whether it times out
    would depend on how fast the model answers that day. A 600-word story
    takes far longer.
    """
    start = time.monotonic()
    try:
        client.converse(
            modelId=model_id,
            messages=[
                {"role": "user", "content": [{"text": "Write a 600-word story about a lighthouse."}]}
            ],
        )
    except client.exceptions.ModelTimeoutException:
        print(f"timeout: ok (ModelTimeoutException after {time.monotonic() - start:.1f} s)")
        return 0
    print(
        f"timeout: FAILED (the answer finished after {time.monotonic() - start:.1f} s; "
        "start Floci with a short FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_REQUEST_TIMEOUT_SECONDS)"
    )
    return 1


if __name__ == "__main__":
    sys.exit(main())
