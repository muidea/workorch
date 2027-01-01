# AGENTS.md

This file provides guidance to coding agents working in `github.com/muidea/workorch`. Keep `CLAUDE.md` as a symlink to `AGENTS.md`.

## Architecture

WorkOrch is a pure-Go (`Go 1.26.x`, `CGO_ENABLED=0`, zero Node/frontend) single-binary ReAct coding agent. Three entry modes share the same `internal/agent`, `internal/session`, and `internal/permission` core:

- `workorch` — interactive Charm TUI (`internal/tui`)
- `workorch -p "<prompt>"` — headless single-turn execution
- `workorch --acp` — standard ACP v1 newline-delimited JSON-RPC 2.0 over `stdio` (`internal/acp`; `stdout` is strictly JSON-RPC only, diagnostics go to `stderr`)

| Path | Responsibility |
| --- | --- |
| `cmd/workorch` | Cobra CLI entrypoint (`workorch`, `-p`, `--acp`, `setup`, `doctor`, `skills`, `sessions [list\|delete]`, `upgrade`) and shared runtime wiring; `-p` headless binds a `DenyApprover`, so mutating tools require `--mode full_auto` |
| `internal/agent` | Synchronous ReAct loop, 9 `EventType`s / `EventSink`, `errgroup` parallel read-only calls preserving order, serial write/shell through Permission Gate, Plan/Build modes, multimodal `RunTurnBlocks`, `refusal` forwarding, 80% auto-compaction (fixed image token estimate), read-only `subagent` (with dynamic skills), dynamic `SetSkills`, KV-cache-stable system prompt |
| `internal/llm` | Streaming providers (OpenAI Chat, OpenAI Responses, Anthropic, Gemini) backed by shared `internal/netproxy` with multimodal `image` support, DeepSeek Chat Completions extensions (`thinking`/`none`/`max`, `user_id`, `/beta`, `strict` schema normalization, `deepseek_web_search`/`read_url` + verbatim `server_tool_calls`, `title`, `safety_check`), `<=3` exponential backoff retries (`1s->3s->8s`, `<=60s`), `0600` HTTP error diagnostics |
| `internal/netproxy` | Shared cross-platform proxy resolver & HTTP client/transport (`DefaultTransport`, `NewHTTPClient`, `ProxyFunc`, redacted `Describe`): loopback short-circuit, dynamic `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`/`NO_PROXY` (`socks://` -> `socks5://`), Windows WinHTTP PAC/WPAD/static + registry fallback (with bounded TTL `pacCache`), Linux GNOME/KDE & macOS `scutil` manual/PAC (`libproxy` `proxy` helper) |
| `internal/tools` | `ToolRegistry` (unknown-tool `availableTools` self-heal), 10 builtin atomic tools (`read_file`, `glob`, `grep`, `edit_file`, `write_file`, `shell` with `Setpgid` + `LogBuffer`, `git`, `web_fetch` SSRF-safe, `update_todo_list`, `subagent`), dynamic `mcp_<server>_<tool>` bridge, optional ACP FS/Terminal delegates (bypassing client `fs/read_text_file` for `readOnlyRoots`-only global skills) |
| `internal/permission` | `read_only` / `ask` / `full_auto` Gate, `Approver` interface, multi-root symlink-safe `PathFence` with thread-safe `readOnlyRoots` (for discovered skill dirs only, never `~/.skill-hub` root) and `ErrPathDenied` denylist |
| `internal/session` | Append-only JSONL (`0600` under `~/.workorch/sessions/<workspace_hash>/<session_id>.jsonl`, lazily created via `NewLazy` on first record so idle startups leave no empty files), non-invasive Git `write-tree` checkpoint & `/undo` via temporary `GIT_INDEX_FILE`, compaction & trace stats |
| `internal/config` | Single current multi-provider `[providers.<name>]` / structured `ModelConfig` `config.toml` / env (`WORKORCH_PROVIDERS_JSON`) / CLI loader with `${ENV_VAR}` expansion & `0600` atomic `SaveConfigFile`, `AGENTS.md`/`CLAUDE.md` discovery (symlink deduplicated), `DiscoverSkillsWithRoots` Markdown loader (project `.agents/skills` upward to `.git` + `allowedRoots` > `~/.workorch/skills` > `~/.skill-hub/global/skills`, symlink-dir following with cycle protection, multiline YAML/BOM frontmatter, `rules.go`), and `skill-hub` CLI bridge (`skillhub.go`, never auto-pushes) |
| `internal/mcpclient` | Session-scoped stdio and HTTP/SSE MCP client `Manager` (HTTP/SSE backed by shared `internal/netproxy`) |
| `internal/tui` | Bubbletea/Lipgloss/Glamour/Bubbles TUI, inline `y/a/n/r` `TerminalApprover` (with `Ctrl+Y` diff copy), non-blocking queued follow-up / mid-turn steering (`Enter` while running), local `!<cmd>` shell execution, masked API key input overlay & history redaction, clipboard support in `clipboard.go` (native tools + GTK3 read fallback + OSC 52 fallback, `Ctrl+Y` copy view, `Ctrl+V` / right-click paste, mouse drag selection in `selection.go`), interactive setup wizard (`setup_wizard.go`), `skill-hub` slash commands (`skills_commands.go`), slash commands (`/plan`, `/build`, `/perm`, `/setup`, `/provider`, `/model`, `/effort`, `/compact`, `/undo`, `/diff`, `/trace`, `/status`, `/skills`, `/mcp`, `/export`, `/init`, `/new`, `/sessions`, `/clear`, `/help`, `/exit`) |
| `internal/acp` | ACP v1 stdio JSON-RPC 2.0 server (`initialize` w/ `_meta.steering`, `_meta.providerInjection`, `_meta.providers` capabilities, & `promptCapabilities.image`, runtime-only `_meta.provider`/`_meta.providers` injection with persisted config fallback, two-layer provider/model capability exposure via `configOptions` descriptions + dynamic `effort` + redacted `_meta` incl. `_meta.skills`, `session/*`, `_session/steering`, `_meta.additionalRoots`, `/skills [reload]`, `session/update`, `session/request_permission`, optional `fs/*` and `terminal/*` client delegation with `read_only` hard locks) |

## Rules

1. **Single current contract**: Do not add legacy config compatibility layers, version switches, or historical format fallbacks unless explicitly requested.
2. **Pure Go interfaces**: Direct Go interface calls only; do not reintroduce EventHub, multi-module buses, Web consoles, or CGo dependencies.
3. **KV cache stability**: Keep the system prompt prefix deterministic (`base prompt + cwd + rules + skills + mode`); never inject timestamps, step counters, or dynamic todo lists into the system prompt. Keep registered tool specs sorted.
4. **Data & credential safety**: Never print or commit API keys, live `config/application.toml`, raw diagnostics, `.workorch-data/`, `.workorch-workspaces/`, or `docs/validation-reports/`. Keep `/docs/validation-reports/` in `.gitignore` and verify `git ls-files -- docs/validation-reports` is empty.
5. **Production LOC target**: Keep production Go code under `cmd/` and `internal/` lean (`<= 30,000` lines); the current total is `22,446` lines across `71` files (`find cmd internal -name '*.go' ! -name '*_test.go' -exec cat {} + | wc -l`).

## Commands

```bash
make fmt          # gofmt -w cmd internal
make fmt-check    # verify gofmt cleanliness
make vet          # go vet ./...
make test         # go test -count=1 ./...
make test-race    # go test -race -count=1 ./...
make build        # CGO_ENABLED=0 static build to ./bin/workorch (with version ldflags)
make install      # go install with version ldflags
make release      # cross-compile linux/darwin/windows × amd64/arm64 + SHA256SUMS into ./dist
make ci           # fmt-check + vet + test-race + build
make clean        # remove ./bin/workorch and ./dist
```
