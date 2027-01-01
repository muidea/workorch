# WorkOrch ReAct 架构极简化重构设计说明书（纯 Go CLI/TUI + ACP v1 单二进制形态）

* **Status**: `implemented`（`R0`–`R2` 已于 `v0.1.0` 全部完成，并持续演进至 `v0.5.2`；纯 Go 单二进制 ReAct + CLI/TUI + ACP v1 架构已全面落地）
* **Type**: `architecture-pivot-and-simplification-design`
* **Document Version**: `v1.4`（校准 `R0`–`R2` 完成状态、当前基线代码规模与 `v0.2.0`–`v0.5.2` 新增 CLI/TUI/ACP 契约）
* **Last Verified**: `2027-01-01`
* **目标仓库**: `github.com/muidea/workorch`（当前核对基线 `v0.5.2`：`71` 个生产 Go 文件 / `22,659` 行生产代码，已达成 `<= 30,000` 行目标；重构前历史基线为 `HEAD = 7717421` 的 `1,816` 个生产 Go 文件 / `430,104` 行生产代码、`16` 单元、`249` 生产 EventHub Topics，已归档至分支 `archive/pre-react-20261224`）
* **技术栈锁定**: 纯 Go（`Go 1.26.x`，零 CGo、零 Node/前端构建链；TUI 采用 Charm 生态 `bubbletea` / `lipgloss` / `glamour`）
* **参考汲取**: `github.com/muidea/magicCodeAgent`（吸纳轻量工具注册、`update_todo_list`、软暂停、`Setpgid + LogBuffer` 与 `/trace` 统计思路，摒弃 XML 协议、EventHub 回调循环、Web UI 与 CGo DuckDB）
* **产品定位**: 轻量、通用、纯 Go 单二进制本地 ReAct 编程与工程交付智能体，提供 **交互式 CLI/TUI + 无头 `-p` + 标准 ACP v1（`--acp`）** 三种运行入口
* **建议仓内路径**: `docs/plans/workorch_react_simplification_design.md`

## 1. 战略目标、核心决策锁定与减重目标

### 1.1 架构范式切换与坚持 Go 路线的核心结论

重构启动前（历史基线 `HEAD = 7717421`），WorkOrch 曾维持 `430,104` 行生产代码与 `249` 个 EventHub Topics。本次重构已彻底告别重型多状态机编排与自建 Web Console，转向 **纯 Go 单二进制 ReAct 内核 + 标准 ACP（Agent Client Protocol v1）协议**：

* **坚持 Go 而非切 Rust**：ReAct 编程 Agent `98%+` 的耗时在 LLM 网络推理与外部测试命令，而非语言运行时；保留 Go 可直接抽离复用现仓 `blocks/{llm,file,shell,git,mcp,catalog}` 经过实战踩坑的流式解析、错误诊断与 MCP Client 资产，免去 2~3 倍的绿地重写周期，且 `context.Context` + goroutine 对 ACP 双向 stdio JSON-RPC 与流式取消极其契合。
* **纯 CLI/TUI + ACP v1 替代自建 Web UI**：彻底下线自建 Web Console、HTTP/SSE 服务与前端构建链（`make console-build` 退出历史）；本地终端使用内置 TUI，IDE/编辑器图形化集成通过标准 `workorch --acp` 一次打通。
* **极致减重与跨语言通用**：整块移除旧编排、249-Topic EventHub 与 Go 专属验证框架，**将生产代码量从 ~43 万行压降至 `<= 30,000` 行纯 Go 代码，CI 耗时压降至 `< 3` 分钟**，天然支持 Go / Python / TypeScript / Rust 等任意语言项目。

### 1.2 四条架构铁律

1. **三入口同核**：`workorch`（交互式 TUI）、`workorch -p "<prompt>"`（无头单次执行）、`workorch --acp`（ACP v1 stdio 服务端）共享完全一致的 `internal/agent`、`internal/session` 与 `internal/permission`。
2. **零 EventHub 跨模块总线**：彻底剥离 `magicEngine` 异步事件总线与 `249` Topics，全面改为 **纯 Go Interface 直接调用 + 进程内轻量事件接收接口 `agent.EventSink`（`9` 种事件）**。
3. **单前台主写线程 + 可选只读 Subagent**：同一会话保持单一 ReAct 主写循环，复杂大仓库检索可派生只读 `subagent`；多会话持久化与恢复由 Append-Only Session JSONL 统一承接。
4. **KV 缓存前缀稳定**：静态前缀（`System Prompt + Tool JSON Schemas + AGENTS.md/CLAUDE.md + Skills`）与追加式消息历史严格分离，压缩时仅折叠早期历史、不扰动静态前缀。

## 2. 存量资产去留与旧仓 `blocks/*` 精确抽离映射

### 2.1 整体去留边界

* **整体下线（`R2` 整块删除）**：`internal/modules/kernel/{orchestrator,workspace,governance}`、`internal/modules/blocks/{run,result,eventstream}`、`internal/modules/application/workorchd`、Web Console 前端源码与构建脚本、4 个 `workorch*contract` 包、249 Topic 契约、`scripts/generate-runtime-value-ops.go`、旧边界守卫脚本以及 `blocks/shell` 内 Go 专属 `workorch_validation/` / `go_module_closure` / AST 防绕行框架。
* **吸纳自 `magicCodeAgent` 的 4 项轻量实践**：`ToolRegistry` 单点自注册与未知工具返回 `availableTools` 自愈、`update_todo_list` 轻量待办工具、软步数上限 `MaxLoopCount` 触发 `Paused`、`Setpgid: true` 进程组管理 + 有界 `LogBuffer` + `/trace` 统计。

### 2.2 `R0` 阶段旧 `blocks/*` 精确抽离映射表

| 旧仓源目录 | 目标新包 | 抽离复用的纯逻辑 | 明确剥离丢弃的旧胶水（留在旧目录待 `R2` 删除） |
| :--- | :--- | :--- | :--- |
| `internal/modules/blocks/llm/biz/` | `internal/llm/` | OpenAI/Anthropic/Gemini/DeepSeek 流式客户端、原生 JSON `tool_calls` 增量拼装、Token/Cached Token 统计、`http_error_diagnostic_store.go` 落盘诊断 | EventHub 订阅注册、`workorchruntimecontract` 提示词组装与 `C0–C5` 快照适配器 |
| `internal/modules/blocks/file/biz/` | `internal/tools/` | 安全文件读取（行区间/二进制检测）、精确上下文 Diff 替换（`edit_file`）、原子文件写入（`write_file`）、`glob` / `grep` 检索 | `OwnerRevisionSet` 修订追踪、文件修改事件广播、`workorch_validation/` 写锁特判 |
| `internal/modules/blocks/shell/biz/` | `internal/tools/` | 通用子进程执行、`Setpgid` 进程组终止、有界环形缓冲 `LogBuffer`、超时控制 | `go_module_closure` 沙盒、Go AST 注释/退出扫描、`go-test-json` 协议解析、`native_check_structure.go` |
| `internal/modules/blocks/git/biz/` | `internal/tools/` & `internal/session/` | `git status/diff/log` 只读查询、`git write-tree` / `read-tree` 轻量树快照回滚 | CWI 级回滚 `after-image` 新鲜度对账、编排快照账本同步 |
| `internal/modules/blocks/mcp/biz/` | `internal/mcpclient/` | MCP Client 传输连接（stdio/SSE/HTTP）、工具列表发现与 `CallTool` 执行 | EventHub 命令包装、`$DATA_DIR/system/mcp-endpoints` 旧事件路由层（保留配置文件路径兼容读取） |
| `internal/modules/blocks/catalog/biz/` | `internal/config/` | `AGENTS.md` / `CLAUDE.md` 规则发现、Skills Markdown 加载（均位于 `rules.go`）、MCP Server 静态配置读取 | 复杂目录快照哈希、多单元只读投影缓存 |
| `internal/modules/blocks/web/biz/` | `internal/tools/` | 公开网页抓取与正文提取（`web_fetch`） | EventHub 命令适配层 |

## 3. 目标极简架构与包结构

```mermaid
flowchart TD
    TUI["CLI / TUI 交互层 (internal/tui)\n流式 Markdown / Diff / 行内审批 / Todo / 斜杠命令 / 复制粘贴"] <--> CORE
    ACP["ACP v1 协议层 (internal/acp, --acp)\nJSON-RPC 2.0 over stdio / session/* / request_permission"] <--> CORE

    subgraph CORE["单核 ReAct 引擎 (纯 Go Interface 直调)"]
        LOOP["internal/agent: 同步 ReAct Loop / Plan-Build / Compaction / Subagent"]
        PERM["internal/permission: 路径围栏 + 三档策略 + 可插拔 Approver"]
        TOOLS["internal/tools: ToolRegistry (10 原子工具 + 动态 MCP Client + 可选 ACP FS/Terminal 委派)"]
        LLM["internal/llm: 多模型流式 Provider + 传输退避重试 + HTTP 错误诊断"]
        SESS["internal/session: Append-Only Session JSONL + Git Checkpoint (/undo) + Trace"]
        CONF["internal/config: AGENTS.md / CLAUDE.md + Skills + MCP 配置"]
    end

    LOOP --> LLM
    LOOP --> PERM
    PERM --> TOOLS
    LOOP --> SESS
    LOOP --> CONF
```

```text
workorch/
├── cmd/workorch/               # 纯 Go 单二进制入口（默认 TUI；-p 无头单次执行；--acp；setup / doctor / sessions / upgrade 子命令）
└── internal/
    ├── agent/                  # 同步 ReAct Loop、Plan/Build、Subagent、上下文压缩、EventSink
    ├── llm/                    # 多厂商流式 Provider、传输退避重试（3次/60s）、HTTP 错误诊断落盘
    ├── tools/                  # ToolRegistry、10 个内置原子工具、MCP 动态工具桥接
    ├── permission/             # Read-Only / Ask / Full-Auto 策略、cwd 路径围栏、Approver 接口
    ├── session/                # Append-Only JSONL、--resume / session/load、Git Checkpoint、Trace 统计
    ├── config/                 # AGENTS.md / CLAUDE.md、Skills、模型与 MCP 配置加载
    ├── mcpclient/              # 本地与 ACP 会话级 MCP Server 生命周期管理
    ├── tui/                    # Charm TUI（流式渲染、Diff 预览、行内 y/a/n 审批、斜杠命令、视图复制/剪贴板粘贴）
    └── acp/                    # ACP v1（newline-delimited JSON-RPC 2.0 over stdio）协议适配层
```

## 4. `R0` 核心 Go 接口与数据结构契约（可直接照图编码）

### 4.1 `internal/llm`：统一流式模型接口

```go
type Role string // "system" | "user" | "assistant" | "tool"

type ContentBlock struct {
    Type       string `json:"type"`                  // "text" | "thinking" | "tool_use" | "tool_result"
    Text       string `json:"text,omitempty"`
    ToolCallID string `json:"tool_call_id,omitempty"`
    ToolName   string `json:"tool_name,omitempty"`
    Arguments  string `json:"arguments,omitempty"`   // raw JSON
    IsError    bool   `json:"is_error,omitempty"`
}

type Message struct {
    Role    Role           `json:"role"`
    Content []ContentBlock `json:"content"`
}

type Usage struct {
    InputTokens       int `json:"input_tokens"`
    CachedInputTokens int `json:"cached_input_tokens"`
    OutputTokens      int `json:"output_tokens"`
}

type StreamChunk struct {
    TextDelta     string
    ThinkingDelta string
    ToolCallDelta *ContentBlock // 完整或增量 tool_use
    Usage         *Usage
    StopReason    string        // "end_turn" | "tool_use" | "max_tokens"
}

type Provider interface {
    Name() string
    ContextWindow() int
    // Stream 内部处理 429/5xx/SSE 断流的指数退避重试（<=3次, 1s->3s->8s, <=60s）
    Stream(ctx context.Context, req ChatRequest, onChunk func(StreamChunk) error) (*Message, Usage, error)
}
```

### 4.2 `internal/tools`：单点注册原子工具契约

内置 **10 个原子工具**（`read_file`、`glob`、`grep`、`edit_file`、`write_file`、`shell`、`git`、`web_fetch`、`update_todo_list`、`subagent`）+ 动态挂载 `mcp_<server>_<tool>`：

```go
type Tool interface {
    Name() string
    Description() string
    JSONSchema() map[string]any
    IsReadOnly(args json.RawMessage) bool // 如 git status 为 true，git commit / shell 写命令为 false
    Preview(ctx context.Context, args json.RawMessage) (PreviewInfo, error) // 写入前生成 Diff / 目标路径供审批展示
    Execute(ctx context.Context, args json.RawMessage) (ToolResult, error)
}

type ToolResult struct {
    Output  string // 经 LogBuffer / 长度截断（<=16KB）的安全输出
    IsError bool   // 参数错误/未知工具/非零退出码均以 IsError=true 回喂模型自愈
}
```

### 4.3 `internal/permission`：路径围栏与可插拔审批闸门

```go
type Mode string // "read_only" | "ask" | "full_auto"

type Decision string // "allow_once" | "allow_session" | "deny"

type ApprovalRequest struct {
    SessionID   string
    ToolCallID  string
    ToolName    string
    Summary     string   // 人类可读摘要（命令或文件路径）
    DiffPreview string   // edit_file / write_file 写入前 Unified Diff
    RiskLevel   string   // "low" | "medium" | "high"
}

type ApprovalResponse struct {
    Decision Decision
    Reason   string // Deny 时可选附带原因，作为 tool_result 回喂模型调整方案
}

type Approver interface {
    Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)
}
```

* **工作区路径围栏**：所有相对路径基于会话绝对路径 `cwd` 解析并做 `filepath.EvalSymlinks` 归一化，防止符号链接穿越写到 `cwd` 之外；越界访问一律触发审批或拒绝。
* **双入口复用**：TUI 实现 `TerminalApprover`（行内 `y/a/n` 快捷键，附 `r` 反馈理由与 `Ctrl+Y` 复制完整审批 Diff）；ACP 模式实现 `ACPApprover`（向编辑器发送 `session/request_permission` JSON-RPC 反向请求并阻塞等待响应）。

### 4.4 `internal/session`：Append-Only JSONL 与 Git Checkpoint

落盘路径 `~/.workorch/sessions/<workspace_hash>/<session_id>.jsonl`（权限 `0600`），通过 `Store.NewLazy` **惰性创建**——启动、`session/new` 或 `/new` 未写入任何对话记录前不创建目录与空文件，首次 `Append` 时才落盘并先写入 `meta` 记录。每行一个带类型标签的 JSON 记录：

```go
type RecordType string // "meta" | "message" | "todo" | "checkpoint" | "trace" | "compact"

type Record struct {
    Seq       int64           `json:"seq"`
    Timestamp time.Time       `json:"ts"`
    Type      RecordType      `json:"type"`
    Payload   json.RawMessage `json:"payload"`
}
```

* **`checkpoint` 记录**：每轮 Turn 首次写操作前在 Git 仓库内执行 `git write-tree` 记录无侵入树对象 Hash，`/undo` 直接恢复目标树状态，零污染用户真实 commit 历史。
* **`compact` 记录**：Prompt Token 达到 `Provider.ContextWindow() * 0.8` 或用户执行 `/compact` 时，写入一条结构化摘要并标定新上下文起点，旧消息留在 JSONL 供审计但不再送入后续推理。

### 4.5 `internal/agent`：单核同步 ReAct 引擎与 9 种 UI/ACP 事件

```go
type EventType string
// 9 种统一事件:
// "session_meta" | "turn_start" | "text_delta" | "thinking_delta" |
// "tool_call" | "tool_result" | "todo_updated" | "approval_required" | "turn_end"

type EventSink interface {
    Emit(ctx context.Context, ev Event) error
}

type RunTurnResult struct {
    StopReason string // "end_turn" | "max_tokens" | "paused_max_loop" | "cancelled"
    Usage      Usage
    Steps      int
}
```

* **并发与调度规则**：单轮模型发出多个 `IsReadOnly() == true` 的工具调用时使用 `errgroup` 并发执行并按原顺序汇总；写工具与 Shell 命令串行经过 `Permission Gate` 执行；达到软上限 `MaxLoopCount`（默认 `40`）返回 `paused_max_loop` 等待用户确认继续。

### 4.6 `internal/acp`：标准 ACP v1（`workorch --acp`）协议映射

严格遵循 newline-delimited JSON-RPC 2.0 over `stdio`（`stdout` 严禁输出非 JSON-RPC 文本，所有诊断日志走 `stderr`；所有路径绝对化，行号 `1-based`）：

| 方向 | ACP v1 方法 / 通知 | WorkOrch 内部精确映射 |
| :--- | :--- | :--- |
| **Client → Agent** | `initialize` | 协商协议版本，返回 `authMethods: []`、`agentCapabilities`（`loadSession: true`、`promptCapabilities.embeddedContext: true`、`mcpCapabilities: {http, sse}`、`sessionCapabilities: {list:{}, resume:{}, close:{}}`） |
| **Client → Agent** | `session/new` | 校验绝对路径 `cwd` 绑定为路径围栏根；解析标准 ACP v1 `mcpServers`（`type`、`env`/`headers` 数组）经 `internal/mcpclient` 连接；创建 Session JSONL 返回 `sessionId`、`modes: {currentModeId, availableModes}` 与 `configOptions`（`mode`/`permission_mode`/`effort`/`provider`/`model`），并推送 `available_commands_update` |
| **Client → Agent** | `session/load` / `session/resume` / `session/list` / `session/close` | 直接映射至 `internal/session`（`load`/`resume` 均支持 `mcpServers`，`load` 完整回放历史消息、`tool_call`/`tool_call_update` 与 `plan`，`close` 幂等取消活跃 Turn 并关闭会话级 MCP 连接） |
| **Client → Agent** | `session/set_mode` / `session/set_config_option` | 切换 `mode`（`build`/`plan`）、`permission_mode`、`effort`、`provider`（联动 `subagent`）、`model`；`set_mode` 返回 `{}` 并推送 `current_mode_update`/`config_option_update`，`set_config_option` 返回 `{configOptions}` 并推送 `config_option_update` |
| **Client → Agent** | `session/prompt` | 解析 `text` / `resource` / `resource_link` 内容块，支持 `/compact`、`/undo`、`/diff`、`/status` 命令，驱动 `agent.Engine.RunTurn`，完成后返回标准 `stopReason`（含 `paused_max_loop` → `max_turn_requests`） |
| **Client → Agent** | `session/cancel`（通知） | 立即取消活跃 Turn `context.Context` 并经 `Setpgid` 终止子进程组 |
| **Agent → Client** | `session/update`（通知） | 实现 `agent.EventSink`：映射 `agent_message_chunk`、`agent_thought_chunk`、`plan`（含 `priority`）、`tool_call` / `tool_call_update`（标准 `kind`、`locations`、`rawInput`/`rawOutput`、结构化 `oldText`/`newText` `diff`）、`current_mode_update`、`config_option_update`、`available_commands_update` |
| **Agent → Client** | `session/request_permission` | 实现 `permission.Approver` 双向回调（标准 `toolCall` 结构，挂起等待放行/拒绝；`outcome: "cancelled"` 直接取消当前 Turn） |
| **Agent → Client（可选）** | `fs/read_text_file`、`fs/write_text_file`、`terminal/*` | 仅当 `initialize` 协商客户端声明支持时按需委派（`terminal/create` 规范拆分 `command: "bash"` + `args: ["-c", cmd]` 与 `outputByteLimit`）；仅在未启用或返回 `-32601 Method Not Found` 时回退至内置 `internal/tools`，其他客户端错误显式透出 |

> 注：`v0.2.0`–`v0.3.0` 进一步扩展了 `_session/steering`、`_meta.additionalRoots`、`promptCapabilities.image = true`、仅内存生效的 `_meta.provider` / `_meta.providers` 运行期注入及脱敏 `_meta.{activeProvider,activeModel,capabilities,providers}` 能力暴露（详见 [../design_v2.17_workorch_integration_workorch_side.md](../design_v2.17_workorch_integration_workorch_side.md)）；后续 Skill 集成补充了多根 + `skill-hub` 全局技能发现、`PathFence.readOnlyRoots`（ACP 下绕过客户端 `fs/read_text_file` 读取全局技能）、`_meta.skills`、`/status` 技能摘要及 `/skills [list|reload]`。

### 4.7 `internal/tui`：交互契约（斜杠命令 / 快捷键 / 复制粘贴）

* **斜杠命令与快捷前缀**：`/plan`、`/build`、`/perm [read_only|ask|full_auto|reset]`（无参数时打开权限选择器；切换策略以 `0600` 原子持久化写回 `config.toml` 的 `permissionMode`，`reset` 仅清空当前会话授权）、`/setup`（启动交互式 LLM Provider 配置向导；未配置 TTY 启动时自动弹出，可用 `--no-setup` 或 `Esc` 跳过）、`/provider [list|use|default|add|set|key|remove]`（管理多 Provider 与掩码密钥输入，`0600` 原子写回 `config.toml`）、`/model [id|provider/id|list|add|remove|default]`、`/effort [none|low|medium|high|max|off]`、`/compact`、`/undo`、`/diff`、`/trace`、`/status`、`/skills [list|show|reload|status|avail|use|remove|sync]`（对齐 [`skill-hub`](https://github.com/muidea/skill-hub) 发现与桥接，不自动 `push`）、`/mcp [reload]`、`/export [path]`、`/init`、`/new`、`/sessions [id]`、`/clear`、`/help`、`/exit`（`/quit`），以及 `!<cmd>` 本地直跑（不调用 LLM、不污染对话历史）。CLI 子命令：`workorch setup`、`workorch doctor`、`workorch skills [list|show|status|avail|use|remove|sync]`、`workorch sessions [list|delete <id>]`、`workorch upgrade [--check|--version|--force|--repo|--from-dir]`。
* **审批浮层**：行内 `y`（本次放行）/ `a`（会话放行）/ `n`（仅拒绝本次调用）/ `r`（填写反馈理由后拒绝，`Esc` 退出反馈并清空草稿）/ `Esc`·`Ctrl+C`（取消当前执行）/ `j`·`k`·`PgUp`·`PgDn` 滚动 Diff / `Ctrl+Y` 复制完整审批详情与 Diff。
* **输入与导航**：`Enter` 发送（运行中则追加/排队至下一步自动注入）并接受补全、`Alt+Enter` 换行、`Shift+Tab` 切换 BUILD ↔ PLAN、`Ctrl+P` 权限选择器、`Ctrl+O` 展开/折叠详情、`Tab` 补全 `/命令` 或 `@文件`、`PgUp`/`PgDn`/`End` 滚动与回到底部、`Esc` 优先关闭浮层/补全/选区，运行中取消当前执行（同时清空队列并保留输入框草稿），空闲时清空输入、`Ctrl+C` 取消运行中的操作（同时清空队列）或空闲时退出。
* **复制与粘贴**（`internal/tui/clipboard.go`、`internal/tui/selection.go`）：鼠标左键拖拽划选对话区文本（跨行可用，松开即复制并反向高亮保留，存在高亮选区或拖拽中单击鼠标右键会复制并清除选区而不粘贴进输入框，`Shift`/`Alt` + 拖拽留给终端原生选区），`Ctrl+Y` 复制当前选区（无选区时复制当前可见视图去除 ANSI 样式后的纯文本），`Ctrl+V` 与无选区时的鼠标右键读取系统剪贴板插入输入框（审批反馈单行输入框中的换行折成空格）。不提供 `/copy` 斜杠命令。写入优先使用本机工具（`wl-copy`、`xclip`、`xsel`、`pbcopy`、`Set-Clipboard`），不可用时回退 OSC 52（tmux / screen 自动包装），超过 `64KB` 的选区显式报错而非静默截断；读取仅使用本机工具（OSC 52 读需终端握手应答，故不采用），终端自身的括号粘贴照常可用。

## 5. 三阶段干净重建与旧引擎下线路线图（`R0 -> R2`）

| 阶段 | 核心交付范围 | 退出验收标准 | 完成状态 |
| :--- | :--- | :--- | :--- |
| **R0：新核骨架与底座抽离** | 新建 `internal/{agent,llm,tools,permission,session,config,mcpclient}`；按第 2.2 节清单从旧 `blocks/*` 抽离纯执行逻辑；落地第 4 节全部核心接口、`ToolRegistry`、`Setpgid + LogBuffer`、Session JSONL 与 Git Checkpoint | 新包独立编译通过且 `go test -race ./internal/{agent,llm,tools,permission,session,config,mcpclient}/...` 全绿，与旧 `internal/modules/` 零互相引用 | 已完成（`v0.1.0`） |
| **R1：CLI/TUI + ACP v1 完整闭环** | 落地 `cmd/workorch`、`internal/tui` 与 `internal/acp`（`--acp`），打通同步 ReAct Loop、`Plan/Build`、TUI 与 ACP 双向审批、10 原子工具 + 会话级 MCP Client、`/compact`、`/undo`、`/trace`、鼠标划选复制、`Ctrl+Y`/`Ctrl+V` 与右键粘贴、`--resume`、`-p` | CLI/TUI 可在本地真实仓库自举完成多文件开发、单测修复与回滚；`workorch --acp` 通过端到端 stdio JSON-RPC 回归测试套件（覆盖 `initialize` → `session/new` → `session/prompt` → `session/update` → `request_permission` → `session/cancel` → `session/load`） | 已完成（`v0.1.0`；`v0.2.0`–`v0.5.2` 持续演进 TaskFlow ACP 增强、多 Provider、自升级、`setup` 向导、`skill-hub` 集成与跨平台系统代理/PAC 支持） |
| **R2：整块下线旧编排、Web UI 与文档封板** | 整块删除旧 `internal/modules/`、Web Console 前端源码与构建脚本、4 个 `workorch*contract` 包、249 Topic 契约、`scripts/generate-runtime-value-ops.go` 与旧边界守卫脚本；重写精简版 `AGENTS.md` / `README.md` / `CI` | 纯 Go 单二进制零前端/零 CGo 构建，全仓 `go test -race ./...` 全绿，生产代码量收敛至 `<= 30,000` 行，CI 全流程耗时压降至 `< 3` 分钟 | 已完成（`v0.1.0`，旧源码归档于 `archive/pre-react-20261224`；截至 `v0.5.2` 生产 Go 代码为 `22,659` 行 / `71` 个文件，满足 `<= 30,000` 行红线） |
