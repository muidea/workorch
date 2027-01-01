# Changelog

All notable changes to WorkOrch are documented in this file.

## [v0.5.3] - 2027-01-01

### Fixed
- Preserved vendor API key auto-detection (`DEEPSEEK_API_KEY` / `ANTHROPIC_API_KEY` / `GEMINI_API_KEY` / `OPENAI_API_KEY`) and `ReadinessNoConfig` reporting when `~/.workorch/config.toml` exists with only global settings (such as `permissionMode` persisted via `/perm`) and no `[providers]` or `defaultProvider` section (`internal/config/config.go`, `internal/config/providers.go`), without letting vendor keys hijack an explicit `WORKORCH_PROVIDER` or `defaultProvider`.

## [v0.5.2] - 2027-01-01

### Added
- Layered `Esc` cancellation for active TUI execution (`internal/tui/model.go`, `commands.go`, `skills_commands.go`): closes open modals/overlays/completions/visible selections first, cancels running agent turns, local `!<cmd>` shell runs, and async `/compact`, `/undo`, `/mcp reload`, and `/skills` operations while preserving draft input and clearing queued inputs, deduplicates repeated cancel presses with a `"Cancelling…"` status lock, separates approval `n` (single tool deny) from `Esc`/`Ctrl+C` (cancel active turn), and shows neutral cancellation notices.
- Persisted `/perm <read_only|ask|full_auto>` and `Ctrl+P` permission picker changes atomically (`0600`) to `config.toml` (`permissionMode`, preserving existing providers, `${ENV_VAR}` secret references, and MCP servers), keeping `/perm reset` session-only, surfacing `WORKORCH_PERMISSION_MODE` override hints when applicable, and degrading safely to session-only mode if the config file is unreadable/unwritable.

### Fixed
- Propagated `context.Canceled` cleanly through `mcpclient.Manager.ConnectAll`/`ListTools`, `wiredRuntime.ReloadMCP`, `session.GitCheckpointManager`, `config.SkillHubClient`, and TUI async slash command closures so cancelling `/mcp reload`, `/undo`, `/compact`, or `/skills` never misreports subprocess exit errors or auto-starts queued turns.
- Optimized mouse selection & right-click copy UX (`internal/tui/selection.go`, `model.go`, `commands.go`, `provider_commands.go`): right-clicking while a visible transcript selection is active (or mid-drag) copies and clears the selection instead of immediately pasting into the prompt, `Ctrl+Y` prefers visible selections before falling back to visible view, scrolled-out selections clear silently instead of blocking right-click paste/`Ctrl+Y`/`Esc`, and submitting input, starting a turn, or opening any modal/picker (`sessionsLoadedMsg`, `openPermPicker`, `openSetupWizard`, `openSecretPrompt`) clears active selection and drag state.

## [v0.5.1] - 2027-01-01

### Added
- Extracted shared cross-platform proxy package `internal/netproxy` (`DefaultTransport`, `NewHTTPClient`, `ProxyFunc`, redacted `Describe`) and wired it across all 4 LLM providers (`openai_chat`, `openai_responses`, `anthropic`, `gemini`), HTTP/SSE MCP client (`internal/mcpclient`), and `workorch upgrade`: loopback short-circuit, dynamic `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`/`NO_PROXY` (`socks://` -> `socks5://`), Windows WinHTTP PAC/WPAD/static + registry fallback (with bounded TTL `pacCache`), and Linux GNOME/KDE & macOS `scutil` manual/PAC (`libproxy` `proxy` helper).
- Added redacted `proxy:` status diagnostics to `workorch doctor` (including actionable warnings when OS PAC is configured without `libproxy-tools`).

### Fixed
- Fixed Windows PAC/WPAD proxy routing for LLM and MCP HTTP requests so proxy-only hosts no longer fail on local DNS lookup, and aligned Linux GNOME (`mode == 'manual'` without gating on deprecated `http.enabled`, honoring `ignore-hosts`) and KDE proxy detection.
- Prevented cancelled or timed-out request contexts from poisoning the 10s OS proxy cache on Unix/Windows or falling back to KDE after a cancelled GNOME probe.
- Hardened PAC security: stripped `User`, `RawQuery`, and `Fragment` (`sanitizeURLForPAC`) before calling `libproxy` or WinHTTP PAC, redacted malformed credentialed PAC/proxy URLs and parse errors across `Describe` and `ProxyFunc`, stopped invalid `libproxy` output from entering `pacCache`, and eliminated `seenURI`/`sawTarget` data races in proxy end-to-end tests.

## [v0.5.0] - 2026-12-31

### Added
- `skill-hub` skill management alignment (`internal/config/rules.go`, `internal/config/skillhub.go`): `DiscoverSkillsWithRoots` across project `.agents/skills` (walking upward to `.git` root + `allowedRoots` / ACP `_meta.additionalRoots`) > global `~/.workorch/skills` > global `~/.skill-hub/global/skills` (`SKILL_HUB_HOME`), recursive symlink-dir following with cycle protection, hidden/backup filtering, UTF-8 BOM + multiline YAML (`|`/`>`) + `metadata.version` frontmatter parsing, and cross-platform `SkillHubClient` CLI bridge (`status`, `list`, `use`+`apply`, `remove --yes`, `repo sync`+`apply`, never auto-pushes, graceful degradation when `skill-hub` is absent).
- Thread-safe `PathFence.readOnlyRoots` (`internal/permission/pathfence.go`) populated strictly with each discovered skill's own directory (`SkillReadOnlyRoots`) so `read_file`/`glob`/`grep` work seamlessly on global skills in `read_only`, `-p` headless, and ACP modes (bypassing ACP client `fs/read_text_file` delegation for `readOnlyRoots`-only global skills) while keeping mutating tools restricted to writable roots and `deniedPaths` highest priority.
- CLI `workorch skills [list|show|status|avail|use|remove|sync]`, `workorch doctor` `skill-hub` binary/version & skill scope checks, TUI `/skills [list|show|reload|status|avail|use|remove|sync]` (with `read_only`/`running` guards, async bridge, auto-reload, and Tab completion), dynamic `Engine.SetSkills` + `subagent` skill propagation, and ACP `_meta.skills`, `/status` skills summary, and `/skills [list|reload]`.

### Fixed
- Hardened skill discovery security: enforced `maxSkillWalkDepth = 8`, confined project/global skill roots and symlinks to workspace/`allowedRoots` or explicit global skill subtrees (`~/.workorch/skills`, `~/.skill-hub/global/skills`, `~/.skill-hub/repositories`), required `SKILL.md` basename and in-skill-dir containment for symlinked `SKILL.md`, blocked broad directories (`/`, `$HOME`, `~/.workorch`, `~/.skill-hub`) from `SkillReadOnlyRoots` and filesystem root from `PathFence.SetReadOnlyRoots`, stopped non-Git workspaces from walking upward beyond `baseRoot`, and aligned Windows case-insensitive denylist matching (`isPathWithinOS`) and Windows CI tests.
- Calibrated authoritative docs (`README.md`, `AGENTS.md`, `docs/README.md`, `docs/design_v2.17_workorch_integration_workorch_side.md`, `docs/plans/workorch_react_simplification_design.md`) to the current codebase baseline.

## [v0.4.0] - 2026-12-30

### Added
- Unified LLM provider readiness detection (`Config.CheckProviderReadiness()`, `ProviderConfig.EffectiveAPIKey()`, `ProviderConfig.HasCustomBaseURL()`), treating providers as ready when an API key is available or an explicit non-default `baseURL` is configured, and surfacing actionable diagnostics across TUI startup, `-p` headless fast-fail, and `workorch doctor` (while keeping `--acp` unblocked for host runtime injection).
- Interactive 4-step Bubbletea LLM provider setup wizard (`internal/tui/setup_wizard.go`) supporting 6 presets (OpenAI, Anthropic, DeepSeek, Gemini, OpenAI Responses, and Custom / OpenAI-Compatible), `net/url` endpoint validation, masked API key input with `${ENV_VAR}` detection and clipboard paste (`Ctrl+V` / right-click), single-attempt connectivity probing (`llm.ProbeProvider`, `MaxTokens: 16`, 15s timeout, `DisableRetry`, stale-probe protection), merge-safe `0600` config persistence, hot-reloading active engine and unpersisted lazy session metadata, auto-launch on unconfigured TTY startup (skippable via `--no-setup` or `Esc`), standalone `workorch setup` subcommand, and TUI `/setup` command.

## [v0.3.1] - 2026-12-25

### Added
- Automatic cross-platform system proxy detection for `workorch upgrade` (respects `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`/`NO_PROXY` first; falls back to Linux GNOME/KDE, macOS `scutil --proxy`, and Windows WinHTTP manual/PAC/WPAD with loopback short-circuit, 2s timeouts, and `reg query` fallback), plus underlying `api`/`redirect` error details when release lookup fails.

## [v0.3.0] - 2026-12-25

### Added
- Multi-provider `[providers.<name>]` configuration with structured per-model overrides (`ModelConfig`: `id`, `contextWindow`, `maxTokens`, `reasoningEffort`), `${ENV_VAR}` secret expansion (raw references preserved across saves), `0600` atomic `SaveConfigFile`, `WORKORCH_PROVIDERS_JSON`, and protocol-aware alias routing in `llm.NewProvider`.
- TUI `/provider` (`list`, `use`, `default`, `add`, `set`, `key` with masked input overlay, `remove`) and enhanced `/model` (`list`, `<id>`, `<provider>/<id>`, `add`, `remove`, `default`) with Tab completion, input history secret redaction, and dynamic subagent provider tracking.
- Runtime-only ACP v1 provider auto-injection (`initialize` & `session/{new,load,resume}` `_meta.provider` / `_meta.providers`, `_meta.providerInjection.supported = true`) that never modifies `config.toml` or leaks API keys into session logs, falling back to persisted `config.toml` when omitted.
- Two-layer ACP v1 provider/model capability exposure: enriched `configOptions` descriptions, protocol-aware dynamic `effort` filtering (omitted and rejecting non-default values on `anthropic`/`gemini`), and redacted `_meta.{activeProvider,activeModel,capabilities,providers}` descriptors (`configured` bool only, zero credential exposure).

### Fixed
- Preserved slash-containing gateway model IDs in TUI `/model`, added `cfgMu` synchronization for ACP `activeProvider`, cleared stale `reasoningEffort` and cross-provider model lists when switching ACP providers/models, blocked mouse drag/wheel during masked API key input, redacted `api_key=` in history, validated provider existence before `/provider set <name> key`, failed fast on invalid `WORKORCH_PROVIDERS_JSON`, and unified `models[]` `int`/`snake_case` parsing.

## [v0.2.0] - 2026-12-24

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
