#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = ["boto3>=1.40"]
# ///
"""Call Floci's Bedrock Runtime with boto3 the way an application would.

Checks Converse, ConverseStream and a two-turn conversation against a Floci
whose cli backend runs agent-cli-adapters, and exits non-zero unless all
three answers are right. With --expect-timeout it instead checks that Floci's
request timeout fires. Steps: docs/runbook/runbook-acceptance.md.
"""

import argparse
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
        config=Config(read_timeout=330, retries={"max_attempts": 1}),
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

    return 1 if failures else 0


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
