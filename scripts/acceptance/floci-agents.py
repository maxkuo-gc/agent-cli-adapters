#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.12"
# dependencies = ["boto3>=1.40", "langchain-aws>=1.0", "strands-agents>=1.0"]
# ///
"""Run Strands and LangChain through Floci's Bedrock Runtime.

They send what a hand-written request does not: the history and toolChoice
values each framework builds. Exits non-zero unless the Strands agent runs its
tools and LangChain returns a structured answer. Steps:
docs/runbook/runbook-acceptance.md.
"""

import argparse
import os
import sys

import boto3
from botocore.config import Config
from langchain_aws import ChatBedrockConverse
from pydantic import BaseModel, Field
from strands import Agent, tool
from strands.models import BedrockModel

used: list[str] = []


@tool
def get_population(city: str) -> str:
    """Get the population of one city."""
    used.append(f"population:{city}")
    return {"taipei": "2,490,000 (source QX-7316)", "kaohsiung": "2,730,000 (source QX-9204)"}.get(
        city.lower().removesuffix(" city"), "unknown"
    )


@tool
def subtract(a: int, b: int) -> int:
    """Subtract b from a."""
    used.append(f"subtract:{a}-{b}")
    return a - b


class City(BaseModel):
    """Facts about a city."""

    name: str = Field(description="Name of the city")
    country: str
    founded_year: int


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--endpoint", default="http://localhost:4566")
    parser.add_argument("--model-id", required=True)
    args = parser.parse_args()
    # EXAMPLE: Floci does not check credentials.
    os.environ |= {"AWS_ACCESS_KEY_ID": "test", "AWS_SECRET_ACCESS_KEY": "test", "AWS_DEFAULT_REGION": "us-east-1"}
    config = Config(read_timeout=330, retries={"total_max_attempts": 1})
    failures = 0

    model = BedrockModel(
        model_id=args.model_id, region_name="us-east-1", endpoint_url=args.endpoint, boto_client_config=config
    )
    agent = Agent(model=model, tools=[get_population, subtract], callback_handler=None)
    answer = str(
        agent(
            "How many more people live in Kaohsiung than in Taipei? Look both up, compute the difference "
            "with the subtract tool, and list the source codes."
        )
    )
    ok = "QX-7316" in answer and "QX-9204" in answer and "240,000" in answer and any("subtract" in u for u in used)
    failures += not ok
    print(f"strands agent: {'ok' if ok else 'FAILED'} (tools {used}): {answer.strip()!r}")

    llm = ChatBedrockConverse(
        client=boto3.client("bedrock-runtime", region_name="us-east-1", endpoint_url=args.endpoint, config=config),
        model=args.model_id,
        provider="openai" if "openai." in args.model_id else "anthropic",
        region_name="us-east-1",
    )
    city = llm.with_structured_output(City).invoke("Kyoto, Japan, was founded as the capital in 794.")
    ok = isinstance(city, City) and city.name == "Kyoto" and city.founded_year == 794
    failures += not ok
    print(f"langchain with_structured_output: {'ok' if ok else 'FAILED'}: {city!r}")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
