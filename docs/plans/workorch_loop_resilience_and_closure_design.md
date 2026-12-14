# WorkOrch 执行回路韧性评估与共享边界加固收口设计说明书

* **Status**: `active`（候选设计与收口规划，**不构成**规范性 SoT；现行权威仍以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md)、各组件 `readme.md` 及对应 typed 契约包为准；`Phase 1 (LR-4 精修)` 本轮落地收口，后续进入 `Phase 2 (LR-5 阶段 A 实盘失败簇采集)`，在实盘签收结项时与 `v3.2` 一并转为 `archived`）
* **Type**: `design-proposal-and-closure-plan`
* **Document Version**: `v1.2`（对照实仓源码与 `HEAD = 018acda04` 完成深度评审校准，移除与四状态机/持久化重试/四阶段合取冲突的越界设计，收口为“先落地精修版 `LR-4` + 证据先行 `LR-5` 阶段 A + 条件触发最小正交增强”的分期实施规划）
* **Last Verified**: `2026-12-14`
* **适用仓库与技术栈**: `github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
* **核验代码基线**: `master` 分支 `HEAD = 018acda0444bc82480aed079dfc6dbb0455e8920`（第 `1,493` 次提交，含 `run-014` `cwi-046` WP-1~WP-4 闭环修复；`16` 个框架单元，`4` 个领域契约包，`expectedProductionTopicCount = 248 <= 250`）
* **前置关联文档**: [WorkOrch 通用交付驾驭工程硬化与终态收口设计说明书（v3.2）](workorch_harness_hardening_and_closure_design.md)（`v3.2 active`）与配套输入规范 `workorch_prd_input_specification_and_template.md`（`v1.1`）
* **仓内归档路径**: `docs/plans/workorch_loop_resilience_and_closure_design.md`

## 1. 问题定义、实盘基线校准与否决边界

### 1.1 实盘基线校准（`run-014` 与 `HEAD = 018acda04`）

对照 `master` 最新提交 `018acda0444bc82480aed079dfc6dbb0455e8920` 与现网实盘 `run-014`（当前目标工作区实际为 **`61-CWI`**，已收敛至 **`55/61`**，而非早期草案假设的 `83-CWI`），对执行回路失败分布完成实证校准：

1. **F1（传输瞬态故障）**：`run-014` 期间触发的 4 次上游 LLM 瞬态错误均已由既有持久化恢复链 `internal/modules/kernel/orchestrator/biz/runtime/provider_request_recovery.go`（`NormalizeRuntimeProviderRequestRecovery`，含 `RetryAfterSeconds` 与可恢复退避调度）自动平滑吸收，保持约 `99.9%` 提示词缓存命中，**`0` 次**进入 `failed`。
2. **F2（LLM 输出/协议抖动）**：仅发生极少量既有的 SM-3 有界纠错（`sem_corr` / `cand_corr`），均在既有契约内受控收敛，**`0` 次**进入 `failed`。
3. **F4（停滞与重开振荡）**：`run-014` 全程 `repeatedWorkStates = 0`，未出现无进展死循环中止。
4. **F3（验证沙盒与诊断契约缺陷）**：`run-014` 在 `cwi-046` 上暴露出的唯一真实 `failed` 终态属于 **F3**（`WORKORCH_NATIVE_SOURCE_RUNNER` 子测试误用触发 `validation_native_source_identity_invalid` 以及 Stage 3 共存 `KnownFailure` 契约违例被 `FailureDetailsTruncated` 掩盖）。该缺陷已通过 `018acda04` 的 WP-1 ~ WP-4 端到端闭环修复并合入 `master`。
5. **`2daca0d` 性能优化引入的共享指针与冷读取消边界隐患（真实待修问题）**：经代码核查确认，`internal/pkg/repository/file/run_inventory_persistence.go` 中的 `decodeRunPhysicalImage` 在 `singleflight` 等待路径缺少 `ctx.Done()` 取消响应；`loadRunPhysicalImagesForCAS` 持有 `cache.mu.Lock()` 执行冷解码且返回的 `current` 为浅结构体拷贝 `*decoded`（存在通过缓存共享 `RuntimeState` 指针污染风险）；此外，需要补充 `InternImmutableRuntimeStateHistory` 活跃字段变更隔离单测以及 `http_run_cache.go` 纯 `GET` 只读路由消费边界守卫。

### 1.2 不可妥协的六条架构红线

1. **16 单元与 `+0` Topic 铁律**：保持 `1` Initiator + `4` Modules + `11` Blocks 不变，`expectedProductionTopicCount` 严格维持 `248 <= 250`（本次与后续增强在既有模块内部零 Topic 增量消化）。
2. **平铺单层单一现行契约铁律**：保持 `RuntimeStateRecord` 平铺单层、`//workorch:gen value_ops` 零反射克隆与 `DisallowUnknownFields()`，不维护历史版本分支、旧协议兼容迁移层或隐式字段补救。
3. **单 Owner 状态机与 Track B 边界铁律**：`SM-1` 归属 `blocks/run`（唯一非终态阻塞态为 `blocked_on_decision` 与 `blocked_on_approval`），`SM-2/3/4` 归属 `kernel/orchestrator`；`*ReadView` 仅限 `application/workorchd` 只读消费，严禁 Kernel/Block 互调或引入 `StagePacket` / `NextAction` / `DispatchNextStep` / `ExecutionContextPatch`。
4. **绝不设累计总轮数硬上限**：不引入 `MaxRoundsPerCWI` / `max_steps` 等机械封顶；依赖既有 `maxUnverifiedEffectRounds`（`software-dev` 默认为 **`3`**，合法范围 `0..8`）、`RepeatedWorkPriorOrdinals`、预算门禁与 fail-closed 终态保障收敛真实性。
5. **验收真实性与四阶段原子合取绝不妥协**：不放宽 `workorch_validation/` 只读保护，不削弱 `H1-3` / `H1-3b` AST 防绕行守卫（含 `native_check_native_channel_subtest_invalid`），不拆散 Go 四阶段原子合取（`Stage 0 -> 1 -> 2 -> 3` 及 `go_module_closure` 沙盒），不滥用 `post_terminal_delivery` 承接延后编译/测试/竞态验收。
6. **缓存前缀稳定与三分法归档**：`C0–C2` 的 `StablePrefixHash` 与 `RenderedStablePrefixHash` 在同 `RunID` 内保持零漂移；运行数据与受限证据置于 `.workorch-data/validation/`，验证报告与索引置于本地 `.gitignore` 排除的 `docs/validation-reports/`，规划文档统一归档于 `docs/plans/`。

### 1.3 `v1.1` 评审否决与修正清单（Rejected / Corrected Proposals）

为确保后续实施严格沿单一现行合同演进，明确记录对 `v1.1` 中与源码/规范冲突设想的否决与修正决策：

| 原 `v1.1` 设想 | 评审裁决 | 源码依据与否决/修正理由 |
| :--- | :--- | :--- |
| **`LR-1` Turn 内纯内存微循环重试与零历史微纠错** | **否决** | 仓内已在 `internal/modules/kernel/orchestrator/biz/runtime/provider_request_recovery.go` 拥有持久化、计预算、含 `RetryAfterSeconds` 的 F1 恢复链以及 SM-3 有界文档纠错；纯内存循环会绕过前置持久化、预算扣减与 `llmUsageTraces` 审计边界，并与外层 SM-3 重试形成**嵌套重试放大**。 |
| **第 2 章通用 `"blocked"` 状态、治理工单承接 F1/F2/F4 及将 `failed` 裁减至 3 个入口** | **否决** | `internal/pkg/common/states.go` 仅定义 `blocked_on_decision` 与 `blocked_on_approval`，无通用 `blocked`；`OpenRuntimeGovernanceRequestCommand` 不得替代预算耗尽、缺失诊断/修复路由或相同焦点修补耗尽等现行 fail-closed `failed` 终态入口，且 `Resume` 不得静默重置/扩充执行预算。 |
| **`maxUnverifiedEffectRounds = 5` 与 `focusWave` 含义假设** | **勘误修正** | `internal/pkg/workorchdefaults/defaults/templates.json` 与 `orchestrator/readme.md` 锁定 `software-dev` 默认 `maxUnverifiedEffectRounds = 3`（仅用于在连续未验证修改后通过动态 Schema 强制插入 `terminal_proof`，从不阻塞或终止 Run）；`semantic_frontier.go` 中 `focusWave`（`RuntimeCWIDeferredReopenWave`）是“重开延迟波次”（`0` vs `>0`），不是“DAG Wave 0 共享基座波次”。 |
| **`LR-2` 在 `SM-4` 提取进展向量并旁路自动回滚至“最佳快照”** | **否决** | 进展与收敛裁决归属 `SM-2`，`SM-4` 严禁重建或裁决收敛权威；`blocks/file` 与 `blocks/git` 并无工作区级历史快照回滚 typed 命令（且 `+0` Topic 禁止新增跨 Owner 命令）；所有工作区写操作必须走 `SM-3` 封存操作；“零 `RuntimeStateRecord` 字段改动”无法在崩溃重启后确定性追踪轮次快照索引与回滚配额。 |
| **`LR-3` 写入前 `Owned Paths` 拦截与 `L1 -> L2 -> L3` 分层延迟验证** | **否决** | `kernel/workspace` 定义契约并无 `Owned Paths` 字段；将 `conjunctive` 延后至波次末、将 `go build/vet/test -race ./...` 塞进 `post_terminal_delivery` 会破坏单 CWI 四阶段原子合取验收（`Stage 0..3`）及终态交付后置收尾语义。 |
| **`LR-4` 对 `Get`/`List` 全出口做 `value_ops` 全量深拷贝** | **精修保留** | `file.go` 中 `Get` / `GetByWorkspaceID` / `GetRuntimeStateSnapshot` / `List` / `ListByWorkspaceID` 均已通过 `run.CloneRunWithSharedRuntimeHistory` 分离可变头部并仅共享 capacity-clipped 不可变历史，盲目全量深拷贝会抵消 `2daca0d` 内存收益。正确收口是**保留 `CloneRunWithSharedRuntimeHistory` 读隔离 + 修复 `decodeRunPhysicalImage` `ctx.Done()` 取消与 `loadRunPhysicalImagesForCAS` 持锁解码/浅拷贝 `*decoded` 缺陷 + 补齐不可变隔离及纯只读 HTTP 缓存守卫测试**。 |

---

## 2. 分期收口路线与当前唯一代码收口范围

### 2.1 Phase 1（本轮立项并立即收口）：精修版 `LR-4` 共享边界与冷读取消加固

严格限定于既有文件内部完成以下四项高确定性加固，不改变任何外部 Topic、Schema 或 `CloneRunWithSharedRuntimeHistory` 内存优化结构：

1. **冷读解码支持 `ctx.Done()` 取消与前置校验（`internal/pkg/repository/file/run_inventory_persistence.go`、`file.go`、`run_lifecycle_read.go`）**：
   * `decodeRunPhysicalImage(ctx, path, id, image)` 接入 `context.Context`：在 `terminalDecodeInflight` 注册新请求前检查 `ctx.Err()`，防止已取消调用启动无意义的磁盘冷解码或残留 inflight 占位；在 `existing := terminalDecodeInflight[key]` 的 waiter 分支使用 `select { case <-ctx.Done(): return nil, ctx.Err() case <-existing.done: ... }` 及时响应调用方取消/超时，与 `http_run_cache.go` 取消语义对齐。
   * `loadRunOriginalByID`、`loadRunPhysicalImagesForCAS`、`loadRunMapContext` 及 `RunRepository` 读写方法透传调用方 `ctx`（保留无参包装供既有内部单测兼容）。
2. **`loadRunPhysicalImagesForCAS` 持锁冷读释放与隔离拷贝修复（`internal/pkg/repository/file/run_inventory_persistence.go`）**：
   * 在 `runInventoryPhysicalMap` 分支当 `image.aggregate == nil` 需要调用 `decodeRunPhysicalImage` 时，显式释放 `cache.mu` 再执行冷解码，解码返回后重新加锁并二次校验 `WorkspaceID` / `Revision` / `RuntimeStateHash` 一致性（不一致返回 `common.ErrConflict`），避免慢磁盘 I/O 长时阻塞其它 Run 的缓存读写。
   * 出口统一返回 `*run.CloneRunWithSharedRuntimeHistory(decoded)`（替代原先浅结构体拷贝 `*decoded`），确保 CAS 写入方无法通过返回的 `current` 指针意外污染 `terminalDecodeCache` 或 `cache.items` 缓存聚合体。
3. **`InternImmutableRuntimeStateHistory` 活跃字段变更隔离回归（`internal/pkg/workorchruntimecontract/runtime_state_intern_test.go`）**：
   * 新增回归测试模拟 `SM-2/3/4` 通过 `SnapshotRuntimeStateRecordFromStored` 推进 `StateRevision`、`Focus`、`Decision`、`ProcessedEventIDs`、`CompletedDispatches`、`CandidateAttempts`、`CandidateRequestSessions`、`ImplementationWork.Rounds`、`SemanticPlanning.History` 与 `OperationAdmissibilities`，以及 `CloneRaw()` 深改后再次调用 `InternImmutableRuntimeStateHistory`，验证原持久化快照内容与 `StableRuntimeStateRecordHash` 保持 `100%` 不变。
4. **`http_run_cache.go` 纯只读路由边界守卫（`internal/modules/application/workorchd/service/server/http_run_cache.go`、`http_cache_test.go`）**：
   * 明确 `ContextWithCachedRunSnapshot` 仅允许用于 `GET` 只读投影路由的边界注释；
   * 在 `http_cache_test.go` 增加静态 AST 审计测试与单测，锁定任何 `POST`/`PUT`/`PATCH`/`DELETE` 写路由均不调用 `readWorkspaceSnapshotCached` / `readWorkspaceDetailSnapshotCached` / `readRunSnapshotCached` / `ContextWithCachedRunSnapshot`，并验证 `clearRunSnapshotCache()` 失效后 `readWorkspaceDetailSnapshotCached` 绝不会向 `loader` 注入陈旧快照。

### 2.2 Phase 2（证据先行）：`LR-5` 阶段 A 实盘失败簇采集

* 在 `HEAD = 018acda04` + Phase 1（精修 `LR-4`）基础上部署并执行现有实盘工作区推进，收集真实 `llm-http-error-diagnostics`、运行期事件、SM-2/SM-3 失败签名与终态回执；
* 严格按真实命中的 F1 ~ F5 分布聚类排序。凡未在实盘或离线复现中证实的“假想痛点”，一律不提前引入复杂机制。

### 2.3 Phase 3（条件触发、零并行机制的最小正交增强）

仅当 Phase 2 实盘数据明确证明存在以下具体缺口时，才在**唯一现行合同**内按需补口：
* 若命中未覆盖的 F1 瞬态 HTTP/EOF 模式：直接补充 `blocks/llm` 诊断分类与现有 `provider_request_recovery.go` 退避条件；
* 若命中重复 F2 输出结构抖动：直接收敛对应 SM-3 动态 Schema / 既有有界纠错提示；
* 若命中局部 F4 停滞振荡：仅在 `SM-2` 判定并向 `C3` 注入最小进展差异事实，不动 `SM-4` 权限，不加旁路磁盘回滚，不削弱 fail-closed 终态与四阶段原子合取。

### 2.4 Phase 4（实盘签收与同步归档）

* 按 [v3.2 规划](workorch_harness_hardening_and_closure_design.md) 第 4 节七维门禁及实盘三端投影一致性、RSS 峰值等专项指标完成签收；
* 签收通过后，与 `v3.2` 在同一次文档提交中同步标记为 `archived`，更新 `docs/plans/README.md` 与相关存储架构说明，并核销根目录 `TODO.md`。

---

## 3. 验收门禁与回归矩阵（Phase 1）

| 验收项 | 核验命令 / 数据源 | 通过门槛 |
| :--- | :--- | :--- |
| **仓储取消、锁释放与隔离回归** | `go test -race -count=1 ./internal/pkg/repository/file/...` | 预取消/等待中取消及时返回 `context.Canceled`；CAS 返回快照修改不污染缓存；`0` 数据竞争 |
| **不可变历史子图隔离回归** | `go test -race -count=1 ./internal/pkg/workorchruntimecontract/...` | `SM-2/3/4` 活跃字段推进与克隆修改后，`stored` 快照与 `StableRuntimeStateRecordHash` `100%` 不变 |
| **HTTP 缓存只读路由守卫** | `go test -race -count=1 ./internal/modules/application/workorchd/service/server/...` | AST 门禁确认写路由零调用快照缓存；失效后零陈旧快照注入 |
| **Run Owner 与架构契约守卫** | `go test -race -count=1 ./internal/modules/blocks/run/...`、`go test -count=1 ./internal/modules ./internal/pkg/events/...`、`make fmt-check`、`make vet`、`make verify-boundary-contract` | `16` 单元拓扑、`248 <= 250` Topic、`*ReadView` 边界与静态检查全部通过 |
| **全仓回归与二进制构建** | `GOTEST_TIMEOUT=25m make test`、`make build` | 全量测试通过且 `./bin/workorch` 构建成功 |
