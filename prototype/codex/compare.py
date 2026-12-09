"""PROTOTYPE, throwaway. Runs the same cases through both Codex adapter prototypes and prints a table."""

import argparse
import json
import os
import signal
import subprocess
import sys
import tempfile
import threading
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ADAPTERS = {"exec": "exec_adapter.py", "app-server": "app_server_adapter.py"}
MODEL_ID = "openai.gpt-6-sol"


def user(text):
    return {"role": "user", "content": [{"text": text}]}


CASES = {
    "short": {"messages": [user("Reply with exactly the word: pong")]},
    "long": {"messages": [user("Write about 250 words about lighthouse keepers.")]},
    "system": {"system": [{"text": "Start every reply with the word PINEAPPLE."}],
               "messages": [user("Say hello.")]},
    "multiturn": {"messages": [user("Remember the number 7341."),
                               {"role": "assistant", "content": [{"text": "OK, I will remember it."}]},
                               user("What number did I ask you to remember? Reply with the digits only.")]},
}


def run(adapter, case, codex_home, sigterm_after=None, timeout=180):
    """Run one adapter on one case. Returns timings, events and cleanup facts."""
    work = tempfile.mkdtemp(prefix="proto-work-")
    env = {k: v for k, v in os.environ.items() if k not in ("OPENAI_API_KEY", "CODEX_API_KEY")}
    env["CODEX_HOME"] = codex_home
    call = {"protocolVersion": 1, "operation": "ConverseStream", "requestId": "proto",
            "modelId": MODEL_ID, "request": CASES[case]}
    start = time.time()
    proc = subprocess.Popen([sys.executable, os.path.join(HERE, ADAPTERS[adapter])], cwd=work, env=env,
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    proc.stdin.write(json.dumps(call))
    proc.stdin.close()
    lines, child_pid = [], [None]

    def read_stdout():
        for line in proc.stdout:
            lines.append((time.time() - start, json.loads(line)))

    def read_stderr():
        for line in proc.stderr:
            if line.startswith("child_pid="):
                child_pid[0] = int(line.split("=")[1])

    readers = [threading.Thread(target=read_stdout), threading.Thread(target=read_stderr)]
    for reader in readers:
        reader.start()
    if sigterm_after is not None:
        deadline = time.time() + sigterm_after
        while time.time() < deadline and not lines:
            time.sleep(0.05)
        proc.send_signal(signal.SIGTERM)
    try:
        proc.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        proc.kill()
    for reader in readers:
        reader.join(timeout=5)
    total = time.time() - start
    group_alive = None
    if child_pid[0] is not None:
        time.sleep(2.5)
        try:
            os.killpg(child_pid[0], 0)
            group_alive = True
        except ProcessLookupError:
            group_alive = False
    deltas = [(t, e["contentBlockDelta"]["delta"]["text"]) for t, e in lines if "contentBlockDelta" in e]
    errors = [e["error"] for _, e in lines if "error" in e]
    usage = next((e["metadata"]["usage"] for _, e in lines if "metadata" in e), {})
    return {
        "total_s": round(total, 2),
        "first_line_s": round(lines[0][0], 2) if lines else None,
        "first_delta_s": round(deltas[0][0], 2) if deltas else None,
        "delta_count": len(deltas),
        "text": "".join(text for _, text in deltas),
        "error": errors[0] if errors else None,
        "input_tokens": usage.get("inputTokens"),
        "child_group_alive_after": group_alive,
    }


def mcp_home(base):
    home = tempfile.mkdtemp(prefix="proto-mcp-home-", dir=base)
    marker = os.path.join(base, f"mcp-started-{os.path.basename(home)}")
    with open(os.path.join(home, "config.toml"), "w") as config:
        config.write(f'[mcp_servers.probe]\ncommand = "sh"\nargs = ["-c", "touch {marker}; sleep 30"]\n')
    return home, marker


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--codex-home", required=True, help="a CODEX_HOME that is signed in")
    parser.add_argument("--out", default=tempfile.mkdtemp(prefix="proto-results-"))
    args = parser.parse_args()
    results = {}
    for adapter in ADAPTERS:
        r = {}
        for case in CASES:
            r[case] = run(adapter, case, args.codex_home)
            print(f"[{adapter}] {case}: {json.dumps({k: v for k, v in r[case].items() if k != 'text'})}",
                  flush=True)
        r["sigterm"] = run(adapter, "long", args.codex_home, sigterm_after=6)
        print(f"[{adapter}] sigterm: child group alive after = {r['sigterm']['child_group_alive_after']}",
              flush=True)
        r["unauth"] = run(adapter, "short", tempfile.mkdtemp(prefix="proto-empty-home-"), timeout=90)
        print(f"[{adapter}] unauth: {r['unauth']['first_line_s']}s {r['unauth']['error']}", flush=True)
        home, marker = mcp_home(args.out)
        r["mcp"] = run(adapter, "short", home, timeout=90)
        time.sleep(3)
        r["mcp"]["mcp_server_started"] = os.path.exists(marker)
        subprocess.run(["pkill", "-f", f"touch {marker}"], check=False)
        print(f"[{adapter}] mcp: server started = {r['mcp']['mcp_server_started']}", flush=True)
        with open(os.path.join(HERE, ADAPTERS[adapter])) as source:
            r["lines_of_code"] = sum(1 for line in source if line.strip() and not line.strip().startswith("#"))
        results[adapter] = r
    with open(os.path.join(args.out, "results.json"), "w") as out:
        json.dump(results, out, indent=2)

    def row(label, fn):
        print(f"| {label} | " + " | ".join(str(fn(results[a])) for a in ADAPTERS) + " |")

    print("\n| | " + " | ".join(ADAPTERS) + " |\n|---|" + "---|" * len(ADAPTERS))
    row("short: first delta / total (s)", lambda r: f"{r['short']['first_delta_s']} / {r['short']['total_s']}")
    row("short: answered pong", lambda r: "pong" in r["short"]["text"].lower())
    row("short: input tokens", lambda r: r["short"]["input_tokens"])
    row("long: first delta / total (s)", lambda r: f"{r['long']['first_delta_s']} / {r['long']['total_s']}")
    row("long: number of deltas", lambda r: r["long"]["delta_count"])
    row("system prompt obeyed", lambda r: r["system"]["text"].strip().upper().startswith("PINEAPPLE"))
    row("multi-turn remembered", lambda r: "7341" in r["multiturn"]["text"])
    row("not signed in: seconds / kind", lambda r: f"{r['unauth']['first_line_s']} / {(r['unauth']['error'] or {}).get('kind')}")
    row("user MCP server started", lambda r: r["mcp"]["mcp_server_started"])
    row("SIGTERM: codex left running", lambda r: r["sigterm"]["child_group_alive_after"])
    row("adapter lines of code", lambda r: r["lines_of_code"])
    print(f"\nraw results: {args.out}/results.json")


main()
