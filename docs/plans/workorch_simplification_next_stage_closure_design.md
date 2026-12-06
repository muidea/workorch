# WorkOrch 架构与逻辑简化下一阶段深度收口设计说明书

- **文档版本**：v3.1（Post-`ac727088` 评审修订版，下一阶段收口实施规划）
- **状态与权威标识**：`archived`（已于 `8679153a` 完成全部 Slice C0~C3 代码收口；规划/设计说明，**不作为现行系统规范权威**；现行规范以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md) 与各组件 `readme.md` 为准）
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
- **核验代码基线**：`master` 分支 `HEAD = ac727088`（第 `1,472` 次提交，`16` 个框架单元，`248` 个生产 EventHub Topics，`4` 个整合契约包）
- **前置设计基线**：[workorch_architecture_simplification_design.md](../workorch_architecture_simplification_design.md)（`v2.1`）与 [current-status-and-remaining-items-20261205.md](current-status-and-remaining-items-20261205.md)
- **定稿归档路径**：`docs/plans/workorch_simplification_next_stage_closure_design.md`（已按 `AGENTS.md` 文档规范归入 `docs/plans/` 并登记至 `docs/plans/README.md`）

> **v3.1 评审修订说明**：相对 v3.0，本版修正了 5 项经实盘代码核验发现的事实偏差与架构冲突：① 删除与已落地 `Facts.EvidenceApplicabilityDependencyPool`（`P0-2`）重复且不兼容的 `Slice C3` / `GAP-4`；② 将 `Slice C0` 从虚构的 `go test` 超时排查对齐为 [ci.yml](../../.github/workflows/ci.yml) 真实 6 步流程与生成器跨包 `gen*Ext_*` 重复消除（占 `projection_value_ops_generated.go` `1,555` 个函数的 `1,113` 个 / `71.6%`）；③ 保留 [workspace_scoped_repositories.go](../../internal/pkg/workorchrepo/workspace_scoped_repositories.go) 现行物理目录布局（`internal/workspaces/<ws_id>/...`、`catalog/`、`meta/`、`system/`）并分步补足 `CodecStore` 作用域能力后再切流；④ 撤销 `kernel/governance` 中违背独立 owner 读与异步两阶段 trace 不变量的“开单同步内联评估”及不存在的 `ImmutableApprovalContext`/`TargetScopeHash`/`grantSigner` 设想，改为内部样板去重；⑤ 遵守 `go-multi-module-dev` 不设文件行数机械上限，保留 `orchestrator/biz/owner.go` 薄入口、先做 `aggregate_invariant` Profile 定位再优化，并以分级并行度替代粗暴全局 `-p=4`。

## 1. 基线审计定性与下一阶段核心目标

### 1.1 `ac727088` 重构提交后的真实状态定性

提交 `ac727088`（`refactor: consolidate runtime units and migrate display reads to Track B ReadViews`，`1,290` 个文件，`+115,702 / -41,114` 行，净增 `+74,588` 行）已完成前序方案中**外部模块拓扑收敛、双轨制基础设施、契约整合与 `P0-2` 依赖快照池核心结构**：

1. **框架单元收敛到位（`22 -> 16` 单元）**：`kernel/system` 已移除；`soul`、`skill`、`mcpregistry`、`memory` 已归入 `internal/modules/blocks/catalog`；`decision`、`approval`、`governance` 已归入 `internal/modules/kernel/governance`；`AGENTS.md` 与 [contract_inventory_test.go](../../internal/modules/contract_inventory_test.go) 已锁定 **16 单元基线**（`1` Initiator + `4` Modules + `11` Blocks，含 `4` 个资源 Owner Blocks 与 `7` 个能力 Blocks，修正了 `v2.1` 误算为 `15` 单元的笔误）。
2. **Track B `*ReadView` 双轨制与 Topic 压降达标（`335 -> 248`）**：`AGENTS.md` 已明确仅授权 `application/workorchd` 通过 `workorchdeps` 解析 detached-clone `*ReadView`（`services/workorch` 仅解析 `ApplicationReadView`），严禁 Kernel 与 Block 横向调用他方 `*ReadView`，并由 [contract_inventory_test.go](../../internal/modules/contract_inventory_test.go) 中的 AST 守卫 `TestReadViewContractsAndIsolation` 强制拦截；裁剪只读查询、27 个 `/cli/*` 读 Topic 与 5 组非编排墓碑后，`expectedProductionTopicCount` 已压降至 **`248`**（满足 `<= 250` 上限）。
3. **契约包整合、新基建与 `P0-2` 依赖快照池已就位**：8 个旧碎片契约包已收敛为 `workorchdefinitioncontract`、`workorchgovernancecontract`、`workorchprojectioncontract`、`workorchruntimecontract` 4 个包；AST 零反射生成器 [generate-runtime-value-ops.go](../../scripts/generate-runtime-value-ops.go)（`1,362` 行）、泛型命令辅助 [typed_command.go](../../internal/pkg/eventcontract/typed_command.go)（`140` 行）与泛型仓储 [codec_store.go](../../internal/pkg/repository/codec_store.go)（`244` 行）均已就绪；`P0-2` 对应的 `RuntimeOwnerRevisionSetPoolEntry`、`Facts.EvidenceApplicabilityDependencyPool` 及 `RuntimeEvidenceApplicabilityObservation.{DependenciesPoolIndex *int, DependenciesDigest string}` 已在 [runtime_evidence_applicability_observation.go](../../internal/pkg/workorchruntimecontract/runtime_evidence_applicability_observation.go) 与 [evidence_applicability_transition.go](../../internal/modules/kernel/orchestrator/biz/runtime/evidence_applicability_transition.go) 落地，并已接入 [runtime_state_json_stream.go](../../internal/pkg/workorchruntimecontract/runtime_state_json_stream.go) 的 `writeSliceFieldSpan` 快路径。

与此同时，实测分析揭示了当前真实的**“基建已成、生成膨胀、旧样板未清退、且 CI 红灯待定位”**现状：`ac727088` 净增的 `+74,588` 行中，仅 3 个自动生成文件就占 **`85,575` 行**（`projection_value_ops_generated.go` `47,740` 行 + `runtime_value_ops_generated.go` `36,064` 行 + `definition_value_ops_generated.go` `1,771` 行），意味着**手写业务代码实际已经净减少约 `1.1` 万行**；真正的膨胀元凶是**生成器 `-closure` 跨包重复展开**与**存量仓储/路由器尚未全面切流删除旧手写代码**。

### 1.2 待收口五大差距与量化验收目标矩阵

| 问题编号 | 待收口问题域 | `ac727088` 实测现状 | 下一阶段收口目标基线 |
| :--- | :--- | :--- | :--- |
| **GAP-1** | **主干 CI `#305` 红灯与失败根因** | `.github/workflows/ci.yml #305` 运行 `30m 54s` 后以 `exit code 2` 失败；注：该工作流并不跑 `make test`，实际仅运行 6 项边界/CLI/前端/部署验证 | 获取 `#305` 真实失败 step 与日志，逐项修复至全绿，并优化受管构建/验证耗时 |
| **GAP-2** | **生成器跨包重复膨胀与仓储切流滞后** | 生成文件占 `85,575` 行（仅 `projection` 就含 `1,113` 个跨包重复 `gen*Ext_*`）；`file.go` `5,259` 行、`memory.go` `4,130` 行、`workspace_scoped_repositories.go` `4,480` 行仍大量手写 | 生成器改为跨包方法委托并按需生成 `clone/equal/hash`（净减 `~35k~45k` 行）；平面表与适配后的作用域标准子表切流 `CodecStore`，清退残余手写 `Clone` 与旧命令断言 |
| **GAP-3** | **`governance/biz` 内部平行样板未收口** | `governance/biz` 下保留平行 `approval_*`（11 文件）与 `decision_*`（8 文件）路由器、scope/response 校验与 3 套对账循环 | 严格维持独立 `Decision`/`Approval` 与两阶段 `AutoGovernanceTrace` 外部契约，收口内部 `typed_command` 路由、共用验证 helper 与统一对账重试骨架 |
| **GAP-4** | **编排器热点线性扫描与串行测试耗时** | `orchestrator/biz/owner.go` `3,683` 行职责混杂；`aggregate_invariant.go` `2,208` 行（仅 `4` 处 `.Clone`，存在 `sealedDispatchByID` 等线性扫描）；`Makefile` 锁死 `GOTEST_PACKAGE_PARALLELISM ?= 1` | 保持 `owner.go` 为薄生命周期入口，按边界安全抽离内聚协程/协调 helper；基于 `-bench -cpuprofile` 消除 `aggregate_invariant` 线性扫描热点；在不破坏文件隔离前提下分层启用测试并行度 |
| **GAP-5** | **全仓文档真相源漂移** | 根目录 `README.md` 仍写 `22 framework units`、`335 typed topics` 与 `kernel/system`；`TODO.md` 未勾选已完成的 `P0-2` 快照池与结构收口进展；`v2.1` 误写 `15` 单元 | `README.md`、`TODO.md`、`docs/` 全部对齐 `16` 单元、`248`（`<= 250`）EventHub Topic 与 `*ReadView` 双轨制现状 |

### 1.3 全程锁死的四大红线与实盘协议边界（严禁回退）

下一阶段所有收口切片必须严格服从以下不可变红线与协议归属：

1. **四大红线不变**：① **长任务绝不设累计轮数封顶**（严禁 `MaxRoundsPerCWI` / 全局步数上限，以重复状态无进展判定 + 单步物理边界 + 真实资源账本独立约束）；② **单一现行契约**（零旧版迁移、零历史回填，入口拒绝非现行材料）；③ **Runtime Core 业务中立**；④ **单状态机单 Owner、仅由 Owner 私有内部事件触发状态跃迁，全链路数据保真**。
2. **双轨通信铁律不变**：Track B `*ReadView` **仅限 `application/workorchd` 渲染展示/投影消费**（`services/workorch` 仅消费 `ApplicationReadView`），严禁任何 Kernel 或 Block 横向调用他方 `*ReadView`；凡涉及状态变更、能力密封派发、`STEP04` / 激活准入前事实观察（如 `ObservePreparation*`、`ObserveRegistryCatalog`、`queryRunExecutionIntentReceipt`）及生命周期通知，100% 走强类型 EventHub 与接收方 Owner Lane。
3. **核心正确性协议归属不变**：
   - `C0–C5` 缓存稳定前缀维持 `stablePrefixHash` 字节级零漂移；
   - `providerSubmitted` / `unknown` 崩溃恢复严禁自动重入外部副作用，强制走结构化对账结算；
   - `OwnerRevisionSet` 共享依赖变更与 `EvidenceApplicabilityDependencyPool` 索引/摘要闭环触发关联 CWI 原子失效重开，并由 `SM-4` Tick-1 前置封存新对账代际；
   - `input_semantics` 归属 `kernel/orchestrator`（`SM-2 / SM-3` 审查验证输入一致性并推进受保护 `InputRevision`，绝不篡改已封存 `Goal/DoD`）；运行期隐式 `one-of`/歧义走专用 `runtime_definition_clarification` 工单，经新候选确认与显式 Restart 后，由 `blocks/run` 在 `SM-1` 从属事务中执行显式 `run.replacement` 代际替换；
   - **终态交付三 ACK**（按 `Result -> Workspace -> Run` 顺序确认）与 **Workspace 删除两段静默围栏**（`workspace` 冻结准入置 `draining` → `orchestrator` 依次推进 `quiescing -> quiesced -> evidence-fenced -> purged` 并签发有序 Run 清单 token → `blocks/run` 封存 `retired` → 单次原子 `os.Rename` 至 `.trash/` 并同步更新 `.workorch-data/meta/workspace_index.json`）严格区分、原义保留；
   - **合规准则对齐 `go-multi-module-dev`**：拆分依据是职责边界、并发锁域与可维护性，不以文件行数作为强制拆分阈值，亦不通过物理拆包破坏已有 AST/脚本边界锚点。

## 2. 下一阶段总体架构与四步原子收口拓扑

为吸取 `ac727088` 单次改动上千个文件导致 CI 排障困难的教训，下一阶段严禁大爆炸式提交，拆分为 **4 个独立可验证、单步必绿的原子收口切片（Slice C0 ~ Slice C3）**：

```mermaid
flowchart LR
    C0["Slice C0: CI #305 定位转绿与生成器跨包委托裁剪 (P0)"] --> C1["Slice C1: 平面与适配后作用域仓储切流 CodecStore 及旧样板清退"]
    C1 --> C2["Slice C2: kernel/governance 内部样板去重（保双聚合与两阶段 Trace）"]
    C2 --> C3["Slice C3: Orchestrator 薄入口拆解、Profile 驱动优化、分级并行与文档对齐"]
```

每个 Slice 合入前必须满足两条硬纪律：
- **单切片聚焦单一职责面**：除自动生成文件外，人工改动控制在可逐行审阅的有界范围内，变更须同步更新对应的边界脚本与 manifest 锚点；
- **净代码行数或复杂度可验证收敛**：`Slice C0` 与 `Slice C1` 直接兑现大额**代码净删除（Net Negative LOC）**，彻底消除 `ac727088` 遗留的跨包重复生成与双套仓储冗余；`Slice C2` 与 `Slice C3` 以行为零回归和 Profile/耗时实测收敛为准出依据。

## 3. Slice C0：CI `#305` 定位转绿与生成器跨包委托裁剪（P0 首要任务）

### 3.1 `ci.yml #305` 实况核验与逐步止血规程

核对 [.github/workflows/ci.yml](../../.github/workflows/ci.yml) 可知，CI 工作流已启用 `actions/setup-go@v5` 的 `cache: true`，**并不运行全仓 `make test`**（因此 `#305` 并非 `GOTEST_TIMEOUT ?= 15m` 下的 `go test ./...` 超时），其实际依次执行 6 个步骤：
1. `make verify-boundary-contract`
2. `make cli-test`（`go test ./internal/services/workorch/... --count 1` + `./scripts/verify-cli-architecture.sh`）
3. `make console-test`（`web/workorch-console` 前端单测与组件测试）
4. `make verify-deployed-convergence-manifest-tests`
5. `make verify-workspace-authoring-contract`
6. `./scripts/verify-workorch-managed-full.sh`（环境变量 `WORKORCH_MANAGED_VERIFY_TARGET=verify-ci-mvp-file`）

因此，止血规程必须先查证真实失败点，再定修复范围：
1. **首先调取 CI `#305` 失败日志并本地复现 6 步**：优先检查 `make verify-deployed-convergence-manifest-tests`、`make verify-workspace-authoring-contract`、`make console-test` 与 `./scripts/verify-workorch-managed-full.sh`（重点核查 `verify-ci-mvp-file` 受管脚本在 Track B `*ReadView`、`.workorch-data/{catalog,meta,system}` 路径与二进制启动环节是否有断言失配、环境变量或超时问题）。
2. **修复所有真实失败项**：严格保留现有业务门禁，不通过删弱门禁换取绿灯，直到本地与 GitHub Actions `ci.yml` 全流程稳定转绿。

### 3.2 `scripts/generate-runtime-value-ops.go` 跨包委托与按需裁剪规范

实测 [projection_value_ops_generated.go](../../internal/pkg/workorchprojectioncontract/projection_value_ops_generated.go) 膨胀至 `47,740` 行的首要原因，不是结构字段多，而是其 `1,555` 个 `gen*` 函数中有 **`1,113` 个（`71.6%`）为 `genCloneExt_*` / `genEqualExt_*` / `genHashExt_*` 外部包重复展开函数**。改造 [generate-runtime-value-ops.go](../../scripts/generate-runtime-value-ops.go) 遵循以下规范：

1. **优先跨包方法委托，消除 `gen*Ext_*` 重复生成（最大瘦身项）**：
   - 当字段引用其它 `workorch*contract` 包中已经生成的结构体（即目标类型已有 `CloneRaw()` / `EqualRaw()` / `WriteCanonicalHash(h)` 或 `Clone()` 方法）时，生成器直接生成委托调用，**严禁在当前包 `-closure` 中再把外部类型闭包重生成一遍**；
   - 仅当跨包引用的外部类型**确无生成方法**时，才回退生成极窄的 `gen*Ext_*` 适配函数。
2. **支持按需能力修饰符**：保留默认 `//workorch:gen value_ops`（等价全套）的同时，支持 `//workorch:gen value_ops=clone`、`//workorch:gen value_ops=clone,equal`、`//workorch:gen value_ops=clone,equal,hash`：
   - `workorchprojectioncontract` 下的纯展示 DTO 与只读 `*ReadView` 记录（未被任何 `CanonicalHash` 或深度 `Equal` 调用者消费的类型）按需标为 `value_ops=clone`（`ServiceConfiguration`、`MemoryRecallTrace`、`EventRecord` 等仍被比较/哈希或需深等的类型按调用方实需保留 `equal`）；
   - `workorchgovernancecontract` 评估是否需要补充 `value_ops` 生成以消除手写克隆；
   - `workorchruntimecontract` 的持久化聚合树保留完整 `clone,equal,hash`，避免破坏 `RuntimeRawEqual` 与前缀哈希校验。
3. **可选字段忽略标签**：按需支持结构体 tag `clone:"-"`、`equal:"-"`、`hash:"-"`（仅在后续确实出现非持久化内存索引字段时使用，确保语义显式）。

预期效果：`Slice C0` 通过跨包委托 + `projection` 按需修饰符，可直接在生成代码中净削减 **`~35,000 ~ 45,000` 行**，大幅改善包编译链接体积与 IDE 索引响应，且业务语义零变化。

## 4. Slice C1：仓储层切流 `CodecStore` 与旧手写样板清退设计

### 4.1 仓储层现状核实与物理布局约束

实测代码行数基线：
- [file.go](../../internal/pkg/repository/file/file.go)：**`5,259` 行**；
- [memory.go](../../internal/pkg/repository/memory/memory.go)：**`4,130` 行**；
- [workspace_scoped_repositories.go](../../internal/pkg/workorchrepo/workspace_scoped_repositories.go)：**`4,480` 行**。

同时，现行生产文件布局由 `workspace_scoped_repositories.go` 驱动，**禁止在重构中擅自更改物理目录与文件布局**：
- 全局模板目录：`catalog/workspace_templates.json`（及 Soul/Skill/MCP 相关持久化文件）；
- 受管 MCP 端点目录：`system/mcp-endpoints`（仍被 `http_test.go` 与 `verify-workorch-managed-full.sh` 引用，保留不动）；
- Workspace 索引与全局协调账本：`meta/workspace_index.json`、`meta/eventstream/...`、`meta/workspace-deletions/...`；
- Workspace 作用域目录：`internal/workspaces/<ws_id>/...`、`internal/workspaces/<ws_id>/runs/<run_id>/...`（含 `events/events-*.jsonl` 与 `run_state` 物理快照）；
- 大体积产物目录：`internal/workspaces/<ws_id>/artifacts/<run_id>/...` 与 `.trash/` 原子删除目录。

### 4.2 分两子步切流策略：平面表先行 + 作用域包装补齐后切流

因为 [codec_table.go](../../internal/pkg/repository/file/codec_table.go) 目前仅提供单路径固定文件的 `FileMapTable` 与 `FileDirTable`，尚不具备动态 `workspaceID` 目录路由、`meta/workspace_index.json` 索引联动与诊断文件 `0600` 权限细控，切流必须分两步实施：

| 子步 | 目标域与存储组件 | 物理文件/行为约束 | 清退代码内容 |
| :--- | :--- | :--- | :--- |
| **`C1a`（平面表与内存表先行）** | `memory.go` 内存仓储（`MemTable`）及 `file.go` 单文件/单目录平面实体表（`FileMapTable` / `FileDirTable`：如 Soul、Skill、MCPRegistry、独立 WorkspaceTemplate 表等） | 100% 保留严格 `DisallowUnknownFields()` 解码、`atomic` 写盘与原文件权限 | 删除 `memory.go` 与 `file.go` 中对称重复的手写锁、Map 拷贝与 CRUD JSON 样板（优先按实体逐个切流，每切一个删干净旧实现） |
| **`C1b`（补充作用域包装后再切流标准子表）** | 先在 `repository` / `file` 层补充支持“按 `workspaceID` 路径解析 + 按需 `0600` 权限收紧 + 只读索引同步”的轻量 `CodecStore` 作用域封装，再切流 `workspace_scoped_repositories.go` 中的标准元数据子表（如 Goal、DoD、DecisionTicket、Resolution、Approval、MemoryItem、MemoryRecallTrace、Result、Artifact metadata 等） | **严格原样保留以下 4 类专有组件，不强塞进 `CodecStore`**：① `run_physical_json.go` 与代码生成 span 快路径；② `EventRecord` 顺序 JSONL (`events-*.jsonl`) 与全局 `StreamPosition`；③ `RunPreparationHistoryReader`（显式无 `Glob`、防符号链接逃逸物理目录扫描）；④ `meta/workspace_index.json` 及 `.trash/` 原子迁移事务 | 逐步消解 `workspace_scoped_repositories.go` 中重复的标准实体 JSON 读写与孤立 wire 转换模板 |

### 4.3 手写克隆与旧命令拆包样板清退规则

1. **清退残余手写 `Clone`**：当前仅 `internal/pkg/workorchruntimecontract/`（排除 `_generated.go`）就仍残留 **`29` 处 `func Clone*` 手写函数**。逐一核对已有生成器 `.Clone()` 的结构体，统一切换为生成方法调用并物理删除冗余手写 clone 函数及其多余单测（`run_physical_json` 原始字节切片及集合辅助如无必要保留则精简）。
2. **逐步推广 `typed_command.go`**：利用 [typed_command.go](../../internal/pkg/eventcontract/typed_command.go) 的 `TypedCommandDescriptor` / `RegisterOwnerHandler` / `BindOwnerCommand`，首先统一各能力块（`file`、`git`、`shell`、`ssh`、`web`、`mcp`、`llm`）和资源块的 `event.Data()` 断言、nil/error 结果包装与 lane key 绑定样板。注意：`verify-boundary-contract.sh` 明确校验各模块 `owner.go` 中的具名订阅形式（如 `Topic..., m.handle...`），推广前须同步检查并保持边界脚本守卫语义不丢。

## 5. Slice C2：`kernel/governance` 内部样板去重设计

### 5.1 为什么不合并为单一 `GovernanceTicket` 及“开单同步内联评估”

经代码核验，当前 `kernel/governance/biz/` 中的两条治理链路与外部协议强绑定：
- `Decision` 涵盖 `Clarification`、`ContractChange` 与运行期分支决策，涉及 Workspace pre-seal 澄清与 `blocks/run` `run.replacement` 事务联动；
- `Approval` 独立维护审批状态机并与 `blocks/eventstream` 通过 `TopicEventStreamCommandRecordApprovalResolution` 握手落盘 durable checkpoint；
- 自动治理评估（[worker_reconciliation.go](../../internal/modules/kernel/governance/biz/worker_reconciliation.go) 与 [ticket_policy.go](../../internal/modules/kernel/governance/biz/ticket_policy.go)）强制要求在入队 worker 内**独立读取 `blocks/run`、`kernel/workspace`、`blocks/catalog`（Goal/DoD/Memory）及跨 Run 共享 trace 预算历史**（读失败一律 `fail-closed`），并依次经两阶段 `evaluated -> resolving -> resolved` 持久化保护崩溃恢复。

因此，**v3.0 原设想的 `GovernanceTicket` 单模型、“通过 `cmd.GovernancePolicySnapshot` 在开单事务同步内联评估并一次落盘”、以及虚构的 `ImmutableApprovalContext`/`TargetScopeHash`/`grantSigner` 方案不可采纳**——前者信任调用方快照或引入跨 Kernel 同步锁等待死锁，后者在仓库中完全不存在且打破外部契约与 `state-transition-owners.manifest`。

### 5.2 安全的内部去重收敛方案（零外部语义变化）

`Slice C2` 维持 `Decision`、`Approval` 与 `AutoGovernanceTrace` 现有外部 EventHub 合同、持久化模型、两阶段崩溃恢复与 [governance/readme.md](../../internal/modules/kernel/governance/readme.md) 状态机边界 **100% 不变**，仅聚焦 `governance/biz/` 内部纯代码去重：

1. **统一指令路由器与公共验证 helper**：合并 `approval_command_router.go`、`decision_command_router.go` 与 `event_response.go` 中重复的上下文注入、workspace scope 校验、`event_readers.go` 响应 identity 核验及错误转换 helper。
2. **统一对账与重试调度骨架**：抽离 `approval_reconciliation.go`、`worker_reconciliation.go`、`runtime_governance_proposal_reconciliation.go` 中重复的退避定时器、关闭 drain ticket (`enterOwner`) 与游标分页骨架，各域只保留专有业务策略与私有状态转化函数（保持 `trace_internal_event.go`、`decision_lifecycle_internal_event.go`、`approval_lifecycle_internal_event.go` 对各自私有状态机的专属权，同步对齐 `verify-boundary-contract.sh` 与 `state-transition-owners.manifest`）。
3. **精简 `event_readers.go` 与局部重复文件**：消除 `approval_scope.go` / `decision_scope.go` 中对称重复的校验样本与测试脚手架冗余。

## 6. Slice C3：Orchestrator 内聚拆分、Profile 驱动优化、分级并行与文档对齐

### 6.1 `orchestrator/biz/owner.go`（`3,683` 行）按职责安全抽离（保留薄入口）

[verify-boundary-contract.sh](../../scripts/verify-boundary-contract.sh) 目前在 `L290`、`L536`、`L1222-L1223`、`L1970`、`L2444`、`L4653-L4920` 等 **15+ 处**直接锚定 `internal/modules/kernel/orchestrator/biz/owner.go` 做边界检查；且 `go-multi-module-dev` 第 8 节明确指出“是否拆分大文件取决于职责边界，不以行数作为合规标准”。因此本切片**严禁要求 `owner.go` 消失或强压具体行数上限**，采用“**保留 `owner.go` 薄入口 + 同步更新脚本锚点**”的渐进拆分方式：

| 文件（同属 `package orchestrator`） | 职责与承载内容 | 并发与所有权约束 |
| :--- | :--- | :--- |
| **`owner.go`**（保留入口） | `ModuleID`、`Dependencies`、`Biz` 结构根与生命周期（`Start`、`BeginShutdown`、`Quiesce`、`StopChecked`）、`EventHub` 订阅注册入口、Track B `RegisterOrchestratorReadView` 接线 | 保持轻量入口与框架边界对齐，只委托给各内聚组件 |
| `run_drive_gate.go` | 从 `owner.go` 抽离 `driveMu`、`drivingRuns`、epoch/token fencing、`runtimeMutationFence` 与 drive wakeup 合并逻辑 | 互斥锁仅保护纳秒级内存槽位切换，**严禁持锁调用 EventHub 或文件 I/O** |
| `lease_recovery_manager.go` | 从 `owner.go` 抽离 `persistedLeaseMounts`、`retryLeaseTimers`、`startupRecoveryMu` 与 `RuntimeDriveLease` 调度恢复逻辑 | 持久化 `RuntimeDriveLease` 为唯一重试权威；内存 timer 仅作进程内去重 |
| `quiescence_coordinator.go` | 抽离 `quiescingWorkspaces` / `retiredWorkspaces` / `workspaceDeletions` / `workspacePurger` 的协调封装，清晰隔离 Workspace 两段静默围栏与三 ACK 投递入口 | 不改变任何 `SM-1` / `Workspace` 删除状态转换归属 |

每次抽离同包文件时，必须**在同一个提交切片中同步更新 `scripts/verify-boundary-contract.sh` 对应的文件名 grep/sed 锚点**，确保边界检查一秒不松动。

### 6.2 `aggregate_invariant.go`（`2,208` 行）：先 Profile 后优化，`100%` 全量 `fail-closed`

代码核验显示，`aggregate_invariant.go` 全文**仅有 `4` 处 `.Clone` 调用**，且已具备前像感知的增量门禁（`*Transition` 函数与 `RuntimeOwnerInvariantSourceGate`）。因此**不得先入为主地把全文强行改写为两遍未知收益的框架**，而采用 **Profile 驱动、精准去重热点**：
1. **先建基准与火焰图**：为 83-CWI 大体量 `RuntimeAggregate` 编写独立基准测试，运行 `go test -bench=BenchmarkRuntimeAggregateValidate -cpuprofile -memprofile` 量化实际热点函数。
2. **定向消除线性扫描与重复 `map` 分配**：优先针对分析出来的热点（如 `sealedDispatchByID` 线性查找、`runtimeEvidenceCommitFactProjectionForID` 每次调用重复扫描、`originals` 等局部索引 `map` 在同一 `Validate()` 周期内的跨子校验重复构建），引入单次 `Validate()` 周期内只读复用索引上下文；若各子校验仍保持纯只读，则按领域拆分为同包清晰文件以提升可读性。
3. **不变红线**：绝不因优化而跳过任何未变子树的现行合规断言，`EvidenceApplicabilityDependencyPool` 下标越界、`Digest` 漂移与跨实体引用不一致继续 **100% `fail-closed`** 阻断。

### 6.3 分级解锁测试并行度与 `PureOrchestratorHarness`

[Makefile](../../Makefile#L9-L10) 将 `GOTEST_PACKAGE_PARALLELISM ?= 1` 设为主干串行，是因为包含真实 file repository、跨进程 SIGKILL 恢复与临时锁文件的测试包在双核 Runner 下并行会争用失败。优化策略为**分层加速，拒绝全局一刀切**：
1. **清除相对路径测试耦合**：审计全仓使用 `.workorch-data` 或固定临时文件名/工作目录的测试，逐步收口至 `t.TempDir()` 与显式注入路径。
2. **引入纯内存编排测试夹具（`PureOrchestratorHarness`）**：针对无需启动完整 `workorchd` HTTP/TUI 栈的 `SM-2`/`SM-3`/`SM-4` 逻辑单测，提供最小隔离夹具以降低测试构造开销。
3. **分级执行测试矩阵**：保持真实 file/SIGKILL 重型恢复包按序执行（或受控小并发），而纯内存/契约/工具包开放并发，兼顾全仓 `make test-race` 稳定度与执行耗时收敛。

## 7. 实施纪律、四切片验收矩阵与全仓文档对齐清单

### 7.1 四切片推进与准出验收门禁总表

| 切片顺序 | 核心交付范围 | 预期变更与体量目标 | 强制准出验收命令与门禁指标 |
| :--- | :--- | :--- | :--- |
| **Slice C0** | 定位并修复 `ci.yml #305` 真实失败；`generate-runtime-value-ops.go` 落地**跨包方法委托**（消除 `gen*Ext_*`）、按需 `clone/equal/hash` 修饰符及（按需）`governance` 生成 | **净减 `~35,000 ~ 45,000` 行**冗余生成代码 | 本地复现 `ci.yml` 全部 6 步 + GitHub Actions CI 全绿；`go generate ./internal/pkg/... && git diff --exit-code` 零差异；`make test-race` 关键合同包全绿 |
| **Slice C1** | **`C1a`**：`memory.go` 与 `file.go` 平面表切流 `CodecStore`、清退 `workorchruntimecontract` 残余手写 `Clone`、逐步普及 `typed_command.go`；**`C1b`**：补足 `CodecStore` 作用域封装后切流 `workspace_scoped_repositories.go` 标准子表（保 `run_physical_json`、JSONL、`RunPreparationHistoryReader`、现行物理目录布局） | 显著削减 `file.go`、`memory.go`、`workspace_scoped_repositories.go` 重复代码 | `make verify-boundary-contract`、仓储双后端一致性测试、两阶段删除对抗测试与 `C0–C5` `stablePrefixHash` 校验全绿 |
| **Slice C2** | `kernel/governance/biz` 内部路由、scope/response 校验及 3 套对账退避骨架去重（保留独立 `Decision`/`Approval`、外部 Topic 与两阶段 `evaluated -> resolving -> resolved` trace 恢复边界） | **净减内部样板代码**且外部行为零回归 | `go test -count=1 ./internal/modules/kernel/governance/... ./internal/modules/application/workorchd/...` 与 `make verify-boundary-contract` 全绿 |
| **Slice C3** | `orchestrator/biz/owner.go` 薄入口化（同步更新脚本/manifest 锚点）；`aggregate_invariant` 先 Profile 后去重热点（保 100% `fail-closed`）；分级测试加速与全仓文档刷新 | `owner.go` 并发/静默逻辑内聚拆解；热点函数 CPU/Alloc 实测显著下降 | `go test -bench -cpuprofile -memprofile` 前后对比报告；`make fmt-check && make vet && make verify-boundary-contract && make ci` 及 `ci.yml` 全绿 |

### 7.2 全仓文档真相源同步核对单（在 `Slice C3` 收尾执行，需与真实状态核验一致）

1. **根目录 [README.md](../../README.md)**：将 `"22 framework units: 1 Initiator, 5 Modules and 16 Blocks"` 更新为 `"16 framework units: 1 Initiator, 4 Modules and 11 Blocks"`；将 `"335 typed topics"` 更新为 `"248 typed topics"`（及最新实测基线）并补充 Track B `*ReadView` 双轨通信说明；目录表中移除 `kernel/system` 并补充 `blocks/catalog`、`internal/pkg/{workorchprojectioncontract,workorchdeps}`；刷新 `Last Verified` 日期。
2. **根目录 [TODO.md](../../TODO.md)**：核对并归档已落地的 `P0-2`（`EvidenceApplicabilityDependencyPool` 池化去重）与阶段一/二/后续切片已完成的 `P1` 结构瘦身项，保留真实未完结的 83-CWI 实盘端到端闭环观测与 `P2 / SD-001`、`CL-07`。
3. **[workorch_architecture_simplification_design.md](../workorch_architecture_simplification_design.md) 与 [docs/plans/README.md](README.md)**：修正 `v2.1` 中 1 处单元总数笔误（`15 -> 16`），并将定稿后的本规范（`v3.1`）移入 `docs/plans/workorch_simplification_next_stage_closure_design.md` 并登记至 `docs/plans/README.md` 索引。
4. **`docs/01-overview/` 与 `docs/30-module-architecture/`**：同步刷新 16 单元清单、Track A/B 双轨通信边界、`orchestrator` 内聚组件拆分与实际 `.workorch-data/{catalog,meta,system,workspaces,.trash}`（及 `workspaces/<ws_id>` 下物理子目录）存储布局描述，确保文档与代码 `100%` 一致后 `git grep` 核对旧数字归零。
