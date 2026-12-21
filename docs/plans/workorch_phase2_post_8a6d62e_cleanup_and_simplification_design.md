# WorkOrch 第二阶段（Post-`8a6d62e`）深度瘦身、残余快照契约退役与工具链拆桥详细设计说明书

* **Status**: `archived`（已完成 `Phase N1 ~ N4` 全部四笔本地提交并封板归档；**不构成** Runtime 规范权威，现行系统规范仍以 `docs/00-core/overview.md`、`docs/00-core/runtime-stage-contract.md`、各组件 `readme.md` 及四大强类型契约包为准）

* **Type**: `implementation-plan`

* **Document Version**: `v2.1`（基于 `HEAD = 8a6d62e` 全仓二次实证扫描及对抗式复核定稿，并于 2026-12-21 完成收口归档）

* **Last Verified**: `2026-12-21`

* **前置完成基线**: 第一轮 `Phase S0 ~ S4`（`ad995d9` ～ `8a6d62e`）已完成 `838` 个文件收口、净减 `17,948` 行代码、压减 `304` 个生产 `.go` 文件（当前非 vendor 生产文件 `1,833` 个 / `435,746` 行，测试文件 `1,802` 个 / `482,943` 行；`16` 个框架单元，`expectedProductionTopicCount = 249 <= 250`，`0` 个孤儿 Topic）。

* **建议仓内归档路径**: `docs/plans/workorch_phase2_post_8a6d62e_cleanup_and_simplification_design.md`（独立于第一阶段 `workorch_post_rt001_cleanup_and_simplification_design.md` 归档，第一轮结项账本归入第 1.1 节）

## 1. 第一轮结项复盘、第二轮暴露根因与总体减重总账本

### 1.1 第一轮（`Phase S0 ~ S4`）结项基线与二次暴露根因

第一轮清理成功拆除了 8 套零生产写入的底层仓储（`Step`、`RuntimeCheckpoint`、`ToolCall`、`Patch`、`ValidationResult`、`CoverageWorkItem`、`MCPServer`、`MCPCapability`）、下线了 5 条旧 HTTP 分页子路由，并将 `workorchd` 从 `724` 个文件压减至 `436` 个、将 `blocks/shell/biz` 34 个 Go 文件迁入 `toolchain/golang/`。

但在对 `HEAD = 8a6d62e49e59c9bc54b3033d153fb787b7b19f49` 执行二次跨包符号、DTO 数据源流向与测试桥接拓扑扫描后，暴露出四类**第一轮底层拆除后才浮出水面的深层结构性冗余**：

1. **级联暴露的新死代码与 `appservice` 三层套娃入口（`WithSession` / `WithBackend` / `FromEnv`）**：第一轮删除旧路由和旧处理器后，全仓新暴露出 **`2` 个 100% 零引用纯死生产文件**（`cli/readline.go` 202 行、`governance/biz/approval_query_commands.go` 42 行）、**`3` 个仅旧单测调用的规格编译孤岛文件**，以及 **`176` 个新暴露的零引用函数**——其中 `workorchd/biz/appservice` 存在 **`30` 个零引用 `*FromEnv` 包装函数**，外加 **`88` 个 `*WithBackend` 函数**（含会话构造器；全部生产零外部调用，仅服务于 `server/legacy_*_test.go`、`http_test.go:5385,5448` 及早期 `appservice/*_test.go`）。

2. **快照契约中 13 个“100% 恒空”的 Step 时代幽灵字段与 `readmodelprojection` 24 文件空转管线**：第一轮仅切除了 6 张空仓储和 5 条独立分页路由，但在 `readmodelprojection/run_snapshot.go:30-31` 中，`baseRunSnapshotFromModels(input, nil, nil)` 与 `applyRunSnapshotDerivedReadModels(&ret, input, nil, observedItems)` 固定传入 `stepViews = nil`（且 `projection_readmodel_views.go:656-751` 仅在切片非空时做分页截断重投影，无任何从 `EventRecords` 回填路径）。这导致 `RunSnapshot` / `WorkspaceSnapshot` / `RunObservability` 中的 **`Step`、`Steps`、`ToolCalls`、`Patches`、`ValidationResults`、`RuntimeCheckpoints` 以及完全由 `stepViews` 二级派生的 `TaskDecompositions`、`TaskPlans`、`ExecutionSections`、`GitOperations`、`WebSources`、`LLMContextBudgets`、`LLMContextBudgetSummary` 共 13 个字段在生产环境永远为 `nil`/空切片**，却仍在 `workorchprojectioncontract`、`readmodelprojection`（24 个文件）、Web Console、TUI 及 Run/Workspace 两条 `task-decompositions` 恒空读链中维持数千行投影、深拷贝与序列化代码，甚至导致 `scripts/verify-real-weather-query.sh:377-430` 因断言旧 `steps`/`toolCalls`/`runtimeCheckpoints` 而存在实盘门禁断裂隐患。

3. **`blocks/shell` 遗留的 700 行 `F_* / C_*` 测试反模式桥接层**：第一轮 `Commit 5` 为兼容留在 `blocks/shell/biz` 根包的 65 个业务单测（含桥接文件共 66 个 `*_test.go`），在生产包 `toolchain/golang/bridge_exports.go`（352 行）中导出了 **`138` 个独立桥接符号（`94` 个 `F_*` 函数变量 + `44` 个 `C_*` 常量）**（配对根包 `toolchain_golang_bridge_test.go` 348 行），污染了 `golang` 工具链子包的公共 API 边界。

4. **`workorchd/pkg/observed` 内存合成伪事件兼容层及其上游 `runtimecore.eventCollector` 旁路**：在 `Eventstream` 已成为正式不可变审计源后，`runtimecore/runtime_helpers.go:81-135` 仍在每次启动 Session 时订阅 `TopicEventStreamRecordAppended` 并将内存副本喂给 `workorchd/pkg/observed`（4 个生产文件 / 492 行 + 672 行测试）合成 `ObservedView` 伪事件，仅作为 `len(snapshot.EventRecords) == 0` 时的历史回退分支。

### 1.2 第二轮（`Phase N1 ~ Phase N4`）实证核对减重总账本

本轮四个切片在不触碰任何活跃 EventHub Topic（保持 `220` 个 Topic 常量声明 / `249` 条注册生产契约零增删）与 `16` 单元拓扑的前提下，预计可再净删 **约 `6,500 ~ 9,500+` 行生产及过时测试代码**、再压减 **`65 ~ 90` 个生产 `.go` 文件**：

| 阶段切片 | 核心清理与简化目标 | 实证核对基数（基于 `8a6d62e`） | 预计减重 / 架构收益 | 外部契约影响 |
| --- | --- | --- | --- | --- |
| **Phase N1** | 级联暴露纯死文件、176 个新死函数、旧规格孤岛与失效门禁脚本修复 | `2` 个纯死文件、`3` 个仅单测规格文件、`176` 个零引用函数（含 `30` 个 `*FromEnv` + `5` 个旧 HTTP query 辅助）、`verify-real-weather-query.sh` | 净删 `~2,000+` 行死代码（并可借 `go mod tidy` 清理 `golang.org/x/term` 直接依赖）；修复 `make verify-real-weather` 实盘脚本断言失步 | 零外部 API 变化 |
| **Phase N2** | `workorchd` 应用入口单轨化（废除 `88` 个 `*WithBackend` 包装与 9 个零引用 `legacy_*_test.go`，重构在役 `legacy_session_test.go`） | `88` 个 `*WithBackend` 定义、`9` 个零外部引用 `legacy_*_test.go`（`1,192` 行）+ `1` 个需重构的 `legacy_session_test.go`（`155` 行） | 净删 `~1,800+` 行套娃包装与旧测试桩，`appservice` 统一收敛为单一 `*WithSession` 契约 | 零外部 HTTP/CLI 变化 |
| **Phase N3** | 彻底退役快照契约中 13 个恒空 Step 时代字段、Run/Workspace `task-decompositions` 读链、`pkg/observed` 与 `runtimecore.eventCollector` | `workorchprojectioncontract` 旧 DTO 文件、`readmodelprojection` 24 个消费文件、`pkg/observed`（`1,164` 行）+ `eventCollector` 旁路、Web/TUI/CLI 空读分支 | 净删 `~3,200 ~ 4,800+` 行空转投影、克隆生成代码与前端死分支；消除每次 Session 启动的冗余 EventHub 订阅 | 移除恒空的 `task-decompositions` 子路由与恒空 JSON 字段 |
| **Phase N4** | 拆除 `blocks/shell` 700 行 `bridge_exports.go` 测试桥接层（`SD-001` 洁净准入） | `20` 个纯 Go 单测直迁 `toolchain/golang/`、`34` 个混合单测解耦、`bridge_exports.go`（`352` 行 / `138` 符号）+ `toolchain_golang_bridge_test.go`（`348` 行）删除 | 净删 `700` 行桥接胶水，`toolchain/golang` 仅暴露纯净 `toolchain.Adapter` 接口 | 零外部 API 变化 |

### 1.3 本轮必须严守的七条保护红线

1. **严守第一轮全部七条红线不变**：保持 `16` 单元、`expectedProductionTopicCount = 249`、`ArtifactContinuationRepository` / `EvidenceRecordRepository` 在役状态、`current_json.go` / `runtime_semantic_snapshot_wire.go` / `runtime_failure_taxonomy.go` / `keys.go` 完好、`StableRuntimeFeedbackHash` 零改动、`AGENTS.md` 与 `CLAUDE.md` 字节级同步。

2. **区分“Step 时代恒空投影字段”与“现行 `AcceptanceProjection` / `RuntimeAudit` 权威展示字段”**：Phase N3 仅清理已证实生产恒为 `nil` 的 13 个旧字段；**严禁触碰** `Acceptance`（`AcceptanceProjection` / `RuntimeAudit`）、`ConvergenceStatus`、`CoverageSummary`、`GapBaseline`、`AuthorityDiagnostics`、`DisplayOutcome`、`RunHeartbeat`、`ArtifactContinuations`、`LLMUsageTraces`、`LLMUsageSummary`、`MemoryRecallTraces`、`Results`、`Artifacts`、`Decisions`、`Approvals`、`EventRecords` 等由真实 Owner 数据驱动的活跃快照字段。

3. **保留或同步更新全部边界与专项门禁脚本锁定的测试锚点**：
   * `scripts/verify-boundary-contract.sh:5701` 锁定 `TestBatchResolveApprovalsWithBackendAcceptsExactResponseLossDuplicate`；
   * `scripts/verify-auto-governance-ticket-approval.sh:24`、`scripts/verify-skillhub-workspace-execution.sh:23`、`scripts/verify-workspace-file-diff-patch.sh:36` 通过 `-run` 正则锁定对应 `*WithBackend` 单测函数名；Phase N2 将测试内部切为 `*WithSession` 时，**保留原 `Test*` 函数名（或同提交联动更新上述 4 处脚本正则）**，严禁门禁空跑（`testing: warning: no tests to run`）；
   * **`scripts/verify-workspace-file-diff-patch.sh:38-40` 锁定 `internal/services/workorch/service/cli/run_test.go:14` 的 `TestPatchesForRunFiltersWorkspaceSnapshotPatches`**：Phase N3 移除 `WorkspaceSnapshot.Patches` 时，必须同提交同步改造该单测与脚本 L38–40（改验 `Acceptance` / `Artifacts` 下的 patch 证据），防止 `make verify-workspace-file-diff-patch` 红灯；
   * **`scripts/test_verify_execution_activation.py:88-89` 抽取并单测 `verify-real-weather-query.sh` 中的 `validate_activation_command_response` 函数**：Phase N1 改造天气脚本断言段时，必须保持该函数签名与失败退出语义完好。

4. **严禁通过扩张生产接口面来“假拆桥”**：Phase N4 拆分第 C 组 34 个混合单测时，**严禁向 `toolchain.Adapter`、`toolchain.Host` 或 `toolchain/golang/exports.go`（144 行）新增任何生产零调用的测试专用导出方法**，防止把 `bridge_exports.go` 换个马甲继续污染 `toolchain` 接口边界。

5. **保留跨包复用的契约校验与转发门禁**：`workorchruntimecontract/runtime_convergence_source_ledgers.go` 被 `orchestrator/biz/runtime/aggregate_semantic_continuation_test.go:34,37` 跨包复用，保持不动；`activationcore/runtime_focus_compiler.go` 若移除必须同步把 `verify-boundary-contract.sh:4272,4282` 迁往 `internal/pkg/bootstrapcompiler/`。

6. **保留物理删除兜底文件名常量**：`internal/pkg/workorchrepo/workspace_scoped_repositories.go:58-64,413-418` 中的 `workspaceScopedToolCallFile` 等字符串常量用于老数据目录 `purge` 时的幂等 `os.RemoveAll` 兜底，仅可将未在 `L413` 列表出现的孤立常量并入清理列表，严禁移除物理目录清理逻辑。

7. **前端改动必跑确定性哈希门禁**：任何涉及 `web/workorch-console/src/` 的精简必须执行 `make console-build` 刷新 `web/consoleassets/.console-source-sha256`，确保 `verify-boundary-contract.sh` 新增的前端资产新鲜度门禁一次通过。

## 2. Phase N1：级联暴露死代码清扫、旧规格孤岛收口与实盘脚本对齐

本阶段聚焦第一轮提交合入后新暴露出的零风险死代码，并修复一处第一轮退役旧表后遗留的实盘验证脚本失步问题。

### 2.1 物理删除 `2` 个新暴露的 100% 零引用纯死生产文件（N1.1）

1. **`internal/services/workorch/service/cli/readline.go`（202 行）**：早期 CLI 自研原始终端行编辑器（`type readline`、`newReadline`、`ReadLine`、`readLineRaw` 等），自交互主入口全面切换至 BubbleTea TUI 后全仓 **0 生产引用、0 测试引用**，且为全仓唯一直接引用 `golang.org/x/term` 的文件；直接 `git rm` 并执行 `go mod tidy` 核对依赖精简。

2. **`internal/modules/kernel/governance/biz/approval_query_commands.go`（42 行）**：第一轮删除 `executeListApprovals*Command` 后，该文件仅剩未导出辅助函数 `pageApprovals`（L11），全仓 **0 调用**，直接 `git rm`。

### 2.2 清理第一轮级联暴露的 `176` 个零引用死函数（N1.2）

按模块批量清除第一轮代码删除后失去唯一调用者的孤立函数（提交前以 `golangci-lint run --disable-all -E unused` 全仓复验）：

1. **`workorchd/biz/appservice` 零引用 `*FromEnv` 家族（30 个导出死函数）**：
   * `approval_service.go`：`ApproveApprovalFromEnv`、`RejectApprovalFromEnv`、`BatchResolveApprovalsFromEnv`、`ReadApprovalFromEnv`、`ListApprovalsFromEnv`；
   * `decision_service.go`：`ResolveDecisionFromEnv`、`BatchResolveDecisionsFromEnv`、`ReadDecisionFromEnv`、`ListDecisionsFromEnv`；
   * `definition_service.go`：`DefineDoDFromEnv`、`UpdateDoDFromEnv`、`DefineGoalFromEnv`、`UpdateGoalFromEnv`；
   * `read_model_*_entrypoints.go`：`ListEventRecordsFromEnv`、`ReadRunObservabilityFromEnv`、`ReadRunTaskProgressFromEnv`、`ReadRunContextBundleFromEnv`、`ReadRunTaskDecompositionsFromEnv`、`ReadRunSnapshotFromEnv`、`ReadRunStatusFromEnv`、`ReadWorkspaceSnapshotFromEnv`、`ReadWorkspaceTaskProgressFromEnv`、`ReadWorkspaceContextBundleFromEnv`、`ReadWorkspaceTaskDecompositionsFromEnv`；
   * `run_read_service.go` & `workspace_service.go`：`ReadRunFromEnv`、`ListRunsFromEnv`、`ReadWorkspaceFromEnv`、`ListWorkspacesFromEnv`、`CreateWorkspaceFromEnv`、`DeleteWorkspaceFromEnv`；
   * 连带删除 `session_helpers.go:60` 失去全部调用者的 `withEnvSession`、`runtime_session.go:61` 的 `NewRuntimeSessionFromEnv`（同步将 `runtime_session_test.go:266` 唯一旧单测迁移或移除）、`runtimecore/session_runtime.go:56` 的 `NewSessionFromEnv` 及 `bootstrap/assembly.go:10` 的 `NewFromEnv`。

2. **`workorchd/service/server` 第一轮路由下线残留（9 个死函数）**：
   * `http_query_helpers.go:58-75`：删除第一轮下线 5 条旧路由后遗留的 `stepQueryFromRequest`、`toolCallQueryFromRequest`、`runtimeCheckpointQueryFromRequest`、`patchQueryFromRequest`、`validationResultQueryFromRequest` 及同包其余 4 个零引用辅助。

3. **存储、契约包、内核与客户端其余新暴露死函数（`~130` 个）**：
   * `repository/memory/memory.go:253,2365,2369` & `internal/pkg/repository/entity_clone.go`：删除第一轮移除 `MCPServerRepository` / `MCPCapabilityRepository` 后遗留的 `workspaceFromScopedKey`、`cloneMCPServer`、`cloneMCPCapability` 以及已确认仅被前者调用的 `CloneMCPServer` / `CloneMCPCapability`；
   * `repository/file/file.go`：删除 `decodeResultPersistence`（L95）、`repositorySequenceScopedDir`（L1606）、`repositorySequenceScopeRoot`（L1610）、`repositoryMetadataDirByID`（L1618）、`writeOptionalMapFile`（L3323）；
   * `workorchruntimecontract/`：删除 `CloneCoverageWorkItem`、`IsActive`（`coverage_work_item.go:33,45`）、`SameProviderInferenceSelection`、`committedRuntimeDispatchPreSealLineage`、`RuntimeOwnerInventoryAdmissibilityWithinBudget` 等 11 个零引用函数；
   * `runtimeprojection/projection.go`：删除第一轮清理 `runtime_activation.go` 转发桩后暴露出的 `RuntimeValidationFailureRepairConvergenceHasExactShape`、`RuntimeValidationFailureRepairRouteHasExactShape`、`RuntimeObjectSliceExact`、`RuntimeStringListHasExactShape`、`RuntimeCoverageEvidenceRequirements`；
   * `workorchd/biz/appservice/{activationcore,runtimecore,contextregistrycore,governanceports,localizationcore,ownerreadports}`：删除 `SkillContexts`、`CloneContextValue`、`CompactFailedOutput`、`CompactArtifactRefs`、`CompactTargetSnapshots`、`CompactMemoryIDs`、`ContextIDs`、`StringSliceFromAny`、`ContainsString`、`CloneContextMap`、`ReadMCPServerByOwnerCommand`、`ReadMCPCapabilityByOwnerCommand`、`CreatedRunSummary`、`StepCompletionSummary` 等 20 个零引用函数；
   * `kernel/workspace/{biz,pkg/models}`、`blocks/run/{biz,pkg/models}`、`blocks/shell/biz/toolchain`、`workorchclient`、`services/workorch/{biz/agent,service/tui}`：删除 `FetchWorkspaceRuntimeView`、`slashCommandMatches`、`renderInspectTimeline`、`mergePatchInfo`、`mergeArtifactContinuationInfo`、`completedInfo`、`webSourceLabels` 等新暴露死函数。

### 2.3 收口 `3` 个“仅旧单测调用”的规格编译孤岛文件（N1.3）

1. **`internal/modules/application/workorchd/biz/definition_specification_persisted.go`（122 行）**：其中导出的 `(*Biz).CompilePersistedDefinitionSpecification`（L17）全仓 **0 调用**（现行创作规格流已走 `authoring` 会话准入链），文件内 `completePersistedSpecificationDocument` 仅被同目录 `definition_specification_persisted_test.go` 自测调用。连同该孤岛单测一并物理删除。

2. **`workorchd/biz/appservice/activationports/definition_specification_prepare.go`（61 行）**：`PrepareDefinitionSpecification` 生产 **0 调用**，仅被 `activationports/definition_specification_prepare_test.go` 与 `kernel/workspace/biz/definition_specification_test.go` 作为测试夹具构造器调用——将其迁为测试辅助函数或删除冗余重复单测。

3. **`workorchd/biz/appservice/activationports/runtime_profile_input.go`（22 行）**：该文件内部 3 个未导出函数（`validateRuntimeProfileInputShape`、`runtimeProfileFields`、`validateRuntimeProfileObject`）仅是对 **`internal/pkg/runtimeprofiledecode`**（`ValidateInputShape`、`Fields`、`ValidateObject`）的薄包装，且全仓仅被同目录 `runtime_profile_decoder_contract_test.go` 与 `runtime_profile_input_test.go` 调用。删除该生产文件并将两份测试断言直接对准 **`internal/pkg/runtimeprofiledecode`**。

### 2.4 修复实盘与辅助脚本对已退役字段的滞后断言（N1.4）

1. **`scripts/verify-real-weather-query.sh`（L377–430，阻断 `make verify-real-weather` / `make verify-mvp`）**：当前脚本仍要求 `snapshot.steps` 含 `mcp/tool_call`、`snapshot.toolCalls` 非空、`snapshot.validationResults` 非空、`snapshot.runtimeCheckpoints` 非空——在第一轮 Phase S3 退役空表后必然恒败。将其对齐到 `scripts/loadtest-governed-workspace-concurrency.py:1007-1024` 已验证的现行权威路径：直接从 `snapshot.acceptance.operations` 与 `snapshot.acceptance.audit.acceptedEvidence` 校验 `mcp/tool_call`（`weather.current` / `Open-Meteo`）已封存回执与形式化 `Result`。**注意保持文件内 `validate_activation_command_response` 函数不变**，确保 `scripts/test_verify_execution_activation.py:88-89` 持续绿灯。

2. **清理 4 个全仓零引用的历史孤儿脚本**：已实证确认 Makefile、CI workflow 与文档均零引用，物理删除 `scripts/pre-commit.sh`、`scripts/verify-codex-like-prompt-interactions.sh`、`scripts/verify-llm-cache-aware-request-log.sh`、`scripts/verify-workspace-memory-decision-recall.sh`；同步更新 `scripts/verify_lsp_bridge_prd_acceptance_link.py:104`（移除对已废除 `Orchestrator ValidationResult DTOs` 的必填数组要求，并同步确认配对单测 `test_verify_lsp_bridge_prd_acceptance_link.py` 通过）。

## 3. Phase N2：`workorchd` 应用入口单轨化（废除 `88` 个 `*WithBackend` 包装与 9 个旧桩文件）

### 3.1 现状问题：`WithSession` / `WithBackend` 双轨并存与 `legacy_*_test.go` 分层耦合

生产环境下，`workorchd` HTTP Server 与 CLI 命令分发器均复用持久化的 Hub-scoped `*runtimecore.Session`，**只调用 `*WithSession` 方法族**。然而 `workorchd/biz/appservice/*.go` 仍定义了 **`88` 个 `*WithBackend` 函数**（含 `NewRuntimeSessionWithBackend`、`newRuntimeSessionWithBackend`、`NewSessionWithBackend` 等会话构造器；全部生产零外部调用，仅包内 4 处自调用）。这套每次调用都临时新建并销毁整套 Bootstrap Runtime 的慢路径之所以存活，原因清晰分为两层：

1. **`service/server/` 目录下 9 个零外部引用桩文件（`1,192` 行）**：`legacy_http_defaults_test.go`（327 行）与 8 个 `legacy_server_operations_*_test.go`（865 行）中定义的全部 `default*` 与 `newDefaultApplicationOperations` 辅助，在非 legacy 文件中均为 **0 引用**，仅被同目录 `legacy_session_test.go:36` 内部调用。
2. **仍在役的测试底座与直接调用点**：`service/server/legacy_session_test.go`（155 行）中的 `newSessionBackedTestHTTPServerWithError`、`newSessionBackedTestServerState`、`configureSessionBackedTestOperations`、`clearTestRuntimeSession`、`testRuntimeSession` 被 `http_test.go:218, 231, 240, 762, 2313` 与 `eventhub_test_helpers_test.go:156, 164, 168` 共 8 处直接依赖；此外 **`http_test.go:5385, 5448`** 直接调用了 `appservice.NewRuntimeSessionWithBackend("file", dataRoot)`。

### 3.2 三步单轨化改造方案

1. **第一步：重构 `service/server/legacy_session_test.go` 并物理删除其余 9 个零引用 `legacy_*_test.go`（`1,192` 行）**：
   * 将 `legacy_session_test.go:36` 中对 `newDefaultApplicationOperations()` 的调用替换为直接基于共享 `*runtimecore.Session` 构造的精简 `applicationOperations`（可顺带重命名为 `session_test_helpers_test.go`），保持对 `http_test.go` 与 `eventhub_test_helpers_test.go` 的 5 个辅助函数签名兼容；
   * 物理删除失去全部调用者的 `legacy_http_defaults_test.go` 与 8 个 `legacy_server_operations_*_test.go`（共 9 个文件 / `1,192` 行）。

2. **第二步：收口 `http_test.go` 与 `appservice/*_test.go` 的测试会话入口**：
   * 在 `appservice/test_helpers_test.go` 提供统一的测试辅助 `mustNewTestSession(t, backend, dataRoot)`，并将 `http_test.go:5385, 5448` 对 `appservice.NewRuntimeSessionWithBackend` 的直接调用切换至纯 Session 构造器（或 `appservice.NewRuntimeSession`）；
   * 将 `appservice/*_test.go` 中其余 `*WithBackend` 调用平滑切至 `*WithSession`。

3. **第三步：批量下线 `appservice` 中全部 `88` 个 `*WithBackend` 函数及 `withBackendSession`**：
   * 从 `approval_service.go`、`decision_service.go`、`definition_service.go`、`workspace_service.go`、`mcp_service.go`、`memory_service.go`、`skill_soul_service.go`、`artifact_content_service.go`、`read_model_*_entrypoints.go`、`run_read_service.go`、`runtime_session.go` 等文件中统一移除全部 `*WithBackend` 定义及 `session_helpers.go:51` 的 `withBackendSession`；
   * **门禁锚点保护**：保留 `TestBatchResolveApprovalsWithBackendAcceptsExactResponseLossDuplicate`、`TestReadDecisionWithBackendIncludesAutoGovernanceSummary`、`TestReadApprovalWithBackendIncludesAutoGovernanceSummary`、`TestListSkillsWithBackendIncludes*`、`TestReadRunSnapshotWithBackendReturnsExecutionEvidence` 等被 `scripts/verify-*.sh` `-run` 正则锁定的测试函数名（或同提交同步更新 4 处脚本正则）。

## 4. Phase N3：彻底退役快照契约中 13 个恒空 Step 时代字段、`pkg/observed` 与 `eventCollector` 旁路

本阶段完成第一轮 Phase S3 未触及的“投影契约层、内存旁路采集层与二级派生层”彻底脱胎换骨。

### 4.1 实证依据：13 个生产 100% 恒空的快照字段链

源码追踪 `internal/modules/application/workorchd/biz/appservice/readmodelprojection/run_snapshot.go:30-31` 与 `projection_readmodel_views.go:656-751` 证实：

* `baseRunSnapshotFromModels(input, nil, nil)` 固定传入 `stepViews = nil, currentStep = nil`；
* `applyRunSnapshotDerivedReadModels(&ret, input, nil, observedItems)` 固定传入 `stepViews = nil`；
* `projection_readmodel_views.go:656-751` 中的 `projectRunSnapshotPatchViews`、`projectRunSnapshotRuntimeDetails`、`projectRunSnapshotStepDetails`、`projectRunSnapshotValidationViews` 仅在对应切片长度 `> 0` 时做分页截断重投影，**不存在任何从 `EventRecords` 或 `Acceptance` 回填的路径**。因此以下 **13 个快照字段在生产运行期不存在任何非空赋值路径**：
  1. 直接空字段（6 个）：`Step`（`*StepView`）、`Steps`（`[]StepView`）、`ToolCalls`（`[]ToolCall`）、`Patches`（`[]Patch`）、`ValidationResults`（`[]ValidationResult`）、`RuntimeCheckpoints`（`[]RuntimeCheckpoint`）；
  2. 仅由 `stepViews` 二级派生的恒空字段（7 个）：`TaskDecompositions`（`mapTaskDecompositions` 在 `len(snapshot.Steps) == 0` 时恒返回 `nil`）、`TaskPlans`（依赖 `TaskDecompositions` 恒为 `nil`）、`ExecutionSections`（`mapExecutionSections` 在 `len(snapshot.TaskDecompositions) == 0` 时恒返回 `nil`）、`GitOperations`（`mapGitOperationTraces(nil)` 恒为 `nil`）、`WebSources`（`mapWebSourceTraces(nil)` 恒为 `nil`）、`LLMContextBudgets`（`mapLLMContextBudgetTraces(nil)` 恒为 `nil`）与 `LLMContextBudgetSummary`（恒零结构体；真实 Token 消耗已由 `EventRecords` 驱动的 `LLMUsageTraces` / `LLMUsageSummary` 权威承载）。

### 4.2 全链路同步清理范围

1. **`workorchprojectioncontract` 契约瘦身与代码重生成**：
   * 从 `snapshot.go`、`workspace_snapshot.go`、`observability.go`、`snapshot_clone.go` 中移除上述 13 个恒空字段（以及 `Observed []ObservedView`）；
   * 物理删除不再被任何活跃契约引用的 DTO 定义文件：`presenter_view.go`（`StepView`、`ObservedView`）、`task.go`（`TaskDecomposition`、`TaskPlan`）、`execution_section.go`（`ExecutionSection`）、`web_git_trace.go`（`GitOperationTrace`、`WebSourceTrace`），裁剪 `execution_artifacts.go`（移除 `ToolCall`、`Patch`、`ValidationResult`、`RuntimeCheckpoint`，仅保留活跃的 `Artifact` 与 `ArtifactContinuation`）与 `llm_observability.go`（移除 `LLMContextBudget*`，保留活跃的 `LLMUsageTrace` / `LLMUsageSummary`）；
   * 运行 `go run ./scripts/generate-runtime-value-ops.go` 重新生成 `projection_value_ops_generated.go`（预计单文件缩减 `~1,000+` 行克隆/相等性生成代码），并同步清理 `scripts/verify-boundary-contract.sh:3398-3434,3609,3703` 中对已删除结构体名的防重复扫描词条。

2. **`workorchd/pkg/observed` 整包与上游 `runtimecore.eventCollector` 内存旁路一并退役**：
   * 物理删除 `internal/modules/application/workorchd/pkg/observed/` 整包（`1,164` 行）；
   * 同步拆除其唯一上游生产者：**`runtimecore/runtime_helpers.go:12, 81-135`** 中的 `eventCollector` / `newEventCollector` / `PublishedEventRecords` / `Close`、**`runtimecore/session_runtime.go:191`** 的 `collector: newEventCollector(commandHub)` 挂接、**`readmodelports/run_snapshot.go:54`** 与 **`readmodelprojection/run_snapshot.go:28, 79`** 的 `PublishedEvents` 传递链，以及 `runtimecore/event_collector_test.go`（同步核对并收口 `runtime_assembly_test.go:83`）；
   * `readmodelprojection/projection_readmodel_views.go:888-941` 的 `runtimeTimeline` 统一仅消费真实持久化的 `snapshot.EventRecords` 与 `snapshot.MemoryRecallTraces`；
   * 在 `readmodelprojection/` 中删除纯为上述 13 个空字段服务的投影逻辑（包括 `activity_projector.go`、`closure_git_trace_projection.go`、`llm_context_budget_trace_projection.go`、`repair_task_plan_projection.go`、`task_plan_state.go`、`step_reference.go`、`snapshot_step_selection.go`，以及 `projection_readmodel_views.go` / `projection_contract_views.go` / `workspace_snapshot_detail.go` 中上千行 `Step`/`Patch`/`TaskPlan`/`ExecutionSection` 死分支），并简化 `RunStatus.StepCount`（`run_status_projection.go:142`）直接取 `TaskProgress.Runtime` 派发计数。

3. **Run / Workspace `task-decompositions` 全链、Web Console、CLI/TUI、门禁脚本与文档同步收口**：
   * **HTTP 路由与端口全链**：下线 `http_run.go:116` 恒返回空数组的 `GET /workspaces/:workspaceId/runs/:runId/task-decompositions` 子路由，同步删除 `application_ports_run.go:106`（`ports.Run.ReadRunTaskDecompositions`）、`read_model_run_derived_entrypoints.go:67`、`readmodelports/run_snapshot_views.go:36`，以及 Workspace 级整条孤岛链 **`read_model_workspace_entrypoints.go:114`（`ReadWorkspaceTaskDecompositionsWithSession`）、`read_model_workspace.go:46`、`readmodelports/workspace_snapshot.go:236`**；同步更新 `docs/50-product-interface/service-read-api.md:39`、`web-console.md:83`、`service-acceptance.md:145` 与 `workorchd/readme.md:206` 中的残留旧名词；
   * **Web Console**：从 `web/workorch-console/src/{api.ts,types.ts,helpers.tsx,pages/WorkspaceDetailPage.tsx}` 清理 `readRunTaskDecompositions`（`api.ts:286`）及 `taskDecompositions`、`taskPlans`、`executionSections`、`steps`、`toolCalls`、`patches`、`validationResults`、`runtimeCheckpoints` 死类型与恒为 `0` 的卡片/回退表达式，执行 `make console-build` 更新 `web/consoleassets/dist/` 内嵌产物与 `.console-source-sha256`；
   * **CLI / TUI / 门禁脚本**：清理 `services/workorch/service/cli/run.go:310`、`service/tui/{model.go,workspace_state.go}`、`biz/agent/agent.go:186` 中读取 `snapshot.Patches` / `WebSources` / `TaskDecompositions` / `TaskPlans` / `LLMContextBudgets` 的空分支，以及 `scripts/observe-workorch-runtime-closure.sh:766-768,884` 的空字典输出；**同提交改造 `internal/services/workorch/service/cli/run_test.go:14`（`TestPatchesForRunFiltersWorkspaceSnapshotPatches`）与 `scripts/verify-workspace-file-diff-patch.sh:38-40`**，对齐现行 `Acceptance` / `Artifacts` 证据路径。

## 5. Phase N4：拆除 `blocks/shell` 700 行 `F_* / C_*` 测试桥接层（`SD-001` 洁净准入）

### 5.1 现状问题：`toolchain/golang/bridge_exports.go` 对包边界的反向穿透

第一轮 Phase S4 将 34 个 Go 生产文件迁入 `internal/modules/blocks/shell/biz/toolchain/golang/` 后，65 个业务单元测试仍留在父包 `internal/modules/blocks/shell/biz/`（连同桥接文件共 `66` 个 `*_test.go`）。为使这批测试通过编译，代码库引入了 `toolchain/golang/bridge_exports.go`（352 行，导出 **`138` 个独立桥接符号：`94` 个 `F_*` 函数变量 + `44` 个 `C_*` 常量**）和 `biz/toolchain_golang_bridge_test.go`（348 行反向别名映射）。源码核对显示 `toolchain/golang` 仅依赖 `toolchain` 接口包（对 `blocks/shell/biz` 零反向依赖），65 个业务单测可精确划分为三组：

* **第 A 组（11 个平台单测）**：`0` 桥接引用，纯测试 `blocks/shell/biz` 平台能力；
* **第 B 组（20 个纯 Go 工具链单测）**：引用了桥接符号，但对 `blocks/shell/biz` 根包未导出符号引用为 **`0`**；
* **第 C 组（34 个混合单测）**：既通过桥接测试 Go 细节，又访问了 `blocks/shell/biz` 的少量未导出平台辅助（主要是 `executeShellProjectConjunction`、`executeShellProjectScope`、`resolveManagedValidationRecipe`、`resolveRuntimeValidationRecipeDeclarations`、`runtimeAdmissibilityObservation`、`openShellProjectRawStore`、`prepareManagedValidationSandbox`）。

### 5.2 三步无损拆桥方案

1. **第一步：直迁第 B 组 `20` 个纯 Go 单元测试进入 `blocks/shell/biz/toolchain/golang/`**：
   * 将 `native_check_diagnostic_test.go`、`prospective_target_constraint_test.go`、`shell_failure_diagnostics_test.go`、`source_obligation_test.go`、`validation_assertion_{feedback,sources}_test.go`、`validation_check_failure_test.go`、`validation_failure_attribution_test.go`、`validation_input_{maintenance,protection,repair,structure,version}_test.go`、`validation_observation_test.go`、`validation_reconciliation_batch_test.go`、`validation_{reference,stdio}_grader_test.go`、`validation_workspace_behavior_test.go`、`owner_reconciliation_test.go`、`runtime_reconciliation_carryover_test.go` 直接 `git mv` 至 `blocks/shell/biz/toolchain/golang/`（改为 `package golang`），直接访问包内原生符号；
   * 同步将 **`scripts/verify-boundary-contract.sh:5319,5335`** 中 `prospective_target_constraint_test.go` 的路径锚点更新至 `blocks/shell/biz/toolchain/golang/prospective_target_constraint_test.go`（注：**`L5336-5337`** 锁定的是留在根包的 `prospective_satisfaction_test.go`，无需改动；`internal/modules/contract_inventory_test.go:261` 使用 `filepath.WalkDir` 递归扫描 `internal/`，保持 `Test*` 函数名不变即自动闭环）。

2. **第二步：拆分/下沉第 C 组 `34` 个混合单测（严守零测试接口倒灌红线）**：
   * **硬约束**：迁移与拆分全程**严禁向 `toolchain.Adapter`、`toolchain.Host` 或 `toolchain/golang/exports.go`（144 行）新增任何生产零调用的测试专用导出方法**；
   * 对主要验证 Go 四阶段合取、AST 输入合同、Go 模块闭包与竞态拆分的 26 个单测（`validation_project_*_test.go`、`validation_input_{conjunction,contract_violation,package,readiness,review,supplement}_test.go`、`validation_native_channel_test.go`、`validation_process_behavior_test.go`、`validation_timing_detection_test.go` 等），改由现行 `golang.Adapter` 的正式生产契约方法与轻量 `toolchain.Host` 测试桩驱动并迁入 `package golang`；
   * 对强依赖 `blocks/shell/biz` 未导出平台编排器（`executeShellProjectConjunction`、`openShellProjectRawStore` 等）且验证 Owner 级门禁与失败目标容量的 8 个集成单测（`owner_freshness_test.go`、`owner_failure_target_test.go`、`failure_target_capacity_test.go`、`prospective_satisfaction_test.go`、`sealed_operation_test.go`、`shell_runtime_isolation_test.go`、`shell_validation_preflight_test.go`、`validation_raw_output_query_test.go`），留在 `blocks/shell/biz` 根包并通过 `Owner` EventHub 命令或现行 `toolchain.Adapter` 公开协议断言，消除对 `F_*` 私有实现函数的跨包窥探。

3. **第三步：物理删除 `700` 行桥接文件并收紧门禁**：
   * `git rm` 删除 `internal/modules/blocks/shell/biz/toolchain/golang/bridge_exports.go`（352 行）与 `internal/modules/blocks/shell/biz/toolchain_golang_bridge_test.go`（348 行）；
   * 在 `scripts/verify-boundary-contract.sh` 增加一行防回退断言：禁止 `blocks/shell/biz/toolchain/*/` 出现 `bridge_exports.go` 或 `^(func|var|const) (F|C)_` 测试穿透导出符号，确保后续 `P2 / SD-001` 接入第二语言（如 Python/Rust/Node）时遵循同等洁净的 `toolchain.Adapter` 边界。

## 6. 实施提交序列与阶段准出验收门禁

延续第一轮“小步快跑、每提交全绿可独立回滚”的工程纪律，按 **4 个独立提交批次（Commit 6 ～ Commit 9）** 串行推进，并在最后一笔提交将本规划文档封板归档：

| 提交批次 | 建议 Commit 标题 | 核心包含阶段 | 必过验收门禁命令 |
| --- | --- | --- | --- |
| **Commit 6** | `refactor: prune cascade-exposed dead code and align weather verification script` | **Phase N1** | `make fmt-check`、`make vet`、`make verify-boundary-contract`、`python3 -m unittest scripts/test_verify_execution_activation.py`、`go test -count=1 ./...` |
| **Commit 7** | `refactor(workorchd): standardize session-backed appservice entrypoints and retire WithBackend wrappers` | **Phase N2** | `make verify-boundary-contract`、`go test -race -count=1 ./internal/modules/application/workorchd/...`、`make verify-auto-governance-ticket-approval`、`make verify-skillhub` |
| **Commit 8** | `refactor(projection): retire nil step-era snapshot fields, task-decompositions chain, and pkg/observed` | **Phase N3** | `go run ./scripts/generate-runtime-value-ops.go` 无脏 diff、`make console-test`、`make console-build`、`make verify-boundary-contract`、`make verify-workspace-file-diff-patch`、`make test`、`make verify-ci-mvp-file` |
| **Commit 9** | `refactor(shell): colocate go toolchain tests, remove bridge_exports, and archive cleanup plan` | **Phase N4** + 规划封板 | `make release-check`、`make build`、`./scripts/verify-workorch-managed-full.sh` 全套门禁绿灯（同步将 `docs/plans/` 本说明书切换为 `archived` 或按仓规清理） |

## 7. 实际落地总账本（Commit 6 ～ Commit 9）

第二阶段（Post-`8a6d62e`）已按 **4 个独立本地提交批次** 全部完成（未执行 `git push`），完整落地账本如下：

| 批次 | Commit | 实际变更统计 | 核心落地与校正记录 | 门禁验证结果 |
| --- | --- | --- | --- | --- |
| **Commit 6 (Phase N1)** | `1bb184de7` | `54 files, +75 / -2,014` | 清理 39 个零引用函数、`*FromEnv` 包装、4 个孤立脚本、`cli/readline.go`、`governance/biz/approval_query_commands.go`、`definition_specification_persisted*` 与 `activationports/{definition_specification_prepare*,runtime_profile_input.go}`；`go mod tidy` 移除直接依赖 `golang.org/x/term`；对齐 `scripts/verify-real-weather-query.sh` 与 `scripts/verify_lsp_bridge_prd_acceptance_link.py` | 规划阶段门禁全绿 |
| **Commit 7 (Phase N2)** | `5500fe157` | `44 files, +237 / -1,165` | 移除 81 个 `*WithBackend` 包装、`withBackendSession` 及 `runtimecore.NewSessionWithBackend*`；**计数校正**：实际删除 `2` 个空桩文件（`legacy_http_defaults_test.go`、`legacy_server_operations_defaults_test.go`），并将 `8` 个仍在役的 `*WithSession` fixture 文件重命名收敛（`legacy_session_test.go` + 7 个 `legacy_server_operations_*_test.go` -> `session_test_*`），而非规划初稿所写“9 个全删”；保留脚本锁定的 6 个 `Test*WithBackend*` 测试锚点名 | `workorchd/... -race`、`verify-boundary-contract`、`verify-auto-governance-ticket-approval`、`verify-skillhub` 全绿 |
| **Commit 8 (Phase N3)** | `f6b2b9609` | `151 files, +636 / -8,669` | 移除 `workorchprojectioncontract` 中 13 个恒空 Step 时代字段及 `Observed`/`LatestCheckpoint`，删除 `presenter_view.go`、`task.go`、`execution_section.go`、`web_git_trace.go` 并重新生成值操作代码；删除 `workorchd/pkg/observed/` 与 `runtimecore.eventCollector`；精简 `readmodelprojection/`（保留 `taskProgressRecovery` 与 `repairEscalationProjection` 修复并恢复相关活跃辅助）；下线 `task-decompositions` 路由/端口/指标链；清理 CLI/TUI/Web Console 空分支并重建内嵌 `web/consoleassets/dist/` 与 `.console-source-sha256`；更新 `scripts/` 断言与 interface 文档 | 3 个 `generate-runtime-value-ops.go -closure -check`、`fmt-check`、`vet`、38/38 python unittests、`console-test` (60/60 + 252/252)、`console-build`、`verify-workspace-file-diff-patch`、`verify-boundary-contract`、`verify-ci-mvp-file`、`go test -count=1 -timeout 20m ./...` 全绿 |
| **Commit 9 (Phase N4)** | `f995b2913` | `67 files, +3,457 / -2,986` | 采用 **Option 2（洁净 Owner/Host vs Go 内部单测分层）**：**零改动** `toolchain/contract.go` 与 `toolchain/golang/exports.go`（零测试专用导出）；完成 `14` 个纯 Go 测试文件直迁、`14` 个拆分单测文件与 `1` 个 `test_fixtures_test.go` 辅助文件迁入 `internal/modules/blocks/shell/biz/toolchain/golang/`（使用轻量 `newTestGoHost()` 与 `memoryTestRawStore`）；保留平台/EventHub/Sandbox/RawStore/Policy 集成测试在 `blocks/shell/biz/`（复用 `test_golang_helpers_test.go`）；`git rm` 删除 `bridge_exports.go` 与 `toolchain_golang_bridge_test.go`；`Test*` 总数由 `HEAD` 的 `332` 增至 `341`（`Missing: []`，新增拆分后的聚焦单元/沙盒测试）；在 `scripts/verify-boundary-contract.sh` 固化禁止 `bridge_exports.go` 及 `F_/C_/V_` 符号的防回退守卫；同步更新 `internal/modules/blocks/shell/readme.md` 与 `docs/plans/README.md` 并封板归档本规划文档 | `blocks/shell/...`、`fmt-check`、`vet`、`verify-boundary-contract`、`make build`、`verify-ci-mvp-file`（含串行 `go test -p=1 -timeout=15m -count=1 ./...`）与全部红线检查（16 单元 / 249 Topic / 0 孤儿 / 0 `type X = Y` 别名 / `AGENTS.md == CLAUDE.md` / `docs/validation-reports` 未跟踪）全部通过 |

*Commit 6 ～ Commit 9 合计变更 **`293 files changed, +4,404 / -14,833`**（净减 **`10,429` 行**），第二阶段 `Phase N1 ~ N4` 圆满收口归档（评审后补充的轻量收口提交仅涉及单测断言收紧、死函数 `memoryRefIDs` 移除与本账本回填）。*
