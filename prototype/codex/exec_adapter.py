"""PROTOTYPE, throwaway. Codex adapter that drives `codex exec --json`."""

import json
import subprocess

import common

call = common.read_call()
system, prompt = common.prompt_parts(call)
argv = ["codex", "exec", "--json", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only",
        "--ignore-user-config", "-m", common.cli_model(call), *common.ISOLATION]
if system:
    argv += ["-c", "developer_instructions=" + json.dumps(system)]
argv.append("-")  # read the prompt from stdin

child = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.DEVNULL, text=True, start_new_session=True)
common.stop_on_sigterm(child)
child.stdin.write(prompt)
child.stdin.close()

usage = None
sent_text = False
for line in child.stdout:
    event = json.loads(line)
    kind = event.get("type")
    item = event.get("item") or {}
    if kind == "item.completed" and item.get("type") == "agent_message":
        # exec has no deltas: each agent message arrives whole.
        text = ("\n\n" if sent_text else "") + item.get("text", "")
        common.emit("contentBlockDelta", {"delta": {"text": text}})
        sent_text = True
    elif kind == "error" and "401" in event.get("message", ""):
        common.fail("accessDenied", "Codex is not signed in; run `codex login`.", child)
    elif kind == "turn.failed":
        message = (event.get("error") or {}).get("message", "")
        if "usage limit" in message.lower() or "429" in message:
            common.fail("throttling", "Codex usage limit reached.", child)
        common.fail("modelError", "Codex failed.", child)
    elif kind == "turn.completed":
        usage = event.get("usage")

child.wait()
common.emit("messageStop", {"stopReason": "end_turn"})
if usage:
    inp, out = usage.get("input_tokens", 0), usage.get("output_tokens", 0)
    common.emit("metadata", {"usage": {"inputTokens": inp, "outputTokens": out, "totalTokens": inp + out}})
