# WorkOrch

WorkOrch 是一个轻量、通用、纯 Go 单二进制（零 CGo、零前端构建链）的本地 ReAct 编程与工程交付智能体，提供三种同核入口：

- **交互式 CLI/TUI**：`workorch`（Charm `bubbletea` / `lipgloss` / `glamour`）
- **无头单次执行**：`workorch -p "<prompt>"`
- **标准 ACP v1 stdio 服务**：`workorch --acp`

## 架构概览

```text
cmd/workorch/          # 单二进制入口（默认 TUI / -p 无头 / --acp / setup / doctor / skills / sessions / upgrade）
internal/
├── agent/             # 同步 ReAct Loop、Plan/Build、并发只读工具、上下文压缩、Subagent、多模态 RunTurnBlocks 与拒答转发
├── llm/               # OpenAI Chat/Responses、Anthropic、Gemini 流式 Provider + DeepSeek 扩展与多模态视觉 + 退避重试（共用 netproxy）
├── netproxy/          # 跨平台动态代理（env/ALL_PROXY/socks://、Windows WinHTTP PAC/WPAD、Linux GNOME/KDE 与 macOS scutil 手动与 PAC）
├── tools/             # ToolRegistry + 10 个内置原子工具 + 动态 MCP 工具桥接
├── permission/        # read_only / ask / full_auto + 多根 symlink 安全 PathFence（含 readOnlyRoots）与敏感路径黑名单
├── session/           # 惰性创建 Append-Only JSONL (~/.workorch/sessions/<ws_hash>/<id>.jsonl) + 可禁用 Git Checkpoint (/undo)
├── config/            # 唯一当前多 Provider [providers.<name>] / ModelConfig config.toml 与环境变量配置加载、AGENTS.md/CLAUDE.md 与 skill-hub Skills 发现（rules.go / skillhub.go）
├── mcpclient/         # 会话级 stdio / HTTP / SSE MCP Client Manager
├── tui/               # Charm TUI（行内 y/a/n 审批、Diff 预览、Todo、交互式配置向导、斜杠命令、skill-hub 桥接、视图复制与剪贴板粘贴）
└── acp/               # ACP v1（stdio JSON-RPC 2.0、_session/steering、_meta.additionalRoots、图片多模态、read_only 硬锁）
scripts/
├── install.sh         # Linux / macOS / Git Bash 一键安装、检查更新与版本升级脚本
└── install.ps1        # Windows PowerShell 一键安装、检查更新与版本升级脚本
```

## 快速开始

### 一键安装与版本升级

支持 **Linux / macOS / Windows**（`amd64` / `arm64`），安装过程强制校验 `SHA256SUMS` 并采用原子替换：

**Linux / macOS / Git Bash：**

```bash
# 安装最新版本（默认安装到 ~/.local/bin/workorch）
curl -fsSL https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.sh | bash

# 安装或升级/降级到指定版本
curl -fsSL https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.sh | bash -s -- --version v0.1.0

# 仅检查是否存在新版本
curl -fsSL https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.sh | bash -s -- --check

# 指定安装目录（例如系统级目录）或卸载
curl -fsSL https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.sh | bash -s -- --install-dir /usr/local/bin
curl -fsSL https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.sh | bash -s -- --uninstall

# 离线环境从本地发布包目录安装（目录需包含对应平台归档与 SHA256SUMS）
bash scripts/install.sh --from-dir ./dist --version v0.1.0
```

**Windows（PowerShell 5.1 / 7+）：**

```powershell
# 安装最新版本（默认安装到 %LOCALAPPDATA%\Programs\workorch 并自动加入用户 PATH）
irm https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.ps1 | iex

# 安装或升级/降级到指定版本
$env:WORKORCH_VERSION = "v0.1.0"; irm https://raw.githubusercontent.com/muidea/workorch/master/scripts/install.ps1 | iex

# 使用本地脚本检查更新、离线安装或卸载
.\scripts\install.ps1 -Check
.\scripts\install.ps1 -FromDir .\dist -Version v0.1.0
.\scripts\install.ps1 -Uninstall
```

**已安装后的内置命令自升级（全平台通用）：**

```bash
workorch upgrade                 # 检查并升级至最新版本（支持代理与 SHA-256 校验）
workorch upgrade --check         # 仅检查是否有新版本
workorch upgrade --version v0.2.0
workorch upgrade --from-dir ./dist
```

> 全链路代理说明：LLM Provider（含 `/setup` 探活）、远程 HTTP/SSE MCP 与 `workorch upgrade` 共用 `internal/netproxy`，优先遵循 `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY`/`NO_PROXY`（自动将 `socks://` 归一为 `socks5://` 并跳过 `localhost`/`127.0.0.1`/`::1`），未设置环境变量时自动探测系统代理（Windows WinHTTP 手动/PAC/WPAD 及注册表回退、Linux GNOME/KDE 手动与 `libproxy` PAC、macOS `scutil`）；`workorch doctor` 会脱敏展示当前生效的代理与来源。`web_fetch` 工具保持独立 SSRF 防护直连。如遇 GitHub API 限流，可设置 `GITHUB_TOKEN`。

### 从源码构建与检查

```bash
make build       # CGO_ENABLED=0 静态编译至 ./bin/workorch（自动注入 version/commit/buildDate）
make install     # 安装至 $GOBIN / $GOPATH/bin
make release     # 交叉编译 linux/darwin/windows × amd64/arm64 并生成 dist/SHA256SUMS
make fmt-check   # 检查 gofmt
make vet         # go vet ./...
make test-race   # go test -race -count=1 ./...
make ci          # fmt-check + vet + test-race + build
```

也可以通过 Docker 构建运行：

```bash
docker build --build-arg VERSION=v0.1.0 -t workorch:v0.1.0 .
docker run --rm -it -v "$PWD:/work" -w /work -e WORKORCH_API_KEY=... workorch:v0.1.0
```

### 配置

推荐通过交互式向导 `workorch setup`（或在 TUI 中执行 `/setup`）完成 4 步 LLM Provider 配置——首次在未配置环境中于 TTY 启动时也会自动弹出（可用 `--no-setup` 或 `Esc` 跳过），保存时以 `0600` 权限原子写入 `~/.workorch/config.toml`。

也可直接复制 [`config/config.toml.example`](config/config.toml.example) 到 `~/.workorch/config.toml`，配置多 Provider `[providers.<name>]` 与结构化模型参数：

```toml
defaultProvider = "deepseek"

[providers.deepseek]
type = "deepseek"
baseURL = "https://api.deepseek.com/v1"
apiKey = "${DEEPSEEK_API_KEY}"     # 支持明文或 ${ENV_VAR} 引用
defaultModel = "deepseek-flash"
contextWindow = 128000
maxTokens = 65536
reasoningEffort = "high"

  [[providers.deepseek.models]]
  id = "deepseek-flash"

  [[providers.deepseek.models]]
  id = "deepseek-v4-pro"
  contextWindow = 128000
  maxTokens = 65536
  reasoningEffort = "max"

[providers.openai]
type = "openai-responses"
baseURL = "https://api.openai.com/v1"
apiKey = "${OPENAI_API_KEY}"
defaultModel = "gpt-4.1"
```

或通过单 Provider 环境变量快速覆盖：

```bash
export WORKORCH_PROVIDER=openai
export WORKORCH_BASE_URL=https://api.openai.com/v1
export WORKORCH_API_KEY=...
export WORKORCH_MODEL=gpt-4o
```

优先级：`CLI flags > 环境变量 > --config > ~/.workorch/config.toml > 默认值`。

常用扩展环境变量：
- 多 Provider 与模型参数：`WORKORCH_PROVIDERS_JSON`（运行期 JSON 注入，仅内存生效不落盘）、`WORKORCH_MODELS`（逗号分隔候选模型）、`WORKORCH_REASONING_EFFORT`（`none|low|medium|high|max`）；
- 围栏与会话隔离：`WORKORCH_ALLOWED_ROOTS`、`WORKORCH_DENIED_PATHS`（`os.PathListSeparator` 分隔）、`WORKORCH_MODE`、`WORKORCH_MAX_LOOPS`、`WORKORCH_DISABLE_GIT_CHECKPOINT`（等价于 `--no-checkpoint`）；
- DeepSeek 与工具扩展：`WORKORCH_STRICT_TOOLS`、`WORKORCH_DEEPSEEK_WEB_SEARCH`、`WORKORCH_DEEPSEEK_READ_URL`、`WORKORCH_DEEPSEEK_SAFETY_CHECK`（`low|high`）、`WORKORCH_DEEPSEEK_AUTO_TITLE`、`WORKORCH_USER_ID`。

### Skill 管理（skill-hub）

WorkOrch 统一通过 [`skill-hub`](https://github.com/muidea/skill-hub) 管理与分发 Skills：

- **发现路径与优先级**（同名时高优先级覆盖低优先级）：
  1. 项目级 `.agents/skills/`（从当前 `cwd` 向上追溯至 `.git` 仓根，并继续扫描 `allowedRoots` / ACP `_meta.additionalRoots` 及其 `.git` 仓根）；
  2. 全局级 `~/.workorch/skills/`（受 `WORKORCH_HOME` 控制）；
  3. 全局级 `~/.skill-hub/global/skills/`（受 `SKILL_HUB_HOME` 控制）。
- **只读沙箱与软链**：递归跟随软链目录（防环、跳过隐藏目录与 `.skill-hub-backup.*`），支持 UTF-8 BOM 与多行 YAML frontmatter（`metadata.version`、`description: |/>`）。已发现 Skill 自身目录（不含 `~/.skill-hub` 根目录）会加入 `PathFence.readOnlyRoots`，确保 `read_only` / `-p` / ACP 模式均可安全只读 `SKILL.md` 及其 `references/`（且禁止写入，`deniedPaths` 始终优先）。
- **CLI 与 TUI 桥接**（自动探测 `WORKORCH_SKILL_HUB_BIN` / `PATH` / 默认安装路径，未安装时优雅降级并给出指引，**绝不自动执行 `skill-hub push`**）：

```bash
workorch skills [list]                 # 列出已发现的项目与全局 skills 及 skill-hub 状态
workorch skills show <name>            # 查看 skill 元数据与 SKILL.md 正文
workorch skills status [--global]      # 桥接 skill-hub status
workorch skills avail [pattern]        # 浏览 skill-hub 仓库中可用技能
workorch skills use <id> [--global]    # 启用并应用技能（use + apply）
workorch skills remove <id> [--global] # 移除 skill-hub 托管技能（不传 --force）
workorch skills sync [--global]        # 同步仓库并刷新副本（不 push）
```

### 使用示例

```bash
# 交互式 LLM Provider 配置向导（未配置时 TTY 启动自动弹出，可传 --no-setup 跳过）
workorch setup

# 交互式 TUI（启动后未发起任何对话前不会落盘创建空 session 文件）
workorch

# 无头单次执行（未指定 --mode 时审批器为 DenyApprover，写操作与命令需显式传入 --mode full_auto）
workorch -p "Run tests and fix any failure" --mode full_auto

# 恢复最近会话
workorch --resume

# 环境与配置体检（自动脱敏 API Key）
workorch doctor

# 检查或原地升级当前版本（优先使用 HTTP_PROXY/HTTPS_PROXY/ALL_PROXY，未设置时自动读取系统代理：Linux GNOME/KDE、macOS scutil、Windows WinHTTP 手动/PAC/WPAD 及注册表回退）
workorch upgrade --check
workorch upgrade

# 管理已保存会话
workorch sessions list
workorch sessions delete <session_id>

# 启动标准 ACP v1 stdio 服务端（stdout 仅输出 JSON-RPC 2.0，日志走 stderr）
workorch --acp
```

### TUI 斜杠命令与快捷键

内置斜杠命令：`/plan`、`/build`、`/perm`（支持 `read_only|ask|full_auto|reset`）、`/setup`（交互式 LLM Provider 配置向导）、`/provider [list|use|default|add|set|key|remove]`、`/model [id|provider/id|list|add|remove|default]`、`/effort [none|low|medium|high|max|off]`、`/compact`、`/undo`、`/diff`、`/trace`、`/status`、`/skills [list|show|reload|status|avail|use|remove|sync]`、`/mcp [reload]`、`/export [path]`、`/init`、`/new`、`/sessions`、`/clear`、`/help`、`/exit`（`/quit`），以及 `!<cmd>` 本地直跑命令。

> 在 TUI 中执行 `/perm <read_only|ask|full_auto>`（含 `Ctrl+P` 权限选择器；`reset` 仅清空当前会话授权）、`/setup`、`/provider add/set/key/default/remove` 与 `/model add/remove/default` 会以 `0600` 权限原子写回当前 `config.toml`；`/setup` 与不带参数的 `/provider key <name>` 会使用掩码输入框（`••••`），且历史与提示中均自动脱敏明文密钥。

| 快捷键 | 功能 |
| --- | --- |
| `Enter` | 发送消息（运行中则追加/排队，下一步自动注入，不中断活跃 KV 缓存）或接受补全 |
| `Alt+Enter` | 输入框换行 |
| `Shift+Tab` | 切换 `BUILD` ↔ `PLAN`（只读规划）模式 |
| `Ctrl+P` | 打开交互式权限模式选择器 |
| `Ctrl+O` | 展开 / 折叠工具详情与思考过程 |
| `Tab` | 补全 `/命令`、子参数或 `@文件` |
| `PgUp` / `PgDn` / `End` | 滚动对话区并回到底部恢复自动跟随 |
| `y` / `a` / `n` / `r` | 审批浮层：本次放行 / 会话放行 / 拒绝 / 附带反馈拒绝 |
| `Esc` | 取消运行中任务（同时清空排队输入并保留输入框草稿）；有浮层/补全/选区时优先关闭，空闲时清空输入框 |
| `Ctrl+C` | 取消运行中任务（同时清空排队输入），空闲时退出 |

### 复制与粘贴

| 操作 | 触发方式 | 说明 |
| --- | --- | --- |
| 鼠标划选文本 | 左键拖拽 | 在对话区按下左键拖拽即可选中任意文本（含跨行），松开即自动复制到剪贴板并高亮保留；存在高亮选区时单击鼠标右键会复制并清除选区（不会粘贴进输入框）；`Shift`/`Alt` + 拖拽留给终端原生选区 |
| 复制可见视图 | `Ctrl+Y` | 若存在选中文本则复制选区，否则复制当前屏幕上渲染后的对话文本（已去除 ANSI 样式），审批浮层中会复制完整审批详情与 Diff |
| 粘贴剪贴板 | `Ctrl+V` 或无选区时鼠标右键 | 读取系统剪贴板并插入输入框光标处（末尾换行会被去掉；审批反馈单行输入框中的换行折成空格） |

复制优先调用本机剪贴板工具（`wl-copy`、`xclip`、`xsel`、`pbcopy`、`pwsh`/`powershell` UTF-8 `Set-Clipboard`，带 `WAYLAND_DISPLAY`/`DISPLAY` 可用性判断与 3s 超时），找不到时回退到 OSC 52 转义序列（写入 `/dev/tty`，适配 SSH / 容器 / tmux / screen），超过 64KB 的选区会明确报错而不静默丢弃。粘贴优先走本机工具，在未安装 `wl-clipboard`/`xclip`/`xsel` 的 Linux 桌面环境下会自动回退到系统 `python3` + GTK3（`Gtk.Clipboard`）；若无可用后端（OSC 52 读需终端握手应答，因此不采用）则会提示安装工具，此时仍可用终端自带的 `Shift+Insert` / `Ctrl+Shift+V` 与括号粘贴（bracketed paste）。

## ACP v1 IDE 集成

`workorch --acp` 实现标准 Agent Client Protocol v1（newline-delimited JSON-RPC 2.0 over `stdio`），支持 `initialize`（含 `_meta.steering.supported`、`_meta.providerInjection.supported`、`_meta.defaultProvider`、脱敏 `_meta.providers` 能力矩阵与 `promptCapabilities.image`）、`session/{new,load,resume,list,close,set_mode,set_config_option,prompt,cancel}`、`_session/steering` 轮中追加、`_meta.additionalRoots` 多根白名单、运行期 Provider 自动注入（`initialize` / `session/*` 的 `_meta.provider` 与 `_meta.providers`，**仅内存生效不持久化**，未指定时自动回退持久化 `config.toml` 配置）、双层 Provider/Model 能力暴露（标准 `configOptions` 的 `description` 与按协议动态裁剪 `effort`，以及 `SessionResult` / `SetConfigOptionResult` / `config_option_update` 的 `_meta.{activeProvider,activeModel,capabilities,providers}`，仅返回 `configured: bool` 绝不泄露密钥）、`session/update`（含 `plan`、`tool_call`/`tool_call_update`、结构化 `oldText`/`newText` diff、`available_commands_update`）、`session/request_permission` 以及可选的 `fs/*` / `terminal/*` 客户端委派（`read_only` 模式下硬锁禁止本地写与终端回退及权限提权）。配合 `WORKORCH_MODELS`、`WORKORCH_PROVIDERS_JSON`、`WORKORCH_SESSION_DIR`、`--no-checkpoint` 可无缝接入多工作区编排宿主。

以 Zed（`settings.json`）为例：

```json
{
  "agent_servers": {
    "WorkOrch": {
      "command": "workorch",
      "args": ["--acp"],
      "env": {}
    }
  }
}
```

## 历史架构归档

重构前的多模块 EventHub + Web Console 版本已完整归档于 Git 分支 `archive/pre-react-20261224`。

## 许可证

本项目基于 [MIT License](LICENSE) 开源。
