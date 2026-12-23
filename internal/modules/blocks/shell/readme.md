# Shell 能力组件

Status: active

Type: capability-block-contract

Last Verified: 2026-12-20

## 功能范围与边界

`blocks/shell` 是本地 `shell/command` 与 `validation/managed_session` 的 capability owner。

- `shell/command` 在 workspace deliverable directory 中执行受控命令，并以 workspace-durable effect 观察为准。
- `validation/managed_session` 只执行 owner catalog 已确认的 sealed recipe，在隔离的临时 workspace 副本中运行，effect 为
  `ephemeral_session`。

### 内部平台与语言工具链分层

- `biz/`（21 个生产文件）：语言中立平台层，负责 EventHub owner 生命周期、命令策略、单进程执行路径、隔离沙盒底座（由工具链 `ClosureSpec` 声明 `RequiredRootFiles` / `OptionalRootFiles` 及 host cache env override）、有界原始输出存储、实际复制输入依赖与对账批处理。
- `biz/toolchain/`：语言中立共享合同叶包（`CommandRequest`、`CommandResult`、`ClosureSpec`、`Host` 回调、`RawStore` 接口与显式静态 `ResolveAdapterKind` / `ResolveProtocolKind` 分派；未知协议 `fail-closed` 拒绝）。
- `biz/toolchain/golang/`（34 个生产文件）：隔离的 Go 专属验证适配器，承载 Go AST/结构/入口检查、`shell/go-test-json/v1` 解析、包/模块闭包、四阶段合取与失败诊断；只依赖 `biz/toolchain`，不反向依赖 `biz/`。原 `bridge_exports.go` 测试桥接层已彻底拆除，纯 Go 单元测试与各 `*_unit_test.go` 已同包就近迁入 `biz/toolchain/golang/`，`biz/` 仅保留平台、EventHub、沙盒、RawStore 与策略相关集成测试（且 `scripts/verify-boundary-contract.sh` 固化防回退门禁，禁止再引入 `bridge_exports.go` 或 `F_/C_/V_` 测试穿透符号）。

原始进程输出和执行细节保留在 Shell-private adapter；跨 owner 只返回有界 evidence、validation observation、effect fact 与
`RuntimeOperationReceipt`。

原始 stdout/stderr 保持本次实际取得的 bytes，不为脱敏替换，也不按命令名称删除进度行。
通用 FailureMessage 只携带原失败阶段与退出事实，不塞入改写的工具输出；原输出仍由 owner 受限证据链保全。
显式 `OutputPreview` 继续受原预览边界约束（当 `go test -json` 存在失败检查时优先截选失败用例与构建诊断片段，仍仅用于审计/人工排障，严禁投影进入 LLM prompt），不进行敏感词替换，不代表完整原始输出或新的验收 credit；`blocks/shell` 对省略的原始命令 stdout/stderr 仅设置 `OmittedReason = "raw_shell_command_output"` 与字节统计，不主动伪造 `Redacted = true`（`RuntimeOriginalDiagnostic` 对 `ValidationDiagnostic` 预览的既有脱敏约定仍由核心 feedback 合同负责）。

## 组件交互及合同

| 交互方 | 方向 | concrete typed 合同 |
| --- | --- | --- |
| Orchestrator | Orchestrator → Shell | `AcquireRuntimeCapabilities`、`AcquireRuntimeOperationAdmissibility`、`ProbeRuntimeOperationFeasibility`、`ProbeRuntimeSemanticProofFeasibility`、`ProbeRuntimeOwnerFactProspectiveSatisfaction`、`QueryRuntimeCWIReconciliation`、`ExecuteOperation` Command/Result |
| Orchestrator | Shell → Orchestrator | typed receipt query/commit；execute 只消费完整 `RuntimeOperationExecutionContext + SealedRuntimeOperation` |
| File owner | 经 Orchestrator fact 输入 | persisted workspace manifest/observation；Shell 不直接读取 File service/repository |
| OS process | Shell-private | command argv、workspace/scratch、timeout、process-group、bounded output 与 filesystem effect observation |

Prospective satisfaction 是 Shell-owner 的纯 factual query：它只校验一个 activation-sealed recipe declaration 经 owner adapter
按 exact File manifest 解析后的 recipe 在给定 resulting manifest 上
是否满足 owner 声明的 bounded `all_of` target constraint，不选择 target、action、retry 或 Runtime 状态。

## 不变量与非职责

### 生命周期与排空合同

- `Start` 通过 Base checked SimpleObserver API 逐成功 topic 记账；第 N 个失败保留同一 owner 与成功订阅。Start 关闭后不可重新打开代次。
- `BeginShutdown` 关闭 fresh root 准入；每个实际 EventHub handler 从准入到真实返回都持有 owner Lifecycle 票。cancel/调用者等待超时不释放票，因此子进程等待和 nested receipt commit 都留在实际执行 handler 的排空范围。
- Execute 的显式 drain 只做 sealed command 校验与 exact persisted receipt 查询/重放；未命中必须另取 fresh 票，不能借 drain 创建新 effect、governance receipt 或重新执行。其他 capability/admissibility/feasibility/reconciliation 查询在关门后拒绝 fresh root。
- `Quiesce(ctx)` 等待本 owner 真实在途归零；超时保留 adapter、订阅和同一 owner 引用，可使用独立预算重试。局部归零不封闭合法 drain，最终 Teardown 仍必须由应用共享 Hub/任务全局屏障后的调用方授权，不能把退订当作排空。
- `Biz.Teardown(ctx)` 返回 error，每项退订真实成功才 pop，失败或取消保留未释放依赖。`Module.Stop` 成功才清空 owner；public void `Teardown` 的失败交给 framework guard。生命周期配置/最终释放调用由调用方串行化，不持有跨 Hub action 的 owner 锁。
- `OwnerQuiescenceWaitsForRealHandlerAndRetainsRetryDependencies`、`OwnerQuiescenceExplicitReceiptDrainStillWaitsForCompletion` 与 ResourceLedger/Module tests 验证本地阻塞、取消、关门、retry 和 partial Start；这些测试不证明全进程所有 owner 已适配，也不改变 SM-1～SM-4 业务合同。

### 实际复制输入依赖

非空实际复制集合另以 `evidence-applicability-dependencies/v1` 保留独立快照，不是 currentness certificate。
`QueryRuntimeValidationReadDependenciesCommand/Result` 支持同一 `(WorkspaceID, RunID)` 下多条原复制文件 selector 的批量只读重读（`Items`，单批内按相对路径复用文件 bytes/size/mode 缓存而不跨越该次调用边界）；
接收端对批内每项独立反查原 persisted receipt 与完整 `ReadSource`（transaction、operation hash、execution key/fence），再由
Workspace typed read 取得目录，不使用 caller directory。读取以原文件数／总字节边界执行，拒绝 symlink、特殊
对象和越界 selector；实际 missing 与读取错误分开，部分集合不能冒完整观察。返回 exact request/state revision/
receipt hash 与完整 raw-canonical set，零进程、session、effect、receipt 或预算消费。
Orchestrator 的 SM-4 adapter 只提交 owner 事实；SM-2 私有事务判断当前性、stale 与 exact reopen。
新 query 在 BeginShutdown 后拒绝，在途 nested reads 持票直到真实返回。缺失或不符合当前合同的请求拒绝。
本合同不枚举新文件、不是跨文件原子快照，也不证明子进程所有读取已被追踪。
Unix current-dependency read 逐层以 pinned directory descriptor、`openat/O_NOFOLLOW` 打开原 canonical selector，
避免检查后 parent/final symlink 替换重定向；`O_NONBLOCK` 防止 racing FIFO 在 regular-file gate 前阻塞。
非 Unix 尚无对应安全实现，明确拒绝 current query，不返回完整观察；历史 receipt 的读取不受此查询限制。
这是一次有界逐文件观察，不保证读取后资源持续不变，也不构成跨文件原子快照。
`biz/validation_read_dependencies_test.go` 覆盖实际 bytes/mode、错误来源、missing/error 与零 commit；
`biz/validation_dependency_open_unix_test.go` 固定 parent/final symlink、非规范 selector、FIFO、取消及 binary hash/mode。
`pkg/events/read_dependencies_test.go` 覆盖完整 fence/set、资源身份和返回隔离。

managed validation 的 scratch 复制同时记录每个实际复制文件的全流 bytes SHA-256、字节数、目标和复制权限；
同一次 `io.Copy` 将原字节写入副本并计算 hash，不从先前 catalog、sealed `TargetRefs` 或执行后的 newer 文件猜前像。
文件数与累计实际复制字节受既有 8192 files／256 MiB 边界约束；复制中超限或任何错误均拒绝返回完整依赖集合。
原始字节不因 hash 记录被替换或清洗。

新 managed execute 必须在物理执行前具有 exact transaction `DefinitionRevision`。Shell 将实际复制集合转为
`RuntimeOperationEvidence.OwnerRevisionSet`，资源身份为 `capability / blocks/shell/<WorkspaceID> / workspace_target /
<TargetRef>`，`Revision` 为复制流 hash。新读取使用 `shell-validation-copied-input/v2`：`DependencyHash` 绑定
Workspace、文件 bytes/size/mode 与 actual full-copy 协议、排除目录、文件/字节上界；recipe、command/args、check
attestations 与 validation scope 不选择复制输入，仍由原 sealed operation、receipt 和 validation observation 完整绑定，
不混入实际读取选择器。相同 bytes/mode 与复制策略的多 CWI 读取可幂等合并，版本或读取选择器冲突仍拒绝。
typed receipt 保存原集合，后续 exact replay 不重新复制。
执行失败但已完成复制时同样保留该读取来源；未完成复制不补造完整集合。receipt-to-fact/hash/reload 的接收合同由
Orchestrator 的原事务负责，不增加 SM-1～SM-4 transition、availability 或 credit。

这是 Shell 复制输入的 owner observation，不是子进程 syscall 读取追踪，也不证明外部 module/cache、网络或环境
全部依赖已被枚举。完整 workspace 复制会实际读取未被 native check 选中的文件；不能按 operation targets 裁去这些
事实，也不能将这些读取称为逐 CWI semantic proof。scratch 不是 OS／网络／凭据强隔离，复制和 source version 观察
不构成跨文件原子快照；该集合也不替代 current owner query、stale/reopen、assessment/artifact 或 terminal union。
独立字节与真实 typed owner 回归见 `biz/validation_read_dependencies_test.go`。

### 执行与证明不变量

- `shell/command` 不得伪装成 `effect=none` validation；managed validation 不能退化为任意命令字符串。
- execute 前必须验证 producer、同步 Result、sealed payload、owner catalog、target scope、execution key/fence 和 receipt authority。
- managed validation 必须在隔离副本中运行；临时 effect 不得写回 deliverable，scratch 和进程组必须按策略释放。
- activation-declared recipe 可以是固定 transport 或具有明确执行／隔离／诊断范围的 Shell owner-adapter ref；模板不得携带
  语言 command/args/env。Shell 只依据同一 request 绑定的 File-owner manifest 解析具体 recipe，且该解析只产生 owner fact，
  不触发 Runtime 状态。Shell 只有在 Orchestrator request 携带 exact Definition-owned
  `RuntimeValidationProofRequirement` 时，才可对 matching recipe 发布逐 CWI applicability binding；recipe ID、进程 exit 0、
  zero-work marker 或 surface-wide check union 都不能自行成为 CWI proof。
- applicability binding 必须把每个 Definition check 映射到 Shell-owner 的 exact observation protocol 与 native check
  identity，并随 sealed execution authority 一同哈希封存。reconciliation 只读取 exact completed dispatch 的正式
  receipt 与原依赖 selector 的当前观察，不执行 recipe、不重新裁决历史 checks。普通执行只承认该 protocol adapter 产生的 typed
  check attestation；raw stdout/stderr（包括 `WORKORCH_CHECK_PASSED=*`）、recipe ID 或任意进程自报 marker 只能是诊断，
  不能填充 passed check authority。另一个 CWI/native check 即使来自同一 recipe 也不能获得当前 CWI credit。
- recipe 的静态/输入 `Readiness` 与 requirement readiness 分开。一个 ready recipe 可以同时发布 ready CWI 的 exact binding、
  missing CWI 的 exact preparation 和另一 CWI 的 `ProofRequirementUnavailability`；preparation 封存 requirement、catalog revision、native mapping 与完整 prospective
  all-of target constraint，但不授予 proof/dispatch。File 完成 Profile 已声明的 acquisition 后，Shell 必须 fresh acquire
  workspace manifest 并重新发布 binding；旧 preparation、别的 CWI 或别的 protocol mapping 不得复用。
- workspace-durable command 的 observed change 必须落在 sealed targets 内；未声明 effect 必须 rejected。
- prospective constraint 只支持 bounded `all_of`；不发布 clause `any_of`、surface `one_of` 或隐式可选 recipe。
- 全部八个 Runtime ingress 都是 strong call：必须先确认同步 `Result` 与 exact `kernel/orchestrator` producer，再解析 concrete
  Command；Post/nil Result、错误 producer 或错误 concrete payload 均不得启动进程、读取 workspace 或访问 receipt authority。
- Shell 只署名 capability、feasibility、validation、effect 和 receipt fact；不拥有 CWI credit、repair、retry、governance 或 terminal。
- managed Go validation 的 bounded tool output 若明确报告依赖元数据问题，Shell 必须发布
  `validation_dependency_mismatch + dependency_contract`，即使 sealed recipe 只携带 generic build hint；incidental
  `*.go:line` 不得成为 implementation repair candidate。明确缺少 module checksum 且 sealed root scope 含 `go.mod` 时，
  仅将 `go.sum` 作为依赖元数据表面：scope 已有该文件时发布 `module_checksum_update_required` 及有界候选，
  否则发布 `module_checksum_create_candidate`，不伪造不存在文件的 structured observation。
  当前 software-dev Profile 分别声明 File existing-scope edit 与 prospective create-only write，File 独立确认当前表面、
  权限及版本；原 importing source 和验收输入不可借依赖诊断进入修复。其他依赖失败不借用 checksum 路由。
  project-build/test/race 的完整、已知、source 未变的构建／依赖失败也发布同一 typed diagnostic；原阶段、退出码、
  原文引用和失败结论保留。超时、cleanup、原文存储或 source 完整性失败不产生修复归属。
- managed Go validation 只在 bounded tool grammar 命中时发布领域中立的可路由 owner code：`module_manifest_parse_failed` 对应
  manifest-scoped `go.mod|go.work|go.sum:line`，`source_compile_failed` 对应 manifest-scoped `*.go:line[:column]`/package conflict，
  `test_failed` 对应 typed test observation。无法精确分类的非零退出保留 `shell_exit_nonzero`，不得借 generic code 进入
  software-dev repair route。`go test -json` 的编译诊断只从有界 `output|build-output` 事件的 `Output` 字段解码，再与
  sealed File manifest scope 求交；JSON envelope、任意外部路径和未封存 target 都不能形成 repair candidate。
- structured validation observation 的 diagnostic hash 必须使用共享 canonical contract，绑定 schema/class、owner code、
  evidence target type、stage/operation、diagnostic targets 与 sealed validation scope；不得使用只覆盖 class/path 的 owner-private
  digest。diagnostic operation kind 必须是实际 sealed Shell operation kind；Shell 不选择匹配 route、repair owner、confirmation
  protocol 或终态。
- 原始 stdout/stderr、secret 和自由文本 diagnostic 不得进入 Runtime authority；公开 diagnostic 只提供有界阶段事实及受限原文引用，不用脱敏改写的工具输出充当原文。
- managed native check 的 failure feedback 从同一 JSON event 关联 check/case 与 assertion location，仅对 sealed validation
  scope 内的唯一相对路径发布 `CheckFailures`（最多64项，超限显式标记）。适用的完整 `AssertionText` 通过受限 typed feedback
  传递，`DiagnosticHash` 绑定精确正文；新失败附带可选 `validation/check-failure` 诊断协议，`ComparisonHash` 只归一本 owner 当前 scratch
  前缀及其中 Go testing 自动生成的目录后缀，不抹掉任意临时路径、文件名或断言值。旧回执及 v1 digest 不改写。
  只有 exact package/case 的 native fail 才可附带 `ReportedAssertion`；passing/skipped case 的日志不能描述另一个失败。
  自报的 expected/observed shape 是有界诊断而非独立事实、执行证明、通过标记或 repair authority。父检查 PASS 但子检查 skip 时发布
  `IncompleteChecks`，transcript 截断时发布 `OutputTruncated`，两者均不能满足 native-check proof。Shell 不裁决修复因果。
- `TestReferenceValidationGraderRejectsWeakAndUnrelatedEvidence` 使用固定行为 grader 校准不同合法文件中的正确实现、不可调用/
  错误实现、静态标记、删除断言、whole/subcheck skip、依赖缺失与 A 失败/B 修改。删除断言由既有 owner declaration
  prerequisite 拒绝；父检查 PASS/子检查 skip 由 native observation 拒绝。此测试只证明该 reference fixture 与协议，不能
  宣称 AST 中出现断言即可证明任意 Goal/DoD，也不构成 DCE producer evidence。


### Validation input boundary

The original Goal/DoD remains the acceptance baseline. Added checks may only
refine or supplement it consistently and conjunctively; a new input version,
approval, reference repository or passing test cannot waive an original criterion.
An old test implementation is not itself the criterion: changing it still requires
a criterion-preserving contract, not merely a failing result. Identity isolation
alone grants no replacement authority. The reviewed entrypoint adapter below requires independent
input review and is not a way to bypass an original failed criterion.

`shell/reviewed-entrypoint-validation` declares an independent native-check identity
(`_EntrypointInput`) and exact `workorch_validation/entrypoint/` input path for a newly sealed
activation. It does not rename, delete or select older checks, and cannot change
an already sealed activation, binding or receipt. The immutable Definition
requirement/check identity is unchanged. A single-input contract cannot advertise
partial support for a multi-check all-of requirement.

Structural readiness and instrumented execution are necessary but not sufficient
semantic calibration. An input that merely has a reachable assertion, starts a
delivery process or passes its own tests cannot authorize replacement of the
previous verification input. A ready reviewed owner binding carries a mandatory exact
`InputReview` subject: the complete versioned input namespace (helpers/fixtures
included) and present Go module/workspace definitions, with content hashes and
the immutable requirement/native mapping. The ordinary envelope is 16 files and
64 KiB per subject (multi-failure uses the explicit larger corpus below); unavailable/invalid-UTF-8/symlink/over-capacity inputs produce an
explicit `validation_input_review_*` unavailability, never truncated review.
Unrepresentable multi-check mappings are also explicit unavailability. Missing
inputs may use the existing exact create-only preparation; creation is not review
or validation credit. Freshness dependencies retain the bytes actually reviewed,
not a later re-read that might hide an intervening edit.

Only a complete consistent LLM report can pass Orchestrator's subsequent binding
gate, and actual validation/assessment remain required. Capability and scripted-provider
tests do not constitute release-grade semantic calibration of arbitrary Goal/DoD.

All review-capable recipes require the sole current `validation/input-consistency` contract.
The complete criterion obligations and declared proof consumers are reviewed together; no earlier report format is selected.
Adapters name distinct execution/isolation/diagnostic scopes, not historical releases.
Unsupported protocol/adapter combinations fail closed. Shell supplies source and scope facts only; it does not grant credit,
open tickets or transition Runtime.

#### Per-CWI review and execution scope

单检查隔离执行显式声明为 `shell/isolated-package-validation`，
使用 `shell/go-test-json/isolated-package-behavior` 与 `_IsolatedInput` native identity；它保持原单检查限制。
Each check has an independent package:
`workorch_validation/isolated/<lowercase-native-identity>/input_test.go`.
Its optional conjunctive supplement is `behavior_test.go` in the same package.
The review subject contains this entire package directory (helpers/fixtures included)
plus present root `go.mod`, `go.sum`, `go.work` and `go.work.sum`, still bounded by
16 files / 64 KiB. Other CWI packages do not consume this subject's budget or change
its hash. All namespace inputs remain protected mutation targets, independently of
the current CWI's review scope. v3 retains its namespace-wide contract for old seals.
Before review and execution readiness, Shell compares this package's actual files
and present root definitions with the bound File manifest. Unlisted/missing helpers
or fixtures report `validation_input_review_source_set_changed`; symlinks and nested
modules/packages fail closed. The read-only directory scan is bounded to 256 entries
and never traverses neighboring CWI packages. Neither the file set nor review bytes
are truncated to obtain a binding.
The subject also seals `ScopeContractRef + ScopeRequirements`, an explicit bounded
owner description of this execution boundary. LLM review receives it in full in C3;
changing the scope invalidates old reports even when input bytes are unchanged.

Shell selects only the exact reviewed package and original/supplemental native checks;
it does not compile or select neighboring checks through `./...`. Coverage uses exact
module-qualified implementation package identities from the sealed manifest, excluding
the harness namespace, also for Go-built children. This is package membership isolation,
not an OS sandbox, semantic proof or proof that the full project test suite ran. An original
full-suite/build criterion still requires explicit actual execution/assertions by its input;
historical failures may not be silently omitted to satisfy that criterion.

Every current-package Go source is structurally inspected, including non-test helpers.
Runner overrides, effectful initializers, cgo and imports of other validation packages
are unsupported. The selected adapter determines native-test membership: conjunctive/project
packages allow helper methods; multi-failure additionally inventories and independently reviews
ordinary additive native tests, then executes them in the project conjunction. These tests cannot
replace exact required checks or acquire their CWI credit. Nested Go packages/modules and intermediate
module/workspace definitions are explicit `validation_input_review_scope_unsupported`;
invalid helpers, symlinks, unreadable or oversized inputs fail closed. This bounded
closure does not certify arbitrary dynamic file/process dependencies: a review cannot
declare consistency when it requires unreviewed external harness code or fixtures.

Exact create-only preparation carries the bounded owner-authored
`ContentContractRef + ContentRequirements` (`shell/go-test-input/isolated-entrypoint/v1`).
The catalog hash binds both; semantic acquisition and operation C3 preserve them with
the exact target/native mapping. Core and File do not infer Go rules. Generation does
not grant review, validation or acceptance credit, and does not permit editing old inputs.

`validation_input_package_test.go` covers 25 simultaneous CWI subjects, complete helper
freshness, actual/manifest membership mismatch, scope/capacity rejection and real Go
execution with broken neighboring inputs and unlisted helper rejection.
The Orchestrator isolated-review mainline covers multiple CWI completion, tri-state review,
ticket/re-review, five restart cuts and duplicate Result→Workspace→Run delivery.
The normal HTTP authoring/restart-compiler test covers 24 original criteria / 27 CWIs
using the shipped template without patching its bootstrap. None is real-model or release
DCE evidence, nor acceptance of the user's actual multilingual bridge.

Shell reports only facts. Orchestrator's existing owner-private SM-2/3/4 events
remain responsible for binding, credit, bounded failure and delivery; there is no
calibration state machine in the template, File owner, Soul or projection.

An external reference repository is optional supporting material, not a prerequisite
for ordinary workspace execution. Neither its CI result nor process coverage proves
that an arbitrary verification input preserves the workspace's Goal/DoD semantics.

#### 多检查 requirement 输入包

package 合取 activation 可选择 `shell/conjunctive-package-validation`，且必须显式声明
`validation/input-consistency`；缺失或不支持的 review protocol 在 recipe 解析与检查映射前拒绝。
其 native observation 为 `shell/go-test-json/conjunctive-package-behavior`。完整 canonical requirement 的
SHA256 固定一个 `workorch_validation/conjunctive/<requirement-digest>/input_test.go`，每个 required check
具有不同 `_Check_<check-identity>_ConjunctiveInput` native identity。共同 CWI 检查及各源 Obligation verification
全部进入同一 package、完整 review 和同一合取执行；缺项、重复、别名或跨 requirement/protocol 混合均不可用。

create-only preparation 返回一个 exact target 与完整 native mapping、
`shell/go-test-input/conjunctive-entrypoint/v1`；不是逐项补造部分 proof。
全部 package helpers/fixtures 与根定义合计仍限 16 files / 64 KiB，native checks 仍限 32；
超界显式 unavailable，不截断或提高限制。合取 package 允许同包 helper method；普通合取协议只执行已声明的原／补充 Test。
multi-failure 的额外 Test 采用下述完整独立 inventory/review 合同。仍拒绝 init、TestMain、effectful initializer 和跨 harness 引用；每项仍需真实 testing.T 断言、逐判据一致性评审与实际行为观察。
各成员的 supplement 使用同 package 中不同 exact 文件，不得别名；单输入 compile-repair 不获得多成员修复权限。
当前能力不提供任意输入替换或一般多成员 compile-repair，不能用实现修复绕过输入保护。

完整 scope contract `shell/go-test-input/conjunctive-package-review/v1` 随 catalog/hash/review 封存。
实际执行只选择该 package 的所有 exact checks；任一 failed/skipped/incomplete、输出截断或 source drift
均不能满足完整 proof。源 Criterion/Declaration 原文由 Definition 提供；Shell 不解释自然语言、裁决 credit
或重建 authority。各 adapter 的单检查限制、native identity 和执行 scope 独立，不因选择其他 adapter 扩大原 seal。

`validation_input_conjunction_test.go` 覆盖完整 preparation/review、B 改判据后的新 package、mixed identity 拒绝、
容量与降级拒绝、实际 A+B 执行、B 缺失／失败／跳过、extra Test、unlisted helper 与独立 supplement。
`TestDriveRuntimeSharedSourceObligationOwnerMainline` 使用真实 File/Shell、Run CAS 和 Result→Workspace→Run，
provider 为脚本替身；它不代替公开 authoring、真实模型、任意领域 proof 或 release DCE 验收。

#### 根 module 与逐 CWI 验证合取

Shell-private `runShellProjectConjunction` 复用 `validation_project_conjunction.go` 的事实生产器，
在同一 managed workspace 副本和同一本次封存的 operation deadline（显式声明范围 1000–600000ms，未声明时使用 owner 默认期限） 内依次运行
`go build ./...`、`go test -json -count=1 ./...`、`go test -race -json -count=1 ./...`，
最后独立运行准确映射的当前 requirement 原／补充检查及实现行为观察。
前三阶段不使用最后阶段的 coverage；完整项目成功不能替代当前 CWI 的准确检查通过或实际行为。
最后行为转换之后再次反证完整 source/member 身份和总期限；所有阶段仍保留原始 stdout/stderr bytes、
总字节数、SHA256、容量不足标记、实际 argv/scope、测试数、进程组清理及 source 前后身份。
旧输入或相邻 harness 失败、skip、race、source 变化、缺检查映射或行为未观测均不能完成合取。
已知工程失败保留真实 exit code，不能因当前 CWI 尚未执行而降成结果未决。
最后的 exact-reviewed 阶段缺少真实行为或原生检查失败时，沿既有 typed diagnostic 合同报告；
不将前三阶段或相邻测试的通过／失败借为本 CWI 的语义结论。缺行为的补充输入仍须匹配原检查，
保留所有原输入，经过 fresh owner 观察与独立审查后才可再验证；诊断本身零 credit。

`validation_project_conjunction_runner_test.go` 使用真实 Go 和真实 managed copy 验证完整四阶段正例、
旧输入失败、相邻编译失败、跳过、race、前三阶段成功而最后行为失败、source 变化、缺映射及准确期限。
显式新 activation 可声明 `shell/project-conjunction-validation` 和 `validation/input-consistency`。
同一 adapter 使用 `validation/input-consistency` 组合评审：Shell 从原 compiled requirement
复制完整 typed lineage declarations 到实际输入 subject，重新绑定完整 subject hash；不裁决规则是否满足，
不提供 Runtime/Git/未来 ACK 事实，不授 credit。所有输入审查采用唯一当前合同；不同执行范围由各 adapter 明确声明。
`biz/validation_proof_composition_test.go` 固定实际 publication、原声明隔离与 unsupported adapter fail-closed；
组合语义见 [Validation Proof Composition](../../../../docs/00-core/runtime/validation-proof-composition.md)。
它使用 `shell/go-test-json/project-conjunction-behavior`、`_ProjectInput` native identity 及
`workorch_validation/project/<canonical-requirement-digest>/`，每个原／源义务检查完整映射同一 requirement package。
每项 attestation 封存有序四阶段的 `ExecutionStagesHash`；content/review 合同分别为
`shell/go-test-input/project-conjunction/v1` 与 `shell/go-test-input/project-conjunction-review/v1`，
仍要求完整当前 package/helpers/fixtures 与根定义、16 files / 64 KiB，并且不替相邻 harness 补造评审。
recipe/native/scope 的差异由各执行 adapter 显式声明；implementation-work availability 仍独立核验。

显式 `shell/project-failure-diagnostic-validation` 使用独立 observation
`shell/go-test-json/project-failure-diagnostic-behavior`，四项 mandatory stages/hash、完整原准则、native namespace、
输入评审上界与单 operation deadline 均不变。仅在 root test/race 的完整原生 transcript 证明失败仅来自当前
exact reviewed checks、无相邻/未知/编译失败或 test skip、source 不变且原期限未到时，Shell 可追加一个
`reviewed-cwi-failure-diagnostic` 实际阶段，用既有 instrumented exact-package 执行独立诊断。
原项目失败、exit/code、每阶段原始 stdout/stderr 都完整保全；合取仍 incomplete、quality invalid、零 credit。
只有失败 package/case 与每项 assertion detail 完全复现、实际 implementation 行为观测齐全且 source 未漂移，
才能发布原 typed failure→repair candidate。诊断通过、失败集合/断言漂移、unknown、skip、输出/存储缺失、
cleanup 或超时均不能授修复归因。该诊断范围不改变其它 adapter 的失败语义，不自行授予 availability。
`validation_project_failure_diagnostic_test.go` 使用真实 Go/managed copy/raw store 覆盖精确正例、相邻失败、
skip、独立诊断漂移与旧协议；这不代替公开 fullflow、真实 provider 或 live。

显式 `shell/project-multi-failure-validation` + `validation/input-consistency` 使用独立 observation
`shell/go-test-json/project-multi-failure-behavior`，保留其它 adapter 的独立诊断范围，不发布工作权限。
owner 从当前 requirement package 的准确输入 bytes 编译本次语义来源，以
`validation/diagnostic-source-review/v1` 封存到 subject 并逐来源独立评审。完整适用 corpus 包含当前 package
全部 checks/helpers/fixtures、共享非 Go project data/docs 和根定义；其它独立 harness 的正文不累计进入本次评审。
非 test/non-harness Go 仍为 delivery；依赖未提供外部 harness/fixture 不得猜作 consistent。
审查 envelope 保持64 files/256 KiB、64 sources、64 KiB report；真实适用超界明确不可用，不裁剪。
全项目 build/test/race 对每次 CWI 验证在隔离沙箱中运行：沙箱复制、`OwnerRevisionSet` 依赖基线与结构就绪检查仅纳入非 `workorch_validation/` 工程源码、项目自有 `*_test.go` 与当前 CWI 自有包（`workorch_validation/<adapter>/<current-package>/`），排除其它 CWI 与历史孤立 `workorch_validation/` harness，避免无关 CWI 或内置更新遗留 harness 污染本轮执行与 readiness；同时 `surface.InputTargetRefs` 与写保护排斥清单仅覆盖 `workorch_validation/` 路径，项目自有 `*_test.go` 作为普通可写交付物对待。对于启用行为观察的 multi-failure Go 工程验证，当 AST 纯度检查与只读 `go list -deps -test -json` 闭包分析（同一 operation deadline，无 `replace`/`go.work`/解析错误/`os/exec`/`syscall`/`plugin`/`os.Getwd`/`runtime.Caller`/`runtime.CallersFrames`/`..`）确认当前 CWI 包及其局部传依赖（含 `testdata/` 与仅闭包内引用的 `//go:embed` 文件，不携带未被引用的工作区根目录非 `.go` 文件）构成严格 `package_closure` 时，沙箱仅复制该闭包内文件、`OwnerRevisionSet` 1:1 仅记录实际复制的文件（修改闭包外无关 Go 包或根目录文档/示例配置不再使既有 `satisfied` 失效），失败诊断的 `shellProjectDiagnosticInputCurrent` 同时核验原工程目录完整 `InputReview` 与闭包沙箱已复制文件字节哈希；且 Stage 0/1/2 在该闭包沙箱内沿用同一 deliverable selector 编译器仅编译并执行实际存在于闭包沙箱中的包；任何歧义、超界或受限操作均 fail-closed 退回完整 `full_project` 沙箱与全量项目执行。项目自有 `*_test.go` 编译/测试失败按普通交付缺陷经 `ReopenImplementationWork` 直接修复，不再通过 `InputRevision` 解锁。
省略当前subject已有正文仅避免重复，不能省略必要依赖。缺失/漂移拒绝；保存超界以 `SourceInputFailure`
明确记录，feedback保持incomplete及原FAIL，不授盲修权限；原64KiB完整feedback边界继续生效。
允许普通附加 native Test 和同包 helper method；Go 原生 Test 名称发现与独立诊断 inventory 使用同一规则，method 和 Testhelper 不冒充 native Test。
附加 native Test 必须完整独立评审，并参加全项目合取；失败仍阻止通过，不能替代 required checks。
preparation/supplement 使用实际选中协议的容量和期限说明：multi-failure 为 64 files/256 KiB、64 sources/64 KiB report，
单个 operation 的准备、全部执行阶段与 cleanup 共用本次封存的 deadline（显式声明范围 1000–600000ms，默认不变），不能重置期限、减样本或跳过原准则。
普通 mutation 排除全部 `workorch_validation/` namespace（项目自有 `*_test.go` 保留为普通可写交付物）；来源评审不开放输入维护授权。

Shell 通过同一固定阶段与 native-selector compiler 发布 `InputReview.ExecutionPlan`（同时将 `ExecutionEnvironment` 附带至 `RuntimeValidationSurface` 供准备期从首次生成输入即生效），绑定每阶段的身份、命令、参数、插桩（包含全局注入的 `gowork_off`、`trimpath`，Stage 1/2 的 `exclude_validation_harness`，Stage 2/3 的 `race`，及 Stage 3 对应的 `coverage_behavior`/`process_behavior`/`native_source_channel`）、required checks 和原总期限；并通过只读主机文件探测（零子进程）发布 10 项闭合枚举 `ExecutionEnvironment`（新增 `WorkspaceMutation=read_only_ephemeral_copy`，连同 `ProcessPrivilege`、`WorkspaceIsolation`、`UnprivilegedUserNamespace`、`NetworkScope`、`VCSMetadata=excluded`、`NestedCommandScope=deliverable_scope_excluding_validation_harness`、`BehaviorCoverageObservation`、`ProcessEnvironment=sanitized_allowlist_ephemeral_home`、`ExternalExecutionScope=local_workspace_only`，反映 Shell 白名单环境变量、临时隔离 `HOME`/`TMPDIR`/`XDG_CACHE_HOME`、只读临时副本沙箱与仅限本地工作区执行边界），仅实际准备时加入私有 scratch 路径。格式静态检查应使用只读 `gofmt -l` 列出未格式化交付文件路径（避免修改副本的 `go fmt`/`gofmt -w`，并禁止将多文件全量 `gofmt -d` diff 或无界命令输出塞入单条原生断言，单条上限 `16 KiB`、聚合上限 `128 KiB`）。Stage 1/2（`project-test`、`project-race`，`Scope=root-module:deliverables`）仅执行交付包验证并排除 `workorch_validation/`，当工作区尚无交付 `*_test.go` 时 `RequireTests=false` 允许 `Tests == 0 && PassedTests == 0` 继续进入 Stage 3（存在空交付 `*_test.go` 或 `t.Skip` 仍直接拒绝）；Stage 3（`reviewed-cwi-behavior` / `reviewed-cwi-execution`）默认对当前 CWI harness 加 `-race` 与 `-covermode=atomic` 单次执行，若 AST 确定性判定当前包采样亚秒级耗时分布（同时存在 `"time"` 导入、`[]time.Duration`、`time.Since`/`.Sub` 与 `Millisecond`/`Microsecond`/`Nanosecond` 单位），则保持 Stage 2 `project-race` 不变并将 Stage 3 切为无 `-race` 的 `-covermode=count` 执行（同步如实反映于 `ExecutionPlan`）。同时通过仅接受 `application/workorchd` 与 `kernel/orchestrator` 的只读 topic `/shell/validation/query-execution-environment`（`TopicQueryValidationExecutionEnvironment`）向创作期暴露环境与 adapter 边界事实；该计划进入 subject hash 和 C3 精确投影，供独立评审与后续 `InputRevision` 判断嵌套 suite 与环境约束是否满足原义务（不要求宿主受限的隔离原语、未放行宿主环境变量、未提供外部凭据或远程系统执行）；它不是已执行证据或耗时保证。

受控验证均以 `GOFLAGS=-trimpath`、`GOWORK=off` 在测试包目录（cwd）下运行；`workorch_validation/` 下输入须通过 `os.Getwd()` 向上定位 `go.mod`，构建与临时产物须写进 `t.TempDir()`（禁止向隔离工作区写入构建产物以免 `source drift`）。仅当前 CWI 隔离包下 `workorch_validation/` 文件参与 `OwnerInputRevision` 结构维护（若直接调用 `runtime.Caller` 或 `runtime.CallersFrames` 返回 `native_check_trimpath_caller_path`，或调用 `os.Executable` 返回 `native_check_unmanaged_self_execution`），不误伤项目自有可写交付 `*_test.go`；其它 CWI 或孤立 `workorch_validation/` harness 保持隔离。

原生测试需要独立子执行时，当前生成与完整来源评审统一声明 owner source channel 方法。
普通进程内测试与通过 `exec.Command` 启动交付命令/二进制且自行捕获输出的检查均不需要
`WORKORCH_NATIVE_SOURCE_RUNNER`；仅当需要重入并隔离顶层 `func Test*(t *testing.T)` 到子测试进程时使用。
同包 helper 在顶层 `Test*` 内（严禁在 `t.Run(...)` 子测试内调用或传入含 `/` 的名称）判断
`WORKORCH_NATIVE_SOURCE_CHILD == t.Name()` 时执行完整原断言；否则以 `t.Parallel()`
及继承环境的 `exec.Command(WORKORCH_NATIVE_SOURCE_RUNNER, t.Name()).Run()` 请求执行，并将非零状态报告给
`testing.T`。不得回放子测试 stdout/stderr。直接 `os.Executable`（含导入别名）在结构观察中返回
`native_check_unmanaged_self_execution`，在 `t.Run` 子测试内或跨文件辅助函数中调用
`WORKORCH_NATIVE_SOURCE_RUNNER` / `WORKORCH_NATIVE_SOURCE_CHILD`（或传入含 `/` 的子测试名）返回
`native_check_native_channel_subtest_invalid`，两者均沿既有精确受保护输入维护取得新输入与独立评审，不由开发代理改写 live 输入。
原 in-process 方法仍可使用；multi-failure 的所有 JSON 测试阶段声明并准备来源通道，允许邻接既有测试使用；其它 adapter 仍按其封存方法准备。通道存在本身不证明任意来源实际执行。

通道属于原 managed session 内部，不新增 dispatch、执行权限或 Runtime authority。
Shell 在原 operation deadline 内编译固定最小 client；每 stage 使用随机独立 Linux abstract Unix socket。
client 仅可提交 native 名，不能提交 binary、package、argv、环境、正文或结果。Shell 通过 SO_PEERCRED、
实际父进程及其编译身份，要求父测试 binary 由该 stage 的 go-test 进程直接启动；匹配封存 source/native/package
及准确输入 package cwd 后，由 Shell 执行该实际 binary 的 exact native selector。记录 binary SHA256、
实际 argv、时间、exit、终止及 cleanup；打开实际父 executable inode 并通过继承描述符执行同一文件，
不因路径被替换或删除而重开另一个 binary。替换父进程、递归、越 scope 和重复来源明确拒绝。
这不是任意子进程拦截器，也不是 OS sandbox；不能按嵌套 RUN 字符串恢复旧混合输出来源。

子执行 stdout/stderr 在共享父流之前分开保全，再对已采集 stdout 作确定性 test2json 投影，不重执行业务。
使用普通 verbose 模式以保持 stderr 独立；禁止使用会合并 stderr 的 test2json command 模式或 test.v=test2json。
普通验证、单源/多源独立诊断与断言提取消费同一个 acquisition 事实；父子 outcome 冲突、foreign case、
未结束、skip、原文缺失或超容量均不授完整来源或 repair。覆盖率沿原 owner 目录收集，不能借其他 source 的行为归属。
全部 child 共用原期限和单流16MiB/执行64MiB预算，取消时终止 process group、完整 join 后再发布。

`RuntimeValidationExecutionStage.NativeExecutions` 只携带 owner 事实及受限原文引用；`NativeSourceFailure`
精确保留拒绝，不等于原失败未知。Stage 3（`reviewed-cwi-behavior` / `reviewed-cwi-execution`）若同时发生
测试已知失败（`KnownFailure`）与确定性受保护输入契约违约（受保护输入内的通道身份/范围/重复/目录/可归因不完整、
写只读工作区或 `t.Skip`），仍保留真实已知失败、`ExitCode`、原始流与 `CheckFailures`，并将 `ValidationFailureDiagnostic`
标为 `validation_contract_violation`（`RecommendedEvidenceTargetType=validation_input`）走 `FailureInputReview`；
父进程替换、peer 异常、可执行文件校验失败或原始输出截断/超容量等安全与宿主边界严格维持 fail-closed。
子原文按原 stage 加 `/native/<sourceRef>` 进入同一 raw store/query 边界，
沿原 receipt hash、executionKey/fence、Workspace/Run 和 bytes/SHA256 读取；保存失败撤销归因资格，已保存历史仍可读取。
`toolchain/golang/validation_native_channel_test.go` 覆盖三个实际并行子进程、相同正文、分块 stderr、乱序、单源复现、替换父进程、
重复/伪造来源、容量、取消及 Workspace 隔离；组合 owner 主线覆盖输入维护、不同失败、fresh all-of、assessment 和三 ACK。
这些本地机制回归不证明线上项目已收敛，原判据、期限和全部验收责任不变。

root test/race 完整失败后，只有全部 failed package/case 能唯一匹配封存来源、没有 skip/build/unknown/source drift，
才可在原单 operation deadline 内并行重跑至多五个 top-level native 来源（总 stage 仍不超过八项）。每源独立的完整有界 workspace 副本、HOME/TMP/cache 环境、
coverage file 和 child-process instrumentation，精确保留 race 模式，不能借另一失败源的 aggregate coverage 归属。
owner 新生成的计数使用 atomic 模式，允许原输入中继承 instrumentation 的真实嵌套 `go test -race`；不能因 owner
注入 count 模式使原工程命令失败。完整 count/atomic owner profiles 都按原 exact manifest scope、正计数、非
test/harness 和原容量门禁读取；set/未知格式、缺失/截断仍拒绝，旧 count 原事实不改写。
各子执行共享原 context/deadline 与单执行 64MiB 原文总预算；有界 goroutine 全部 join、进程排空及副本 cleanup 后才发布。按封存 source catalog 顺序汇总，不以完成顺序选择结论。
原失败阶段保全完整 `FailedSourceRefs`；独立副本必须实际完成全部原失败 case/subcase，但可得到 PASS 或不同失败。
`DiagnosticReproduction` 如实记录 `exact_failure`、`changed_assertions` 或 `not_reproduced`，不覆盖原 FAIL。
每源仍须实际触达有限 scope 内非 test/non-harness 实现；完整原失败 source union 必须与独立归属 union 一致，
coverage 只给行为候选范围，不证明根因或授予写权限。source/输出/cleanup/deadline/storage 任一不完整均不发布修复诊断。
阶段保全 `DiagnosticSourceRef`、exact `DiagnosticOriginStageID`、唯一副本 `DiagnosticIsolationRef` 与
独立 `BehaviorTargetRefs`、实际 argv、原 raw identity/store refs；普通 receipt/hash/reload/duplicate 链仍绑定完整正文。
若实际归属后原文发布失败，已发生的逐源行为、全部原输出 bytes/hash 身份、已保存流和明确 omission 原因仍保全为
rejected history；不抹除历史，也不发布 structured repair。`TestProjectDiagnosticPublicationFailureKeepsActualSourceHistory`
使用真实 runner/raw store 的发布失败与取消边界核验完整原文及零授权；不是公开 fullflow 或 live。
原工程失败与全部测试不改写，四阶段 conjunction 仍 incomplete、quality invalid、零 CWI credit。
project-test、project-race 及最后 exact behavior 阶段的真实测试失败共用这一个完整逐源入口；最后阶段的
coverage 不得跳过 failed-source union 或直接成为修复权限。

原生失败观察在 Shell 内唯一编译：只对 exact sealed input/hash 中静态确认的直接 `*testing.T.Log/Logf` 及闭合参数表达式，
排除普通观察 frame（含归属其缩进的嵌套 stdout）；完整原 bytes 仍保全。静态类型不完整、helper 调用、用户 Stringer/Formatter、
shadowed/mixed call site 均保留为潜在断言。支持参数限已解析 builtin primitive/byte-rune slices、标准 time 值和闭合的
builtin len/cap/conversion、time/runtime/strings 值操作；不执行输入、不猜用户函数纯度，也不按消息词汇分类。
`go/types` 使用本机 Go toolchain 的导入类型信息；无法解析时只减少排除，不产生观察推断。

复现使用唯一 `shellSameFailureAssertions` 比较 check/case/package/target、body ComparisonHash 和 reported shape 的完整集合；
ComparisonHash 只沿用 owner 已声明的 scratch noise 规则，不清洗耗时/值。helper 装饰行号和同一断言的重复次数不是额外失败身份，
各自原文/位置/hash 仍留在原 receipt。单源与多源诊断共用该比较；多源诊断将完整新 body/value/case 变化记录为
`changed_assertions`，新执行 PASS 记录为 `not_reproduced`；任一原 case 未执行、source 漂移、缺原文或缺行为仍拒绝修复授权。
断言 count 上限为64，单条16KiB、总正文128KiB不变；count/body/aggregate/frame分别报 exact ownerCode。
这不意味着64条任意大小都能发送：含旧正式报告及全部metadata的整个 execution feedback JSON 仍受64KiB限制，
共同 typed compiler 显式测量并报告 actual/limit，不截断、不重试、不扩预算。

生成与 source review 共用 proof topology 声明，沿已有 typed check/source/consumer binding：每个当前 native check 保留全部适用义务，
除原义务明确需要，不在每个检查重复根项目 suite 或完整历史证明图；独立 root all-of、当前行为、assessment 与末端 receipt 继续分别履责。
隔离并行仅解决诊断串行成本，不能证明任何具体项目在原300秒内可行，也不授 credit。
`TestNativeObservationsUseExactSourceNotMessageVocabulary`、`TestNativeFailureCapacityPreserves39AndRejectsRealOverflow`、`TestNativeSourceChannelConcurrentProcesses`、`TestInapplicableLargeObservationIsExcludedBeforeAssertionCapacity` 覆盖原生观察/真失败、动态值、用户格式化、
31/32/33/39/64/65条及单条/总量边界；`TestProjectMultiFailureDiagnosticActualSourcesAndBehavior` 覆盖动态日志、互斥文件/并行屏障、
运行中取消、partial/unobserved/changed-assertion/source drift。取消后原文未发布时按已有边界撤销诊断，保留真实阶段及 omission。

`TestProjectMultiFailureDiagnosticActualSourcesAndBehavior/disjoint` 用两个实际失败来源分别触达不同实现文件，
固定每源独立的精确行为 target 及最终完整 union；不得借另一来源的 coverage 为本来源归属。
只有完整来源归属后才沿既有 typed diagnostic→resource-owner confirmation→exact repair→fresh all-of 路线；
SM-2/3/4 没有新 transition、counter 或预算，SM-1 不变。真实 owner producer 回归不代表 live 或公开默认准入。

针对 `shell/project-multi-failure-artifact-validation`（`shell/go-test-json/project-multi-failure-artifact`，`RequireBehavior = false`）：
项目 build/test/race 失败完成受控多源孤立诊断与完整原文保全后（跳过 coverage/process 行为插桩，保留 unchanged-source 与完整断言检查），若失败为 `validation_test_failed`，Shell 仅过滤 `workorch_validation/`（保留 deliverable `*_test.go` 为可写交付物）后发布 `artifact_validation_failed`：命中 1..16 个 manifest-scoped deliverable 目标时发布 `failure_surface` 候选并生成 `ValidationFailureObservation`（经 File 确认后进入现有精确编辑）；命中 0 个或超过 16 个 deliverable 目标时不伪造 `TargetRefs` 或 `ValidationFailureObservation`，发布 `validation_output` 供 declared convergence 判定是否重开 `ImplementationWork`；`RequireBehavior = true` 的行为协议仍严格要求完整行为归因，未观测继续 fail-closed 为 `validation_failure_behavior_unobserved`。

对于 `validation_build_failed`（含 `go vet`/编译阶段及 Stage 3 孤立包编译失败）：Shell 在当前 CWI 范围内区分交付代码（含 deliverable `*_test.go`）、当前 CWI 受保护 `workorch_validation/` 输入（`isolatedPkg/...`）及越界溢出：命中 1..16 个 manifest-scoped deliverable 目标时保留 `failure_surface` + `TargetRefs`；超过 16 个 deliverable 目标时降级为 `validation_output` + 有界 `FailureLocations`（不截断式伪造 `TargetRefs`）；当 `0 implementationRefs` 且存在非空、未截断的当前 CWI 受保护输入编译失败时，发布 `TargetRefs = nil`、`TargetType = validation_input`、`OwnerDiagnosticCode = validation_input_compile_failed` 及有界 `FailureLocations` 交由 SM-2 `FailureInputReview` 判定触发 `InputRevision` 还是 `ReopenImplementationWork`；`RequireBehavior = true` 的多源行为协议（`shell/go-test-json/project-multi-failure`）在 `workspaceBehavior > 16` 溢出时同样保留 `validation_test_failure_unattributed` / `validation_output` 供 declared reopen 路由收口，并在多源拒绝与编译失败时回填有界 `FailureLocations`（`validation_build_input_convergence_test.go`）。

公开 Shell owner 在原 seal、scope、receipt miss、生命周期票与 catalog revision 核验之后选择该私有 runner；
runner 的成功观察保持未分类；只有 owner completion 确认完整四阶段、准确 native checks、
真实行为、原输出持久引用、清理及原 deadline 全部成立后，才署名 `behavioral` 模态。
失败历史保留空模态；模态是 capability fact，不裁决 CWI credit。
无原 execution 的 direct adapter 调用拒绝降级执行。reconciliation Query 没有执行入口；需要新验证时，
必须沿普通封存 dispatch、唯一 executionKey/fence、effect 和 receipt 产生新结果。历史 reconciliation 原始记录
及 raw 引用继续保全、可离线审计，不作为当前查询执行或新验收来源。

`shellProjectConjunctionObservation` 将实际阶段事实 detached 映射为中立
`RuntimeValidationExecutionConjunction`，核对原四阶段身份、准确 argv 和 owner raw bytes/hash；
缺阶段的已知失败只保全为 incomplete，不能变成完整合取。最终事实随实际 observation/receipt 保全；
前三阶段的 PASS 不投影为当前 CWI 的 exact native proof。
`validation_project_conjunction_observation_test.go` 验证完整映射、身份／原 bytes 篡改拒绝和副本隔离。
中立接收合同要求 native PASS 与完整 all-of 同时成立；事实本身仍不授予 CWI credit。

`validation_project_raw_store.go` 提供 owner-private 的受限原文存储／读取边界，由执行封套与受限 read topic 使用。
它只接受现有绝对 Workspace internal directory，并用 `os.Root` 固定目录句柄；owner 子目录拒绝 symlink 和宽权限，
逐次复核实际打开 inode，文件仅以 0600 保存。每条原文以 Workspace／Run／原 ExecutionKey／stage／stdout 或 stderr
完整 scope 隔离，独立校验全部接收 bytes 的 SHA256 与实际已保存 bytes 的 SHA256。
原文存储与单次读取容量分离：每流最多 16MiB，同一执行（含普通阶段及诊断阶段）合计最多 64MiB；
64KiB 以内使用可逆 base64 JSON，较大流使用绑定完整 saved-stream hash 和有序 chunk hash 的小型 metadata，
原 bytes 以不可变 64KiB chunk 文件保存。读取指定 offset 时只加载相关 chunk，不重复展开整流。
任一容量超界仍 hash/count 全部接收 bytes，明确保留 incomplete／omitted reason，不能变成 PASS 或完整诊断。
发布使用已 fsync 的临时文件和不可覆盖的 hard-link，再删除临时别名及同步目录；任何失败不返回持久成功 ref，
重试核对原 canonical bytes 后才确认，异常已存在文件不覆盖。它不是第二 operation journal，也不提供执行恢复权威。
`validation_project_raw_store_test.go` 覆盖原 bytes（中文／CRLF／NUL／非法 UTF-8）、空输出、并发 duplicate、scope 漂移、
容量、symlink／权限／篡改拒绝、发布前／后故障重载，以及首次／duplicate 同步期间取消不返回成功引用；
真实四阶段 runner 测试同时保存并 fresh-store 读回全部实际输出。
受限存储只保全诊断，不替代原 receipt/aggregate 恢复权威；fresh-process 恢复另行验收。
本节不表示公开 authoring/activation/fullflow、fresh-process 或 live 已验收。

`validation_project_execution.go` 将准备、四阶段、行为转换、原文发布、句柄关闭和实际 scratch cleanup
纳入从私有封套入口开始的同一最早 deadline。只接受原 execution scope 的 ephemeral managed validation，
不接受 caller scratch、超过本次声明或超过 owner 最大 600000ms 的期限；阶段规格从执行前的 owner 编译产物取得，不从结果反推。
首次执行事实与 raw refs 绑定同一 Workspace／Run／原 ExecutionKey；未保存的流显式保留 omission 原因。
cleanup、原文发布或总期限失败使合取 incomplete／quality invalid，已知阶段失败的原 exit/code 不因此改成未决。
启动前失败保留实际空 stdout/stderr 的 bytes/hash，不补造 Started。该封套不提供 replay/读取准入；
公开 execute 仍复用原 receipt query/commit，reconciliation 只返回当前事实，不创建第二 journal。
SM-3 仍独占 sealed dispatch/receipt，SM-2 仍裁决 proof/current reconciliation，SM-4 仍从原 aggregate 恢复；
SM-1、既有转换和预算不变。
`validation_project_execution_test.go` 覆盖真实四阶段／旧工程失败、原 execution scope 重载、实际 scratch 消失、
前置 scope/budget 拒绝和 cleanup/deadline/raw gap 反例；这些私有测试仍不代替原 seal/receipt 的公开恢复验收。
封套将每流的已发布原 ref 或明确 omission 投影到中立输出身份的 `Storage`，使其能够随原 receipt/fact
保全和绑定 hash；stderr 发布失败不丢弃已发布 stdout。原接收 bytes/hash/容量事实不因持久失败改写，
未保存引用不标为完整合取。`Storage` 只提供数据身份，不允许 caller 指定目录读取。
`QueryRuntimeValidationRawOutput` 是仅接受 exact Orchestrator strong-call 的受限 owner read topic：caller 只提供
Workspace／Run／Dispatch／Operation／原 ExecutionKey／Fence、原 receipt hash 和 stage/stream selector，不能传目录或 ref。
Shell 经原 receipt-owner query 反查同 owner 的 persisted receipt，从原合取事实取得 ref，再从 Workspace typed query
取得当前 internal directory；原 scope、引用正文、bytes、全输出 SHA256 与已保存 bytes SHA256 均须匹配。
receipt miss、未保存流、错 hash/scope/类型、异常文件均返回明确错误，不授 execute、credit 或恢复权限。
rejected managed validation 原 receipt 的 effect 可以仍为 unknown；原诊断读取不清除 unknown、不改预算，
也不把已知阶段失败改成结果未决。accepted unknown 与 workspace-durable 等其他 scope 仍拒绝。
新 project observation 的通用 Runtime summary 只含 owner code/stage/exit 事实，不拷贝或生成原 stdout/stderr 摘要；
原 bytes 独立保全在受限 store。
每次按 offset 最多返回该原流的 64KiB 已保存 bytes，携带准确 offset、chunk SHA256 与完整 saved-stream SHA256；
应用沿同一 receipt/fence/identity 分块读取，逐块核验并在完整拼接后复核 saved-stream hash，任一漂移不返回部分成功。
不完整前缀保持原 incomplete/omission，不改写或摘要原文，也不从保留前缀推断总测试数或缺失失败。
查询沿原 context/lane 进行，BeginShutdown 后拒绝新读取，已接纳的 nested receipt/Workspace/read 等真实结束后才释放依赖。
`validation_raw_output_query_test.go` 配对实际私有 producer/raw store 与 typed receipt/Workspace fixture，
`pkg/events/validation_raw_output_test.go` 固定原 bytes、bounds 与 detached result。
Orchestrator 的 `runtime_shell_raw_output_receipt_integration_test.go` 配对实际 Shell read、receipt handler/controller
和文件型 Run owner，沿完整 semantic/candidate/claim/receipt 准入验证原持久来源、零变更读取、异引用冲突、句柄重建及退休拒绝；
原文 wire 和 Workspace 为显式 fixture，不代表公开 project producer、fresh-process 恢复或 live 验收。
该 read topic 不产生新的 SM-1～SM-4 transition、预算或 availability。
`validation_project_adapter_test.go` 覆盖显式 v6 映射、完整 preparation/review 容量、公开 Shell 四阶段与旧工程失败、
原 receipt duplicate、方法准入和诊断域隔离；reconciliation 无正式结果时重复查询不执行进程。
Orchestrator 的 `runtime_project_conjunction_owner_mainline_test.go` 使用真实准备、File/Shell、文件型 Run CAS 和
Result→Workspace→Run；实际 producer 的合取/raw identity 必须与 persisted receipt、EvidenceFact 和 exact stage mapping
相等。重建 Shell owner、重新打开 Run repository 后，duplicate 仍返回原 receipt，全部实际 stage/stream 经原 receipt
与真实 Workspace owner 读取，错误 fence 拒绝且 aggregate/预算零变化；旧工程失败保留 rejected/unknown receipt 和
未完成合取，不授当前 native proof。测试还在真实 validation sealed dispatch 上执行原 Shell operation，
于 SM-3 owner receipt/消费 CAS 已保存、SM-2 evidence/CWI credit 尚未产生时丢失响应；成功四阶段与原工程
known failure 都重建 Shell/驱动对象并独立重读 Run 前像，再沿原 receipt 续驱。实际原工程测试写出外部计数，
成功的 ordinary/race 恰各一次、ordinary 失败恰一次；恢复和 duplicate 不增加计数、receipt、原 execution 分配/
消费或 recovery authorization。既有消费事实、原 rejected/unknown effect 与全部 raw 引用保持不变。
provider 为脚本替身且使用同一 Hub；这不是公开 authoring、fresh-process 或 live 验收。

#### Executable input-maintenance contracts

Shell reports observed validation inputs through each surface's typed
`InputTargetOwnerModuleID + InputTargetRefs`: existing files in its private
`workorch_validation/` namespace, plus native entry files identified by the current
requirement inspection. Namespace inputs remain listed before their proof batch;
ambiguous or non-ready inputs do not become ordinary implementation targets.
Collection is bounded, read-only and part of the catalog identity. It neither
authorizes an edit nor manages File/Runtime state. Orchestrator compiles these facts
into sealed mutation exclusions; File consumes the generic target contract without
recognizing the namespace. `toolchain/golang/validation_input_protection_test.go` verifies these
facts separately from readiness and checks that repeated queries preserve bytes.

| Input change | Required proof | Current authority boundary |
| --- | --- | --- |
| Conjunctive addition | Exact original check mapping, fresh supplemental identity, declared content contract and resource-owner feasibility | Original and supplemental checks remain mandatory; creation grants no validation credit |
| Criterion-preserving symbol repair | Owner-observed compiler location, bounded exact symbol delta and matching before/after hashes | Only the attested input delta is writable; original and supplemental checks remain mandatory |
| Different validation implementation or observation path | LLM consistency review against the original criteria, bound to exact input content, followed by owner execution facts | Entrypoint and package adapters supply mandatory review subjects; only Orchestrator can seal a consistent report after the independent request, with no waiver or review credit |

The last row cannot borrow either of the first two authorizations. In particular,
an unattributed test failure does not establish an input defect, and a compatible
check name does not establish that its assertions represent the original criteria.
Existing governance approval alone supplies neither fact. The consistency judgment
belongs to a bounded LLM review, not to Shell's syntax or execution observer. A
consistent review is not an execution pass; a conflicting review cannot be
overridden by approval. An inconclusive completed review requires a clarification
ticket via Orchestrator and the Decision owner. Shell neither creates that ticket
nor advances review/binding state. Ticket information is re-reviewed through the
same semantic transaction, not consumed by Shell as permission or acceptance.
`biz/validation_input_review_test.go` covers bounded exact source and freshness;
the Orchestrator mainline tests exercise real owner execution and ticket recovery.

### Validation failure attribution

A behavior-protocol test failure retains its original test-failure class, exit code
and check failures. Only complete, bounded observations of workspace implementation
execution can propose implementation repair targets. With no such observations, or
truncated output, Shell publishes `validation_test_failure_unattributed` with
`validation_output` and no targets, input addition or input repair authorization.
This means attribution is unavailable, not that the deliverable or its tests are
known to be defective. Ordinary `test_failed` implementation repair must not match
this fact. Environment, dependency, build and input-compile diagnostics retain their
existing precedence; legacy protocols retain their original interpretation.

The complete diagnostic/marker union and its typed observation share the existing
16-target bound with the File confirmation consumer. An overflow is never clipped
or reduced to the parser subset. `ValidationFailureDiagnostic.TargetRejection`
retains the closed rejection code, candidate count at the rejecting boundary and
shared limit; it does not claim the size of a later unconstructed union. The original
failure class, exit code, source conjunction and raw bytes remain factual. Invalid
markers and out-of-scope candidates also reject the whole transaction. A rejection
cannot coexist with partial targets or a repair observation and grants no credit.

Shell does not choose a successor, repair route or terminal state. The existing
Orchestrator SM-2 private receipt event resolves the exact sealed profile route;
SM-3 dispatch and SM-4 delivery/recovery remain unchanged. Result and projections
consume the judged result without reinterpreting this owner diagnostic.

## 能力验收

### Native check readiness and behavior observation

新 Start/Restart 可显式选择 `shell/entrypoint-validation`，其 Go binding 固定使用
`shell/go-test-json/entrypoint-behavior`。该 adapter 同时观测 in-process 测试与本次 Go 构建的子进程；Resume/recovery 仍使用原封存执行输入。

`shell/go-test-input/conjunctive-entrypoint-test` 允许 exact 补充文件中的同包具名 helper、type、const、无调用/闭包
初始化的 var，仍拒绝 init、TestMain、method、额外 Test 定义与不可达的 testing.T 断言。此单检查协议的限制不套用于合取/project package。旧输入只被重新检查，不被改写；
原检查和补充检查仍是 all-of。结构无效或语义证据不足不授权改写判据，也不自动扩大 File repair surface。

新增输入内容合同可以声明可选失败报告语法：实际 testing.T 断言失败时，在独立一行输出
`WORKORCH_ASSERTION_V1 code=shape_mismatch expected=object observed=array`。必须精确四个有序 token；封闭 code/shape 配对
由 shared typed DTO 校验，不接受额外正文、实际值或秘密。缺失/无效报告保留位置与 digest，并由 LLM 标记诊断不完整；
不为补诊断改写已有测试，也不把报告语法纳入 native pass/fail 判据。single-test 和 entrypoint 使用各自唯一当前内容合同；
owner catalog 身份绑定真实能力声明，不维护旧格式选择或从新配置重建已封存 authority。
`TestStdioEnvelopeReferenceGraderCalibration` 校准固定真实进程的正例、错误 result/framing/id、缺失工具、marker-only 和
comment-only 反例；`TestShellAssertionComparisonUsesRealManagedTemporaryPaths` 校准真实两次执行的精确 digest 不同而比较
身份相同。它们不是完整 MCP 或五语言验收器，也不提供 release DCE 证据。

隔离包 adapter 对 exact bound supplement 的编译失败另发布最多 8 项 `InputLocations`（相对路径、行、列、封闭 code/symbol），
它们是诊断而非 writable target。仅当实际 compiler 的全部相关错误均为同一文件中的 undefined ASCII identifier，且
唯一同文件 package const/var 声明只差大小写、无局部 shadow、位置命中 unresolved AST identifier、执行副本源码未变且
输出未截断时，Shell 才发布 `InputRepair`：原 required/protocol/native/supplement identity、exact target、
before/after SHA-256 和有限 corrections。只读解析上限 256 KiB；函数/类型、歧义、断言失败或其它编译错误均不生成修复。
该 postimage 只替换指定 identifier，所有其它字节（包括断言与 expected value）不变。事实须在清理执行副本前产生；Shell
不得修改 workspace。Profile 独立授权、File 确认/预览和 SM-3 seal 之后才可能产生 durable repair，随后仍须 fresh all-of。
`biz/validation_input_repair_test.go` 校准真实三处大小写编译错误、诊断完整反馈，以及歧义/shadow/旧协议/截断/源码变化负例。

Shell 在同一个 managed scratch/session 内生成固定 test-exec wrapper，恢复被 go test 覆盖的 owner GOCOVERDIR；
GOFLAGS（含 `-trimpath`）为 Go-built 子进程启用覆盖插桩，真实执行数据由 Go covdata 转换，不从 stdout 自报或 caller 路径导入。owner `GOCOVERDIR` 仅观测同进程生产包调用与实际运行的新 `go build` 交付二进制；纯 `go build` 或嵌套 `go test` 子进程均不会写入 `WORKORCH_PROCESS_COVERDIR`。转换共用
operation deadline，并额外限时 10 秒；最多 128 个 artifact、8 MiB 输入以及既有 coverage record 上界，非 regular-file、
不完整/未知数据、converter warning/truncation 均 fail closed。只构建未运行不产生证明，Go delivery 外的依赖、非 Go 后端、
测试/harness 文件和零执行记录不计入实现执行。观测路径归一去重，防止多个 coverage block 放大 File repair scope。
执行前后核对隔离副本中的 Go 源码、模块与验证输入；发生改变则证据不可验证。测试临时项目/数据应使用 `t.TempDir()` 等独立临时目录。
这不是防恶意代码的 OS sandbox，也不是语义 grader；具体协议响应、各语言后端与性能验收仍需独立对应的原始断言。

这些变化只发生在能力 owner 的事实生产中：SM-1 不变，SM-2/3/4 沿用原有 private-event、sealed dispatch、receipt 和
recovery/delivery 合同。`TestEntrypointBehaviorObservesBuiltGoProcessWithoutRewritingInputs` 与 Orchestrator 的
`TestDriveRuntimeEntrypointValidationUsesSameOwnerTransactionsAcrossRestart` 覆盖校准、旧协议隔离及四机联合回归。

当前 `shell/project-native-validation` adapter 的 Go-native binding 使用 `shell/go-test-json/workspace-behavior`；
包含 exact CWI 补充输入时使用 `shell/go-test-json/supplemented-behavior`。显式固定 command 的 recipe 仅证明其直接执行结果，
不具有交付实现 grounding；需要 grounding 的 Profile 应声明 project-native adapter。两者是独立能力，不是历史格式兼容。
既有 receipt、binding 或归档不被当前目录改写。

- 结构就绪通过真实 `testing` import、`*testing.T` 对象身份和同包具名 helper / `t.Run` 子测试解析断言。
  未调用闭包、未引用 helper、遮蔽的同名变量、跨包 helper 与歧义入口不能代替断言；不支持的结构明确报告未解析。
  检查有 256 源文件、8 MiB、32768 AST 节点、64 层 helper 调用的上界，且读取限制在 workspace root。
- preparation 的可选 `OriginalDiagnostic` 保留 exact requirement/CWI/check、manifest revision、catalog revision 与
  缺失输入原因；不能通过新建输入补齐的结构无效、未解析、歧义、读取失败或资源上界，改由独立的
  `ProofRequirementUnavailability` 保留 exact requirement 与原始原因，不发布另一条 create 路径或 prospective constraint。
  同一 requirement 不能同时为 ready、preparable 与 unavailable；其它 CWI 的合法 binding 不受影响。以上均不是
  target、repair、retry 或 terminal authority。
- 对已有验证包的可处理语法/断言结构缺陷，unavailability 可附 typed `RuntimeValidationInputMaintenance`：原 requirement/binding、
  完整原始 bounded files 与当前同包输入目标。读取复用独立 review 的同一 source/bytes reader，但不生成 review subject/hash、
  一致性结论或 readiness。范围、读取、容量与不支持协议等不可用原因不取得维护许可；Shell 不选择后继、不修改业务。
  SM-2 只有在原 Profile 已授权 input revision 且 exact 当前 CWI/owner/source 均匹配时才可使用现有维护事务；否则保留原不可用原因。
- v2 每次执行绑定同一 proof 的完整 native-check 集合（最多 32 项），强制 fresh JSON test observation，并在 managed
  scratch 内生成 owner-controlled workspace coverage。外部模块、测试源、`workorch_validation` harness 与零执行记录
  不提供实现执行证据；无可核对的 workspace 实现执行或输出不完整时，返回
  `validation_workspace_behavior_unobserved | validation_workspace_behavior_unverifiable` 与 `IncompleteChecks`，不授予 proof。
  caller 不能覆盖 coverage/runner/overlay 参数；环境中的 `GOFLAGS` 和外部 `GOWORK` 不得替换该观测合同。
- v2 test failure 的 assertion location 仍完整作为 check diagnostic 保留，但只把 coverage 观测到的实现文件作为
  File confirmation 的候选；不把断言文件自动路由成实现修复。File 确认和 SM-2 seal 仍不可省略。
- 执行覆盖是必要的行为 grounding，不是逐 Goal/DoD 的充分语义证明、独立可信 grader 或对抗性 OS sandbox。
  子进程/其它语言的交付入口若不被该 adapter 观测，必须提供对应的 typed owner proof adapter；不能用同名测试、
  source-text、dependency-only success 或模型声明补齐。验证输入/验收判据修订需要独立合同，默认实现修复不授予该权限。

v2/project 对缺失实现执行事实（`validation_workspace_behavior_unobserved`）且所有 attestation 尚无补充输入时返回有界 `InputAddition`：对单 attestation 直接选择该检查，对多 attestation 按确定性主检查顺序（优先 `workorch-cwi-check-*`，否则规范化首项）选择一个主检查生成单一 `InputAddition`，与 `EvidenceReason` 保持一致；保留全部原检查与不可变 Definition 为 all-of。该事实不授权写文件，必须匹配 Profile 的独立 create-only route，并经 File feasibility 和 SM-2 seal。
catalog 将全部原检查与该补充检查绑定为 all-of，并沿用最多 32 个 native input 的执行/观测上界。补充文件只允许 imports、无 receiver 同包 helper、type、const、纯数据 var 与该 exact test function（`shellEntrypointSupplementDeclarations`）；禁止 receiver 方法、额外 `Test*` 函数、`init`、`TestMain`、全局初始化调用/闭包或重定义原检查，`InputAddition.contentContractRef + contentRequirements`（project 协议使用 `shell/go-test-input/project-supplement/v1`）与 AST 校验保持唯一当前口径一致。多 attestation 下的补充输入若出现可确定符号大小写编译错误，`shellValidationInputCompileFact` 同样定位唯一含 `SupplementalNativeCheckRef` 的检查产出 `InputRepair`。
既有补充输入无效时，fresh catalog 只发布该 CWI 的 unavailability 和 exact 原因；pure prospective query 没有可解析的 preparation，不能宣称另建文件会满足它。Shell policy revision 绑定这份合同，旧 snapshot 按 typed stale 重获；历史 binding/receipt 不升级或改写。
补充仍未观测实现时返回 `validation_workspace_behavior_supplement_unobserved`，显式标记 `Unavailability=behavior_unobserved` 且不再提供 `InputAddition`（严格 1 轮补充文件上限），使 SM-2 可把无效补充输入送入有界 `FailureInputReview` 并经 `input_review_revision` 在原 AST 约束内原位修订已有补充文件；补充的编译错误与未覆盖行为都不能把测试/owner harness 文件交给普通实现修复，且具体 CWI 的真实交付入口断言仍不可由“任意函数被覆盖”或放宽行为证明替代。
当 Stage 3 coverage/instrumentation 观测失败并返回 `validation_workspace_behavior_unverifiable`（例如验证子进程覆盖了 owner `GOFLAGS` 或传入裸 `-cover` 导致 `mode: set` 头或 `GOCOVERDIR` 元数据不兼容）时，Shell 保留真实 `observationErr` 原因，仅在未超时、未取消（包括 `covdata` 10s 转换上下文）、stdout/stderr/组合输出未截断、`validationSourcesUnchanged=true` 且错误属于子进程 coverage/instrumentation 缺陷（`errShellProcessBehaviorInstrumentationDefect`）时附带 `Unavailability=behavior_unobserved` 及通过 AST 定位的精确有界 `FailureLocations`（定位 `GOFLAGS`/`GOCOVERDIR` 覆写与裸 `-cover`/`-covermode=set` 行号；不误报 `os.Getenv`），交由 `FailureInputReview` 判断验证输入是否可原位修订以继承 owner `GOFLAGS`/`GOCOVERDIR`；一旦存在超时/取消、输出截断、source 变更、观测容量超限或宿主/清理 I/O 失败，必须 fail-closed（不附带 `Unavailability=behavior_unobserved`）。

对于通过 `templateProofBindings` 精确绑定 `validationRecipeId` 的非运行态或构建测试校验类内置模板 DoD，`shell/project-multi-failure-artifact-validation` adapter（协议 `shell/go-test-json/project-multi-failure-artifact`）与通用严格行为 recipe 分工明确：
- Fail-Closed 绑定门槛：仅当 `requirement.ValidationRecipeID == recipe.ID` 精确匹配时才绑定/准备/执行；通配或空 `ValidationRecipeID` 的普通交付 DoD 绝不进入该协议，继续强制 `workspace_behavior_observed` 与 `RuntimeValidationProofBehavioral`。同时 Shell 在该 surface 上发布 `RequireExactRecipeSelection: true`，使仅含无绑定需求或混合需求的 catalog 在 `ValidateRuntimeValidationProofRequirementCatalogApplicability` 保持严格隔离并拒绝任何非精确绑定记录。
- 四阶段全项目执行与诚实分级：Stage 1–3 与 `shell/project-multi-failure-validation` 一致执行根 module `go build ./...` 与仅交付包的 `go test -json -count=1 <deliverables>`、`go test -race -json -count=1 <deliverables>`（排除 `workorch_validation/`）；Stage 4（`reviewed-cwi-execution`，`RequireBehavior=false`）在隔离同包内以 `-race` 单次执行全部 reviewed exact checks，强制全部通过、零 skip、完整 JSON transcript、source 前后 hash 一致、单一 deadline、原文持久化及多失败诊断，最终诚实产出 `RuntimeValidationProofExecuted`（不发出 `workspace_behavior_observed` 标签）。
- 审查范围沿用 64 files / 256 KiB（含 `project/` 包、共享文档/配置与根定义）与 `RuntimeValidationDiagnosticSourceReviewV1`，引导模型对真实文档/计划/配置/静态检查或 owner 证据断言，不得伪造回执、读取私有存储或塞入无关 Go 调用制造覆盖率。
- Stage 3（`reviewed-cwi-behavior` 与 `reviewed-cwi-execution`）若在 `ExitCode==0 && !KnownFailure && !TimedOut && !CleanupFailed` 且输出未截断、source 可读取的情况下发生确定性的受保护输入执行契约违约（`validation_project_source_changed` 需带实际变更路径、或 `validation_project_test_skipped`、`validation_project_test_empty`、Stage 3 原生通道协议违约 `validation_native_source_*`），Shell 保留真实 `stage.FailureCode`、实际变更路径/跳过测试列表及 AST 精确定位 `FailureLocations`，产出 `Class=validation_contract_violation`、`RecommendedEvidenceTargetType=validation_input` 与 `IncompleteChecks`（零 proof credit），不再被覆盖为缺失实现补充请求或丢弃错误码，使其稳定经由 `FailureInputReview -> conflict -> InputRevision` 原位修正（`validation_input_contract_violation_test.go`）；若 Stage 1/2（仅交付包）在 `!TimedOut && !CleanupFailed` 且输出与观测未截断前提下发生 `validation_project_source_changed` 或 `validation_project_test_skipped`（`ExitCode==0 && !KnownFailure`，或 `stage.KnownFailure && stage.Started` 的已知测试失败伴随卫生违约；`ExitCode!=0 && !KnownFailure` 的未知异常退出保持 `nil` 不掩盖故障），Shell 产出 `OwnerCode=validation_deliverable_test_hygiene_violation`（`Class=validation_output_inconclusive`、`Unavailability=""`、`TargetType=validation_output`，并保留 `obs.CheckFailures` 提取的真实 `FailureLocations` 与 `skipped=...`/`changed=...` 摘要）供 Profile 路由重开交付实现；超时、截断、清理失败、source 不可读与容量超限等不可自愈故障继续严格 fail-closed。
- 单一四层闭包输入合同（`resolveShellProjectValidationClosure` + `resolveShellProjectInputReviewScope`）：对单 module Go 项目（无 `go.work`/`go.work.sum`、有效根目录 `go.mod`、无 `replace`）同时驱动预审 `InputReview.Files`（仅纳入 `isolatedPackage`、`go.mod`/`go.sum` 与精确 `ExtraFiles`）和分层沙箱裁剪：
  1. Tier 1 `package_closure`：纯进程内 Go 行为协议（`project-multi-failure-behavior`）且局部导入包与测试无外部/逃逸构式时，仅复制局部依赖闭包与 `//go:embed`。
  2. Tier 2B `artifact_target_closure`：artifact 协议（`project-multi-failure-artifact`）不导入局部交付 Go 包、无 `os/exec`/Go AST 工具链/目录遍历、无 `".."` 且仅引用有限非 `.go` 目标（`<= 32`）时，仅复制 `go.mod`/`go.sum`、`isolatedPackage` 与精确命中的非 `.go` 文件（排除无关交付 `.go` 源码）。
  3. Tier 2A `go_module_closure`：支持 `behavior` 与 `artifact` 协议（含使用 `os/exec`/`os.Getwd` 的隔离测试包），枚举根 module 全部非 `workorch_validation/` 本地交付 Go 包及其 `//go:embed`，对交付侧非 I/O `*_test.go` 字符串字面量豁免文件依赖判定，并经 `collectShellModuleSelectiveExtraFiles` 仅将真实被引用的非 `.go` 文件（`<= 32`）加入 `ExtraFiles`（排除未引用的根非 `.go` 文档/配置如 `README.md`、`Makefile`、`config.example.yaml`）。
  4. Tier 3 `full_project`：当根 `.` 为 Go 包、存在 `go.work`/`replace`、存在符号链接、引用目录遍历/`make`+`Makefile`/`..` 或超出 `ExtraFiles` 上界时 fail-closed 回退全量。`shellProjectDiagnosticInputCurrent` 直接基于沙箱实际文件校验当前性，全部层级无条件保证 `InputReview.Files ⊆ ActualSandboxCopiedInputs == Receipt.OwnerRevisionSet` 1:1 诚实性（`validation_project_package_closure_test.go`、`default_native_validation_integration_test.go`）。
`TestValidationInputSupplementRequiresOriginalAndDeliveryBehavior` 校准原检查失败、实现错误、源码/dependency/fake bypass、
skip、初始化/runner override、输入编译错误、精确重放与补充 all-of 正反例。
`TestSupplementContentContractAndFreshReadinessAgreeWithoutReplacementPreparation` 覆盖 inline 正例与顶层 helper/const/var/type、
runner/init、语法、无断言反例，并验证另一 CWI 不受影响、零替代 preparation 与零 `would_satisfy`。

`TestNativeCheckStructureResolvesOnlyReachableTestingAssertions`、
`TestWorkspaceBehaviorProofRequiresDeliveryExecutionAndProtectsAssertionInputs` 与
`TestWorkspaceBehaviorObservationRejectsForeignHarnessAndIncompleteCoverage` 覆盖上述正反例；v1 compatibility、
instrumentation override、skip、临时资源清理及现有 typed receipt/restart 测试共同验证执行边界。

| 验收维度 | 自动化证据 | 状态 |
| --- | --- | --- |
| normal | command、managed validation、structured check、isolated workspace 与 concrete module EventHub execute tests | 已覆盖两类能力的主要正常路径 |
| invalid + scope | dangerous command、timeout/output bound、symlink/scratch、masked exit、missing target、undeclared effect、failure-target bounds、`TestShellValidationDiagnosticClassifiesGoDependencyMetadataBeforeGenericBuildFailure`、`TestShellValidationDiagnosticPublishesExactGoOwnerCodes`、`TestShellManagedGoModuleDiagnosticReportsOnlyManifestScopedModuleTarget`、`TestShellManagedGoJSONDiagnosticReportsActualManifestScopedFailureTarget`、`TestShellRuntimeIngressTopicMatrixEnforcesStrongOrchestratorCalls` | 已覆盖主要输入/process scope、精确 Go owner code、dependency-contract、Go JSON build output 与 implementation target 分离，并穷举七 topic 的 wrong source、wrong concrete payload 与 Post/nil Result 零查询/零 effect |
| duplicate + idempotency | zero-work receipt replay、`TestShellOwnerStateChangingReceiptReportsFileResourcesAndReplays`、prospective duplicate pure-value tests | 已覆盖同 owner 与 fresh owner 的 exact receipt 重放和纯 query 重复调用 |
| stale + freshness | admissibility manifest prerequisite、target revision stale、prospective catalog stale tests | 已覆盖 owner/File fact freshness |
| restart / owner 重建 | `TestShellOwnerStateChangingReceiptReportsFileResourcesAndReplays` | fresh owner 从 persisted receipt 重放，外部改写后的 target 保持不变，证明零二次进程执行 |
| lifecycle | `TestShellOwnerLifecycleFencesSubscriptionsAndCapabilityDelivery`、`TestShellOwnerLifecycleCoversEveryRuntimeTopic`、process-group 与 scratch cleanup tests | 覆盖全部七 topic 的重复 Start 单次投递、Stop 后零投递，以及独立 process/scratch cleanup |
| effect + receipt | declared/undeclared workspace effects、managed-session observation、accepted/rejected receipt、diagnostic hash field-drift tests | 已覆盖主要 effect、receipt 分类及 route 字段哈希完整性 |
| boundary | `TestShellOwnerAcquiresManagedValidationCapabilityThroughTypedEventHubContract`、`TestShellRuntimeIngressTopicMatrixEnforcesStrongOrchestratorCalls`、`TestShellOwnerFeasibilityAndSemanticProofHappyPathsUseTypedEventHub`、module execute、seal/authority tests | 覆盖七 topic 的 exact producer/strong-call/concrete payload，以及 owner adapter 的 typed EventHub admissibility、operation-feasibility 与 state-change semantic feasible 路径 |

### Validation generation observations

For isolated, conjunctive and project Go adapters that publish a content-bound missing-input preparation, the surface
also publishes one `shell/go-validation-generation-context/v1` observation. It reads actual non-test `.go` source and
present root `go.mod`/`go.sum`/`go.work`/`go.work.sum` from the declared workspace manifest, excluding `workorch_validation/`.
Selection is adapter-specific, not Core policy. Up to 64 files / 256 KiB are supplied byte-for-byte with content hashes;
missing/unreadable/non-UTF-8/symlink files or capacity overflow produce an explicit observation with no partial files.
The context is shared across the surface's checks and bound to the owner catalog revision/snapshot. Original source
obligation checks are preserved from the exact requested requirement. These observations supply implementation context
for generation; they neither prove behavior nor change the independent review scope, native identity or create-only
input rules. Existing input replacement and review-conflict retry remain unauthorized by this observation alone.

### Ready 输入的修订依赖

需要独立 input review 的 recipe 在已发布 exact proof binding 后，仍提供当前 owner revision 的完整 generation context，
而非仅在 prospective preparation 时提供。选择和 bytes/SHA256 校验沿 Shell adapter 合同执行；unavailable/over_capacity
保留明确状态且不发布部分正文。该上下文供 LLM 修订测试输入，不赋予 mutation authority 或行为/回执 credit。
Profile/template 中的正式 owner receipt/Result/ACK 规则由其既定 Runtime 消费点核对，项目 native test 不读取私有 owner 存储。


### 冻结输入修订的写前结构观察

`InspectRuntimeValidationInputStructure` 为只读 SM-3 query，仅接受 Orchestrator 强来源调用。
File 的现有 patch preview 返回精确后像 bytes/hash 和原 replay proof；Shell 对原完整冻结输入 corpus
仅替换该后像，复用 readiness 同一 parser、声明规则及断言遍历，不写文件、不运行进程、不调用模型。
观察绑定 Workspace/Run、authority transaction、candidate manifest、原 revision、operation 与 File 前后像。
缺检查、重复、非法签名、runner interception 等结构问题沿原有一次候选纠正，原文不修补。
完整合法后像使原 corpus 超限时返回 `validation_input_review_capacity_exceeded` owner 观察，
仍沿同一候选约束纠正；身份、来源、hash、UTF-8 或单体传输超限继续作为请求拒绝，不能降级成可纠正容量事实。
容量按完整 corpus 的目标替换关系计算，不是目标单文件或增量片段限额；文件数/bytes 上限保持原 owner 合同。
新请求可从原 InputRevision 派生总量、余量及 exact target 后像上限，零执行或验收 credit。
此接点只覆盖已有授权的 input-revision File edit/patch，不宣称普通业务源码或首次创建输入都已做写前语言校验。
当修订来源带有 `FailedSourceInputs` 且编辑目标位于当前隔离包外时，Shell 仍硬拒绝任何 `workorch_validation/` 目标（`native_check_source_out_of_scope`），仅允许已解锁的项目自有 `*_test.go` 并执行防篡改校验：保留原 `package` 名、既有 `func Test*` 入口（不缺失、不重名）、合法 `(t *testing.T)` 签名、可达 `*testing.T` 断言与合法运行方式，同时主 `Binding.InputReview.Files` 包内文件仍按主语料检查并保持与 `FailedSourceInputs` 互相独立的容量预算。
具体 operation 未触及原 InputTargetRefs 时不调用该结构 query；普通交付依赖仍由 File 正常 feasibility/权限负责。
通过仍须执行 File 原 CAS/权限门禁、fresh readiness、新独立 review 和普通 validation；零验收 credit。

project input-review scope 保留可执行方法事实：可在同一 deadline/cleanup 下调用实际 delivery，或编译并运行继承
owner GOFLAGS/GOCOVERDIR 的新程序。编辑 scope 不能被推断成进程禁止。语义评审判断输入是否真实检查原义务，
不要求当前实现已通过其断言；实际缺交付/行为失败交普通验证。缺失断言、未评审 harness 依赖和无条件占位失败
仍不能判 consistent，不能用本说明删除判据或授 credit。

project adapter 遵守原 recipe/operation 及更早父 context 的单一总期限；准备、build/test/race、当前 CWI
行为、原文发布和 cleanup 都不能重置它。去除 adapter 私有 60s 上限不增加任何既有 Run 期限/预算。
原已封存期限容不下 60s 完整观察与其他阶段时仍不可行，不能缩短样本。当前 software-dev 内置方法对后续合法新事务声明 600000ms 总期限（与 `MaxCommandTimeout` 对齐）；这不是对旧 Run/已发操作的扩容，也不保证任意项目都能在其中完成。当 Stage 3（`reviewed-cwi-behavior` / `reviewed-cwi-execution`）仅运行唯一失败的原生测试源（同包事件全部归属该唯一测试源、无他包事件且阶段完整性完备）、源码未变更、行为观察无误并已取得所需有效行为归因（`requireBehavior` 时非空）时，`runShellProjectMultiFailureDiagnostic` 直接通过 `ValidationReproductionDirectOrigin`（`direct_origin`，`DiagnosticOriginStageID == stage.ID`、`DiagnosticIsolationRef == ""`、`FailedSourceRefs == [DiagnosticSourceRef]`）复用该 Stage 3 隔离观察而不再复制工作区重复重跑；多源阶段或 Stage 1/2 失败仍走完整 `runShellProjectFailureSourceIsolated`。

跨 CWI test/race 证明复用尚未实现。`observeShellValidationCopiedInputs` 仅观察原复制文件，明确不跟踪
全部子进程读取；source hash 和这些依赖相同不能证明网络、时钟、外部文件或工具链依赖未变。
现阶段保留全部物理阶段、完整 Goal/DoD 合取和当前 CWI 的独立行为证明，不能将历史 PASS 改成当前执行。


新 owner input-review subject 显式声明本次 `Recipe` 方法（含总 TimeoutMillis），并将其纳入原 subject hash；
与 catalog 的原 recipe 逐值一致，不能通过自重算 hash 更换期限或方法。新 preparation 和项目 supplement 同步说明
精确已声明总期限；0 仅表示使用 owner 默认，不代表无界或最大值。结构维护保存同一原 recipe，零 review/readiness credit。
重读已冻结 subject 仅保留它原先声明的方法，不给旧原件追加声明。未声明 executable metadata 的 owner 不受 Shell transport 要求。
输入修订继续由原权威、权限和预算控制；新的期限信息不改变全部必需阶段、样本和准则。
新语义 subject 同时声明 `EvaluationScope=input_semantics` 并绑定 hash；结构维护只提供完整原文件，不声明
该语义范围或 review hash。输入审查只判断原义务是否由输入保留及后续证明责任是否正确映射，不要求先证明
实际总耗时或执行成功。真实耗时、超时、失败和 cleanup 继续由 Shell 在原封存总期限及更早父 deadline 内产生，
不能以审查一致授执行 credit，也不能为未知耗时省略阶段或扩大期限。冻结原 subject 不注入新声明。
结构 query 同时登记在 owner topic 与 concrete typed message 合同，均为 Orchestrator SM-3 的只读 participant。

### Reconciliation 正式结果与当前依赖的只读消费

`QueryRuntimeCWIReconciliationBatchCommand` 仅批量读取 2–8 个同 request/generation/binding-set/baseline 的成员。
每个成员携带原 validation dispatch 的只读 `ValidationSource` 与正式 receipt hash，不再携带可执行 recipe/scope。
Shell 经原 typed receipt query 核对 Workspace/Run、transaction、operation、executionKey/fence、证据用途和原件身份；
accepted receipt 缺失、无原依赖 selector 时明确 `validation_result_unavailable`，不在 Query 中补执行。

Shell 只重新观察原 `OwnerRevisionSet` 指定的 exact copied-input selector，使用 Workspace owner 的当前目录。
原 selector 的文件／集合缺失或版本变化返回 `validation_dependencies_changed`；未变化时返回 satisfied 观察，
只允许 SM-2 保留已有适用 credit，不创造 validation、assessment、receipt 或新业务结论。网络、时钟、工具链等
未声明依赖不由 copied-input 相等推断；此读取的保证严格限于原正式依赖范围。

重复、恢复或无关 binding 新增不运行 build/test/race/behavior，不产生新 process、raw 或 operation receipt。
新普通验证仍完整执行原 all-of 和独立 assessment，并遵守当前合法事务的方法、权限、预算和 deadline。
旧 `RuntimeValidationExecutionUse`、共同阶段 raw 与原范围保留离线审计，不保留旧 Query 执行分支。
`TestReconciliationBatchWithoutFormalResultsDoesNotExecute` 和 orchestrator 真实 owner 主线核对零执行、
重复读取、错 receipt/Workspace/fence/证据合同拒绝、真实 selector 变化及 aggregate/预算零变更。
当 `QueryRuntimeCWIReconciliationCommand.CarryoverSourceRunID` 非空时（显式 `restart` predecessor carryover A1 与多跳 `run-1 -> run-2 -> run-3`），Shell 以 `CarryoverSourceRunID`（`OriginRunID`）代替当前 `RunID` 作为只读 validation receipt 归属校验源，对不可变原 receipt 与 `OwnerRevisionSet` 执行同样的零执行校验。


### 验证输入的证明职责

当前项目验证输入合同区分可执行行为断言、独立语义 assessment 与封存 lineage 消费者。
每个原 native check 和来源义务的行为部分仍完整执行；必要性/最小性可显式映射 `definition_assessment`，
由独立评估消费原判据与 Orchestrator 当前 scoped 变更事实，不让 native test 伪造 owner baseline/receipt 或自证最小性。
无条件 evidence-gap 报错、未观测行为、缺项和冲突仍阻断；input review/readiness/file effect 不授 credit。
根 module build/test/race、exact checks、行为观测、单次总 deadline 和原 terminal receipt/三 ACK 不变。

### 大输出失败到修复的当前合同回归

`TestProjectMultiFailureDiagnosticActualSourcesAndBehavior/large-output` 在真实 Go 输出 2MiB 之后产生失败断言，
要求完整存储、逐源行为归因与准确实现 target；容量不足不能猜测失败来源。
`TestDriveRuntimeProjectLargeOutputConfirmedRepair` 经过实际 Shell/File/Run owners、独立输入审查、
原失败 receipt、确认修复、新普通验证、assessment 及 Result→Workspace→Run 三 ACK；
验证与修复 receipt 边界恢复核对原身份及预算唯一消费。provider/reviewer 是固定 fixture，测试不调用收费模型。
这些本地回归不替代部署后的真实项目验收，不追溯补全旧 Run 缺失原文或给旧结果 credit。

### 原生失败帧与独立诊断不可用

原生 package/case/source frame 先按缩进拼接精确多行正文（含空行和更深缩进的源码样文本），
退回外层的独立输出结束当前 frame；同层未知续行仍标 incomplete，不按日志关键词裁剪。
原始 bytes/读取引用继续完整保全。JSON stage 只解析一次，独立归因消费其完整 native observation，
不能因未取得 repair target 丢掉原 FailedChecks/断言，或把已运行的普通失败投影成空观察。

multi-source adapter 的所有非成功出口返回 `ValidationFailureDiagnostic.Unavailability` 的闭合 typed 原因及
精确 owner code/stage/原 exit；不返回静默 nil、不授部分行为 union 完整修复权限。原生断言不完整、来源未解析、
容量、独立重现、行为、输入变化、执行条件和原操作 deadline 各自区分。context cancellation 为 execution unavailable，
不能冒充 deadline；诊断不创建更长 deadline。独立阶段已执行事实和原失败 raw/receipt继续保留。
Orchestrator 消费其适用事实决定输入重审或精确终止，Shell 不选择下一步，也不修改旧结果。

`TestShellValidationAssertionFramesSeparateOuterLogsAndNestedSourceText`、原生多行/空行/未知续行测试、
`TestProjectMultiFailureDiagnosticActualSourcesAndBehavior` 和 context disposition 覆盖 producer；
`TestDriveRuntimeProjectMultiFailureOwnerMainline/project_history_failure` 覆盖完整断言→独立重审→一致但无行为归因→
精确失败交付/恢复，已归因失败仍覆盖原 File repair→新 all-of→assessment→有序三 ACK。

Project all-of readiness inspects the runner method of every actual validation
input, including tests in neighboring packages. Those method observations do
not import neighboring criteria or bodies into the current CWI's semantic
subject. A repairable method defect publishes exact existing targets and bytes
through the ordinary owner maintenance observation. Its bounded corpus combines
the current required subject with only the affected neighboring inputs. File
still requires the original input revision, replay proof and Shell postimage
observation. A neighboring postimage checks that exact method; unrelated original
input defects remain independently unavailable until their own new owner
observation and repair. No method/postimage observation grants readiness,
ordinary validation, assessment or acceptance credit. Frozen recovery consumes
the original corpus; it does not reread or rerender a different subject.

Shell `AcquireRuntimeOperationAdmissibilityCommand` handling publishes an exact
`ValidationProofScope` matching the normalized requested CWI IDs in
`RuntimeOperationAdmissibility` (distinguishing an empty scoped catalog from an
unscoped one in `SnapshotID`, `ValidateForRequest`, and applicability checks),
while project adapters retain all `workorch_validation/` and `*_test.go`
protected `InputTargetRefs` on the validation surface regardless of how few CWIs
the current catalog prepares.

`shellValidationProofPreparationFromInspection` 在 recipe 声明 `validation/input-consistency` 时同步把原 `requirement.LineageAssertions` 透传到 `RuntimeValidationProofPreparation`，且 `shellProjectMultiFailureArtifactInputContentRequirements` / `shellProjectReviewScopeRequirements`（拼接总字节保持 `<= 4096`）明确 `post_terminal_delivery` 前置断言边界：普通测试只断言当前阶段可执行前置条件，不要求未来 commit SHA、最终 Result 报告或全量 DoD 索引当前已存在（`validation_project_adapter_test.go`）。
