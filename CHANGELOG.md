# Changelog

All notable changes to WorkOrch are documented in this file.

## [Unreleased]

### Added
- Built-in `workorch upgrade` subcommand (`--check`, `--version`, `--force`, `--repo`, `--from-dir`) with SHA-256 verification, proxy support, GitHub redirect fallback, semver selection for `--from-dir`, and Windows `.old` rename-swap self-replacement with startup cleanup.
- TaskFlow / ACP v1 integration hardening (`v2.17`): multi-root `PathFence` with `ErrPathDenied` denylist (including dangling symlink resolution) via `WORKORCH_ALLOWED_ROOTS`, `WORKORCH_DENIED_PATHS`, and `_meta.additionalRoots`; `WORKORCH_MODE`, `WORKORCH_MAX_LOOPS`, `WORKORCH_MODELS`, and `WORKORCH_DISABLE_GIT_CHECKPOINT` / `--no-checkpoint`; `read_only` delegate hard locks preventing local write/shell fallback; optional `git` tool `dir` restricted to allowed roots; ACP `_session/steering` with `_meta.steering.supported`; and `/undo` guards in read-only / disabled-checkpoint sessions.
- DeepSeek Chat Completions API alignment & multimodal vision (`v2.17` W6): `thinking` (`enabled`/`disabled`) with `none` and `max` effort levels across engine/TUI/ACP; `finish_reason` handling (`insufficient_system_resource` / `aborted` retry-or-error, `content_filter` / `delta.refusal` -> `refusal`); `reasoning_tokens` & `server_tool_use` metrics (persisted in trace); sanitized `user_id` & `/beta` endpoint support; `strict` tool schemas, `safety_check`, `title` (persisted to session meta), `deepseek_web_search` / `deepseek_read_url` with verbatim `server_tool_calls` passback & `annotations` / `server_tool_event`; multimodal `image`/`file` serialization across OpenAI Chat (`user` + `tool`), OpenAI Responses, Anthropic, and Gemini; and ACP `promptCapabilities.image = true`.

## [v0.1.0] - 2026-12-24

First public preview release of the pure-Go single-binary ReAct coding agent.

### Added
- **Single-binary pure-Go core** (`Go 1.26.x`, `CGO_ENABLED=0`, zero Node/frontend) with three shared entry modes: interactive TUI (`workorch`), headless single-turn (`workorch -p`), and standard ACP v1 stdio server (`workorch --acp`).
- **Synchronous ReAct engine** (`internal/agent`): `Plan`/`Build` modes, `errgroup`-parallel read-only tool calls preserving order, serial write/shell calls through the Permission Gate, 80% auto-compaction preserving KV-cache prefix, read-only `subagent`, and KV-cache-stable system prompts.
- **Streaming LLM providers** (`internal/llm`): OpenAI Chat, OpenAI Responses, Anthropic, and Gemini with bounded exponential backoff retries and `0600` HTTP error diagnostics.
- **Tools & MCP** (`internal/tools`, `internal/mcpclient`): 10 builtin atomic tools (`read_file`, `glob`, `grep`, `edit_file`, `write_file`, `shell` with `Setpgid` + `LogBuffer`, `git`, SSRF-safe `web_fetch`, `update_todo_list`, `subagent`), dynamic `mcp_<server>_<tool>` bridge over stdio/HTTP/SSE, and optional ACP client FS/Terminal delegation.
- **Permission & Session safety** (`internal/permission`, `internal/session`): `read_only`/`ask`/`full_auto` Gate with symlink-safe `PathFence`, `0600` append-only JSONL sessions lazily persisted via `NewLazy` on first record (no empty files on idle startup), and non-invasive Git `write-tree` checkpoints for `/undo`.
- **Interactive TUI & CLI** (`internal/tui`, `cmd/workorch`): responsive transparent-theme TUI, inline `y/a/n/r` approval overlay, `Ctrl+P` permission picker, non-blocking queued input while running, mouse drag selection / `Ctrl+Y` copy / `Ctrl+V` & right-click paste (native tools + GTK3 read fallback + OSC 52), slash commands (`/plan`, `/build`, `/perm`, `/model`, `/effort`, `/compact`, `/undo`, `/diff`, `/trace`, `/status`, `/skills`, `/mcp`, `/export`, `/init`, `/new`, `/sessions`, `/clear`, `/help`, `/exit`), local `!<cmd>`, plus `workorch doctor` and `workorch sessions [list|delete <id>]`.
- **Standard ACP v1 server** (`internal/acp`): `initialize` (`authMethods: []`, object-typed `sessionCapabilities`), `session/{new,load,resume,list,close,set_mode,set_config_option,prompt,cancel}`, `available_commands_update` (ordered after session response), full `session/load` history replay, `text`/`resource`/`resource_link` prompt blocks, structured `oldText`/`newText` diffs, `fs/*` & `terminal/*` delegation without silent fallback on client errors, and cancel-safe tool batching.
- **Cross-platform & Windows support**: split Unix (`Setpgid`/`SIGKILL`) and Windows (`CREATE_NEW_PROCESS_GROUP`/`taskkill /T /F`) process-tree management in `internal/tools` and `internal/mcpclient`, Windows PowerShell/`cmd` shell execution, UTF-8 PowerShell clipboard commands, Windows-aware `workorch doctor`, and ACP `terminal/create` shell selection.
- **Release & install tooling**: ldflags version injection (`--version`), multi-platform `make release` (`linux/darwin/windows × amd64/arm64` + `SHA256SUMS`), GitHub Actions `release.yml` & `windows-ci`, MIT `LICENSE`, and one-click install/upgrade scripts (`scripts/install.sh` & `scripts/install.ps1`).
