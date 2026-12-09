# Results: codex exec vs codex app-server

Measured on macOS with codex-cli 0.170.0, model `gpt-6-sol`, one run per case, through `compare.py`.

| | exec | app-server |
|---|---|---|
| Short answer: first text / total (s) | 3.63 / 3.73 | 3.79 / 4.01 |
| Input tokens for the short answer | 9,905 | 6,280 |
| Long answer (~250 words): first text / total (s) | 10.28 / 10.37 | 4.70 / 9.54 |
| Long answer: number of deltas | 1 | 260 |
| System prompt obeyed | yes | yes |
| Multi-turn transcript remembered | yes | yes |
| Not signed in: time to error / kind | 0.86 / accessDenied | 1.23 / accessDenied (after the fix below) |
| MCP server from the user's config.toml started | no (`--ignore-user-config`) | no (`mcp_servers.<name>.enabled=false`) |
| Codex left running after SIGTERM | no | no |
| Adapter lines of code | 40 | about 80 |

Findings:

- exec has no deltas: each agent message arrives whole, so a long answer shows nothing for 10 seconds.
- app-server replaces Codex's base instructions with `baseInstructions`, so every request sends about 3,600 fewer input tokens (37% fewer for a short answer). exec can only add `developer_instructions` on top of them.
- Not signed in, app-server does not report `unauthorized`. It sends `error` notifications with `codexErrorInfo` `{"responseStreamDisconnected": {"httpStatusCode": 401}}` and `willRetry: true` from about 1 second, retries for 16 seconds, then fails with `{"httpConnectionFailed": {"httpStatusCode": 401}}`. The first run of the prototype only matched `unauthorized` and took 15.36 s to report a `modelError`; matching `httpStatusCode` 401 fixed it.
- exec cannot give the model caller-defined tools; app-server can (dynamic tools), which the next version needs.

Verdict: app-server. Twice the code, but streaming, fewer input tokens, structured errors and a path to tool calls.
