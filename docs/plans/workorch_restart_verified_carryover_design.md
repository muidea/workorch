# WorkOrch Restart Verified Predecessor Carryover 设计方案（A1）

Status: approved-plan  
Owner: Runtime / Orchestrator / File / Shell

## 1. 背景与目标

在当前架构中，`restart` 会通过 Run owner 的 replacement 事务创建一个全新 successor Run，并在初始化时将全部 CWI 置为 `open / unbound`。当工作区仅经历终态失败后重启、服务重部署（例如修复了 Orchestrator/LLM 框架缺陷但未修改已完成项的业务目标与证明规格）或局部调整后重启时，前驱 Run 中已完整验收通过的 `CWI-1 ~ CWI-k` 若在磁盘产物未改、规格未变的情况下全部归零重跑，会带来大量无效 LLM 与执行开销。

本方案确立 **A1（规格无冲突 + 依赖闭合 + 能力 owner 实时逐字节指纹核验，零 LLM、零重复测试）** 唯一当前合同：
- 新 Run 激活初始化完成（`StateRevision == 1`）、尚未进入任何 `semantic_plan` 或 LLM 请求前，对紧邻前驱 Run（`Lineage.PredecessorRunID`）中处于 `satisfied / settled` 状态的 CWI 执行一次**纯确定性、零 LLM、纯 owner 实时核验**；
- 仅当**规格与合同精确无冲突**、**前置依赖拓扑完整闭合**且**所有声明的能力 owner 实时确认当前磁盘/验证依赖逐字节一致**时，才通过 **SM-2 单次原子 CAS** 落账为当前 Run 的 `satisfied / settled`，直接恢复对应 Goal/DoD 完成率并将 `Facts.Focus` 推进到首个未完成项；
- 任何规格变化、文件 1 字节漂移、缺失指纹、不支持静默复用的外部能力 owner（如 MCP / 未精确绑定的 Git）或前驱不可读情况，均 **fail-closed 自动退回普通 `open / unbound`**，绝不阻塞新 Run 或伪造验收 credit；
- 不新增任何运行单元，不新增 EventHub topic，不引入版本管理或兼容回退分支。

---

## 2. SM-1 ～ SM-4 状态机职责边界

| 状态机 | 职责边界 | 禁止越界 |
| --- | --- | --- |
| **SM-1（Run owner）** | 维持既有 `restart` replacement 事务与 `Lineage.PredecessorRunID` 记录；通过已有 `runevents.TopicRunCommandGet` 向 Orchestrator 提供前驱 Run 只读快照。 | 不选择复用 CWI，不改写前驱 Run、Result 或新 Run `RuntimeState`。 |
| **SM-2（Orchestrator 权威归约）** | 通过单一 owner-private 内部事件 `RuntimeInternalEventPredecessorCarryoverObserved` 完成资格终裁与原子 CAS 落账：写入 `PredecessorCarryover` 账本、重绑 `CoverageEvidenceBinding`、更新 `Coverage`（`State=satisfied`、`CWIConvergenceState=settled`、`PredecessorCarryover` 证明）、推进 `CompletedFocuses`/`Focus`、刷新 `Facts.ReconciliationContract`、按条件更新 `StateChange` 并执行 `ReduceRuntimeStateWithDirective`。 | 不在 reducer 内发起外部 I/O；不接纳缺少 fresh owner `satisfied` observation 的历史 credit。 |
| **SM-3（候选/封存派发）** | 保持不变。自动从 `Facts.Focus`（首个剩余 `open` CWI）进入 `semantic_plan` / candidate / sealed dispatch，跳过已复用项。 | 不得感知或旁路 carryover 门禁。 |
| **SM-4（驱动/恢复/投影）** | 在 `driveOneRuntimeTransition` 入口（`DefinitionClarification` 之后、`semanticPending` 与常规 reconciliation 之前），仅当 `PredecessorRunID != ""` 且 `StateRevision == 1 && PredecessorCarryover.Phase == ""` 时，执行一次前驱读取与 owner 只读查询并提交 SM-2 事件。负责重复驱动/崩溃恢复幂等收敛。 | 不得自行判定 CWI 达标或越过 SM-2 写入状态。 |

---

## 3. 无冲突门禁与能力 owner 实时逐字节核验规则

### 3.1 顶层与单 CWI 规格无冲突门禁（纯计算）
1. **顶层身份一致**：当前 Run 与前驱 Run 的 `WorkspaceID`、`GoalID`、`DoDID`、`DefinitionRevision`、`StartupInputHash` 必须精确相等。（不要求全局 `OperationContractRevision` 相等，以确保修复/优化部署后未变更规格的 CWI 仍可复用。）
2. **前驱状态门禁**：仅筛选前驱 Run 中满足 `State == satisfied && CWIConvergenceState == settled && CurrentBindingRef != nil` 且当前生效 `HistoricalBehavior == nil` 的普通 CWI。
3. **单 CWI 规格一致（`RuntimeCWIContractParityForCarryover`）**：
   - `RuntimeCoverageItem`：`ID`、`SliceID`、`SourceScope`、`SourceID`、`TargetText`、`SourceObligationChecks`、`HistoricalAcceptance`、`PrerequisiteCoverageWorkItemIDs`、`ReopenDependencies`、`GoalExecutionAssertions` 精确一致；
   - `RuntimeDefinitionFocus`：`AssessmentScope`、`AssessmentID`、`AssessmentText`、`EvidenceDeclarationRef`、`EvidenceRole`、`TargetRole`、`TargetSelector*`、`ProspectiveTarget*`、`Require*`、`ValidationRecipeID`、`RequiredOwnerFacts`、`OwnerFactConvergences`、`VerificationPolicy`、`RequiredEvidenceKinds`、`TargetRefs`、`RequiredCheckRefs`、`MetricConstraints`、`ArtifactRefs`、`AcceptedStepKinds`、`AcceptedOperationVariants`、`RejectedStepKinds`、`ImplementationWorkPolicy`、`ValidationFailureRepairConvergence` 精确一致；
   - `RuntimeAcceptanceSlice`：`ID`、`CompletionPolicy`、`ResultPolicy`、`RequiredEvidenceKinds` 精确一致；
   - 操作目录可用性：前驱 `CoverageEvidenceBinding` 所含全部 `AllowedOperationKinds` 在当前二进制 `RuntimeOperationDescriptorForKind` 中均仍存在；
   - 拓扑前缀初步过滤：所有 `PrerequisiteCoverageWorkItemIDs` 均位于候选集合内的项才进入 owner 实时核验。

### 3.2 能力 owner 实时核验（零新 EventHub Topic）
复用现有 `QueryRuntimeCWIReconciliation` 与 `QueryRuntimeCWIReconciliationBatch`，在 `RuntimeCWIOwnerReconciliationRequest` 中增加可选字段 `CarryoverSourceRunID` 与 `ExpectedFileDigests`：

1. **Shell owner（`blocks/shell`）**：
   - 请求携带 `CarryoverSourceRunID = OriginRunID`、`ValidationSource` 与 `ValidationSourceReceiptHash`；
   - Shell 只读校验 `source.RunID == CarryoverSourceRunID`、`WorkspaceID` 与 `DefinitionRevision` 一致、持久化原 receipt 哈希精确匹配、`Outcome == accepted`、`OwnerRevisionSet` 与 `ApplicabilityDependencies` 成对一致；
   - 实时读取当前工作区磁盘文件重新计算 `shellValidationOwnerDependencies`，与原 `receipt.Evidence.OwnerRevisionSet` 做 `reflect.DeepEqual`；任意 1 字节变化或文件缺失返回 `validation_dependencies_changed`（`unverifiable`）。
2. **File owner（`blocks/file`）**：
   - Candidate 策划阶段从前驱已验收 `EvidenceFact` / `OperationReceipt` 的 `OwnerRevisionSet`（或链路继承的 `PredecessorCarryover.ExpectedFileDigests`）提取逐文件精确 `RuntimeCarryoverFileDigest{Path, SHA256, SizeBytes}`；若 File-owned CWI 无可验证文件摘要则直接跳过（fail-closed）；
   - 请求携带 `ExpectedFileDigests` 时，`file/biz` 在验证目标路径存在的同时，对每个期望文件进行工作区路径边界校验（防路径穿越/符号链接越界）并实时读取计算字节长度与 SHA256，任一缺失或 1 字节差异均返回 `RuntimeCWIReconciliationObservationStale`（`file_content_digest_mismatch`）。
3. **Git / MCP owner**：
   - `Git` 在 `CarryoverSourceRunID != ""` 且无法给出逐字节/精确目标证明时返回 `unverifiable`（`git_carryover_unverifiable`）；
   - `MCP` 保持返回 `unverifiable`，不允许静态复用外部调用行为。

### 3.3 最终依赖闭包收口
按 `Facts.Coverage` 声明顺序与拓扑依赖关系收敛：仅当某 CWI 所声明的**全部 owner**均返回 `satisfied`，且其全部 `PrerequisiteCoverageWorkItemIDs` 也均通过核验进入最终 admitted 集合时，才允许落账复用；其余一律记入 `SkippedItems` 并保持 `open / unbound`。

---

## 4. 关键不变量、多跳连续重启与 Reopen 语义

1. **多跳连续 `restart` 谱系（`OriginRunID` vs `PredecessorRunID`）**：
   - `RuntimePredecessorCarryoverProof` 同时保留 `PredecessorRunID`（紧邻前驱 Run）与 `OriginRunID`（实际产出底层 `ValidationSource` receipt 的原始 Run）。
   - 若 `run-1 -> run-2 -> run-3` 连续重启，从 `run-2` 继承 `run-1` 已落账 CWI 时，`OriginRunID` 仍锚定为 `run-1`，Shell owner 始终对 `run-1` 的不可变原 receipt 做只读核验，同时透传已保存的 `ExpectedFileDigests` 给 File owner。
2. **终态 Result 编译与 Evidence Applicability 门禁**：
   - `DeriveRuntimeTerminalRequirementOutcomesFromState` 识别 `coverage.State == satisfied && coverage.PredecessorCarryover != nil && coverage.PredecessorCarryover.Active`，合法投影为 `RuntimeRequirementSatisfied` 并保留前驱评估引用与本轮 `FreshObservationRef`，不伪造当前 Run 评估派发。
   - `validateRuntimeTerminalEvidenceApplicability` 显式校验证明与 `source.PredecessorCarryover` 落账批次、`CurrentBindingRef` 一致，且后续未发生使之失效的冲突变更。
3. **`StateChange` 账本推进**：
   - 当 `Facts.StateChange.Required == true`、前驱 `Facts.StateChange.Satisfied == true`、且本次通过 A1 核验的 CWI 覆盖 `StateChangeRequirement.CoverageWorkItemIDs`（或全量 CWI 均通过 A1 核验）时，在 `StateChange` 账本记录本次 fresh carryover observation 引用与当前 revision，避免全量复用场景卡死在 `need_state_change`。
4. **后续修改引发 Reopen 与同 Run Reconciliation**：
   - 若新 Run 后续工作区文件变更触发 `applyRuntimeCWIReopen`，将对应 CWI 置回 `open / reopened`、`CurrentBindingRef = nil`，并将 `PredecessorCarryover.Active` 置为 `false`（保留审计原件但撤销生效复用 credit），彻底交回标准主 Loop 重做；
   - 若新 Run 中途中断后触发同 Run `resume` / `workspace_full` reconciliation，`ReconciliationValidationResultSource` 对活跃 carryover CWI 返回其 `PredecessorCarryover.ValidationSource`、`ValidationSourceReceiptHash` 与 `OriginRunID`，继续由 Shell / File owner 按最新磁盘文件核验。
5. **幂等与崩溃恢复**：
   - `PredecessorCarryover.Phase` 一旦 CAS 落账为 `completed`（含 0 复用场景），任何重驱、崩溃恢复、`resume` 均视为幂等完成，不会二次核验或覆盖已推进状态。

---

## 5. 验证与回归矩阵

1. **正例（零 LLM 复用 + 接续完成）**：`CWI-1, CWI-2` 已完成、`CWI-3` 失败后 `restart` → 0 次 LLM 调用直接复用 `CWI-1, CWI-2`，焦点跃迁至 `CWI-3` 并最终 `completed` 编译正式 `Result`。
2. **文件 1 字节漂移退回**：修改 `CWI-1` 关联文件 1 字节后 `restart` → `CWI-1` 与依赖它的 `CWI-2` 均安全退回 `open`。
3. **局部规格/内置 Profile 更新退回**：更新 `CWI-2` recipe/check（以及变化全局 `OperationContractRevision`）后 `restart` → `CWI-1` 成功复用，`CWI-2` 精准退回 `open`。
4. **复用后被后续步骤 Reopen**：`CWI-1` 复用后因 `CWI-2` 修改文件触发 reopen → `PredecessorCarryover.Active` 退休并走完标准重验链路。
5. **全量复用 + `StateChangeRequirement`**：全部 CWI 通过 A1 复用且 `StateChange.Required == true` → 顺利闭合至 `completed`。
6. **多跳传递、幂等与降级容错**：`run-1 -> run-2 -> run-3` 链式传递；CAS 前后崩溃恢复幂等；前驱缺失/无历史达标/MCP 项优雅退化为 0 复用启动。
