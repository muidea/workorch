# Run Stateful Block

Status: active

Type: stateful-block-contract

Last Verified: 2026-12-06

## 功能范围与边界

`blocks/run` 是 Run lifecycle（SM-1）、Workspace run generation/lineage、replacement intent、Step、RuntimeCheckpoint、Workspace retirement fence 的唯一 owner；同时为 Orchestrator-owned Runtime aggregate 提供 opaque `RuntimeStateRecord` 的读与 expected-revision CAS。Run 只持久化 opaque Runtime bytes/ref/revision，不解释 SM-2～SM-4 语义。

生产 `Configure` 只接受完整、同一 construction binding 的 canonical `RunOwnerRepositories`（Runs、Steps、Checkpoints、Workspace purger）和 EventHub。不存在从独立 repositories 拼装 bundle 的生产 fallback；需要聚焦 repository 的测试由 `_test.go` fixture 构造 test-only bundle。

## 组件交互及合同

| 交互方 | typed command/data/result | 边界 |
| --- | --- | --- |
| `blocks/workspace` | `WorkspaceExecutionIntentCommand/Result`；prepare/finalize retirement；Run lifecycle fact/inventory | Workspace 选择已获准执行意图；Run 创建/继续 successor 并独自转换 SM-1。retirement mutation 只接受 Workspace。 |
| `kernel/orchestrator` | governance wait、continuation eligible、terminal delivery facts；Runtime state read/store；recovery/retirement inventory/fact | SM-1 facts和 opaque CAS 只接受 Orchestrator；Run 不检查或修改 Runtime authority。 |
| `kernel/governance` | `ResolveRuntimeDefinitionClarificationByReplacementCommand/Result` | Run 只提交已持久化的 exact replacement binding；Governance 独占 ticket/resolution，返回 fact 经完整校验后才进入 Run-private replacement reducer，不能直接选择 SM-1 target。 |
| `blocks/memory` | `UpsertMemoryRecallTraceCommand/Result` | Run 在 committed creation 后交付 sealed activation memory selection；失败只影响可观测交付，不回滚 Run。 |
| Application/read consumers | Track B `RunReadView`（Get/List Run、Get/List Step、Get RuntimeCheckpoint）与 `execution-response` / `preparation-history` Track A 只读查询 | `RunReadView` 仅向 `application/workorchd` 返回 detached copies；写与精确账本查询保留 typed EventHub。 |
| `blocks/workspace` (fence) | `TopicRunCommandFenceAbortedExecutionIntent` (`/run/workspace-execution/receipt/abort`) | 显式中止/前置拒绝只允许对零已落盘 Run 效果、零已有正回执的请求原子写入 Workspace 级负回执围栏；若已有正回执则原样返回正回执，若已有 Run 效果则 fail closed。 |
| projection consumers | Run lifecycle data topics、`TopicRunContinuationRequested`、`TopicRunRuntimeCommandsReady` | 通知/恢复 handoff，不是另一个 lifecycle owner。 |

`TopicRunCommandRuntimeRecoveryInventory`、Runtime state readiness/read 和 retirement inventory/fact 在 setup 阶段提供给 Orchestrator；常规 query/mutation 在 owner start 后提供。每个 topic 使用 `pkg/events` 中的具体 result，不存在联合 envelope。

### 激活前完整历史只读观察

`/run/startup-preparation/history/query` 使用 `ObserveWorkspacePreparationHistoryCommand/Result`，
仅接受 exact `blocks/workspace` 或 `application/workorchd`。RequestID 是本次观察身份，
不是执行请求。查询在 `workspaceExecutionMu` 内与 fresh restart 同序，锁内只读本 owner；
不激活 pending Run、不恢复 replacement、不补发通知或创建任何 Run/Runtime。

repository 的窄 `RunPreparationHistoryReader` 在单一持久化读取边界内取得 generation head、
全部 Workspace Run（包括 terminal/retired）、pending/replacement 数与 retirement fence。
删除 Run 后 watermark 仍保留。memory、file 和 workspace-scoped file 均实现；未实现、
scope 冲突、损坏或部分库存都拒绝，不能 fallback 为普通列表。scoped file 使用精确、错误可见的
物理目录读取，不使用可能吞错的 Glob；不跟随观察坐标符号链接，不为查询创建目录或修复文件。

有历史 generation、任意 Run 或 retirement 均不能被解释为首次无历史。
即使完整观察在当时为空，它也只是时点事实，不替代 Workspace reservation/epoch、原请求结果
核对或 M3 final CAS，不授予执行权限。本查询不改变 SM-1～SM-4 transition、预算或恢复依据。
验证入口：`biz/preparation_history_test.go`、`pkg/models/preparation_history_test.go`、
`pkg/events/preparation_history_test.go`、`internal/pkg/repository/run_preparation_history_test.go`、
`internal/pkg/workorchrepo/run_preparation_history_test.go`。

## 不变量与非职责

- SM-1 只能由 Run-private lifecycle event/reducer 转换；外部事实不得携带 caller-selected target state。
- 每个 Workspace 最多一个 current Run；generation head 单调且不因失败、清理或重启复用。
- Runtime aggregate 对 Run 是 opaque；Run 只执行 exact scope/revision CAS，不选择 next action、candidate、dispatch、evidence 或 terminal outcome。
  物理 CAS 校验仍逐项比较全部非 opaque Run 字段；新 RuntimeState 完整替换旧账本时，不深拷贝随后丢弃的旧
  RuntimeState。新账本的 detached clone、lifecycle fence 规范化和完整比较不变；不缓存成功校验，也不改变任何
  SM-1～SM-4 transition、预算或 generation。Orchestrator 负责新事务判定，读取不重判旧业务。
  专用 CAS 同时封存 opaque Runtime 的原件 hash；普通 SM-1/元数据写必须保留原 Runtime、hash 和 fence。
  物理冷解码发布原件前验证 hash；正常读取不重复编码整个 Runtime。内存后端发布隔离且已计算 hash 的新写入。
  QueryRuntimeLifecycle 提供仅含生命周期/阻塞/原scope/fence的窄只读投影；file/memory 在读锁内投影，
  workspace-scoped 委托底层同一窄查询，不 clone 完整 Runtime 或 bootstrap。缺 hash 明确拒绝，无迁移或回退。
  opaque 写命令通过 repository 的 `GetRuntimeStateWriteBase` 只读取 detached Run 元数据和旧 Runtime revision；
  不为替换旧 Runtime 搬运其完整正文。workspace head 仍独占 retirement 门禁，物理 repository 锁内独占 opaque CAS。
  新正文在物理写入口计算一次 digest，同时核对 lifecycle fence 并保存完整性身份；无法编码或不匹配以
  `ErrRuntimeStateIntegrity` 返回 semantic rejection，不混同 transient CAS rebase。命令输入同步只读借用，
  repository 发布新图前隔离复制，后续调用方或查询结果不能修改正式存储。Orchestrator 的 sender 隔离与
  bootstrap/scope/revision 来源约束保留；本路径不解释 opaque Runtime 的业务含义。
  file opaque CAS 在隔离副本上只编码一次新 Runtime JSON，直接追加到完整 Run map 的物理缓冲区；
  lifecycle fence 与 RuntimeStateHash 消费该缓冲区中完全相同的原值 bytes。其余 Run 保留完整正文，
  JSON 字段顺序、转义、nil/empty、存储格式与 hash 含义不变。原子发布、rename 后 durability 失败的
  cache invalidation 和冷恢复完整性门禁共用原实现；不引入持久引用、成功缓存或历史格式选择。
  物理文件边界对 `>= 2048` bytes 的 JSON 字符串值、数组元素（含嵌套数组/对象）、不可变配置快照对象（`RuntimeBootstrap`/`DefinitionSeed`/`Definition`/`Manifest`/`ReconciliationContract`/`CoverageOrderDocument`/`MergedDocument`/`Activation`）以及满足总字节 `>= 2048` 的每 `64` 个连续小数组元素块执行 Run 目录级内容寻址 SHA-256 外部去重：
  分别替换为 `{"$workorch_blob":"<sha256>","bytes":<N>}` 与 `{"$workorch_blob_chunk":"<sha256>","bytes":<N>}`，并先以 `0600` 原子写入
  `<runDir>/blobs/<sha256>.blob`（目录 `0700`，拒绝符号链接；不外部化 object key、不创建空 `blobs/`）；warm CAS 通过 preimage span 缓存跳过未变化快照与 append-only 前缀段的重复扫描和散列，且与全量外部化逐字节等价；
  历史纯 JSON `run.json` 保持原样且零改写可读，冷读取与 warm CAS 均逐块校验非符号链接、精确字节数、SHA-256 及单 JSON 值或数组片段语法完整性后无损还原原值，任一校验失败均以 `common.ErrConflict` fail closed。Workspace directory cleanup 同步原子移除所属 Workspace 目录。
- replacement 是 SM-1 subordinate transaction，不是第二个状态机 owner；successor 只能在 predecessor 的 exact termination/clarification binding 后物化。
- 新 Run 激活（`Pending -> Active` + `NewRunActivated` 回执）与有前驱 `ReplacementIntent` 写入（`ReplacementIntent` + `PredecessorSupersedeRequested`/`TerminalPredecessorSuccessorRequested` 回执）各自在单次 Run CAS 内原子提交，闭合原双 CAS 崩溃窗口；显式重放对历史缺回执记录保持不补造。
- 零写入确定性业务拒绝（如未修订定义的 `GovernanceRequired/DefinitionClarificationPending`）与显式 `/run/workspace-execution/receipt/abort`（`FreshAborted/FreshIntentAbortedByOperator`）通过 `RunExecutionIntentFenceWriter` 持久保存于 Workspace 级 head（memory/file/workorchrepo，与 Run 正回执严格互斥），使滞留重发永不再创建 Run 或修改状态，同时允许 Workspace 正常结算 `Pending`。
- Restart 的 termination handoff 携带已 claim 的 `ReplacementRequestID + ReplacementIntentHash + RecoveryGeneration`。
  predecessor 的 Runtime 已有 convergence terminal 而 Run 尚未收尾时，Orchestrator 只交付原 terminal，不能增加第二个
  administrative terminal。自动 terminal delivery 已 intervention 也不重置旧预算：本次显式 Restart 的单次交付由既有
  Run replacement generation 约束；失败原样返回本 owner 的有界 recovery reducer，只有原有序三 ACK 完成才进入后继物化。
- retirement fence 一旦进入 draining/retired，新的 creation、普通 SM-1 和 Step/Checkpoint mutation必须 fail closed；retired owner facts仍可供恢复校验。
- 不拥有 Workspace activation、Orchestrator SM-2/SM-3/SM-4、Decision/Approval 或 Result aggregate；不提供跨 owner repository/service。

### 进程生命周期（不改变 Runtime 状态机）

Run 使用共享 `basebiz.Lifecycle` 跟踪真实 handler、恢复扫描、提交过程和已接受后台 callback，而不是以 cancel 或 Send 等待结束代替完成。恢复 callback 在入队前登记，真实返回（包括取消 timer、排队后执行或 panic 的 defer）才退账；拒绝提交立即退账，没有 `WaitGroup.Add/Wait` 竞争。

- `Configure` 在任何 owner 初始化/订阅前由 Module 保留 Biz；Setup、Start 每项订阅成功立即记账，部分失败保留已取得资源，不能用再次 Configure 覆盖未释放 owner。
- `BeginShutdown` 非阻塞关闭新的 Start、Workspace 执行意图、continuation 及 replacement 调度，取消进程内 replacement context，但不退订、不清 repos、cancel/context/ledger，也不改变 persisted SM-1 recovery lease。
- drain 按具体操作分类：只读 inventory/readiness/Run/Step/Checkpoint、opaque Runtime CAS、已有 governance wait 和 exact terminal delivery 保持原 typed source/scope/revision/private reducer 验证。Orchestrator 的 Source 不是广泛新执行授权；Workspace 新执行及 retirement mutation 不走 drain。ready 仍描述已有 Run command 订阅，不能因 BeginShutdown 提前置 false。
- `Quiesce(ctx)` 等待本 owner 的真实在途归零；超时返回原始原因并保留依赖和句柄，可用独立预算重试。归零后仍可接收已验证的跨 owner 收尾，不能把局部 Quiesce 当全局屏障。
- final `Stop(ctx)` 只在调用方完成所有 owner 与共享 Hub/task 排空之后释放；standalone Stop 仍执行 owner-local BeginShutdown/Quiesce。最终关闭本 owner drain，逆序取消订阅，只有 Hub 成功回执后才 pop；失败/未知 panic 保留剩余 ledger 与 owner/repos。`commandMu` 不跨 Hub 操作或 handler body 持有。
- plugin 暴露 Run 专属阶段方法；void Teardown 把 Stop 错误以 `cd.WrapError` panic 交真实 manager guard，并保留 errors.Is 因果链。未知 panic 不在 Biz 改写。本批不切换进程全局 Quiescer，也不修改其他 owner 或共享 Base/task API。

影响边界是 SM-1 的进程内 admission/完成跟踪和 SM-4 依赖的 Run read/CAS/receipt 保活；不新增或改变 SM-1～SM-4 的业务 transition、authority、private transaction、预算或重启依据。

## 能力验收

### STEP04 精确原执行响应的只读对账

`/run/workspace-execution/receipt/query` 只接受 `blocks/workspace` 的具体
`QueryWorkspaceExecutionIntentReceiptCommand/Result`，以 Workspace、原 RequestID 和完整规范化
Run intent payload 的身份查询。query lane 中仍参加 `workspaceExecutionMu` 排序；repository
在与完整历史观察相同的锁下读取包含 terminal/retired 的完整库存、持久 generation head 和 retirement，
不能以普通可见列表代替。返回 detached 原回执；缺失明确为 `Receipt=nil`（unknown），不是拒绝或可重试许可。
该查询不 activate、不 publish continuation、不调度 replacement、不写回或补造回执，drain 仍允许只读完成。

Run-private `executionReceiptObserved` 仅在首次真正的新 Run activation 或 replacement 接纳后，
以单独 CAS 追加 `workorch-execution-intent-receipt/v1` 原响应。原 scope/request、完整 payload hash、
记录时间和 admission 不可改写；每 Run 上限 128，不淘汰历史。普通 Update 不得新增或删除；opaque Runtime CAS
仍不得改变任何非 opaque 字段。reducer 和原始持久化读取均反查 immutable activation／replacement 来源，
重新编译完整 typed payload 身份；跨 Run 同 RequestID 歧义失败，不能任选一份。已退休的 clarification
replacement 原来源保留参与核对，但不因此重新驱动。既有 explicit Restart replay 的副作用语义保持独立，
其后来的 continuation/duplicate 投影不得替代第一次响应；legacy/replay/governance 路径不补历史回执。

此变更属于 SM-1 owner 内的历史事实持久化，不选择或改变 SM-2～SM-4 authority、dispatch、预算或交付。
activation／replacement 接纳和回执 CAS 不是跨文件原子事务：前者完成而后者未提交时保持 unknown；
回执写后丢回复可以只读恢复原响应，不能把错误当作“未接纳”。生产 Workspace fresh Restart 入口已接入
reserve-before-forward；Workspace 使用本查询反查原回执，再经私有 reducer/CAS 结算精确 reservation。
重复、CAS 竞争失败及 unknown 不重新 forward，恢复从原 reservation 取身份，不用今日 bootstrap 补造原输入。
该接线不代表准备成功合取、历史 M3 或完整 STEP04 已完成，亦不授予新的执行权限。

`biz/execution_intent_receipt_test.go` 覆盖真实 owner 的首次接纳、CAS 前失败／写后丢回复、独立子进程
只读重载（逐 bytes 核对持久化未变）、legacy unknown、显式 replay 不回填、错身份、排序、drain、retired
历史及返回隔离。`biz/workspace_execution_intent_test.go` 另覆盖 replacement 完成后仍返回原 predecessor
响应且零写入；models/events/repository 测试覆盖原来源反证、完整输入身份、immutable prefix、三 backend
持久保全、容量、歧义和冷路径原始文件损坏拒绝。这些是确定性 owner/进程测试，不是生产 Web 或完整服务 live 验收。

| 能力/维度 | 测试证据 | 结论 |
| --- | --- | --- |
| module lifecycle、重复 Start/Stop、in-flight Stop | `module_test.go::TestModuleIdentityConfigureStartStopContract`、`module_test.go::TestModuleStopWaitsForInFlightOwnerCommand` | 已覆盖 |
| staged lifecycle、部分获取、checked retry | `plugin_lifecycle_test.go::TestRunLifecyclePartialSubscriptionsRemainReachableAndReleaseInReverse`、`TestRunLifecycleFailedUnsubscribeKeepsOwnerAndResumesLedger`、`TestRunLifecycleUnknownSubscriptionPanicPreservedWithoutLockedCleanup`、`TestRunLifecycleBeginShutdownKeepsReadinessAndAcceptedCASUntilRealHandlerExit` | Run owner 局部阶段已覆盖；不代表全进程屏障已切换或其他 owner 合规 |
| recovery 真实完成及 typed drain | `biz/owner_lifecycle_test.go::TestRunLifecycleCanceledQueuedRecoveryIsNotCompletedUntilCallbackReturns`、`TestRunLifecycleRejectedRecoverySubmissionDoesNotLeakInflight`、`TestRunLifecycleShutdownAdmitsOnlyValidatedCompletionNotNewExecution`、`TestRunLifecycleNestedSendRetainsParentContextThroughShutdown` | 排队取消不冒充完成，超时保留/重试、零 fresh recovery、terminal duplicate/source 拒绝及同 Hub nested Send 已覆盖 |
| canonical production dependency bundle | `module_test.go::TestModuleConfigureRequiresRunRepositoryAndEventHub`、`internal/pkg/repository/memory/workspace_retirement_two_phase_adversarial_test.go::TestMemoryRunOwnerBundleRejectsMixedRepositorySets`、`internal/pkg/workorchrepo/workspace_retirement_two_phase_adversarial_test.go::TestWorkspaceScopedFileRunOwnerBundleRejectsMixedStores` | 已覆盖 memory/file mixed binding rejection |
| public Run/Step/Checkpoint read scope | `module_test.go::TestRunCommandGetHonorsWorkspaceScope`、`module_test.go::TestRunStepReadCommandsHonorWorkspaceScope`、`module_test.go::TestRunCheckpointReadCommandsHonorWorkspaceScope` | 已覆盖 |
| SM-1 normal/duplicate/stale/terminal invariants | `biz/lifecycle_reducer_test.go::TestReduceActivateRunPendingToActive`、`biz/lifecycle_reducer_test.go::TestReduceActivateRunDuplicateIsNoop`、`biz/lifecycle_reducer_test.go::TestLifecycleHandlerStaleTerminalDoesNotChangeRun`、`biz/state_transitions_test.go::TestRunStateTransitionsRemainOwnedByRunBlock` | 已覆盖 |
| privileged source matrix 与零 mutation | `biz/privileged_source_test.go::TestRunSM1FactsRejectForgedSourcesWithoutStateTransition`、`biz/privileged_source_test.go::TestRunWorkspaceOwnedIngressRejectsForgedSourcesWithoutRetirementOrSuccessor`、`module_test.go::TestSM4OwnerPrivateReadCommandsRejectForgedSource` | 已覆盖；命令均为可实际转换的有效 fixture |
| restart/idempotent execution intent | `biz/workspace_execution_intent_test.go::TestWorkspaceExecutionRestartReplaysFromFilePersistenceAfterOwnerRestart`、`biz/workspace_execution_intent_test.go::TestWorkspaceExecutionRestartReplayActivatesDurablePendingCutWithoutNewRun`、`biz/workspace_execution_intent_test.go::TestWorkspaceExecutionRestartRequestIDBindsSealedPayload` | 已覆盖 |
| opaque Runtime CAS/recovery | `biz/lifecycle_reducer_test.go::TestRuntimeAggregatePersistenceRejectsAggregateRevisionRace`、`runtime_state_raw_roundtrip_test.go::TestRunStoreAndQueryPreserveOpaqueRuntimeStateRawShape`、`module_test.go::TestBuildRuntimeRecoveryInventoryContainsOnlyRunOwnedOpaqueFacts`、`pkg/models/runtime_state_cas_clone_test.go::TestOpaqueRuntimeStateCASCloneElisionPreservesEveryRunFieldBoundary`、`pkg/models/runtime_state_cas_clone_test.go::TestOpaqueRuntimeStateCASCloneElisionMatchesReferenceAndPreservesInputs` | 已覆盖；无效旧账本不因 clone 被修复，非 opaque 字段不得随 Runtime 写入变化 |
| replacement duplicate/stale/restart | `biz/replacement_intent_test.go::TestMaterializeReplacementRequiresTerminalPredecessorAndIsIdempotent`、`biz/workspace_execution_intent_test.go::TestRuntimeClarificationRejectsForgedConflictBindingWithoutStateAdvance`、`biz/replacement_termination_delivery_test.go::TestReplacementRecoveryFreshOwnerRecoversRunningGeneration` | 已覆盖 |
| replacement startup scope/order/canonical coordinates | `biz/workspace_execution_intent_test.go::TestRunConfigureScopesPendingReplacementPredecessorByWorkspace`、`biz/workspace_execution_intent_test.go::TestRunConfigureRejectsNonCanonicalPendingReplacementCoordinatesBeforeAnyCAS`、`biz/workspace_execution_intent_test.go::TestRunConfigureRejectsNonCanonicalRootActivationBeforeAnyCAS`、`biz/workspace_execution_intent_test.go::TestRunConfigureRejectsRootPendingActivationWithoutRequestBeforeAnyCASOrSM4`、`biz/workspace_execution_intent_test.go::TestRunConfigureRejectsIncompletePendingReplacementBeforeAnyCAS`、`biz/workspace_execution_intent_test.go::TestRunConfigureRetainsExhaustedPendingReplacementForOwnerRecovery`、`biz/workspace_execution_intent_test.go::TestWorkspaceExecutionRestartFindsPendingReplacementAcrossRepositoryOrders` | 已覆盖；相同 `run-001` 按 Workspace 隔离，root/linked generation 与 RunID 损坏、缺失 activation/predecessor/result lineage 均在任何 CAS 前拒绝且 pending 不进入 SM-4；合法 exhausted lease 保留 linked child 但不激活、不再调度，exact replay 仍返回 replacement-pending；repository 顺序不影响定位 |
| retirement negative/restart/read visibility | `biz/workspace_retirement_read_visibility_test.go::TestRunOwnerFileRetainRetirementHidesReadsAfterReopen`、`biz/privileged_source_test.go::TestRunWorkspaceOwnedIngressRejectsForgedSourcesWithoutRetirementOrSuccessor`、`internal/pkg/repository/memory/run_workspace_retirement_test.go::TestRunOwnerMemoryResourcesLinearizeWithWorkspaceRetirement` | 已覆盖 |
| replacement durable cutpoint 的真实进程 kill/reopen | `biz/replacement_process_kill_test.go::TestRunReplacementDurableWriteCutsRecoverAfterProcessKill`、`biz/workspace_execution_intent_test.go::TestWorkspaceExecutionRestartFindsPendingReplacementAcrossRepositoryOrders` | 已覆盖 active predecessor 主线的 intent seal、administrative recovery claim、Run-private terminal seal、termination acknowledgement、successor recovery claim/create、predecessor lineage seal、successor activation、replacement completion 九个 owner write cut；每项均 SIGKILL 子进程并由 fresh file owner 重驱，linked pending successor 在 lineage seal 前不激活、不进入 SM-4 inventory，exact restart 对 repository 顺序无关 |
| 活跃驱动终止交接、第 3 ACK 因果桥接与已终态前驱启动自愈 | `biz/replacement_active_drive_handoff_test.go::TestReplacementTerminationDeferredToActiveDrivePreservesAttemptBudgetAndAdvancesOnThirdAck`、`TestReplacementAlreadyTerminalPredecessorWithExhaustedAdministrativeTerminationHealsOnStartupAndReplay` | 已覆盖 `DeliveryDeferredToActiveDrive` 多轮让路不消耗 `Recovery.Attempt`、SM-4 `TopicRunFactTerminalDelivery` 后由 `applyLifecycleLocked` 经 `run.replacement` 唯一私有分发器 `submitReplacementInternalEvent(terminal_predecessor_observed)` 推进 `ReplacementIntent` 并立即调度激活继任 Run，以及已终态前驱滞留 `administrative_termination/exhausted` 在启动恢复与精确 `RequestID` 重放时无损自愈（同时保留 `SuccessorMaterialization/exhausted` fail-closed） |

**Replacement 与活跃驱动交接单合同收口（C1–C3）**：当 Orchestrator 因活跃驱动持有单 Run 门禁而返还类型化 `DeliveryDeferredToActiveDrive=true`（`WorkspaceReleased=false`）时，`blocks/run` 通过私有事件 `termination_deferred` 按 `5s` 轮询重排 `ReplacementRecoveryScheduled` 而不消耗 `Recovery.Attempt`；活跃驱动退出并完成 `Result→Workspace→Run` 3-ACK 交付时，`reduceTerminalDelivery` 保持 SM-1 纯洁并在 `applyLifecycleLocked` 完成 Run 终态落盘（含幂等重复第 3 ACK）后，经 `run.replacement` 唯一私有分发器 `submitReplacementInternalEvent(terminal_predecessor_observed)` 将仍处于 `administrative_termination` 阶段的 `ReplacementIntent` 推进至 `TerminationAcknowledged / SuccessorMaterialization / Scheduled` 并立即唤醒调度（同时保留全量九个 durable write cutpoint）；若已落盘终态且 `RuntimeState.StateRevision > 0` 的前驱因历史耗尽/进程崩溃滞留在 `administrative_termination`，`recoverPendingWorkspaceExecutionSuccessors` 与精确 `RequestID` 重放通过 `terminal_predecessor_observed` 幂等推进至 `SuccessorMaterialization`（严格不触碰 `SuccessorMaterialization/exhausted`）。

Runtime 查询直接移交本次 repository 返回的 detached Runtime 原件；不再次复制整图。repository 的读取隔离复制、
完整性门禁与写端 CAS 保持不变，memory/file 双后端回归核对嵌套修改不会污染存储或其它查询。

### 生命周期库存与历史读取

Run repository 的 `ListInventory` 在持有原存储锁时投影 detached 生命周期、generation、replacement/recovery 和
activation memory selection；它不是 Runtime aggregate。启动恢复先按这些事实筛选，再用 Workspace/Run 精确身份
读取待处理 Run 及其真实前驱。终态历史不会因库存查询重新解码或 Clone Runtime 证明图。
Compact list 和 Workspace snapshot 的选中 Run 查询沿用 typed EventHub；compact DTO 包含原 generation、revision 和
TerminalResultID 和封存 provider/model 选择；compact EventHub 结果使用独立的 `Inventory` typed DTO，
不为展示字段构造不完整 Bootstrap。需要 Runtime 原件的详情／恢复读取仍使用 exact Get，不从 compact DTO 重建执行状态。

File backend 在现有 file-map cache 中保留原始物理 image，库存读取不展开 Bootstrap、旧 replacement/receipt 或 Runtime
正文；opaque Runtime 按原 persisted encoder 字段顺序的无空白 JSON fingerprint 检查完整性。
精确 Get、RuntimeLifecycle 和 RuntimeStateWriteBase 只物化选中的原 image，并执行原完整 shape／来源／hash 门禁；显式全量读取或写入仍须物化所属文件。
这没有新增持久索引、业务结果缓存或第二份权威；冷读取仍扫描完整物理文件，不能据此宣称启动 CPU 已完全收口。
