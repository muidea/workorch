# WorkOrch 架构简化终态封板与 83-CWI 实盘交付收口设计说明书

- **文档版本**：v1.1（Post-`8679153a` 评审修订与实证定稿版）
- **状态**：`active`（规划/设计说明，**不作为现行系统规范权威**；现行规范以 [设计入口](../00-core/overview.md)、[运行时阶段合同](../00-core/runtime-stage-contract.md) 与各组件 `readme.md` 为准）
- **类型**：`implementation-plan`
- **Last Verified**: 2026-12-06
- **适用仓库**：`github.com/muidea/workorch`（Go `1.26.7` / `magicCommon v1.5.18` / `magicEngine v1.5.3`）
- **核验代码基线**：`master` 分支 `HEAD = 8679153a`（第 `1,473` 次提交，`16` 个框架单元，`248` 个生产 EventHub Topics，Track A + Track B 双轨制）
- **前置已归档基线**：
  - [workorch_architecture_simplification_design.md](../workorch_architecture_simplification_design.md)（`v2.1` 总体架构简化规范）
  - [workorch_simplification_next_stage_closure_design.md](workorch_simplification_next_stage_closure_design.md)（`v3.1` `Slice C0 ~ C3` 深度代码收口，已净删 `44,593` 行落地）
- **仓内归档路径**：`docs/plans/workorch_final_delivery_and_ci_closure_design.md`（验证报告与证据索引置于 Git 忽略的 `docs/validation-reports/`，受限原始证据/原始诊断置于 Git 忽略的 `.workorch-data/validation/`，临时运行产物与日志置于 `/tmp/workorch-validation/`）

> **v1.1 评审修订说明**：相对 v1.0，本版对照实仓源码与 GitHub Actions `ci #306`（Run `47646457324`）实证日志完成 9 项修正：① 替换 §3 猜测排查矩阵为实证定位的根因（[ci.yml](../../.github/workflows/ci.yml) 传入相对路径 `WORKORCH_MANAGED_VERIFY_ARTIFACT_DIR=.ci-artifacts/managed-workorch` 后，[verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh) 未先规范化为绝对路径即在 `start_server()` 中 `cd "$fixture_root"`，导致 `-config-dir` 失效并报 `llm.aiProxy.baseURL is required`）；② 明确 `$DATA_DIR/system/mcp-endpoints` 为现行生产受管目录、严禁误删，`blocks/decision`/`blocks/approval`/`blocks/workspace` 为合法稳定事件 owner ID；③ 全文校正磁盘持久化目录、`internal/pkg/llmaudit` 包名与 `startRuntimeDriveGateSettlementPump` 等真实符号名；④ 明确 `test_release_convergence_gate.py` 对 `verify-workorch-managed-full.sh` 单测行与 `-p=1` 的硬门禁绑定，以及 `.github/workflows/ci.yml` 4 个 Actions 至 `@v6` 的 Node 24 升级清单；⑤ 严格落实 `AGENTS.md` 三分法目录规则、缓存 token `known/unknown` 口径与 `//workorch:gen value_ops=clone` 语法描述。

## 1. 现状定性、剩余缺口全景与架构冻结守卫

### 1.1 `8679153a` 提交后的工程基线定性

经过 `ac727088`（外部模块拓扑收敛与 Track B `*ReadView` 切换）与 `8679153a`（`Slice C0 ~ C3` 深度去重，单次净删 `44,593` 行代码）两轮迭代，WorkOrch 的 **`P1` 核心域复杂度与结构瘦身重构已全面达成预期目标**：

1. **模块与契约拓扑已定型**：全仓稳定收敛为 **16 个框架单元**（`1` Initiator + `4` Modules + `11` Blocks），旧碎片契约包收敛为 `definition`、`governance`、`projection`、`runtime` 4 个包；生产 EventHub Topics 压降至 `248` 个（满足 `<= 250` 门禁）。
2. **核心代码热区已完成瘦身**：代码生成器通过 `//workorch:gen value_ops=clone` 与跨包委托消除了 `71.6%` 的 `gen*Ext_*` 重复函数；标准表已切流至 `CodecStore`；`governance/biz` 完成了作用域校验与退避调度器去重；`orchestrator/biz/owner.go` 从 `3,683` 行瘦身至 `739` 行薄入口，且 `aggregate_invariant.go` 落地了只读 `evidenceCommitLedgerIndex` 与零分配焦点遍历优化（分配降低 `-27.1% B/op`）。
3. **规范文档体系已对齐**：`AGENTS.md`（于 `ac727088`）及 [README.md](../../README.md)、[TODO.md](../../TODO.md)、`docs/01-overview/`、`docs/30-module-architecture/`、`docs/00-core/definition-convergence/runtime-integration.md`（于 `8679153a`）均已同步至 `16 单元 / 248 Topics` 基线。

### 1.2 面向最终项目目标的五大剩余收口项对账

对照 [GitHub Actions ci #306 运行结果](https://github.com/muidea/workorch/actions/runs/47646457324) 与根目录 [TODO.md](../../TODO.md) 的最终交付目标，剩余工作严格收敛为以下 5 项：

| 编号 | 优先级 | 待收口事项 | `8679153a` 实测现状 | 收口准出标准 |
| :--- | :--- | :--- | :--- | :--- |
| **GAP-D1** | **P0（立即阻断）** | 修复 `ci #306` Step 10（`verify-workorch-managed-full.sh`）相对路径启动失败 | `go-ci` 在前 5 步及内置 preflight（含全量 `go test ./...` 与 `go build`）全绿后，因相对 `WORKORCH_MANAGED_VERIFY_ARTIFACT_DIR` 未转绝对路径导致 `start_server()` 读取配置失败（`exit 1`） | 规范化 `TMP_DIR`/`BINARY` 绝对路径并补充回归单测；本地相对路径复现与线上 GitHub Actions 全步绿灯（`exit 0`） |
| **GAP-D2** | **P0（核心目标）** | 完成 `RT-001` Go 83-CWI 真实部署端到端闭环 | [TODO.md](../../TODO.md) 中唯一未勾选的 `P0` 主线任务（依赖真实配置的 LLM Provider 环境，Mock CI 不能替代） | 在真实部署实例上跑通 `Goal/DoD -> 实现 -> 独立验证 -> 修复 -> 逐项验收 -> 正式 Result` |
| **GAP-D3** | **P1（工程维护）** | `.github/workflows/ci.yml` Node 24 升级 | Annotations 警告 `actions/checkout@v4`、`setup-go@v5`、`setup-node@v4`、`upload-artifact@v4` 仍使用已弃用的 Node.js 20 | 四项官方 Action 统一升级至支持 Node 24 的 `@v6`，保持清零弃用警告且不破坏 `test_release_convergence_gate.py` |
| **GAP-D4** | **P2（状态闭合）** | 闭合 `v3.1` 规划文档头部元数据状态 | [TODO.md](../../TODO.md) 与 [docs/plans/README.md](README.md) 已标记 `v3.1` 归档完成，但 `v3.1` 文件头仍写 `` `draft` `` | 将 `v3.1` 头部状态更新为 `archived`（同时保留非规范权威声明），并登记本 v1.1 文档 |
| **GAP-D5** | **P2（远期准入）** | 核销 `SD-001` 多语言扩展的四项实盘前置条件 | 4 项实盘一致性核对条件在 [TODO.md](../../TODO.md) 中处于待勾选态 | 随 83-CWI 真实 LLM 实盘闭环完成三端一致性、恢复幂等性与 owner receipt 归档后核销（严禁用 mock 提前勾选） |

### 1.3 架构冻结红线（严防过度重构）

自本阶段起，正式对代码库实施**结构性重构封板（Architecture Freeze）**：

1. **禁止新增结构拆分**：`lease_recovery_manager.go`（`1,974` 行）、`run_drive_gate.go`（`1,003` 行）以及 `file.go` / `workspace_scoped_repositories.go` 中保留的高定制物理存储表承载的是防重入结算、两阶段静默退役围栏与零拷贝序列化的固有业务复杂度，严禁再做机械文件拆分或目录改名。
2. **严守十大基线不变量**：继续锁死长任务不设累计轮数封顶、单一现行契约（`DisallowUnknownFields()` 零历史兼容）、Runtime Core 业务中立、单状态机单 Owner、Track B `*ReadView` 仅限 `workorchd` 消费（`ApplicationReadView` 仅限 `services/workorch`）、`C0–C5` 缓存稳定前缀、`providerSubmitted/unknown` 防重入结算、`OwnerRevisionSet` 跨 CWI 失效重开、`input_semantics` / `run.replacement` 代际替换以及终态三 ACK / 删除两段静默围栏协议。

## 2. 下一阶段四步收口执行拓扑

```mermaid
flowchart LR
    D0["Stage D0: 修复 verify-workorch-managed-full.sh 相对路径启动缺陷并补回归单测 (P0)"] --> D1["Stage D1: 升级 ci.yml 至 Node 24 并闭合 v3.1 文档状态 (P1/P2)"]
    D1 --> D2["Stage D2: 部署主干执行 Go 83-CWI 真实 LLM 端到端实盘闭环 (P0 / RT-001)"]
    D2 --> D3["Stage D3: 四维一致性审计、分级归档证据并核销 TODO.md (收官)"]
```

## 3. Stage D0：`ci #306` 实证根因与受管脚本修复设计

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

## 4. Stage D1：CI 流水线升级与规划文档封板设计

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

待 `Stage D0` 与 `Stage D1` 合入且 GitHub Actions 全绿后，冻结代码改动，在配置真实 LLM Provider 的独立部署环境中启动 [TODO.md](../../TODO.md) 中唯一剩余的 `P0` 核心里程碑验收（Mock CI 不得替代本阶段）。

### 5.1 部署隔离与环境基线要求

1. **产物构建**：基于干净 `master` HEAD 执行 `make build`（`build` 目标已自动串联 `console-build`），生成内嵌最新前端静态资源的单一 `./bin/workorch` 二进制。
2. **目录三分法与物理隔离**（严格遵循 `AGENTS.md` 与 [docs/README.md](../README.md)）：
   - 临时验证目录与运行日志统一置于 `/tmp/workorch-validation/`；
   - 服务运行数据目录（`dataDir`）与实盘目标 Go 工作区置于仓库目录之外的独立路径，需要长期留存的受限原始证据/原始 HTTP 错误诊断归入 Git 忽略的 `.workorch-data/validation/`；
   - 交付报告与证据索引仅存放结论、索引、字节数与 SHA256，归入 Git 忽略的 `docs/validation-reports/`，**严禁在 `docs/validation-reports/` 存放临时运行数据、原始诊断或凭据**。
   - 以 `./bin/workorch --server` 启动本机 Loopback 服务，配置真实可用的 LLM Provider 与标准 Go `1.26.7` 工具链执行环境。

### 5.2 六步端到端实盘执行与运行期观测指标

实盘观测可借助仓内现行脚本 [observe-workorch-runtime-closure.sh](../../scripts/observe-workorch-runtime-closure.sh) 与 [verify-real-runtime-closure.sh](../../scripts/verify-real-runtime-closure.sh) 辅助采样：

| 实盘阶段 | 核心操作与推进动作 | 必采运行期观测指标与预期行为 |
| :--- | :--- | :--- |
| **1. 创作与准入封存** | 通过内嵌 Web Console 提交 83-CWI Go 项目 `Template`、`Goal`、`Resources` 与验收要求；审阅派生的 `DoD` 与六类独立审查结论并精确确认 | 若存在 `one-of`/歧义必须准确触发澄清阻塞；确认晋升后封存正式 `Goal/DoD` 与 `StartupInputHash`，且**确认动作绝不自动触发 Run 创建** |
| **2. 显式激活与缓存前缀核验** | 用户显式提交执行意图启动 Run，通过 TUI 与 Web Console 双端实时观察早期收敛 | 结合 `internal/pkg/llmaudit` 结构化审计字段核验：跨轮请求的 `C0–C2` `stablePrefixHash` 恒定不变；同时记录阶段组件的实际/展开 bytes、native `cached/uncached` tokens 的 `known/unknown`（bytes 不冒充 token，缺失缓存字段不当作命中 0）、物理调用次数与预算成本 |
| **3. 长程多波次编码、验证与修复** | 系统驱动 `file`、`shell`、`git`、`llm` 能力块逐 CWI 完成代码实现、密封包闭包验证与失败因果修复 | ① 验证数百轮有效增量推进下不被任何轮数上限误中断；② 当共享底层包修改刷新 `OwnerRevisionSet` 时，关联下游已通过 CWI 准确失效重开，且 `SM-4` Tick-1 先封存新对账代际再观测适用性 |
| **4. 快照池压缩与持久化吞吐观测** | 在 CWI 收敛进度达 `25%`、`50%`、`75%`、`100%` 四个节点采样物理 `<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/run.json` 与进程内存 | 验证 `Facts.EvidenceApplicabilityDependencyPool` 有效复用重复依赖集合，`run_physical_json` 的 `writeSliceFieldSpan` 快路径稳定生效，单步 CAS 延迟不随轮数恶化 |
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
     - Run 快照与事件：`<dataDir>/internal/workspaces/<ws_id>/runs/<run_id>/run.json` 与 Workspace 作用域 `events-*.jsonl`（及 `.eventstream-position`）；
     - 治理与审批：`<dataDir>/internal/workspaces/<ws_id>/decisions/tickets/`、`decisions/resolutions/` 与 `approvals/`；
     - 终态结果：`<dataDir>/internal/workspaces/<ws_id>/results/`；
     - 若期间出现非 2xx HTTP 错误，对应原始诊断（`0700/0600` 原样保全）位于 `<dataDir>/internal/workspaces/<ws_id>/runtime/llm-http-error-diagnostics/`；
   - 确认 `aggregate_invariant` 全量校验零违例、真实物理资源消耗统计完整、stale/duplicate 迟到事件被正确围栏丢弃。
3. **存储、TUI 与 Web 三端投影强一致性核验**
   - 同时比对：① 磁盘 `<dataDir>/internal/workspaces/<ws_id>/results/` 与 `runs/<run_id>/run.json` 权威数据；② `./bin/workorch` CLI/TUI（经 `ApplicationReadView`）展示的 Run 终态、CWI 进度与 Result 摘要；③ Web Console（经 Track B `*ReadView` 与 SSE 水位）展示的页面结果；
   - 断言三者在状态枚举、83 个 CWI 验收结论、Artifact 哈希与完成时间上 **100% 精确一致**。
4. **可追溯证据本地归档与 `TODO.md` 结项更新**
   - 受限原始证据/原始诊断（如需留存）归入 `.workorch-data/validation/rt001-go-83cwi-closure/`；
   - 将实盘最终 `Result` 索引、关键阶段 owner receipt SHA256/bytes 与体积/耗时结论汇总写入本地 `docs/validation-reports/rt001-go-83cwi-closure/summary.md`（不存放原始诊断、临时数据或凭据）；
   - 执行 `git status` 与 `git ls-files -- docs/validation-reports` 确认排除清单为空，清理 `/tmp/workorch-validation/` 临时目录；
   - 在根目录 [TODO.md](../../TODO.md) 中正式勾选完成 `P0 / RT-001` 与 `P2 / SD-001` 的 4 项实盘前置核对条件。

## 7. 收尾提交序列与完成度总门禁（Final DoD）

整个收尾阶段控制在 **3 个职责清晰的小提交** 内完成（注：`Stage D2/D3` 需在具备真实 LLM Provider 的实盘环境完成，严禁在离线/Mock 环境下提前勾选 `TODO.md`）：

| 提交序号 | 建议 Commit 标题 | 包含范围 | 合并准出条件 |
| :--- | :--- | :--- | :--- |
| **Commit 1** | `fix(ci): canonicalize relative artifact paths in verify-workorch-managed-full.sh` | 修复 `Stage D0` 中 [verify-workorch-managed-full.sh](../../scripts/verify-workorch-managed-full.sh) 相对 `TMP_DIR`/`BINARY` 未规范化导致的 `use_step04_fixture` 配置路径失效，并补充 [test_release_convergence_gate.py](../../scripts/test_release_convergence_gate.py) 回归单测 | 本地相对路径 `verify-ci-mvp-file` 通过、`make verify-deployed-convergence-manifest-tests` 通过，且 GitHub Actions `ci.yml` 全 6 步 **100% 绿灯** |
| **Commit 2** | `chore(ci,docs): upgrade github actions to node24 and archive plans` | 升级 [ci.yml](../../.github/workflows/ci.yml) 至 `@v6` 消除 Node 20 告警；闭合 `v3.1` 头部元数据并归档本 `v1.1` 规范至 `docs/plans/` | GitHub Actions 绿灯且 Annotations 零 Node 20 弃用告警；`make verify-boundary-contract` 与 Markdown 链接检查全绿 |
| **Commit 3** | `docs(todo): mark P0 83-CWI live closure and SD-001 prerequisites verified` | 仅在真实 LLM 环境跑通 `Stage D2 / D3` 并完成 `.workorch-data/validation/` 与 `docs/validation-reports/` 本地归档后，更新 [TODO.md](../../TODO.md) 结项状态 | 83-CWI 实盘产出正式 `accepted` `Result`、三端一致性核验通过、`git ls-files -- docs/validation-reports` 为空 |
