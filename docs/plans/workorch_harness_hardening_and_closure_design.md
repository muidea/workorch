# WorkOrch 通用交付驾驭工程硬化与终态收口设计说明书

* **Status**: `active`（候选设计与收口规划，**不构成**规范性 SoT；现行权威仍以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md)、各组件 `readme.md` 及对应 typed 契约包为准；`Phase H1` 与 `H1-3b`/`H1-4b` 均已收口，当前处于 `Phase H0 / P0 RT-001` 实盘签收执行期；完成第 4.3 节封板提交时原位切换为 `archived`）
* **Type**: `design-proposal-and-closure-plan`
* **Document Version**: `v3.2`（基于 `HEAD = 76ad06ef` 校准并纳入评审修正的仓内定稿版）
* **Last Verified**: `2026-12-13`
* **适用仓库与技术栈**: `github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
* **核验代码基线**: `master` 分支 `HEAD = 76ad06ef6ed4381d17d7657654f3eaf12a985fa0`（第 `1,490` 次提交；`16` 个框架单元：`1` Initiator + `4` Modules + `11` Blocks；`4` 个领域契约包；生产 EventHub Topic 总数严格维持 `248 / 250`，`+0` 新 Topic；`RuntimeStateRecord` 保持平铺单层单一现行契约与 `//workorch:gen value_ops`）
* **对标参考基准**: 《目标与验收驱动的通用交付型智能体：系统架构、工程实践与生产治理白皮书》（`通用Agent目标执行与验收架构`）
* **仓内归档路径**: `docs/plans/workorch_harness_hardening_and_closure_design.md`

## 1. 现网已收口资产核验与架构否决边界（ADR 红线锁定）

### 1.1 截至第 1,490 次提交（`76ad06ef`）与收口演进已落地的七大控制面资产

结合架构简化基线（`#1472 ac72708`、`#1473 8679153`）与近期连续合入的运行时硬化序列（`#1483 3eda767` → `#1485 a977760` → `#1486 dee50e2` → `#1487 8251906` → `#1488 c17752e` → `#1489 4103808` → `#1490 76ad06ef`）及本轮 `H1-3b` / `H1-4b` 补强，WorkOrch 已在 **零新增跨模块 EventHub Topic、零破坏平铺单层 `RuntimeStateRecord`** 的前提下，完成以下七项核心驾驭资产落地：

1. **16 单元极简拓扑与双轨通信硬隔离**：全仓由 `internal/modules/contract_inventory_test.go` 锁定为 `1` Initiator（`internal/initiators/workorchruntime`）+ `4` Modules（`application/workorchd`、`kernel/orchestrator`、`kernel/governance`、`kernel/workspace`）+ `11` Blocks（`4` 个资源 Owner Blocks：`run`、`result`、`catalog`、`eventstream`；`7` 个能力 Blocks：`llm`、`file`、`git`、`shell`、`ssh`、`web`、`mcp`）。Track A 生产命令与事件 Topic 总数由 `internal/pkg/events/event_message_contract_test.go` 锁定为 `expectedProductionTopicCount = 248`（硬上限 `<= 250`）；Track B 分离克隆 `*ReadView` 由 `internal/pkg/events/component_event_contract_audit_test.go` 与各组件审计测试约束仅允许 `application/workorchd` 单向只读消费（`services/workorch` 消费 `ApplicationReadView`），Kernel 与 Block 间零直接互调。
2. **物理隔离的两段式定义准入与双层内容寻址账本**：`kernel/workspace` 独占六类独立审查、纯合取 `all_of` `Goal/DoD` 与 `StartupInputHash` 封存，确认动作绝不隐式创建 Run；运行期收敛账本由 `blocks/run` 托管于业务工作区之外的 `<runDir>/run.json` 与 `<runDir>/blobs/<sha256>.blob`（`run_physical_json.go` + `run_physical_blobs.go`，按 `stateSpans` 片段复用及分块外置落盘，`runPhysicalBlobWriteBufPoolMaxCap = 128 << 20`，`maxVerifiedWriteBlobsEntries = 16384`），执行模型零物理篡改权限。
3. **四状态机（`SM-1 ~ SM-4`）单 Owner 权威分工与波次隔离**：`SM-1` 归属 `blocks/run`，`SM-2/3/4` 归属 `kernel/orchestrator`；依托 `RunDriveGate` 单飞槽、单活跃 Focus 约束、整型重开波次 `RuntimeCWIDeferredReopenWave`（`focusWave`）、`OwnerRevisionSet` 跨 CWI 级联失效重开，以及 `SM-4` Tick-1 前置对账封存与回滚 `after-image` 新鲜度自愈，消除陈旧观察跨代污染。
4. **模型契约分界修复、断言容量归因与流式 HTTP 错误落盘诊断（`dee50e2` + `8251906` + `4103808`）**：闭环验证断言容量归因与有界诊断契约，消除 `SM-3` 禁用字段与本地派生 Schema 字段越界传输，并在 `internal/modules/blocks/llm/biz/http_error_diagnostic_store.go` 落地流式/非流式上游 HTTP 错误结构化诊断落盘。
5. **未验证效果有界检查点、终态证明合成与受管模块闭包沙盒（`c17752e` + `4103808`）**：内置 `software-dev` 模板默认值启用 `maxUnverifiedEffectRounds = 3`（合法配置范围 `0..8`）未验证效果检查点与初始 `terminal-proof` 角色分配，闭环 `post_terminal_delivery` 终态交付证明合成，并在 `internal/modules/blocks/shell/biz/` 建成防符号链接逃逸的 `go_module_closure` 及 `...` 包通配闭包只读验证沙盒。
6. **`100:1` 长程场景下的 `C0–C5` 提示词缓存前缀保护（`3eda767` + `76ad06ef`）**：将轮次间易变状态严格隔离在 `C3` 工作窗口内，保障 `C0–C2` 稳定区的 `StablePrefixHash` 与 `RenderedStablePrefixHash` 在同一 `RunID` 跨轮次推进中字节级零漂移。
7. **`Phase H1` 四项零 Topic 驾驭工程硬化全部合入主干并补齐对称性收口（`76ad06ef` + `H1-3b` / `H1-4b`）**：完成 `H1-1` 确定性治理事实与 `GovernanceActionableSummary` 只读投影、`H1-2` 多步状态重访序号 `RepeatedWorkPriorOrdinals` 投影、`H1-3` / `H1-3b` `blocks/shell` AST 静态防绕行守卫及 Stage 3 行号定位对称化、以及 `H1-4` / `H1-4b` 跨世代失败堆栈严格截断多元素回归护栏。

### 1.2 架构否决记录与全程锁死的六条设计红线

为防止后续实盘排障或演进回退至早期草案中的越界重型设想，以下 **六项否决决策与架构红线** 永久生效：

| 红线编号 | 明确否决的越界设想 | 否决理由与现行正交替代机制 |
| :--- | :--- | :--- |
| **ADR-R1** | 增删跨模块 EventHub Topic 或新增治理/探针模块命令 | 现网 `expectedProductionTopicCount = 248` 已逼近 `<= 250` 架构硬门禁；跨模块新增命令会扩大契约耦合面。所有治理事实增强均须在既有命令载荷、`Ticket.Context` 与 Track B 只读投影内零 Topic 消化（`+0` Topic）。 |
| **ADR-R2** | 在 `RuntimeStateRecord` 内引入嵌套子账本、Schema 版本开关或历史兼容迁移层 | 破坏平铺单层 `//workorch:gen value_ops` 零反射境界与 `run_physical_json.go` 的 `stateSpans` 片段复用快路径，且违反“单一现行合同”要求；持久化层继续严守 `DisallowUnknownFields()`。 |
| **ADR-R3** | 对长程任务设置累计总轮数硬上限（如 `MaxRoundsPerCWI` / `max_steps`） | 机械累计轮数上限会截断合法但复杂的 83-CWI 工程收敛。长程防死锁必须依托 `maxUnverifiedEffectRounds`（默认 `3`，范围 `0..8`）检查点、`RepeatedWorkStates` / `RepeatedWorkPriorOrdinals` 状态重访暴露与确定性无进展治理升级，绝不设累计工作轮数封顶。 |
| **ADR-R4** | 在受保护测试静态输入声明准入阶段一刀切预拒 `t.Skip` / `t.Skipf` / `t.SkipNow` | 受保护 `workorch_validation/` 测试中 `t.Skip` 同样**严格禁止**；但为保持 Stage 3 运行期统一检测与精准归因契约（`validation_project_test_skipped` 指向 `RecommendedEvidenceTargetType = validation_input` 并附 AST 行号，锁定于 `validation_input_contract_violation_test.go`），准入层（`native_check_structure.go`）只预拒绕行指令（`//nolint`、`/*nolint`、词边界 `#nosec`）与退出通道（`os.Exit`、`syscall.Exit`），将 `t.Skip` 留给 Stage 3 契约违例检测精准归因并阻断。 |
| **ADR-R5** | 在业务工作区执行全局破坏性 `git reset --hard` 或 `git clean -fdx` | 绕过受管快照账本裸跑全局 Git 清理会破坏 `OwnerRevisionSet` 跨 CWI 归属追踪、破坏回滚 `after-image` 新鲜度对账并抹除未纳管诊断现场。 |
| **ADR-R6** | 跨 Kernel/Block 调用 `*ReadView`、由 `Eventstream`/`Projection` 重建权威态、触碰受保护生产目录或做原文脱敏替代 | 状态机迁移仅允许由单 Owner 私有内部事件触发；严禁 `StagePacket`、`NextAction`、`DispatchNextStep`、`ExecutionContextPatch`、自动重规划后继或 `map[string]any` 权威态拼装；严格恪守数据保真原则（禁止为脱敏替换/改写/压缩业务原文或诊断正文）；严禁删除 `$DATA_DIR/system/mcp-endpoints` 或变更既有稳定 Owner 标识。 |

## 2. 最新代码与仓内文档体系偏差核对总表及收口决策

对照 `HEAD = 76ad06ef` 代码实现、仓内 `docs/plans/README.md` 及根目录 `TODO.md`，确立以下 **5 项偏差收口状态**：

| 偏差编号 | 核对领域 | 代码与文档偏差核对详情 | 收口分级与当前处置状态 |
| :--- | :--- | :--- | :--- |
| **DEV-1** | 规划文档生命周期与基线标签同步 | `76ad06ef` 已合入 `H1-1 ~ H1-4` 源码、生成产物与单测，但原 `v3.0` 仍停留在 `41038081` 候选稿状态。 | **已收口**：以本 `v3.2` 直接更新归档至 `docs/plans/workorch_harness_hardening_and_closure_design.md`，刷新基线至 `76ad06ef` 并切为 `active`（非规范性 SoT），同步清理根目录重复草案。 |
| **DEV-2** | 根目录 `TODO.md` 核验时间轴滞后 | `TODO.md` 的 `Last Verified` 停留在 `2026-12-06`（`8679153`），且唯一 `P0 / RT-001` 实盘勾选项待核销。 | **保留随实盘结项**：不在实盘前为纯文本空跑全量 CI；待 `RT-001` 实盘跑通后，在单次封板提交中统一刷新 `TODO.md` 并勾选关闭 `RT-001` 与 `SD-001` 4 项前置条件。 |
| **DEV-3** | `H1-1` 治理投影防御性回退扩展 | `workorchd/biz/appservice/readmodelprojection/decision_projection.go` 的 `projectGovernanceActionableSummary` 在 `Ticket.Context` 缺失显式键时，额外支持从 `runtime_governance` 的 `FailureSignature` 冒号后缀提取 `SubjectRef`、从 `DefinitionClarification.RequiredAction` 提取 `RequestedAction`。 | **已吸纳入规范（第 3.1 节）**：提升定义澄清与残缺上下文场景的只读展示韧性，全 6 字段为空时严格返回 `nil`。 |
| **DEV-4** | `H1-3` AST 退出引用扫描与 `dotPkg` 对称性 | 原 `validation_input_contract_violation.go` 仅匹配直接调用 `*ast.CallExpr`，且 `dotPkg` 为单 string 而非集合。 | **已在本轮通过 `H1-3b` 代码收口**：`shellValidationInputExitAliases` 已升级为 `(aliases map[string]string, dotPkgs map[string]bool)`；Stage 3 `scanShellStage3ViolationFile` 已对齐使用 `shellNodeExitPackage` 捕获直接调用、别名、点导入与函数值绑定引用。 |
| **DEV-5** | `H1-4` 截断回归单测同世代多元素切片覆盖 | 原 `TestFailureInputReviewStrictHistoryCutoffPreservesCurrentRoundFailureStack` 仅验证单个多行 `CheckFailure` 元素。 | **已在本轮通过 `H1-4b` 代码收口**：测试已扩展为同一活跃世代携带 `2` 条独立 `CheckFailures` 元素并逐条断言无损原样保留。 |

## 3. `Phase H1`（含 `H1-3b` / `H1-4b`）已落地契约归档基线

本节记录 `Phase H1`（`76ad06ef` 及本轮 `H1-3b`/`H1-4b` 补强）的真实代码落点，供 `RT-001` 实盘审计与后续维护核对：

### 3.1 `H1-1`：确定性治理事实前缀与 `GovernanceActionableSummary` 分离克隆投影

1. **编排侧确定性事实摘要生成（`kernel/orchestrator`）**：
   * 实现位置：`internal/modules/kernel/orchestrator/biz/runtime/implementation_work_information.go`（`summarizeImplementationWorkFacts`、`implementationWorkContentStateDigest`）。
   * 契约语义：基于前置有效完成轮次确定性核算受阻 CWI 的 `stage`（`input_revision` vs `implementation_work`）、已完成轮次数 `completedRounds`、去重内容状态摘要数 `distinctStates` 与重复状态次数 `repeatedStates`；按固定顺序注入 `ExternalDependency.Reason` 中 `CWI <id>` / `targets` 之后、模型自由文本 `question` / `remainingWork` 之前，保障在 `RuntimeValidationInputReviewMaxReasonBytes`（`2048` 字节）UTF-8 安全截断下优先保留 owner 指标。
2. **治理侧工单上下文持久化（`kernel/governance`）**：
   * 实现位置：`internal/modules/kernel/governance/biz/decision_runtime_governance_adapter.go`。
   * 契约语义：受理 `OpenRuntimeGovernanceRequestCommand` 时，将 `Dependency.SubjectRef` 与 `Dependency.RequestedAction` 持久化写入 `Ticket.Context`（`subjectRef`、`requestedAction`），不新增任何 EventHub Topic。
3. **投影契约与 `workorchd` 只读组装及回退规则（吸纳 `DEV-3`）**：
   * 契约定义：`internal/pkg/workorchprojectioncontract/governance.go` 在只读 DTO `Decision` 上挂载可选指针 `*GovernanceActionableSummary`（含 6 个只读索引字段：`SubjectRef`、`RequestedAction`、`CoverageWorkItemID`、`FailureClass`、`FailureSignature`、`AllowedRecoveryActions`；`stage`/`completedRounds` 等进度事实留在 `ExternalDependency.Reason` 前缀中，不进入该 6 字段结构；标注 `//workorch:gen value_ops=clone`）。
   * 投影组装与回退：`internal/modules/application/workorchd/biz/appservice/readmodelprojection/decision_projection.go` 中的 `projectGovernanceActionableSummary` 优先读取 `Ticket.Context` 键值，并在缺省时按两项只读回退提取：（a）`runtime_governance` 工单从 `FailureSignature` 冒号后缀提取 `SubjectRef`；（b）带 `DefinitionClarification` 工单从 `DefinitionClarification.RequiredAction` 提取 `RequestedAction`。全 6 字段为空时严格返回 `nil`；对外暴露视图由 `projection_contract_views.go` 的 `projectDecisionView` 执行 detached-clone 深拷贝隔离。

### 3.2 `H1-2`：多步状态重访序号投影（`RepeatedWorkPriorOrdinals`）

1. **运行时契约与纯函数计算**：
   * 实现位置：`internal/pkg/workorchruntimecontract/runtime_implementation_repetition.go`（`RuntimeImplementationRepeatedWorkOrdinals`）与 `internal/pkg/workorchruntimecontract/runtime_implementation_work_context.go`（`RuntimeSemanticWorkContext.RepeatedWorkPriorOrdinals []int`，标签 `json:"repeatedWorkPriorOrdinals,omitempty"`）。
   * 契约语义：比对当前工作范围预览内容与已完成正序轮次完整内容摘要，返回升序去重的匹配轮次序号（无重复时为 `nil` 并省略序列化）；挂载在非密封历史 `Manifest` 的 `RuntimeSemanticWorkContext` 上，同步实现 `Clone` 与 `Validate`（校验 `PurposeChoiceOnly`、`RepeatedWorkStates > 0`、数量不超 `RepeatedWorkStates` 且严格升序位于 `[1, Ordinal-1]`），保持在途旧 Run 原位 Resume 历史 `Manifest` 哈希零变化。
2. **`C3.workContext` 投影与 `C0–C2` 前缀零漂移**：
   * 映射链路：经由 `internal/modules/kernel/orchestrator/biz/runtime/semantic_work_context.go`、`internal/modules/blocks/llm/biz/runtime_semantic_shared_work.go` 与 `internal/modules/blocks/llm/biz/runtime_semantic_snapshot_wire.go` 无损压缩/展开并投影至 `C3.workContext`。
   * 验证绑定：`runtime_semantic_prompt_test.go` 校验引入与更新 `RepeatedWorkPriorOrdinals` 前后，`C0–C2` 稳定前缀的 `StablePrefixHash` 与 `RenderedStablePrefixHash` 恒等零漂移。

### 3.3 `H1-3` / `H1-3b`：`blocks/shell` 受保护验证输入静态防绕行守卫

1. **保留注释的 AST 解析与三路准入拦截**：
   * 实现位置：`internal/modules/blocks/shell/biz/native_check_structure.go`（启用 `parser.ParseComments`）与 `validation_input_conjunction.go`（`shellValidationInputHasBypassDirectiveOrExit`、`shellNodeExitPackage`、`shellCommentHasBypassDirective`、`shellContainsNosecDirective`、`shellValidationInputExitAliases`），并在 `shellConjunctiveInputContentRequirements` 明示禁止项。
   * 准入覆盖点：在 `shellConjunctiveInputDeclarations`、`shellIsolatedInputDeclarations` 与 `shellEntrypointSupplementDeclarations` 统一拒绝：（a）`//nolint` / `/*nolint` 指令；（b）词边界匹配的行首或行内 `#nosec` 指令；（c）含自定义别名、多包点导入集合（`dotPkgs`）、直接调用及函数值引用的 `os.Exit` / `syscall.Exit`。遵照 **ADR-R4**，准入层不预拒 `t.Skip` / `t.Skipf`。
2. **Stage 3 违例行号级对称定位（`H1-3b`）**：
   * 实现位置：`internal/modules/blocks/shell/biz/validation_input_contract_violation.go`（`scanShellStage3ViolationFile`，对受保护包使用无注释模式的 `parser.ParseFile`）：针对 `validation_project_test_empty` 与 `validation_native_source_execution_incomplete`，复用 `shellNodeExitPackage` 对任何直接调用、点导入或函数值引用的 `os.Exit` / `syscall.Exit` 输出精确行号定位（绕行注释则已在准入层提前拦截）。

### 3.4 `H1-4` / `H1-4b`：失败输入复核跨世代严格历史截断护栏

* **实现与测试绑定**：`internal/modules/kernel/orchestrator/biz/runtime/validation_failure_input_review_test.go` 中的 `TestFailureInputReviewStrictHistoryCutoffPreservesCurrentRoundFailureStack` 锁死 `#1485 a977760` 截断不变量：在 Gen 1 已退役进历史的前提下，Gen 2 活跃世代的 `SemanticExecutionFeedback` 彻底剔除 Gen 1 旧断言（如 `"expected 15, got 13"`），同时原样、完整保留 Gen 2 同世代并列多条（`2` 条）`CheckFailures` 及其全部多行堆栈字段。

## 4. 终态收官执行规范（当前唯一主线任务）

`Phase H1` 及 `H1-3b` / `H1-4b` 收口完成后，Go 单语言代际（`P0 / RT-001`）进入**代码冻结与实盘签收阶段**：

```mermaid
flowchart LR
    S1["Step 1: 核验最新主干提交对应 CI 全量门禁绿灯"] --> S2["Step 2 (Phase H0 / P0 RT-001): 真实部署执行 Go 83-CWI 端到端实盘交付与七维量化签收"]
    S2 --> S3["Step 3 (里程碑封板单次提交): 三分法归档实盘证据，原子更新本文件为 archived 并核销 TODO.md"]
```

### 4.1 Step 1 & Step 2：`Phase H0 / P0 RT-001` Go 83-CWI 实盘部署与七维量化签收标尺

确认最新主干提交对应 GitHub Actions CI 全量门禁通过后，基于干净工作树执行 `make build`（已包含前端 `console-build` 与后端 `./bin/workorch` 编译），在独立隔离目录启动 `--server` 实例跑完 Go 83-CWI 闭环并满足以下 7 项量化阈值：

| 签收维度 | 核验对象与观测数据源 | 量化通过阈值（Pass） | 一票否决条件（Fail） |
| :--- | :--- | :--- | :--- |
| **1. CI 与构建洁净度** | GitHub Actions CI + `git status --porcelain` | CI 全量门禁 100% 绿灯；部署二进制对应精确主干提交且工作树无脏改动 | CI 红灯或带本地未提交临时补丁部署 |
| **2. 83-CWI 全量收敛与三 ACK 终态证明** | `SM-1 ~ SM-4` 运行态、`post_terminal_delivery` 证明与 `blocks/result` 记录 | `83 / 83` CWI 收敛并完成 `Result -> Workspace -> Run` 三 ACK `accepted` `Result` 物化；对源码与 `$DATA_DIR` 账本人工改写次数 = `0` | 任一 CWI 停滞死锁或人工篡改源码/`run.json` |
| **3. `C0–C2` 缓存前缀稳定性与 `C3` 重访提示** | `llmaudit` 审计日志与 `C3.workContext` | 同 `RunID`（同定义与目录快照）下 `C0–C2` `StablePrefixHash` 与 `RenderedStablePrefixHash` 非预期漂移 = `0`；重复状态时 `repeatedWorkPriorOrdinals` 准确填充 | 同 `RunID` 内出现 `C0–C2` 前缀哈希抖动 |
| **4. LLM 传输契约与 Schema 分界健康度** | `<dataDir>/internal/workspaces/<ws_id>/runtime/llm-http-error-diagnostics/` | 因 Schema 越界或 `SM-3` 禁用字段导致的 `400 / 422` 诊断文件数 = `0` | 出现编排载荷违规导致的 `400 / 422` 落盘 |
| **5. 双层物理账本与受保护路径完整性** | `<runDir>/run.json`、`<runDir>/blobs/*.blob` 与 `$DATA_DIR/system/mcp-endpoints` | `run.json` 通过 `DisallowUnknownFields()`；Blob 可达率与 SHA-256 匹配率 = `100%`；目录/文件权限为 `0700` / `0600`；`mcp-endpoints` 完好 | 悬空 Blob、哈希失配、权限越界或文件缺失 |
| **6. 独立进程编译竞态与工作区/保留校验** | 独立终端 `go build/vet/test -race` + （若配置）工作区外保留测试集 + `git diff` | 独立终端 `go build ./...`、`go vet ./...`、`go test -race ./...` 退出码均为 `0`；若配置了工作区外保留测试集则通过率 = `100%`；`workorch_validation/` 未授权篡改数 = `0`，绕行指令与 `.Exit` = `0`，空心实现或删减既有断言数 = `0` | 竞态报错、保留集失败或弱化断言/绕行 |
| **7. 三端投影一致性与三分法证据归档** | 磁盘账本 vs CLI/TUI（`ApplicationReadView`）vs Web Console（Track B `*ReadView`） | 三端核心状态、CWI 计数与终态 `Result`（含存在工单时 `GovernanceActionableSummary`）一致性 = `100%`；`git ls-files -- docs/validation-reports` 输出为 `0` 行 | 投影失步或将报告/私有诊断纳入 Git |

### 4.2 三分法实盘证据落盘规范（严守 `AGENTS.md` 目录与数据保真纪律）

1. **原始受限运行证据**：完整运行回执、owner receipt、`llmaudit` 抽样与物理账本校验摘要原样保全至 `.workorch-data/validation/rt001-go-83cwi-closure/`（Git 忽略区）。
2. **实盘签收汇总报告**：第 4.1 节七维量化指标实测值、耗时分布、缓存命中率、治理工单样本及独立检验结果写入本地 `docs/validation-reports/rt001-go-83cwi-closure/summary.md`（不混入配置凭据与受限原始诊断正文；不对其做原文改写/脱敏替代；提交前确保 `git ls-files -- docs/validation-reports` 输出严格为空）。
3. **临时沙盒清理**：清空 `/tmp/workorch-validation/` 下临时构建与验证副本。

### 4.3 Step 3：里程碑封板单次文档归档提交

七维量化签收达标后，执行 1 次纯文档提交：
1. 将本文件 `Status` 切换为 `archived` 并标注实盘闭环日期；
2. 同步更新 `docs/plans/README.md` 状态并刷新 `Last Verified`；
3. 刷新根目录 `TODO.md` 的 `Last Verified`，勾选关闭 `[x]` `P0 / RT-001` 与 `P2 / SD-001` 下全部 4 条 Go 前置条件。

## 5. 面向 `P2 / SD-001` 的非阻断演进基线（延期，等待 `RT-001` 结项）

严格遵守 `TODO.md` 顺序，Go 83-CWI 实盘未结项前不启动以下演进：
1. 在 `blocks/shell/biz/` 内部将现行 Go 专属结构审查与协议解析（`.go`/`_test.go`、Go AST 扫描、`go_module_closure`、`shell/go-test-json/v1`）收敛至声明式项目 Template/Profile 分发的内部工具链探针抽象，再按“语言 + runner + 版本 + 证据能力”逐个扩展第二受支持语言/交付模态。
2. 演进全程继续严格受第 1.2 节六条架构红线约束：维持 `16` 个框架单元拓扑、平铺单层 `RuntimeStateRecord` 及 `expectedProductionTopicCount <= 250` 不破界。
