# WorkOrch 架构简化终态封板与 83-CWI 实盘交付收口设计说明书

- **文档版本**：v1.2（Post-`9517550d` 评审修订与基线校准定稿版）
- **状态**：`active`（规划/设计说明，**不作为现行系统规范权威**；现行规范以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md) 与各组件 `readme.md` 为准）
- **类型**：`implementation-plan`
- **Last Verified**: 2026-12-07
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
- **核验代码基线**：`master` 分支 `HEAD = 9517550d`（第 `1,476` 次提交，`16` 个框架单元，`248` 个生产 EventHub Topics，Track A + Track B 双轨制）
- **前置已归档基线**：
  - [workorch_architecture_simplification_design.md](../workorch_architecture_simplification_design.md)（`v2.1` 总体架构简化规范）
  - [workorch_simplification_next_stage_closure_design.md](workorch_simplification_next_stage_closure_design.md)（`v3.1` `Slice C0 ~ C3` 深度代码收口，已净删 `44,593` 行落地）
- **仓内归档路径**：`docs/plans/workorch_final_delivery_and_ci_closure_design.md`（验证报告与证据索引置于 Git 忽略的 `docs/validation-reports/`，受限原始证据/原始诊断置于 Git 忽略的 `.workorch-data/validation/`，临时运行产物与日志置于 `/tmp/workorch-validation/`）

> **v1.2 评审修订说明**：相对 v1.1，本版同步截至 `9517550d` 的已合入进展并完成 3 项审计结论与路径校准：
> 1. **已完成项状态收口**：`Stage D0`（`6add022a` 修复受管脚本相对路径）与 `Stage D1`（`d42ca2cc` 升级 `.github/workflows/ci.yml` 至 `@v6` 并闭合 `v3.1` 文档）已在 GitHub Actions `ci #307` 全 6 道门禁绿灯通过（零 Node 20 弃用告警）；`9517550d`（`fix runtime forward-first semantic frontier and scoped reopen retirement`）已落地前向优先语义前沿隔离（`RuntimeCWIIsDeferredRevalidation` + `runtimeSemanticPlanningFrontier`）与作用域精准重开退役（`retireSemanticPlanningForCurrentReopenedCWIs`），消除共享文件修改引起的 $O(N^2)$ 延后 CWI 反复拉回抖动。
> 2. **候选草案 `Stage R1` 三项改动驳回记录（不在 `9517550d` 上追加改动）**：对照源码不变量核验，此前候选稿建议的 3 处 `Stage R1` 改动均不成立且会引入退化——① `ValidateRuntimeCWILedger` 强制单 Focus 仅含 1 个 CWI 且 `runtimeSemanticPlanningFrontier` 在成员未就绪时已直接回退 `eligible`，不存在混合 Focus 空前沿死锁，改用无 `group[id]` 过滤的函数反而破坏 Request Group（Slice）隔离；② `RuntimeCWIsEligibleForPlanning` 与 `retireSemanticPlanningForCurrentReopenedCWIs` 均按 1-hop 直接声明前置（`PrerequisiteCoverageWorkItemIDs`）对齐，改为传递 BFS 会在上游延后重开期间于每次派发完成时对已收敛中间层后继触发无效世代退休抖动；③ `reopenRuntimeCWIs` 仅接收 `Settled + Satisfied` 行，`RuntimeCWIReopenLineage.Validate()` 已拒绝空 `TriggerRef`，旁路依赖失效不会向 `validation_failure_repair_required`/`validation_failure_repair_settled` 或 `assessment_owner_fact_acquisition_settled` 在途修复项追加记录，而回溯历史 `ReopenLineage` 做粘性保护会误判已多次重开 CWI 并复活 $O(N^2)$ 循环。
> 3. **技术路径与保真边界校准**：将 `writeSliceFieldSpan` 快路径出处准确指向 [runtime_state_json_stream.go](../../internal/pkg/workorchruntimecontract/runtime_state_json_stream.go#L438)；补全 Workspace 级（`<dataDir>/internal/workspaces/<ws_id>/.eventstream-stream-position.json`）与全局级（`<dataDir>/meta/eventstream/.eventstream-position/.eventstream-stream-position.json`）事件流位置路径；明确 `Stage D2` 第 3 阶段需实盘核验 `9517550d` 前向优先无回弹行为；重申 `AGENTS.md`《数据保真原则》，`docs/validation-reports/` 仅存非敏感运行指标与证据索引（SHA256/bytes），不做“脱敏”改写，原始诊断通过受限目录与边界隔离保护。
>
> **v1.1 评审修订说明**（保留基线）：相对 v1.0 对照实仓与 `ci #306` 日志确立 `$DATA_DIR/system/mcp-endpoints`、`blocks/decision`/`approval`/`workspace`、`test_release_convergence_gate.py`（`-p=1`）、`internal/pkg/llmaudit` 与 `startRuntimeDriveGateSettlementPump` 等保护与符号事实。

## 1. 现状定性、剩余缺口全景与架构冻结守卫

### 1.1 `9517550d` 提交后的工程基线定性

经过 `ac727088`、`8679153a`、`6add022a`（`Stage D0`）、`d42ca2cc`（`Stage D1`）与 `9517550d` 迭代，WorkOrch 的 **架构简化（`P1`）、CI 修复与前向语义前沿收敛已全面就位**：

1. **模块与契约拓扑已定型**：全仓稳定收敛为 **16 个框架单元**（`1` Initiator + `4` Modules + `11` Blocks）、**4 个领域契约包**与 **248 个生产 EventHub Topics**（满足 `<= 250` 门禁）。
2. **核心代码热区与运行时收敛优化已完成**：代码生成器通过 `//workorch:gen value_ops=clone` 与跨包委托消除了 `71.6%` 的 `gen*Ext_*` 重复函数；标准表已切流至 `CodecStore`；`governance/biz` 完成了作用域校验与退避调度器去重；`orchestrator/biz/owner.go` 瘦身至 `739` 行薄入口，`aggregate_invariant.go` 落地只读 `evidenceCommitLedgerIndex` 与 `-27.1% B/op` 零分配遍历；`9517550d` 补齐 `RuntimeCWIIsDeferredRevalidation`、前向/延后前沿隔离与作用域精准重开退役。
3. **CI 门禁与规范文档已对齐**：`.github/workflows/ci.yml` 4 项 Actions 升级至 `@v6`（Node 24），`ci #307` 全 6 步绿灯且零 Node 20 弃用告警；`AGENTS.md`、`README.md`、`TODO.md`、`docs/01-overview/`、`docs/30-module-architecture/`、`orchestrator/readme.md` 均已同步至现行基线。

### 1.2 面向最终项目目标的剩余收口项对账

对照 `ci #307`（已通过）、`9517550d`（已合入）与根目录 [TODO.md](../../TODO.md)，`Stage D0`/`D1` 及前向调度修复已全部关闭，当前仅剩以下 **`2` 项核心实盘收官任务（Stage D2 ~ Stage D3）**：

| 编号 | 优先级 | 待收口事项 | `9517550d` 现状 | 收口准出标准 |
| :--- | :--- | :--- | :--- | :--- |
| **GAP-D1 / D3 / D4（已关闭）** | ~~P0/P1/P2~~ | `verify-workorch-managed-full.sh` 绝对路径修复、`ci.yml` Node 24 `@v6` 升级、`v3.1` 归档闭合与前向前沿收敛修复 | 已通过 `6add022a`、`d42ca2cc`、`9517550d` 合入主干，GitHub Actions `ci #307` 全步绿灯 | 已完成（保持单测与 `make verify-boundary-contract` 持续受控） |
| **GAP-D2** | **P0（核心目标）** | 完成 `RT-001` Go 83-CWI 真实部署端到端闭环 | [TODO.md](../../TODO.md) 中唯一未勾选的 `P0` 主线任务（依赖真实配置的 LLM Provider 环境，Mock CI 不能替代） | 在真实部署实例上跑通 `Goal/DoD -> 实现 -> 独立验证 -> 修复 -> 逐项验收 -> 正式 accepted Result`，验证前向优先无 $O(N^2)$ 反复回弹 |
| **GAP-D5** | **P2（远期准入）** | 核销 `SD-001` 多语言扩展的四项实盘前置条件 | 4 项实盘一致性核对条件在 [TODO.md](../../TODO.md) 中处于待勾选态 | 随 83-CWI 真实 LLM 实盘闭环完成四维一致性、恢复幂等性与三分法证据归档后核销（严禁用 mock 提前勾选） |

### 1.3 架构冻结红线（严防过度重构）

自本阶段起，正式对代码库实施**结构性重构封板（Architecture Freeze）**：

1. **禁止新增结构拆分**：`lease_recovery_manager.go`（`1,974` 行）、`run_drive_gate.go`（`1,003` 行）以及 `file.go` / `workspace_scoped_repositories.go` 中保留的高定制物理存储表承载的是防重入结算、两阶段静默退役围栏与零拷贝序列化的固有业务复杂度，严禁再做机械文件拆分或目录改名。
2. **严守十大基线不变量**：继续锁死长任务不设累计轮数封顶、单一现行契约（`DisallowUnknownFields()` 零历史兼容）、Runtime Core 业务中立、单状态机单 Owner、Track B `*ReadView` 仅限 `workorchd` 消费（`ApplicationReadView` 仅限 `services/workorch`）、`C0–C5` 缓存稳定前缀、`providerSubmitted/unknown` 防重入结算、`OwnerRevisionSet` 跨 CWI 失效重开、`input_semantics` / `run.replacement` 代际替换以及终态三 ACK / 删除两段静默围栏协议。

## 2. 阶段推进状态与剩余收口拓扑

```mermaid
flowchart LR
    D0["Stage D0: 受管脚本绝对路径修复 (6add022a, 已完成)"] --> D1["Stage D1: ci.yml Node24 升级与文档收口 (d42ca2cc, 已完成)"]
    D1 --> D15["9517550d: 前向优先语义前沿与局部重开退役 (已完成)"]
    D15 --> D2["Stage D2: 部署主干执行 Go 83-CWI 真实 LLM 端到端实盘闭环 (P0 / RT-001)"]
    D2 --> D3["Stage D3: 四维一致性审计、三分法归档证据并核销 TODO.md (收官)"]
```

## 3. Stage D0（已于 `6add022a` 完成）：`ci #306` 实证根因与受管脚本修复设计

### 3.1 `ci #306` 真实失败事实与根因定位

核查 GitHub Actions Run `47646457324` Step 10（`Managed verify-ci-mvp-file with mock providers`）日志：

1. 内置 preflight 检查（`make fmt-check`、`make console-build`、`make vet`、全量 `go test -p=1 -timeout=15m -count=1 ./...`）以及 `go build -o .../bin/workorch ./application/workorch` **均已全部通过**。
2. 真实失败发生在启动受管守护进程阶段：
   ```text
   workorch server exited before becoming ready
   ERROR invoke setup failed type=initiator id=workorch/repositories error="code:4, message:invalid argument: invalid argument: llm.aiProxy.baseURL is required"
   ```
3. **根因确认**：
   - [ci.yml](../../.github/workflows/ci.yml#L53) 传入相对目录 `WORKORCH_MANAGED_VERIFY_ARTIFACT_DIR: .ci-artifacts/managed-workorch`；
   - [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh#L6-L16) 直接基于相对的 `TMP_DIR` 拼接 `SERVER_LOG`、`STEP_LOG_DIR`、`CONFIG_DIR` 与 `DATA_DIR`（均未先转换为绝对路径）；
   - `start_server()` 在启用 `use_step04_fixture` 时于子 shell 中执行 `cd "$fixture_root"`（切换到 `.ci-artifacts/managed-workorch`），随后仍以相对 `-config-dir "$CONFIG_DIR"`（即 `.ci-artifacts/managed-workorch/config`）启动二进制，导致实际查找 `.ci-artifacts/managed-workorch/.ci-artifacts/managed-workorch/config/application.toml`（文件不存在），使 `workorchconfig` 校验报错 `llm.aiProxy.baseURL is required`。

> **现行保护边界声明（禁止误改）**：
> - `$DATA_DIR/system/mcp-endpoints`（由 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh#L468) 与 [verify-mcp-stdio-workspace-execution.sh](../../scripts/verify-mcp-stdio-workspace-execution.sh#L37) 使用）属于 [storage-readmodel.md](../30-module-architecture/storage-readmodel.md) 明确保留的现行受管目录，**绝非遗留目录**，禁止删除或改路径；
> - `blocks/decision`、`blocks/approval`、`blocks/workspace` 在事件合同中仍为合法**稳定事件 owner ID**，不得机械替换；
> - `scripts/diagnostics/` 仅存放 EventHub 依赖回归说明 `README.md`，并非运行时或 CI 脚本。

### 3.2 Stage D0 修复方案与回归门禁

1. **脚本规范化绝对路径**：在 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh) 头部取得 `ROOT_DIR` 后、推导子路径前，立即创建并规范化 `TMP_DIR="$(cd "$RAW_TMP_DIR" && pwd -P)"`；同时若调用方传入相对 `WORKORCH_MANAGED_VERIFY_BINARY`，一并解析为绝对路径，确保无论 `use_step04_fixture` 是否切换 `PWD`，`-config-dir`、`dataDir`、`SERVER_LOG` 与 `STEP_LOG_DIR` 始终指向唯一绝对位置。
2. **保留 `test_release_convergence_gate.py` 门禁行**：`run_step go test "-p=$(make --no-print-directory -s go-test-package-parallelism)" ...` 必须原样保留，不得破坏 CI 第 4 步门禁合同。
3. **补充相对路径回归单测**：在 [test_release_convergence_gate.py](../../scripts/test_release_convergence_gate.py) 中新增回归用例，使用相对路径 `WORKORCH_MANAGED_VERIFY_ARTIFACT_DIR` 与 `WORKORCH_MANAGED_STEP04_FIXTURE=1` 拉起 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh)（搭配轻量 stub 二进制），断言进程在 `cd "$fixture_root"` 后仍收到绝对 `-config-dir`、可读配置含非空 `llm.aiProxy.baseURL` 与绝对 `dataDir`，且服务器成功就绪（`managed workorch service ready at`）。
4. **实测复现**：本地在启用相对路径与 `WORKORCH_MANAGED_STEP04_FIXTURE=1` 条件下跑通 `verify-ci-mvp-file` 全部子检查。

## 4. Stage D1（已于 `d42ca2cc` 完成）：CI 流水线升级与规划文档封板设计

### 4.1 `.github/workflows/ci.yml` 现代化改造

1. **升级 4 项官方 Actions 至 Node 24 原生主版本**（实仓基线与目标版本对照）：
   - `actions/checkout@v4` → `actions/checkout@v6`
   - `actions/setup-go@v5` → `actions/setup-go@v6`
   - `actions/setup-node@v4` → `actions/setup-node@v6`
   - `actions/upload-artifact@v4` → `actions/upload-artifact@v6`
   保持 `go-version: '1.26.7'`、`node-version: '22.23.1'`、6 步校验顺序与 `WORKORCH_MANAGED_VERIFY_ARTIFACT_DIR: .ci-artifacts/managed-workorch` 不变，彻底清零 Node.js 20 弃用告警。
2. **关于 `make test-tiered` 与 CI 门禁的约束说明**：
   - [test_release_convergence_gate.py](../../scripts/test_release_convergence_gate.py#L43-L76)（由 CI 第 4 步 `make verify-deployed-convergence-manifest-tests` 强制执行）明确断言 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh#L454) 必须通过 `go-test-package-parallelism`（默认 `1`）执行 `go test`，`make test` / `make test-race` 必须维持 `-p=1`；
   - 因此，已在 `Makefile` 落地的 `test-tiered` / `test-race-tiered`（纯内存/契约包 `GOTEST_FAST_PARALLELISM=4`，重型 file/SIGKILL 包 `-p=1`）当前作为本地日常加速或后续独立扩展 CI job 使用；除非同步修订 `test_release_convergence_gate.py` 门禁合同，不得直接替换受管 preflight 的 `go test` 命令。

### 4.2 规划文档状态闭合

- 修改 [workorch_simplification_next_stage_closure_design.md](workorch_simplification_next_stage_closure_design.md)（`v3.1`）头部，将 `draft` 更新为 `archived`（注明已于 `8679153a` 完成全部 Slice C0~C3 代码收口，保留非现行系统规范权威声明）；
- 在 [docs/plans/README.md](README.md) 登记本终态收口规范（`v1.1`）索引。

## 5. Stage D2：`P0 / RT-001` Go 83-CWI 真实部署端到端实盘交付规范

在 `9517550d` 合入主干后直接冻结代码改动，基于当前干净 `master` HEAD 在配置真实 LLM Provider 的独立部署环境中启动 [TODO.md](../../TODO.md) 中唯一剩余的 `P0` 核心里程碑验收（Mock CI 不得替代本阶段）。

### 5.1 部署隔离与环境基线要求

1. **产物构建**：基于干净 `master` HEAD 执行 `make build`（`build` 目标已自动串联 `console-build`），生成内嵌最新前端静态资源的单一 `./bin/workorch` 二进制。
2. **目录三分法与物理隔离**（严格遵循 `AGENTS.md` 与 [docs/README.md](../README.md)）：
   - 临时验证目录与运行日志统一置于 `/tmp/workorch-validation/`；
   - 服务运行数据目录（`dataDir`）与实盘目标 Go 工作区置于仓库目录之外的独立路径，需要长期留存的受限原始证据/原始 HTTP 错误诊断归入 Git 忽略的 `.workorch-data/validation/`；
   - 交付报告与证据索引仅存放非敏感运行指标摘要、索引、字节数与 SHA256，归入 Git 忽略的 `docs/validation-reports/`，**不主动做脱敏/清洗改写，并严禁在该目录存放临时运行数据、原始诊断或凭据**。
   - 以 `./bin/workorch --server` 启动本机 Loopback 服务，配置真实可用的 LLM Provider 与标准 Go `1.26.7` 工具链执行环境。

### 5.2 六步端到端实盘执行与运行期观测指标

实盘观测可借助仓内现行脚本 [observe-workorch-runtime-closure.sh](../../scripts/observe-workorch-runtime-closure.sh) 与 [verify-real-runtime-closure.sh](../../scripts/verify-real-runtime-closure.sh) 辅助采样：

| 实盘阶段 | 核心操作与推进动作 | 必采运行期观测指标与预期行为 |
| :--- | :--- | :--- |
| **1. 创作与准入封存** | 通过内嵌 Web Console 提交 83-CWI Go 项目 `Template`、`Goal`、`Resources` 与验收要求；审阅派生的 `DoD` 与六类独立审查结论并精确确认 | 若存在 `one-of`/歧义必须准确触发澄清阻塞；确认晋升后封存正式 `Goal/DoD` 与 `StartupInputHash`，且**确认动作绝不自动触发 Run 创建** |
| **2. 显式激活与缓存前缀核验** | 用户显式提交执行意图启动 Run，通过 TUI 与 Web Console 双端实时观察早期收敛 | 结合 `internal/pkg/llmaudit` 结构化审计字段核验：跨轮请求的 `C0–C2` `stablePrefixHash` 恒定不变；同时记录阶段组件的实际/展开 bytes、native `cached/uncached` tokens 的 `known/unknown`（bytes 不冒充 token，缺失缓存字段不当作命中 0）、物理调用次数与预算成本 |
| **3. 长程多波次编码、验证与修复** | 系统驱动 `file`、`shell`、`git`、`llm` 能力块逐 CWI 完成代码实现、密封包闭包验证与失败因果修复 | ① 验证数百轮有效增量推进下不被任何轮数上限误中断；② 当共享底层包修改刷新 `OwnerRevisionSet` 时，关联下游已通过 CWI 准确失效重开、`SM-4` Tick-1 先封存新对账代际再观测适用性，且 **`9517550d` 前向优先前沿隔离生效**：未收敛前向 CWI 优先顺次推进完毕，不再因延后重开反复被拉回前置 CWI 形成 $O(N^2)$ 抖动 |
| **4. 快照池压缩与持久化吞吐观测** | 在 CWI 收敛进度达 `25%`、`50%`、`75%`、`100%` 四个节点采样物理 `<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/run.json` 与进程内存 | 验证 `Facts.EvidenceApplicabilityDependencyPool` 有效复用重复依赖集合，[runtime_state_json_stream.go](../../internal/pkg/workorchruntimecontract/runtime_state_json_stream.go#L438) 中的 `writeSliceFieldSpan` 快路径稳定生效，单步 CAS 延迟不随轮数恶化 |
| **5. 受管中断与幂等重启恢复验证** | 在实盘运行中途执行一次受管服务重启（或观察自动租约恢复） | 服务重启后 `lease_recovery_manager.go` 与 `run_drive_gate.go`（`startRuntimeDriveGateSettlementPump` / `runRuntimeDriveGateSettlementPumpCycle` / `reconcileRuntimeDriveGateSettlement`）基于持久化聚合根自动幂等重驱，未决 `providerSubmitted/unknown` 记录走对账结算零重复副作用，已完成 CWI 证据零丢失 |
| **6. 逐项验收与正式 `Result` 物化** | 83 个 CWI 全部通过独立验证并由 `SM-2` 封存 `CoverageEvidenceBinding` | 严格按 `Result -> Workspace -> Run` 顺序完成终态三 ACK 确认，正式物化 `accepted` 状态的 `Result` 与全部交付 `Artifact` |

## 6. Stage D3：四维一致性审计与 `SD-001` 准出核销矩阵

实盘 Run 进入正式 `accepted` 终态后，按 [TODO.md](../../TODO.md) 中 `P0 / RT-001` 与 `P2 / SD-001` 启动前置条件逐项执行最终签收核验：

### 6.1 四维签收核对单

1. **交付产物独立工程核验**
   - 进入实盘产出的目标 Go 项目工作区，在脱离 WorkOrch 的独立终端执行 `go build ./...`、`go vet ./...` 与 `go test -race ./...`；
   - 逐条核对封存 `DoD` 中的 83 个工作项要求是否均有客观测试与构建通过证据支撑（绝无仅凭模型口头声称 `addressed` 混过验收的情况）。
2. **单 Owner 状态转换与恢复账本审计**
   - 检查该 Workspace 下实际物理持久化账本：
     - Run 快照与事件：`<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/run.json`、Workspace 作用域 `<dataDir>/internal/workspaces/<ws_id>/events/` 与 `<dataDir>/internal/workspaces/<ws_id>/.eventstream-stream-position.json`，以及全局 `<dataDir>/meta/eventstream/.eventstream-position/.eventstream-stream-position.json`；
     - 治理与审批：`<dataDir>/internal/workspaces/<ws_id>/decisions/tickets/`、`decisions/resolutions/` 与 `approvals/`；
     - 终态结果：`<dataDir>/internal/workspaces/<ws_id>/results/`；
     - 若期间出现非 2xx HTTP 错误，对应原始诊断（`0700/0600` 原样保全）位于 `<dataDir>/internal/workspaces/<ws_id>/runtime/llm-http-error-diagnostics/`；
   - 确认 `aggregate_invariant` 全量校验零违例、真实物理资源消耗统计完整、stale/duplicate 迟到事件被正确围栏丢弃。
3. **存储、TUI 与 Web 三端投影强一致性核验**
   - 同时比对：① 磁盘 `<dataDir>/internal/workspaces/<ws_id>/results/` 与 `runs/<run_id>/run.json` 权威数据；② `./bin/workorch` CLI/TUI（经 `ApplicationReadView`）展示的 Run 终态、CWI 进度与 Result 摘要；③ Web Console（经 Track B `*ReadView` 与 SSE 水位）展示的页面结果；
   - 断言三者在状态枚举、83 个 CWI 验收结论、Artifact 哈希与完成时间上 **100% 精确一致**。
4. **可追溯证据本地归档与 `TODO.md` 结项更新**
   - 受限原始证据/原始诊断（如需留存）原样归入 `.workorch-data/validation/rt001-go-83cwi-closure/`；
   - 将实盘最终 `Result` 索引、非敏感运行指标摘要、关键阶段 owner receipt SHA256/bytes 与体积/耗时结论汇总写入本地 `docs/validation-reports/rt001-go-83cwi-closure/summary.md`（遵循数据保真边界隔离原则，不存放原始诊断、临时数据或凭据）；
   - 执行 `git status` 与 `git ls-files -- docs/validation-reports` 确认排除清单为空，清理 `/tmp/workorch-validation/` 临时目录；
   - 在根目录 [TODO.md](../../TODO.md) 中正式勾选完成 `P0 / RT-001` 与 `P2 / SD-001` 的 4 项实盘前置核对条件。

## 7. 收尾提交序列与完成度总门禁（Final DoD）

截至 `9517550d`，前三项工程收口提交均已合入 `master`；剩余仅待真实 LLM 实盘闭环（`Stage D2 / D3`）完成后的 **1 个结项提交**（严禁在离线/Mock 环境下提前勾选 `TODO.md`）：

| 提交序号 | 提交状态 / 建议 Commit 标题 | 包含范围 | 合并准出条件 |
| :--- | :--- | :--- | :--- |
| **Commit 1** | 已完成（`6add022a`） | 修复 `Stage D0` 中 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh) 相对路径未规范化缺陷并补充回归单测 | GitHub Actions `ci #307` 全 6 步绿灯通过 |
| **Commit 2** | 已完成（`d42ca2cc`） | 升级 [ci.yml](../../.github/workflows/ci.yml) 至 `@v6` 消除 Node 20 告警并归档规划状态 | GitHub Actions `ci #307` 零 Node 20 弃用告警 |
| **Commit 3** | 已完成（`9517550d`） | 落地前向优先语义前沿与作用域精准重开退役修复，并同步 `orchestrator/readme.md` | 单测、`make vet`、`make verify-boundary-contract` 与 `make build` 全绿（本次 v1.2 文档修订与后续实盘结项一并保持干净追踪） |
| **Commit 4** | 待执行：`docs(todo): mark P0 83-CWI live closure and SD-001 prerequisites verified` | 仅在真实 LLM 环境跑通 `Stage D2 / D3` 并完成 `.workorch-data/validation/` 与 `docs/validation-reports/` 本地归档后，更新 [TODO.md](../../TODO.md) 结项状态 | 83-CWI 实盘产出正式 `accepted` `Result`、四维一致与三端核验通过、`git ls-files -- docs/validation-reports` 为空 |
