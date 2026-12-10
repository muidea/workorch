# WorkOrch 近期演进复盘后待继续收口事项规划与实施方案

- **文档版本**：v1.1（Post-`3eda767` 评审修订版，基于 `8679153 -> 3eda767` 纵向历史提交复盘）
- **状态**：`active`（规划/设计说明，**不作为现行系统规范权威**；现行规范以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md) 与各组件 `readme.md` 为准）
- **类型**：`implementation-plan`
- **Last Verified**: 2026-12-09
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
- **核验代码基线**：`master` 分支 `HEAD = 3eda767`（第 `1,483` 次提交，截至 2026-12-09 GitHub Actions `ci #311` 外部记录显示 `PASSED`，耗时 `30m 30s`；`16` 个框架单元，`248` 个生产 EventHub Topics，Track A + Track B 双轨制）
- **前置关联文档**：
  - [WorkOrch 架构简化终态封板与 83-CWI 实盘交付收口设计说明书（v1.2）](workorch_final_delivery_and_ci_closure_design.md)（更新于 `896654a`，早于 `4564dd3`、`6a57b19`、`3eda767`）
  - [WorkOrch 架构与逻辑简化详细设计说明书（v2.1）](../workorch_architecture_simplification_design.md) 与 [WorkOrch 架构与逻辑简化下一阶段深度收口设计说明书（v3.1）](workorch_simplification_next_stage_closure_design.md)（`archived`）
- **归档路径**：`docs/plans/workorch_post_3eda767_closure_plan.md`

## 1. 纵向复盘结论与三梯队收口总览

### 1.1 基线健康度定性（已闭合项，严禁重复折腾）

串联核对自 `8679153`（Dec 6 架构简化收口）至 `3eda767`（Dec 9）的全部 10 次提交后确认：

1. **主干流水线与宏观架构边界稳固**：截至 2026-12-09 GitHub Actions 外部记录，从 `ci #307` 至 `ci #311` 连续 **5 次主干 CI 全 6 道门禁通过**（耗时 `26m 24s ~ 33m 27s`）；`expectedProductionTopicCount = 248`（`<= 250`）、`16` 单元拓扑（`1` Initiator + `4` Modules + `11` Blocks）、`4` 大契约包与 Track B `*ReadView` 单消费者边界保持零破窗。
2. **核心运行时长程瓶颈已定点攻克**：外部化内容寻址分块存储（`4564dd3` `run_physical_blobs.go`）、整型重开波次隔离（`6a57b19` `RuntimeCWIDeferredReopenWave`）、`C3` 共享缓存提纯与回滚 `after-image` 新鲜度自愈（`3eda767`）以及防符号链接逃逸的受控闭包验证沙盒（`shell_validation_sandbox.go`）均已验证就位。

### 1.2 仍需继续收口的五大事项与三梯队时序切分

为**绝对保障不打断当前已绿灯的 `P0 / RT-001`（Go 83-CWI 实盘交付）主线**，同时不遗漏近 10 次提交沉淀下来的文档同步、实盘新增审计面与语言耦合技术债，将剩余需继续收口的全部内容划分为 **三个执行梯队（Tier 1 ~ Tier 3）**：

| 梯队 | 执行时机窗口 | 待收口事项编号与名称 | 改动性质 | 核心收口目标 |
| :--- | :--- | :--- | :--- | :--- |
| **Tier 1** | **基于已验证 `3eda767` 立即执行**（**零代码重构**） | **ITEM-1**：执行 `P0 / RT-001` Go 83-CWI 实盘闭环，并补齐 `4564dd3` / `3eda767` 新增的 **`blobs/` 存储审计**与**`workorch_validation/` 独立验收防线核查** | 实盘部署运行与四维增强签收 | 产出正式 `accepted` `Result`，验证双层 Blob 存储、波次调度与 `C3` 缓存实效，完成三分法证据归档 |
| **Tier 2** | **文档同步可随基线立即对齐；里程碑核销须严格等待 Tier 1 实盘通过后提交** | **ITEM-2**：修复时间线错位导致的 `storage-readmodel.md`（缺 `blobs/` 引用）与 `llm-input-applicability.md`、`README.md` 日期滞后 | 纯规范引用与元数据同步 | 在不泄露 owner 内部编码细节的前提下补齐 `blobs/` 索引，统一刷新 `Last Verified` 日期（**可独立前置完成，零运行时影响**） |
| **Tier 2** | **Tier 1 实盘通过并归档证据后提交** | **ITEM-3**：核销根目录 `TODO.md`（`P0 / RT-001` 与 `SD-001` 四项前置条件）并归档 `v1.2` 终态计划书 | 状态核销与计划封存 | 仅在真实部署实例产生 `accepted` `Result` 并完成四维验收后勾选 `TODO.md`，`v1.2` 状态转为 `archived` |
| **Tier 3** | **`P0` 封存后、与 `P2 / SD-001` 首个第二语言接入联合实施**（Phase S0） | **ITEM-4**：梳理并抽离 `internal/modules/blocks/shell/biz/`（实测至少 23 个生产 `.go` 文件）内嵌的 Go 工程后缀、语法解析与 `go-test-json` 协议耦合 | 模块内部驱动/协议解耦（零新增 Topic） | 消除通用 `blocks/shell` 对 Go 语言的硬编码耦合，与 `verify-boundary-contract` 锚点及 `SD-001` 多语言声明表协同定稿 |
| **Tier 3** | **`P0` 封存后、基于实盘数据决策** | **ITEM-5**：基于明确证据清单按需审计收敛高频叠加期过渡逻辑，并依据 Tier 1 实盘 `blobs/` 磁盘数据裁决终态离线 Blob GC | 证据门控减重与可选终态离线 GC | 不在无实证的情况下做主观重写；若需终态离线 GC，严守不可逆终态三 ACK 与 `verifiedWriteBlobs` 缓存同步失效边界 |

```mermaid
flowchart LR
    T1["Tier 1 (零代码改动): 基于 3eda767 完成 83-CWI 实盘与 blobs/ + 验收防线增强签收"] --> T2["Tier 2 核销 (ITEM-3): 凭实盘 accepted Result 勾选 TODO.md 并归档 v1.2"]
    D2["ITEM-2 (纯文档引用/日期同步): storage-readmodel blobs 引用与 Last Verified 对齐 (可提前合入)"] -.-> T2
    T2 --> T3["Tier 3 (SD-001 启动前/联合定稿): blocks/shell Go 协议解耦与实证门控收拢/Blob GC 裁决"]
```

## 2. Tier 1 详细收口规范：Go 83-CWI 实盘交付与增强版四维签收（ITEM-1）

由于 `v1.2` 终态计划书更新于 Dec 7（`896654a`），未覆盖 Dec 8（`4564dd3`、`6a57b19`）与 Dec 9（`3eda767`）合入的新机制，本节对实盘执行与终态签收补充三项强制核对细则。

### 2.1 部署与准入期新增核对项：验收独立性防线（针对 `3eda767`）

`3eda767` 在 `internal/modules/blocks/shell/biz/`（`native_check_structure.go`、`shell_runtime_validation.go` 等）、`internal/modules/blocks/file/biz/`（`feasibility_category.go`、`owner.go` 与 `validation_input_protection_test.go`）以及默认 Soul 规范中取消了将项目内 `*_test.go` 一律视为受保护 `inputTargets` 的限制（仅保留 `workorch_validation/` 受保护），以支持开发任务正常维护项目自身单测，同时保留 File owner 写前拦截边界。在 83-CWI 实盘运行中须执行以下两道防线核查：

1. **准入封存前核查**：在 Web Console 审阅派生 `DoD` 与六类独立审查结论时，确认决定业务交付成败的核心验收锚点绑定在受保护的 `workorch_validation/` 目录或不可由模型改写的密封验证命令上，且 File owner 继续拦截未授权的受保护路径写入。
2. **终态产物交叉核查**：实盘产出 `accepted` `Result` 后，除在独立终端运行 `go build ./...`、`go vet ./...`、`go test -race ./...` 外，额外执行 `git diff` / 测试用例计数审计，确认不存在通过删空或弱化既有测试断言来换取退出码 `0` 的假性通过。

### 2.2 运行期与账本审计新增核对项：`<runDir>/blobs/` 双层存储与内存水位（针对 `4564dd3`）

在实盘进度 `25%`、`50%`、`75%`、`100%` 及终态签收阶段，将 `4564dd3` 新增的外部化 Blob 存储纳入必检清单：

1. **物理文件与权限完整性检查**：
   - 检查路径：`<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/run.json` 及其同级目录 `<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/blobs/<sha256>.blob`（以及 `events/events-*.jsonl`、`decisions/`、`approvals/`、`results/`、`runtime/llm-http-error-diagnostics/`）；
   - 断言所有目录权限为 `0700`、所有 `.json`、`.jsonl` 与 `.blob` 文件权限为 `0600`；
   - 断言主文件 `run.json` 中的全部 `$workorch_blob` 与 `$workorch_blob_chunk` SHA-256 引用在 `blobs/` 目录中 **100% 物理存在且内容哈希校验一致**；
   - **部署文件系统要求**：确保 `<dataDir>` 部署在原生 Linux 文件系统（如 `ext4` / `xfs`）上，避免跨系统挂载盘拖慢小 `.blob` 文件的 `fsync` 吞吐。
2. **容量膨胀率与常驻内存（RSS）采样**：
   - 记录终态时 `run.json` 本体大小、`blobs/` 目录下文件总数与总字节数，以及活跃可达 Blob 字节数与历史淘汰中间态 Blob 字节数的比例（作为第 4.2 节裁决是否需要终态离线 GC 的实证依据）；
   - 记录 `--server` 守护进程在长程运行前后的 RSS 内存曲线，核验 `runPhysicalBlobWriteBufPoolMaxCap = 128 << 20`（`128 MiB` 写缓冲池上限）与 `maxVerifiedWriteBlobsEntries = 16384` 有界缓存在长程负载下无内存泄漏。

### 2.3 新调度与缓存机制实盘表现核验（针对 `6a57b19` & `3eda767`）

1. **波次隔离与回滚新鲜度核验**：在 `eventstream` 与最终 `Run` 快照中确认 `RuntimeCWIDeferredReopenWave`（`focusWave`）严格维持前向波次（`wave == 0`）优先推进、延迟重验波次有序收口；若运行中发生回滚修复，确认 `prerequisite_freshness.go` 未出现因历史退役同哈希 `ObservationID` 导致的卡死。
2. **`C3` 缓存命中与沙盒零残留核验**：`internal/pkg/llmaudit` 定义了 `ProviderUsage` / `CacheObservation` 契约结构体，实盘核验须从 `eventstream`（`events-*.jsonl`）及审计接口提取每轮调用的 `CacheReadTokensKnown`、`CacheReadTokens` 与 `RenderedStablePrefixHash`，核实 `C3` 剥离活跃编辑目标与 `ValidationGenerationContexts` 后的前缀缓存实效（严禁将缺失缓存字段视作命中 `0`，严禁以 `bytes` 冒充 `token`）；实盘结束后检查系统临时目录，确认 `shell_validation_sandbox.go`（`workorch-shell-validation-*`）已全部自动清理完毕、零残留目录泄漏。
3. **三分法证据归档（遵循数据保真原则）**：严格按 `AGENTS.md` 规范，将原始诊断、payload 与回执保持原样保存在受限目录 `.workorch-data/validation/rt001-go-83cwi-closure/`（禁止脱敏改写原文）；将不含凭据与受限原始诊断正文的实盘指标汇总及证据索引写入 `docs/validation-reports/rt001-go-83cwi-closure/summary.md`（执行 `git ls-files -- docs/validation-reports` 确认输出为空），并清理 `/tmp/workorch-validation/`。

## 3. Tier 2 详细收口规范：时间线滞后文档补齐与里程碑核销（ITEM-2 & ITEM-3）

- **执行切分**：`ITEM-2` 仅对齐已合入代码的文档引用与 `Last Verified` 日期，**零运行时影响**，可随时独立完成；`ITEM-3`（勾选 `TODO.md` 与归档 `v1.2`）**严格受限于 Tier 1 实盘验收通过后执行**。

| 事项 | 目标文件路径 | 当前滞后现状 | 具体修订内容 |
| :--- | :--- | :--- | :--- |
| **ITEM-2** | `docs/30-module-architecture/storage-readmodel.md` | 最后更新于 Dec 6（`8679153`），早于 Dec 8 `4564dd3` | 遵守该文档自身边界（“repository layout/encoding 是 owner implementation detail”）：不在架构文档复制 `2048B`/`64`/`30` 等编码常量，仅在 `### Current Physical File Layout` 中补充 `runs/<run_id>/blobs/` 存在说明并指向 [Run README](../../internal/modules/blocks/run/readme.md)，刷新 `Last Verified: 2026-12-09` |
| **ITEM-2** | `docs/00-core/llm-input-applicability.md` | 正文已于 Dec 9（`3eda767`）更新，头部仍标注 `Last Verified: 2026-11-02` | 核对正文与 `runtime_input_applicability.go` 一致后，刷新头部 `Last Verified: 2026-12-09` |
| **ITEM-2** | `README.md` | `Last Verified: 2026-12-06` | 复核全文与 16 单元/248 Topic 现行边界一致后刷新 `Last Verified: 2026-12-09` |
| **ITEM-3** | `TODO.md` | `P0 / RT-001` 首项与 `SD-001` 4 项前置条件未勾选（`Last Verified: 2026-12-06`） | **仅在 Tier 1 实盘产出 `accepted` `Result` 且满足第 5 节全部准出项后**，勾选 `[x]` `P0 / RT-001` 实盘闭环及 `P2 / SD-001` 下 4 项前置条件，刷新 `Last Verified` 日期 |
| **ITEM-3** | `docs/plans/workorch_final_delivery_and_ci_closure_design.md` & `docs/plans/README.md` | `v1.2` 处于 `active` 实施态 | **随 ITEM-3 同步执行**：将 `v1.2` 及本规划文档状态更新为 `archived`（注明 83-CWI 实盘闭环完成），同步更新 `docs/plans/README.md` 索引 |

## 4. Tier 3 详细收口规范：面向 `SD-001` 的语言解耦与实证减重（ITEM-4 & ITEM-5）

> **执行纪律声明**：本梯队严禁在 `P0 / RT-001` 实盘闭环完成前提前动工；必须在 `Tier 1` 实盘验收与 `Tier 2 / ITEM-3` 里程碑封存后，随 `P2 / SD-001`（多语言能力扩展）的前置架构准备切片（Phase S0）实施。

### 4.1 ITEM-4：`blocks/shell` 内置 Go 语言规则解耦规划与边界盘点

#### 1. 实测现存 Go 语言耦合点清点（远不止 3 个文件）
核验 `internal/modules/blocks/shell/biz/` 全部非测试 Go 源码后确认，直接内嵌 `.go` / `_test.go` / `go.mod` / `go.work` / `go/ast` / `go-test-json` 规则的**生产文件至少有 23 个**（涉及沙盒拷贝、诊断正则、结构预检、输入评审、包闭包与观测协议等）：
- **沙盒与入口拷贝**：[shell_validation_sandbox.go](../../internal/modules/blocks/shell/biz/shell_validation_sandbox.go) 在 `L312` 直接硬编码 `copyExactRef("go.mod")`，并非完全语言无关；[native_check_entrypoint.go](../../internal/modules/blocks/shell/biz/native_check_entrypoint.go) 绑定 `workorch_validation/entrypoint/` 与 Go 测试入口布局；
- **执行与诊断解析**：`shell_runtime_validation.go`（`shellGoTestObservationProtocolRef = "shell/go-test-json/v1"`）、`shell_diagnostic.go`（`.go`/`go.mod` 报错行与包冲突正则、`goTestJSONFacts`）、`validation_project_adapter.go`、`validation_project_conjunction.go`、`validation_project_diagnostic_sources.go`、`validation_project_package_closure.go`、`validation_workspace_behavior.go`、`validation_process_behavior.go`；
- **输入结构与断言身份**：`native_check_structure.go`、`validation_input_structure.go`、`validation_input_package.go`、`validation_input_repair.go`、`validation_input_review.go`、`validation_input_conjunction.go`、`validation_input_contract_violation.go`、`validation_input_supplement.go`、`validation_generation_context.go`、`validation_native_channel.go`、`validation_native_check_identity.go`、`validation_assertion_sources.go`、`validation_execution_sources.go`。

同时，[scripts/verify-boundary-contract.sh](../../scripts/verify-boundary-contract.sh) 在 `L5240`、`L5861-L5865` 存在指向 `blocks/shell/biz/shell_runtime_validation.go` 与 `blocks/shell/pkg/common/common.go` recipe adapter 常量的边界门禁，未来拆分时必须同步评估并联动更新。

#### 2. 解耦原则与草案边界（零新增 EventHub Topic，与 `SD-001` 联合定稿）
- **禁止在仅有一门语言时过早冻结抽象**：在 `SD-001` 明确第二个目标语言（如 Python / TypeScript / Rust）的识别、依赖准备、隔离、结构化观测、构建产物映射与受保护验收判据（见 [TODO.md](../../TODO.md) `SD-001` 7 项方向）前，**不预先用简化的 4 方法 Go 接口强行包壳现有 23 个文件**。
- **目标演进方向**：
  - 保留通用、语言无关的平台级能力在 `blocks/shell/biz/` 根包（`workorch_validation/` 受保护路径门禁、符号链接逃逸隔离沙盒基础设施、bounded raw output store 与 EventHub 处理入口）；
  - 当接入第二种语言时，将 Go 专属的工程识别、精确依赖文件拷贝清单（如 `go.mod`/`go.work`）、AST/入口结构校验、`go-test-json/v1` 解析与单包闭包收归 `internal/modules/blocks/shell/biz/toolchain/golang/`，并在 `toolchain` 内按显式外部 `runner/protocol` 标识分派（未知协议 `fail-closed`），遵守 `AGENTS.md` 单一当前合同原则，不为框架本身新增版本开关或通用调度注册表；
  - `blocks/shell` 对外 EventHub Topics 与请求/响应契约保持不变（继续维持 `expectedProductionTopicCount = 248 <= 250` 与 16 单元边界）。

### 4.2 ITEM-5：证据门控代码减重审计与终态离线 Blob GC 安全边界

1. **高频迭代期新增代码的实证口径与减重门禁**：
   - `git diff --shortstat 9517550d~1..3eda767c` 实测整仓为 `216 files, +13,986 / -2,207`（含测试与生成代码 `runtime_value_ops_generated.go`），其中点名关注的 `orchestrator/biz/runtime` 与 `blocks/llm/biz` 合计为 `84 files, +5,270 / -899`（净增 `+4,371` 行，并非 `+9,500+`）。
   - 本规划制定期间已完成对 `cwi_ledger.go`、`semantic_frontier.go`、`semantic_planning.go`、`validation_failure_input_review.go`、`validation_failure_repair.go`、`runtime_input_applicability.go`、`runtime_cache_layout.go`、`runtime_candidate_local_refs.go` 的静态死代码核查：**未发现未被引用的未导出函数（0 项），也未发现 `TODO`/`FIXME`/`deprecated`/`legacy` 残留标记**。
   - **后续审计原则**：仅当给出具体符号清单、旧机制已被替代的调用链证明以及不削弱任何 `aggregate_invariant` `fail-closed` 守卫的回归覆盖后，才执行局部删除；无确凿冗余则跳过，避免主观精简破坏保护逻辑。
2. **基于实盘数据的终态离线 Blob GC 决策门禁与安全硬约束**：
   - 依据 `Tier 1` 采集的 `<runDir>/blobs/` 真实磁盘数据做定量决策：
     - 若单次 83-CWI 完整闭环产生的未引用历史中间态 `.blob` 体积可控（例如 `< 200 MiB`），**维持现行策略不变**（运行期零在线 GC，随 Workspace 删除两段静默退役整目录清理，保持最高可靠性与极简代码）；
     - 仅当实盘测得未引用历史 `.blob` 达到 GiB 级显著膨胀且确实超出存储约束时，才允许引入**终态离线可达性清理**，且必须同时满足以下 5 项安全硬约束：
       1. **仅限不可逆终态**：仅允许对已完成正式终态三 ACK（`Result -> Workspace -> Run` 全部确认、状态不可逆转为 `complete`）的 Run 执行；`failed`/暂停/诊断索引仍引用的 Run 保持完整原件；
       2. **Run 独占锁下执行与零改写**：清理期间必须持有该 Run 的写锁，且只删除不被最终 `run.json` `$workorch_blob` / `$workorch_blob_chunk` 引用且未处于其它诊断引用中的 `.blob` 文件，**严禁改写 `run.json`**；
       3. **必须同步失效进程缓存 `verifiedWriteBlobs`**：由于 [run_physical_blobs.go](../../internal/pkg/repository/file/run_physical_blobs.go) 维护了进程级 `verifiedWriteBlobs` 路径校验缓存，任何在同一长驻进程内删除 `.blob` 文件的路径，必须在删除前/持锁区间同步清理 `verifiedWriteBlobs` 中对应目录/路径条目，防止同哈希重现时误命中缓存跳过写盘；
       4. **绝不在线删块**：活跃运行期或非终态阶段严禁删除任何 `.blob` 文件。

## 5. 收口阶段准出验收总清单

| 验收节点 | 必过验证命令 / 判定标准 |
| :--- | :--- |
| **Tier 1 准出（P0 实盘收官）** | ① 83-CWI 目标工程在真实部署实例完成 `Goal/DoD -> 实现 -> 独立验证 -> 失败修复 -> 逐项验收 -> 正式 accepted Result`，独立执行 `go build ./... && go vet ./... && go test -race ./...` 全绿且无删空/弱化测试断言；<br>② 核验预算边界、进程重启恢复、`stale/duplicate` 回执处理以及 `Result`/TUI/Web 三端投影 100% 一致；<br>③ `<runDir>/run.json` 与 `<runDir>/blobs/*.blob` 哈希引用 100% 完整，含诊断内容的文件与 `blobs/` 目录/文件权限符合 `0700`/`0600`（粘性收紧不回退），非诊断 `run.json`/`events-*.jsonl` 默认 `0644` 符合现行存储契约；<br>④ 原始证据保持原样存入 `.workorch-data/validation/rt001-go-83cwi-closure/`，不含凭据/受限原文的指标汇总写入 `docs/validation-reports/rt001-go-83cwi-closure/summary.md`，且 `git ls-files -- docs/validation-reports` 为空。 |
| **Tier 2 准出（文档与 TODO 封板）** | ① `ITEM-2`：`storage-readmodel.md` 补充 `blobs/` 索引（指向 `blocks/run/readme.md`），`storage-readmodel.md`、`llm-input-applicability.md`、`README.md` 的 `Last Verified` 全部对齐为最新验证日期；<br>② `ITEM-3`（**仅在 Tier 1 准出通过后执行**）：勾选 `TODO.md` 中 `P0 / RT-001` 与 `SD-001` 4 项前置条件，将 `v1.2` 与本规划文档归档为 `archived` 并更新 `docs/plans/README.md`；<br>③ `make verify-boundary-contract` 全绿。 |
| **Tier 3 准出（SD-001 联合解耦与实证收敛）** | ① **仅在 Tier 1 + Tier 2 封板后启动**；<br>② `blocks/shell/biz/` 根包对 Go 工程后缀、语法解析、`go.mod` 与 `go-test-json` 耦合（实测 23 个生产文件及 `verify-boundary-contract.sh` 对应锚点）随 `SD-001` 第二语言接口定稿一并收归 `toolchain/golang/`；<br>③ 若实盘数据触发离线 Blob GC，须补齐 `verifiedWriteBlobs` 同步失效与并发/重放单测；<br>④ `expectedProductionTopicCount <= 250` 且 16 单元边界不变，`make fmt-check && make vet && make test && make verify-boundary-contract` 与部署门禁全绿。 |
