# PROTOTYPE: codex exec vs codex app-server

Throwaway code. It lives on the `prototype/codex-exec-vs-app-server` branch only and is never merged.

Question: should the Codex adapter drive `codex exec --json` or `codex app-server` (JSON-RPC)?

Both prototypes implement just enough of the Floci cli backend protocol v1 (read the request from stdin, print ConverseStream events to stdout) for text conversations. `compare.py` runs the same cases through both against the real Codex CLI and prints a table.

```bash
python3 -I prototype/codex/compare.py --codex-home <a signed-in CODEX_HOME>
```

It uses a little of the subscription quota: about five model requests per prototype.
