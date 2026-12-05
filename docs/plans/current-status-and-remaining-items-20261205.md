# WorkOrch 当前现状与遗留项基线（2026-12-05）

Status: active-reference

Type: status-and-remaining-items-baseline

Last Verified: 2026-12-05

> **定位声明**：本文仅作为 `2026-12-05 16:35` 时间点上的仓库实际现状、实盘验证进度与分级遗留项的本地归档基线，用于重新评估架构与逻辑重构方案；它**不是** Runtime 规范权威，也不替代 [docs/00-core/overview.md](../00-core/overview.md)、组件 `readme.md` 或 `internal/pkg/workorchruntimecontract` 的唯一实现真实源。

---

## 1. 代码与工程基线快照

| 维度 | 实测基线（2026-12-05） | 说明 |
| :--- | :--- | :--- |
| 仓库与分支 | `github.com/muidea/workorch` / `master` | 已提交基线 `HEAD = f7e63437`（共 `1,468` commits） |
| 运行时与核心依赖 | Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3` | [TODO.md](../../TODO.md) 所述 `v1.5.17` 与异步订阅 Context 修复已集成并更进一步至 `v1.5.18` |
| 框架单元基线 | `22` 单元（`1` Initiator + `5` Modules + `16` Blocks）+ `services/workorch` | 对齐 [component-documentation-alignment.md](../01-overview/component-documentation-alignment.md) 与 `go-multi-module-dev` |
| EventHub 与契约包 | `335` 条精确定义的生产 Topic 常量（已与 [README.md](../../README.md) 同步）；`12` 个 `workorch*contract` 包 | 跨 owner I/O 全部经由强类型 EventHub + 具体 typed command/result |
| Go 代码体量（`internal/`） | 生产代码 **`394,181` 行（`2,159` 文件）**；测试代码 **`460,358` 行（`1,812` 文件）**；合计 **`854,539` 行** | Web Console 另有 `web/workorch-console/src` 下 `63` 个前端文件 |
| 活跃文档刷新状态 | [TODO.md](../../TODO.md)、[README.md](../../README.md)、[docs/README.md](../README.md) 与 [plans/README.md](README.md) 已于 `2026-12-05` 同步刷新 | 历史旧收口计划、pre-reorg 设计树、`archive/` 与 dated `validation-reports/` 已于同日统一清理 |

---

## 2. 代码复杂度与重心分布（重构评估核心量化依据）

对 `internal/` 全量 `.go` 文件按模块与契约包分类统计如下（剔除“只看单元个数、忽略代码重心”的错觉）：

### 2.1 按职责域分布

| 职责域 | 生产代码行数 | 测试代码行数 | 合计行数 | 占全仓生产代码比例 |
| :--- | ---: | ---: | ---: | ---: |
| **核心业务与编排（4 大主力模块/契约）** | **240,552** | **309,800** | **550,352** | **61.0%** |
| 其余 11 个 `workorch*contract` 碎片契约包 | 6,857 | 2,492 | 9,349 | 1.7% |
| 7 个能力执行器 Blocks（`llm/shell/file/mcp/git/web/ssh`） | 55,576 | 62,487 | 118,063 | 14.1% |
| 物理与内存仓储层（`repository` + `workorchrepo`） | 25,321 | 16,028 | 41,349 | 6.4% |
| 10 个外围资源/治理单元（`run`/`decision`/`governance` 等） | 29,265 | 35,346 | 64,611 | 7.4% |
| `eventstream` + 进程壳 `services/workorch` + `initiators` + 工具/其他 | 36,610 | 34,205 | 70,815 | 9.3% |

### 2.2 重点模块、包及巨型单文件明细

| 单元 / 路径 | 生产代码（文件数） | 测试代码（文件数） | 关键复杂度来源 |
| :--- | ---: | ---: | :--- |
| `internal/pkg/workorchruntimecontract` | 83,867 (239f) | 71,893 (365f) | SM-2/3 合同、权威前置/后置校验、状态克隆、流式 JSON/哈希、语义计划与证明谱系 |
| `internal/modules/application/workorchd` | 63,430 (723f) | 64,235 (300f) | Typed bootstrap、HTTP/SSE、Workspace/Run 用例编排、只读派生 Projection |
| `internal/modules/kernel/orchestrator` | 60,917 (215f) | 139,586 (344f) | `owner.go`(3,811)、`aggregate_invariant.go`(2,208)、`semantic_planning.go`(1,893) 与主 Drive 循环 |
| `internal/modules/kernel/workspace` | 32,338 (190f) | 34,086 (196f) | 创作候选、六类独立审查、DoD 派生与晋升封存、跨组件 Workspace 删除协调 |
| `internal/pkg/repository` + `workorchrepo` | 25,321 (78f) | 16,028 (53f) | `file.go`(5,905)、`memory.go`(5,170)、`workspace_scoped_repositories.go`(4,709) |
| 7 能力 Blocks | 55,576 (266f) | 62,487 (259f) | `llm`(19,014)、`shell`(15,476)、`file`(8,532)、`mcp`(4,976)、`git`(4,786)、`web`(3,185)、`ssh`(2,007) |
| 10 个拟归并外围单元 | 29,265 (239f) | 35,346 (167f) | `run`(7,921)、`decision`(5,626)、`governance`(3,576)、`approval`(2,625)、`result`(2,556)、`memory`(2,336)、`mcpregistry`(2,120)、`soul`(1,217)、`skill`(1,046)、`system`(248) |

> **关键量化结论**：**全仓 61% 以上的生产体量与绝大部分维护复杂度集中在 `workorchruntimecontract`、`workorchd`、`orchestrator`、`workspace` 四个核心组件**；被草案作为重点整合对象的 `kernel/system` 与 9 个外围 Block 合计仅占 **7.4%** 生产代码。任何只合并外围单元、却用简化结构体替代 `workorchruntimecontract` / `orchestrator` 的重构方案，都无法消解核心域的真实复杂性，反而极易造成重大功能倒退。

---

## 3. 现网已落地且经验证的核心能力与不变量（重构必须无损承接）

过去 9 个月（尤其是最近 270+ commits）在主干落地的下列正确性与效率机制，是经过真实 83-CWI 项目压测与问题复盘沉淀下来的硬约束，任何重构方案均不得悄然丢弃：

1. **创作准入、六类审查与显式执行两段分离**：Web 创作仅收 Template + Goal + Resources + 可选验收要求；经六类审查、纯 `all_of` 准入与用户精确确认后封存 `StartupInputHash`；创作/确认绝不隐式启动 Run；TUI 无创作向导且拒绝已退休直接定义写；运行期禁止任何组件改写封存启动输入。
2. **SM-1～SM-4 严格权责边界与 `run.replacement` / 三 ACK 交接链**：Run 独占 SM-1 与代际替换；Orchestrator 独占 SM-2/3/4 权威收敛、封存派发与驱动恢复；能力层只返回客观回执；`Eventstream`/`Projection` 纯审计展示；终态交付严格遵循不可变封存后 `Result -> Workspace -> Run` 有序三 ACK 与显式 Restart 谱系。
3. **分 Workspace / 单 Run 独立物理文件存储与增量 JSON/SHA-256 优化**：`.workorch-data/internal/workspaces/<ws_id>/runs/<run_id>/run.json` 早已实现单 Run 独立原子持久化，并非“全表重写所有历史 Run”；`run_physical_json.go` 与 `runtime_state_json_stream.go` 已具备未变更 span 拷贝与 256 KiB SHA-256 checkpoint。
4. **`RT-001`（`CL-00`～`CL-12`）关键迭代能力已在主干打通实盘主链**：包括一般实现轮次与 `implementation_work` 收口、面向多 CWI 的 `CoverageOrderDocument` + `proof_batch` 语义分批规划、验证输入一致性审查（`input_semantics`）、受保护输入修订（`InputRevision`）、`package_closure` 独立验证沙箱以及 `validation failure repair` 因果修复链。
5. **`C0–C5` 提示词缓存稳定前缀与最小完整上下文**：`C0`～`C2` 稳定前缀（`stablePrefixHash`）与 `C3–C5` 易变运行时事实分离、工作范围只读投影与无损正文展开（实盘 `run-014` 连续 143 次 LLM 调用维持单一 `stablePrefixHash`、原生缓存命中率 **85.28%**）。
6. **`OwnerRevisionSet` 依赖版本集与跨 CWI 失效重开（Reopen / Suspend）**：接受证据绑定精确文件/工作区依赖指纹；后续 CWI 若改动共享文件，SM-2 通过 `EvidenceApplicabilityObservations` 检测到依赖变更后自动撤销失效 credit、重开受影响 CWI 并挂起后继焦点，防止多 CWI 相互覆盖后带病过关。
7. **Provider 已提交未知态结算与有界可恢复等待**：`providerSubmitted`、`unknown` 状态查询恢复与 429 冷却 `RecoverableWaits` 确保收费模型与外部副作用在崩溃重启时不重复扣费、不重复执行。
8. **内置数据更新不阻塞老 Workspace 与数据保真原则**：部署更新内置 Template/Profile/Soul/prompt 后老 Workspace 可按当前规则平滑继续且不改写历史 Goal/DoD/权限/预算/旧结果；全链路拒绝脱敏清洗、静默截断或摘要替代原件。

---

## 4. 当前实盘状态与最近收口进展（区分已证明 / 验证中 / 待验证）

### 4.1 已提交并验证的近期收口
- **`904b9d62`**（`fix semantic implementation intent correction and C3 requirement refs`）：修复 `cwi-015` 语义意图死循环与 C3 需求引用；全套 `-race` 与 CI 通过，并已在实盘 `run-014` 中得到验证（`cwi-013`、`cwi-015` 均达到 `satisfied`，143 次 LLM 调用零语义拒绝）。
- **`f7e63437`**（`fix semantic completed batch IDs sequence order preservation`，当前 `HEAD`）：将 `CompletedBatchIDs` 从字典序 `normalizeStrings` 修正为保序 `normalizeOrderedStrings`，修复 `run-013` 第 11 批 `batch-10 < batch-2` 崩溃；12 批回归测试与全量 CI 通过。

### 4.2 实盘 `run-014` 现状记录（`f7e63437` 部署版本）
- **已证明的正向能力**：83-CWI 真实 Go 项目顺利推进至 `26/83 satisfied`（通过 `cwi-013`/`cwi-015` 并进入 `slice-direct-validation-002`），零语义拒绝，单一稳定缓存前缀，`85.28%` 原生缓存命中率；跨 CWI 共享文件变更后（如 `cwi-022`）正确触发受影响前序 CWI 重开。
- **暴露的核心瓶颈（`stalled: true`）**：原部署服务（PID `366304`）持续占用 ~76% CPU、单个 `StateRevision` CAS 耗时爬升至 **~66 秒**；截至 `16:30` 核查，该线上进程已退出，`run-014/run.json` 末次更新停留在 `12-05 14:48`（体积 **`384 MiB`**）。对 `run-014/run.json`（早期 `304.5 MB` 快照）精准剖解确认三大直接诱因：
  1. **`CompletedDispatches` $O(N^3)$ 副本膨胀（`278.7 MB`，占 91.5%）**：[candidate_dispatch_transition.go](file:///home/fedquery/codespace/agentSuite/workorch/internal/modules/kernel/orchestrator/biz/runtime/candidate_dispatch_transition.go#L984) 每次 assessment 整片深拷贝 `Facts.EvidenceApplicabilityObservations`，导致 37 次 assessment 累计冗余存储 `29,057` 条 `~11.8 KB` 的观察记录；
  2. **`SM-4` 驱动顺序触发空 generation 冗余观测波次**：语义封存/重开清空 `Reconciliation.Request` 后，`driveOneRuntimeTransition` 先调用 `driveRuntimeEvidenceApplicability` 再调 `driveOneRuntimeReconciliationTransition`，导致 `2,160` 条观察中有 `607` 条（~30%）属于空 `ReconciliationRequestHash` 的无效前哨波次；
  3. **`RuntimeEvidenceApplicabilityObservationLimit = 4096` 硬上限过低**：83-CWI 全程即使去除空波次仍可能超过 `4,096` 条（实测 37 个证据已达 `2,160` 条），将在中后程触发 `applicability observation ledger exhausted` 硬阻塞。

### 4.3 本地未提交收口改动（已通过全量 `make ci`，尚未提交/部署）
针对上述 `run-014` 瓶颈，本地工作区 18 个 `.go` 文件已完成收口改造并完成全量基线验证（**当前尚未 `git commit`、尚未重建 `./bin/workorch` 部署上线**）：
- **SM-2 / SM-3**：将 `RuntimeAssessmentAuthorityInput` 中的全量 `ApplicabilityObservations` 切片替换为轻量前缀栅栏（`ApplicabilityObservationCount` + 链式 `ApplicabilityObservationPrefixHash` + 原 `ApplicabilityObservationHash`），冷启动/批量权威校验收敛为单遍 $O(M)$ checkpoint 验证，并将 `RuntimeEvidenceApplicabilityObservationLimit` 提升至 `65536`；
- **SM-4**：在 [runtime_drive.go](file:///home/fedquery/codespace/agentSuite/workorch/internal/modules/kernel/orchestrator/biz/runtime_drive.go#L437-L466) 中当 `!semanticPending && Phase != Failed && ActiveDispatch == nil` 时前置执行 **Tick-1**（仅封存 `Reconciliation.Request`），保持 `ReconciliationBatchObserved`（Tick-2）原顺序，兼顾消除空 generation 冗余观测波次与既有依赖重开/挂起时序不变量；
- **已通过验证**：
  - `make BUILD_OUT=/tmp/workorch-validation/workorch-ci ci` **全部通过**（含 `fmt-check`、`go vet ./...`、全仓 `go test -p=1 -timeout=15m ./...`、`verify-boundary-contract`、`cli-test`、`console-test`、`verify-deployed-convergence-manifest-tests` 与二进制构建）；
  - `-race` 定向回归（7 项核心关联用例 `206.067s`）与全包 `-race`（`workorchruntimecontract` `68.848s`、`repository/...`、`orchestrator/biz/runtime` `629.501s`）**全部通过**（`orchestrator/biz` 整包 `-race` 在 20m 超时前零 `--- FAIL`，其非 `-race` 全量在 `make ci` 中以 `529.865s` 完整通过）。

---

## 5. 分级遗留项清单（P0 / P1 / P2）

### P0：近期交付闭环阻断项（决定 83-CWI Go 实盘收敛与交付基准）
- **P0-1（已过 CI，待提交/部署与实盘跑通）**：提交上述 18 个文件的吞吐收口改动、重建部署并重启/新开 Run，在真实部署实例上跑通 83-CWI Go 项目的完整闭环（Goal/DoD → 实现 → 独立验证 → 失败修复 → 逐项验收 → 正式 Result，满足 `SD-001` 启动前置条件）。
- **P0-2（待实盘观察）**：观察 83-CWI 全程 `Facts.EvidenceApplicabilityObservations` 单体规模（每条 ~11.8 KB 含完整 `CurrentDependencies.Entries`）。去重空 generation 后若 83-CWI 全程仍增长至数千上万条（~100 MB 量级），需评估在 SM-2 内用内容寻址/共享快照引用进一步压缩重复不变的 `CurrentDependencies` 条目或优化跨焦点重观测粒度。

### P1：结构复杂度与维护成本债务（架构重构评估主靶点）
- **P1-1（核心契约与编排器内部臃肿）**：`workorchruntimecontract`（83.9k 行）与 `orchestrator`（60.9k 行）承担了 61% 核心体的绝大部分重量——`owner.go`（3,811 行，6 把生命周期/恢复/停止/静止/单飞锁）、`runtime_state.go`（2,038 行）、`runtime_semantic_contract.go`（4,557 行）耦合密集，单次合同调整往往需跨多层文件与参考测试镜像（`*_reference_test.go`）联动修改。
- **P1-2（应用层与投影胶水过厚）**：`workorchd`（63.4k 行 / 723 生产文件）和 12 个 `workorch*contract` 包间存在大量同构 DTO 投影与跨边界转换样板。
- **P1-3（单进程内多单元/Hub 协议过重）**：22 个框架单元 + 300+ EventHub Topics（含跨 6 组件的 Workspace 两阶段 Tombstone 删除协议、`kernel/system` 启动胶水、4 个静态目录 Block 与 `decision`/`approval`/`governance` 拆分），增大了新流程接线与生命周期停机编排的心智负担。
- **P1-4（巨型仓储文件与全局杂项残余）**：`file.go`(5,905)、`memory.go`(5,170)、`workspace_scoped_repositories.go`(4,709) 高度膨胀，且 `.workorch-data/system/` 仍残留部分全局索引、souls、mcp_registry 与事件水位状态，尚未 100% 收敛至按 Workspace 彻底隔离的删除边界。
- **P1-5（测试套件总耗时过长）**：460,358 行测试中 `orchestrator/biz` 与 `biz/runtime` 在 `-race` 下逼近 10 分钟默认超时（含部分重复的全量重放测试），拉长修改-验证反馈周期。

### P2：明确延期的产品扩展项
- **P2-1（`SD-001` 多语言支持）**：在 Go 83-CWI 真实部署完整闭环验收通过前继续延期；届时仅在 Shell owner 内按语言/runner adapter 扩展，不新增状态机或框架 Block。
- **P2-2（受限专项能力）**：CL-07 受保护验证实现版本更替等默认关闭能力，按需在 Go 基线稳固后独立准入。

---

## 6. 重新评估重构方案时的前置拍板清单

在起草或批准新版简化/重构方案前，必须先明确以下 **5 个架构拍板问题** 并校验 **4 条现行红线**：

### 5 个待拍板问题
1. **框架通信红线是否修订**：WorkOrch 是否明确长期定位为单进程服务，并正式修订 [AGENTS.md](file:///home/fedquery/codespace/agentSuite/workorch/AGENTS.md) 与 `go-multi-module-dev` 规则，允许内部命令/查询放弃 EventHub `Send` 改走 Go 编译期窄接口（仅保留 `<=20` 个提交后事实 Topic 给审计与 UI 投影）？若不修订，则任何“去 EventHub 改 Port 直连”的方案直接违规。
2. **节奏优先级选择**：是**先完成 83-CWI Go 实盘端到端闭环与部署证据留存，再做有数据支撑的渐进式结构瘦身**，还是现在中断 83-CWI 收口直接进入全仓结构改造？
3. **重构着力点聚焦哪里**：重构重点是优先“合外围 7.4% 的小单元”，还是优先解构占 **61% 代码量** 的 `workorchruntimecontract` / `orchestrator` / `workorchd` / `workspace`（例如拆分 `owner.go` 与 `file.go`、合并重复前置/后置全图重验入口、简化 `workorchd` 映射胶水）？
4. **核心正确性机制的等价替代设计**：若要重构 `Execution`/`Orchestrator`，新状态机如何明确等价承接现网已证明不可或缺的 **C0–C5 缓存布局、`providerSubmitted`/unknown 崩溃防重入结算、`OwnerRevisionSet` 跨 CWI 失效重开、`input_semantics` 审查/修订、`run.replacement` 显式代际替换及三 ACK 停机一致性**？（不得用简单字段结构隐式删功能。）
5. **物理存储与 Workspace 删除瘦身范围**：结合现网已按 `<ws_id>/runs/<run_id>/run.json` 分目录的实际布局，如何安全移除 `.workorch-data/system/` 中的残余跨 Workspace 全局依赖与 6 组件 Tombstone 协议，同时保证 `memory` 仓储与运行期并发静止门禁（`quiescence`）在 `CancelRun` / 并发驱动时不竞态？

### 4 条当前 `AGENTS.md` 硬红线（除非用户显式修宪，否则不可违背）
1. **长任务不设累计轮数封顶**：禁止引入 `MaxRoundsPerCWI`、`TotalTransitions` 等基于累计执行次数的停机阈值（须用无进展检测 + 真实资源预算代替）。
2. **单一当前合同**：不新增版本开关、双格式并存或历史状态自动迁移兼容代码。
3. **Core 保持业务中立**：不在 `orchestrator` / `execution` 核心状态机内硬编码软件开发流程、`git`/`shell`/`file` 专用步骤或领域术语。
4. **全链路数据保真**：不主动添加脱敏清洗、关键字掩码、静默截断或以摘要替代原件。
