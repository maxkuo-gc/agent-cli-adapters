"""PROTOTYPE, throwaway. Codex adapter that drives `codex app-server` over JSON-RPC."""

import json
import os
import subprocess
import tomllib

import common

call = common.read_call()
system, prompt = common.prompt_parts(call)

# app-server has no --ignore-user-config: turn every MCP server in config.toml off instead.
codex_home = os.environ.get("CODEX_HOME") or os.path.expanduser("~/.codex")
disable_mcp = []
config_path = os.path.join(codex_home, "config.toml")
if os.path.exists(config_path):
    with open(config_path, "rb") as config_file:
        for name in tomllib.load(config_file).get("mcp_servers", {}):
            disable_mcp += ["-c", f"mcp_servers.{name}.enabled=false"]

argv = ["codex", "app-server", *common.ISOLATION, *disable_mcp]
child = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.DEVNULL, text=True, start_new_session=True)
common.stop_on_sigterm(child)


def send(message):
    child.stdin.write(json.dumps(message) + "\n")
    child.stdin.flush()


def messages():
    for line in child.stdout:
        message = json.loads(line)
        if "id" in message and "method" in message:
            # A request from app-server (for example an approval): refuse it.
            send({"id": message["id"], "error": {"code": -32601, "message": "not supported"}})
            continue
        yield message


def response(request_id):
    for message in messages():
        if message.get("id") == request_id:
            if "error" in message:
                common.fail("modelError", "Codex refused the request.", child)
            return message["result"]
    common.fail("modelError", "Codex exited early.", child)


def error_info(info):
    """codexErrorInfo is a name, or {name: {"httpStatusCode": ...}}. Returns (name, status)."""
    if isinstance(info, dict) and info:
        name = next(iter(info))
        detail = info[name] if isinstance(info[name], dict) else {}
        return name, detail.get("httpStatusCode")
    return info, None


send({"id": 1, "method": "initialize", "params": {
    "clientInfo": {"name": "agent-cli-adapters-prototype", "title": None, "version": "0"},
    "capabilities": {"experimentalApi": True, "requestAttestation": False}}})
response(1)
send({"method": "initialized"})
send({"id": 2, "method": "thread/start", "params": {
    "model": common.cli_model(call), "cwd": os.getcwd(), "ephemeral": True, "sandbox": "read-only",
    "approvalPolicy": "never", "baseInstructions": system or "You are a helpful assistant."}})
thread_id = response(2)["thread"]["id"]
send({"id": 3, "method": "turn/start", "params": {
    "threadId": thread_id, "summary": "none",
    "input": [{"type": "text", "text": prompt, "text_elements": []}]}})

usage = {}
for message in messages():
    method, params = message.get("method"), message.get("params") or {}
    if method == "item/agentMessage/delta" and params.get("delta"):
        common.emit("contentBlockDelta", {"delta": {"text": params["delta"]}})
    elif method == "thread/tokenUsage/updated":
        usage = (params.get("tokenUsage") or {}).get("last") or usage
    elif method in ("error", "turn/completed"):
        error = params.get("error") or (params.get("turn") or {}).get("error") or {}
        name, status = error_info(error.get("codexErrorInfo"))
        # Not signed in shows up as {"responseStreamDisconnected": {"httpStatusCode": 401}} with
        # willRetry true (codex-cli 0.170.0), not as "unauthorized": stop at the first one.
        if name == "unauthorized" or status == 401:
            common.fail("accessDenied", "Codex is not signed in; run `codex login`.", child)
        if method == "error" and params.get("willRetry"):
            continue
        if name in ("usageLimitExceeded", "rateLimitExceeded") or status == 429:
            common.fail("throttling", "Codex usage limit reached.", child)
        if name == "contextWindowExceeded":
            common.fail("validation", "Input is too long for requested model.", child)
        if method == "error" or (params.get("turn") or {}).get("status") == "failed":
            common.fail("modelError", "Codex failed.", child)
        break  # turn/completed

common.stop_group(child)
common.emit("messageStop", {"stopReason": "end_turn"})
if usage:
    inp, out = usage.get("inputTokens", 0), usage.get("outputTokens", 0)
    common.emit("metadata", {"usage": {"inputTokens": inp, "outputTokens": out, "totalTokens": inp + out}})
