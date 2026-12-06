# Kernel Module Boundaries

Status: normative

Type: module-architecture

Last Verified: 2026-12-06

## Purpose

本文定义 `kernel/orchestrator` 与 `kernel/governance` 等 Kernel Module 的闭环职责和跨 owner
边界（原 `kernel/system` 启动默认资源确保职责已并入 `application/workorchd` 启动引导）。Runtime 状态语义由 [Runtime Stage Contract](../00-core/runtime-stage-contract.md) 定义；组件内部结构、topic、
Command/Result 与私有 mutation route 由各组件 `readme.md` 和源码定义。

| Module | Closed responsibility | Must not |
| --- | --- | --- |
| Orchestrator | SM-2/SM-3/SM-4 Runtime convergence | own SM-1 or another resource lifecycle |
| Governance | Decision/Approval lifecycles, governance policy and AutoGovernanceTrace coordination | own Run/Result/Runtime state or dispatch Run drive |
| Workspace | candidate admission, Goal/DoD/Template, active slot and Workspace deletion coordination | choose SM-2/3/4 transitions or drive Runtime |

Kernel Module 使用同一 EventHub 与 owner-defined concrete contracts。使用 Hub 的逻辑留在各自 `biz/`；`module.go`
只做 framework lifecycle 接线，protocol adapter 不持有 Hub。Module 不取得 sibling owner repository、service、adapter
或可变资源句柄。Track B `*ReadView` 只向 `application/workorchd` 展示/投影层开放，严禁在 Kernel 与 Block 之间横向调用。

## Orchestrator Boundary

`internal/modules/kernel/orchestrator/biz/` 按并发与静默边界内聚组织：`owner.go` 仅保留轻量生命周期与 EventHub 订阅/读视图接线入口，`run_drive_gate.go` 隔离单飞驱逐槽，`lease_recovery_manager.go` 负责租约调度恢复，`workspace_deletion.go` 隔离两段静默围栏协调。

Orchestrator 是 SM-2、SM-3、SM-4 的唯一语义 owner，负责：

- authority/focus、semantic reconciliation、binding、evidence、assessment 与 terminal decision；
- request session、candidate evaluation、sealed dispatch 与 operation receipt transaction；
- bounded drive/recovery、governance wait 与 Result→Workspace→Run delivery ledger；其中
  `RuntimeTerminationRecord` 只是一项 SM-4 exact delivery handoff，不是 Run state。

所有外部 typed fact 必须先成为 Orchestrator 私有 internal event，再经唯一 transition coordinator 提交同一 aggregate
mutation。Run owner 只通过 concrete EventHub contract 提供 opaque Runtime record 的 expected-revision CAS；它不解释
Orchestrator aggregate。私有 internal event、reducer family 和 mutation route 不是公共 EventHub envelope。

Orchestrator 不拥有 SM-1、Workspace Definition/active slot、Result lifecycle、Decision/Approval 状态或 capability side
effect。SM-2 选择 canonical convergence state但不执行 operation；SM-3 只执行已经选择并密封的 transaction；SM-4
只从 persisted aggregate 再 drive 和投递，不从 projection/history 重建 authority。

prospective owner-fact probe 也不放宽该边界：SM-2 组合 File-authored hypothetical delta 与 Shell-authored nested
satisfaction observation，required-owner dependency catalog只进入 manifest freshness/CAS/seal，不进入 LLM selectable
surface。required owner catalog 发布 provider-safe typed mandatory-`all_of` clauses，并由 acquisition/manifest/C3 封存；一份
SM-3 semantic proposal 在 Definition declaration selector/candidate refs 与 current operation selector/owner constraints 的
交集中提交 1～8 个唯一 canonical `ProspectiveTargetRefs`。每个 clause 必须被覆盖且每个 target 必须有贡献，不接受
`one_of`/`any_of`、singular 字段或兼容 alias。File 对完整集合做无副作用 hypothetical manifest/path/capacity admission，
Shell 只基于 resulting manifest 判断 `would_satisfy`。mismatch 只走普通 document/schema correction，零 File/Shell probe；
owner fact 只验证 admitted proposal，SM-2 binding 才首次形成 authority。operation candidate 只引用该 binding，并按每个
target 的 exact-singleton `RequiredOperationSequence` 完整、有序提交；dispatch 只从 binding 派生 target。typed stale 走
bounded fact refresh 且不消耗 correction。`would_not_satisfy` 必须先持久化 full File+Shell composite，随后作为
published constraint 与 owner judgment 的 contradiction 直接形成
`prospective_satisfaction_contract_violated -> semantic_contract_failed`；不得生成 replacement target 或第二 provider request。
所有 SM-2/SM-3/SM-4 状态变化仍只能由 Orchestrator private internal event 提交；
File/Shell 不选择 correction/terminal，也不修改兄弟 owner 状态。

## Governance Boundary

Governance Module 直接拥有 `Decision`（Ticket、Resolution、Clarification、ContractChange）、`Approval`（Approval、ResolutionProposal）与自身 `AutoGovernanceTrace` 协调状态，并组合 Run、Workspace、Catalog（Memory）与 Orchestrator 的 typed facts 执行治理策略评估、自动解决、升级和阻塞。

- Decision、Approval 与 AutoGovernanceTrace 在同一 Governance owner 内分别维持独立的私有内部事件与状态机归约，互不越权修改对方模型。
- 策略评估与自动解决在 Governance 内部经由 owner-private scope/workspace 锁与独立状态机完成，不通过 EventHub 自发自收；Run、Workspace 与 Memory 跨 owner 读取仍通过 EventHub。
- Runtime continuation/terminal 仍由 Orchestrator 消费 owner resolution fact 后裁决；application 和 Governance 都不发送隐式 Resume。
- Runtime Definition clarification 不接受 Governance auto-resolution、普通 continue/fail 或 replan policy；Orchestrator 只负责 dedicated open dispatch，ticket 只能由 Run owner 已持久化的 replacement intent 经 Decision 专用合同收口。
- 无法满足策略或权限时必须升级或阻塞，不能用 process-local policy state 覆盖 persisted owner facts。
- 启动默认资源 ensure 由 `application/workorchd` 启动引导向 `blocks/catalog`、`kernel/workspace` 等 owner 发送同步 idempotent ensure 命令完成，不设置独立 `kernel/system` Module。

## Cross-Owner Handoffs

| Interaction | Contract boundary |
| --- | --- |
| Runtime aggregate read/CAS/inventory | Run owner `pkg/events`; payload opaque to Run |
| Workspace snapshot/activation/terminal release | Workspace owner concrete contracts |
| provider ceiling/request result | LLM owner factual Command/Result |
| File/Git/Shell/SSH/Web/MCP execution | corresponding capability-owner Command/Result |
| governance request/resolution | Decision or Approval owner contracts |
| Runtime Definition clarification | dedicated persisted Orchestrator dispatch and Decision/Run replacement-resolution contracts |
| formal terminal persistence | Result owner consumes sealed already-judged material |
| administrative terminal handoff | Orchestrator persists/retries exact `RuntimeTerminationRecord`; Result/Workspace/Run each acknowledge privately; only Run-private SM-1 event changes Run state |
| audit/projection observation | immutable notification only; never mutation authority |

Repeated notification、resolution、drive、ensure 或 delivery acknowledgement 必须保持 owner-local idempotency，不得重复
candidate attempt、side effect、evidence、Result、successor 或默认资源。

## Implementation Sources

- [Orchestrator implementation contract](../../internal/modules/kernel/orchestrator/readme.md)
- [Governance implementation contract](../../internal/modules/kernel/governance/readme.md)
- [Workspace implementation contract](../../internal/modules/kernel/workspace/readme.md)
- [Block Boundaries](block-boundaries.md)
- [Core Runtime Verification](../00-core/runtime/verification.md)
