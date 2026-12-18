# WorkOrch 执行回路收敛与回归闭环完整收口方案

* **Status**: `active`（唯一当前收口实施计划，**不构成**规范性 SoT；规范性语义以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md)、[语义收敛专题](../00-core/runtime/semantic-convergence.md)、[`kernel/orchestrator/readme.md`](../../internal/modules/kernel/orchestrator/readme.md)、[`blocks/shell/readme.md`](../../internal/modules/blocks/shell/readme.md) 及对应 typed 契约包为准；随 Phase 1～4 同步刷新规范与代码）
* **Type**: `implementation-plan`
* **Document Version**: `v1.0`
* **Last Verified**: `2026-12-17`
* **核验代码基线**: `master` 分支 `HEAD = 47bf95aa5`（16 个框架单元，4 个领域契约包，生产 EventHub topic `<= 250`）
* **实盘诊断依据**: `ws-2d7c3761349022e84336f29fc78a0fa7d1b2d92e1d8850ece277ef5897afabce` / `run-022`（61 项 CWI）只读快照与离线 CPU profile（`/tmp/workorch-validation/run022.prof`）

---

## 1. 实测根因全景（R1–R4）

| 编号 | 问题域 | 实测现象与量化证据 | 精确源码落点 |
| --- | --- | --- | --- |
| **R1** | **单次 `aggregate.Validate()` 四次方级 CPU 悬崖** | 对 `run-022`（72.8 MB 展开快照，含 2 条 `RepairSurfaceConfirmations`、84 条 `EvidenceApplicabilityObservations`、~80 条已接受证据）运行 `BenchmarkPersistedRuntimeValidation` 实测：**`67.07s/op`、`16.36 GB/op`、`51.1M allocs`**。CPU profile 显示 **`96.4%`（`127.89s / 132.67s`）** 耗时集中在 `confirmedRepairFreshValidationConsumed -> repairDirectiveEvidenceSatisfied -> queryRuntimeEvidenceApplicability`：<br>① 每次校验对每条历史 repair 遍历全部 84 条 `EvidenceApplicabilityObservations` 前缀；<br>② `repairDirectiveEvidenceSatisfied` 先在行 197/203 对全部历史证据执行全量 JSON+SHA256 适用性校验，直到行 213 才过滤 `EvidenceRevisionAfter(evidence.Revision, baseline)`。 | [`candidate_evidence_repair_transaction.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_evidence_repair_transaction.go)、[`repair_directive.go`](../../internal/modules/kernel/orchestrator/biz/runtime/repair_directive.go)、[`runtime_evidence_applicability_observation.go`](../../internal/pkg/workorchruntimecontract/runtime_evidence_applicability_observation.go) |
| **R2** | **主 Loop 在修复中途打断焦点闭环并全量销毁 Binding** | ① `cwi-037` 首轮修改 `stream_proxy.go` 与 `server.go` 刚落盘、尚未通过复验，主 Loop 就在 `rev 1080` 触发全局适用性复核，把 38 项已结算 CWI 全部打回重开（`40/61 -> 2/61`）。<br>② `reopenRuntimeCWIs` 一刀切清空 `CurrentBindingRef = nil`、`LastAssessmentID = ""`，导致每项必须重走 `Semantic Planning (LLM) -> Validation -> LLM Assessment`（复杂度 $O(N^2)$）。 | [`reducer.go`](../../internal/modules/kernel/orchestrator/biz/runtime/reducer.go)、[`evidence_applicability_transition.go`](../../internal/modules/kernel/orchestrator/biz/runtime/evidence_applicability_transition.go)、[`cwi_ledger.go`](../../internal/modules/kernel/orchestrator/biz/runtime/cwi_ledger.go) |
| **R3** | **`blocks/shell` 包闭包退化与单 CWI 强绑 61× 全仓回归** | ① 38 项重开 CWI 中 33 项因被依赖包（`internal/gateway`）内项目自有测试 `resource_bounds_test.go` 导入 `os/exec`，`package_closure` 退化为 `resolveShellProjectGoModuleClosure`，把 `cmd/gateway/main.go` + 全模块 23 个文件绑入每项 `OwnerRevisionSet`。<br>② `shellProjectExecutionStages` 为每项 CWI 串联执行 4 阶段（`project-build`、`project-test`、`project-race`、`reviewed-cwi-behavior`），未利用 `shellProjectSharedStages` 做同基线批量共享回归。 | [`validation_project_package_closure.go`](../../internal/modules/blocks/shell/biz/validation_project_package_closure.go)、[`validation_project_conjunction.go`](../../internal/modules/blocks/shell/biz/validation_project_conjunction.go)、[`validation_project_conjunction_runner.go`](../../internal/modules/blocks/shell/biz/validation_project_conjunction_runner.go) |
| **R4** | **性能/时延验收被迫携带 `-race -covermode=atomic` 插桩** | `shellProjectReviewExecutionPlan` 与 `runShellProjectConjunctionShared` 对 Stage 3 固定叠加 `-race` + `-covermode=atomic` + `process_behavior`。`cwi-037`（loopback 20ms P95 SLO）在插桩下两次实测 `21.138ms` 与 `20.861ms`，以约 1ms 误差失败并反复触发修改 `server.go`，成为 R2/R3 全局震荡的直接导火索。 | [`validation_project_execution_plan.go`](../../internal/modules/blocks/shell/biz/validation_project_execution_plan.go)、[`validation_project_conjunction_runner.go`](../../internal/modules/blocks/shell/biz/validation_project_conjunction_runner.go) |

---

## 2. 设计红线与循环模型（`输出 -> 验证 -> 收口 -> 回归`）

1. **状态机与模块边界**：严格遵循 `SM-1`（`blocks/run`）、`SM-2/3/4`（`kernel/orchestrator`）和 `go-multi-module-dev`（16 运行单元、跨 owner 仅走 concrete typed EventHub、生产 topic `<= 250`），不新增第五状态机、运行单元或跨 owner facade。
2. **Core 业务中立**：Orchestrator Core 不出现 Go/语言/测试参数/插桩常量；包闭包、四阶段拆分、共享前序阶段与时延测量协议全部归属 `blocks/shell` 与 Profile。
3. **单一当前合同与零假 credit**：不引入历史版本开关或旧分支；依赖发生真实变化的 CWI 必须在新代码基线上真实再验证通过才可恢复 `settled`，终态交付前仍严格要求 100% CWI 为当前基线 `settled` 且项目级全量回归门禁通过。

```text
焦点闭环（单 CWI 稳定推进，屏蔽外部重开震荡）
  输出（state_change / repair） -> 本焦点独立验证（validation） -> 本焦点收口（assessment -> settled）
        │
        ▼ （焦点收敛或进入回归窗口）
跨 CWI 回归闭环（确定性、零冗余 LLM）
  适用性观察（EvidenceApplicabilityObserved）
    ├─ 依赖未变                       -> 保持 settled
    ├─ 仅依赖内容变化且契约/Binding未变 -> regression_pending（State=open，保留 CurrentBindingRef）
    └─ Definition/Binding/目录契约失效 -> reopened（清空 Binding，重新语义规划）
        │
        ▼
  确定性批量回归（CompiledValidation / owner 共享前序阶段的批量再验证）
    ├─ 回归通过 -> 以新基线真实 receipt 续期为 settled（0 次 LLM 规划，0 次冗余 LLM 评估）
    └─ 回归失败 -> 仅失败项转 reopened + 精确诊断，重新进入上方焦点闭环（其余已通过项不受连坐）
        │
        ▼
终态交付门禁：100% CWI 为当前基线 settled + 当前基线项目级 build/test/race 回归通过 -> Result -> Workspace -> Run 三 ACK
```

---

## 3. 分阶段实施路线与验收门禁

### Phase 0：规范与计划索引（本阶段）
* 落盘本收口方案至 `docs/plans/workorch_loop_regression_and_closure_design.md`，并在 [`docs/plans/README.md`](README.md) 建立直接索引。
* 后续 Phase 1～3 每次改动合同或行为时，同步刷新对应权威规范：[`docs/00-core/runtime-stage-contract.md`](../00-core/runtime-stage-contract.md)、[`docs/00-core/runtime/semantic-convergence.md`](../00-core/runtime/semantic-convergence.md)、[`internal/modules/kernel/orchestrator/readme.md`](../../internal/modules/kernel/orchestrator/readme.md)、[`internal/modules/blocks/shell/readme.md`](../../internal/modules/blocks/shell/readme.md)。

### Phase 1（P0 性能止血）：消除 `aggregate.Validate()` 67s 四次方 CPU 悬崖
* **改动范围**：[`repair_directive.go`](../../internal/modules/kernel/orchestrator/biz/runtime/repair_directive.go)、[`candidate_evidence_repair_transaction.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_evidence_repair_transaction.go) 及相关单测。
* **收口内容**：
  1. `repairDirectiveEvidenceSatisfied` 先执行 $O(1)$ 观察无关必要条件剪枝（`kind`、非空 `CoverageWorkItemIDs`、post-baseline、`TargetRefs` 交集）且单 kind 命中后跳过同类、全部满足后早退，仅对合格候选调用 `RuntimeEvidenceHasProofApplicabilitySince` 与 lineage 归属校验。
  2. `confirmedRepairFreshValidationConsumed` 先单趟扫出候选 `candidateKinds` / `candidateIDs`，候选集不足时直接返回 `false`；历史前缀扫描仅访问 `SourceEvidenceID` 命中 `candidateIDs` 的有效观察。
* **验收门禁**：
  * `go test -race -count=1 ./internal/modules/kernel/orchestrator/biz/runtime -run "Test.*Repair|Test.*ConfirmedRepair|Test.*Directive"` 通过；
  * 对 `/tmp/workorch-validation/run-022-expanded.json` 重跑 `BenchmarkPersistedRuntimeValidation` 并生成 `run022-after-p1.prof`，若仍存在 >2s/op 次级热点则一并识别并在进入 Phase 2 前收口（目标 `< 1s/op`）。

### Phase 2（P0 `blocks/shell` 收口）：闭包收敛、批量共享前序与时延/插桩解耦
* **改动范围**：`internal/modules/blocks/shell/biz/`、`internal/modules/blocks/shell/pkg/events/`（如需批量验证契约）、`internal/modules/blocks/shell/readme.md`。
* **收口内容**：
  1. **生产源码包闭包（`validation_project_package_closure.go`）**：计算 CWI 行为测试包依赖时仅对测试包自身及非测试生产源码传依赖做纯度与 `go list` 闭包分析，避免目标包内无关 `*_test.go`（如 `resource_bounds_test.go`）将全模块与 `cmd/` 拖入本 CWI 的 `OwnerRevisionSet`；仍严格保证沙箱实际复制文件与 `OwnerRevisionSet` 1:1 一致。
  2. **拆解单 CWI 行为验证与项目级共享回归**：单 CWI 行为验证只执行本 CWI 闭包内编译与 `reviewed-cwi-behavior`；同代码基线多 CWI 回归启用 `shellProjectSharedStages` 共享 1 次 `project-build / project-test / project-race`，各自独立执行行为检查并产出各自精确 `OwnerRevisionSet` 与 receipt；终态交付前强制执行项目级全量回归门禁。
  3. **性能/时延测量与插桩分离**：对显式声明时延/性能基准的协议，纯净测量子阶段（无 `-race` 与 `-covermode=atomic`）与竞态/覆盖证明子阶段（`-race` + 行为覆盖触达）拆分并以 `all_of` 合取，既防伪失败又保竞态与防空测底线。
* **验收门禁**：`blocks/shell` 全量测试与竞态测试通过，覆盖“无关 `*_test.go` 含 `os/exec` 不再扩包”“修改无关包不使 CWI 失效”“时延基准在干净测量 + 独立 race/覆盖双合取下稳定通过”。

### Phase 3（P0 Orchestrator + Contract + Projection）：`regression_pending` 与确定性批量回归闭环
* **改动范围**：`internal/pkg/workorchruntimecontract/`、`internal/modules/kernel/orchestrator/`、`internal/pkg/workorchprojectioncontract/`、`web/workorch-console/` 及 Core 文档与组件 README。
* **收口内容**：
  1. **焦点修复期隔离**：当前焦点处于确认修复/复验闭环期间不提前触发跨 CWI 重开，仅在焦点收口或回归窗口统一检查适用性。
  2. **新增 `RuntimeCWIConvergenceStateRegressionPending`（`regression_pending`）**：保持 `State = open`、保留 `CurrentBindingRef` 与已封存 `RuntimeAssessmentAdjudication` 谱系、记录 `ReopenLineage`；仅契约/Binding 真正失效或后续确定性回归实际失败才转为 `reopened`。
  3. **确定性批量回归与诚实续期**：SM-3 直接按保留的 `CurrentBindingRef` + `CompiledValidation` 生成确定性回归验证 dispatch（零 LLM 规划）；SM-2 验证新 receipt 通过且 `OwnerRevisionSet` 绑定当前基线后直接续期为 `settled`（零冗余 LLM 评估）；Carryover 同步支持“契约未变但共享文件变化的前驱已结算 CWI 直接进入 `regression_pending` 批量回归”；Projection 与 Web 明确展示待回归态且严格守住 100% `settled` 终态门禁。
* **验收门禁**：SM-2/3/4 转换、不变量、幂等/重启、stale/duplicate、crash-window、未清零 `regression_pending` 禁止 `complete` 终态测试全通过。

### Phase 4：全仓门禁与实盘验证闭环
* 执行 `make fmt-check vet verify-boundary-contract`、`make test`、`make verify-ci-mvp-file`、`make build`。
* 部署并重启 `ws-2d7c3761349022e84336f29fc78a0fa7d1b2d92e1d8850ece277ef5897afabce`，实盘核验：修改共享文件不再清空历史 Binding 或重跑 38× LLM 规划/评估、批量确定性回归自动续期、单 `StateRevision` CPU 回归亚秒级、Goal/DoD 稳定收敛至 `61/61`。

---

## 4. 实施与验证收口记录

### 已落盘核心改动
1. **Phase 1 & 1b（R1 CPU 悬崖收口）**：
   - [`repair_directive.go`](../../internal/modules/kernel/orchestrator/biz/runtime/repair_directive.go)、[`candidate_evidence_repair_transaction.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_evidence_repair_transaction.go)、[`runtime_evidence_applicability_observation.go`](../../internal/pkg/workorchruntimecontract/runtime_evidence_applicability_observation.go) 与相关单测完成 O(1) 前置剪枝与 `CandidateIDs` 精准前缀过滤；`run-022` 基准验证由 `67.07s/op` 收口至 `1.587s/op`。
2. **Phase 2 R4（`blocks/shell` AST 时延 Stage 3）**：
   - [`validation_timing_detection.go`](../../internal/modules/blocks/shell/biz/validation_timing_detection.go) 与相关执行计划／合取运行器及 [`blocks/shell/readme.md`](../../internal/modules/blocks/shell/readme.md) 完成洁净测量子阶段与 `-race` 证明拆分，`blocks/shell` `-race` 回归通过。
3. **Phase 3A（Focus Repair Isolation）**：
   - [`evidence_applicability_transition.go`](../../internal/modules/kernel/orchestrator/biz/runtime/evidence_applicability_transition.go) 与 [`candidate_request_session.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_request_session.go) 新增 `runtimeFocusRepairInProgress`、`runtimeEvidenceTargetsCurrentFocus`、`runtimeEvidenceApplicabilityDeferred` 与 `runtimeApplicabilityGenerationPendingForActiveScope`，在单一焦点在途修复期间隔离非当前焦点 CWI 的跨 CWI `EvidenceApplicability` 读取、prerequisite 拦截与请求阻塞；[`evidence_applicability_transition_test.go`](../../internal/modules/kernel/orchestrator/biz/runtime/evidence_applicability_transition_test.go)（`TestFocusRepairIsolationDefersOnlyOtherCWIs` 等）通过。
4. **Phase 3B + 3C（确定性回归评估 `CompiledAssessment` / `RuntimeInternalEventAssessmentCandidateCompiled`）**：
   - [`runtime_deterministic_assessment.go`](../../internal/pkg/workorchruntimecontract/runtime_deterministic_assessment.go)（`CompileRuntimeDeterministicAssessmentCandidate`、`ValidateRuntimeCompiledAssessmentAttempt`、`RuntimeCompiledAssessmentAttempt`）与 [`runtime_state.go`](../../internal/pkg/workorchruntimecontract/runtime_state.go)、[`runtime_raw_equal.go`](../../internal/pkg/workorchruntimecontract/runtime_raw_equal.go)、[`runtime_dispatch_manifest_lineage.go`](../../internal/pkg/workorchruntimecontract/runtime_dispatch_manifest_lineage.go) 等接入确定性回归裁定前像及与 `CompiledValidation` 互斥门禁。
   - Orchestrator SM-2/SM-3（[`candidate_dispatch_transition.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_dispatch_transition.go)、[`internal_event_contract.go`](../../internal/modules/kernel/orchestrator/biz/runtime/internal_event_contract.go)、[`runtime_mainline.go`](../../internal/modules/kernel/orchestrator/biz/runtime_mainline.go)）实现零 LLM `need_assessment` 编译、CAS 结算与普通路径回退；主线端到端测试 [`runtime_deterministic_regression_mainline_test.go`](../../internal/modules/kernel/orchestrator/biz/runtime_deterministic_regression_mainline_test.go) 证明重开通过路径在 `coverage_order`/`proof_batch`/`need_validation`/`need_assessment` 全部 **0 LLM 调用**、记录 `CompiledAssessment` 并完成三方终态 `Result` 交付，重开失败路径 0 `CompiledAssessment` 并洁净进入失败处理。
5. **Phase 3D（Projection / TUI / Web 进度澄清）**：
   - [`runtime_progress.go`](../../internal/pkg/workorchprojectioncontract/runtime_progress.go) 新增 `TotalCWICount` 与 `DeferredRevalidationCWICount`，同步至 [`readmodelprojection`](../../internal/modules/application/workorchd/biz/appservice/readmodelprojection/progress_runtime.go)、[`tui`](../../internal/services/workorch/service/tui/view.go) 与 [`web/workorch-console/src/types.ts`](../../web/workorch-console/src/types.ts)。
6. **Phase 3E（规范同步）**：
   - 同步 [`internal/modules/kernel/orchestrator/readme.md`](../../internal/modules/kernel/orchestrator/readme.md)、[`docs/00-core/runtime-stage-contract.md`](../00-core/runtime-stage-contract.md) 与 [`docs/00-core/runtime/semantic-convergence.md`](../00-core/runtime/semantic-convergence.md)。

### 已验证门禁结果（Phase 4）
- `make fmt-check && make vet && make verify-boundary-contract`：通过（退出码 0）。
- `go test -p=1 -timeout=20m -count=1 ./...`：全仓库 Go 测试全量通过（退出码 0，包含 `workorchruntimecontract` `14.797s`、`orchestrator/biz/runtime` `150.202s`、`internal/integration` `283.499s`、`activationports` `1.108s` 等）。
- 定向 `-race` 验证：`workorchruntimecontract/... -run "TestCompileRuntimeDeterministicAssessment|TestValidateRuntimeCompiledAssessment"`（`1.615s`）、`orchestrator/biz/runtime -run "TestApplicabilityReadsConsumeCommittedOwnerResults|TestFocusRepairIsolation|TestDeterministicAssessment"`（`4.219s`）、`orchestrator/biz -run "TestDriveRuntimeDeterministicRegression"`（`8.542s`）、`orchestrator/biz -run "TestRuntimeFileBackedFocusScopedTargetsStayRetiredAcrossDurableWrites|TestRuntimeFileBackedNextProofBatchSettlesTargetSelectionBeforeProvider"`（`38.179s`）、`activationports -run TestBuiltinSoftwareDevProfilePassesDefinitionAdmissionBeforeRun`（`1.155s`）、`projectioncontract` / `readmodelprojection` / `tui` `-race` 均通过。
- `make console-build` 与 `go build -o /tmp/workorch-validation/workorch ./application/workorch`：通过（退出码 0）。
- `make verify-ci-mvp-file`：内部全部 Go 契约与 `internal/integration` `TestImplementationWork*` 回归通过（`254.776s`），末尾 `./scripts/verify-workorch-http.sh` 因当前工作区未启动 `127.0.0.1:8080` 服务进程返回 `curl: (7)`（需由部署实例或 `--server` 托管环境单独启动服务后再跑 HTTP 探活及实盘 `run-022`/目标 Workspace 复测）。

---

## 5. 线上 `run-023` 收口增补（P0-1 / P0-2 / P1 / P2）

### 实盘观察（`run-023` on `e4ec410b6`）
- `run-023` 从 `run-022` 重启后，跨 `StateRevision = 1814` 单调收敛 **`2/61 -> 60/61`（98.4%）**，耗时约 3.5 小时；无 67s CPU 悬崖、无全局 reopen 震荡（仅 `cwi-060` 1 次局部 reopen）、`cwi-037` 首次即通过、`CompiledValidation = 58` 次零 LLM 复用、156 次物理 LLM 调用（`known=149`, `unknown=7` 全为 0 token 失败请求）原生缓存命中率 **`15,713,404 / 19,190,120 = 81.9%`**。
- 最终在最后一项 `cwi-061`（`slice-version-control-snapshot-001`）因 `runtime_contract_defect`（`confirmed repair operation "op-0002-..." has no sealed target`）失败，同时 live `pprof` 与重启请求暴露出全链路 4 项收口点。

### 已落盘全链路收口
1. **P0-1（SM-2/3 非修复 `StateChange` 误伤修复）**：[`candidate_evidence_repair_transaction.go`](../../internal/modules/kernel/orchestrator/biz/runtime/candidate_evidence_repair_transaction.go) 中 `confirmedRepairCommitmentRequiredFromRejectedEvidence`（并同步独立参照实现 [`repair_source_projection_reference_test.go`](../../internal/modules/kernel/orchestrator/biz/runtime/repair_source_projection_reference_test.go)）改为先按当前 dispatch `FocusID`/`EvidenceRevision` 精确筛选匹配的 `Rejected` validation 事实及源观察/修复面 owner 后再校验 `confirmedRepairDispatchTargets`，避免早期无关焦点的 rejected validation 阻断目标为空（`git/write` `init`/`commit`）或多 owner 普通 `need_state_change` 派发。
2. **P0-2（`git/write` `add` 唯一权威合同对齐）**：
   - [`runtime_operation_contract.go`](../../internal/pkg/workorchruntimecontract/runtime_operation_contract.go) 在 `RuntimeOperationVariantContract` 新增 `RequireTargetRefs`（带 `json:",omitempty"`，零值不改变历史持久化 JSON 字节）并于 `git/write` `add` 置 `true`（同步静态契约版本编码与生成值操作），使 SM-3 [`runtime_candidate_wire_contract.go`](../../internal/pkg/workorchruntimecontract/runtime_candidate_wire_contract.go)、候选解码/语义校验（[`runtime_candidate_payload_manifest.go`](../../internal/pkg/workorchruntimecontract/runtime_candidate_payload_manifest.go)、[`candidate_contract_manifest_semantics.go`](../../internal/pkg/workorchruntimecontract/candidate_contract_manifest_semantics.go)）、SM-2 [`runtime_coverage_evidence_binding.go`](../../internal/pkg/workorchruntimecontract/runtime_coverage_evidence_binding.go) 与 [`runtime_candidate_schema.go`](../../internal/modules/blocks/llm/biz/runtime_candidate_schema.go) 统一要求可用目标：[`candidate_contract_manifest.go`](../../internal/pkg/workorchruntimecontract/candidate_contract_manifest.go) 仅在 `RequireTargetRefs == true` 时写入规范哈希标记以维持既有 manifest 哈希稳定；仅有限单一目标集合（`AllowedTargetRefs` 长度为 1）派生 `DerivedTargetRefs`，纯选择子 `ExistingOwnerScope`（如 `["workspace-repository"]`）保留 `targetRefs` 于 `RequiredProviderFields` 与 `"minItems": 1` Schema 并由严格 wire 解码拒绝缺目标的 `git/write` `add`；
   - [`runtime_state.go`](../../internal/pkg/workorchruntimecontract/runtime_state.go) 将 `CompletedDispatches` 的跨部署边界收敛为：仅非终态 Run、`ActiveDispatch` 与新派发强绑定当前二进制 `RuntimeOperationContractRevision()`；已终态历史 Run（`Decision.Terminal != nil || Termination != nil` 且 `ActiveDispatch == nil`）严格校验其 `CompletedDispatches` 非空、`Transaction.OperationContractRevision == Facts.Activation.ExecutionContract.OperationContractRevision` 且全套签名与哈希自洽，保障新二进制 `restart` 时正确加载旧二进制 `run-023` 并通过 carryover 复用全部已收敛进度；
   - [`blocks/git/biz/owner.go`](../../internal/modules/blocks/git/biz/owner.go) `runtimeOperationFeasibility` 直接复用 `OperationDataFromRuntimeOperation` + `validateGitOperationTargetBinding`，在封存前即拒绝缺目标或通配 `.`/`*`/`: /` 的 `git/write` `add` 请求。
3. **P1（消除 `restart` 持锁全量 Run 解码）**：[`workspace_scoped_repositories.go`](../../internal/pkg/workorchrepo/workspace_scoped_repositories.go) `create()` 改用 `ListInventory` 头扫描代替持 `headLock` 全量 `ListByWorkspaceID` 解码完整 `RuntimeState`（保持 `WorkspaceRunGeneration`、ID 唯一与活跃 Run 互斥不变量不变）；[`contract_change.go`](../../internal/modules/application/workorchd/biz/contract_change.go) 同步改用 `ListCompactRunsByWorkspaceOwnerCommand`。
4. **P2（`blocks/llm` 模型目录读断预算内重试）**：[`catalog_service.go`](../../internal/modules/blocks/llm/biz/catalog_service.go) 将 `io.ReadAll` 响应体读取与关闭纳入既有的 2-attempt 重试循环（复用同超时预算，4xx 仍立即失败）。
5. **端到端主线回归**：新增 [`runtime_git_carryover_closure_mainline_test.go`](../../internal/modules/kernel/orchestrator/biz/runtime_git_carryover_closure_mainline_test.go)，以真实 `file`/`shell`/`git`/`run`/`result`/`workspace` 验证 `failed` 前驱 carryover（`2/3` 复用）+ 无关历史 `Rejected` validation 下 `git/write`（`init -> add -> commit`）严格 wire 派生、可行性校验、`need_assessment` 及 `Complete` + 3-ACK `Result` 交付闭环。
