# Runtime Execution Budget Contract

Status: normative

Type: core-contract-part

Last Verified: 2026-09-10

## Purpose

本文定义长期 Run 的 execution-budget authority、分配、消费、恢复与产品投影。它把分散的 provider、candidate、
semantic proof、operation、repair 和 recovery budget 纳入一个确定性视图，但不建立跨 owner 的第二份消费总账。

## Ownership Model

- 配置来源由 Workspace/Run policy 和对应 capability/provider owner 管理；fresh activation 将适用 policy revision 封存进
  `RuntimeBootstrap` 或 owner snapshot。
- Orchestrator 只拥有 SM-2/3/4 内的 allocation、reservation、consumption reference、remaining view 和 guard transition。
- LLM/capability owner 只报告自身 physical call/effect 的 typed consumption fact，不修改 Runtime remaining budget。
- `RuntimeExecutionBudgetView` 是 Runtime sub-ledger 的确定性汇总；它不是独立 repository、owner、CAS 或可被 UI 写入的总账。
- monetary cost 只有 provider 能返回可靠 currency/unit/amount 时才记为 confirmed；未知成本不得由 Runtime 猜测。

## Stable Value Contracts

### Activation-Sealed Execution Limits

Template `contextHints.executionLimits` 可选择 `protocolRef=runtime-execution-limits/v1`，并同时声明精确整数
`maxProviderCalls`（1～4096）和 `maxCapabilityOperations`（1～8192）。这两个 Run 级上限只收紧当前默认预算；
不修改 token、单请求恢复、candidate correction、repair 或信息补充政策，也不授予新的工作权限。
未声明时使用当前默认物理预算；空对象、缺项、未知字段/协议、零值、非整数和提高硬上界均拒绝。

Template 与 Workspace 两侧在合并前独立检查，沿用 execution context 的 Template 优先规则；Template 未声明时才使用
Workspace 声明。effective typed limits 作为 `execution-limits:effective` policy binding 进入 Workspace admission candidate，
final bootstrap 必须与该 binding 精确一致。limits 进入 execution-contract identity；Application 仅纯编译既有
`RuntimeExecutionBudgetPolicy`，不持有计数或 Runtime transition。Bootstrap 与 Runtime facts fresh-load 都反查声明，
同时重算 policy/ledger hash 不能扩大限额。无须用户在常规 setup 中填写 budget JSON。

SM-3 provider submission 与 operation claim 继续在其原 owner-private CAS 中预留额度；所有 semantic/operations 请求、
correction、允许的 recovery 和能力用途共用原有 Run 账本，不按 purpose、CWI、文件或 request 名另开物理余额。
SM-2 沿用 budget exhaustion 终止裁决，SM-4 只按 persisted ledger 恢复；SM-1 不选择动作。unknown 仍占用预算，
重复提交不重复扣减，同 Run Resume/recovery 不重新编译 policy。限额声明不是最短工作链可完成性的证明；过小预算可
合法耗尽，不能通过删减原验收义务完成 Run。此协议不启用一般实现、草稿修订或纯遗漏补充循环。

同一声明可另选 `maxProofBatchesPerCWI`（精确整数 1～17，即当前 semantic history 容量加一代）。省略时不附加
此逻辑上限，已有物理和 history 上限仍生效；显式零、负值、非整数或超界拒绝。它进入相同 admission/execution
identity，但不是物理 policy dimension，也不是 CWI 实现迭代次数。不能以 reopen count、证据数量或 provider 次数替代。

唯一消费来源是同一 Run 的 `SemanticPlanning.Batches` 及各 `History[].Snapshot.Batches`：每个已持久化批次对
`CoverageWorkItemIDs` 中每个原 CWI 占一单位，`PendingCoverageWorkItemIDs` 不占额。同批次的格式纠正、transport
和完整文档恢复不再占逻辑批次额度，物理调用仍照常结算。批次意图 CAS 后的预检失败也不退还该单位。
换 manifest、catalog、路径、内容、purpose、request ID 或退休 generation 都不重置余额。

SM-3 `semantic_plan_batch_compiled` 私有事件 fresh-load 后先验证 exact manifest/order/focus，再在追加 requesting
batch 的同一次 CAS 占额。精确已提交重放在 active-document/next-sequence guard 前识别，零 CAS、零重复消费；错身份
或已失败批次不能重开。额度不足在创建批次/session/preflight/provider 前返回带 CWI/上限的 typed semantic-generation
budget exhaustion，由现有 SM-4 错误边界提交私有失败事件、SM-2 裁决终态并按原三 owner 链交付；不创建治理 ticket。
aggregate 与 opaque Runtime state 的当前形态校验均从原记录汇总并拒绝超额；该纯只读投影不提供第二份计数 authority，
SM-1 仍由 Run 独占。本上限只约束 proof planning，不能作为一般工作范围、草稿修订或持续开发循环已启用的依据。

同一声明还可选择 `maxDurableDispatchesPerCWI`（精确整数 1～8192，上界取既有 capability-operation 默认硬上限）。
省略不附加此逻辑上限；显式零、负值、非整数、超界拒绝。它参与相同 admission/bootstrap/execution identity，
但不新增物理预算维度或计数 ledger。它计量持久化工作 dispatch 的封存次数，不是成功实现次数或证明批次数。

唯一计量来源为 accepted candidate attempt 指向的原 dispatch：存在 durable expected effect 时，对该 dispatch
封存 binding inventory 中每个原 CWI 各占一单位，同 dispatch 的多个文件/operation 不重复计。合法 governance resume
继承原封存授权，不产生新的 accepted attempt，因此不重复占额；fresh-load 必须同时验证完整 admission/resume lineage，
不能通过删除 accepted attempt 或伪造 resume 退额。rejected/no-op/unknown、未执行、失效或退休的已封存工作均不退额。
新的 proof generation、focus、purpose 或 request 不改变原 CWI 的已占额度；纯读取、验证、assessment 不占此额度。

SM-3 final admission 在候选、owner feasibility、封存身份全部通过后、accepted attempt 与 ActiveDispatch 的同一次 CAS
之前检查额度。CAS 前失败无占额，CAS 后响应丢失及 exact duplicate 复用同一封存记录；超额不创建新 dispatch、claim、
physical allocation 或 effect。此时原候选请求可能已消费 provider 预算，不能宣称零 provider call。typed durable-dispatch
exhaustion 复用 SM-4 failure ingress→SM-2 terminal→原 owner delivery，不新增 ticket、重试或扩权路径。
aggregate 与 opaque state 都重算上限并拒绝持久化超额。该限制不开放一般实现、草稿、诊断或补充权限，也不证明循环可完成。

### Ledger Values

policy、allocation、consumption、reconciliation 与 projection 分为五个值对象；它们都是 aggregate fact/value，均不新增
repository 或 owner：

```text
RuntimeExecutionBudgetPolicy
  PolicyRevision
  Scope                 workspace | run
  Dimensions[]          RuntimeBudgetDimensionPolicy
  RestartDisposition    fresh_from_successor_policy | zero | explicit_limit
  PolicyHash

RuntimeBudgetDimensionPolicy
  Dimension
  Unit
  Limit
  MaxIncrement
  ExhaustionDisposition recoverable_wait_if_reconcilable | terminal

RuntimeBudgetAllocation
  AllocationID
  Dimension
  Unit
  LogicalConsumptionID
  ScopeRef
  PolicyRevision
  LimitAtAllocation
  ReservedAmount
  MaxIncrement
  State                 reserved | confirmed | released | unknown | exhausted
  OwnerFactRef
  AllocationHash

RuntimeBudgetConsumptionFact
  ConsumptionID
  AllocationID
  Owner
  LogicalConsumptionID
  PhysicalConsumptionID
  Unit
  ConfirmedAmount
  UnknownAmount
  Currency
  MonetaryAmount
  OwnerResultRef
  OwnerResultHash
  ConsumptionHash

RuntimeBudgetReconciliationRecord
  ReconciliationID
  AllocationID
  ProbeKind
  ProbeOwner
  ProbeRequestHash
  ExpectedOwnerFence
  Status                 pending | confirmed | released | still_unknown | failed
  OwnerResultHash
  ReconciliationHash
```

所有整数数量均非负；`Limit`/`LimitAtAllocation`、token、call、attempt、operation 和时间单位必须是精确整数。
monetary amount 使用 typed decimal minor-unit + currency，不允许 binary float；provider 未返回可靠 unit/currency 时保持
unknown。`Dimensions[]`、allocation 和 consumption 按 canonical identity 排序后 hash；重复 dimension、unit mismatch、空 logical
identity、跨 policy revision join 或 amount overflow 均 fail-closed。

`LogicalConsumptionID` 表示一次被 Runtime 授权的语义消费；`PhysicalConsumptionID` 表示 owner 实际调用/effect。一个 logical
consumption 可因合同允许的 recovery 关联多个 physical facts，但每个 physical identity 只能归属于一个 allocation，且只能
confirmed 一次。

## Budget Dimensions

至少独立治理：

| Dimension | Authoritative fact |
| --- | --- |
| provider logical/physical calls | persisted request session + physical-call ledger |
| provider input/output tokens and known cost | LLM owner typed usage fact bound to physical call |
| whole-document recovery | request-recovery ledger |
| complete candidate correction | SM-3 attempt 0/1 ledger |
| semantic proof generation/correction | semantic generation ledger |
| capability operation/effect | sealed operation + owner receipt consumption |
| operation outcome recovery | SM-4 recovery ledger and exact fence |
| same-focus repair/CWI reopen | SM-2 focus repair/reopen ledger |
| reasoning effort | sealed request identity and selected provider ceiling |

Context inventory、Definition partition、active window 和 semantic batch capacity 仍由
[Definition Context Strategy](../definition-convergence/context-strategy.md) 管理。容量上限和 execution consumption 不得复用
同一字段或错误码。

输入评审 v2 的一次性信息补充以同一 Run 内原 CWI/check 为身份，从既有 semantic generation 的
`input_review_information` retirement 与 exact Decision resolution 反证；不新建计数 owner。subject 内容、路径、native、
recipe/catalog revision 和进程重启不能刷新额度。只允许把 resolution facts 投影到其原 exact subject；预算消费范围
不能被误用为把事实移植到新 subject 的权限。v1 保持封存的 exact-subject 预算，history 容量和 provider/request 预算仍独立。

## Allocate Before Call Or Effect

provider submission、semantic generation、candidate correction、capability dispatch 或 recovery replay 前必须能够从 persisted
facts 确定：

- exact dimension、scope、policy revision 和 limit；
- logical consumption identity；
- confirmed consumed、reserved/unknown 和 remaining；
- 本次允许的最大增量；
- exhaustion disposition。

无法在外部动作前完成 allocation 时保持零 physical call/effect 并 fail-closed。reservation 只授权一个 exact logical
consumption；不得作为其它 request/operation 的余额。

allocation 的合法迁移为：

```text
no allocation -> reserved
reserved -> confirmed | released | unknown
unknown -> confirmed | released | exhausted
confirmed | released | exhausted -> terminal value
```

- `reserved` 必须与授权 external call/effect 的 request/dispatch seal 在同一 aggregate CAS 中出现。
- owner 明确证明未发生 physical call/effect 时才可 `released`；transport error 本身不是该证明。
- owner 返回 matching typed usage/receipt 后才可 `confirmed`；确认量超过 reservation/max increment 必须 fail-closed 并保留
  owner fact供审计，不能静默截断。
- external outcome 或消费发生性未知时进入 `unknown`，随后只允许 exact reconciliation 或本合同定义的 bounded wait。
- exact reconciliation 明确证明 physical consumption 未发生时，必须在同一 aggregate value 中删除 unknown fact、把
  allocation 改为 `released` 并把 reconciliation 改为 `released`；reconciliation 仍无法确定时记录 `still_unknown`，不得
  释放余额；deadline/guard 终态失败时改为 `exhausted + failed` 并继续把 unknown amount 计入不可用余额。
- allocation 创建前发现 limit 不足时直接返回 typed exhaustion 且不创建 allocation；`exhausted` 不是把尚未执行的
  `reserved` reservation 伪造成已消费，而是 unknown consumption 无法再安全恢复的终态。
- allocation 不得在 confirmed 后 top-up、改 dimension、换 logical identity 或重新打开。

### Provider token reservation bound

LLM owner 的封存 `ProviderCeiling` 与 `ExpectedDocument.MaxOutputTokens` 已是请求／冻结／提交的正式输入，
不另建 allowance repository 或第二份预算权威。SM-3 的唯一 provider allocation compiler 消费这两项：

- 没有 exact tokenizer 时 input reservation = `ContextWindowTokens`。`MaxInputTokens` 和 byte ratio 是装配目标，
  不能证明 native usage 上界；也不能减掉最大 output，因为实际 output 可能远小于最大值。
- output reservation = `ExpectedDocument.MaxOutputTokens`，且必须与封存 effective/provider output ceiling 一致。
- 新 activation 默认 token policy 的 Run 总量保持 `4096 * 131072`，单次 MaxIncrement 不再冒充所有模型的能力，
  由上述模型／请求界限确定实际预留。已封存 policy/allocations 原样消费，不迁移、不事后扩额。
- 原 MaxIncrement 或 remaining 不足时，唯一 reservation 入口在原 submission CAS 前返回 typed budget exhaustion；
  不提交 provider、不写 submitted marker、不部分保留已构建 allocation。冻结成功不是消费授权。
- recovery、correction 与 sequence > 1 仍各自检查当前余额，复用原 ceiling/expected identity，不重渲染旧请求。
- native usage 超界仍拒绝；原 usage 不改写，错误精确记录 logical/physical、dimension、confirmed/unknown/reserved。

此方案依赖 provider 声明的 context/output capacity 正确，不宣称 byte estimate 是精确计数或任意必需输入均可装入。
严格 policy 小于可证明输入上界时明确拒绝，不能通过删义务、修改原 policy 或有界外收费抽样取得通过。

## Owner Fact Join Contract

本合同不发明通用 budget EventHub envelope。每个 external action 的 receiving owner 通过其现有 concrete typed result 返回
usage/receipt或稳定 owner result reference：

| Action | Join source | Required identity |
| --- | --- | --- |
| LLM/provider invocation | matching LLM-owner request result/audit + provider request-session physical-call ledger | workspace/run、logical request、physical call、explicit providerSubmitted、physical response mode、provider result/usage hash |
| semantic/candidate document | SM-3 complete-document evaluator fact | transaction、document kind、attempt、document hash |
| capability operation | matching `ExecuteRuntimeOperation` owner result/receipt | sealed dispatch、operation、ExecutionKey/Fence、receipt hash |
| feasibility/admissibility/acquisition | matching owner concrete command/result | authority/focus、catalog revision/fence、request hash |
| operation/request recovery | matching owner reconciliation result | original allocation、logical/physical identity、expected fence |

Orchestrator private reducer把matching fact规范化为 `RuntimeBudgetConsumptionFact` 并与 authority transition原子CAS。
owner result若没有足以确认消费的 typed amount/identity，只能产生 `unknown`，不得解析 message、账单页面或 metrics 推测。
result mismatch、stale、duplicate或来自另一Run/policy的fact只能进入bounded diagnostic，不能消费或释放当前allocation。
对 provider request，`providerSubmitted=false` 的 exact LLM audit 是 release authority；`providerSubmitted=true` 确认
physical call，usage 缺失时 token allocations 保守进入 unknown；audit 缺失/不可信则整个 physical settlement 为 unknown。
请求字节数、response mode、reservation 或 transport error 文本均不能替代 submission fact。settlement 必须与对应
session/recovery/terminal transition 同一 aggregate CAS，不能先记账再迁移或先迁移再记账。

## Consumption And Duplicate Semantics

- confirmed provider usage 绑定 `LogicalRequestID + PhysicalCallID + usage hash`；duplicate result不重复扣减。
- candidate attempt 只由 SM-3 对已结算且 framing 为 one complete JSON object 的 document 创建，再执行 strict local
  schema/contract/semantic admission。incomplete/empty/invalid framing、transport recovery 与 provider terminal 均不消费
  candidate attempt；no-candidate framing 只消费 activation-sealed whole-document recovery，complete-object rejection 共用
  同一 attempt 0/1 上限。
- manifest-declared owner candidate-conformance 是已存在 attempt 内的 side-effect-free read/restart fence，不分配独立
  provider、capability、repair 或 recovery budget；`nonconformant` 只消费该 attempt 已有的唯一 correction slot，duplicate/restart
  复用 exact `LogicalRequestID + operation + manifest` fact 且零重复消费。
- capability consumption绑定 sealed dispatch、operation、ExecutionKey/Fence 和 receipt；duplicate receipt不重复扣减。
- outcome unknown 保留为 reserved/unknown，不能假定未消费，也不能无条件按 confirmed 重复扣减。
- accepted owner resource change、projection refresh、duplicate drive、stale diagnostic 和纯 CAS reload不消费业务执行预算。
- 同一 CWI reopen/repair 的消费随 aggregate持久化；process restart不重置计数。

## Exhaustion And Recoverable Wait

budget exhaustion 本身不创建 Decision/Approval。处理只允许：

1. remaining足以执行 exact transition：继续并原子持久化消费；
2. consumption暂时 unknown，且存在 owner reconciliation/recovery command、deadline和重新 drive触发源：进入
   bounded recoverable runtime wait；
3. limit已耗尽、recovery guard耗尽或无法证明安全继续：typed fail-closed terminal。

waiting record必须符合 [Recoverable Wait](recoverable-wait.md)，并绑定本合同的 exact allocation、dimension、policy revision
和remaining/unknown fact。它属于SM-2/3/4 aggregate事实，不新增SM-1 lifecycle state。

## Recovery And Restart

- fresh-process recovery从aggregate的budget sub-ledgers重建同一确定性view，不读取projection、metrics或provider文本。
- crash发生在external submission/effect之后、consumption commit之前时，必须先使用exact owner reconciliation/fence确定结果；
  不得直接再执行。
- duplicate/stale/reordered consumption fact只能幂等join或进入diagnostic。
- Resume沿用当前Run封存的policy和已消费事实。
- Restart是否获得新budget由fresh Workspace/Run policy明确决定；successor不继承predecessor aggregate计数，但lineage/audit
  必须能分别解释两次Run的预算。

reconciliation 先持久化 `RuntimeBudgetReconciliationRecord{Status=pending}` 和对应 recoverable wait/probe claim，再发送
owner-specific concrete command。matching result 与 allocation状态、consumption fact、wait迁移在一个aggregate CAS中提交。
crash后复用 `ReconciliationID + ProbeRequestHash`；禁止建立新logical consumption来探测旧消费。

## Projection

稳定只读对象为：

```text
RuntimeExecutionBudgetView
  WorkspaceID
  RunID
  PolicyRevision
  StateRevision
  Dimensions[]
    Dimension
    Unit
    Limit
    Confirmed
    Reserved
    Unknown
    Remaining
    Exhausted
  ActiveWaitID
  TerminalReasonCode
  ViewHash
```

`Confirmed` 是该 dimension 已确认 physical facts 的去重和；`Reserved` 不含 unknown；`Unknown` 单独显示；
`Remaining=max(0, Limit-Confirmed-Reserved-Unknown)`，因此 UI 不能把 unknown 当作可用余额。view按dimension canonical排序并绑定
aggregate `StateRevision`；projection不得提供“补余额”“清零消费”或直接恢复Run的写入口。

## Invariants

- 每项消费只有一个authoritative sub-ledger和logical identity；
- 汇总值必须从sub-ledger纯派生且满足`confirmed + remaining <= limit`，unknown单独显示；
- policy/allocation/consumption/reconciliation/view identity与hash在clone、persistence、reload和projection中保持稳定；
- allocation先于external call/effect；
- duplicate/restart不重复消费；
- unknown consumption不被解释为zero；
- budget、retry、repair、recovery和context capacity保持独立；
- exhaustion不能伪造成governance dependency；
- projection/metrics/provider billing页面不回写Runtime authority。

## Verification

验证见 [Core Runtime Verification](verification.md)，provider request identity见
[Runtime Request Provider Contract](../runtime-request-provider-contract.md)。
