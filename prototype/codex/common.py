"""PROTOTYPE, throwaway. Shared by both Codex adapter prototypes."""

import json
import os
import signal
import sys
import time


# The same isolation for both prototypes, so the comparison is only exec vs app-server.
ISOLATION = [
    "-c", 'model_reasoning_summary="none"', "-c", "project_doc_max_bytes=0",
    "-c", "skills.include_instructions=false", "-c", "include_environment_context=false",
    "-c", "include_permissions_instructions=false", "-c", "include_apps_instructions=false",
    "-c", "include_collaboration_mode_instructions=false", "-c", 'history.persistence="none"',
    "-c", "tools.experimental_request_user_input.enabled=false", "-c", "analytics.enabled=false",
    "--disable", "plugins", "--disable", "apps", "--disable", "image_generation",
    "--disable", "goals", "--disable", "hooks", "--disable", "shell_tool", "--disable", "view_image",
]


def read_call():
    return json.load(sys.stdin)


def prompt_parts(call):
    """Return (system, prompt). Several messages are flattened into one transcript."""
    request = call["request"]
    system = "\n\n".join(block["text"] for block in request.get("system", []) if "text" in block)
    messages = request["messages"]
    texts = ["\n".join(b["text"] for b in m["content"] if "text" in b) for m in messages]
    if len(messages) == 1:
        return system, texts[0]
    lines = [f"{'User' if m['role'] == 'user' else 'Assistant'}: {t}" for m, t in zip(messages, texts)]
    header = "Continue this conversation. Reply as the assistant to the last user message only.\n\n"
    return system, header + "\n\n".join(lines)


def cli_model(call):
    model_id = call["modelId"]
    return model_id.split("openai.", 1)[1] if "openai." in model_id else model_id


def emit(name, body):
    sys.stdout.write(json.dumps({name: body}) + "\n")
    sys.stdout.flush()


def fail(kind, message, child=None):
    emit("error", {"kind": kind, "message": message})
    if child is not None:
        stop_group(child)
    sys.exit(1)


def stop_group(child):
    """SIGTERM the child's process group, then SIGKILL it after 1.5 seconds."""
    for sig, grace in ((signal.SIGTERM, 1.5), (signal.SIGKILL, 0)):
        try:
            os.killpg(child.pid, sig)
        except ProcessLookupError:
            return
        deadline = time.time() + grace
        while time.time() < deadline and child.poll() is None:
            time.sleep(0.05)
        if child.poll() is not None:
            return


def stop_on_sigterm(child):
    def handler(signum, frame):
        stop_group(child)
        sys.exit(128 + signum)

    signal.signal(signal.SIGTERM, handler)
    print(f"child_pid={child.pid}", file=sys.stderr, flush=True)
