# WorkOrch 侧对接 TaskFlow（ACP v1）收口方案（v2.17）

- **文档定位**：`[T1 / 特性设计]`（WorkOrch 仓独立收口蓝本与双仓集成契约参考；`W1`–`W6` 已于 `v0.2.0` 落地，`ProviderConfig.Models` 已于 `v0.3.0` 升级为结构化 `[]ModelConfig`）
- **核对基线**：`v0.4.0`（`master` @ `10fb6e5`）
- **目标仓库**：`https://github.com/muidea/workorch`（默认分支 `master`，纯 Go 单二进制，ACP v1 over stdio）
- **配套文档**：`design_v2.17_workorch_integration_taskflow_side.md`（位于外部 `muidea/task-flow` 仓库，对应侧改动清单 `T1`–`T8`）
- **统一收口门禁**：`make ci`（`fmt-check` + `vet` + `go test -race -count=1 ./...` + `build`）

---

## 1. 背景与 TaskFlow 运行环境说明

`workorch --acp` 已内置标准 **ACP v1（newline-delimited JSON-RPC 2.0 over stdio）** 服务端，以下能力已开箱兼容 TaskFlow：
- 生命周期：`initialize`、`session/{new,load,resume,list,close,set_mode,set_config_option,prompt,cancel}`；
- 流式事件：`agent_message_chunk`、`agent_thought_chunk`、`tool_call`、`tool_call_update`、`plan`、`config_option_update`；
- 客户端委派：`fs/read_text_file`、`fs/write_text_file`、`terminal/{create,output,wait_for_exit,kill,release}`；
- 配置选项：`model`（`category: "model"`）、`effort`（`category: "thought_level"`）、`mode`、`permission_mode`、`provider`。

为使 `workorch` 在 TaskFlow 中作为与 `agy` 平等的一等 ACP 引擎（含主开发会话与 `read_only` 独立自动评审）安全运行，需理解 TaskFlow 的**三目录隔离模型**：

| 目录变量 | 作用 | 对 WorkOrch 的影响 |
| --- | --- | --- |
| `$TASKFLOW_WORKSPACE_DIR`（`cwd`） | 权威文档、`artifacts/`、`drafts/`、`.taskflow/`（BuiltinGit 托管） | 作为 `session/new` 的 `cwd`，内部含敏感目录 `.taskflow/runtime` 及运行态状态 `.taskflow/runtime_state.json`，**禁止工具读取或修改**，也不应由 WorkOrch 创建 Git checkpoint 悬空对象。 |
| `$TASKFLOW_DATA_DIR` | 独立 Git 仓托管业务源码、脚本与构建产物 | 位于 `cwd` **之外**；已通过 `W1` 多根白名单（`WORKORCH_ALLOWED_ROOTS` / `_meta.additionalRoots`）合法纳管。 |
| `$TASKFLOW_TMP_DIR` | 临时附件（`chat-attachments/`）、过程缓存与 `runtime/` 只读凭据目录 | 位于 `cwd` **之外**；`chat-attachments/` 需可读取，而 `runtime*` 子目录必须严格列入敏感路径黑名单；WorkOrch 会话文件也应落盘在 `$TASKFLOW_TMP_DIR/workorch-sessions`。 |

> **关键安全前提**：TaskFlow 在 `spawn_read_only` 只读评审模式下会宣告 `clientCapabilities: { fs: { readTextFile: true, writeTextFile: false }, terminal: false }` 并在回调层拦截写与终端请求；WorkOrch 侧已通过 `W1`/`W2` 落地 `ModeReadOnly` 硬锁与多根/黑名单 `PathFence`，确保 `read_only` 会话绝不回退到本地 `os.WriteFile` / `runProcessGroup` 执行。

---

## 2. 双仓共享契约（Single Source of Truth）

以下契约由 `muidea/workorch` 与 `muidea/task-flow` 共同遵守，变更任何环境变量名、JSON-RPC 方法或语义须双仓同步更新。

### 2.1 启动与自动发现契约

- 启动命令：`workorch --acp`（`stdout` 仅输出单行 JSON-RPC 2.0，日志仅输出 `stderr`）。
- 官方默认安装路径（`auto_detect` 兼顾 `host_env` 派生 `PATH`）：
  - Linux / macOS：`~/.local/bin/workorch`
  - Windows：`%LOCALAPPDATA%\Programs\workorch\workorch.exe`

### 2.2 三目录与敏感路径围栏契约

| 环境变量（或等价协议字段） | 分隔与格式 | 语义与安全约束 |
| --- | --- | --- |
| `WORKORCH_ALLOWED_ROOTS`（及可选 `session/new` / `session/{load,resume}` `_meta.additionalRoots`） | `os.PathListSeparator`（Unix `:` / Windows `;`）分隔的绝对路径列表 | 与 `cwd` 并列视为**工作区内合法根目录**；TaskFlow 启动普通/评审会话时注入 `$TASKFLOW_DATA_DIR` 与 `$TASKFLOW_TMP_DIR`（`spawn_sandboxed` 不注入，仅保留沙箱目录）。`PathFence` 必须对主根与附加根均执行 `filepath.EvalSymlinks`（含最近存在祖先）防逃逸。 |
| `WORKORCH_DENIED_PATHS` | `os.PathListSeparator` 分隔的绝对路径或目录前缀列表 | 敏感路径硬黑名单（**优先级高于 `ALLOWED_ROOTS` 与 `full_auto`**）。TaskFlow 注入：`<ws>/.taskflow/runtime`、`<ws>/.taskflow/runtime_state.json`、`<tmp>/runtime`、`<tmp>/runtime.staging`、`<tmp>/runtime.old` 及 `.git` 写保护。匹配前必须对目标执行 symlink 解引用，阻止借由软链读取 SSH 私钥或运行态密钥文件。 |

### 2.3 权限模式与只读评审双保险契约

必须在**启动参数 + 环境变量 + 会话 `configOption` 切换**三层同时锁定 `permission_mode=read_only` 与 `mode=plan`。

| TaskFlow `AcpPermissionMode` | WorkOrch `mode`（`WORKORCH_MODE` / `session/set_mode`） | WorkOrch `permission_mode`（`WORKORCH_PERMISSION_MODE` / `session/set_config_option`） |
| --- | --- | --- |
| `ReadOnly`（独立自动评审 / 只读排查） | `plan` | `read_only`（硬拒一切写操作、非只读 `git`、以及全部 `shell`） |
| `AutoInWorkspace` | `build` | `full_auto`（仍受 `WORKORCH_DENIED_PATHS` 与越界审批约束） |
| `ApproveWrites` / `ApproveAll` | `build` | `ask`（写与命令经 `session/request_permission` 回调 TaskFlow） |

- `WORKORCH_MAX_LOOPS`：正整数（可选），控制单轮 ReAct 循环上限（未设置时保持 WorkOrch 默认 `40`；TaskFlow 默认可按 Profile/配置传如 `120`，避免复杂工程任务提前触发 `max_turn_requests`）。

### 2.4 轮中追加（Mid-Turn Steering）契约

- `initialize` 返回：`agentCapabilities._meta.steering = { "supported": true }`。
- 请求方法：`_session/steering`
  - 参数：`{ "sessionId": "<id>", "prompt": [PromptContentBlock, ...] }`
  - 行为：
    - 若对应会话不存在：返回 `-32602` (`unknown sessionId`)；
    - 若当前会话**无活跃轮次**（`as.cancelTurn == nil`）：返回 `-32600` (`no active prompt turn`)，供 TaskFlow 安全回退至 `queued_turns`；
    - 若当前会话**存在活跃轮次**：调用 `extractPromptText(params.Prompt)`（为空则返回 `-32602`），追加至 `as.engine.EnqueueInput(text)` 并立即返回 `{ "accepted": true }`（不中断活跃 KV 缓存，由 `Engine.RunTurn` 的 `injectQueued` 在下一步自动注入）。

### 2.5 LLM 端点与凭据托管契约

TaskFlow 侧将共享 `Endpoint` 资源映射为以下标准环境变量传入 `workorch --acp`：

| 环境变量 | 说明与格式 |
| --- | --- |
| `WORKORCH_PROVIDER` | `"openai"` / `"openai-responses"` / `"deepseek"` / `"anthropic"` / `"gemini"` |
| `WORKORCH_BASE_URL` | 已剥离 `/chat/completions`、`/completions`、`/responses`、`/v1/messages`、`/messages` 尾路径的 base URL（保留 `/v1`） |
| `WORKORCH_API_KEY` | 托管解密令牌（仅注入 `workorch --acp` 进程；TaskFlow `terminal/create` 会剥离该变量并经 `SecretRedactor` 脱敏，WorkOrch 自身日志与错误诊断亦不得回显明文） |
| `WORKORCH_MODEL` | 当前默认模型 ID |
| `WORKORCH_MODELS` | 逗号分隔的候选模型 ID 列表（如 `"gpt-4.1,o3,claude-sonnet-4"`），供 `configOptions[model].options` 透出 |
| `WORKORCH_REASONING_EFFORT` | `none` / `low` / `medium` / `high` / `max`（可选，`v0.2.0` 起支持 `none`/`max`） |

> 补充：自 `v0.3.0` 起，宿主亦可通过 `WORKORCH_PROVIDERS_JSON` 或 ACP `initialize` / `session/{new,load,resume}` 的 `_meta.provider` / `_meta.providers` 注入多 Provider 运行期配置（仅内存生效，不落盘覆盖 `config.toml`）。

### 2.6 会话隔离与 Git 生命周期契约

| 环境变量 | TaskFlow 注入值 | 目的 |
| --- | --- | --- |
| `WORKORCH_SESSION_DIR` | `$TASKFLOW_TMP_DIR/workorch-sessions` | 按工作区隔离 JSONL 会话文件，避免污染宿主机 `~/.workorch/sessions/`；跨节点迁移后目标节点无该文件时由 TaskFlow 自动降级为 `session/new` + 摘要恢复。 |
| `WORKORCH_DISABLE_GIT_CHECKPOINT` | `"1"`（及可选 CLI `--no-checkpoint`） | 禁用 WorkOrch `GitCheckpointManager` 的 `git add -A` + `git write-tree`，由 TaskFlow BuiltinGit / `git_workspace` 统一托管检查点与 `repack`，避免悬空对象与索引锁竞争。 |

---

## 3. WorkOrch 侧调整与完善清单（W1–W6，已于 v0.2.0 全部落地）

### W1 [P0] 多根 `PathFence` 与敏感路径黑名单（已完成，v0.2.0）

- **涉及文件**：
  - `internal/permission/pathfence.go`
  - `internal/config/config.go`
  - `internal/acp/protocol.go`、`internal/acp/server.go`
  - `internal/tools/glob.go`、`internal/tools/grep.go`、`internal/tools/read_file.go`、`internal/tools/edit_file.go`、`internal/tools/write_file.go`
- **改动要点**：
  1. `PathFence` 支持 `roots []string`（主 `cwd` + `additionalRoots`）与 `denied []string`（归一化 `EvalSymlinks`）；新增 `IsDenied(absPath string) bool` 与 `Resolve` 任一根命中判定（命中 `denied` 时返回 `ErrPathDenied` 或明确错误，禁止回退 `inWorkspace=true`）。
  2. `config.Config` 新增 `AllowedRoots []string`、`DeniedPaths []string`，由 `applyEnv` 解析 `WORKORCH_ALLOWED_ROOTS` 与 `WORKORCH_DENIED_PATHS`（使用 `filepath.SplitList`）。
  3. `SessionNewParams` / `SessionLoadParams` 支持可选 `_meta.additionalRoots`（仅允许绝对路径，与配置项合并去重）。
  4. `glob`/`grep` 遍历时跳过命中 `denied` 的目录与软链目标（防止进程内直读绕过 TaskFlow `fs/read_text_file` 黑名单）。
  5. `read_file`/`edit_file`/`write_file` 在委派前和本地兜底前均校验 `fence.IsDenied(abs)`。
- **验收单测**：
  - `TestPathFenceMultiRootAndDeniedSymlinkEscape`（覆盖主根、附加根 `DATA_DIR`、`TMP_DIR`、跨根相对路径、指向 `runtime/ssh/id_ed25519` 的软链拦截）；
  - `TestGlobGrepSkipDeniedRuntimeDirs`。

### W2 [P0] `ModeReadOnly` 硬锁、环境变量补齐与 `GitTool` 受控目录（已完成，v0.2.0）

- **涉及文件**：
  - `internal/config/config.go`
  - `internal/tools/git.go`、`internal/tools/shell.go`、`internal/tools/write_file.go`、`internal/tools/edit_file.go`
  - `internal/acp/server.go`
- **改动要点**：
  1. `applyEnv` 补齐解析 `WORKORCH_MODE`（`build|plan`）与 `WORKORCH_MAX_LOOPS`（正整数覆盖 `cfg.MaxLoopCount`）。
  2. `internal/acp/server.go` 的 `buildSession` 在 `s.cfg.Config.PermissionMode == "read_only"` 时显式确保 `permMode = permission.ModeReadOnly` 且禁止任何无审批本地回退；当客户端 `fs.writeTextFile == false` 或 `terminal == false` 且 `permMode == read_only` 时，工具直接返回 `read_only` 拒绝错误（绝不回退本地 `os.WriteFile` / `runProcessGroup`）。
  3. `internal/tools/git.go` 为 `gitArgs` 增加可选 `dir` 字段，经 `fence.Resolve(a.Dir)` 校验处于 `allowedRoots` 且非 `denied` 后设置命令工作目录，使只读评审可直接对 `$TASKFLOW_DATA_DIR` 执行 `git status`/`git diff`/`git log`。
  4. 核对 `internal/acp/server.go:tryHandleSlashCommand("/diff")` 与 `/undo` 在 `read_only` 模式下的边界（`/undo` 在 `read_only` 下必须拒绝恢复写入）。
- **验收单测**：
  - `TestACPReadOnlyBlocksLocalWriteAndShellFallback`（模拟 `clientCapabilities.fs.writeTextFile=false, terminal=false`）；
  - `TestGitToolOptionalDirInsideAllowedRootsOnly`。

### W3 [P1] ACP 轮中追加（`_session/steering`）（已完成，v0.2.0）

- **涉及文件**：
  - `internal/acp/protocol.go`
  - `internal/acp/server.go`
- **改动要点**：
  1. `AgentCapabilities` 增加 `Meta map[string]any \`json:"_meta,omitempty"\``，`handleInitialize` 返回 `Meta: map[string]any{"steering": map[string]any{"supported": true}}`。
  2. `HandleRequest` 增加 `case "_session/steering": return s.handleSessionSteering(params)`。
  3. `handleSessionSteering` 按 §2.4 契约校验 `sessionId`、活跃态（`as.cancelTurn != nil`）、非空 `extractPromptText(p.Prompt)`，调用 `as.engine.EnqueueInput(promptText)` 并返回 `map[string]any{"accepted": true}`。
- **验收单测**：
  - `TestACPSessionSteeringInjectsWhileActiveAndRejectsWhenIdle`。

### W4 [P1] 禁用内置 Git Checkpoint 开关（已完成，v0.2.0）

- **涉及文件**：
  - `internal/config/config.go`
  - `cmd/workorch/main.go`、`cmd/workorch/wiring.go`
  - `internal/acp/server.go`
- **改动要点**：
  1. `config.Config` 新增 `DisableGitCheckpoint bool`（解析 `WORKORCH_DISABLE_GIT_CHECKPOINT` 的 `1`/`true`/`yes`）及 CLI flag `--no-checkpoint`。
  2. `buildSession` 与 `wireRuntime` 在 `DisableGitCheckpoint == true` 时传 `Checkpointer: nil`（并在 `/undo` 时给出清晰提示 `"git checkpointing is disabled in this session"`）。
- **验收单测**：
  - `TestDisableGitCheckpointLeavesBuiltinGitUntouched`。

### W5 [P1] 候选模型列表透出（`ProviderConfig.Models` / `WORKORCH_MODELS`）（已完成，v0.2.0；v0.3.0 升级为结构化 `ModelConfig`）

- **涉及文件**：
  - `internal/config/config.go`、`internal/config/providers.go`
  - `internal/acp/server.go`
- **改动要点**：
  1. `v0.2.0` 落地 `ProviderConfig.Models` 与 `WORKORCH_MODELS`（逗号分隔去重去空）解析；`v0.3.0` 升级为结构化 `Models []ModelConfig \`toml:"models,omitempty" json:"models,omitempty"\``（支持 `id`、`contextWindow`、`maxTokens`、`reasoningEffort`，`WORKORCH_MODELS` 经 `mergeModelIDs` 合并，`ProviderConfig.ModelIDs()` 提供保序去重 ID 视图）。
  2. `sessionConfigOptions` 组装 `model` 下拉选项时按 `curModel -> defaultModel -> pc.ModelIDs()` 保序去重输出，并附带基于 `ModelConfig` 的参数描述，使 TaskFlow 下拉框零改造呈现完整模型列表。
- **验收单测**：
  - `TestACPSessionConfigOptionsIncludesConfiguredModels`。

### W6 [P2] 多模态图片输入（`type: "image"`）（已完成，v0.2.0）

- **涉及文件**：
  - `internal/acp/protocol.go`、`internal/acp/server.go`、`internal/agent/engine.go`、`internal/llm/*`
- **改动要点**：已于 `v0.2.0` 完成落地——`PromptContentBlock` 支持 `Data` / `MIMEType` / `Detail`（`type: "image"`），`handleInitialize` 已置 `PromptCapabilities.Image = true`，`handleSessionPrompt` 经 `extractPromptBlocks` 调用 `Engine.RunTurnBlocks`，并在 OpenAI Chat、OpenAI Responses、Anthropic、Gemini 流式 Provider 中支持多模态图片输入。
- **验收单测**：
  - `TestACPMultimodalImagePromptAndEffortOptions`（`internal/acp/acp_test.go`）。

---

## 4. 分批收口顺序与联调验收

### 4.1 WorkOrch 侧批次与 TaskFlow 对应项

| 批次 | WorkOrch 侧范围 | TaskFlow 对应项 | 里程碑产出 | 状态 |
| --- | --- | --- | --- | --- |
| **Batch 1（MVP + 安全红线）** | **W1**（多根 `PathFence` + `DENIED_PATHS`）、**W2**（`read_only` 硬锁 + `WORKORCH_MODE`/`MAX_LOOPS` + `GitTool.dir`）、**W4**（`DISABLE_GIT_CHECKPOINT`） | `T1`、`T3`、`T4` | 安全可信的 `workorch --acp` 接入：只读评审不越权、支持多根源码检索、不碰 `.taskflow/runtime` 与 BuiltinGit | 已完成（v0.2.0） |
| **Batch 2（深度融合）** | **W3**（`_session/steering`）、**W5**（`WORKORCH_MODELS`） | `T2`、`T5`、`T6`、`T8` | 完整支持轮中热追加与模型候选列表透出 | 已完成（v0.2.0；W5 于 v0.3.0 升级为 `ModelConfig`） |
| **Batch 3（体验增强）** | **W6**（`type: "image"`） | `T7` | 原生多模态图片输入 | 已完成（v0.2.0） |

### 4.2 交付门禁与真实双二进制联调验收

- **仓内 CI 门禁**：`make ci`（`fmt-check` + `vet` + `go test -race -count=1 ./...` + `build`）。
- **与 TaskFlow 联调验收 6 项**：
  1. **零配置发现**：`workorch --acp` 经 `initialize` 正常返回 `agentInfo.name="workorch"`、版本号与能力位。
  2. **三目录读写与黑名单**：允许读写 `WORKORCH_ALLOWED_ROOTS` 下源码；读取/遍历 `WORKORCH_DENIED_PATHS`（含软链绕过）均被硬拦截。
  3. **只读硬围栏**：`clientCapabilities.fs.writeTextFile=false, terminal=false` 且 `permission_mode=read_only` 时，可 `read_file`/`glob`/`grep`/`git diff`（含受控 `dir`），但 `write_file`/`edit_file`/`shell`/`/undo` 均被拒绝且绝不回退本地写盘。
  4. **轮中热追加**：活跃轮次调用 `_session/steering` 立即返回 `{"accepted": true}` 并在下一步注入；空闲态返回 `-32600`。
  5. **会话隔离与无悬空对象**：`WORKORCH_SESSION_DIR` 指向临时目录时 `~/.workorch/sessions/` 无写入；`WORKORCH_DISABLE_GIT_CHECKPOINT=1` 时不产生 `git write-tree` 悬空对象。
  6. **模型候选列表**：设置 `WORKORCH_MODELS` 后 `session/new` 返回的 `configOptions[model].options` 按序去重包含全部候选模型。
