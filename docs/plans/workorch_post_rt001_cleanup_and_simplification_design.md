# WorkOrch 实盘验收通过后全仓代码清理与架构简化详细设计说明书

* **Status**: `active`（唯一现行清理与简化实施规划，**不构成** Runtime 规范权威；现行系统规范仍以 `docs/00-core/overview.md`、`docs/00-core/runtime-stage-contract.md`、各组件 `readme.md` 及四大强类型契约包为准）
* **Type**: `implementation-plan`
* **Document Version**: `v1.1`（基于 `34ea86269` 逐行源码对抗评审修订合并定稿版）
* **Last Verified**: `2026-12-20`
* **核验代码基线**: `master` 分支 `HEAD = 34ea86269e319e8ad8cd8a412fd63d7fe65448bb`（第 `1,512` 次提交，`ci #324` 全绿；`16` 个框架单元，`4` 个领域契约包，生产 EventHub Topics `249 <= 250`）
* **立项前提确认**: 最新主干代码（`34ea86269`）已完成测试 Workspace 的完整 Goal 与 DoD 覆盖验证闭环，满足解除实盘前代码冻结、转入结构性减重与全仓文档治理的准入条件。
* **建议仓内归档路径**: `docs/plans/workorch_post_rt001_cleanup_and_simplification_design.md`

## 1. 背景定性、总体减重账本与设计红线

### 1.1 立项背景与问题根源

在 `ac727088` ～ `34ea86269` 的架构简化与长程实盘攻坚周期中，WorkOrch 先后完成了三次关键范式迁移：

1. **执行与验收模型聚合化**：废除了早期基于 `Step`、`Checkpoint`、`Patch`、`ToolCall`、`ValidationResult` 与独立 `CoverageWorkItem` 旁路表的分散状态模型，全面收敛至 `blocks/run` 不透明 CAS 持久化的单一 `RuntimeStateRecord` 聚合根与能力 Owner 密封回执（`RuntimeOperationReceipt`）；
2. **跨模块读取双轨化**：将 UI / CLI / HTTP 展示型读取从 Track A EventHub 命令迁移至 Track B Hub-scoped 深拷贝 `*ReadView` 接口，并将标准持久化表切流至 `CodecStore` 与内容寻址 `blobs/` 分块存储；
3. **编译与契约职责下沉**：将启动输入编译、规格投影、Skill 选择与 MCP 整快照注册表（`MCPRegistryRepository`）下沉至 `internal/pkg/*` 与 `blocks/catalog`。

由于前期严格执行“实盘冲线优先、不中途做大面积清扫”的冻结策略，上述三次迁移在全仓 `2,138` 个非生成生产 `.go` 文件（`445,833` 行生产代码）与 `165` 个 Markdown 文档中沉淀了大量**零引用的原地转发桩、仅剩旧单测自测的废弃入口壳、文件仓储双缓存类型分支、未接线的半成品参数、8 套生产零写入僵尸仓储管道，以及 9 份已完成历史使命的过渡规划与数十份 `Last Verified` 滞后文档**。本方案遵循 `AGENTS.md`《单一当前合同，不维护历史版本》与《唯一权威、唯一规则实现与唯一操作链》，在零破坏运行时契约的前提下一次性彻底清偿。

### 1.2 全仓实证核对减重总账本（v1.1 校准版）

经对全仓 `3,953` 个 `.go` 文件（剔除 `vendor/`、`node_modules/` 与 `web/consoleassets/`）进行 Go 符号/接口隐式实现核验、边界脚本锚点核对，以及对全仓 `165` 份 `.md` 文档进行状态与日期普查，确立五个分阶段实施切片（`Phase S0 ~ Phase S4`），累计可安全净删 **约 `9,000 ~ 13,000+` 行生产及配套冗余测试代码**、压减 **`240+` 个碎片化生产文件**、清理 **`9` 份历史规划文档**并刷新 **`40+` 份滞后规范与组件文档**：

| 阶段切片 | 核心清理与简化范围 | 实证核对基数（v1.1 校准） | 预计减重 / 收益 | 外部契约影响 |
| --- | --- | --- | --- | --- |
| **Phase S0** | 实盘核销、全仓文档大清理与 `Last Verified` / `249` Topic 系统刷新 | 物理清理 `9` 份历史计划；刷新 `4` 份根/总览、`10+` 份架构/接口/能力规范、`17` 份组件 `readme.md`、`6` 份核心规范 | 收拢为唯一现行计划，消除全仓文档失步与旧日期漂移 | 零运行时改动 |
| **Phase S1** | 零引用纯死文件、零引用死函数、仅单测废弃入口壳与重复 `cloneMap` 清理 | **`15`** 个纯死文件（已排除 3 个活跃常量/接口文件）、`~308` 个死函数、**`22`** 个仅单测文件（已排除 LLM 线编码器） | 净删 `~4,000+` 行生产代码及对应过时单测 | 零外部 API 变化 |
| **Phase S2** | `Run` 文件缓存持锁单轨化、悬空分支清理、`http_run_cache` Epoch 隔离与 `git --batch` 简化 | `file` 仓储 `6` 处双分支、`shell` 悬空 `shared`、`git/ssh` 伪 `Redacted`、`git` 串行子进程与两段预检 | 净删 `~400` 行高危状态分支，修复 P1 缓存竞态，Git 图采集提速 `20x+` | 零外部 API 变化 |
| **Phase S3** | 八套“零生产写入”僵尸仓储管道、`readmodelprojection` 下游 7 文件与旧 Step 展示面全链路退役 | `8` 个 `Repository` 接口生产写入均为 `0`；同步裁剪 `readmodelprojection` 7 个消费文件与 5 条恒空子路由 | 净删 `~5,000 ~ 8,000+` 行跨层空转代码，每次快照加载减少 `6` 个空锁并发任务 | 清理恒空旧调试子路由/页签（同步更新前端与接口文档） |
| **Phase S4** | `workorchd/biz/appservice` 微型透传文件归并与 `blocks/shell` 34 个 Go 耦合文件内聚化 | 全仓 `416` 个 `<=35` 行微型文件；`blocks/shell/biz` `34 / 55` 个 Go 耦合生产文件 | 压减 `workorchd` `~200+` 个碎片文件；为 `SD-001` 建立清晰语言工具链边界 | 零新增 Topic，保持 `16` 单元 |

### 1.3 不可触碰的七条架构保护红线（经实证排除项）

执行任何清理动作时必须严格遵守以下经源码逐行验证的保护边界：

1. **保持 `16` 单元拓扑与 `249 <= 250` 活跃 EventHub Topic 零误删**：全量扫描 `internal/modules/*/pkg/events` 全部 `249` 个 `Topic*` 常量确认，**`0` 个 Topic 属于无生产发送端或无接收端的孤儿 Topic**；所有清理维持 `+0` 新 Topic。
2. **严禁误删仍在服役的 `ArtifactContinuationRepository` 与 `EvidenceRecordRepository`**：
   * `ArtifactContinuationRepository` 在 `orchestrator/biz/candidate_content_internal_event.go:217,232` 与 `runtime_candidate_request_content.go:82` 承担 SM-3 候选流分块与完整文档持久化（`3` 处生产写入）；
   * `EvidenceRecordRepository` 在 `orchestrator/biz/governance_evidence_command.go:87,181` 承担决策工单与审批决议不可变取证（`2` 处生产写入）。
3. **严禁误删 Go 接口隐式实现文件与活跃常量表（v1.1 评审新增红线）**：
   * `internal/modules/blocks/run/pkg/models/current_json.go` 承载 `(*Run).UnmarshalJSON` 与 `(*ReplacementIntent).UnmarshalJSON` 的 `DisallowUnknownFields()` 严格反序列化防线；
   * `internal/modules/blocks/llm/biz/runtime_semantic_snapshot_wire.go` 承载活跃生产类型 `runtimeSemanticWorkProjection` 的 `MarshalJSON` / `UnmarshalJSON`，负责将正文与观测元数据分离排序以维持 LLM Prompt 的 **KV-Cache 前缀复用**；
   * `internal/pkg/workorchruntimecontract/runtime_failure_taxonomy.go` 承载全仓 19 个核心 `FailureClass*` 常量，`internal/services/workorch/service/tui/keys.go` 承载全部活跃 TUI 键位常量。以上 4 个文件**严禁整文件删除**。
4. **高内聚状态机与防重入核心文件禁止机械拆分或控制流重写**：`orchestrator/biz/lease_recovery_manager.go`、`run_drive_gate.go`、`runtime/aggregate_invariant.go` 仅允许定点移除已证实 `0` 引用的孤立死函数，严禁做拆文件或弱化 `fail-closed` 断言。
5. **守护跨部署持久化哈希与历史终态 Run 可读性**：`workorchruntimecontract/runtime_feedback.go:259,330` 参与 `StableRuntimeFeedbackHash` 计算（由 `runtime_feedback_hash_reference_test.go:41` 锁定），严禁修改核心摘要派生逻辑；保持 `ValidateRuntimeDispatchHistoryForState` 终态历史 Run 跨部署加载能力不变。
6. **保护现行受管配置目录、双份代理规约与稳定事件 Owner ID**：`$DATA_DIR/system/mcp-endpoints` 为现行受管运行期目录；`blocks/decision`、`blocks/approval`、`blocks/workspace` 为稳定事件 Owner 标识；根目录 `AGENTS.md` 与 `CLAUDE.md`（均为 244 行且内容完全一致）为不同代理工具入口，必须保持同步、严禁删除其一。
7. **严守 `contract_inventory_test.go` 与 `scripts/verify-boundary-contract.sh` 锚点闭环**：删除或迁移任何代码/单测前，必须同步检查 16 份组件 `readme.md` 的 `Test*` 映射与 `verify-boundary-contract.sh` 源码 `grep` 锚点。

## 2. Phase S0：实盘闭环核销与全仓文档系统清理及刷新

经全仓 `165` 份 `.md` 文件逐一扫描（剔除 `internal/pkg/workorchdefaults/defaults/souls/**/*.md` 内置提示词与 `blocks/catalog/biz/testdata/*.md` 测试夹具后共 `121` 份工程文档），按“物理清理 / 实质修订 / 复核刷新”三类一次性收口。

### 2.1 实盘证据归档与根目录/总览文档刷新（4 份）

1. **三分法归档核验**：确认实盘原始诊断与回执保留在 `.workorch-data/validation/`，非敏感指标索引保存在 `docs/validation-reports/`，执行 `git ls-files -- docs/validation-reports` 确保输出为空，并清理 `/tmp/workorch-validation/`。
2. **根目录与总览 4 份文档更新**：
   * `README.md`（L5, L34）：将 `248 typed topics` 修正为 `249 typed topics`（对齐 `internal/pkg/events/event_message_contract_test.go:130`），刷新 `Last Verified: 2026-12-20`；
   * `TODO.md`（L5, L14, L20, L22, L33–36）：勾选 `P0 / RT-001` 实盘闭环完成项及 `P2 / SD-001` Go 基线前置核验项；将 L22 `335 -> 248 Topics` 校准为 `335 -> 249 Topics`；同步清理 L20 中指向即将删除的历史计划文档链接，刷新 `Last Verified: 2026-12-20`；
   * `docs/01-overview/current-state.md` 与 `docs/01-overview/component-documentation-alignment.md`（当前 `2026-12-06`）：同步刷新实盘闭环状态、`249` Topic 基线与 `Last Verified: 2026-12-20`。

### 2.2 全仓历史/过渡计划文档物理清理（9 份删除 + 1 份索引收口）

经核查，`scripts/verify-boundary-contract.sh` 对下列 9 份历史文档 **0 引用**（仅 `TODO.md:20` 有 2 条可同步更新的链接）。遵循 `docs/README.md:95`（“旧 Git 历史可用于审计追溯，不再保留历史过渡记录”）与 `docs/plans/README.md` 既有清理惯例，直接执行 `git rm` 物理清理以下 **9 份已完成历史使命的文档**：

| 待清理文件路径 | 行数 | 当前状态 / 清理理由 |
| --- | --- | --- |
| `docs/workorch_architecture_simplification_design.md` | 688 | 无 `Status` 头；P1 早期 v2.1 草案，已落地并被 `v3.1` 替代 |
| `docs/plans/workorch_simplification_next_stage_closure_design.md` | 188 | 无 `Status` 头；含旧 `248` Topic 口径，Slice C0~C3 已于 `8679153a` 全量合入 |
| `docs/plans/current-status-and-remaining-items-20261205.md` | 129 | `Status: active-reference`（`2026-12-05`）；基于 `f7e63437` 的过时现状快照 |
| `docs/plans/workorch_final_delivery_and_ci_closure_design.md` | 166 | 无 `Status` 头；含旧 `248` Topic 口径，实盘验收已完成 |
| `docs/plans/workorch_post_3eda767_closure_plan.md` | 126 | 无 `Status` 头；含旧 `248` Topic 口径，未完项已全部吸收进本 `v1.1` 方案 |
| `docs/plans/workorch_harness_hardening_and_closure_design.md` | 129 | 仍标 `active` 且含旧 `248` Topic；Phase H1 已合入且实盘已签收 |
| `docs/plans/workorch_loop_resilience_and_closure_design.md` | 101 | 仍标 `active` 且含旧 `248` Topic；Phase 1~3 已合入且实盘已签收 |
| `docs/plans/workorch_loop_regression_and_closure_design.md` | 128 | 仍标 `active`；run-022 回归收口已全部合入主干 |
| `docs/plans/workorch_restart_verified_carryover_design.md` | 85 | `Status: approved-plan`；carryover 与 git closure 已于 `ec3c078` / `5b53224` 合入 |

同步收口 `docs/plans/README.md`：移除上述 9 条旧记录与过时的 `248` 描述，仅登记本说明书（`workorch_post_rt001_cleanup_and_simplification_design.md`，`v1.1`）为当前唯一 `active` 执行计划，刷新 `Last Verified: 2026-12-20`。

### 2.3 架构、产品接口、能力规范与组件 `readme.md` 分批刷新清单

1. **Phase S0 立即刷新的规范与滞后组件合同**：
   * `docs/30-module-architecture/storage-readmodel.md`（`2026-12-09`）：严守该文档 L11“repository layout/encoding 是 owner implementation detail”边界，**不向其中复制 `2 KiB` / `16 KiB` / 读写深度等编码常量**（保持指向 `internal/modules/blocks/run/readme.md` 的单权威链接），仅刷新 `Last Verified: 2026-12-20`；
   * `docs/40-profiles-capabilities/runtime-capabilities/builtin-git-tool.md`（滞后至 `2026-08-16`）：补齐 `git/commit-object-snapshot/v1`、`ExistingSnapshot` 洁净工作树校验及 `4 MiB / 1,024` 对象预算契约，刷新至 `2026-12-20`；
   * `docs/40-profiles-capabilities/software-dev/{code-agent,goal-coverage-and-dod,verification,overview}.md`（`2026-09-05 ~ 09-10`）：核对 `CompiledValidation` / `CompiledAssessment` 与当前 Go 验收闭环一致后刷新至 `2026-12-20`；
   * `docs/00-core/` 6 份滞后核心规范（`runtime-stage-contract.md`、`runtime/state-machines.md`、`runtime/candidate-and-dispatch.md`、`runtime/semantic-convergence.md`、`runtime/execution-budget.md`、`runtime/verification.md`，当前 `2026-09-03 ~ 09-11`）：对照 `34ea86269` 主干复核无契约漂移后统一刷新 `Last Verified: 2026-12-20`；
   * **8 份日期严重滞后的组件 `readme.md`（`2026-08-30 ~ 2026-09-10`）**：`internal/initiators/workorchruntime/readme.md`、`internal/modules/blocks/{file,git,llm,mcp,shell,ssh,web}/readme.md`，核对四段标准标题与可执行测试引用后刷新至 `2026-12-20`（其余 5 份无代码改动的组件 `blocks/{catalog,eventstream,result}`、`kernel/{governance,workspace}` 一并复核刷新）。
2. **随 Phase S3 / S4 联动修订的接口与架构文档（避免在代码未删前提前改坏规范）**：
   * **Phase S3 同步修订（含实测 `old-http-routes` 残留）**：`docs/50-product-interface/service-read-api.md`（`2026-09-05`）、`docs/50-product-interface/web-console.md`（`2026-08-23`）、`docs/50-product-interface/tui/interaction-contract.md`（`2026-08-25`），移除下线的 `steps` / `runtime-checkpoints` / `tool-calls` / `patches` / `validation-results` 路由与命令说明；同步复核刷新 `docs/50-product-interface/{service-api.md,service-acceptance.md}`、`internal/modules/blocks/run/readme.md`、`internal/modules/kernel/orchestrator/readme.md`、`internal/modules/application/workorchd/readme.md`、`internal/services/workorch/readme.md`；
   * **Phase S4 同步修订**：`docs/30-module-architecture/application-workorchd.md`（滞后至 `2026-08-24`）、`docs/30-module-architecture/repository-structure.md`、`docs/30-module-architecture/block-boundaries.md` 与 `internal/modules/blocks/shell/readme.md`，对齐 `workorchd` 目录扁平化与 `blocks/shell/biz/toolchain/golang/` 内部布局。

## 3. Phase S1：零风险纯死代码、死文件与废弃入口壳大扫除

本阶段严格限定于**零运行时行为变化**的死代码物理清除，预计净删 `~4,000+` 行生产代码。

### 3.1 直接物理删除 `15` 个 100% 零引用纯死生产文件（S1.1，v1.1 校准版）

经排除 Cobra `init()` 命令文件（`cli/{approval,config_cmd,decision,status}.go`）及 `v1.1` 复核救回的 3 个活跃生产文件（`runtime_failure_taxonomy.go`、`current_json.go`、`keys.go`）后，以下 **15 个非生成生产 `.go` 文件**全部声明在全仓生产与测试代码中引用均为 `0`（且 `verify-boundary-contract.sh` 零引用），直接执行 `git rm`：

| 模块归属 | 待删除零引用生产文件路径 | 行数 | 文件内主要废弃符号 |
| --- | --- | --- | --- |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/runtimecore/compressed_context.go` | 125 | `CompressedContextMap`, `progressMilestoneMaps`, `recoveryPlanMap` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/activationcore/context_projection_mcp.go` | 71 | `MCPServerContexts`, `MCPCapabilityContexts` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/runports/definition_validation.go` | 62 | `ValidateRunDefinitions` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/runtimecore/recovery_memory_trace.go` | 55 | `BuildRecoveryMemoryRecallTrace` |
| `workorchd` | `internal/modules/application/workorchd/biz/definition_specification_admission.go` | 48 | `CompileWorkspaceDefinitionSpecification`, `CompileAndAdmitDefinitionSpecification` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/activationcore/result_selection.go` | 45 | `LatestTerminalResultForDefinitions`, `IsTerminalResultState` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/workspacecore/directory_safe_removal.go` | 43 | `SafeRemovalPath` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/activationports/definition_stale.go` | 37 | `ActiveRunDefinitionStale` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/activationcore/context_projection_memory.go` | 35 | `MemoryContexts`, `MemoryProvenance` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/activationcore/run_id.go` | 32 | `ParseNumericRunID`, `FormatNumericRunID` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/ownerreadports/result_pagination.go` | 27 | `maxResultOwnerListPages`, `collectResultOwnerPages` |
| `workorchd` | `internal/modules/application/workorchd/biz/appservice/localizationcore/recovery_text.go` | 26 | `BlockerReason` |
| `services/tui` | `internal/services/workorch/service/tui/alert_view.go` | 61 | `AlertView` |
| `workorchport` | `internal/pkg/workorchport/result_projection.go` | 17 | `projectionPayload`, `projectionPayloads`, `cloneProjectionStrings` |
| `orchestrator` | `internal/modules/kernel/orchestrator/biz/runtime_time.go` | 7 | `runtimeEvidenceTimestamp` |

### 3.2 定点清理活跃文件中的零引用死函数集（S1.2）

在保留同文件活跃生产逻辑与常量/接口方法的前提下，按模块定点清除全仓其余零引用死函数（执行时配合 `golangci-lint run --disable-all -E unused` 或 Go AST 脚本复验）：

1. **`workorchd/biz/appservice/activationports/runtime_activation.go:86-199`（单文件删 32 个死转发函数）**：删除 `runtimeExecutionContractContainsBootstrapArtifactField` 至 `validateRuntimeExecutionLimitsInput` 共 32 个零引用转发辅助，仅保留 `RuntimeActivationContext` 实际调用的 9 个委托或直接内联 `runtimeprojection.*`。
2. **`kernel/governance/biz`（Track B 迁移后遗留旧命令处理器）**：删除 `approval_query_commands.go`（L12, L29, L46）、`ticket_commands.go`（L28, L41, L55）、`decision_resolution_commands.go:47`、`decision_service.go:672`（`PurgeDecisionAggregate`）、`governance_support.go:92`（`tokenSetFromText`）、`owner.go:739`（`isDecisionNotFound`）。
3. **`kernel/orchestrator` 与 `workorchruntimecontract`**：
   * `orchestrator/biz/runtime_mainline.go`：删除 `resumeRuntimeCandidateDocumentSession`（L342）、`handleRuntimeCandidateProviderResponse`（L403）、`handleRuntimeCandidateDocumentOutcome`（L482）；
   * `orchestrator/biz/lease_recovery_manager.go`：删除 `mountScheduledRuntimeDriveLeaseAfterExitPanic`（L771）与 `takePersistedRuntimeDriveLeaseMount`（L1857）；
   * `orchestrator/biz/` 其余零引用函数：`bindGovernanceCommandLane`、`runtimeRunIsTerminal`、`validateAdmissibilityOwnerKinds`、`reconcileRuntimeWorkspace`、`queryRuntimeShellApplicabilityFromAggregate`、`runtimeCandidateOutputTail`、`observeDurableWorkspaceRetirement`、`currentTimestamp`；
   * `orchestrator/biz/runtime/`：`validateRuntimeAggregateEvidenceCommitFact`、`sealedDispatchByID`、`stringIncluded`、`canonicalAssessmentEvidenceWithoutOwnerFactsForCoverage`、`candidateProposalContainsOperation`、`cloneRuntimeAssessmentAdjudication`、`runtimeApplicabilityGenerationPending`、`operationExecutionState`、`validateAfterImage`、`runtimeSemanticCatalogCoversFocusTargets`、`allRuntimeTargetRefsContained`、`completeOrAdvanceDecision`、`hasOwnerGroundedCreationScope`、`buildRuntimeSemanticBindingPreimageInventory`、`addRuntimeSemanticLedgerBindingPreimages`；
   * `workorchruntimecontract/`：删除 `runtime_failure_taxonomy.go:33` 的 **`NormalizeFailureClass`**（保留文件及全部 19 个 `FailureClass*` 常量），以及 `runtimeCandidateManifestBindingRefsMatch`、`normalizedStringSubsetDelta`、`committedRuntimeCandidateSource`、`runtimeCandidateCorrectionDiagnosticReportsFieldAbsence`、`runtimeCandidateOperationPayloadForCandidate`、`cloneRuntimeImplementationWorkPolicy`、`runtimeRepairThenFreshValidationSatisfied`、`sameRuntimeValidationRecipe`、`evidenceRevisionAfter`、`runtimeSemanticVariantIDs`、`stringArraySchema`、`cloneRuntimeStateRawMap`、`snapshotRuntimeCandidateContractManifestFromStored`、`runtimeTerminalMaterialAssertion`、`runtimeTerminalEvidenceRefs`、`runtimeTerminalSnapshotOperationSource`、`SameRuntimeOperationExecutionRecords`、`RuntimeEffectScopesFromStrings`、`CloneCoverageWorkItems`。
4. **存储层、各能力 Block 与 TUI/服务壳**：
   * `repository/file/`：删除 `file.go` 中 `scanEventRecords`、`eventPayloadDir`、`scanEventRecordSegment`、`readResultPersistenceFile`、`deleteMapItem`、`listResults`、`listArtifacts`、`stringFromAny`，`run_inventory_persistence.go:761` 的 `materializeRunInventoryImages`，`run_physical_blobs.go:135` 的 `isJSONObjectKey`，以及 `workorchrepo/workspace_scoped_repositories.go:2441` 的 `rootForRun`；
   * 能力与资源 Blocks：删除 `blocks/file/biz/file_content_helper.go` 的 `unifiedDiffForEdit` / `diffLineStats`、`blocks/llm/biz` 的 `expandRuntimeCandidateSharedFiles` / `changeReviewBodySources`、`blocks/git/biz/git_output_codec.go:185` 的 `truncateString`、`blocks/mcp/biz` 的 `cloneStringEnv` / `EffectiveCapabilities`、`blocks/result/biz/owner.go:96` 的 `replayTerminalNotifications`、`blocks/run/biz` 的 `runtimeActivationMemoryRecallTrace` / `recordExecutionIntentResponse` / `runWorkspaceRetirementFenceToModel`、`blocks/web/biz` 的 `setWebRuntimeIngressInvalid` / `splitCSV` / `boolValue` / `containsString` / `classifyHostIPs`；
   * `workorchd` 与 `services/workorch`：删除 `http_run_cache.go` 中 5 个零引用函数（L72 `requestRunWorkspaceContext`、L387 `cachedRunSnapshotByArtifactURI`、L556 `runIDsFromDecisions`、L564 `runIDsFromApprovals`、L572 `uniqueNonEmptyStrings`）；删除 `workorchd/pkg/eventmapping/cli_{mcp,workspace}.go` 中 5 个零引用 DTO 映射；删除 `services/workorch/service/tui/keys.go` 中的 **`HelpText`**（保留键位常量）及 `tui/{model,view,workspace_state}.go`、`agent/agent.go`、`backends/{helpers,remote}.go` 中零引用辅助。

### 3.3 收敛 `22` 个“仅旧单测调用”的废弃生产入口壳（S1.3，v1.1 校准版）

排除 Cobra 命令文件（`cli/workspace.go`、`cli/agent_cmd.go`）与 `v1.1` 救回的活跃 LLM 线编码器（`blocks/llm/biz/runtime_semantic_snapshot_wire.go`）后，对其余 **22 个仅被 `*_test.go` 调用的生产文件**分类收口：

1. **已被 `internal/pkg/*` 或新链路完全替代、连同旧单测一并删除（16 个文件）**：
   * `workorchd/biz/activation_preparation_skill_selection.go`（155 行）与 `activation_preparation_skillhub.go`（60 行）；
   * `workorchd/pkg/presenter/presenter.go`（95 行）及 `presenter_test.go`；
   * `workorchd/biz/appservice/backend_session_pool.go`（94 行）；
   * `orchestrator/biz/runtime/execution_receipt_projection.go`（60 行）与 `orchestrator/biz/runtime_candidate_request_identity.go`（57 行）；
   * `workorchport/template_defaults.go`（56 行）、`kernel/governance/biz/approval_scope.go`（45 行）、`workorchd/biz/appservice/activationcore/{continuation_compaction.go,trace.go,definition_revision_context.go}`、`activationports/{activation_snapshot.go,runtime_implementation_work_policy.go}`、`contextregistrycore/{payloads.go,payloads_mcp.go,payloads_soul_skill.go}`、`blocks/web/biz/content_bounder.go`。
2. **受边界脚本显式锁定的转发门禁文件（1 个文件，v1.1 新增单列）**：
   * `workorchd/biz/appservice/activationcore/runtime_focus_compiler.go` 及其单测 `TestCompileRuntimeCoverageFocusesPrependsMatchedBootstrapArtifactsInDependencyOrder` 被 **`scripts/verify-boundary-contract.sh:4277,4287`** 显式 `grep` 锁定。删除前须先将对应断言迁至 `internal/pkg/bootstrapcompiler/runtime_focus_compiler_test.go` 并同步更新 `verify-boundary-contract.sh`；若暂不调整边界脚本，则保留该 19 行转发文件。
3. **属于刻意保留的拒绝防线或测试断言构造辅助（5 个文件）**：
   * `workorchd/biz/appservice/cli_typed_definition.go`：核对 `CLICommandDispatcher` 路由表，若生产路由已物理移除对应 topic 则一并删除，否则保持路由绑定；
   * `workorchruntimecontract/runtime_convergence_source_ledgers.go`、`workorchd/biz/appservice/{workspace_setup_draft_service.go,goal_dod_quality_check_service.go}`：下沉为 `*_test.go` 内部 helper，不再暴露为生产 API。

### 3.4 跨包重复 Map / Slice 克隆样板函数去重（S1.4）

删除散落在 `configcore/pointer_helpers.go`、`contextregistrycore/clone_helpers.go`、`contextregistryports/mcp_command_clone_helpers.go`、`workspaceports/clone_helpers.go`、`workorchd/pkg/observed/snapshot_contract.go`、`services/workorch/biz/backends/helpers.go`、`blocks/catalog/biz/mcp_service.go`、`blocks/web/biz/runtime_helpers.go`、`kernel/workspace/biz/template_commands.go` 中重复手写的 `cloneStringMap` / `cloneMap` / `cloneMapSlice`：零引用处直接删除，活跃调用点统一替换为标准库 `maps.Clone` 或 `internal/pkg/common` 共享深拷贝辅助。

## 4. Phase S2：存储/缓存单轨化与核心能力块逻辑简化（协同消除运行期隐患）

本阶段在不改变任何外部接口与持久化 JSON 格式的前提下，消除核心存储与能力块中的双重状态分支、悬空参数及并发/子进程瓶颈。

### 4.1 `internal/pkg/repository/file` 的 `Run` 缓存持锁单轨化与终态 Blob 回收评估（S2.1，v1.1 修正锁设计）

1. **无自死锁、无 TOCTOU 的单轨化实现（净删 `~220` 行高危重复代码）**：
   * **现状根因**：`run_inventory_persistence.go:591` 的 `loadRunInventory` 与 `file.go:2508` 的 `loadRunMapContext` 各自对 `cache.mu` 加锁（`sync.Mutex` 不可重入），且前者初始化为 `runInventoryPhysicalMap`，后者在冷启动时初始化为 `map[common.RunID]run.Run`，迫使 6 个核心函数全部维护双 `switch` 分支。
   * **正确简化实现**：
     1. 抽离持锁内部函数 `ensureRunInventoryLoadedLocked(path string, cache *fileMapCache) (runInventoryPhysicalMap, error)`（要求调用方已持有 `cache.mu.Lock()`），封装 `run_inventory_persistence.go:595-620` 的物理延迟加载与 `compactTerminalRunPhysicalMap` 逻辑；
     2. `loadRunInventory(path)` 与 `loadRunMapContext(ctx, path)` 各自在 `cache.mu.Lock()` 内调用 `ensureRunInventoryLoadedLocked(path, cache)`，彻底杜绝自死锁与 `invalidateMapCache` 并发 TOCTOU；`loadRunMapContext` 随后直接通过 `decodeRunPhysicalImage`（内部 L501/L585 已执行 `validateRunMapIntegrity`，完整保留 `ValidateRunRuntimeBootstrapsRaw` 校验）按需解码返回；
     3. 一次性删除 6 个核心函数中的 `case map[common.RunID]run.Run:` 分支及 `validatePersistedRunGenerationWatermarks`；将仅供单测使用的无参包装 `loadRunMap(path)`（`file.go:2504`）移入 `run_inventory_persistence_test.go`。
2. **终态离线 `blobs/*.blob` 回收按实盘磁盘数据裁决**：若单次完整长程闭环产生的历史淘汰分块总体积 `< 200 MiB`，保持现行“运行期零 GC、随 Workspace `purge` 整目录原子清理”设计；仅当实测达 GiB 级膨胀时，才在不可逆三方终态 ACK 后执行持锁离线清理并调用 `evictRunPhysicalBlobCache(runFilePath)`。

### 4.2 `http_run_cache.go` 精简与失效代际号（Epoch）并发隔离（S2.2）

在清理 `http_run_cache.go` 5 个死函数的同时，修复 `clearRunSnapshotCache`（L435–452）与 `completeRunSnapshotInflight`（L347–368）的在途预热跨失效写回竞态：

1. 在 `serverState`（`server_state.go:42`）新增 `runSnapshotCacheGen uint64`，在 `runSnapshotInflight` 新增 `gen uint64`；
2. `ensureRunSnapshotInflight` 在 `runSnapshotCacheMu` 锁内记录 `current.gen = s.runSnapshotCacheGen`；
3. `clearRunSnapshotCache` 在锁内执行 `s.runSnapshotCacheGen++`；
4. `completeRunSnapshotInflight` 保持 `close(current.done)` 唤醒不变，但**仅当 `current.gen == s.runSnapshotCacheGen` 时**才写入 `cacheEntry.cached` 并置 `hasCache = true`，在 `http_cache_test.go` 补齐 `-race` 回归单测。

### 4.3 `blocks/shell` 悬空分支清理、`blocks/{git,ssh}` 保真对齐与 Git 批量管道简化（S2.3，v1.1 修正预检语义）

1. **移除 `blocks/shell` 未接线的共享前序半成品分支**：移除 `validation_project_conjunction_runner.go:24` 悬空的 `shellProjectSharedStages`、将 `runShellProjectConjunctionShared` 合并回 `runShellProjectConjunction`，同步删除 `validation_project_conjunction.go` 中零调用的 `shellProjectFinalStageArgs`（L300）、`shellProjectFinalStageArgsWithSources`（L315）、`shellProjectExecutionStages`（L381）及 `shell_diagnostic.go:262` 的 `markProtectedBuildInputOverCapacity`、`validation_observation.go:334` 的 `goTestValidationObservation`。
2. **对齐 `blocks/git` 与 `blocks/ssh` 原始诊断保真标志（不动核心哈希契约）**：移除 `blocks/git/biz/owner.go:888` 与 `blocks/ssh/biz/owner.go:287` 的伪 `Redacted = true` 赋值（已核查两块均无单测锁死 `Redacted == true`）；**不动** `workorchruntimecontract/runtime_feedback.go:259` 与 `blocks/run/biz/runtime_state_update_outcome.go:56`。
3. **将 `blocks/git` 对象图采集简化为单进程 `git cat-file --batch` 并采用两段式预算预检**：
   * **批量流式读取**：将 `git_commit_object_graph.go` 中逐对象串行 `fork/exec` 改为 1 个受同一 `ctx` 管控的 `git --no-replace-objects cat-file --batch` 子进程，保留逐对象 SHA-1/SHA-256 哈希独立校验与 `4 MiB` / `1,024` 对象预算扣减；
   * **两段式前置预算预检（修正 `v1.0` 对 `write-tree` 副作用的描述）**：由于 `git write-tree` 会向 `.git/objects/` 写入松散 tree 对象而非绝对零磁盘写入，在 `executeCommit` 执行 `git commit` 之前改为两段式预检——**第一段**先通过完全只读的 `git ls-files --stage -z` + `git cat-file --batch-check` 对去重 blob 数量与总字节数做下界预筛（超限直接**零磁盘写入**返回 `rejected` 回执）；**第二段**仅在通过下界预筛后调用 `git write-tree` 精确核验完整树对象字节与深度预算（明确声明不改动工作树与 `HEAD`，仅在极端临界超限时可能留下不可达松散 tree 对象），彻底消除“先改写 `HEAD`、后因超 4 MiB 陷入 `ExistingSnapshot` 永久超限”的死锁窗口。

## 5. Phase S3：八套“零生产写入”僵尸仓储管道与旧 Step 展示面全链路退役

### 5.1 第一子步（S3.1）：物理移除完全断联的 `MCPServerRepository` 与 `MCPCapabilityRepository`

1. 删除 `internal/pkg/repository/{mcp_server_repository.go,mcp_capability_repository.go}` 及 `repository/file`、`repository/memory`、`workorchrepo`、`initiators/workorchruntime/module.go`、`workorchd/biz/testkit/repositories.go` 中的对应实现与注入；
2. 移除 `repository_contract_test.go` 与 `read_model_service_test.go` 中针对这两张表的空用例，并更新 `scripts/verify-boundary-contract.sh:3593`（保留禁止绕过 `MCPRegistryRepository` 的语义断言）。

### 5.2 第二子步（S3.2）：退役 6 套旧 Step/旁路证据空表及其全链路空转展示面（v1.1 补全下游清单）

针对生产写入严格为 `0` 的 6 套历史遗留表（`StepRepository`、`RuntimeCheckpointRepository`、`ToolCallRepository`、`PatchRepository`、`ValidationResultRepository`、`CoverageWorkItemRepository`）执行单合同同步收口：

1. **存储、Initiator 与工作区删除围栏层**：
   * 删除 `internal/pkg/repository/`、`repository/file/`、`repository/memory/` 与 `workorchrepo/workspace_scoped_repositories.go` 中的 6 套接口与实现；
   * 简化 `orchestrator_evidence_fence*.go`：`OrchestratorEvidenceOwnerRepositories` 仅保留在役的 `EvidenceRecords`、`ArtifactContinuations`、`WorkspaceDeletions`，整块删去 4 套 `fenced*Repository`；
   * 在 `PurgeWorkspaceEvidence` 中移除上述 4 张内存表遍历，同时在物理目录清理时保留对历史残留旧空文件的幂等 `os.RemoveAll` 兜底。
2. **Owner 挂载与 Track B `*ReadView` 接口层**：
   * `blocks/run/biz/{owner.go,read_view.go}` 移除 `m.steps`、`m.checkpoints` 及对应读方法；`kernel/orchestrator/biz/{owner.go,runtime_evidence_repositories.go,read_view.go}` 移除 4 套空表字段及读方法（保留 `ListArtifactContinuationsByRun` 与 `ReadRuntimeValidationOutput`）；清理不再使用的 `kernel/orchestrator/pkg/models/{patch,tool_call,validation_result}.go` 与 `blocks/run/pkg/models/{step,checkpoint}.go`；
   * 同步更新 `internal/pkg/workorchprojectioncontract/read_views.go` 并运行 `go run ./scripts/generate-runtime-value-ops.go`。
3. **`workorchd` 读模型投影（v1.1 补全下游 7 文件清单）、HTTP、Web Console、TUI 与文档清单层**：
   * **`readmodelports` & `ownerreadports`**：从 `run_snapshot_models.go` 删除每次加载快照必跑的 6 个空并发任务及 `selectRunSnapshotViewCompactSteps`，删除 `ownerreadports/{orchestrator_reads.go,run_step_reads.go}`；
   * **`readmodelprojection` 下游 7 个消费者同步收口（v1.1 新增）**：
     * 物理删除或裁剪纯旧表分页/映射文件：`checkpoint_projection_mapping.go`、`coverage_work_items.go`、`evidence_page_projection.go`（移除 `Patches`/`ToolCalls`/`ValidationResults`/`Steps`/`Checkpoints` 分页方法）、`evidence_projector.go`；
     * 改造仍为活跃快照服务的 3 个文件：`closure_trace.go`、`convergence_status.go`（L22 `applyDecisionEligibilityConvergenceStatus`）与 `coverage_summary.go`（L21, L73, L90, L111, L229–230），移除对 `snapshot.Steps` 与 `snapshot.CoverageWorkItems` 空切片的依赖，统一仅消费 `RuntimeStateRecord.Facts.Coverage` 与 `RuntimeAudit.Dispatches`；
   * **HTTP、Web Console 与 CLI/TUI**：下线 `http_run.go` 中 5 个恒空 `:action` 子路由（`steps`、`runtime-checkpoints`、`tool-calls`、`patches`、`validation-results`）；在 `web/workorch-console/src/{api.ts,types.ts,helpers.tsx,pages/WorkspaceDetailPage.tsx}` 移除对应 5 个空页签与请求并执行 `make console-build` 刷新 `web/consoleassets`；在 `services/workorch/service/{cli,tui}` 下线 `/steps`、`/patches` 旧视图；
   * **门禁清单与接口文档**：从 `scripts/state-model-owners.manifest` 移除 L84 `StepState`、L87 `ToolCallState`、L88 `PatchState`、L89 `ValidationResultState`；同步更新第 2.3 节所列的 `docs/50-product-interface/*` 与组件 `readme.md`。

## 6. Phase S4：`workorchd` 微型透传包扁平化与 `blocks/shell` 语言工具链内聚化

### 6.1 归并 `workorchd/biz/appservice` 过度碎片化的微型文件（S4.1）

1. 将 `activationcore`（42 文件）与 `activationports`（33 文件）中仅做 1～3 行原样转发给 `bootstrapcompiler` / `runtimeprojection` 的薄包装内联至实际调用处；
2. 对 `governancecore`（20 文件）、`configcore`（23 文件）、`contextregistrycore`（20 文件）、`readmodelports`（41 文件）及 `appservice` 根包（54 文件）按“单领域单内聚文件（150～350 行）”归并，将 `workorchd` 生产文件数从 `724` 个压减至 `~450` 个以内。

### 6.2 `blocks/shell/biz` 34 个 Go 耦合文件的模块内子包收拢（S4.2，`SD-001` 启动前置，v1.1 修正锚点行号）

1. **`blocks/shell/biz/` 根包仅保留语言中立平台机制**：保留 `owner.go`、`workorch_validation/` 受保护路径门禁、防符号链接逃逸沙盒底座（剥离 `shell_validation_sandbox.go:312` 硬编码 `copyExactRef("go.mod")` 为工具链声明钩子）、有界原始输出存储与对账批处理调度框架；
2. **Go 专属解析与四阶段合取下沉至 `blocks/shell/biz/toolchain/golang/`**：将 AST 入口与结构预检、`shell/go-test-json/v1` 解析、生产包闭包与模块闭包（同时解耦目标包无关 `*_test.go` 中 `os/exec` 对生产源码闭包的污染）以及时延/竞态拆分子阶段整体迁入 `toolchain/golang/`，通过显式协议标识静态分派（未知协议 `fail-closed` 拒绝，不引入动态插件）；
3. **联动更新边界脚本精确锚点与前端资产新鲜度门禁（v1.1 校准）**：
   * 同步更新 `scripts/verify-boundary-contract.sh` 中指向 `blocks/shell/biz` 的实际路径锚点：**`L5240`** 与 **`L5872`**（`shell_runtime_validation.go`），若同步移动测试文件则一并更新 **`L5321, L5337–5339`**（`prospective_target_constraint_test.go` / `prospective_satisfaction_test.go`）；`L5861–5867` 指向 `blocks/shell/pkg/common/common.go`、`L5868` 指向 `owner.go`、`L5891` 为递归 `grep -R`，均保持不动；
   * 在 `verify-boundary-contract.sh` 新增前端构建新鲜度检查，防止修改 `web/workorch-console/src` 后漏跑 `make console-build`；同步刷新第 2.3 节所列的 `docs/30-module-architecture/*` 与 `blocks/shell/readme.md`。

## 7. 实施提交序列与阶段准出验收门禁

严格按 **5 个独立提交批次**串行推进，每批次合并前必须通过对应全套可执行门禁：

| 提交批次 | 建议 Commit 标题 | 核心包含阶段 | 必过验收门禁命令 |
| --- | --- | --- | --- |
| **Commit 1** | `docs: close RT-001 baseline, prune legacy plans, and refresh normative docs` | **Phase S0** | `make verify-boundary-contract`、`go test -count=1 ./internal/modules ./internal/pkg/events/...`、`git ls-files -- docs/validation-reports` 输出为空 |
| **Commit 2** | `refactor: remove unreferenced functions, dead files, and obsolete wrappers` | **Phase S1** | `make fmt-check`、`make vet`、`make verify-boundary-contract`、`go test -count=1 ./...` |
| **Commit 3** | `refactor(storage,git,server): unify run physical cache, epoch-fence http cache, and batch git snapshot reads` | **Phase S2** | `go test -race -count=1 ./internal/pkg/repository/file/... ./internal/modules/application/workorchd/service/server/... ./internal/modules/blocks/git/... ./internal/modules/blocks/shell/...`、`make verify-boundary-contract` |
| **Commit 4** | `refactor: retire zero-writer legacy repositories and empty step-era display surfaces` | **Phase S3** | `go run ./scripts/generate-runtime-value-ops.go` 无脏 diff、`make console-test`、`make console-build`、`make verify-boundary-contract`、`make test`、`make verify-ci-mvp-file` |
| **Commit 5** | `refactor(workorchd,shell): consolidate micro-files and isolate go validation toolchain` | **Phase S4** | `make release-check`、`make build`、`./scripts/verify-workorch-managed-full.sh` 全套门禁绿灯（确认 `16` 单元与 `expectedProductionTopicCount = 249 <= 250` 零突破） |
