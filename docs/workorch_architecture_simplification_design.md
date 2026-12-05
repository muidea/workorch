# WorkOrch 架构与逻辑简化及 RT-001 闭环详细设计说明书

- **文档状态**：Draft v1.0（待评审定稿后启动编码）
- **目标仓库**：[github.com/muidea/workorch](https://github.com/muidea/workorch)（Go `1.26.7`）
- **核对基线**：`master` 分支（1,468 Commits，22 个框架单元，335 个生产 EventHub Topics，12 个 `workorch*contract` 包）
- **建议仓内归档路径**：`docs/design_architecture_simplification_and_rt001_closure.md`

## 1. 设计背景、演进根因与不可变红线

### 1.1 历史演进根因诊断

回溯仓库 [master 分支提交记录](https://github.com/muidea/workorch/commits/master/)（`2026-03` 至 `2026-12`），当前系统的结构性复杂度并非来自业务需求本身，而是五个演进阶段叠加形成的“单进程微服务化”副产物：

1. **多模块骨架惯性（2026-03，`ece41ac` → `b8e83f4`）**：项目初始化即将同一本地进程内的领域实体（`run`、`result`、`approval`、`decision`、`memory`、`eventstream`）拆分为对等独立组件，形成“一表一 Block”的物理切分。
2. **动态动作流试错（2026-04 ~ 06，`5265aff`）**：早期运行期依赖 `graph follow-up` 与 `next-action` 推进，导致模型输出易污染权威状态，引发多轮快照与权限修补。
3. **防御性契约全面硬化（2026-07 ~ 08，`9a20d66` → `eae073c` → `b5493b6` → `3e5b77e`）**：为彻底封堵 `StagePacket`、`NextAction` 与 `map[string]any` 造成的状态漂移，引入 Runtime v2 单一收敛权威，并规定跨 Owner 严禁直接调用 Service/Repository，一切交互必须走具体强类型 EventHub Topic。由于未同步归并早期拆碎的 16 个 Block，单进程内的常规查询、状态落盘与资源删除被迫膨胀为跨多个组件的同步消息往返与分布式两阶段协议。
4. **准入账本与协调层增殖（2026-09 ~ 10，`4352b5a`、`91e4923`、`24e24e6`）**：落地 Goal-only 创作与六类独立审查，衍生出无状态的 `kernel/system`、夹层协调器 `kernel/governance` 及 12 个细分 `workorch*contract` 包。
5. **局部闭环高频拉锯（2026-11 ~ 12，`3cef280` → `f7e6343`）**：近期提交集中在 `SM-1` 物理持久化对齐、校验环境边界与终态准备契约修补，而核心迭代闭环 `RT-001`（`CL-01` 工作范围观察、`CL-03` 物理预算门禁）尚未打通，且 `RT-002` 暴露出 EventHub 异步订阅与调用方 Context 生命周期错位引发的偶发竞态。

### 1.2 核心简化方法论

在不改变任何业务语义与安全边界的前提下，用**编译期类型约束 + 本地原子文件事务 + 单协程 Actor + 纯函数状态机**替代单进程内的模拟分布式协议：

- **同域聚合归并**：将生命周期强绑定的 `Orchestrator + Run + Result` 合一为同一聚合根事务落盘，根除跨三方终态投递租约与中间态崩溃窗口；合并静态目录域与治理工单域。
- **调用通道分层**：命令执行与状态查询全部回归 **Go 编译期强类型窄接口（Narrow Port Interfaces）**；EventHub 回归纯发布-订阅本质，仅保留 `< 20` 个提交后不可变领域事实供审计流与 UI 投影单向消费。
- **物理隔离替代逻辑墓碑**：数据存储按 `<workspace_id>` 物理分目录、按 `<run_id>` 独立文件原子写入，使 Workspace 删除简化为单次原子目录重命名，废除横跨 6 个组件的两阶段 Tombstone 删除协议。
- **控制流去锁化**：每个活跃 Run 由唯一 `RunActor` 协程串行驱动无 I/O 的纯函数 `StepTransition`，直接替代 [owner.go](https://github.com/muidea/workorch/blob/master/internal/modules/kernel/orchestrator/biz/owner.go)（3,811 行）中的多套全局互斥锁与栅栏表。

### 1.3 严格保持不变的六大产品目标与架构红线

本简化方案对以下核心产品定位与工程不变量（源自 [README.md](https://github.com/muidea/workorch/blob/master/README.md) 与 [AGENTS.md](https://github.com/muidea/workorch/blob/master/AGENTS.md)）保持 **100% 无损兼容**：

1. **Local-first 单二进制形态与最小暴露面**：默认启动 BubbleTea TUI，传入 `--server` 启动绑定 Loopback 的内嵌 Web Console，拒绝非 Loopback 监听、代理身份与跨源浏览器请求。
2. **创作准入与显式执行两段式分离**：Web 创作输入（`Template` + `Goal` + `Resources` + 可选验收要求）经派生 DoD、六类独立审查与用户精确确认后，由 `workspace` 唯一晋升封存；创作与确认本身绝不隐式启动 Run，必须由用户另行显式提交执行意图。
3. **封存输入不可变与纯 `all_of` 准入**：晋升封存 `Goal`、`DoD`、解析后项目目录与 `StartupInputHash`；不支持的 `one-of`/歧义必须开启阻塞性澄清工单且严禁创建 Run；运行期任何组件不得篡改已封存的启动输入。
4. **能力层客观事实边界**：7 类能力执行器（`file`、`git`、`llm`、`mcp`、`shell`、`ssh`、`web`）仅执行单次强类型受控操作并返回客观事实结果，绝不决定证据是否采信或 DoD 是否达成。
5. **确定性收敛权威与禁用旧机制**：仅确定性状态机 Reducer 可封存 `CoverageEvidenceBinding`、推进 `CWI` 对账并裁决终态；全仓继续严禁 `StagePacket`、`NextAction`、`DispatchNextStep`、`ExecutionContextPatch`、自动后继重规划（auto replan successor）以及任何 `map[string]any` 权威状态重建。
6. **审计派生隔离与幂等聚合恢复**：`Eventstream` 与 `Projection` 仅作为审计与展示面，绝不充当恢复权威；进程崩溃恢复严格定义为基于已持久化 `RunAggregate` 的幂等重驱动。

## 2. 目标全景架构与模块收敛映射

### 2.1 收口前后量化指标对比

| 架构维度 | 现网基线（实测） | 目标收口基线 | 简化机制说明 |
| :--- | :--- | :--- | :--- |
| 框架单元总数 | 22 个（1 Initiator + 5 Modules + 16 Blocks） | 12 个（1 Initiator + 4 核心模块 + 7 能力执行器） | 撤销空壳 `system`，归并 `catalog`、`governance` 与 `execution` |
| 生产 EventHub Topics | 335 个 | 16 个（硬上限 `<= 20` 个） | 命令/查询切回 Go 编译期窄接口，EventHub 仅发提交后审计/投影事实 |
| `internal/pkg` 契约包 | 12 个 `workorch*contract` 包 | 4 个核心契约包（`contract/*`） | 按 `workspace`、`execution`、`governance`、`audit` 对齐领域边界 |
| 终态落盘协议 | 跨 `Result -> Workspace -> Run` 三阶段租约投递 | 单一 `RunAggregate` 原子写入 + 1 次 Workspace 幂等解锁 | `Run`、`SM-2/3` 状态与 `Result` 同文件同事务提交，零中间崩溃窗口 |
| Workspace 删除协议 | 跨 6 个 Block 两阶段 `Seal` + `Purge` 墓碑协议 | 校验无活跃 Run 后单次目录原子 `os.Rename` | 按 `<workspace_id>` 物理分目录存储，彻底移除 Tombstone 状态机 |
| 核心编排器并发模型 | `owner.go` 3,811 行 + 6 套全局互斥锁/栅栏表 | 每活跃 Run 独立 `RunActor`（约 400 行）+ 纯函数 `StepTransition` | 单协程串行消费有界信号通道，天然单飞、零锁竞争 |

### 2.2 目标架构拓扑与交互流向

```mermaid
flowchart TB
    subgraph Shell["接入与展示层 (internal/services/workorch & application/workorchd)"]
        UI["TUI CLI / Loopback Web Console / HTTP+SSE"]
        Bootstrap["Application UseCases & Projection Store (只读派生面)"]
    end

    subgraph Kernel["四大核心状态域 (编译期窄接口交互)"]
        WS["workspace 模块 (创作、六类审查、DoD封存、激活准入)"]
        EXEC["execution 模块 (RunActor + StepTransition + Run/Result 聚合根)"]
        GOV["governance 模块 (Clarification / Decision / Approval 统一工单与内联自动治理)"]
        CAT["catalog 模块 (Soul / Skill / MCPRegistry / Memory 统一目录与预检快照)"]
    end

    subgraph Caps["七大无状态能力执行器 (CapabilityExecutor 强类型接口)"]
        CAP["file | git | llm | mcp | shell | ssh | web (仅返回客观执行事实)"]
    end

    subgraph Audit["非权威派生审计面 (单向 EventHub 事实广播)"]
        HUB["EventHub (<= 20 个不可变提交后 DomainFact Topics)"]
        ES["eventstream 模块 (追加写 events.jsonl 审计流)"]
    end

    UI --> Bootstrap
    Bootstrap -->|"WorkspacePort / GovernancePort / CatalogPort"| WS
    Bootstrap -->|"ExecutionPort (Start/Resume/Cancel/Query)"| EXEC
    Bootstrap -->|"GovernancePort / CatalogPort"| GOV
    Bootstrap -->|"CatalogPort"| CAT

    WS -->|"GovernancePort (开启/关闭定义澄清工单)"| GOV
    WS -->|"ExecutionPort (提交封存执行意图)"| EXEC
    EXEC -->|"CatalogPort (读取封存上下文/记录 RecallTrace)"| CAT
    EXEC -->|"GovernancePort (挂起决策/审批工单)"| GOV
    EXEC -->|"CapabilityExecutor (同步受控单跳调用)"| CAP
    EXEC -->|"WorkspacePort (通知活跃 Run 终态释放)"| WS

    WS -.->|"提交后事实"| HUB
    EXEC -.->|"提交后事实"| HUB
    GOV -.->|"提交后事实"| HUB
    CAT -.->|"提交后事实"| HUB
    HUB -.-> ES
    ES -.->|"EventRecordAppended"| Bootstrap
```

### 2.3 原 22 个单元逐一处置与职责承接对账表

| 原单元路径 | 原分类 | 收口处置动作 | 目标承接路径 | 原核心契约与不变量承接说明 |
| :--- | :--- | :--- | :--- | :--- |
| `initiators/workorchruntime` | Initiator | 保留并升级 | `internal/initiators/workorchruntime` | 升级为提供全局/分 Workspace 目录原子文件存储与进程级 `.lock` 锁 |
| `application/workorchd` | Module | 保留并瘦身 | `internal/modules/application/workorchd` | 承接原 `system` 的启动默认资源初始化调用；移除跨 4 模块拼装预检胶水 |
| `kernel/system` | Kernel | **撤销归并** | 收归 `workorchd` 启动引导函数 | 启动期按序调用 `CatalogPort.EnsureDefaults` 与 `WorkspacePort.EnsureTemplateDefaults` |
| `kernel/workspace` | Kernel | **核心保留** | `internal/modules/kernel/workspace` | 统一稳定标识为 `workspace`；继续独占创作、六类审查、`StartupInputHash` 封存与目录级删除 |
| `kernel/orchestrator` | Kernel | **合并重构** | `internal/modules/kernel/execution` | 提取纯函数 `StepTransition`（`SM-2`/`SM-3`）与每 Run 单协程 `RunActor`（`SM-1`/`SM-4`） |
| `blocks/run` | Block | **合入 execution** | `internal/modules/kernel/execution` | 原 `SM-1` 生命周期、世代谱系与 `RuntimeStateRecord` 合入单一 `RunAggregate` 原子持久化 |
| `blocks/result` | Block | **合入 execution** | `internal/modules/kernel/execution` | 原封存 `Result` 与 `Artifact` 直接内聚至 `RunAggregate.TerminalResult` 同事务提交 |
| `kernel/governance` | Kernel | **合并重构** | `internal/modules/kernel/governance` | `AutoGovernanceTrace` 改为工单创建事务内同步内联评估，不再跨 EventHub 迂回转发 |
| `blocks/decision` | Block | **合入 governance** | `internal/modules/kernel/governance` | 原 17 个细分命令收敛为 `GovernanceTicket`（`Clarification` / `RuntimeDecision` 变体） |
| `blocks/approval` | Block | **合入 governance** | `internal/modules/kernel/governance` | 原不可变授权上下文与 `pending -> approved/rejected` 收敛为 `ApprovalGrant` 工单变体 |
| `blocks/soul` | Block | **合入 catalog** | `internal/modules/kernel/catalog` | 保留 `SoulMD`、单调版本号与五组上下文选择 allowlist 校验 |
| `blocks/skill` | Block | **合入 catalog** | `internal/modules/kernel/catalog` | 保留 Registry Skill 创建、查询、provenance 签发及与 SkillHub 隔离语义 |
| `blocks/mcpregistry` | Block | **合入 catalog** | `internal/modules/kernel/catalog` | 保留 MCP Server/Capability 静态目录快照与 CAS 更新，仍不负责打开传输连接 |
| `blocks/memory` | Block | **合入 catalog** | `internal/modules/kernel/catalog` | 保留 Workspace 级 `MemoryItem` CRUD/检索与 create-once `MemoryRecallTrace` |
| `blocks/eventstream` | Block | **独立保留** | `internal/modules/blocks/eventstream` | 订阅 `<= 20` 个领域事实 Topic，按 Workspace 追加写入 `events.jsonl` 并维护高水位 |
| `blocks/{file,git,llm,mcp,shell,ssh,web}` | 7 Blocks | **保留并接口化** | `internal/modules/blocks/{file,git,llm,mcp,shell,ssh,web}` | 保留全部安全边界与纯事实返回语义，由 EventHub 订阅改为实现 `CapabilityExecutor` 窄接口 |

### 2.4 目标仓库目录结构树

```text
internal/
├── initiators/
│   └── workorchruntime/           # 进程文件锁 (.lock) + 分层目录存储 Provider
├── services/
│   └── workorch/                  # 进程外壳、CLI/TUI 与本地/远程 HTTP 适配
├── modules/
│   ├── contract_inventory_test.go # AST 架构守卫：校验窄接口依赖、禁用 any、锁死 Topic <= 20
│   ├── application/
│   │   └── workorchd/             # 启动引导、HTTP/SSE、Typed UseCases、只读 Projection
│   ├── kernel/
│   │   ├── workspace/             # 定义创作、DoD 六类审查、准入晋升、目录原子删除
│   │   ├── execution/             # RunSupervisor + RunActor + 纯函数 StepTransition + Run/Result 存储
│   │   ├── governance/            # 统一工单 (Clarification/Decision/Approval) + 内联自动治理
│   │   └── catalog/               # Soul + Skill + MCPRegistry + Memory + 激活快照装配
│   └── blocks/
│       ├── eventstream/           # 提交后审计流追加写与 SSE 水位通知
│       ├── file/                  # CapabilityExecutor: 文件受控读写与 preimage 核验
│       ├── git/                   # CapabilityExecutor: Git 受控操作
│       ├── llm/                   # CapabilityExecutor: 模型推理调用与审计采样
│       ├── mcp/                   # CapabilityExecutor: MCP 传输连接与工具执行
│       ├── shell/                 # CapabilityExecutor: 受限环境探针与命令执行
│       ├── ssh/                   # CapabilityExecutor: 远程受控命令执行
│       └── web/                   # CapabilityExecutor: 携带 ApprovalGrant Hash 校验的网络访问
└── pkg/
    ├── contract/
    │   ├── workspace/             # 原 definition / configuration / management 契约归并
    │   ├── execution/             # 原 runtime / execution / result 契约归并
    │   ├── governance/            # 原 memory / skill / soul / ticket / approval 契约归并
    │   └── audit/                 # 原 eventrecord / projection / llmaudit 契约归并
    ├── eventcontract/             # 精简后的提交后事实信封元数据定义
    └── repository/                # 分目录原子提交 (filecommit) 与 JSONL 追加写基础设施
```

## 3. 四大核心契约包与领域模型规范

将 `internal/pkg` 下原有的 12 个 `workorch*contract` 包整合为 4 个正交契约包，消除同构结构体的多层拷贝。所有跨模块结构体的导出一律为不可变值语义（切片与指针在进出模块边界时深拷贝或构造只读快照）。

### 3.1 `contract/workspace`：创作准入与封存规约

```go
package workspace

// DefinitionAdmissionCandidate 封存前的创作候选聚合（承载六类独立审查与澄清绑定）
type DefinitionAdmissionCandidate struct {
    WorkspaceID          string
    Revision             uint64
    TemplateID           string
    RawGoal              string
    DeclaredResources    []ResourceBinding
    UserAcceptanceItems  []string
    DerivedDoD           []DoDItem
    SixCategoryReviews   SixCategoryReviewReport // 完整性、可验证性、无歧义 all_of、作用域、能力可行性、安全策略
    BlockingTicketIDs    []string                // 关联 governance 模块未关闭的 Clarification 工单
    WorkPolicy           ImplementationWorkPolicy
}

// SealedWorkspaceSpec 经用户精确确认晋升后的不可变封存规约（运行期只读权威输入）
type SealedWorkspaceSpec struct {
    WorkspaceID          string
    SpecGeneration       uint64
    TemplateSnapshot     TemplateProfileSnapshot
    Goal                 string
    DoDItems             []SealedDoDItem         // 仅允许纯 all_of 语义
    ResolvedProjectDir   string
    WorkPolicy           ImplementationWorkPolicy
    StartupInputHash     string                  // SHA-256 规范化摘要，Start/Resume 强校验
    SealedAt             int64
}

// WorkspaceActivationAdmission 显式启动或重驱动时的准入凭证
type WorkspaceActivationAdmission struct {
    WorkspaceID          string
    SpecGeneration       uint64
    StartupInputHash     string
    ActivationContext    ActivationContextDigest // 绑定 Soul/Skill/MCP/Memory 选择摘要
}
```

### 3.2 `contract/execution`：三合一 `RunAggregate` 与预算账本

将原 `blocks/run` 的生命周期记录、原 `workorchruntimecontract/runtime_state.go`（2,038 行）的收敛状态以及原 `blocks/result` 的终态产物整合为单一持久化聚合根 `RunAggregate`：

```go
package execution

type RunStatus string

const (
    RunStatusCreated           RunStatus = "created"
    RunStatusRunning           RunStatus = "running"
    RunStatusWaitingGovernance RunStatus = "waiting_governance"
    RunStatusSucceeded         RunStatus = "succeeded"
    RunStatusFailed            RunStatus = "failed"
    RunStatusCancelled         RunStatus = "cancelled"
    RunStatusSuperseded        RunStatus = "superseded"
)

// RunAggregate 执行域唯一持久化聚合根（对应磁盘 workspaces/<ws_id>/runs/<run_id>.json）
type RunAggregate struct {
    SchemaVersion        uint32                  // 瞬态运行记录版本，跨大版本直接拒绝恢复
    RunID                string
    WorkspaceID          string
    RunGeneration        uint64
    SupersedesRunID      string
    Revision             uint64                  // 单调递增乐观锁版本号
    Status               RunStatus
    SealedSpec           workspace.SealedWorkspaceSpec
    ActivationSnapshot   governance.ActivationContextSnapshot

    // 原 SM-2 / SM-3 核心收敛权威状态（结构化直存，不再包一层不透明字节流）
    Convergence          ConvergenceState

    // CL-03 物理预算与轮数硬门禁账本
    Budget               BudgetLedger

    // 挂起等待的外部治理工单引用（当 Status == RunStatusWaitingGovernance 时非空）
    PendingTicket        *PendingGovernanceWait

    // 原 blocks/result 终态产物（当 Status 进入终态时在同一原子事务中封存写入）
    TerminalResult       *SealedTerminalResult

    CreatedAt            int64
    UpdatedAt            int64
    CompletedAt          *int64
}

// ConvergenceState 纯确定性收敛状态（原 SM-2 Authority/Focus + SM-3 Dispatch Receipt）
type ConvergenceState struct {
    OrderedCWIIDs        []string                // 严格保序的 Coverage Work Item 列表
    ActiveFocusCWIID     string
    Items                map[string]CoverageWorkItemState
    WorkingObservation   *WorkingScopeObservation // CL-01 工作空间范围观察快照
    EvidenceRecords      map[string]EvidenceRecord
    EvidenceBindings     map[string]CoverageEvidenceBinding // 仅 StepTransition 可写入
    LastDispatchReceipt  *DispatchReceipt        // 幂等崩溃重驱动去重锚点
    RepairHistory        []SemanticRepairFeedback // CL-02 因果执行修复反馈链
}

// BudgetLedger CL-03 全局与逐 CWI 物理预算账本
type BudgetLedger struct {
    Policy               BudgetPolicy            // 来自 Template/WorkPolicy 的封存配额上限
    TotalTransitions     uint32
    TotalLLMCalls        uint32
    TotalPromptTokens    uint64
    TotalOutputTokens    uint64
    ElapsedMillis        int64
    PerCWIUsage          map[string]CWIBudgetUsage // 含总轮数、草稿轮数、诊断探针数、补充修复数
}

// SealedTerminalResult 终态裁决产物（内聚原 blocks/result 核心语义）
type SealedTerminalResult struct {
    ResultID             string
    Disposition          ResultDisposition       // accepted | rejected | cancelled | superseded
    Summary              string
    DoDVerdicts          []DoDItemVerdict
    Artifacts            []ArtifactRecord
    TerminalHash         string
}
```

### 3.3 `contract/governance`：统一挂起工单与静态上下文快照

消除 `decision`（17 个 Topic）、`approval` 与 `governance` 三模块间的碎片化信封，用单一 `GovernanceTicket` 表达全部受管阻塞点，并用**强类型指针三选一（严禁 `any`）**承载具体语义：

```go
package governance

type TicketKind string

const (
    TicketKindClarification   TicketKind = "clarification"    // 创作准入或运行期定义歧义澄清
    TicketKindRuntimeDecision TicketKind = "runtime_decision" // 能力获取、合同变更提案或策略分支选择
    TicketKindApprovalGrant   TicketKind = "approval_grant"   // 高危 Shell / 外部 Web / SSH 副作用授权
)

type TicketStatus string

const (
    TicketStatusOpen     TicketStatus = "open"
    TicketStatusResolved TicketStatus = "resolved"
    TicketStatusApproved TicketStatus = "approved"
    TicketStatusRejected TicketStatus = "rejected"
    TicketStatusExpired  TicketStatus = "expired"
)

type GovernanceTicket struct {
    TicketID             string
    WorkspaceID          string
    RunID                string                  // 创作期澄清为空，运行期工单必填
    CWIID                string
    Kind                 TicketKind
    Status               TicketStatus
    Revision             uint64

    // 强类型变体载荷：创建时严格校验仅有一个非 nil
    Clarification        *ClarificationPayload
    RuntimeDecision      *RuntimeDecisionPayload
    ApprovalGrant        *ApprovalGrantPayload

    // 原 kernel/governance 的自动治理评估轨迹（创建事务内同步计算落盘）
    AutoEvaluation       *AutoGovernanceEvaluation
    Resolution           *TicketResolution
    CreatedAt            int64
    ResolvedAt           *int64
}

// ApprovalGrantPayload 供能力执行器离线核验的不可变授权上下文
type ApprovalGrantPayload struct {
    CapabilityKind       string                  // web | ssh | shell | git
    OperationSummary     string
    TargetScopeHash      string                  // 能力执行器在执行前强校验实际入参 Hash 与此一致
    ApprovedGrantToken   string
}
```

### 3.4 `contract/audit`：精简后的提交后领域事实信封

EventHub 生产 Topic 严格收敛至 **16 个提交后事实（Domain Facts）**，统一包裹在强类型事件信封中：

| 序号 | 事实 Topic 名称 | 唯一发布模块 | 触发时机（均在本地原子落盘成功后） | 订阅消费者 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `/workspace/fact/candidate-updated` | `workspace` | 创作输入保存或六类审查完成 | `eventstream`, `workorchd` |
| 2 | `/workspace/fact/spec-promoted` | `workspace` | 用户精确确认并封存 `SealedWorkspaceSpec` | `eventstream`, `workorchd` |
| 3 | `/workspace/fact/deleted` | `workspace` | 目录原子移入 `.trash` 完成 | `workorchd`（清理内存投影） |
| 4 | `/execution/fact/run-created` | `execution` | 新 `RunAggregate` 初始落盘并绑定活跃锁 | `eventstream`, `workorchd` |
| 5 | `/execution/fact/step-committed` | `execution` | 单步 `StepTransition` 与副作用回执落盘 | `eventstream`, `workorchd` |
| 6 | `/execution/fact/observation-recorded` | `execution` | `CL-01` 只读工作范围观察快照更新 | `eventstream`, `workorchd` |
| 7 | `/execution/fact/evidence-sealed` | `execution` | `CWI` 封存 `CoverageEvidenceBinding` | `eventstream`, `workorchd` |
| 8 | `/execution/fact/budget-warning-or-halt` | `execution` | `CL-03` 预算触及预警线或硬门禁阻断 | `eventstream`, `workorchd` |
| 9 | `/execution/fact/run-waiting-governance` | `execution` | `Run` 挂起等待 `GovernanceTicket` 裁决 | `eventstream`, `workorchd` |
| 10 | `/execution/fact/run-resumed` | `execution` | 工单裁决完成或进程重启幂等恢复续跑 | `eventstream`, `workorchd` |
| 11 | `/execution/fact/run-terminal-sealed` | `execution` | `Run` 终态与 `SealedTerminalResult` 原子落盘 | `eventstream`, `workorchd` |
| 12 | `/governance/fact/ticket-opened` | `governance` | 新澄清/决策/审批工单落盘（未自动放行） | `eventstream`, `workorchd` |
| 13 | `/governance/fact/ticket-auto-resolved` | `governance` | 内联自动治理规则当场完成裁决放行 | `eventstream`, `workorchd` |
| 14 | `/governance/fact/ticket-resolved` | `governance` | 人工通过 Web/TUI 提交工单确认或拒绝 | `eventstream`, `workorchd` |
| 15 | `/catalog/fact/asset-changed` | `catalog` | Soul / Skill / MCPRegistry / Memory 变更 | `eventstream`, `workorchd` |
| 16 | `/eventstream/fact/record-appended` | `eventstream` | 审计记录写入 `events.jsonl` 更新高水位 | `workorchd`（驱动 SSE 推送） |

## 4. 执行引擎重构：`RunActor` 与纯函数双层状态机

### 4.1 生命周期与驱动层合一（`RunSupervisor` + `RunActor`）

用单 Run 单协程模型替代原 `blocks/run`（`SM-1`）与 `kernel/orchestrator`（`SM-4`）的跨模块同步锁阵：

| 当前 `RunStatus` | 输入信号 / 条件 | 下一 `RunStatus` | 同事务持久化与边界副作用 |
| :--- | :--- | :--- | :--- |
| `(不存在)` | `StartRun(WorkspaceActivationAdmission)` | `Created` → `Running` | 原子写入 `runs/<run_id>.json`（`Rev=1`），记录 `MemoryRecallTrace`，拉起专属 `RunActor` |
| `Running` | `StepTransition` 产出 `EffectContinue` | `Running` | 执行单次能力调用，将回执喂回 `StepTransition`，原子写入 `Rev+1` 并投递下一轮自驱信号 |
| `Running` | `StepTransition` 产出 `EffectWaitGovernance` | `WaitingGovernance` | 调用 `GovernancePort.OpenTicket`；若内联自动放行则保持 `Running` 继续推进；若需人工确认则落盘 `PendingTicket` 后优雅退出 `RunActor` 协程释放内存 |
| `WaitingGovernance` | 人工裁决工单触发 `ResumeRun(runID, ticketID)` | `Running` | 校验工单裁决与 `PendingTicket` 匹配，清除挂起标记并重新拉起唯一 `RunActor` 续跑 |
| `Running` / `WaitingGovernance` | `StepTransition` 裁决全部 DoD 满足 | `Succeeded` | 同一 `RunAggregate` 事务内封存 `SealedTerminalResult(accepted)`，幂等调用 `WorkspacePort.ReleaseActiveRun` |
| `Running` / `WaitingGovernance` | 预算耗尽（`CL-03`）/ 审批拒绝 / 不可恢复违例 | `Failed` | 同一事务内封存失败诊断与 `SealedTerminalResult(rejected)`，释放 Workspace 活跃锁 |
| `Running` / `WaitingGovernance` | 用户显式发起 `CancelRun` / 新世代替代 | `Cancelled` / `Superseded` | 取消当前能力调用 Context，封存终态原因并释放 Workspace 活跃锁 |
| `Running`（崩溃重启后） | 进程启动 `RecoverIncompleteRuns()` 扫描发现 | `Running` | 校验 `LastDispatchReceipt` 幂等性（未提交派发按密封规则重放或作废），拉起 `RunActor` 原地续跑 |

`RunSupervisor` 仅维护一张极简的活跃路由表 `activeActors map[string]*runActorHandle`（单把轻量 `sync.Mutex` 仅保护协程注册与注销，绝不包裹磁盘 I/O 或能力调用），单个 `RunActor` 核心循环逻辑如下：

```go
func (a *runActor) loop(processCtx context.Context) {
    defer a.supervisor.unregister(a.runID)

    for {
        select {
        case <-processCtx.Done():
            return // 进程优雅退出，状态已落盘，下次启动由 RecoverIncompleteRuns 幂等接管
        case sig := <-a.signals:
            if sig.Kind == SignalCancel {
                a.sealCancellation()
                return
            }
            done := a.driveSingleStep(processCtx)
            if done {
                return // 已进入终态或转入 WaitingGovernance 休眠态
            }
        }
    }
}
```

### 4.2 权威收敛与分级派发纯函数化（`StepTransition`）

将原 `SM-2` 与 `SM-3` 合并提炼为**零外部依赖、零锁、零 EventHub 调用**的纯函数：

```go
func StepTransition(
    agg RunAggregate,
    input StepInputFact, // StartupFact | ObservationFact | CapabilityReceiptFact | GovernanceResolutionFact
) (next ConvergenceState, nextBudget BudgetLedger, effects []RuntimeEffect, terminal *SealedTerminalResult, err error)
```

为消除原先 `SM-3` 对一切操作无差别执行 8 道重型事务关卡带来的吞吐损耗，派发副作用严格划分为两档：

1. **档位 A：`ReadOnlyObservation`（单跳轻量只读观察通道）**
   - **适用范围**：`CL-01` 工作空间目录树与文件元数据观察、指定范围内代码读取、`shell` 执行环境只读探针、`git status/diff` 只读快照。
   - **执行规则**：`StepTransition` 校验目标路径严格位于 `SealedSpec.ResolvedProjectDir` 作用域内且未超出 `BudgetLedger.PerCWIUsage[cwi].DiagnosticQuota`，直接产出 `EffectObserveScope`；`RunActor` 同步调用对应只读能力接口获取客观快照，直接作为 `ObservationFact` 提交至下一轮 `StepTransition` 更新 `WorkingObservation`，免除候选文档提案、可行性握手与授权工单开销。
2. **档位 B：`MutatingOperation`（完整门禁变更与外部交互通道）**
   - **适用范围**：修改/新建/删除工作区文件、运行构建测试或变更类 `shell` 命令、`git` 提交、`mcp` 外部工具调用、`web`/`ssh` 访问。
   - **执行规则**：保留完整安全闭环——① `CL-08` 语义预检与作用域合规核验 → ② 记录目标文件修改前 `PreimageHash` → ③ 若命中高危策略或跨域访问，产出 `EffectWaitGovernance(ApprovalGrant)` 挂起获取绑定 `TargetScopeHash` 的批准令牌 → ④ 原子落盘 `sealed` 派发记录（防崩溃重复执行非幂等操作）→ ⑤ 调用 `CapabilityExecutor` 执行并带回客观事实回执 → ⑥ 对账成功则由 `StepTransition` 封存 `CoverageEvidenceBinding`，校验失败则生成 `CL-02` `SemanticRepairFeedback` 进入有限轮修复。

## 5. 模块间编译期窄接口契约与 AST 架构守卫

### 5.1 核心模块窄接口定义（Port Interfaces）

各核心模块仅通过 `internal/pkg/contract/*` 中立类型与以下窄接口通信，编译期彻底杜绝 `any` / `map[string]any`：

```go
// WorkspacePort 由 kernel/workspace 实现
type WorkspacePort interface {
    EnsureTemplateDefaults(ctx context.Context) error
    SaveCandidateAndReview(ctx context.Context, req workspace.SaveCandidateRequest) (workspace.DefinitionAdmissionCandidate, error)
    PromoteCandidate(ctx context.Context, workspaceID string, expectedRev uint64) (workspace.SealedWorkspaceSpec, error)
    AcquireExecutionAdmission(ctx context.Context, workspaceID string, expectedInputHash string) (workspace.WorkspaceActivationAdmission, error)
    ReleaseActiveRun(ctx context.Context, workspaceID string, runID string, terminalStatus execution.RunStatus) error
    DeleteWorkspace(ctx context.Context, workspaceID string) error
    GetWorkspaceView(ctx context.Context, workspaceID string) (workspace.WorkspaceDetail, error)
    ListWorkspaces(ctx context.Context, filter workspace.ListFilter) ([]workspace.WorkspaceSummary, error)
}

// ExecutionPort 由 kernel/execution 实现
type ExecutionPort interface {
    RecoverIncompleteRuns(ctx context.Context) error
    StartRun(ctx context.Context, admission workspace.WorkspaceActivationAdmission, snap governance.ActivationContextSnapshot) (execution.RunSummary, error)
    ResumeRunByTicket(ctx context.Context, runID string, ticket governance.GovernanceTicket) error
    CancelRun(ctx context.Context, workspaceID string, runID string, reason string) error
    HasActiveRun(workspaceID string) bool
    GetRunAggregate(ctx context.Context, workspaceID string, runID string) (execution.RunAggregate, error)
    ListRunsByWorkspace(ctx context.Context, workspaceID string) ([]execution.RunSummary, error)
}

// GovernancePort 由 kernel/governance 实现（含同步内联自动治理评估）
type GovernancePort interface {
    OpenTicket(ctx context.Context, req governance.OpenTicketRequest) (governance.GovernanceTicket, error)
    ResolveTicket(ctx context.Context, req governance.ResolveTicketRequest) (governance.GovernanceTicket, error)
    ResolveClarificationsByReplacement(ctx context.Context, workspaceID string, supersededTicketIDs []string) error
    GetTicket(ctx context.Context, workspaceID string, ticketID string) (governance.GovernanceTicket, error)
    ListTickets(ctx context.Context, filter governance.TicketFilter) ([]governance.GovernanceTicket, error)
}

// CatalogPort 由 kernel/catalog 实现（统一 Soul / Skill / MCPRegistry / Memory）
type CatalogPort interface {
    EnsureDefaults(ctx context.Context) error
    PrepareActivationSnapshot(ctx context.Context, req governance.PrepareContextRequest) (governance.ActivationContextSnapshot, error)
    RecordMemoryRecallTrace(ctx context.Context, trace governance.MemoryRecallTrace) error
    // 附带面向 workorchd 管理台的具体强类型 Soul / Skill / MCPRegistry / Memory CRUD 方法
}

// CapabilityExecutor 由 7 个能力块各自实现具体强类型执行器并注册至 CapabilityRegistry
type CapabilityRegistry interface {
    File() FileExecutor
    Git() GitExecutor
    LLM() LLMExecutor
    MCP() MCPExecutor
    Shell() ShellExecutor
    SSH() SSHExecutor
    Web() WebExecutor
}
```

### 5.2 AST 架构守卫测试升级规则

保留并升级 [contract_inventory_test.go](https://raw.githubusercontent.com/muidea/workorch/refs/heads/master/internal/modules/contract_inventory_test.go) 与事件审计测试，用静态分析守护简化后的边界：

1. **禁止跨模块私有包引用**：通过 `go/parser` 扫描 `internal/modules/**` 的 `import` 列表，任何模块严禁导入其他模块的 `biz`、`repo` 或 `internal` 子包，仅允许依赖公开 Port 接口与 `internal/pkg/contract/*`。
2. **公开 Port 接口零弱类型守卫**：AST 扫描所有 `*Port` 与 `*Executor` 接口方法签名及 `contract/*` 导出结构体字段，一旦出现 `any`、`interface{}` 或 `map[string]any` 立即阻断编译测试。
3. **EventHub 规模与单向性硬门禁**：将生产 Topic 数量门禁更新为 `len(productionTopics) <= 20`，并断言 `kernel/{workspace,execution,governance,catalog}` 与 7 个能力块**零订阅**任何业务 Topic（仅允许发布事实；仅 `blocks/eventstream` 与 `application/workorchd` 允许注册订阅消费者），从物理拓扑上根除 EventHub 循环触发与 `RT-002` 订阅竞态。
4. **模块契约文档联动校验**：保留每个保留模块 `readme.md` 必填章节与引用 `Test...` 函数真实性扫描。

## 6. 物理分目录存储引擎与零协议删除设计

### 6.1 磁盘目录物理布局

改造 [atomic_file.go](https://github.com/muidea/workorch/blob/master/internal/pkg/repository/file/atomic_file.go) 单文件全表序列化模式，建立物理隔离存储树：

```text
<data_dir>/
├── .lock                              # 进程级排他文件锁 (flock)，阻止本地双写踩踏
├── global/
│   ├── souls.json                     # Schema v1（向后兼容演进）
│   ├── skills.json                    # Schema v1（向后兼容演进）
│   └── mcp_registry.json              # Schema v1（向后兼容演进）
├── workspaces/
│   └── <workspace_id>/
│       ├── workspace.json             # 创作候选 + 已封存 SealedWorkspaceSpec（Schema v1 向后兼容）
│       ├── memory.json                # Scoped MemoryItems + MemoryRecallTraces（Schema v1 向后兼容）
│       ├── tickets.json               # 该 Workspace 下的全部 GovernanceTickets
│       ├── events.jsonl               # 顺序追加写的 EventRecord 审计日志（O(1) 单条追加 + fsync）
│       └── runs/
│           ├── <run_id_1>.json        # 单个 RunAggregate 完整状态（内含 Result，原子 rename 覆盖写）
│           └── <run_id_2>.json
└── .trash/
    └── <workspace_id>_<unix_nano>/    # 原子删除暂存目录，后台异步 RemoveAll 并在启动时兜底清理
```

### 6.2 原子提交、写放大消除与单动作删除流程

1. **高频 CAS 写放大消除**：运行期每次 `StepTransition` 仅序列化当前活跃的单个 `<run_id>.json`（通过 `filecommit` 写入同目录临时文件 → 文件 `fsync` → `os.Rename` → 父目录 `fsync`，严格保持 `0o600` 权限并在异常时失效内存缓存），不再随历史 Run 数量增长产生 $O(N)$ 全表重写；审计流 `events.jsonl` 采用带行校验的顺序 `O_APPEND` 追加写。
2. **零墓碑单动作删除流程**：
   - 用户请求 `DeleteWorkspace(wsID)` → `workspace` 模块获取该 `wsID` 的内存排他写锁；
   - 同步询问 `ExecutionPort.HasActiveRun(wsID)`：若存在活跃 `RunActor`，直接拒绝删除（或按显式指令先执行 `CancelRun` 等待协程退出）；
   - 执行单次操作系统原子调用 `os.Rename("<data_dir>/workspaces/<wsID>", "<data_dir>/.trash/<wsID>_<ts>")` 并 `fsync` 父目录；
   - 发布 `/workspace/fact/deleted` 通知 `workorchd` 清理内存投影，随后异步 `os.RemoveAll` 回收 `.trash` 子目录（进程启动时自动清空 `.trash/` 残留）。
   - **收益**：直接删掉原分布在 `approval`、`decision`、`result`、`memory`、`eventstream`、`run` 6 个模块中的全部 Tombstone 数据结构、`SealWorkspace*Deletion` / `PurgeWorkspace*` 命令与 `workorchdeletioncontract` 包。
3. **静态资产与瞬态运行态版本兼容解耦**：针对 [TODO.md](https://github.com/muidea/workorch/blob/master/TODO.md) `CL-09` 的版本策略，对 `global/*.json`、`workspace.json`、`memory.json` 提供轻量级字段默认值升级兼容（确保升级二进制不丢失用户沉淀的 Prompt/Skill/MCP/Workspace 资产）；仅对 `runs/<run_id>.json` 保持“非当前 `SchemaVersion` 拒绝恢复、保留只读归档”的极简策略。

## 7. 基于简化架构的 `RT-001`（`CL-00` ~ `CL-12`）闭环方案

在剥离跨组件消息胶水后，原本受阻的 `RT-001` 核心切片可在 `execution` 模块内直接闭环：

### 7.1 `CL-01` 工作范围观察与 `ImplementationWorkPolicy` 解锁

- **数据流闭环**：当 `SealedWorkspaceSpec.WorkPolicy` 声明启用一般开发迭代工作时，不再在准入或启动入口硬拒绝。每个 `CWI` 激活进入焦点后，`StepTransition` 首轮自动检查 `WorkingObservation` 是否为空或已因前序变更失效（`Stale == true`）；若需刷新，产出 `ReadOnlyObservation` 档位的 `EffectObserveScope`（限定相对路径白名单、最大文件数、最大字节数与忽略规则），采集目录树摘要与关键文件指纹写入 `ConvergenceState.WorkingObservation`。
- **写集合联动**：每当档位 B `MutatingOperation`（如 `file` 写入或 `shell` 构建生成文件）回执返回文件变更集，`StepTransition` 自动增量更新或标记刷新 `WorkingObservation`，为后续语义规划和证据对账提供受控的真实文件视图。

### 7.2 `CL-03` 物理预算硬门禁闭环

在 `StepTransition` 入口第一行执行纯函数守卫 `checkBudgetGate(agg.Budget, agg.Convergence.ActiveFocusCWIID, input)`，覆盖四类硬指标：

| 预算维度 | 账本字段 | 门禁触发动作 |
| :--- | :--- | :--- |
| 单 CWI 总迭代轮数上限 | `PerCWIUsage[cwi].TotalRounds <= Policy.MaxRoundsPerCWI` | 超限立即阻断后续派发，根据策略封存确定性 `Failed(ErrCWIBudgetExhausted)` 或开启一次人工 `RuntimeDecision` 续额工单 |
| 单 CWI 细分额度（草稿/诊断/补充修复） | `DraftQuota` / `DiagnosticQuota` / `RepairQuota` | 诊断探针超限则禁止继续发起 `ReadOnlyObservation` 强制进入收敛裁决；修复超限则停止重试直接进入失败终态 |
| 全局状态跃迁与 Token 硬上限 | `TotalTransitions` / `TotalPromptTokens + TotalOutputTokens` | 防止多 CWI 累加失控，触顶即刻原子封存终态并保留已完成 CWI 的证据账本 |
| 单次操作与整 Run 墙钟超时 | `ElapsedMillis <= Policy.MaxWallClockMillis` | 由 `RunActor` 定时器与能力调用 `context.WithTimeout` 双重强制收敛 |

### 7.3 单 CWI 端到端迭代与验收有限状态闭环

在单一 `CWI` 内部，`StepTransition` 按确定性五步推进直至全部 `CWI` 封存证据：

1. **Scope Observe（`CL-01`）**：通过 `ReadOnlyObservation` 获取受控工作区观察快照。
2. **Semantic Plan & Preflight（`CL-00` / `CL-08`）**：调用 `LLMExecutor` 生成结构化操作提案与验证计划，纯函数执行路径边界、命令白名单与参数完整性预检。
3. **Governed Execute（档位 B）**：核验 preimage 与审批令牌，通过 `FileExecutor` / `ShellExecutor` / `GitExecutor` 执行受控变更并记录客观回执。
4. **Deterministic Verify**：在密封校验环境下执行测试或静态检查命令，采集退出码、结构化输出与文件后置 Hash。
5. **Evidence Bind or Causal Repair（`CL-02`）**：若校验满足当前 `CWI` 对账契约，由 `StepTransition` 封存不可变 `CoverageEvidenceBinding` 并切入下一 `CWI`；若未满足且 `RepairQuota` 有剩余，构造携带精确失败归因的 `SemanticRepairFeedback` 回到第 2 步迭代；全部 `CWI` 绑定完成后一次性合成 `SealedTerminalResult(accepted)`。

## 8. 四阶段无损迁移路线图与验收矩阵

为保证现有 CI 流水线（[ci.yml](https://github.com/muidea/workorch/blob/master/.github/workflows/ci.yml) 与 [Makefile](https://github.com/muidea/workorch/blob/master/Makefile)）在重构期间持续可构建、可验证，严格按以下 **4 个独立可提交阶段** 推进：

| 阶段 | 核心改造范围 | 关键删除项（减法清单） | 阶段准出与 CI 验收标准 |
| :--- | :--- | :--- | :--- |
| **Phase 1：存储分目录与外围模块归并** | 1. 落地 `<data_dir>/global` 与 `workspaces/<ws_id>` 分目录存储及 `.lock` 文件锁； 2. 撤销 `kernel/system`； 3. 合并 `soul`+`skill`+`mcpregistry`+`memory` 为 `catalog`； 4. 合并 `governance`+`decision`+`approval` 为统一 `governance` 模块并切换为 Go 窄接口。 | 删除 `kernel/system`、6 个模块的 Tombstone 删除协议、`workorchdeletioncontract` 及约 140 个外围 CRUD/删除 EventHub Topics。 | `make console-test`、`make cli-test`、`make verify-workspace-authoring-contract` 全绿；Workspace 创建、六类审查与单次目录原子删除实测通过。 |
| **Phase 2：执行域三合一与 `RunActor` 替换** | 1. 合并 `orchestrator`+`run`+`result` 为 `kernel/execution`，落地单一 `<run_id>.json` `RunAggregate` 原子落盘； 2. 用每 Run 单一 `RunActor` 替代 `owner.go` 全局锁阵； 3. 7 个能力块切换为 `CapabilityExecutor` 接口注入，EventHub 收敛至 `<= 20` 个事实 Topic。 | 删除 `blocks/run`、`blocks/result` 独立存储适配器、`runtime_restart_terminal.go` 三阶段终态投递租约、剩余 ~180 个内部 RPC Topics。 | 更新 AST 守卫测试（锁死 `Topics <= 20` 及零反向订阅）；移除 `GOTEST_PACKAGE_PARALLELISM=1` 限制后执行 `go test -race -count=10 ./...` 零偶发失败（彻底关闭 `RT-002`）。 |
| **Phase 3：`StepTransition` 纯函数化与契约包收口** | 1. 将 `SM-2`/`SM-3` 提纯为无 I/O 的 `StepTransition` 函数，拆出 `ReadOnlyObservation` 与 `MutatingOperation` 两档派发通道； 2. 将 12 个 `workorch*contract` 包归并为 `contract/{workspace,execution,governance,audit}` 4 个包。 | 删除旧 12 个碎片契约包中的重复映射层及只读操作冗余候选提案事务。 | `StepTransition` 纯内存表驱动单测覆盖正常收敛、审批阻塞、崩溃幂等重驱全部路径；`make verify-boundary-contract` 全绿。 |
| **Phase 4：`RT-001` 业务闭环与全链路验收** | 1. 在 `ReadOnlyObservation` 上接通 `CL-01` 工作范围观察并放开 `ImplementationWorkPolicy`； 2. 在 `StepTransition` 入口启用 `CL-03` `BudgetLedger` 硬门禁； 3. 串联 `CL-02`/`CL-08` 多轮修改与验收闭环，同步更新 `README.md` 与 `AGENTS.md` 真相源。 | 清理 `TODO.md` 中 `RT-001` 与 `RT-002` 历史遗留阻断开关与过渡兼容桩代码。 | `make verify-ci-mvp-file`（`verify_workorch_managed_full.sh`）及真实多轮代码修改+测试验证端到端工作流一次跑通收敛。 |
