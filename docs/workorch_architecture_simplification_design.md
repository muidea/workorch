# WorkOrch 架构与逻辑简化详细设计说明书

- **文档版本**：v2.1（评审修订版）
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
- **核验基线**：`master` 分支 `1,470 Commits`（含 `e07bec3` 与 `4a03971`，`Last Verified: 2026-12-05`）
- **代码规模基线**：`internal/` 共 `854,539` 行 Go 代码（生产代码 `394,181` 行 / `2,159` 文件；测试代码 `460,358` 行 / `1,812` 文件），`web/workorch-console/src` 共 `63` 个前端文件
- **仓内归档路径**：`docs/workorch_architecture_simplification_design.md`
- **权威衔接关系**：严格服从 `docs/README.md` 定义的四级权威顺序（Runtime Core 实现 → `orchestrator/readme.md` 与 `workorchruntimecontract` → 各单元 `readme.md` → 设计基线），承接 `docs/plans/current-status-and-remaining-items-20261205.md` 与根目录 `TODO.md` 中的 `P0-2` 及 `P1-1 ~ P1-5` 全部重构诉求

## 1. 项目目标、现状基线全景与不可变设计红线

### 1.1 不可改变的产品定位与核心业务工作流

WorkOrch 是一个 **Local-first 的 Workspace 编排服务**，生产执行严格采用 **Runtime-only** 边界。任何架构与逻辑简化均不得改变以下核心产品目标与端到端使用闭环：

1. **双界面单二进制部署形态**：同一 `./application/workorch` 二进制默认启动 TUI-first 命令行终端（基于 BubbleTea），传入 `--server` 启动绑定本机 Loopback 的 HTTP/SSE 服务与内嵌 Web Console（`web/consoleassets`），严格拒绝非 Loopback 监听、代理身份注入与跨源浏览器请求。
2. **创作准入与显式执行两段式分离**：
   - Web Console 正常创作输入为 `Template`、`Goal`、`Resources` 及可选用户验收要求；
   - 系统持久化封存前候选 `DefinitionAdmissionCandidate`，自动派生 `DoD`，完成六类独立审查（完整性、可验证性、纯 `all_of` 无歧义性、作用域边界、能力可行性、治理安全策略）；若存在 `one-of` 或语义歧义则自动开启阻塞性澄清工单且严禁创建 Run；
   - 经用户精确确认后，由 `Workspace` Owner 唯一准入晋升，封存正式 `Goal`、`DoD`、解析后项目目录与 `StartupInputHash`；
   - **创作与确认动作本身绝不启动 Run**，必须由用户另行显式提交执行意图后方可进入运行态；TUI 专注于观察收敛、审阅决策与管理 LLM、MCP、Memory、Soul、Skill 等资源，不提供创作向导，也不接受已退休的直接定义写入。
3. **运行期验证输入审查、需求澄清与显式代际替换**：
   - 运行期间 `SM-2/SM-3` 通过 `input_semantics` 独立审查验证输入一致性并推进受保护 `InputRevision`（仅限定位/修订验证输入范围，不改写已封存 `Goal/DoD`）；
   - 当运行期发现隐式 `one_of` 或语义歧义时，走专用 `runtime-clarification` 澄清工单（新候选确认 + 显式 `Restart`），并由 `blocks/run` 在 `SM-1` 从属事务中执行显式可审计的 `run.replacement` 代际替换，严禁隐式克隆或原地覆写已封存启动输入。
4. **端到端自治收敛链路**：从封存的 `Goal/DoD` 出发，经 `SM-1`（Run 生命周期）与 `SM-2 / SM-3 / SM-4`（焦点收敛、密封派发、驱动恢复与终态投递）协同驱动能力块执行单次强类型操作，完成编码实现、独立验证、失败因果修复、逐项证据采信对账，最终按 `Result -> Workspace -> Run` 顺序确认产出正式 `Result` 与 `Artifact`。

### 1.2 历史演进脉络与 85.4 万行代码体量全量对账

回溯 `master` 分支 `1,470` 次提交记录（`2026-03` 至 `2026-12-05`），仓库经历了五个清晰的演进阶段：

1. **多模块总线起步期（2026-03，`ece41ac` → `b8e83f4`）**：首日即确立多模块骨架与 EventHub 通信惯性，将同属单机进程内的各业务实体均拆分为独立组件。
2. **资源扩展与动态动作流试错期（2026-04 ~ 2026-06，`5265aff`）**：横向铺开 `soul`、`skill`、`mcpregistry`、`template` 等资源目录；早期运行期曾采用 `graph follow-up` 与 `next-action` 模型，模型输出易造成状态漂移。
3. **Runtime v2 权威收口与契约硬化期（2026-07 ~ 2026-08，`9a20d66` → `eae073c` → `b5493b6` → `3e5b77e`）**：彻底废除 `StagePacket`、`NextAction` 与 `map[string]any` 权威重建，确立单状态机单 Owner 边界，强制一切跨 Owner 读写（含纯展示查询与级联删除）均须定义独立强类型 EventHub Command/Result。
4. **准入账本化与主链攻坚期（2026-09 ~ 2026-11，`4352b5a`、`91e4923`、`3cef280`）**：建成 Goal-only 创作、六类审查账本与 `CL-00 ~ CL-12` 核心迭代能力，同时衍生出 `kernel/system`、`kernel/governance` 与 12 个细分 `workorch*contract` 包。
5. **实盘吞吐收口与基线归档期（2026-12-01 ~ 2026-12-05，`2dd7d06` → `e07bec3` → `4a03971`）**：合入原 `RT-001`（`CL-00~12`）与 `RT-002`（`magicCommon v1.5.18` 订阅可靠性），基于 83-CWI Go 实盘 `run-014` 暴露的写入与副本瓶颈落地 `run_physical_json.go` 片段复用序列化、`CompletedDispatches` 副本消解、单遍 $O(M)$ `ApplicabilityObservationPrefixHash` 前缀围栏与 `SM-4` Tick-1 前置对账封存，已完成本地全量 `make ci` 与关联 `-race` 验证并归档重构基线（后续实盘部署跑通 83-CWI 闭环即本方案 Stage 0 准出前提）。

当前功能主链已完备，系统的核心矛盾已全面转向 **854,539 行代码的结构性样板膨胀、长程观测状态体积增长与测试套件耗时**：

| 统计分区 | 包含模块 / 包路径 | 生产代码行数 | 测试代码行数 | 合计行数（占比） | 核心结构性痛点诊断 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 核心热区 1：编排内核 | `internal/modules/kernel/orchestrator` | `60,917` | `139,586` | `200,503`（`23.5%`） | `owner.go`（3,811 行）混杂单飞栅栏、租约调度、静默停机与消息入口；`aggregate_invariant.go`（2,208 行）全树反复深拷贝与多次遍历昂贵；`semantic_planning.go`（1,893 行）单文件过重 |
| 核心热区 2：运行时契约 | `internal/pkg/workorchruntimecontract` | `83,867` | `71,893` | `155,760`（`18.2%`） | 手写深拷贝/判等/哈希/规范化文件约 `7,150` 行（占比 `8.5%`）与各模块同构映射需长期对齐维护；91.5% 为必须完整保留的领域契约规则；长程 `EvidenceApplicabilityObservations` 依赖切片重复内联 |
| 核心热区 3：应用门面 | `internal/modules/application/workorchd` | `63,430` | `64,235` | `127,665`（`14.9%`） | 展示投影与 HTTP/TUI/UseCase/ports 之间存在多层 DTO 转换胶水（`readmodelprojection` 与 `ports` 合计约 `2.7` 万行），且展示查询目前全部经 EventHub 串行/多跳转发 |
| 核心热区 4：工作空间域 | `internal/modules/kernel/workspace` | `32,338` | `34,086` | `66,424`（`7.8%`） | 准入候选账本、澄清绑定及横跨 6+ 个状态模块的 Workspace 两阶段删除墓碑（Tombstone）协调协议 |
| 七大能力执行块 | `blocks/{llm,shell,file,mcp,git,web,ssh}` | — | — | `118,063`（`13.8%`） | 领域执行逻辑扎实，但与 EventHub 信封拆包样板存在一定耦合 |
| 物理与内存仓储层 | `internal/pkg/repository` + `workorchrepo` | — | — | `41,349`（`4.8%`） | `file.go`（5,905 行）、`memory.go`（5,170 行）、`workspace_scoped_repositories.go`（4,709 行）三套对称手写持久化与内存仓储高度重复；`.workorch-data/system/` 仍混合存放 9 类全局持久化数据 |
| 其余 11 个碎片契约包 | `internal/pkg/workorch*contract`（除 runtime 外） | `6,857` | `2,492` | `9,349`（`1.1%`） | 包粒度过碎（12 个契约包分散在 `internal/pkg` 42 个子包中，其中 9 个包不足 400 行），增加跨包引用与类型重映射成本 |
| 其余状态/系统单元与公共层 | `run`/`result`/`governance`/`decision`/`approval`/`soul`/`skill`/`mcpregistry`/`memory`/`eventstream`/`system` + `services` + `integration` | — | — | `135,426`（`15.9%`） | 静态目录四块分立、治理工单三块分立与大量展示只读 Topic 推高生产 EventHub 至 `335` 个；重型包 `-race` 逼近超时迫使 `Makefile` 设置 `GOTEST_PACKAGE_PARALLELISM=1` |

### 1.3 四条绝对不可违背的现行红线

1. **红线一：长任务绝不设累计轮数封顶**
   - 长程任务（如 83-CWI 工程交付）的有效增量实施**严禁设置任何内建累计轮数或全局步数停止条件**（禁止 `MaxRoundsPerCWI`、`MaxTotalTransitions` 等硬封顶）。
   - Ordinal、CAS 版本号与真实版本边保留为审计证据；单次目标大小、**重复状态无进展判定（Stagnation / No-Progress Detection）**、语义纠正、输入修订、恢复/修复配额与**真实物理资源预算**分别独立约束；绝不能借用累计工作轮数代替无进展判定，也绝不能将单次操作 receipt、文件变更或模型自报 `partial/addressed` 单独当作验收 credit。
2. **红线二：单一现行契约（零历史兼容包袱）**
   - 不开发旧版 Run 热升级、不回填历史归档 payload、不维护多版本共存解码器或跨版本迁移脚本；非当前版本材料在 aggregate / initialize / material 入口直接明确拒绝。
3. **红线三：Runtime Core 业务中立**
   - 运行时核心状态机（`SM-1 ~ SM-4`）严禁硬编码注入特定编程语言（如 Go/Python/TypeScript）或特定业务模板专属步骤；所有领域特性均通过声明式 `Template/Profile`、能力环境契约与验证规则承载。
4. **红线四：单状态机单 Owner 与全链路数据保真**
   - 严格保持“一个状态机一个 Owner，EventHub 信封永远不是 Reducer 直接调用，必须先经 Owner 入口校验并翻译为 Owner 私有内部事件方可触发状态跃迁”。
   - `Projection` 与 `Eventstream` 永远只是非权威审计与展示派生面，绝不反向重建运行权威；严禁重新引入 `StagePacket`、`NextAction`、`DispatchNextStep`、`ExecutionContextPatch`、自动后继重规划或 `map[string]any` 权威状态传递。

### 1.4 六项不可删减的实盘核心正确性机制

| 编号 | 机制名称 | 核心业务与工程不变量定义 |
| :--- | :--- | :--- |
| **M-1** | **`C0–C5` 缓存稳定前缀** | LLM 请求严格按 `C0`（长周期 system/schema/runtime 契约）、`C1`（封存 Goal/DoD 定义）、`C2`（声明式 capability/governance 契约）与 `C3–C5`（易变运行时上下文）分层；任何非预期的 `stablePrefixHash` 漂移均视为严重缺陷。 |
| **M-2** | **`providerSubmitted` / `unknown` 崩溃防重入结算** | 当 `LLM`、`Shell`、`MCP`、`Git`、`Web`、`SSH` 请求已提交至外部或底层执行但进程在回执落盘前崩溃时，恢复态必须锁定为 `providerSubmitted` 或 `unknown`，严禁盲目自动重放造成重复计费或重复外部副作用，须经结构化对账结算后方可推进或重开。 |
| **M-3** | **`OwnerRevisionSet` 跨 CWI 失效重开** | 当代码变更、外部环境事实或上游治理决议刷新了共享依赖版本基线时，所有关联旧修订边的已验收或进行中 CWI 必须依据真实 `OwnerRevisionSet` 统一失效重开，杜绝携带过期证据假性收敛。 |
| **M-4** | **`input_semantics` 审查、`runtime-clarification` 与 `run.replacement`** | `SM-2/SM-3` 的 `input_semantics` 负责验证输入一致性审查与受保护 `InputRevision`；运行期需求歧义通过 `runtime-clarification` + 新候选确认 + 显式 `Restart` 处理，并由 `blocks/run` 的 `SM-1` 从属事务 `run.replacement` 签发可审计代际谱系。 |
| **M-5** | **终态三 ACK 交付与两段静默围栏** | 严格区分两套协议：① **终态交付三 ACK**：按 `Result -> Workspace -> Run` 顺序确认，确保落盘与释放间零孤儿任务；② **删除/静默围栏**：先由 `blocks/run` 持久化 `draining`（只放行窄 SM-4 排空通道），再由 `Orchestrator` 持久化 `quiescing -> quiesced -> evidence-fenced -> purged` 并签发绑定精确 Run 清单的 token，最后 `Run` 封存 `retired`。 |
| **M-6** | **能力事实与证据采信严格分离** | 能力块仅返回客观执行事实（含文件校验后置摘要、退出码、结构化观测）；Shell 冻结输入检查（`SM-3`）与密封 CWI 对账批次（`SM-2`）仅为只读参与者查询，仅 `SM-2` 私有内部事件可封存 `CoverageEvidenceBinding`。 |

## 2. 总体简化架构与五大核心拍板方案

### 2.1 重构前五大待拍板问题正式裁决（对齐现状基线 §6）

1. **拍板一（EventHub 边界红线与前置修宪门禁）——确立“核心状态/事实走泛型 EventHub，仅限 `workorchd` 展示/投影层开放只读 `ReadView`”双轨制**：
   - **前置修宪约束**：当前 [AGENTS.md](../AGENTS.md#L25-L31) 与 `go-multi-module-dev` 4.3 节明文禁止 Owner 导出直连读写端口或 `reader callback`。引入 `ReadView` **必须在 Stage 2 动工前由用户正式批准修订上述两份规则基线**；若不修订，则展示查询继续维持泛型 EventHub 路径（本方案其余三项瘦身仍可独立实施）。
   - **范围严格锁定**：凡涉及状态机推进、跨 Owner 状态写入、能力密封派发、**STEP04/激活准入前事实观察（`ObservePreparation*` / `PrepareActivationCatalog` 等）**及生命周期通知的交互，**100% 继续走强类型 EventHub 与 Owner Lane**；**`ReadView` 仅授权 `application/workorchd` 渲染 TUI/Web 展示/投影视图使用**，严禁跨 Kernel/Block 互调 `ReadView`（例如 `governance` 不得通过 `ReadView` 反向直读 `catalog`），仅从展示查询层剥离约 `70 ~ 85` 个纯显示透传 Topic。
2. **拍板二（推进节奏）——严格执行“`Stage 0 (P0)` 实盘闭环先行，`Stage 1 ~ 3 (P1)` 渐进减重”**：
   - 在 83-CWI Go 实盘完成端到端正式 `Result` 交付前，冻结模块合并与目录迁移，先部署 `e07bec3` 收集真实长程运行期体积与耗时曲线，再落地零拓扑侵入的 `P0-2`（append-only `DependencySnapshotPool` 内容寻址压缩）；`P0` 验收归档后再按三个独立可回滚阶段推进 `P1`。
3. **拍板三（瘦身火力聚焦）——集中攻坚占 61% 体量的四大热区与 4.1 万行仓储层**：
   - 通过 AST 代码生成接管 `workorchruntimecontract` 约 `7,150` 行手写克隆/判等/哈希/规范化代码的长期维护；通过 `owner.go` 四组件正交拆解与**全量 fail-closed 语义下的算法降阶（消除冗余深拷贝与二次遍历、单遍 $O(M)$ checkpoint）**优化 `orchestrator` 吞吐（绝不跳过跨子树校验）；通过 `workorchd` 共享投影 DTO 砍掉多层转换胶水；通过泛型 `CodecStore` 消解 `file.go`、`memory.go`、`workspace_scoped_repositories.go` 的对称重复样板。
4. **拍板四（核心机制等价替换）——“保留核心状态机拓扑、归并外围碎片单元”**：
   - **完整保留 `kernel/workspace`、`blocks/run`（`SM-1`）、`kernel/orchestrator`（`SM-2/3/4`）与 `blocks/result` 四个核心状态单元的独立边界**，使 `M-1 ~ M-6` 六大机制无需重写状态语义即可原义承接；仅对 `kernel/system` 启动胶水、三块治理工单单元与四块静态目录单元实施高内聚归并。
5. **拍板五（物理存储与删除收敛）——保留 `run_physical_json` 快路径，分类迁出 `.workorch-data/system/` 后单点回收 Workspace 目录**：
   - 原样保留 `run_physical_json.go` 针对大体积 `Run` 的字节片段复用编码器；逐一将 `.workorch-data/system/` 下现存 **9 类真实全局持久化数据**迁入各自作用域与 `.workorch-data/{catalog,meta}/`（**严禁将其误判为 `kernel/system` 空残留并直接删除**）；在完成 **`blocks/run (draining -> retired)` + `kernel/orchestrator (quiescing -> quiesced -> evidence-fenced -> purged)`** 围栏后，由存储层单次原子 `os.Rename` 将目标 Workspace 移入 `.trash/` 并同步更新 `workspace_index.json`，裁撤跨 6+ Block 的 Tombstone 握手。

### 2.2 收口前后全局架构指标对比

| 评估维度 | 现行基线（`4a03971`） | 收口后目标基线 | 核心简化收益与核实口径 |
| :--- | :--- | :--- | :--- |
| 框架单元总数 | `22` 单元（`1` Initiator + `5` Modules + `16` Blocks） | `16` 单元（`1` Initiator + `4` Modules + `11` Blocks，含 `4` 个资源 Owner Blocks 与 `7` 个能力 Blocks） | 撤销 `kernel/system`，静态目录 4 合 1 为 `catalog`，治理域 3 合 1 为 `governance` |
| 生产 EventHub Topics | `335` 个 | `~210 ~ 245` 个（硬门禁 `<= 250` 个） | 迁移 `~70 ~ 85` 个纯显示查询、裁撤 `~15` 个 Tombstone 握手并适度归并治理/目录内部命令；完整保留能力块运行期事实查询与 `workorchd` `/cli/*` 命令 |
| 契约包与可核验代码净减 | `12` 个契约包 + 多层 DTO / 仓储重复 | `4` 个领域契约包 + AST 值生成 + `CodecStore` + 共享展示 DTO | 代码生成接管 `~7,150` 行克隆/判等/哈希/规范化免手写维护；仓储泛型化净减 `~10,000+` 行；`workorchd` 展示胶水净减 `~10,000 ~ 15,000` 行（全仓预计真实净减 **`20,000 ~ 28,000` 行**，不虚标不变量逻辑删减） |
| `orchestrator` 核心收敛 | `owner.go` `3,811` 行 / `aggregate_invariant.go` `2,208` 行 | 四组件单文件 `<= 500` 行 + 单遍 $O(M)$ 算法降阶全量校验 | 职责正交解耦、消除多锁交织与校验内部冗余 `Clone()`，保持 **100% fail-closed 跨子树不变量语义** |
| 仓储层巨型模板文件 | `file.go` `5,905` 行 + `memory.go` `5,170` 行 + `scoped` `4,709` 行 | 泛型 `CodecStore`（`< 800` 行）+ 声明式实体表 + `run_physical_json` | 净减 `10,000+` 行双后端重复手写序列化代码，杜绝内存/文件测试语义偏差，并妥善迁移 `.workorch-data/system/` 9 类状态 |
| 全量 `-race` 回归耗时 | 串行 `GOTEST_PACKAGE_PARALLELISM=1`（重型包 530s~630s） | 慢用例剖解去重 + 算法降阶 + 受控并行（`2~4`） | 基于 `go test -json` Top-20 慢测试重构与冗余拷贝消除，实测目标缩短 **`30% ~ 50%`** |

### 2.3 目标系统全景拓扑与双轨交互图

```mermaid
flowchart TB
    subgraph Entry["进程外壳与应用门面层"]
        CLI["services/workorch (TUI / CLI / Agent-Session 适配)"]
        APP["application/workorchd (启动默认初始化、HTTP/SSE、共享投影 DTO)"]
    end

    subgraph AuthorityCore["核心状态机与终态权威层 (严守单状态机单 Owner)"]
        WS["kernel/workspace (创作准入、六类审查、runtime-clarification 准入与激活)"]
        RUN["blocks/run (SM-1 生命周期、run.replacement、draining->retired 围栏、run_physical_json)"]
        ORCH["kernel/orchestrator (SM-2/SM-3/SM-4、input_semantics、quiescing->purged 围栏)"]
        RES["blocks/result (封存终态 Result / Artifact 物化与顺序确认)"]
    end

    subgraph ConsolidatedOwners["高内聚归并支撑域"]
        GOV["kernel/governance (整合 governance + decision + approval，内联自动评估)"]
        CAT["blocks/catalog (整合 soul + skill + mcpregistry + memory，统一目录与 RecallTrace)"]
        ES["blocks/eventstream (非权威审计日志 events.jsonl 追加写)"]
    end

    subgraph Capabilities["七大独立能力执行块 (仅返回客观事实，不判采信)"]
        CAP["blocks/{file, git, llm, mcp, shell, ssh, web}"]
    end

    CLI --> APP
    APP -->|"轨道 A: 泛型强类型变更 & STEP04 观察 Command (EventHub)"| WS
    APP -->|"轨道 A: 显式治理裁决 / 资源变更 Command"| GOV
    APP -->|"轨道 A: 目录资产变更 / 激活准备 Command"| CAT
    APP -.->|"轨道 B (需前置修宪): workorchd 仅限展示投影 ReadView"| WS
    APP -.->|"轨道 B: 展示投影 ReadView"| RUN
    APP -.->|"轨道 B: 展示投影 ReadView"| RES
    APP -.->|"轨道 B: 展示投影 ReadView"| GOV
    APP -.->|"轨道 B: 展示投影 ReadView"| CAT
    APP -.->|"轨道 B: 展示投影 ReadView"| ES

    WS -->|"执行激活 / 代际替换意图 (EventHub)"| RUN
    WS <-->|"定义澄清工单联动 (EventHub)"| GOV
    RUN <-->|"SM-1 通知 / draining-retired 围栏 / 世代 CAS 存储 (EventHub)"| ORCH
    ORCH <-->|"密封派发 / providerSubmitted 对账结算 (EventHub)"| CAP
    ORCH <-->|"运行期治理挂起与裁决通知 (EventHub)"| GOV
    GOV -->|"规则/策略只读查询必须经 EventHub (禁止跨 Kernel ReadView)"| CAT
    ORCH -->|"Result -> Workspace -> Run 顺序终态投递"| RES
    RES -.->|"提交后审计通知"| ES
    WS -.->|"提交后审计通知"| ES
    RUN -.->|"提交后审计通知"| ES
    GOV -.->|"提交后审计通知"| ES
```

### 2.4 原 22 个框架单元逐一处置与契约承接全量对账表

| 序号 | 原单元路径 | 原类型 | 处置动作 | 目标承接单元路径 | 状态机与核心不变量承接说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 1 | `initiators/workorchruntime` | Initiator | **升级保留** | `internal/initiators/workorchruntime` | 提供泛型 `CodecStore` 文件/内存双后端、`run_physical_json` 快路径及进程 `.lock` 排他锁 |
| 2 | `application/workorchd` | Module | **瘦身保留** | `internal/modules/application/workorchd` | 收编启动默认初始化序列；通过 `ReadView` 直读投影，共享 TUI/Web 视图 DTO |
| 3 | `kernel/system` | Module | **撤销裁撤** | 并入 `workorchd` 启动引导函数 | 按序触发 `catalog` 与 `workspace` 默认资源初始化（现 `.workorch-data/system/` 下 9 类真实持久化文件按 §7.1 逐一分类迁移） |
| 4 | `kernel/workspace` | Module | **瘦身保留** | `internal/modules/kernel/workspace` | 独占创作候选、六类审查、`StartupInputHash`、`runtime-clarification` 新候选准入与触发静默后的单目录回收 |
| 5 | `kernel/orchestrator` | Module | **解耦保留** | `internal/modules/kernel/orchestrator` | 独占 `SM-2`/`SM-3`/`SM-4`、`input_semantics` 与 `quiescing->purged` 围栏；`owner.go` 拆为四组件，落地 `DependencySnapshotPool` 与算法降阶全量不变量 |
| 6 | `kernel/governance` | Module | **合并保留** | `internal/modules/kernel/governance` | 吸收 `decision` 与 `approval`，在工单事务内同步执行 `AutoGovernanceTrace` 自动评估 |
| 7 | `blocks/decision` | Block | **合入 governance** | `internal/modules/kernel/governance` | 原 `DecisionTicket`、澄清绑定、能力获取与合同变更提案作为强类型变体完整保留 |
| 8 | `blocks/approval` | Block | **合入 governance** | `internal/modules/kernel/governance` | 原不可变授权上下文、`pending -> approved/rejected` 与离线 `targetHash` 契约完整保留 |
| 9 | `blocks/run` | Block | **独立保留** | `internal/modules/blocks/run` | 独占 `SM-1` 生命周期、`run.replacement` 从属事务、`draining -> retired` 删除围栏与不透明 `RuntimeStateRecord` CAS 存储 |
| 10 | `blocks/result` | Block | **独立保留** | `internal/modules/blocks/result` | 独占封存 `Result` 与 `Artifact` 物化，承接 `Result -> Workspace -> Run` 首位终态确认 |
| 11 | `blocks/soul` | Block | **合入 catalog** | `internal/modules/blocks/catalog` | 子域 `catalog/soul`：保留 `SoulMD`、版本号与五组上下文选择 allowlist 校验 |
| 12 | `blocks/skill` | Block | **合入 catalog** | `internal/modules/blocks/catalog` | 子域 `catalog/skill`：保留 Registry Skill 签发及与外部 SkillHub 目录严格隔离语义 |
| 13 | `blocks/mcpregistry` | Block | **合入 catalog** | `internal/modules/blocks/catalog` | 子域 `catalog/mcpregistry`：保留静态 Server/Capability 目录快照 CAS，不打开传输连接 |
| 14 | `blocks/memory` | Block | **合入 catalog** | `internal/modules/blocks/catalog` | 子域 `catalog/memory`：保留 Workspace 作用域 `MemoryItem` 与 create-once `MemoryRecallTrace` |
| 15 | `blocks/eventstream` | Block | **独立保留** | `internal/modules/blocks/eventstream` | 独占非权威 `EventRecord` 顺序追加流与高水位通知，移除 Tombstone 两阶段删除接口 |
| 16 | `blocks/file` | Block | **模板瘦身保留** | `internal/modules/blocks/file` | 采用泛型 `BindOwnerCommand` 精简信封胶水，保留文件 preimage/postimage 客观读写事实边界 |
| 17 | `blocks/git` | Block | **模板瘦身保留** | `internal/modules/blocks/git` | 精简信封胶水，保留 Git 仓库状态观测、受控变更与 `providerSubmitted` 恢复对账 |
| 18 | `blocks/llm` | Block | **模板瘦身保留** | `internal/modules/blocks/llm` | 精简信封胶水，保留 `C0–C5` 缓存前缀渲染校验、推理审计与热重载配置契约 |
| 19 | `blocks/mcp` | Block | **模板瘦身保留** | `internal/modules/blocks/mcp` | 精简信封胶水，保留传输生命周期、密钥引用解析与工具调用防重入结算 |
| 20 | `blocks/shell` | Block | **模板瘦身保留** | `internal/modules/blocks/shell` | 精简信封胶水，保留冻结输入结构预检（`SM-3` 只读参与）、包闭包环境隔离与命令执行 |
| 21 | `blocks/ssh` | Block | **模板瘦身保留** | `internal/modules/blocks/ssh` | 精简信封胶水，保留远端主机受控执行与审批令牌核验 |
| 22 | `blocks/web` | Block | **模板瘦身保留** | `internal/modules/blocks/web` | 精简信封胶水，保留密封派发携带的 `approved grant / target hash` 离线强校验 |

### 2.5 目标仓库目录结构全景规范

```text
workorch/
├── application/workorch/                          # 单二进制入口（默认 TUI，--server 启动 Loopback Web）
├── scripts/
│   ├── generate-run-physical-json.go              # 既有：Run 物理 JSON 字节片段复用编码生成器
│   ├── generate-runtime-value-ops.go              # 新增：Runtime/Contract 零反射 Clone/Equal/Hash 生成器
│   └── verify-workorch-managed-full.sh            # 全链路受管闭环验收脚本
├── docs/                                          # 纳入 Git 追踪的四级规范与设计基线（排除 validation-reports/）
└── internal/
    ├── initiators/workorchruntime/                # 进程 .lock 排他锁 + CodecStore 双后端与 Run 快路径装配
    ├── services/workorch/                         # 进程生命周期、CLI/TUI 与本地/远程后端适配（非框架单元）
    ├── modules/
    │   ├── contract_inventory_test.go             # 16 单元契约完整性、ReadView 禁写与 Topic 规模 AST 守卫
    │   ├── application/workorchd/                 # 启动默认初始化、HTTP/SSE、UseCase 与共享 Projection
    │   ├── kernel/
    │   │   ├── workspace/                         # 定义创作、六类审查、input_semantics 与激活准入
    │   │   ├── orchestrator/
    │   │   │   └── biz/
    │   │   │       ├── owner_event_ingress.go     # EventHub 信封鉴权与内部事件纯翻译入口
    │   │   │       ├── run_drive_gate.go          # 每 Run 独立串行槽与单飞 epoch 栅栏
    │   │   │       ├── lease_recovery_manager.go  # 持久化 DriveLease 挂载、定时器与终态重启续投
    │   │   │       ├── quiescence_coordinator.go  # draining-retired / quiescing-purged 围栏与 Result->Workspace->Run 顺序投递
    │   │   │       └── runtime/                   # SM-2/SM-3 纯内部状态转换、C0-C5 渲染与单遍 O(M) 全量不变量校验
    │   │   └── governance/                        # 统一工单聚合 (Clarification/Decision/Approval) + 内联自动评估
    │   └── blocks/
    │       ├── run/                               # SM-1 生命周期、run.replacement 从属事务、draining/retired 围栏与不透明 CAS 持久化
    │       ├── result/                            # 封存终态 Result / Artifact 聚合与幂等物化
    │       ├── catalog/                           # 统一管理 Soul / Skill / MCPRegistry / Memory 四子域
    │       ├── eventstream/                       # 不可变审计记录追加流与 SSE 水位通知
    │       └── {file,git,llm,mcp,shell,ssh,web}/  # 七大独立能力执行块
    └── pkg/
        ├── workorchruntimecontract/               # 整合后契约包 1：Runtime 核心状态、派发、证据与结果契约（含生成代码）
        ├── workorchdefinitioncontract/            # 整合后契约包 2：Workspace 定义、配置、模板与准入契约
        ├── workorchgovernancecontract/            # 整合后契约包 3：治理工单、授权令牌与 Catalog 选择契约
        ├── workorchprojectioncontract/            # 整合后契约包 4：审计流记录、ReadView 快照与 TUI/Web 共享 DTO
        ├── eventcontract/                         # 契约元数据与泛型 BindOwnerCommand / SendTypedCommand
        ├── repository/                            # CodecStore[ID,Domain,Wire] 双后端、filecommit 与 run_physical_json
        └── workorchrepo/                          # 精简后的 Workspace 作用域物理目录管理与单点原子回收
```

## 3. 契约体系重构与 `P0-2` 长程状态去重详细设计

### 3.1 12 个契约包整合为 4 个领域契约包的映射规范

将 `internal/pkg` 下原有的 12 个 `workorch*contract` 包收敛为严格单向无环依赖的 4 个契约包，消除同构结构体的跨包复制：

| 目标契约包 | 合并吸纳的原 12 个契约包 | 承载的核心纯值契约模型 | 允许依赖的下层契约包 |
| :--- | :--- | :--- | :--- |
| `workorchdefinitioncontract` | `workorchdefinitioncontract`、`workorchconfigurationcontract`、`workorchmanagementcontract` | `TemplateProfile`、`DefinitionAdmissionCandidate`、六类审查报告、`SealedWorkspaceSpec`、`InputSemanticsRevision`、Provider/环境管理配置 | 仅标准库与基础哈希类型（零业务包依赖） |
| `workorchgovernancecontract` | `workorchmemorycontract`、`workorchskillcontract`（及分散的 Soul/Approval/Decision 纯值） | `GovernanceTicket`（三变体载荷）、`ApprovalGrant`、`AutoGovernanceTrace`、`SoulAllowlist`、`SkillDescriptor`、`MCPCatalogSnapshot`、`MemoryItem`、`MemoryRecallTrace` | `workorchdefinitioncontract` |
| `workorchruntimecontract` | `workorchruntimecontract`、`workorchexecutioncontract`、`workorchresultcontract` | `RuntimeBootstrap`、`RuntimeStateRecord`、`CoverageWorkItem`、`DependencySnapshotPool`、`EvidenceRecord`、`RuntimeDispatchRecord`、`SealedResultMaterial` | `workorchdefinitioncontract`、`workorchgovernancecontract` |
| `workorchprojectioncontract` | `workorchprojectioncontract`、`workorchquerycontract`、`workorcheventrecordcontract`（注：`workorchdeletioncontract` 直接废除） | `EventRecord`、`WorkspaceViewDTO`、`RunProgressViewDTO`、`GovernanceQueueViewDTO`、`CatalogSummaryDTO`、`ReadView` 分页游标 | 上述三个契约包（处于依赖最上层，严禁被内核反向依赖） |

### 3.2 AST 零反射代码生成器 `scripts/generate-runtime-value-ops.go` 设计

针对 `workorchruntimecontract`（`83,867` 行生产代码）中手写深拷贝、判等、哈希与规范化文件（合计约 **`7,150` 行**，占 `8.5%`；其余 `91.5%` 为不可替代的领域契约规则）人工同步成本高、易漏改字段的问题，建立统一代码生成流水线：

1. **标注约定**：在契约包结构体注释中添加 `//workorch:gen value_ops` 指令。
2. **生成方法集**（输出至同包 `*_value_ops_generated.go`）：
   - `func (v T) Clone() T`：针对嵌套结构体、指针、切片与 `map` 生成纯静态类型深拷贝代码（对切片按精确 `len` 一次性预分配内存，零反射、零额外逃逸），替代手写的 `runtime_state_raw_clone.go`（2,760 行）与 `runtime_raw_equal.go`（590 行）等高维护成本文件；
   - `func (v T) Equal(other T) bool`：生成确定性字段级深度判等（精确区分 `nil` 切片与空切片语义，或按契约注解归一化）；
   - `func (v T) WriteCanonicalHash(h hash.Hash)`：对 `map` 键自动按字节字典序排序后写入长度前缀与键值内容，确保跨机器、跨运行实例的哈希摘要 100% 稳定可复现。
3. **CI 一致性门禁**：在 `make verify-boundary-contract` 中执行 `go generate ./... && git diff --exit-code`，杜绝手改生成文件或新增字段漏加拷贝导致的浅拷贝串改 Bug（主要价值在于消除手工维护漂移，而非凭空消减 5.5 万行领域合同）。

### 3.3 `P0-2` 长程 83-CWI 状态膨胀治理：Append-Only `DependencySnapshotPool` 设计

在 `e07bec3` 已落地 `ApplicabilityObservationCount` + `ApplicabilityObservationPrefixHash` 前缀围栏的基础上，解决 83-CWI 长程运行期 `Facts.EvidenceApplicabilityObservations` 因重复保存 `CurrentDependencies` 全集导致的内存与磁盘膨胀。

**关键约束**：现网 `run_physical_json.go` 与 `runtime_state_json_stream.go`（`writeSliceFieldSpan`）依赖 **append-only 有序切片语义**，仅尾部追加新元素时直接按偏移复用历史所有已写入元素的原始 JSON 字节段。若把依赖驻留池存成 `map`，每次新增 key 都会因 JSON key 重排或前缀失效导致整块池重写。因此，驻留池**必须采用 append-only 有序切片持久化**：

```go
package workorchruntimecontract

// RuntimeOwnerRevisionSetPoolEntry SM-2 驻留池中的一条不可变依赖集合快照（append-only 切片元素）
//workorch:gen value_ops
type RuntimeOwnerRevisionSetPoolEntry struct {
    Digest          string                   `json:"digest"`           // 对规范化 RuntimeOwnerRevisionSet 计算的 SHA-256 摘要
    RevisionSet     RuntimeOwnerRevisionSet  `json:"revision_set"`     // 完整保留 DefinitionRevision、SetHash 与 8 字段 Entries
    // 注：RuntimeOwnerRevisionDependency 完整保留以下 8 个现行字段：
    // OwnerKind, OwnerInstanceID, ResourceKind, ResourceID, SnapshotID, Revision, Fence, DependencyHash
}

// DependencySnapshotPool append-only 内容寻址驻留池（支持 runtime_state_json_stream writeSliceFieldSpan 增量拷贝）
//workorch:gen value_ops
type DependencySnapshotPool struct {
    Entries []RuntimeOwnerRevisionSetPoolEntry `json:"entries,omitempty"` // 只允许尾部追加，严禁重排或改写历史下标
    // 非持久化运行期查重索引（按需惰性构建，不进入 JSON / Hash / Clone 权威输入）
    digestIndex map[string]int
}

// RuntimeEvidenceApplicabilityObservation 精简后的证据适用性观测事实（完整保留原有 Request/Missing 语义）
//workorch:gen value_ops
type RuntimeEvidenceApplicabilityObservation struct {
    Request                 RuntimeEvidenceApplicabilityRequest `json:"request"`
    RecordedAtStateRevision uint64                              `json:"recorded_at_state_revision"`
    Missing                 bool                                `json:"missing,omitempty"`
    // 当 Missing == false 时，以下两字段成对绑定 DependencySnapshotPool 中的精确不可变条目（Missing == true 时均为零/空）
    DependenciesPoolIndex   *int                                `json:"dependencies_pool_index,omitempty"`
    DependenciesDigest      string                              `json:"dependencies_digest,omitempty"`
}

// InternRevisionSet 向 append-only 驻留池幂等追加依赖集合并返回 (poolIndex, digest)
func (p *DependencySnapshotPool) InternRevisionSet(revSet *RuntimeOwnerRevisionSet) (int, string, error) {
    if revSet == nil {
        return -1, "", nil
    }
    digest := computeCanonicalRevisionSetSHA256(*revSet) // 按 8 字段完整计算规范化 SHA-256，校验 SetHash 一致性
    p.ensureIndex()
    if idx, exists := p.digestIndex[digest]; exists {
        return idx, digest, nil
    }
    idx := len(p.Entries)
    p.Entries = append(p.Entries, RuntimeOwnerRevisionSetPoolEntry{
        Digest:      digest,
        RevisionSet: revSet.Clone(),
    })
    p.digestIndex[digest] = idx
    return idx, digest, nil
}
```

**工程收益、单一现行合同门禁与正确性证明**：
- **同时保住 90% 体积压缩与 `run_physical_json` 零拷贝快路径**：`DependencySnapshotPool.Entries` 与 `EvidenceApplicabilityObservations` 均保持严格的 append-only 切片语义，各自独立接入 `runtime_state_json_stream.go` 的 `writeSliceFieldSpan` 字节区间复用；600 轮观测若仅有 ~45 个不同依赖快照，不仅观测总体积下降超 **90%**，单步 CAS JSON 写入也仅追加几十字节尾部差异。
- **池完整性与 fail-closed 门禁**（单一现行合同，不做双格式兼容）：
  1. `Missing == true` 时，`DependenciesPoolIndex` 与 `DependenciesDigest` 必须同时为空/nil，否则直接拒绝；
  2. `Missing == false` 且存在依赖时，必须验证 `0 <= *DependenciesPoolIndex < len(Pool.Entries)`，且 `Pool.Entries[*DependenciesPoolIndex].Digest == DependenciesDigest` 并与重算的 `computeCanonicalRevisionSetSHA256(entry.RevisionSet)` 精确相等——任何悬空下标、跨运行篡改或摘要漂移均在 `Validate` 入口 fail-closed 拒绝；
  3. 池中条目一旦写入永不删除、不原地覆写、不重排下标；仅由 `SM-2` 私有事件在追加新观测同一 CAS 事务中伴随追加。
- **与 `e07bec3` 哈希链严格正交且无损还原**：`extendRuntimeEvidenceApplicabilityPrefixHash` 与 `StableRuntimeEvidenceApplicabilitySemanticHash` 在读取观测时通过校验后的 `Facts.ResolveObservationDependencies(obs)` 无损解出完整的 `*RuntimeOwnerRevisionSet`（或等效经过上述池校验保证防碰撞的规范摘要与 8 字段边），所有审计、诊断与 `OwnerRevisionSet` 重开逻辑 100% 保持原义零损耗。

### 3.4 统一治理工单与静态目录契约模型（`workorchgovernancecontract`）

将原 `decision`、`approval` 与 `governance` 合并后，严禁用松散字典合并字段，采用编译期强类型三选一载荷结构体：

```go
package workorchgovernancecontract

type TicketCategory string

const (
    TicketCategoryClarification   TicketCategory = "clarification"    // 对应原 Decision 定义澄清与 input_semantics 歧义阻塞
    TicketCategoryRuntimeDecision TicketCategory = "runtime_decision" // 对应原 Decision 运行期分支、能力获取与合同变更提案
    TicketCategoryApproval        TicketCategory = "approval"         // 对应原 Approval 高危副作用不可变授权
)

type TicketState string

const (
    TicketStateOpen     TicketState = "open"
    TicketStateResolved TicketState = "resolved"
    TicketStateApproved TicketState = "approved"
    TicketStateRejected TicketState = "rejected"
)

// GovernanceTicket 治理域唯一持久化聚合根
//workorch:gen value_ops
type GovernanceTicket struct {
    TicketID             string                    `json:"ticket_id"`
    WorkspaceID          string                    `json:"workspace_id"`
    RunID                string                    `json:"run_id,omitempty"`
    CWIID                string                    `json:"cwi_id,omitempty"`
    Category             TicketCategory            `json:"category"`
    State                TicketState               `json:"state"`
    Revision             uint64                    `json:"revision"`

    // 强类型互斥变体：构造与反序列化校验严格保证有且仅有一个字段非 nil
    ClarificationSpec    *ClarificationSpec        `json:"clarification_spec,omitempty"`
    RuntimeDecisionSpec  *RuntimeDecisionSpec      `json:"runtime_decision_spec,omitempty"`
    ApprovalSpec         *ImmutableApprovalContext `json:"approval_spec,omitempty"`

    // 原 kernel/governance 的 AutoGovernanceTrace 直接内聚于同一聚合事务
    AutoTrace            *AutoGovernanceTrace      `json:"auto_trace,omitempty"`
    Resolution           *GovernanceResolution     `json:"resolution,omitempty"`
    DeliveryCheckpoint   uint64                    `json:"delivery_checkpoint"`
    CreatedAt            int64                     `json:"created_at"`
    ResolvedAt           *int64                    `json:"resolved_at,omitempty"`
}

// ImmutableApprovalContext 供 Web/SSH/Shell/Git 能力块离线验签的不可变授权凭证
//workorch:gen value_ops
type ImmutableApprovalContext struct {
    CapabilityOwner      string `json:"capability_owner"`
    OperationKind        string `json:"operation_kind"`
    TargetScopeHash      string `json:"target_scope_hash"`      // 能力块执行前比对实际请求参数哈希，无需反向查询 Governance
    SealedGrantSignature string `json:"sealed_grant_signature"`
}
```

## 4. 核心状态机（`SM-1 ~ SM-4`）与 `orchestrator` 内核解耦设计

### 4.1 四层状态机职责边界与单 Owner 锁定矩阵

重构严格保留四层状态机的职责正交性，绝不混淆生命周期存储、权威收敛、密封派发与驱动投递边界：

| 状态机 | 唯一 Owner | 权威持久化载体 | 合法转换触发源 | 核心职责范围 | 严格禁止事项（Non-Responsibilities） |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **`SM-1`** | `blocks/run` | `Run` 聚合 + 不透明 `RuntimeStateRecord`（`run_physical_json` CAS） | `workspace` 执行/替换意图、`orchestrator` 生命周期/围栏确认 | Run 创生、`run.replacement` 从属事务、`draining -> retired` 删除围栏、活跃态/等待治理态/终态转换与 `LifecycleFence` 校验 | 严禁解析或修改 `SM-2/3/4` 内部字段；严禁自行选择下一步业务动作 |
| **`SM-2`** | `kernel/orchestrator` | `RuntimeStateRecord.Authority`（委托 `blocks/run` 不透明 CAS 落盘） | 仅限 Orchestrator 私有内部事件（由 `owner_event_ingress` 翻译） | 维护保序 CWI 焦点、`DependencySnapshotPool`、`OwnerRevisionSet` 跨 CWI 失效重开、`input_semantics` 审查、密封对账批次、`CoverageEvidenceBinding` 采信与终态裁决 | 严禁直接调用 LLM/能力 Provider；严禁越过 `SM-3` 产生外部副作用 |
| **`SM-3`** | `kernel/orchestrator` | `RuntimeStateRecord.Dispatch`（同聚合原子 CAS） | 仅限 Orchestrator 私有内部事件 | 请求会话、候选提案准入、`attempt 0/1`、能力可行性查询、密封派发（`sealed -> providerSubmitted -> committed/invalidated`）与回执事务 | 严禁自主决定业务目标顺序；严禁篡改已封存 `StartupInputHash` |
| **`SM-4`** | `kernel/orchestrator` | `RuntimeStateRecord.DriveLease`（持久化租约为唯一重试权威） | `run` 就绪/恢复通知、治理裁决通知、租约定时器、停机/静默信号 | 有界批次驱动（`BatchSize=1024`）、Run 级单飞栅栏、Tick-1 前置对账封存、`providerSubmitted/unknown` 恢复交接、`quiescing -> purged` 静默排空与 `Result->Workspace->Run` 顺序终态投递 | 严禁从 `Eventstream` 或 `Projection` 重建权威；严禁在三阶段投递失败时吞没治理身份或误扣预算 |

### 4.2 `orchestrator/biz/owner.go`（3,811 行）四组件正交拆解设计

将原先集所有锁与协调状态于一身的 `owner.go` 拆解为四个低耦合、单文件不超过 500 行的内聚结构体：

#### 组件一：`run_drive_gate.go`（Run 级串行驱动槽）
替代原先分散交织的 `driveMu`、`drivingRuns`、`runtimeMutationFence` 与 `runtimeDriveGateSettlements`：

```go
type RunDriveGate struct {
    mu    sync.Mutex
    slots map[string]*runDriveSlot // key: runID，仅在活跃驱动期间驻留内存
}

type runDriveSlot struct {
    runID            string
    epoch            uint64
    running          bool
    pendingWake      bool          // 合并驱动期间到达的重复唤醒信号，替代复杂的 settlements 表
    quiesceRequested bool          // 三 ACK 静默请求标志
    quiescedCh       chan struct{} // 当 running 归零且完成当前 CAS 边界后立即关闭通知 QuiescenceCoordinator
}
```
- **无死锁保证**：`RunDriveGate.mu` 仅做纳秒级内存状态位翻转（获取/释放槽位、标记 `pendingWake` 或 `quiesceRequested`），**持锁期间绝不执行任何 EventHub `hub.Send` 或磁盘 CAS I/O**。
- **线性化保证**：同一 `runID` 在任意时刻最多只有一个 worker 持有 `running = true` 执行“读取聚合 → 内存 `SM-2/3/4` 转换 → 携带 `ExpectedRuntimeStateRevision` 与 `LifecycleFence` 写入 `blocks/run`”，从根本上消除同 Run 内部并发自踩踏。

#### 组件二：`lease_recovery_manager.go`（租约调度与重启恢复管理器）
封装 `persistedLeaseMounts` 与 `retryLeaseTimers`：
- 持久化的 `RuntimeDriveLease` 依然是唯一的崩溃重试权威；内存定时器仅作进程内唤醒加速，重启即丢弃并由启动恢复扫描重建。
- 完整收编 `runtime_restart_terminal.go` 逻辑：进程重启扫描未终态 Run 时，若检测到 `SM-2` 已封存终态结论但 `SM-4` 尚未完成 `Result -> Workspace -> Run` 三步投递确认，直接进入幂等终态续投通道 `deliverSealedTerminal()`，绝不触发竞争性管理中断。

#### 组件三：`quiescence_coordinator.go`（两段静默围栏与顺序终态投递协调器）
严格区分并忠实实现 **删除/代际静默围栏** 与 **终态三 ACK 交付（`M-5`）** 两套独立协议：

1. **Workspace 删除 / 代际切换静默围栏**（完整保留 `blocks/run` 的 `SM-1` 两阶段门禁，绝不绕过 Run Owner 直删目录）：

| 围栏阶段 | 责任 Owner 与持久化动作 | 放行/阻断边界 | 异常与恢复处理 |
| :--- | :--- | :--- | :--- |
| `1. WorkspaceIngressFreeze` | `kernel/workspace` 冻结目标作用域新执行准入与并发修订入口 | 阻断新的 Start/Restart/修订，不影响已有 Run 结算 | 超时或拒绝则回滚准入锁，零副作用退出 |
| `2. RunDrainingFence` | `blocks/run` 将目标 Run 的 `SM-1` 状态持久化为 `draining` | 阻断普通 `SM-1` 变更，仅放行窄 `SM-4` 终态/排空通道 | 若进程在此时崩溃，重启按持久 `draining` 续推，绝不重开普通执行 |
| `3. OrchestratorQuiesceAndPurge` | `RunDriveGate` 置位 `quiesceRequested`，待在途操作抵达确定性边界（`committed` 或 `providerSubmitted/unknown` 落盘）后，依次持久化 `quiescing -> quiesced -> evidence-fenced -> purged` 并释放定时器 | 严禁强杀未落盘的在途副作用写记录；最终签发绑定精确有序 `Run/Runtime` 清单的 token | 缺任一 Run 清单或存在在途未结算 dispatch 时 fail-closed 拒绝放行 |
| `4. RunRetiredSeal` | `blocks/run` 核对精确有序清单 token 后将 `SM-1` 封存为 `retired` | 至此该 Workspace 无活跃 Run，方允许执行 §7.3 单点目录原子回收或 `run.replacement` | token 校验不匹配拒绝 `retired`，阻止过早删目录导致孤儿任务 |

2. **终态三 ACK 顺序投递**（固化在 `quiescence_coordinator.go` 的 `deliverSealedTerminal` 方法中）：
   - **Step 1 → `blocks/result`**：发送已封存 `SealedResultMaterial`，幂等物化正式 `Result` 与 `Artifact`（若返回 `runtimeLifecycleOwnerDeliveryError` 视为投递交接瞬态错误，保留持久化租约无损重试）；
   - **Step 2 → `kernel/workspace`**：确认活跃 Run 完成并更新 Workspace 规范账本状态；
   - **Step 3 → `blocks/run`**：提交终态确认推进 `SM-1` 进入正式终态，闭环整个生命周期。

#### 组件四：`owner_event_ingress.go`（纯信封鉴权与内部事件翻译器）
集中管理 Orchestrator 接收的全部 EventHub Handler，统一校验 `SourcePolicy`、`ScopePolicy` 与 epoch 令牌，将外部 DTO 纯函数转换为 `orchestrator_private_transition_fact` 后交由 `RunDriveGate` 调度，彻底剥离业务协议与并发控制代码。

### 4.3 `aggregate_invariant.go`（2,208 行）全量 fail-closed 语义下的算法降阶设计

**设计红线**：[aggregate_invariant.go](../internal/modules/kernel/orchestrator/biz/runtime/aggregate_invariant.go) 承担大量**跨子树强耦合不变量**（如 `RecoverableWaits` 与 `ExecutionBudget.Allocations` 状态联动、`CompletedDispatches` 与观测前缀计数对齐、跨 CWI 共享依赖版本冲突检测）。**绝不允许以维护增量脏集合并在常规步骤跳过跨子树校验的方式“提速”**——一旦转换函数漏标脏位，非法状态就会静默落盘并延后至重启或终态崩溃，直接违背 `fail-closed` 原则。

因此，保持 **每次 CAS 保存前 100% 执行完整全聚合语义校验**，沿用 `e07bec3` 验证成功的**算法降阶与零冗余拷贝**三条路径消解性能瓶颈：

1. **消除校验器内部的冗余 `Clone()`**：将现有校验循环（如 `validateRuntimeAggregateRecoverableWaits`、`validateRuntimeEvidenceApplicabilityObservations` 等）中的深拷贝改为**只读指针/值传递 + AST 守卫禁写检查**，消除高频校验时的切片与字符串重复堆分配；
2. **用单遍线性 $O(M)$ checkpoint 替代 $O(K \cdot M)$ 二次/三次全集重扫**：把原本对 `CompletedDispatches`、`EvidenceApplicabilityObservations`、`CoverageBindings` 等各自独立循环的重复构建映射表合并为**单遍线性索引构建**，所有跨子树联合校验直接命中单遍构建的内存只读索引；
3. **不变不可变区间的版本化预验证锚点**：对已封存的 append-only 历史前缀（如经 `ApplicabilityObservationPrefixHash` 密码学固化的前缀或经 `DependencySnapshotPool` 校验过的不可变条目），在同进程连续 CAS 重用同一前置修订号与前缀哈希时复用单遍构建的只读校验摘要（持久化冷启动、跨进程恢复、`make verify-deep-invariants` 仍 100% 重算全部历史节点）。

### 4.4 `kernel/governance`（三合一）与 `blocks/catalog`（四合一）设计

1. **`kernel/governance` 内联自动评估事务**：
   - 当 `workspace`（准入/运行期澄清）或 `orchestrator`（运行期决策 / 高危能力授权）发送 `OpenGovernanceTicketCommand` 时，`governance` 模块在同一本地事务内：① **通过强类型 EventHub 只读命令**查询自动治理策略所需的外部事实（严禁使用跨 Kernel `ReadView` 直连 `catalog`） → ② 同步运行评估器生成 `AutoGovernanceTrace` → ③ 若满足自动放行条件，当场将工单落盘为 `resolved` / `approved`（签发 `SealedGrantSignature`）并在同一 `Result` 中直接返回已放行凭据；若需人工介入，落盘为 `open` 并等待用户在 Web/TUI 裁决。
   - **收益**：彻底消除原先 `decision/approval -> governance -> decision/approval -> orchestrator` 的三角异步消息跳转，同时 100% 保留不可变授权哈希（Web 能力块依然只离线验证密封派发中的 `TargetScopeHash` 与签名，绝不运行时反查 `governance`）。
2. **`blocks/catalog` 四子域内聚管理**：
   - 模块稳定 ID 定为 `blocks/catalog`，内部划分为 `soul`、`skill`、`mcpregistry`、`memory` 四个私有子包，各自对应独立的 `CodecStore` 持久化表。
   - 保留 `Soul` 五组上下文选择 allowlist 强校验、Registry `Skill` 与外部 `SkillHub` 严格不混同、`MCPRegistry` 仅管静态目录不建连接、`MemoryRecallTrace` create-once 冲突检测（完全重复零写入、内容漂移返回 conflict）等全部原有不变量。

## 5. 双轨通信架构、EventHub 瘦身与 `workorchd` 去胶水设计

### 5.1 轨道 A：泛型强类型 EventHub 命令绑定（消除手写信封样板）

在 `internal/pkg/eventcontract` 中引入编译期泛型注册与发送原语，保留完整 `Metadata` 审计声明与 Lane 队列路由：

```go
package eventcontract

// TypedCommandDescriptor 编译期绑定 Topic、契约元数据与强类型请求/响应结构体
type TypedCommandDescriptor[Cmd any, Res any] struct {
    Topic    string
    Metadata Metadata
    LaneKey  func(cmd Cmd) string
}

// RegisterOwnerHandler 统一完成信封解析、SourcePolicy 门禁、panic 捕获与强类型返回值封装
func RegisterOwnerHandler[Cmd any, Res any](
    hub EventHub,
    desc TypedCommandDescriptor[Cmd, Res],
    fn func(ctx context.Context, callerSource string, cmd Cmd) (Res, error),
) error

// SendOwnerCommand 统一完成上下文传播、Owner Lane 绑定与强类型结果提取
func SendOwnerCommand[Cmd any, Res any](
    ctx context.Context,
    hub EventHub,
    callerSource string,
    desc TypedCommandDescriptor[Cmd, Res],
    cmd Cmd,
) (Res, error)
```

### 5.2 轨道 B：`application/workorchd` 专用只读深拷贝视图 `ReadView` 接口规范

> **前置准入条件**：引入任何 Owner `ReadView` 前，必须先由用户正式批准修订 [AGENTS.md](../AGENTS.md#L25-L31) 与 `go-multi-module-dev` 4.3 节规则。
> **严格作用域限制**：`ReadView` **仅限 `application/workorchd` 的 HTTP/SSE/TUI 展示与投影层读取**；严禁内核单元（`kernel/*`、`blocks/*`）互相引用或持有对方 `ReadView`；凡涉及 STEP04 激活前准备观察、能力目录准入（原 `ObservePreparationSpec`、`ObservePreparationHistory`、`PrepareActivationCatalog`）及 `MemoryRecallTrace` 绑定等受事务与停机排空门禁约束的读取，**必须继续留在强类型 EventHub 轨道 A，绝不迁入展示 `ReadView`**：

```go
package workorchprojectioncontract

// 仅允许 internal/modules/application/workorchd 消费以下展示/投影 ReadView（AST 守卫强制校验）

type WorkspaceReadView interface {
    GetWorkspaceDetail(ctx context.Context, workspaceID string) (WorkspaceViewDTO, error)
    ListWorkspaces(ctx context.Context, cursor PageCursor) (WorkspacePageDTO, error)
}

type RunReadView interface {
    GetRunProgress(ctx context.Context, workspaceID, runID string) (RunProgressViewDTO, error)
    ListWorkspaceRuns(ctx context.Context, workspaceID string, cursor PageCursor) (RunPageDTO, error)
}

type ResultReadView interface {
    GetResultDetail(ctx context.Context, workspaceID, resultID string) (ResultViewDTO, error)
    ListWorkspaceResults(ctx context.Context, workspaceID string) ([]ResultSummaryDTO, error)
}

type GovernanceReadView interface {
    GetTicket(ctx context.Context, workspaceID, ticketID string) (GovernanceTicketViewDTO, error)
    ListTickets(ctx context.Context, filter TicketQueryFilter) ([]GovernanceTicketViewDTO, error)
}

type CatalogReadView interface {
    ListSouls(ctx context.Context) ([]SoulSummaryDTO, error)
    ListSkills(ctx context.Context, cursor PageCursor) (SkillPageDTO, error)
    GetMCPRegistrySnapshot(ctx context.Context) (MCPRegistryViewDTO, error)
    SearchMemories(ctx context.Context, query MemorySearchQuery) ([]MemoryItemDTO, error)
}

type EventStreamReadView interface {
    ListEvents(ctx context.Context, query EventStreamQuery) (EventRecordPageDTO, error)
    GetHighWatermarks(ctx context.Context, workspaceID string) (StreamWatermarkDTO, error)
}
```

### 5.3 生产 EventHub 335 个 Topics 实测盘点与压降核算明细表

按 `internal/modules/` 源码实测（全部唯一生产 `Topic*` 常量共计 `335` 个，其中含 `get/list/query/read/observe/inspect/status/summary/lookup/high-watermarks` 字样的总计 `123` 个，`workorchd` 自身定义 `51` 个，`kernel/system` 自身定义 `0` 个），校准压降规划如下：

| 原 Topic 类别 | 源码实测数量 | 简化处置策略 | 收口后保留数量 | 核算与边界说明 |
| :--- | :--- | :--- | :--- | :--- |
| 面向 `workorchd` UI/TUI 展示的纯只读 `Get*` / `List*` / `Search*` / `HighWatermarks` 查询 | `~70 ~ 85` 个 | **（Stage 2 修宪批准后）迁移至 `workorchd` 专用 `ReadView`** | `0` 个 | 仅剥离纯展示快照查询，零死锁风险且严格禁止内核互调 |
| 能力块与 Workspace 受事务/STEP04 约束的运行期事实查询（`file` 读依赖、`shell` 冻结检查、`llm` 配置快照、`Prepare*`） | `~40 ~ 50` 个 | **100% 保留强类型 EventHub 通道** | `~40 ~ 50` 个 | 绑定 `SM-2/3`、STEP04 预算与停机排空门禁，严禁降级为展示 `ReadView` |
| `application/workorchd` CLI 入口命令与 SSE 投影变更通知 | `51` 个 | **主要保留，仅视需要适度合并同类投影通知** | `~42 ~ 51` 个 | `/cli/*` 与 `/workorchd/*` 仍走稳定 port 与事件驱动推送，此前 v2.0 漏算该项 |
| 跨 6+ Block 的 Workspace 两阶段 Tombstone 删除命令 | `~16` 个 | **随 `Run draining-retired` + `Orchestrator quiescing-purged` + 单点目录回收裁撤** | `1` 个 | 仅保留 `/workspace/fact/deleted` 通知 `workorchd` 清理内存投影缓存 |
| `kernel/system` 专属 Topic | `0` 个 | **模块撤销改为启动引导直调，本项无自带 Topic 扣减** | `0` 个 | 源码实测 `kernel/system` 未定义生产 Topic，仅调用其他 Owner ensure 命令 |
| `decision`（19）+ `approval`（11）+ `governance`（5）内部碎片命令 | `35` 个 | **三合一内联评估后适度归并** | `~14 ~ 18` 个 | 收敛为统一开单、人工裁决、代际替换澄清关闭与裁决通知 Topic |
| `soul`（7）+ `skill`（4）+ `mcpregistry`（11）+ `memory`（15）写命令与变更通知 | `37` 个 | **四合一为 `blocks/catalog` 后适度归并** | `~18 ~ 22` 个 | 保留各子域强类型写入、`RecallTrace` 写入与目录变更通知 |
| 核心执行与终态交付链（`workspace` 准入、`run` `SM-1`、`orchestrator`、`blocks/{file,git,llm,mcp,shell,ssh,web}`、`eventstream` 核心写入） | 其余全部核心写与事件 Topic | **100% 保留泛型强类型 EventHub 通道** | `~95 ~ 105` 个 | 完整守护 `SM-1 ~ SM-4`、密封派发、`providerSubmitted` 对账与顺序终态投递 |
| **全仓合计** | **`335` 个** | **实事求是压降约 `27% ~ 37%` 样板/墓碑 Topic** | **`~210 ~ 245` 个（门禁 `<= 250`）** | 若 Stage 2 未批准 `ReadView` 修宪，则 Topic 上限维持在 `~285 ~ 305` 个（同样可完成单位合并与去重） |

### 5.4 `workorchd`（127,665 行）去胶水与 AST 守卫升级

1. **统一视图 DTO 直通展示层**：在 `workorchprojectioncontract` 中定义带标准 JSON tag 的不可变视图 DTO，投影产出直接供 HTTP Handler 与 CLI/TUI Presenter 消费，清理 `readmodelprojection`（`18,040` 行）与各 `ports` 包（`~9,248` 行）中的多层手写映射样板（预计真实可核验净减 **`10,000 ~ 15,000`** 行）。
2. **AST 架构守卫升级（`contract_inventory_test.go` 与 `component_event_contract_audit_test.go`）**：
   - 断言全仓注册单元精确等于 **15 个标准单元**，且每个单元的 `readme.md` 包含最新 `Last Verified` 与四大必填合同章节；
   - 断言所有 `*ReadView` 接口方法名仅允许以 `Get`/`List`/`Search` 开头，入参严禁包含业务写载荷，返回结构体必须实现生成的 `Clone()` 方法，且 **`*ReadView` 仅允许被 `internal/modules/application/workorchd` 导入消费（零跨 Kernel/Block `ReadView` 引用）**；
   - 断言任何模块严禁跨单元直接 `import` 其他单元的 `biz/` 或私有仓储包，所有跨 Owner 状态修改与运行期事实观察 100% 走 `TypedCommandDescriptor`（上限门禁按是否开启 `ReadView` 设为 **`expectedProductionTopicCount <= 250`**），全仓契约与接口签名零 `map[string]any` / `any`。

## 6. 六项实盘核心正确性机制的等价承接与验证规范

### 6.1 `C0–C5` 缓存稳定前缀隔离规范（承接 `M-1`）
- **设计落点**：在 `orchestrator/biz/runtime/promptprefix/` 中将前缀编译逻辑与动态状态读取物理隔离。`C0`（系统角色、JSON Schema、Runtime 协议常量）、`C1`（封存的 `Goal` 与 `DoD` 列表）与 `C2`（声明式能力清单与治理边界契约）在 `RuntimeBootstrap` 准入激活时一次性编译为不可变字节块并计算 `stablePrefixHash`；单步迭代仅允许拼装 `C3`（当前 CWI 焦点与 `OwnerRevisionSet` 摘要）、`C4`（受控工作范围观测与关联证据摘要）和 `C5`（当轮因果修复反馈或重试提示）。
- **验证门禁**：在 `workorchruntimecontract` 代码生成化与契约包归并前后，运行跨 50 轮模拟推进的黄金哈希对比测试，强制断言 `C0–C2` 原始序列化字节与 `stablePrefixHash` 100% 恒定。

### 6.2 `providerSubmitted` / `unknown` 崩溃防重入结算规范（承接 `M-2`）
- **设计落点**：`SM-3` 发起任何外部或有副作用能力调用前，必须先经 `blocks/run` CAS 持久化 `DispatchState = sealed` 及阶段转换 `providerSubmitted`；若进程在收到能力块返回并完成回执事务 CAS 前崩溃，`lease_recovery_manager.go` 重启重驱识别到未决 `providerSubmitted` / `unknown` 记录时，**严禁重新调用原能力执行命令**，强制转入专用结算分支（对本地文件/Git/Shell 执行幂等环境后置指纹核对，对不可观测外部副作用生成结算诊断或升级 `GovernanceTicket` 由操作员确认）。
- **验证门禁**：针对 7 个能力块逐一注入“已执行底层调用、未返回 EventHub 结果即模拟进程断电”故障测试，断言恢复后底层 Mock Provider 调用计数严格为 `1`（零重入）。

### 6.3 `OwnerRevisionSet` 跨 CWI 失效重开规范（承接 `M-3`）
- **设计落点**：`SM-2` 维护每个已封存 `CoverageEvidenceBinding` 所依赖的精确 `OwnerRevisionSet`（通过 `DependencySnapshotPool` 摘要加速比对）。每当后续 CWI 的代码写入、配置变更或 `input_semantics` 局部决议推进了任一共享依赖项的版本号，`SM-2` 立即扫描并原子将所有依赖旧版本的已收口 CWI 状态回退重开（标记旧绑定为 `superseded_by_revision`），同时清空过期对账请求并由 `SM-4` Tick-1 先封存新对账代际再发起适用性观测（严格延续 `e07bec3` 时序不变量）。

### 6.4 `input_semantics` 验证输入审查与 `runtime-clarification` / `run.replacement` 代际替换规范（承接 `M-4`）
严格拆分为两条独立边界，避免在实现或重构中混淆：
1. **`input_semantics`（`SM-2/SM-3` 验证输入一致性审查与受保护 `InputRevision`）**：针对验证阶段暴露的输入/范围不一致（`FailureInputReview`）触发有界输入审查与 `InputRevision` 推进，全链路保护已封存 `Goal/DoD` 不被验证期语义改写。
2. **`runtime-clarification` 与 `blocks/run` `run.replacement` 代际替换**：运行期确认为定义歧义或需要修订需求时，由 `workspace` + `governance` 开启 Run 级澄清工单并在用户确认新候选后触发显式 `Restart`；随后进入 `blocks/run` 拥有的 `SM-1` 从属事务 `run.replacement`：
   - 触发 `quiescence_coordinator` 对旧 `oldRunID` 执行完整 `Run (draining)` → `Orchestrator (quiescing -> purged)` → `Run (retired)` 围栏；
   - `blocks/run` 将 `oldRunID` 原子封存为 `superseded`，并在同一作用域谱系创建携带 `SupersedesRunID = oldRunID` 与新 `StartupInputHash` 的 `newRunID`；
   - 若 `governance` 中存在绑定旧代定义澄清的未决工单，通过 `ResolveRuntimeDefinitionClarificationByReplacement` 原子关联关闭，全链路谱系清晰可审计。

### 6.5 无累计轮数封顶与独立约束机制规范（承接红线一）
- **设计落点**：AST 守卫扫描 `workorchruntimecontract` 与 `orchestrator`，禁止出现任何基于累计轮数或累计跃迁次数直接终止 Run 的条件分支。运行期安全收敛由四组正交机制独立保障：
  1. **重复状态无进展检测（Stagnation Detector）**：计算连续收敛周期的 `(ActiveFocusCWIID, WorkingTreeFingerprint, NormalizedErrorSignature)` 状态指纹，仅当出现无实质状态推进的原地振荡时触发语义修复升级或治理阻塞；
  2. **单次操作物理边界**：单次 Shell 超时、单次文件读取大小、单次请求 Token 上限独立硬控；
  3. **真实物理资源账本**：真实累计 Token 消耗或外部配额账本按用户配置的真实资源预算独立核算；
  4. **严格证据准入**：任何 CWI 仅在密封验证批次客观通过且依赖版本对齐时方可获得验收 credit。

## 7. 物理仓储重构、单点删除与测试套件提速设计（`P1-4 & P1-5`）

### 7.1 `.workorch-data/system/` 9 类现存持久化数据逐一迁移与隔离方案

现行 `.workorch-data/system/` 并非空壳残余目录，实盘核验内含 **9 类真实生效的全局/跨进程持久化数据**。任何清理均必须按下列精确映射表逐一分类迁入所属作用域与 `.workorch-data/{catalog,meta}/` 后方能撤销 `.workorch-data/system/`（进程升级启动提供显式一次性迁出检查或由部署脚本就地完成，遵循单一现行合同边界）：

| 现 `.workorch-data/system/` 子路径 | 真实业务用途 | 迁移目标路径 | 跨 Workspace 删除与恢复语义 |
| :--- | :--- | :--- | :--- |
| `workspace_index.json` | Workspace 全局目录索引 | `.workorch-data/meta/workspace_index.json` | 创建/单点删除 Workspace 时同步原子更新（tmp+fsync+rename） |
| `ids/`（`evt-*.marker`、`llm-usage-notification/`） | 事件与 LLM 用量通知幂等去重标记 | 按归属拆分：`workspaces/<ws_id>/ids/` 与 `.workorch-data/meta/ids/` | Workspace 级 marker 随目录整株回收；系统级通知 marker 保留在 `meta/ids/` |
| `run-generations/`（`<ws_id>.json`） | 按 Workspace 维护的 Run 代际递增号 | `workspaces/<ws_id>/run_generation.json` | 天然随 Workspace 目录原子回收，消除跨 Workspace 全局冲突 |
| `.eventstream-position/` & `.eventstream-stream-position.json` | 全局事件流单调顺序水位与恢复指针 | `.workorch-data/meta/eventstream/` | 保留进程重启单调顺序恢复能力（非权威审计用途不变） |
| `events/` | 系统级/未归属 Workspace 事件持久化目录 | Workspace 归属入 `workspaces/<ws_id>/eventstream.jsonl`，全局事件入 `.workorch-data/meta/events/` | 彻底实现按 Workspace 物理隔离与零残留清理 |
| `auto_governance_trace.json` | 自动治理评估轨迹记录 | 并入 `workspaces/<ws_id>/governance_tickets.json`（随工单聚合落盘） | 删除 Workspace 后无残留自动治理追踪碎片 |
| `managed-configs/lsp-bridge/` | 受管工具（如 `lsp-bridge`）运行时托管配置 | `.workorch-data/meta/managed-configs/` | 全局受管工具状态独立保存，不随单 Workspace 误删 |
| `souls/` | 36 个内置 + 自定义 Soul 持久化目录 | `.workorch-data/catalog/souls/` | 由 `blocks/catalog` 统一托管，启动时同步内置 seed、保留自定义项 |
| `mcp_registry.json` | MCP Server/Capability 静态注册表快照 | `.workorch-data/catalog/mcp_registry.json` | 由 `blocks/catalog` 独占 whole-snapshot CAS 管理 |

迁移完成后的目标磁盘布局如下：

```text
.workorch-data/
├── .instance.lock                         # 进程级 flock 排他锁，防止本地双 server 或直接文件竞争
├── catalog/                               # 全局静态目录域（由 blocks/catalog 独占管理）
│   ├── souls/
│   ├── skills.json
│   └── mcp_registry.json
├── meta/                                  # 全局基础设施元数据（严禁存放 Workspace 私有业务状态）
│   ├── workspace_index.json
│   ├── eventstream/
│   ├── events/
│   ├── ids/
│   └── managed-configs/
├── workspaces/                            # 按 workspace_id 100% 物理隔离（由 workspaceScopedFileStore 管理）
│   └── <workspace_id>/
│       ├── workspace_spec.json            # Workspace 候选、六类审查账本与已封存规格
│       ├── run_generation.json            # 该 Workspace 专属 Run 代际计数器
│       ├── ids/                           # 该 Workspace 专属幂等去重标记
│       ├── catalog_memory.json            # 该 Workspace 作用域下的 MemoryItems 与 RecallTraces
│       ├── governance_tickets.json        # 该 Workspace 下的澄清、决策、审批工单与 AutoGovernanceTrace
│       ├── eventstream.jsonl              # 顺序 O_APPEND 追加写的不可变审计日志流
│       ├── results.json                   # 已物化的正式 Result 与 Artifact 元数据
│       └── runs/
│           └── <run_id>.json              # 由 run_physical_json 片段复用编码器独占高频 CAS 写入
└── .trash/                                # 围栏封存 retired 后单步原子 os.Rename 回收站（启动与后台异步清空）
```

### 7.2 保留 `run_physical_json` 快路径与泛型 `CodecStore` 双后端设计

1. **`Run` 物理 JSON 编码器原样保留**：`internal/pkg/repository/file/run_physical_json.go` 及其生成代码利用 `frozen` 标记与 `prevImg.raw` / `stateRaw` / `stateSpans` / `bootstrapRaw` 复用未变更片段原始字节，对 83-CWI 高频状态持久化具有决定性性能价值，不做泛型抽象降级。
2. **泛型双后端集合引擎 `CodecStore[ID, DomainT, WireT]`**（替代 `file.go` 5,905 行、`memory.go` 5,170 行与 `workspace_scoped_repositories.go` 4,709 行中的重复模板）：

```go
package repository

// EntityCodec 定义领域聚合与磁盘 Wire 结构之间的纯函数双向转换及主键/克隆契约
type EntityCodec[ID comparable, DomainT any, WireT any] struct {
    ExtractID  func(DomainT) ID
    Clone      func(DomainT) DomainT // 直接绑定生成器产出的零反射 Clone 方法
    ToWire     func(DomainT) (WireT, error)
    FromWire   func(WireT) (DomainT, error)
    FilePerm   os.FileMode           // 强制仅允许 0o600 或 0o644，且收紧后永不回退
}

// CodecStore 统一提供 CAS 更新、按条件过滤与原子落盘接口（FileTable 与 MemTable 共享同一套语义测试）
type CodecStore[ID comparable, DomainT any] interface {
    Get(id ID) (DomainT, bool, error)
    List(filter func(DomainT) bool) ([]DomainT, error)
    PutCAS(id ID, expectedRev uint64, next DomainT, extractRev func(DomainT) uint64) error
    Delete(id ID) error
}
```
   - `FileTable` 底层统一复用 `atomic_file.go` 与 `filecommit`（同目录临时文件写入 → 文件 `fsync` → 原子 `os.Rename` → 父目录 `fsync`，若已发布但目录 `fsync` 报错则立即清空内存缓存防止脏读；读取统一开启 `json.Decoder.DisallowUnknownFields()` 严守单一现行契约红线）。
   - `MemTable` 直接复用同一 `EntityCodec.Clone` 与 `PutCAS` 版本校验逻辑，保证内存单测与真实文件运行时的并发 CAS 行为 **100% 语义同构**，净删超过 `10,000` 行对称手写仓储代码。

### 7.3 基于 Run/Orchestrator 两段围栏的单点 Workspace 物理删除协议

彻底废除横跨 `approval`、`decision`、`result`、`memory`、`eventstream`、`run` 等 6+ 个模块的 `SealWorkspace*DeletionCommand` / `PurgeWorkspace*Command` 两阶段墓碑协议与 `workorchdeletioncontract` 包：

1. 用户发起删除 Workspace 请求 → `workspace` 模块冻结作用域准入（`WorkspaceIngressFreeze`），调用 `blocks/run` 将活跃 Run 持久化进入 **`draining`**，再由 `quiescence_coordinator` 排空并持久化 **`quiescing -> quiesced -> evidence-fenced -> purged`**，签发绑定精确有序 Run 清单的 token 后由 `blocks/run` 原子封存 **`retired`**；
2. 确认所有 Run 已 `retired` 后，`workspaceScopedFileStore` 获取该 `workspaceID` 目录级写锁，释放下属各 `CodecStore` 内存缓存句柄，执行单次操作系统原子调用：`os.Rename(".workorch-data/workspaces/<ws_id>", ".workorch-data/.trash/<ws_id>_<epoch>")` 并 `fsync` 父目录，同时原子更新 `.workorch-data/meta/workspace_index.json` 摘除该 Workspace；
3. 发布单条 `/workspace/fact/deleted` 通知 `workorchd` 清理内存投影缓存，后台协程异步执行 `os.RemoveAll` 物理回收 `.trash/` 下子目录（进程每次启动时亦自动扫描清空 `.trash/` 残留，天然具备断电幂等性）。

### 7.4 `-race` 测试总耗时压缩 30% ~ 50% 工程方案（解决 `P1-5`）

源码核查确认，`orchestrator` 下的 `344` 个测试文件中仅有 `19` 个提及 `workorchd`、仅 `1` 个使用 `httptest/http.Server`，**94% 以上本来就是轻量级内存单测**；`GOTEST_PACKAGE_PARALLELISM=1` 的真正起因是 `orchestrator/biz`（非 `-race` 约 `530s`）与 `orchestrator/biz/runtime`（`-race` 约 `630s`）内部高频全树校验、冗余 `Clone()` 与重叠多轮重放用例在并行 CPU 争用下逼近 `15m` 超时上限。因此按实测瓶颈对症提速：

1. **`go test -json` Top-20 慢测试剖解与重叠重放去重**：先按 `-json` 耗时排序识别前 20 个最慢测试（多轮状态机重放与矩阵组合用例），合并覆盖语义完全重叠的冗余全量重放矩阵，保持等价分支覆盖率不变；
2. **校验内部冗余深拷贝消除与单遍算法降阶**（落于 §4.3）：消除高频评估循环内部每步 `Clone()` 与二次扫描开销，直接压降重放类单测在 `-race` 竞态检测器下的内存写栅栏数量（典型竞态探测放大倍数为 3~5x，消解拷贝收益最大）；
3. **受控恢复多包并行并保留深度门禁分级**：在两个重型包单包耗时压低后，将 `Makefile` 中的 `GOTEST_PACKAGE_PARALLELISM` 默认值适度放开至 `2 ~ 4`（按 CPU 核数有界封顶），并单独提供 `make verify-deep-invariants` 运行发布前高密度矩阵与全量复算，目标将日常 `make test-race` 总耗时稳健压缩 **`30% ~ 50%`**。

## 8. 分阶段无损实施路线图与验收门禁矩阵

严格遵循 **`Stage 0 (P0) -> Stage 1 ~ 3 (P1)`** 渐进收敛原则，每个阶段均可独立合并、独立通过全量 CI 门禁并具备清晰回滚边界：

### 8.1 四阶段实施总览表

| 实施阶段 | 对应目标编号 | 核心改造内容 | 删除与归并清单 | 阶段准出与前置门禁 |
| :--- | :--- | :--- | :--- | :--- |
| **Stage 0：83-CWI 实盘闭环与观测去重** | `P0-1`、`P0-2` | 1. 部署 `e07bec3` 跑通 83-CWI Go 实盘端到端正式 `Result` 交付并实测观测体积曲线； 2. 在 `workorchruntimecontract` 与 `SM-2` 中落地基于 8 字段 `RuntimeOwnerRevisionDependency` 的 append-only `DependencySnapshotPool`。 | 消除 `EvidenceApplicabilityObservations` 内重复 `CurrentDependencies` 切片副本，保住 `writeSliceFieldSpan` 快路径（不改 22 单元拓扑）。 | 83-CWI 实盘产出正式 `accepted` `Result`；`e07bec3` 前缀围栏、池完整性校验、`OwnerRevisionSet` 重开与 `run_physical_json` 测试全绿。 |
| **Stage 1：仓储泛型化、9 类全局文件迁移与外围单元归并** | `P1-3`、`P1-4` | 1. 落地泛型 `CodecStore` 重构 `file.go`/`memory.go`/`workspace_scoped_repositories.go`（保留 `run_physical_json.go`）； 2. 按 §7.1 将 `.workorch-data/system/` 下 9 类真实持久化数据迁入 `meta/`、`catalog/` 与 `workspaces/<id>/`； 3. 撤销 `kernel/system`、合并 `blocks/catalog` 与 `kernel/governance`； 4. 切换为 `Run draining-retired` + `Orchestrator quiescing-purged` 后单点原子删除。 | 框架单元 `22 -> 16`；删除 `kernel/system`、`workorchdeletioncontract`、6 套 Tombstone 协议及 `~10,000+` 行重复仓储代码（安全迁空 `.workorch-data/system/`）。 | 更新 `contract_inventory_test.go` 为 16 单元基线；9 类数据迁移、`make verify-workspace-authoring-contract`、治理内联评估与断电删除恢复测试全绿。 |
| **Stage 2：契约生成化、`workorchd` 展示 `ReadView`（需先修宪）** | `P1-1`、`P1-2`、`P1-3` | 1. **先决门禁**：若采用展示 `ReadView`，开工前先获用户批准正式修订 `AGENTS.md` 与 `go-multi-module-dev`； 2. 落地 `generate-runtime-value-ops.go` 接管 `~7,150` 行克隆/判等/哈希/规范化并归并契约包 `12 -> 4`； 3. 落地泛型 `BindOwnerCommand`； 4. 为展示投影层导出限定于 `workorchd` 的不可变 `ReadView`，共享展示 DTO（保留全部 STEP04/能力事实 Topic）。 | 生产 EventHub Topics `335 -> ~210 ~ 245`（硬门禁 `<= 250`）；净减 `workorchd` 展示胶水与契约冗余维护合计约 **`10,000 ~ 18,000` 行**（叠加 Stage 1 累计真实净减 **`20,000 ~ 28,000` 行**）。 | `C0–C5` `stablePrefixHash` 黄金哈希测试零漂移；AST 确认无跨 Kernel `ReadView` 引用；`make cli-test`、`make console-test` 全绿。 |
| **Stage 3：编排内核四组件解耦与测试提速** | `P1-1`、`P1-5` | 1. 将 `owner.go`（3,811 行）正交拆分为 `run_drive_gate`、`lease_recovery_manager`、`quiescence_coordinator`、`owner_event_ingress`； 2. 落地全量 fail-closed 语义下的校验内部零拷贝与单遍 $O(M)$ 算法降阶（绝不跳过跨子树规则）； 3. 基于 `go test -json` Top-20 慢测试剖析去重重叠重放，放开受控并行度 `2~4`。 | 彻底消除 3,811 行上帝文件与多锁耦合；日常 `make test-race` 耗时基于实测基线压缩 **`30% ~ 50%`**。 | 受控多核执行 `go test -race ./...`、`make verify-boundary-contract`、`make verify-ci-mvp-file` 全绿；同步刷新 `docs/00-core ~ 50-product-interface` 规范文档。 |

### 8.2 配套规范文档与规则基线同步清单

遵循 `docs/README.md` 与 `AGENTS.md` 的文档治理要求，严格区分“实施前修宪”与“随阶段同步更新”：

1. **`AGENTS.md` 与 `go-multi-module-dev`（Stage 2 前置修宪）**：在动工 Stage 2 导出 `ReadView` 前，先行由用户确认修订两处文档的“禁止 Owner 导出直连只读接口”条款，明文限定 `ReadView` 仅限 `workorchd` 展示/投影层消费且禁止跨 Kernel/Block 互调；Stage 1 同步更新框架单元基线（`16 units`: `1 Initiator + 4 Modules + 11 Blocks`），Stage 2 更新 Topic 上限基线（`<= 250`）。
2. **`README.md`、`docs/01-overview/` 与 `docs/30-module-architecture/`**：随阶段同步更新组件契约清单、`orchestrator` 四组件结构、`.workorch-data/{catalog,meta,workspaces}` 存储迁移映射与单点目录回收协议。
3. **`docs/00-core/` 与 `docs/10-domain-model/`**：在 `Stage 0` 补充 append-only `DependencySnapshotPool` 内容寻址规范，在 `Stage 2` 同步 4 大整合契约包的路径索引。
4. **各保留单元下的 `internal/modules/**/readme.md`**：随接口调整同步更新 `功能范围与边界`、`组件交互及合同`、`不变量与非职责`、`能力验收` 四大章节及绑定的 `Test...` 验收用例名，确保 `contract_inventory_test.go` 全程 100% 通过。
