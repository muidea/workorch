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
├── config/            # 唯一当前 config.toml / 环境变量配置加载、AGENTS.md/CLAUDE.md 与 Skills 发现
├── mcpclient/         # 会话级 stdio / HTTP / SSE MCP Client Manager
├── tui/               # Charm TUI（行内 y/a/n 审批、Diff 预览、Todo、斜杠命令）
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

# 无头单次执行（自动放行工作区内写操作）
./bin/workorch -p "Run tests and fix any failure" --mode full_auto

# 恢复最近会话
./bin/workorch --resume

# 启动 ACP v1 stdio 服务端（stdout 仅输出 JSON-RPC 2.0，日志走 stderr）
./bin/workorch --acp
```

TUI 内置斜杠命令：`/plan`、`/build`、`/mode <read_only|ask|full_auto>`、`/compact`、`/undo`、`/trace`、`/clear`、`/help`、`/exit`。

## 历史架构归档

重构前的多模块 EventHub + Web Console 版本已完整归档于 Git 分支 `archive/pre-react-20261224`。
