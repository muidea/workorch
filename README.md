# WorkOrch

WorkOrch 是一个轻量、通用、纯 Go 单二进制（零 CGo、零前端构建链）的本地 ReAct 编程与工程交付智能体，提供三种同核入口：

- **交互式 CLI/TUI**：`workorch`（Charm `bubbletea` / `lipgloss` / `glamour`）
- **无头单次执行**：`workorch -p "<prompt>"`
- **标准 ACP v1 stdio 服务**：`workorch --acp`

## 架构概览

```text
cmd/workorch/          # 单二进制入口（默认 TUI / -p 无头 / --acp）
internal/
├── agent/             # 同步 ReAct Loop、Plan/Build、并发只读工具、上下文压缩、Subagent、9 种 EventSink 事件
├── llm/               # OpenAI Chat/Responses、Anthropic、Gemini 流式 Provider + 退避重试 + 0600 错误诊断
├── tools/             # ToolRegistry + 10 个内置原子工具 + 动态 MCP 工具桥接
├── permission/        # read_only / ask / full_auto + symlink 安全的 cwd 路径围栏 + Approver 接口
├── session/           # Append-Only JSONL (~/.workorch/sessions/<ws_hash>/<id>.jsonl) + Git Checkpoint (/undo)
├── config/            # 唯一当前 config.toml / 环境变量配置加载、AGENTS.md/CLAUDE.md 与 Skills 发现（rules.go）
├── mcpclient/         # 会话级 stdio / HTTP / SSE MCP Client Manager
├── tui/               # Charm TUI（行内 y/a/n 审批、Diff 预览、Todo、斜杠命令、视图复制与剪贴板粘贴）
└── acp/               # ACP v1（newline-delimited JSON-RPC 2.0 over stdio）
```

## 快速开始

### 构建与检查

```bash
make build       # CGO_ENABLED=0 静态编译至 ./bin/workorch
make fmt-check   # 检查 gofmt
make vet         # go vet ./...
make test-race   # go test -race -count=1 ./...
make ci          # fmt-check + vet + test-race + build
```

### 配置

复制 [`config/config.toml.example`](config/config.toml.example) 到 `~/.workorch/config.toml`，或通过环境变量配置：

```bash
export WORKORCH_PROVIDER=openai
export WORKORCH_BASE_URL=https://api.openai.com/v1
export WORKORCH_API_KEY=...
export WORKORCH_MODEL=gpt-4o
```

优先级：`CLI flags > 环境变量 > --config > ~/.workorch/config.toml > 默认值`。

### 使用示例

```bash
# 交互式 TUI
./bin/workorch

# 无头单次执行（未指定 --mode 时，审批器为 DenyApprover：写操作与命令会被拒绝）
./bin/workorch -p "Run tests and fix any failure" --mode full_auto

# 恢复最近会话
./bin/workorch --resume

# 启动 ACP v1 stdio 服务端（stdout 仅输出 JSON-RPC 2.0，日志走 stderr）
./bin/workorch --acp
```

TUI 内置斜杠命令：`/plan`、`/build`、`/perm`（支持 `read_only|ask|full_auto|reset`）、`/model`、`/reasoning [low|medium|high|off]`、`/compact`、`/undo`、`/diff`、`/trace`、`/status`、`/skills`、`/mcp [reload]`、`/export [path]`、`/init`、`/new`、`/sessions`、`/clear`、`/help`、`/exit`（`/quit`），以及 `!<cmd>` 本地直跑命令。CLI 子命令支持 `workorch doctor`（环境与配置体检）和 `workorch sessions [list|delete <id>]`。执行中按 `Enter` 可继续追加/排队输入，会在下一个 ReAct 步骤（或当前轮次/异步操作完成后）自动注入，不中断活跃 KV 缓存。

### 复制与粘贴

| 操作 | 触发方式 | 说明 |
| --- | --- | --- |
| 鼠标划选文本 | 左键拖拽 | 在对话区按下左键拖拽即可选中任意文本（含跨行），松开即自动复制到剪贴板并高亮保留；`Shift`/`Alt` + 拖拽留给终端原生选区 |
| 复制可见视图 | `Ctrl+Y` | 复制当前屏幕上渲染后的对话文本（已去除 ANSI 样式），审批浮层中会复制完整审批详情与 Diff |
| 粘贴剪贴板 | `Ctrl+V` 或鼠标右键 | 读取系统剪贴板并插入输入框光标处（末尾换行会被去掉；审批反馈单行输入框中的换行折成空格） |

复制优先调用本机剪贴板工具（`wl-copy`、`xclip`、`xsel`、`pbcopy`、`Set-Clipboard`，带 `WAYLAND_DISPLAY`/`DISPLAY` 可用性判断与 3s 超时），找不到时回退到 OSC 52 转义序列（写入 `/dev/tty`，适配 SSH / 容器 / tmux / screen），超过 64KB 的选区会明确报错而不静默丢弃。粘贴优先走本机工具，在未安装 `wl-clipboard`/`xclip`/`xsel` 的 Linux 桌面环境下会自动回退到系统 `python3` + GTK3（`Gtk.Clipboard`）；若无可用后端（OSC 52 读需终端握手应答，因此不采用）则会提示安装工具，此时仍可用终端自带的 `Shift+Insert` / `Ctrl+Shift+V` 与括号粘贴（bracketed paste）。

## 历史架构归档

重构前的多模块 EventHub + Web Console 版本已完整归档于 Git 分支 `archive/pre-react-20261224`。
