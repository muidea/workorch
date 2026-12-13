# WorkOrch 通用交付驾驭工程硬化与 Phase H1 收口设计说明书（v3.0）

- **Status**：candidate-design-and-phase-h1-plan（候选设计与 `Phase H1` 收口方案，**不构成**规范性 SoT；现行权威仍以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md)、各组件 `readme.md` 及对应 typed 契约包为准）
- **Type**：design-proposal-and-closure-plan
- **Last Verified**：2026-12-13
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.x`，16 个框架单元：1 Initiator + 4 Modules + 11 Blocks）
- **核验代码基线**：`master` 分支 `HEAD = 41038081`（第 `1,489` 次提交；生产 EventHub Topic 总数 **`248 / 250`**，本方案 **`+0`** 新 Topic；`RuntimeStateRecord` 保持平铺单层现行契约与 `//workorch:gen value_ops`）

---

## 1. 对标审视、架构红线与 Topic 零增量实账

### 1.1 现网已收口资产与保护边界

基于 `HEAD = 41038081` 对现有代码与运行机制核对，以下底层控制面已具严格确定性与状态机隔离，任何后续硬化均不得破坏或绕行：

1. **两段式定义准入与受管账本隔离**：`kernel/workspace` 将预封存 `DefinitionAdmissionCandidate` 审查（只接受完整 `all_of` 语义，歧义/one-of 开启阻塞式澄清工单）与精确确认晋升（封存 `Goal/DoD`、解析工作区目录与 `StartupInputHash`）及独立 Run 创建物理隔离；收敛状态与运行产物持久化于受管数据目录（`internal/pkg/repository/file/run_physical_json.go` + 外部化 Blob），模型对运行账本与只读受保护目录零物理写权限。
2. **四状态机严格分工（SM-1 ～ SM-4）**：
   - `SM-1`（Run lifecycle）只管理 Run 生命周期，不选择下一动作；
   - `SM-2`（authority/focus convergence）负责唯一权威归约、焦点收敛与证据绑定的封存，不执行外部操作；
   - `SM-3`（candidate/sealed-dispatch transaction）负责候选语义计划与已封存派发事务，不自行决定下一阶段；
   - `SM-4`（drive/recovery/projection delivery）负责驱动恢复与审计/展示投递，不重建权威。
3. **单一当前合同与内置数据更新连续性**：不引入 Schema 版本号开关、版本选择或历史格式兼容分支；Built-in template / Profile / prompt 更新不得仅因内容或 hash 变化阻塞既有 Workspace 推进、Start、Restart 或恢复；核心 `workorchruntimecontract`、`workorchdefinitioncontract`、`workorchprojectioncontract` 与 `orchestrator` 保持 **100% 业务与语言中立**。
4. **数据保真与最小完整前缀布局（`C0–C5`）**：原始证据与诊断按原始 bytes 与 SHA-256 保全（不作脱敏重写、不作摘要替代正文、超边界显式报错拒绝）；`C0–C2` 保持稳定前缀与精确 `stablePrefixHash` 不变性，动态轮次事实仅落入 `C3–C5`。
5. **`41038081` 已落地底层加固**：已完成 `post_terminal_delivery` 证明合成收口、Tier-2 `go_module_closure` 独立子模块沙盒隔离，以及流式 HTTP 错误与未完整响应诊断可观测性补齐。

### 1.2 从 v2.0 草案纠偏剔除的六项红线冲突

相较早期未校验草案，本 v3.0 版本按 `AGENTS.md` 规范明确剔除以下越界设想，避免引发返工或破坏架构不变量：

1. **禁止脱敏与压缩替代**：删除“脱敏摘要”与“`>8KB` 只读观察压缩为 `<=1500 tokens` 摘要”设想；受限诊断材料通过 owner 受限存储与读取边界保护，请求正文维持最小完整且可无损按需展开。
2. **严守核心业务与语言中立**：不在 `workorchruntimecontract` / `orchestrator` 核心或 `aggregate_invariant.go` 中嵌入 Go / Git / diff / EARS / `HeldOutReceipt` / `UnifiedDiffBlobRef` / `CandidateTreeDigest` 等特定语言或交付形态字段；所有 Go AST 与测试卫生守卫统一收拢于 `internal/modules/blocks/shell/biz/` 适配层及对应 Profile。
3. **禁止版本开关与旧版本拒载**：不引入 `RuntimeStateRecord` 现行 Schema 版本常量递增开关；`RuntimeStateRecord` 维持现有平铺结构与 `//workorch:gen value_ops`。
4. **移除失实的 `C2 Tool-Calling` 假设**：WorkOrch 通过强类型 JSON Schema `RuntimeSemanticPlanDocument`（`C0–C2`）与 `OwnerCatalog` / `ImplementationWork`（`C3`）协作，并非模型 `file_`/`shell_`/`git_` 函数调用协议；不在 `C2` 虚构工具掩码层。
5. **不旁路 `all_of` 与既有终审门禁**：不新增平行 LLM 终审 Verifier Topic（`/llm/runtime/clean-context-verify/evaluate`），也不引入由操作员豁免失败 `all_of` 项的旁路通道；终审继续依托 `SM-2 DefinitionAssessment`、`CoverageEvidenceBinding` 与 `SM-4 ValidateRuntimeTerminalProofMaterial`。
6. **维持 `AGENTS.md` 完整权威与 `248` Topic 实账**：不裁剪根 `AGENTS.md`；核实 `blocks/catalog`（`17` Topics）与 `kernel/governance`（`21` Topics）不存在可随手删减的冗余写命令，全方案保持 **零新增 EventHub Topic（`248 <= 250`）**。

### 1.3 三阶段收口拓扑与 Topic 零增量账本

| 阶段 | 范围定位 | 交付切片内容 | EventHub Topic 变动 |
| :--- | :--- | :--- | :--- |
| **`Phase H0`** | 运行部署与 `P0` 实盘验收规程（非代码改动） | 基于最新 `master` 部署真实实例，配合 `workorch_validation/` 受保护边界及三方证据核查推进 83-CWI Go 项目闭环与 `TODO.md` `P0 / RT-001` 签收（报告入本地未跟踪 `docs/validation-reports/`） | `0`（**`248`**） |
| **`Phase H1`** | 本期直接落地四项零 Topic 核心硬化（`H1-1 ～ H1-4`） | 1. **`H1-1`**：阻塞澄清工单 `implementation_work_information_required` 前置注入确定性工作进度事实（防长文本截断），治理适配器同步写入 `subjectRef`/`requestedAction` 至 `Ticket.Context`，并在 `workorchprojectioncontract.Decision` 与 `readmodelprojection` 增加弱只读展示字段 `ActionableSummary`；<br>2. **`H1-2`**：`workorchruntimecontract` 新增 `RuntimeImplementationRepeatedWorkOrdinals`，经 `SemanticWorkContext` 挂载至 `RuntimeSemanticWorkContext`（仅投影至 `C3.workContext`），显式暴露重访轮次以抑制 `A->B->A` / `A->B->C->A` 振荡，保持既有 `RuntimeSemanticPlanManifest` 历史哈希与 `C0–C2` `stablePrefixHash` 零漂移；<br>3. **`H1-3`**：`blocks/shell` 适配层增补 `os.Exit` / `syscall.Exit`（含别名、点导入与函数值引用）及 `//nolint` / 行内 `#nosec` 静态防绕行检查与行号精确定位；<br>4. **`H1-4`**：固化回归测试验证 `a977760` 严格历史截断下当前轮 `CheckFailures` 完整失败堆栈 100% 原样保留 | `0`（**`248`**） |
| **`Phase H2`** | 延期演进（严格待 `SD-001` Go 实盘前置条件满足后启动） | 在 `blocks/shell` 内部收口语言中立 `DeliverableProbeDriver`（先迁移 Go，再逐语言扩展）及可选多模态探针/沙盒隔离后端，不突破 `<= 250` Topic 预算，不侵入 `orchestrator` 核心 | 待 `SD-001` 立项时核算 |

---

## 2. `Phase H0`：部署实盘与 `P0 / RT-001` 验收运行规程（Operational Runbook）

在完成本方案 `Phase H1` 合入并构建部署后，针对根目录 `TODO.md` 的 `P0 / RT-001` 与 `SD-001` 启动前置条件执行以下外围运维与验收规范（**不改动 `.workorch-data/` 或代码内核心语义**）：

1. **既有受管目录分层保护验证**：确认受保护测试基准（`workorch_validation/`）由现有 `blocks/file` 与 `blocks/shell` 只读保护机制接管，模型只可在普通源码与常规单元测试中实施变更；任何篡改受保护基线、触发 `t.Skip` 或写入工作区外/只读快照的行为均由 Stage 3 契约违例诊断阻断并定位行号。
2. **当轮原始诊断与证据保真核查**：按 `docs/00-core/runtime-stage-contract.md` 核查真实部署 Run 的 `llmaudit` 请求/响应记录、`run.json` 与 Blob SHA-256 完整性，以及 Run / Result / TUI / Web 三端投影状态一致；原始诊断与受限证据归档至 `.workorch-data/validation/`（Git 忽略），书面汇总报告写入本地 `docs/validation-reports/`（确保 `git ls-files -- docs/validation-reports` 始终为空）。
3. **`TODO.md` 核销时机**：仅在真实部署实例产出经过逐项验收与独立执行证据支撑的正式 `accepted` `Result` 后，再更新 `TODO.md` 中的 `P0 / RT-001` 与 `SD-001` 4 条前置复选框。

---

## 3. `Phase H1`：四项零 Topic 代码收口详细设计（`H1-1 ～ H1-4`）

### 3.1 `H1-1`：阻塞治理升级的高信噪比事实投影（`SM-2` + Track B 只读投影）

- **现状缺口**：当模型在 `ImplementationWork` 阶段提交 `implementation_inconclusive`（`semantic_information_missing`）时，`orchestrator/biz/runtime/implementation_work_information.go` 生成的 `ExternalDependency.Reason` 仅包含 `CWI`、`targets`、`question`、`remainingWork`；操作员或上游审查者无法直接看到当前 CWI 已执行的真实轮次数、去重状态数及重复状态次数，且 `workorchprojectioncontract.Decision` 缺乏强类型抽取出的可操作索引摘要字段（`ActionableSummary`）。
- **设计收口**：
  1. 在 `internal/modules/kernel/orchestrator/biz/runtime/implementation_work_information.go` 新增纯计算辅助函数 `summarizeImplementationWorkFacts(a RuntimeAggregate, cwi common.CoverageWorkItemID)`，基于既有 `a.ImplementationWork.Rounds` 统计该 CWI 的已完成有效工作轮次（`completedRounds`）与去重完整资源状态数（`distinctStates`），连同当前 `stage`（`input_revision` vs `implementation_work`）与 `repeatedStates` 前置于 `CWI <id>` 与 `targets` 之后、模型自由文本 `question` / `remainingWork` 之前注入 `Reason`（继续严格遵守 `RuntimeValidationInputReviewMaxReasonBytes` UTF-8 安全上限，截断时优先保留 owner 指标，不改变既有 `Goal/DoD`、权限或预算）。
  2. 在 `internal/modules/kernel/governance/biz/decision_runtime_governance_adapter.go` 从 `OpenRuntimeGovernanceRequestCommand.Dependency` 将 `subjectRef` 与 `requestedAction` 写入 `Ticket.Context`；并在 `internal/pkg/workorchprojectioncontract/governance.go` 新增弱只读展示结构体 `GovernanceActionableSummary`（标注 `//workorch:gen value_ops=clone`），挂载于 `Decision.ActionableSummary`：
     - `SubjectRef`、`RequestedAction`、`CoverageWorkItemID`、`FailureClass`、`FailureSignature`、`AllowedRecoveryActions`；
     - 在 `internal/modules/application/workorchd/biz/appservice/readmodelprojection/decision_projection.go` 由现有 `item.Context`、`FailureClass`、`FailureSignature`、`AllowedRecoveryActions` 确定性投影填充，并在 `projectDecisionView` 中执行 detached clone 复制（所有字段均为空时返回 `nil`），严禁将展示字段反向回灌为权威输入。

### 3.2 `H1-2`：多步状态振荡显式感知（`RepeatedWorkPriorOrdinals`，`SM-2` / `SM-3` `C3.workContext`）

- **现状缺口**：`internal/pkg/workorchruntimecontract/runtime_implementation_repetition.go` 中的 `RuntimeImplementationRepeatedWorkStates` 已能捕获任意跨步精确回到同一完整资源状态的循环（如 `A -> B -> A`、`A -> B -> C -> A`），但仅向模型暴露整型次数 `RepeatedWorkStates`，未告知具体重访了哪些历史轮次序号，也未保留不随累计轮次上限停止的原则。
- **设计收口（零累计轮次上限、`Manifest` 历史哈希零破坏、`C0–C2` 前缀冻结）**：
  1. 在 `runtime_implementation_repetition.go` 新增纯函数 `RuntimeImplementationRepeatedWorkOrdinals(preview, rounds) []int`，使用与 `RuntimeImplementationRepeatedWorkStates` 完全一致的完整资源状态等价判定，按升序去重返回与当前观察状态完全一致的历史已完成正整数轮次 `Ordinal` 列表。
  2. 在 `internal/pkg/workorchruntimecontract/runtime_implementation_work_context.go` 的 `RuntimeSemanticWorkContext`（而非已密封并参与历史逐条哈希重验的 `RuntimeSemanticPlanManifest`）增加 `RepeatedWorkPriorOrdinals []int`（`json:"repeatedWorkPriorOrdinals,omitempty"`），同步扩展 `Clone` 与 `Validate`，确保运行中旧 Run 原位 Resume 不发生历史 Manifest 哈希失配。
  3. 在 `internal/modules/kernel/orchestrator/biz/runtime/semantic_work_context.go` 的 `SemanticWorkContext` 中为重复状态轮次确定性填充 `RepeatedWorkPriorOrdinals`，并在 `internal/modules/blocks/llm/biz/`（`runtime_semantic_shared_work.go` 与 `runtime_semantic_snapshot_wire.go`）无损压包/展开投影至 `C3.workContext`；`C0`、`C1`、`C2` 提示词与 Schema 保持零变更，验证 `stablePrefixHash` 完全不变。

### 3.3 `H1-3`：`blocks/shell` 适配层静态防绕行守卫增强

- **现状缺口**：`blocks/shell/biz/validation_input_conjunction.go` 与 `validation_input_contract_violation.go` 已阻断 `init` / `TestMain` / `cgo` / 未列示测试与运行期 `t.Skip` / 越权写盘 / 裸 `make` / 裸 `go build`，但受保护验证源码仍可能通过 `os.Exit(0)`（或 `syscall.Exit(0)`、别名、点导入或函数值引用）提前终止测试进程，或嵌入 `//nolint` / 行内 `#nosec` 抑制注解削弱静态核查。
- **边界约束**：不修改 `orchestrator` 核心（保持核心语言中立），且不在输入声明准入阶段阻断 `t.Skip`（保留 `TestShellStage3ProtectedInputContractViolationsAcrossProtocols` 对运行期 `validation_project_test_skipped` 的端到端验证契约）。
- **设计收口（严格限定于 `internal/modules/blocks/shell/biz/`）**：
  1. 在 `native_check_structure.go` 解析受保护 Go 测试源文件时开启 `parser.ParseComments`，并在 `validation_input_conjunction.go` 新增 `shellValidationInputHasBypassDirectiveOrExit(file *ast.File) bool`（同步在 `shellConjunctiveInputContentRequirements` 写明禁止项）：
     - 扫描注释抑制指令：`//nolint`、`// nolint`、`/*nolint`、`/* nolint` 及注释行内任意词边界处的 `#nosec`（不误伤普通英文注释如 `// verify exit status`）；
     - 扫描退出引用：通过共享辅助 `shellNodeExitPackage` 检查 `"os"` 与 `"syscall"`（含自定义别名、点导入 `.`、直接调用与函数值赋值）对 `.Exit` 的引用；
     - 在 `shellConjunctiveInputDeclarations`、`shellIsolatedInputDeclarations` 与 `shellEntrypointSupplementDeclarations` 统一执行拒收。
  2. 在 `validation_input_contract_violation.go` 的 `scanShellStage3ViolationFile` 增补对 `os.Exit` / `syscall.Exit` 调用的行号扫描，当出现 `validation_project_test_empty` 或 `validation_native_source_execution_incomplete` 时精准定位绕行位置。

### 3.4 `H1-4`：`a977760` 严格历史截断的当轮失败堆栈回归护栏

- **现状缺口**：`a977760` 对已退役 `FailureInputReview` 分支实施了严格历史截断；需固化自动化合同回归，防止后续迭代在裁剪已退役分支时误伤当前活跃轮次刚刚观测到的完整 `CheckFailures` / `AssertionText` / `FailureLocations` / `OutputExcerpt`。
- **设计收口**：在 `internal/modules/kernel/orchestrator/biz/runtime/validation_failure_input_review_test.go` 增加专项回归测试 `TestFailureInputReviewStrictHistoryCutoffPreservesCurrentRoundFailureStack`，显式构造同时携带“已退役历史代次旧失败断言”与“当前活跃代次完整多条失败堆栈”的聚合体，验证 `SemanticExecutionFeedback` 严格剔除已退役代次旧文本的同时 100% 原样保留当前活跃代次全部失败详情。

---

## 4. `Phase H2`：多语言与多模态探针演进方向（延期，等待 `SD-001` 前置条件）

遵照 `TODO.md` 中 `P2 / SD-001` 的前置顺序，本阶段在 Go 83-CWI 实盘未完全闭环前**严禁提前动工**；待满足前置条件后按以下严格隔离路线推进：

1. **在 `blocks/shell` 内部收口 `DeliverableProbeDriver`（保持 Core 中立）**：将现行分散于 `blocks/shell/biz/` 的 Go 项目探测与 `go-test-json` 解析迁入显式版本化适配器（`code/go-v1`），再按“语言 + runner + 版本 + 证据能力”逐一扩展第二受支持语言或文档探针。
2. **按需评估隔离与多模态附件边界**：在现有本地禁软链沙盒闭环外评估容器/MicroVM 与出站凭证代理；仅在有明确协议需要且 Topic 增量守恒（全仓继续 `<= 250`）的前提下扩展独立读取边界，持续恪守原始 bytes 保全与 `C0–C2` 前缀稳定性。

---

## 5. `Phase H1` 原子实施与验证门禁总表

| 切片 ID | 涉及状态机 | 改动落点文件 | 关键回归验证与 CI 门禁 |
| :--- | :--- | :--- | :--- |
| **`H1-1`** | `SM-2` / `SM-4` | `orchestrator/biz/runtime/implementation_work_information.go`、`governance/biz/decision_runtime_governance_adapter.go`、`workorchprojectioncontract/governance.go`、`workorchd/biz/appservice/readmodelprojection/{decision_projection,projection_contract_views}.go` + 对应 `*_test.go` | `go generate ./internal/pkg/workorchprojectioncontract/...`；`governance`、`implementation_work_information_test.go`（含截断保真）与 `readmodelprojection` clone/投影单测 |
| **`H1-2`** | `SM-2` / `SM-3` (`C3.workContext`) | `workorchruntimecontract/runtime_implementation_repetition.go`、`workorchruntimecontract/runtime_implementation_work_context.go`、`orchestrator/biz/runtime/semantic_work_context.go`、`blocks/llm/biz/{runtime_semantic_shared_work,runtime_semantic_snapshot_wire}.go` + 对应 `*_test.go` | 多步状态重访单测、`WorkContext.Validate` 校验、实跑 `SemanticWorkContext` 与 `C0–C2` `stablePrefixHash` 零漂移回归 |
| **`H1-3`** | `blocks/shell` 适配层 | `blocks/shell/biz/native_check_structure.go`、`validation_input_conjunction.go`、`validation_input_contract_violation.go` + 对应 `*_test.go` | `os.Exit`/`syscall.Exit`（含别名）与 `//nolint`/`#nosec` 拒收测试 + Stage 3 既有 `t.Skip` 契约零破坏 |
| **`H1-4`** | `SM-2` / `SM-3` | `orchestrator/biz/runtime/validation_failure_input_review_test.go` | `TestFailureInputReviewStrictHistoryCutoffPreservesCurrentRoundFailureStack` 100% 绿灯 |
| **全仓封门** | 全链路 | 含 `internal/modules/kernel/orchestrator/readme.md` | `expectedProductionTopicCount == 248`、`make fmt-check`、`make vet`、`make verify-boundary-contract`、`GOTEST_FLAGS="-parallel=2" GOTEST_TIMEOUT=20m make test`、`make build`、`git ls-files -- docs/validation-reports` 为空 |
