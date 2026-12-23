# Runtime Orchestrator Module

Status: active

Type: kernel-module-implementation-contract

Last Verified: 2026-12-20

## 功能范围与边界

`kernel/orchestrator` 是 Runtime SM-2、SM-3、SM-4 的唯一 owner。它在一个 persisted Runtime aggregate 和一个 CAS 边界内
完成 authority/focus convergence、semantic proof、candidate transaction、sealed dispatch、receipt/evidence judgment、
governance continuation、bounded recovery 和 terminal delivery。它不拥有 Workspace、Run、Result、Decision、Approval 或
capability resource state。

| 状态机 | 本模块拥有 | 本模块不得 |
| --- | --- | --- |
| SM-1 Run lifecycle | 无；只消费 Run owner notification/ack | 创建 Run、选择 lifecycle target、持久化 Run terminal 或 successor |
| SM-2 authority/focus | focus、CWI、binding、prerequisite、evidence credit、assessment、repair、terminal decision | 调 provider、执行 capability effect、修改其它 owner state |
| SM-3 candidate/dispatch | request session、document admission、attempt 0/1、candidate proposal、owner conformance、feasibility transaction、sealed dispatch、receipt transaction | 选择 next action、绕过 seal、把 LLM/owner fact 当 transition command |
| SM-4 drive/recovery/delivery | bounded drive、singleflight、lease、budget settlement、startup recovery、Result→Workspace→Run delivery ack | 从 projection/Eventstream/text 重建 authority，或代写 SM-1 |

规范入口是 [`docs/00-core/runtime-stage-contract.md`](../../../../docs/00-core/runtime-stage-contract.md)。专题语义分别位于
[`state-machines.md`](../../../../docs/00-core/runtime/state-machines.md)、
[`semantic-convergence.md`](../../../../docs/00-core/runtime/semantic-convergence.md)、
[`candidate-and-dispatch.md`](../../../../docs/00-core/runtime/candidate-and-dispatch.md)、
[`execution-budget.md`](../../../../docs/00-core/runtime/execution-budget.md) 和
[`recoverable-wait.md`](../../../../docs/00-core/runtime/recoverable-wait.md)。本 README 只固定该规范在 Orchestrator 的 owner、
交互和可执行验收落点，不复制专题全文。

### 唯一规则与消费边界（基础约束）

同一事务、同一输入、同一规则只由所属 owner 接纳一次。内部消费者使用正式 typed 结果，不各自重建完整事实图来再次裁决。
纯转换保持原值；公共原件接纳、不同的前后像、跨 owner 来源/权限/幂等/fence/CAS 是各自不同责任。
Run 只负责生命周期及 opaque CAS；SM-2 决定范围、适用性、credit 与收敛；SM-3 封存请求/dispatch；
能力 owner 执行并保全唯一 receipt；Result 保存已判结论；三方 ACK 不能合并。恢复按原 executionKey/fence 查询，不能重复 effect。

| 规则 | 唯一实现与入口 | 消费者与输入变化 |
| --- | --- | --- |
| 新输入与 CAS 后像的共同结构、semantic/history/dispatch/receipt/预算/治理/终态规则 | `RuntimeStateRecord.validateInSourceSession`，由 owner image admission 调用 | 未接纳 struct 走 `AdmitRuntimeOwnerStateRecord`；后像绑定真实前像，仅新输入及变化依赖重新接纳 |
| 正式 owner 原件读取与恢复 | Run 物理存储完整性入口 + `ReadCommittedRuntimeOwnerStateRecord` | 检查 scope/revision、原件完整性和交付 ledger；不重新裁决历史业务，不将任意外部 struct 当正式结果 |
| 精确转换与独有 aggregate 关联 | `owner_state_record.go` 原值转换；`validateOwnerAggregateJoins` | 原件与转换逐值不等明确拒绝；独有 Definition、binding、repair、receipt-evidence joins 保留 |
| 事件前像 | private `ownerStateTransaction` | 从正式 owner 查询取得隔离原件；同次事件保留精确前像，后像验证不可改写原结果，Run CAS 原子核验并发 revision；未接纳 repository 输入仍走完整 admission |
| 证据适用性下一次读取 | owner 接纳/事件结果边界 `withOwnerReadProjection` | drive 消费 `EvidenceApplicabilityRead` 普通 detached 批量查询数据；新 revision/资源变更由 owner 重建，不重入全图校验 |
| semantic generation 范围及适用输入 | `semanticManifestIdentity` / `CompileRuntimeSemanticManifest` | drive 运输 owner 编译结果；seal 在当前前像绑定同一规则。未证明可拆分的 all-eligible 合取仍保留 |
| 原始业务证据与 effect | 原 capability owner receipt、SM-3 dispatch/executionKey/fence | 查询投影无执行/验收权；重复、响应丢失与恢复不得再次执行来证明原结果 |

没有独立生产用途的 combined raw applicability compiler 已撤出生产。测试中的旧完整 aggregate/conversion 路径只作独立对照，
不参与运行时裁决。新增规则先归属上述入口，禁止在 handler、adapter、drive 或 presenter 添加相同完整判断。
`AGENTS.md` 将此要求作为后续开发的基础约束；结构测试与非空固定输入回归共同防止恢复重复路径。

正式 semantic 变更与恢复使用 `CloneRaw` 保留 nil/empty、原正文及 segmented history；新输入的
`Normalized` 编译不作为旧结果复制。SM-4 只读 ledger 不复制或规范化历史。`AppendHistory` 检查新退役
generation 并保全原值，最终 ledger 在唯一 CAS 后像接纳；内部事务不先重跑一次完整历史校验。
catalog 的原始集合在 Facts 入口编译一次；正式后像只为新或改变的 exact catalog 重新判定 Definition
proof 参与关系，原义务改变时重新接纳整个受影响范围。当前声明 recipe 的完整覆盖仍检查完整 current
collection，不能用筛选后的新成员替代。原 catalog、receipt、evidence 及 semantic history 仍受不可改写门禁保护。
applicability observation 同样消费精确前像的原来源裁决，保留当前 revision、集合顺序/重复和 reconciliation
引用；新 observation 完整反查原 evidence/receipt，不把 hash 相同当接纳凭据。
receipt/evidence 关联只消费 scope、active/completed dispatch、receipt、evidence 和 processed-event fence。
无关 semantic 请求、当前 focus 或恢复元数据变化不重判原 receipt；这些来源实际变化时执行同一完整关联门禁。
精确投影只在本次调用内借用，所有 owner query/CAS 隔离及已提交原件不可改写规则不变。

推进签名只将实际参与该查询的 Facts 字段交给同一 normalizer，semantic ledger 只读借用。
无关 catalog、Definition、证据正文的复制不属于进展查询；签名本身不授予普通验证、assessment 或终态 credit。
semantic binding 的用途关联同样只规范化实际消费的 manifest Hash/ProofObligations，保留原义务排序与
逐项用途解析；完整 catalog 和 manifest 来源仍由唯一接纳入口校验。该投影既不改写原件，也不将
owner-fact acquisition、implementation 或 repair 的中间结果转为 Definition 终验 credit。

semantic 请求的 history、budget、work-context 投影消费同一正式 owner aggregate，不再分别调用完整
`RuntimeAggregate.Validate`。原件接纳与事件后像仍由唯一 owner gate 负责；投影保留当前请求 scope、
Definition/startup/seed、manifest、revision、限额及 exact intent/receipt 来源关联。损坏的外部原件仍须
在 `AdmitRuntimeOwnerStateRecord` 拒绝；不能将投影当作任意外部 struct 的准入入口。
SM-3 请求准备与 SM-4 正式结果消费受影响；provider 输入、C0-C5、冻结请求、权限预算、ordinary
validation/assessment 和三 ACK 不变。该收口不表示 input-revision 历史编译或终态消费的完整重验已经撤出。

适用性查询的 request 与原操作 read source 由同一次私有编译共同返回；owner 查询投影不再为同一来源连续编译两次。
request-only 消费者使用同一入口的请求部分；写入 observation 时仍真实重新读取 owner，并独立反查原来源与版本窗口。
当前 revision/generation 的 observation 成员先做精确筛选，再为该原 evidence 计算一次 hash；旧 stale 否决规则保持不变。
这些结果只在当前调用中流转，不保留跨事务成功状态，不授予 effect、readiness 或验收 credit。

跨 current/remaining/completed focus 的证据归属统一调用 proof 的 `EvidenceAppliesToAnyFocusWithLineage`。
本次纯查询只规范化一次共同 CWI ledger/适用性 observation，统一判定一次同 evidence 的 stale/historical-purpose 条件，
再逐 focus 规范化并按原始成员顺序执行原 current binding/equivalent lineage 规则；不把原始成员替换成规范化后的新集合。
原单成员与批量入口共用底层规则。共同字段仅在调用内使用，新 revision、下一事件、owner 写入与重载仍重新计算，
不保留完整 Facts PASS、不新增 authority 或 credit、不改变 SM-2/3/4 事务及 SM-1 生命周期。

assessment 原始输入与 adjudication 的唯一 validator 在同次 raw-canonical 比较时计算 detached 规范化结果，
通过后直接交给当前 derive/历史复核消费者；失败只返回错误及零值，不再次规范化同一正文。
原始规范性拒绝、首错顺序、来源/transaction/binding、依赖与 double-entry hash 规则保持；
该结果不跨调用持久化，owner 新前像与后像仍独立接纳，不替代普通验证、独立 assessment 或终态 ACK。

surface 编译从同一次 preparation 原始校验取得规范化正文，集合 duplicate/覆盖检查仍按原始顺序执行，
成功输出按唯一 normalizer 的顺序排序。私有校验只读借用原诊断；surface 输出边界恰好一次 detached 复制，
完整原诊断、source checks、native attestations、target constraint 与首错均保留，不重新规范化同一 preparation。
confirmed-repair lineage 先按原条件选择有序 repair dispatch；无候选直接返回不满足，不展开无关来源。
存在候选时仍完整核验预算、操作来源、review、confirmation、receipt/fence 及更晚普通验证，选择本身零 credit。

confirmed-repair aggregate 关联只投影实际读取的 accepted/rejected evidence 集合，再使用唯一 Facts normalizer 的
原集合规则；不为来源反查复制无关 Definition、assessment、catalog 或资源正文。同次 mandatory-commitment 批量
检查共用一份完整 rejected 集合，每个 dispatch 仍独立反查原 receipt、executionKey/fence、binding 与精确来源。
不逐条替代集合规范化，原排序、空 ID 排除、重复 ID first-wins 和首错顺序不变；这些是纯查询投影，不是原件
接纳成功或跨事务缓存。`repair_source_projection*_test.go` 冻结改前完整算法，对照真实封存 repair 正例、完整归档、
原文／正文篡改、重复顺序、缺项、错 scope、JSON 重载及全部 Facts 字段漂移，并核对返回值与原件隔离。
SM-2/3/4 仍使用原 owner joins 与事务；SM-1、资源预算、普通 validation/assessment、CWI credit 与三 ACK 不变。

### 已提交 assessment 权威结果的生命周期

SM-2 的 `AssessmentObserved` 私有迁移产生 `RuntimeAssessmentAdjudication`，与原 dispatch、
`RuntimeAssessmentFact` 和 double-entry hash 在同一 CAS 正式保存。SM-3 的原封存输入不变，
post-seal adjudication 不进入 dispatch authority hash。正式结果保留原义务、scope、版本和当时语义。

record admission、owner 查询／事件前像、后像、历史 acceptance 及冷恢复统一调用
`ValidateRuntimeAssessmentAdjudications` / `ValidateRuntimeAssessmentAdjudication` 消费正式结果。
这两个入口不接收完整 lineage/semantic 证明图或 compiler session，不重跑历史 classifier；只检查
raw 结构、Workspace/Run、原 Definition 来源、事务与 coverage 身份、双记账 hash、选中 evidence 的原文
hash/依赖/cutoff，以及 owner-fact 的原 catalog/selector 来源。完整原件、receipt/fence、来源链和集合
chronology 仍由各自唯一门禁核验；读取完整性不得重新解释历史 postcondition。
同一 CAS 的 owner-fact handoff 消费刚产生的正式结果及 exact preimage，不再次推导其 adjudication。

唯一 aggregate CAS 边界比较实际 owner 前像：已提交 assessment facts 及原 completed assessment dispatch
不可改写／删除；自算两份新 hash 不能替换旧裁决。新增结果只能关闭前像中的唯一 active assessment，
并保持原 sealed dispatch 全文；初始 aggregate 不得夹带历史 assessment。纯读取不能证明任意外部
struct 已被 owner 接纳，source/dispatch admission 与 CAS 边界不能被绕过。

新 owner 观察、依赖变化与新的合法事务只处理受影响的当前适用性。失效时撤销当前 credit、重开 CWI，
仍须 fresh 普通验证与新 assessment；旧裁决和 receipt 保留，不重执行 effect、不重置预算、不复活终态。
SM-2 保持 all-of 与当前 credit 权威；SM-3 保持原 dispatch/receipt；SM-4 消费／恢复／交付，SM-1 与三 ACK 不变。
没有新缓存、已校验标志、持久化字段、Profile 开关或兼容路径。

原完整历史 classifier 只在 test-only `runtime_assessment_committed_audit_test.go` 显式离线重放。
新结果生产仍在正式 SM-2 提交路径完整判断；输入来源／purpose／repair 的其它门禁不因本项自动退役。
新提交统一调用 `CompileRuntimeAssessmentEvaluation`。同一封存输入只选择一次证据并判断一次 proof、
owner-fact 缺项、verification policy 与 lineage；coverage、owner-fact-only 分流及 adjudication 消费同一
typed 产物。该产物只在本次 owner 提交调用内存在，不是持久化 PASS、缓存或第二 authority。
证据等级与独立来源策略共用 `RuntimeVerificationEvidencePolicySatisfied`；非 assessment 的 receipt closure
在其自身事务选择适用证据后消费同一策略实现。业务规则不得借合并过程放宽，Level 5 也不能由多个普通 receipt 拼成。

### 已提交历史行为与验收结果

`RuntimeHistoricalBehaviorCompletion` 在原完整 effect receipt/evidence CAS 首次形成；
`RuntimeHistoricalAcceptanceProof` 在原普通 assessment CAS 形成，消费前者的正式结果并完整判断本次尚未裁决的
独立验收。首次生产保留原 semantic、owner feasibility、receipt/fence、cutoff、原 all-of 检查与来源门禁。
读取、恢复与终态材料只消费已保存结果。`ValidateRuntimeHistoricalBehaviorCompletions` 仅接收 Facts 和
completed dispatch，核对 Definition 声明、绑定谱系、原 execution/evidence/hash 成员与 assessment 结果引用，
不接收完整 semantic/provider/recovery 图，不重新编译原业务结论。终态材料另查普通 consumer 的当前 proof 适用性。
旧历史行为与验收记录不可修改或删除；新增记录必须关闭真实 CAS 前像中的原 active dispatch，原 sealed input
不变，行为来源的 completed dispatch 也不可协调重写。旧完整重放在 test-only
`runtime_historical_committed_audit_test.go` 显式执行，不能作为常规读取前置步骤。
consumer 依赖失效时撤销前驱当前 credit，保留原行为及全部验收历史，只对受影响 consumer 进行 fresh 验证与新 assessment。
上述边界不合并普通验证／assessment／三 ACK，不声明公开 fullflow 或整个业务流已经通过验收。
回归落点为 `runtime_assessment_committed_result_test.go`、`assessment_committed_result_transition_test.go`，
以及既有 applicability/reopen、assessment CAS 失败／响应丢失、冷恢复与终态交付主链。

### Single-owner mutation contract

- 外部 concrete result、owner receipt、governance resolution 和 delivery acknowledgement 必须先映射为
  `RuntimeInternalEvent`。只有 `RuntimeController.ApplyInternalEvent` 可以分派 mutation；handler 为 package-private。
- private event 只允许 `Activation | Authority | Transaction | Delivery` 四个 concrete payload family，且 kind 与非空 payload
  一一对应。missing/wrong/multiple payload、scope/identity drift 在 aggregate load/CAS 前拒绝。
- 每个 private event 只有一个 primary SM 分类；若同 owner 的一次事实提交需要同时协调 SM-2/SM-3/SM-4 ledger，其完整写集必须
  留在一个 package-private transaction 内，并由一次 aggregate CAS 与 cross-machine fence 原子验收。不得把同一事实拆成多个
  EventHub ingress、多个 CAS 或由某个 sibling state machine 事后补写。
- `runtimeMutationKernel` 唯一持有 repository port 与 `RuntimeTransitionCoordinator`；authority、planning transaction、
  candidate dispatch、drive delivery component 只共享该 kernel，不持有 sibling、Hub 或第二份 aggregate。
- `RuntimeAggregate.Validate` 通过唯一 owner image admission 验证 SM-2、SM-3、SM-4 及 cross-machine fence。所有合法变化经一次 semantic CAS；
  projection、timer、adapter 和 shared contract package都不能直接写 aggregate。
  private transition 完成写集后直接提交同一 aggregate 时，由 `RuntimeTransitionCoordinator.Commit` 统一执行完整校验，
  不在无中间变更的相邻调用处重复验证；revision fence、普通 repository Save 与 fresh-load 的原始校验仍保留。
- 正式事件在首次 Load 取得独立前像，完成写集后在同一 `RuntimeTransitionCoordinator.Commit` 接纳后像，
  检查原结果不可改写与本次迁移不变量，最后由 Run owner 的真实 CAS 裁决并发；不为 Commit 再读取整份 Run。
  正式读取/恢复消费 Run 返回的原件，只核对当前身份、引用与交付账本。未接纳快照和显式离线审计仍完整接纳，
  不把调用方 completed/hash 当作已提交。独立 coordinator 的前像读取不用于生产事件间共享状态。
  `runtime_owner_integrity_test.go` 和 `runtime_owner_state_transaction_owner_test.go` 覆盖真实 owner 的原件损坏、
  CAS前中断、CAS后响应丢失、独立重建和 duplicate；原版本边、权限预算和四机边界不变。
- 纯校验只可在同一次调用内复用本地规范化值：SM-2 binding hash 保持原字段、顺序和完整内容重算；SM-3 session
  可把本次完整 raw-canonical/source/hash 校验得到的 detached manifest 交给私有 wire compiler，不能仅凭调用者 hash
  推断成功。semantic assessment 前像重建可将同一 generation 完整校验所得的私有 manifest 产物复用于逐批 binding compiler，
  每批 document、request identity 与 owner feasibility 仍完整反证；公开 compiler 每次重新校验，
  `runtime_semantic_binding_validation_reuse_test.go` 固定产物一致性、逐批拒绝和输入不变边界。
  binding compiler 只读本次完整校验建立的 coverage/obligation 索引，仅为当前批次构造 detached source；私有 focus compiler 消费同一 validated manifest，不再次规范化整个 generation。document、proof obligation、owner feasibility 与 reconciliation 的完整校验保留，公开入口和后续调用仍重新验证；`runtime_semantic_binding_indexed_reference_test.go` 保留旧 compiler 路径，固定完整产物、拒绝原因、返回隔离与重载等价。
  私有 focus compiler 在一次调用内仅完整规范化 source 一次，复用于 proof/selector 与最终 focus 投影；
  返回的 focus/binding 仍逐项分离，document、owner facts、binding 与 reconciliation 校验和首个错误顺序不变。
  `runtime_semantic_focus_source_reuse_test.go` 复用独立旧 compiler 对照 definition/repair/多批/独立 proof 的完整产物、原值、fuzz 及分配；
  既有 raw/owner 反例与重载合同继续适用，不新增跨调用缓存或改变 SM-1～SM-4 和预算。
  accepted batch adapter 使用 `CompileRuntimeSemanticAcceptedBatchBindings`，在合同包内同次复用完整 manifest 校验产物，
  仍校验原始 batch identity/cardinality/hash、精确 accepted document 及完整 owner facts；
  proof-batch binding compiler 复用本次完整 document 校验中已执行的 obligation gate，不对未变正文重复整份校验；
  原 source proof、owner feasibility、input review 与 reconciliation 门禁保留，其它 step 仍走既有路径。
  `runtime_semantic_document_binding_reuse_test.go` 固定独立旧 compiler 产物／拒绝等价、逐身份反例及 fuzz；不增加跨调用缓存。
  `runtime_semantic_accepted_batch_binding_test.go` 固定产物等价、协调篡改拒绝及可重复成本对比。
  assessment-purpose 的 archived batch owner-result 校验复用本代同次完整 manifest 校验产物；batch、document、result identity 与完整 owner feasibility 仍逐项反证，公开入口仍重新验证。
  `runtime_assessment_result_validation_reuse_test.go` 对照公开 result validator 固定接受／拒绝等价、原始 ledger 字节不变和返回副本隔离。
  公开 manifest、wire、session 与 fresh-load 入口每次仍完整反证，不持久化成功凭据、不增加 caller 已校验标志。
  accepted candidate lineage 在同次完整 raw-source/hash 校验后保留私有 detached manifest，candidate admission 仍逐候选
  完整执行，再复用本次 manifest 派生 target/recipe 投影；attempt 与 dispatch 两侧身份、内容和 hash 仍独立反证。
  `runtime_candidate_lineage_validation_reuse_test.go` 固定私有产物深拷贝、公开拒绝等价及后续调用重新验证。
  accepted lineage 同次复用完整校验的 detached manifest，不再次 Clone session manifest 或重验未变 binding；
  raw-canonical candidate manifest 门禁在完整正文比较后复用已规范化产物计算 hash，公开 hash 入口仍完整规范化；
  input-protection、repair、value-rule、target binding、coverage projection 和 working commitment 门禁及首个错误顺序不变。
  `runtime_candidate_manifest_hash_reuse_test.go` 对照原规范化后再调用公开 hash 的路径，固定嵌套 recipe/variant、
  重复/空集/原 bytes、hash 篡改、reload、detached 返回与实际 fuzz；仅减少重复复制，不跨调用缓存或改变 SM/预算。
  candidate manifest hash 的一次编码使用既有短字段缓冲 writer，仍保留原 SHA256、big-endian 长度、cardinality 和完整正文；
  原无缓冲 writer 对照覆盖完整 manifest、120/121-byte 边界、长字段、fuzz 与分配，不改变 hash/wire identity。
  attempt 与 dispatch 两侧仍独立规范化、比较完整 binding 正文与 snapshot hash，不以自洽 hash 代替来源反证。
  proof/binding Clone 复用自身 Normalized 的 detached 产物，保持既有 nil/empty 语义；
  `runtime_coverage_proof_clone_reuse_test.go` 对照旧实现验证原值、嵌套隔离、重载与分配成本。
  effect scope 和 operation variant 集合的 canonical 快路径仍返回 detached 副本，保持旧排序、去重及 nil/empty 表示；
  `runtime_proof_canonical_collections_test.go` 用独立 reference 与 fuzz 校验非规范输入和返回隔离。
  CWI ID 集合的 canonical 快路径仅复制原 typed 集合，非规范输入仍走原 string 集合转换与去重排序；
  `runtime_coverage_ids_canonical_test.go` 对照独立原算法固定 Unicode/任意 bytes、空集、重复、原值、重载、隔离、fuzz 与分配，
  不改变原规范化/hash identity、raw 门禁或 SM-1～SM-4 转换和预算。
  hash 字符串编码合并同次长度前缀与正文写入，不改变 big-endian 长度、集合 cardinality 或任意原始 bytes；
  `runtime_hash_string_encoding_test.go` 固定无效 UTF-8、NUL、长原文与重复 hash，并以 fuzz 对照旧编码。
  原始 source-obligation check ref 与 validation-proof requirement hash 使用同一次编码私有缓冲，保留原规范化、
  SHA256、字段次序、长度前缀、集合 cardinality 与完整原文；不缓存任何来源或成功凭据。
  `runtime_obligation_buffered_hash_test.go` 对照旧无缓冲编码覆盖短字段阈值、长字段、任意 bytes、重载、fuzz 与分配，
  不改变 SM-1～SM-4、验收、预算、CAS 或 availability。
  canonical authority/catalog 与 coverage binding 的 hash writer 使用单次编码私有短字段缓冲，长字段仍完整写入；
  不跨调用共享、缓存输入或改动任何 SM-1～SM-4 transition。`runtime_hash_writer_test.go` 对照旧完整编码，
  固定边界、长短交替、Write/Sum/Reset、并行独立实例、fuzz 与分配成本，所有 raw/hash 门禁保持原样。
  超过 8 KiB 的长字段使用同次私有 4 KiB scratch 分块编码完整原 bytes，不按字段分配整个输出；
  原 big-endian 长度、字段次序、cardinality、短／中字段路径与 SHA256 保持不变，scratch 不跨 hash 调用共享。
  `runtime_hash_long_field_test.go` 保留旧完整分配 writer，以阈值／块边界、非法 UTF-8、NUL、长短交替、
  Write/Sum/Reset、fuzz 与分配对照固定身份；这不是截断、诊断改写或校验成功缓存，不改变四机或预算。
  executable operation contract revision 只标识本 binary 的编译期静态库存，在 descriptor init 完成后按原完整编码计算一次；
  persisted revision 每次仍独立比较并返回 exact mismatch，不缓存 Run、manifest、raw/hash 或 aggregate 校验成功。
  `runtime_operation_contract_revision_reference_test.go` 保全原完整编码；
  `runtime_operation_contract_revision_static_test.go` 固定并发身份、公开库存副本隔离、后续 persisted 漂移拒绝与分配对照。
  owner variant／convergence 的纯存在性查询从公开编译期 operation 合同派生本 binary 私有 variant ID 表，
  不再为 known／has-variants／contains 查询构造完整参数、value rules 与约束；公开合同仍每次返回独立值，
  owner、target policy、selector、constraint 和 acquisition 门禁仍逐项完整执行。
  `runtime_operation_variant_identity_test.go` 保留两个旧完整 validator，以全部 descriptor/variant、非规范 kind、
  任意 bytes、公开副本修改、并发、后续漂移、fuzz 与分配固定等价；不缓存运行数据或校验成功，SM-1～SM-4 转换不变。
  assessment purpose 前像在一次 ledger 遍历内使用同一 private semantic validation session；历史 generation 仍完整校验，
  manifest/catalog 仅在 exact raw 相等时复用本次产物，batch、document、owner feasibility 与唯一 binding 前像仍独立反证。
  `runtime_assessment_preimage_session_reference_test.go` 保留原逐代独立校验路径；
  `runtime_assessment_preimage_session_test.go` 固定完整前像、原 bytes、同 hash raw 篡改、后续调用、重载、隔离、fuzz 与分配。
  同次前像 document 索引保留既有完整 Normalized 表示，不在索引时再 Clone 未变 proposals；
  私有 binding compiler 已规范化的 focus 只读消费，返回前像仍分别复制 binding、obligation、document 和 owner catalogs。
  `runtime_assessment_preimage_copy_reuse_test.go` 与原逐代路径对照非规范输入、完整产物/首个错误、raw/重载、隔离、fuzz 和分配；
  active ledger 的原 Clone 语义、全部 manifest/batch/document/owner 门禁及 SM-1～SM-4/预算保持不变。
  assessment focus 的义务查找先按 exact CWI 比较，再仅复制匹配条目；仍扫描完整集合并拒绝重复/缺失义务，
  不省略 enclosing manifest raw/hash 校验。`runtime_assessment_matched_obligation_test.go` 保留逐条先复制的原算法，
  对照完整产物、首个错误、无关原始正文和 detached nested 返回值，并验证减少无关复制；SM-1～SM-4 与预算不变。
  同次完整 manifest 校验产物可保存已成功反证的 exact raw semantic document；首次成功时才复制 manifest/document 原值，
  再次使用前分别比较完整 manifest 与原始 document，不按 hash 或规范化后正文命中。失败不缓存，公开入口及后续调用
  仍重新完整校验；batch、owner feasibility、input review、binding 和 reconciliation 门禁不省略。
  `runtime_semantic_document_session_test.go` 对照禁用 session 的原完整 document 路径，固定首个错误、原值/重载/后续 mutation、
  detached 前像、compiler 完整产物与 owner-fact 反例、fuzz 和包含首次校验成本的分配对照；不改变 SM-1～SM-4 转换或预算。
  semantic proof compiler 的 raw owner catalog 集合门禁保持完整，仅复用本次 detached 目录索引解析 prospective all-of 约束，
  不重复校验未变的整份目录；公开 resolver 仍完整校验，每次 compiler 调用重新反证 raw、重复 owner/surface、hash 和 exact requirement。
  `runtime_semantic_proof_catalog_reuse_test.go` 固定公开／私有 resolver 等价、完整产物、原值、重载及后续调用拒绝。
  proof catalog 索引直接复用本次逐条完整校验返回的 detached 规范化值；prerequisite 重复仍逐条检查，owner 重复仍在
  全部条目校验后检查，不提前返回而改变首个错误。排序、空集合、嵌套 proof/snapshot 和公开 compiler 门禁保持不变。
  `runtime_semantic_proof_catalog_values_test.go` 对照原集合门禁后独立规范化路径，核验完整产物、混合反例错误顺序、
  raw/重载/输入保全、返回隔离、后续变化、fuzz 与完整校验分配；不改变 SM-1～SM-4 转换、预算或 availability。
  semantic owner catalog 校验直接复用同次完整 raw／嵌套 proof／snapshot 校验产生的 detached 规范化目录，
  不再次规范化未变的整份目录；重复 prerequisite／owner 门禁保留，公开 `Validate` 与后续调用仍完整重验。
  `runtime_owner_catalog_validation_reuse_test.go` 与独立旧 validator 固定产物、完整拒绝原因、原值、重载、隔离、fuzz 和分配成本。
  semantic work 与 owner catalogs 在同一次 semantic session 内只对 exact raw 相等的成功前像复用完整校验产物；
  原始前像复制隔离，不以 snapshot/hash 相等推断成功。work 的原 prerequisite 重复顺序、canonical 前像和排除集合仍完整反证；
  公开入口及后续调用重新验证，`runtime_semantic_work_validation_reuse_test.go` 保留独立旧门禁和 raw alias 反例。
  work/purpose compiler 与 aggregate 的逐历史用途重编共用同次私有 semantic session；完整 owner catalog 的逐项与
  prerequisite 门禁仍先于集合-wide owner duplicate，不借用另一 validator 的首错顺序。
  scope compiler 仅在完整 raw seed/focus/Profile 或完整 scope source 精确相等时复用本次成功来源门禁；
  manifest、request、原 CWI/policy、逐轮 receipt 与历史 source join 仍分别反证，公开入口及后续调用重新完整校验。
  `runtime_work_compiler_reference_test.go`、`runtime_work_scope_compiler_reference_test.go` 与原 state/ledger oracle
  固定完整产物、首个错误、原 bytes、source/return 隔离、重载、同 hash raw mutation、fuzz 和包含首次校验的成本。
  此私有只读复用不改变 SM-2/SM-3 acceptance、SM-1/SM-4 转换、预算、CAS、恢复权威或 availability。
  工作 round／binding／semantic-purpose／receipt-set 的 JSON hash 保留原 `Marshal` 表示和 SHA256，
  仅让本次编码缓冲直接进入私有 digest，不再复制完整 JSON 输出；只扣除 `Encoder` 添加的最后一个换行，
  任意分块及正文内原换行均完整保留。失败仍返回原空 hash，不缓存对象或成功凭据。
  `runtime_json_value_hash_test.go` 对照旧完整编码，固定原文字节、nil/empty、错误、长字段、分块写入、
  原公开 work 归档／重载、fuzz、隔离与分配；不改变四机、预算、wire 身份或 availability。
  semantic ledger 的 current／历史 generation 对完整 exact raw Definition seed 使用同次成功前像；
  第一次仍执行原全 gate，成功前像独立 raw clone，hash 相同但正文变化、nil/empty 或嵌套来源漂移不能命中。
  generation、manifest、batch、document、owner feasibility 及完整 ledger 门禁仍按原次序执行，公开入口重新反证；
  `runtime_semantic_seed_session_reference_test.go` 保留原完整 ledger/generation 路径，直接 seed oracle、公开归档
  对照、重载／后续变化、fuzz、隔离与包含第一次校验的 benchmark 固定原语义。此复用不改变四机、预算或 availability。
  同次完整 manifest 已验 work 时，proof-set／feasibility consumer 仅复用该 work 门禁产物；每项 proposal、owner、target、
  evidence/effect、原 declaration 和 exclusion 仍逐项核验。未验证的入口仍执行完整 work validator；原门禁 oracle、重载、
  后续变更和 fuzz 反证该复用不改 acceptance、预算或 SM 转换。
  Goal execution seed 在同次完整映射门禁后逐 CWI 编译原文与规则，不为每项重验未变的整份映射；公开 compiler 与
  后续调用仍完整反证，空 inventory／空项的旧行为和首个错误顺序不变。
  `runtime_goal_execution_seed_reuse_test.go` 对照原逐项公开 compiler，固定原值、重载、后续 source/rule 漂移、
  detached 结果、混合错误、fuzz 与完整校验分配成本；不提供 caller 已校验标志或跨调用缓存。
  source evidence policy 的纯编译先按原 trim 后的 exact/wildcard predicate 投影 Profile ID 与全部匹配声明，再执行
  原规范化、稳定排序和完整 merge 门禁；不复制随后丢弃的无关 Profile 图，不减少完整 Profile admission。
  `runtime_source_policy_projection_test.go` 保留旧全 Profile 编译 oracle，固定完整产物、duplicate／wildcard／additional、
  raw bytes、首个错误、重载、后续漂移、fuzz 与分配；不新增 authority、成功缓存或 SM-1～SM-4 转换。
  Run-owner record 与 aggregate 的纯转换仅复用已经分离的字段图，其余原 Definition/Facts/Decision、attempt、
  governance 和诊断以原 raw Clone 独立复制；语义 ledger 的比较规范化只在独立输入副本上运行。
  dispatch candidate 采用 raw detached Clone，目录 MCP 嵌套集合在规范化投影中同样隔离；不洗掉非法原文。
  `runtime_state_conversion_reference_test.go` 保留原四个转换路径，
  `runtime_state_conversion_reuse_test.go` 固定完整逐字段产物、nil/empty、原 bytes、全图 storage 隔离、
  首个 aggregate 错误、重载、fuzz 与分配；Load 的共同规则及 aggregate 独有 joins 和 Save/CAS 边界完整保留，四机和预算不变。
  catalog 内逐项完整校验后产生的 detached surface 仅按原 ID 稳定排序再复用，不在整 catalog 规范化时重复深拷贝；
  raw input-review、重复 surface、owner/revision、recipe 与 snapshot 门禁及其拒绝顺序不变。
  `runtime_owner_catalog_surface_reuse_test.go` 固定 ready/preparation 多 surface 排序、嵌套隔离、V2 原读取前像、
  后续变更重新拒绝、重载、nested fuzz 与分配对照；不新增成功缓存或改变 SM-1～SM-4 转换。
  validation surface 在同次完整 raw proof-binding/preparation 校验后，仅继续反证跨 surface recipe、native-check、
  readiness/applicability 与 constraint 身份，不再次调用未变 proof 的完整 validator；公开 surface 入口及后续调用仍重验。
  `runtime_validation_surface_reference_test.go` 保留修改前完整旧校验；
  `runtime_validation_surface_single_pass_test.go` 固定接受／拒绝顺序、原 bytes、V2 input-review、重复／交叉身份、
  JSON 重载、fuzz 与逐分配对照。此复用不改变任何 SM transition、预算或 current applicability。
  surface 在逐项完整 proof 校验之后的 duplicate 查询只投影 trim 后的 requirement hash／CWI identity，
  不为这两个字段再次深拷贝整份 binding／preparation 与原诊断；后续 surface 正文规范化和全部身份门禁保持不变。
  `runtime_validation_surface_identity_projection_test.go` 对照旧完整 validator 固定 multi-preparation、raw trim、
  duplicate、完整 proof 失败优先顺序、owner 漂移、JSON 重载、后续篡改与分配；nested fuzz 继续走独立旧路径。
  此纯读取不提供已校验标志、缓存或新 SM-1～SM-4 转换。
  proof binding／preparation 集合自身仍按原次序逐项完整 Validate，再只读 trim 后的 requirement hash／CWI 做 duplicate 查询；
  不为身份集合再次规范化整份 proof、input review 或原诊断。`runtime_validation_proof_collection_identity_test.go`
  保留两个旧完整集合 validator，并供旧 surface oracle 使用，固定 nil/empty、raw trim、完整正文失败与 duplicate 的先后、
  后续篡改、JSON 重载、任意 bytes、fuzz 和分配对照；不改变任何机器转换、proof 门禁或持久化权威。
  preparation 的纯 Validate 只读原 `OriginalDiagnostic`，由诊断自身完整 Validate 构造比较副本，
  不先 raw-clone 随后丢弃；公开 preparation `Normalized`／`Clone` 仍返回 detached raw 诊断，
  owner／catalog revision 比较仍使用原诊断字段，不 trim 放宽。`runtime_validation_preparation_diagnostic_read_test.go`
  保留独立旧完整 validator 并接入集合／surface oracle，固定原值、公开 Clone 隔离、原安全／identity 拒绝顺序、
  后续变化、任意 bytes、fuzz 与分配；此纯只读路径不改变 SM-1～SM-4 转换、原诊断保存或 proof authority。
  assessment authority hash 保持原 Normalized、JSON 和域前缀编码，复用同次 marshal 缓冲，不增加跨调用缓存；
  `runtime_assessment_authority_hash_test.go` 以旧编码 reference、JSON 重载、fuzz 和分配对照固定等价边界。
  lineage rule hash 同样保持原完整 JSON／域前缀编码，只在 marshal 缓冲有余量时复用；容量不足仍走原编码路径，
  不缓存规则或校验结果。`runtime_lineage_rule_hash_encoding_test.go` 固定逐字段变动、非法原 bytes、重载、fuzz 与分配对照。
  原诊断的比较副本只对 `FieldViolations` 执行一次原有规范化，不先 raw-clone 再重复复制随后丢弃的有序集合；
  `CloneOriginal`、原诊断保存与 exact feedback hash 仍保全原 bytes、顺序、multiplicity 及 nil/empty，完整安全与身份门禁不变。
  `runtime_feedback_field_normalization_test.go` 对照旧完整规范化路径固定长原文、非法 bytes、所有嵌套副本隔离、
  原 hash、JSON 重载、后续变化、fuzz 和分配；这不是诊断脱敏或成功缓存，不改变 SM-1～SM-4 转换或权威。
  semantic planning transaction 完成 after-image 后直接交唯一 coordinator 执行完整 aggregate、独立前像及 revision 门禁，
  不在紧邻 Commit 前重复同一未变 aggregate 校验；原 ledger 门禁仍保留。
  `biz/runtime/semantic_planning_transaction_gate_test.go` 固定非法 ledger／after-image／前像、stale、保存失败和无变化事务。
  current/history validation catalog 的完整合取在同一次纯调用中仅复用已成功验证且 detached raw 完全相等的
  Definition requirements；所有 raw catalog、exact participation、原错误次序和标签仍完整校验。
  `runtime_validation_catalog_history_test.go` 对照独立完整门禁固定 raw/hash 漂移、首错、alias、重载、后续调用、
  只读归档、fuzz 与分配；不导出成功标志或前像，不改变 SM-1～SM-4 转换、Load、CAS、预算或 availability。
  semantic-rebinding projection 门禁先按原 reopen state／最后 lineage reason 判断是否适用，无需重绑时不复制无关 focus/binding；
  需要重绑时仍完整走原 Definition seed 投影比较，其它 aggregate 门禁不变。
  `biz/runtime/semantic_rebinding_projection_applicability_test.go` 以原完整路径固定接受／拒绝原因、原值及分配等价。
  预算 dimension 的纯查询按原顺序读取逐项规范化的标量，保留完整 policy 稳定排序后的首个同 dimension 匹配，
  不为返回一个值复制／排序整份 policy，也不 trim 调用者的查询 identity。allocation 校验的 policy revision
  比较只规范化该标量，不构造无关的完整 policy 副本。公开 policy Clone、完整 Validate／hash、
  allocation／consumption／unknown／exhaustion 门禁不变；`runtime_budget_dimension_projection_test.go` 以旧完整投影及
  allocation validator 固定 duplicate/raw/非法值、完整错误顺序、原输入、JSON 重载、后续漂移、fuzz 和分配，
  此查询不是预算批准或成功缓存。
  allocation／consumption／reconciliation 的 ID/hash 与 budget view hash 复用每次编码私有的短字段缓冲，
  长字段仍完整编码原 bytes；规范化、原长度前缀、字段次序、十进制／布尔表示、view 的原 dimension 顺序均不变。
  `runtime_budget_buffered_hash_test.go` 以独立旧非缓冲编码固定逐字段、边界整数、非法 bytes、长正文、nil/empty、
  原输入、完整 ledger 重载与后续篡改、fuzz 和分配；不保存 hash/校验成功缓存，也不改预算上限或 unknown 责任。
  opaque `RuntimeStateRecord.Validate` 的 Definition/facts revision 比较只 trim 两个标量，不为身份读取
  规范化无关的完整 Definition、catalog、proof 或诊断。前面的完整 raw facts、semantic、Definition 等门禁和错误顺序不变；
  `runtime_state_revision_projection_test.go` 对照旧完整规范化，固定原 bytes、重载、fuzz 和零分配投影，
  `biz/runtime/state_revision_projection_test.go` 从合法初始化记录固定 trim、mismatch、前置正文拒绝、重载与后续漂移。
  此纯读取不提供成功凭据、不改变 SM-1～SM-4 转换、CAS、持久化或恢复权威。
  target-parameter declaration 校验只读从同一编译期 operation 合同派生的私有参数／variant 冲突规则，
  不为规则查询构造完整 value rules、描述或 candidate constraints。公开 operation 合同仍返回独立值；原 owner/kind、
  singleton target、optional string、variant conflict/discriminator、inventory bound、exact preimage 与拒绝次序完整保留。
  `runtime_target_parameter_static_contract_test.go` 保留旧完整 validator 并接入旧 catalog oracle，固定全库存、
  raw 表示、反例、原值、JSON 重载、公开副本污染、并发、fuzz 和分配；不缓存 owner facts/preimage/校验成功，
  此静态查询不改变 SM-1～SM-4 转换、sealed target authority、持久化、预算或恢复规则。
  independent-binding 谓词只投影原规范化后声明的存在性，不复制无关 focus binding、proof 或诊断；
  空白 metric/artifact 与缺失 owner/fact/operation identity 的条目仍按原规范化丢弃，非空非法声明不在谓词中静默过滤。
  完整 focus declaration 的 verification、owner requirement、convergence、单 CWI 与 wildcard 门禁及拒绝顺序保留。
  `runtime_independent_binding_predicate_test.go` 对照旧完整规范化谓词与声明 validator，固定原输入、nil/empty、
  非法声明、公开副本隔离、JSON 重载、后续变化、fuzz 和零分配；此纯查询不授 credit、不缓存校验成功，
  不改变 SM-1～SM-4 转换、持久化、预算或恢复权威。
  binding 的 `EvidenceKinds` 仅从原 proof 投影 kind 集合，保留 trim、空白丢弃、排序去重及 detached 返回，
  不复制无关的完整 proof、target、lineage 或 policy；此查询不校验或授予 proof，完整 binding/raw/hash 门禁保留。
  `runtime_binding_evidence_kinds_projection_test.go` 对照旧完整规范化路径，固定 nil/empty、非法 bytes、重复声明、
  原输入、返回隔离、JSON 重载、后续变化、完整拒绝、fuzz 与分配；SM-1～SM-4 转换和恢复权威不变。
  focus evidence declaration 门禁只规范化实际消费的 focus ID、CWI 集合、declaration 与 owner/convergence 声明，
  verification policy 仍由自身完整 Validate 规范化校验；不复制该门禁未读取的 binding、proof、target 或诊断。
  `runtime_focus_declaration_projection_test.go` 与原完整 validator 固定接受／拒绝、字段空白、重复 CWI、原输入、
  JSON 重载、后续变化、完整 raw proof/hash 拒绝优先、fuzz 与分配；不删除任何声明门禁或改变 SM-1～SM-4 权威。
  binding-focus 校验复用同次 `focus.Normalized` 已建立的 detached binding 集合，不再次规范化未变集合；
  原 raw binding/proof/hash、重复 ID 及后续逐 binding 完整 Validate、focus/revision/policy/kind/target/CWI 门禁全部保留。
  `runtime_binding_focus_normalization_reuse_test.go` 保留独立旧完整 validator 并接入旧 semantic compiler oracle，
  固定接受／拒绝顺序、原输入、重载、后续篡改、fuzz 与分配；不提供已校验凭据或跨调用缓存，不改变四机权威。
  proof 集合仍逐项 Clone／规范化、丢弃空 kind 并返回 detached 完整正文，只以按索引的 typed stable sort 替代反射排序；
  二项集合仅在后项 kind 严格小于前项时交换，相同 kind 的原相对顺序和重复项全部保留，完整 raw proof/duplicate/hash 门禁不变。
  `runtime_proof_typed_stable_sort_test.go` 对照旧 `sort.SliceStable` 路径固定任意 kind、长集合、nil/empty、
  嵌套隔离、重载、后续变化、重复原权威拒绝、fuzz 与分配；不改变 SM-1～SM-4 转换或持久化表示。
  native check attestation 同样只替换反射稳定排序，原逐项规范化、空 RequiredCheckRef 丢弃、三字段排序键及同键原顺序保留；
  supplemental check 与 execution stages hash 不参与排序、不被改写，返回集合仍 detached，完整重复／协议门禁不变。
  `runtime_attestation_typed_stable_sort_test.go` 对照旧完整排序固定多键、重复、原值、Clone 隔离、重载、后续变化、
  fuzz 与分配；不改 SM-1～SM-4 转换、native proof 或持久化权威。
  aggregate 完整门禁内只生成一次 detached active/completed dispatch 原值投影，并交各私有阶段只读复用；
  SM-2、SM-3、operation recovery、receipt/governance 与 cross-machine 校验及原拒绝顺序仍全部执行。
  accepted-candidate 精确匹配复用同一投影，不从 dispatch 回填独立 admission 前像；公开后续 Validate 与 Coordinator
  after-image／独立前像／revision fence 仍重验，不保存成功凭据或跨调用缓存。
  `biz/runtime/aggregate_dispatch_projection_reference_test.go` 保留原完整调用次序及各阶段重复投影；
  `biz/runtime/aggregate_dispatch_projection_reuse_test.go` 固定完整拒绝、原值、投影隔离、重载、后续篡改、CAS、fuzz 与分配，
  不改变 SM-1～SM-4 转换、持久化、预算或恢复权威。
  accepted-attempt/dispatch 的纯 matcher 先排除原完整 matcher 最终也会返回 false 的非同一精确身份；
  身份相同不授信，target、binding、recipe、work/repair commitment 与最终 dispatch authority hash 门禁仍完整逐次执行。
  `runtime_admission_identity_prefilter_test.go` 保留原完整 matcher，固定有效配对、raw/duplicate/hash 反例、
  原输入、JSON 重载、后续变化、fuzz 与无关配对零分配；不改变 aggregate 门禁、四机转换或公开 availability。
  missing-owner-fact 查询复用同次完整规范化已生成的 detached catalog，不按每条 requirement 再复制整份 catalog；
  shared surface observation、ready/direct/published/exact requirement 语义和 missing 集合顺序保留，查询不替代完整 proof 校验。
  `runtime_missing_owner_fact_catalog_reuse_test.go` 以旧完整查询及独立 classifier 固定原值、非法声明、重复、nil/empty、
  重载、后续变化、完整 owner 门禁、fuzz 与分配；不改变 SM-1～SM-4 转换、credit、预算、持久化或恢复权威。
  这些纯校验成本收口不改变 SM-1～SM-4 转换、预算、保存或恢复权威，也不证明累计整包已通过。
  current focus 的 target-selection 纯投影只规范化实际返回的 selection，并按原 trim／首个同 ID prerequisite
  语义比较 Kind／Scope／FocusID，不复制无关 Definition、证据、catalog 或 coverage。原完整 aggregate/raw/hash
  校验不变，不增加已校验标志或跨调用缓存；`biz/internal/grounding/target_projection_reference_test.go`
  以旧完整 Facts.Normalized 路径固定 duplicate／stale／raw 表示、原值、返回隔离、重载、fuzz 与分配对照。
  此纯值投影参与既有 SM-2 authority 与 SM-3 admission，SM-1／SM-4 的转换和恢复规则不变。
  semantic manifest／proposal／document hash 复用同次 `runtimeHashWriter` 短字段缓冲，仍保持原完整长度前缀、
  字段顺序、集合 cardinality、长原文和 nested input-review/target/obligation 编码；规范化与完整校验不变。
  `runtime_semantic_buffered_hash_test.go` 使用原非缓冲 hash 路径固定原 bytes、有效 sealed ledger 重载、
  fuzz 和长短字段分配；不缓存 proposal 身份或 validation 成功，不改任何 SM 转换、预算或恢复规则。
  semantic document 的 proposal 集合仍逐项规范化并按 CWI／proposal hash 稳定排序；只在本次排序首次比较同 CWI 时
  编码该成员的 hash，随成员交换保留本地 key，不再次规范化整个 proposal 或在 comparator 内重复编码。
  不同 CWI 的比较不产生无用 hash，原空集合、duplicate 与同 hash 的 raw review 先后保持不变；公开 hash 仍重新规范化。
  `runtime_semantic_proposal_sort_test.go` 对照原稳定排序与独立完整编码，固定原 bytes、nil/empty、嵌套隔离、
  sealed ledger 重载、后续输入变化、fuzz 和分配；此纯值复用只参与既有 SM-2／SM-3 合同读取，
  不新增 SM-1～SM-4 转换、保存凭据、authority cache、预算或恢复规则。
  semantic proof obligation 的 Clone 复用自身 `Normalized` 已分离的集合与嵌套合同，不再次复制原 owner convergence、
  validation requirement、repair 或 verification policy；acquisition 的嵌套路径规范化对非法输入并非幂等，
  仍保留原 Clone 次序和拒绝表示，不以“正常路径应幂等”为由改变原始输入的处理。
  原 nil/empty 与源义务原判据表示保持不变；
  `runtime_semantic_obligation_clone_test.go` 以旧完整 Clone 固定所有嵌套副本隔离、完整拒绝原因、有效 manifest／
  sealed ledger 重载、原 hash、后续调用、fuzz 与分配；完整 SM-2／SM-3 admission、raw/hash、aggregate 门禁不变，
  不增加任何 SM 转换、持久化成功凭据或跨调用缓存。
  execution-budget policy 在一次完整 `Validate` 中复用已规范化的 detached policy 编码 hash，使用同次短字段缓冲，
  不重复深拷贝／排序；公开 hash 入口仍先规范化，所有维度、数值、duplicate、scope、restart 和 hash 门禁及拒绝顺序不变。
  `runtime_execution_budget_policy_single_pass_test.go` 以完整旧 validator/hash reference 固定原 bytes、长字段、非法输入、
  JSON 重载、后续篡改重验、公开副本隔离与 fuzz；不缓存校验成功、不改变 SM-1～SM-4 转换、预算上限或扣费规则。
  静态 operation descriptor 的内部证据资格查询只读初始化库存，不复制随后丢弃的 `AllowedStates`；公开 getter 仍深拷贝。
  `runtime_coverage_evidence_descriptor_lookup_test.go` 以旧 getter 路径为 reference 覆盖全部 kind、未知与非规范输入、重复调用和公开副本隔离；不减少任何 proof、raw 或 aggregate 校验。
  validation input targets 的 owner 存在性校验只读同一静态 descriptor inventory，不复制随后丢弃的完整库存；
  owner 原值比较、512 项上界、2048 bytes／控制字符／duplicate 门禁及拒绝顺序不变，公开库存 getter 仍返回深拷贝。
  `runtime_validation_input_inventory_test.go` 对照旧完整库存路径固定所有 owner、边界、非法原 bytes、重载、后续篡改、
  公开副本隔离、fuzz 与分配；不缓存 surface 校验成功、不改变 SM-1～SM-4 权威、转换、预算或恢复规则。
  `runtime_coverage_evidence_binding_hash_test.go` 和 `runtime_candidate_session_validation_test.go` 固定 hash、重复调用、
  同版本重载、来源篡改与深拷贝边界。binding projection 在同次完整 raw-canonical 正文／hash 比较后复用 detached
  规范化正文，仍逐项验证原始 proof、重复身份、目标与 policy；公开 binding 校验与后续调用重新反证，不保存成功缓存。
  `runtime_binding_projection_validation_reuse_test.go` 以旧校验路径固定接受／拒绝原因等价、原值、重载、fuzz 和分配成本。
  已规范化字符串集合仍返回 detached 副本，非规范输入保留 trim／去重／排序语义，
  由 `runtime_normalize_strings_test.go` 的 reference 与 fuzz 固定。SM-3 证据投影先反证原始 accepted/rejected exact cardinality，
  再仅规范化匹配的单条证据，并逐次检查 exact processed-event fence；不复制无关 Facts，也不缓存成功结果，
  由 `biz/runtime/evidence_projection_normalization_test.go` 与既有 fresh-load 账本篡改测试固定。崩溃注入 wrapper 保留 production Coordinator 的完整 aggregate gate 和
  `SaveValidated` 写入路径；CAS 前后切点、普通 `Save`、失败回执与非法 aggregate 拒绝由
  `biz/runtime_crash_repository_test.go` 固定。SM-1～SM-4 的 transition、authority、预算和恢复规则均不改变。
  CWI focus-binding 校验只规范化实际消费的 Definition revision 与 focus queue，不复制无关 resources/evidence/recovery；
  保留原队列过滤、顺序、逐 focus 规范化及完整 binding validator，每次调用重新反证。
  `runtime_cwi_focus_binding_projection_test.go` 对照修改前完整 Facts 路径，固定接受／拒绝顺序、nil/empty/重复队列、
  原输入、JSON 重载、后续篡改、任意 bytes、fuzz 与分配；不缓存成功凭据或减免完整 aggregate gate。
  semantic target policy 的三项封闭集合使用同次位集合，保留原 trim、未知值过滤、去重、字典序、nil 与 detached 返回语义；
  `runtime_semantic_target_policy_closed_set_test.go` 以旧 map／排序路径覆盖全部子集、重复／非法 bytes、原输入、
  JSON 重载、返回副本、后续调用、fuzz 与分配成本。不改变完整 policy 校验、公开 availability 或四机转换。
  proof-obligation 的私有校验在本次完整 manifest 校验后复用 detached 规范化正文，不再次复制未变 owner catalog；
  document、每项原义务、source、declaration、recipe/surface、owner-fact acquisition 与 repair 门禁按原顺序全部执行。
  `runtime_semantic_proof_obligation_validation_reuse_test.go` 保留旧完整校验路径，固定多批、独立 proof、repair/acquisition、
  反例与拒绝顺序、原值、重载、后续变化、fuzz 和分配；原入口仍规范化完整 manifest，不授调用者已验证标志。
- SM-4 终态材料保全 persisted `CoverageProofLineage`，owner-local adapter 与独立重载产物一致。
  requirement evidence 只把 exact current binding/proof、完整 all-of 和唯一 equivalent lineage 来源列为 current accepted；
  历史不适用项保留为 `stale_or_superseded`，不回写 SM-2 coverage/assessment，不改变 SM-1/SM-3 transition。
  `biz/runtime/coverage_proof_lineage_test.go` 固定 adapter/reload 一致；
  `runtime_terminal_evidence_applicability_test.go` 固定 binding/hash/scope 漂移、弱证据、完整 proof 与重复／冲突 resolution。
- `Facts.Failure` 的替换只能经过 `replaceRuntimeFailureAuthority`，并必须显式选择三种 policy 之一：
  `runtimeFailureAuthorityRetainInterlude` 仅在同一原子事务的有界中间态保留既有 target/directive；
  `runtimeFailureAuthorityRetire` 同时清除旧 `FailureTarget + RepairDirective`；
  `runtimeFailureAuthorityReplaceFromExactOwnerFact` 只接受与新 failure signature/targets/observation exact-match
  的 owner fact，并先退休旧 directive。任何普通 failure 写入不得隐式继承 repair authority。
- `internal/pkg/workorchruntimecontract` 只包含 DTO、enum、normalize/validate/clone/hash、manifest compiler 和纯 matcher；
  不持有 Hub/I/O/CAS，也不选择 retry、terminal 或 Runtime action。

### Owner 验证执行合取事实

`RuntimeValidationCheckAttestationBinding.ExecutionStagesHash` 可由 validation owner 显式封存有序的
`ID + Scope + RequireTests + RequireBehavior` all-of 合同；空值保持既有 native mapping 语义和旧 hash。
`RuntimeValidationExecutionEnvironment` 扩展为 10 项中立闭合枚举（`ProcessPrivilege`、`WorkspaceIsolation`、`UnprivilegedUserNamespace`、`NetworkScope`、`VCSMetadata`、`NestedCommandScope`、`BehaviorCoverageObservation`、`ProcessEnvironment`、`ExternalExecutionScope`、`WorkspaceMutation=read_only_ephemeral_copy`），除参与 `InputReview.ExecutionPlan` 外亦可直接附着于 `RuntimeValidationSurface.ExecutionEnvironment` 并进入 `RuntimeOperationAdmissibility` 确定性准入 hash。
非空声明的准确 native PASS 还必须匹配同 protocol、同 stage hash 的完整
`RuntimeValidationObservation.ExecutionConjunction`。Core 只验证中立身份、完整成员、执行完成、测试计数（任何阶段均强制 `PassedTests == Tests`，仅当 `RequireTests == true` 时再拒绝 `Tests == 0`）、
输出完整性、source 前后／跨阶段一致性和实际行为要求，不识别 Shell、Go 或软件开发准则。
同一 requirement 不得混用带合取和无合取的 mappings，阶段顺序、测试／行为要求不得降级。

receipt、EvidenceFact、catalog ready/preparation、coverage binding、proof lineage、reconciliation 与输入评审
身份均绑定完整相应正文；Clone/Normalized/raw clone 保留原事实并隔离嵌套 argv/stages/targets，
非法 raw 不能通过规范化洗成合法。准确 duplicate 返回原 persisted receipt；fact 自洽 hash 仍须反查原 receipt，
不能删除或替换 stage argv、source 或 output identity。`runtime_validation_execution_conjunction*_test.go`
固定合同反例、旧空扩展、hash、重载和隔离；`biz/runtime/validation_execution_conjunction_receipt_test.go`
验证原 receipt→fact 来源、重载、duplicate、自洽 fact 篡改拒绝，以及 CAS 前失败／CAS 后响应丢失
沿原 aggregate 恢复且不重复提交的边界。

该扩展只参与原 SM-2 证明匹配／SM-3 receipt 事务及 SM-4 原 aggregate 重载，不新增转换或账本；
SM-1 不变。typed 接收端测试不等于实际 owner producer 或公开 fullflow，当前不因此开放
implementation-work availability，也不将输出身份当作原始诊断已持久保存／可读取的证明。

`RuntimeValidationOutputIdentity.Storage` 可保全 validation owner 的有界原文引用或明确未保存原因，
不包含原 bytes、路径或读取授权；接收完整性与持久保存失败分开记录。声明 storage 后的完整合取必须逐阶段
具有 stdout/stderr 引用，缺失、混合、非法引用或未保存均不能完整通过；未声明扩展保留原 JSON/hash，
不得把历史输出身份自动提升为已保存。完整 storage 正文进入原 receipt/fact hash，Clone/raw clone 隔离指针，
原 receipt 来源反证拒绝同时重算 fact hash 的引用替换／全删。`runtime_validation_output_storage_test.go`
固定旧 wire/hash、非法 raw、重载、隔离和 fuzz；receipt 恢复回归覆盖原 CAS 前失败、响应丢失及 duplicate。
`biz/runtime/validation_output_storage_receipt_test.go` 固定 rejected receipt 的已知 exit/code、已保存流与未保存原因，
以及 rejected fact 重载／来源篡改拒绝；既有前置 accepted evidence 不被删除，失败不新增 accepted credit。
该数据合同不提供 owner raw read 准入，也不开放 adapter、availability 或新的 SM 转换。

### 原回执的实际读取依赖

capability owner 可在 `RuntimeOperationEvidence.OwnerRevisionSet` 返回本次实际读取的 Definition-bound 依赖。
SM-3 receipt commit 对非空集合执行完整 raw-canonical、集合/hash 及 exact dispatch/aggregate Definition 校验；
receipt identity 绑定完整依赖正文，而不只绑定调用方提供的 `SetHash`。SM-2/SM-3 私有 evidence transaction 仅从
persisted receipt 将该集合 detached 投影到 `EvidenceFact`，fact identity 同样绑定完整正文。

raw clone、receipt/fact normalization 和当前 schema JSON reload 保留原依赖表示，不通过规范化清洗非法输入。
fresh-load、accepted/rejected lineage、confirmed repair、implementation-work receipt members 与 lineage guard
反查原 receipt 的 exact payload；同步重算 fact hash 不能绕过该来源反证。duplicate 不增加 CAS、evidence revision
或 credit，错 Definition 的提交零变更拒绝。`biz/runtime/owner_read_dependencies_test.go` 和
`workorchruntimecontract/runtime_receipt_owner_dependencies_test.go` 固定原值、重载、隔离和篡改反例；真实 File bytes
producer 由 File owner 的独立回归验证。

此合同不新增 SM-1～SM-4 transition，不用 nil 集合伪造无依赖或当前有效证明，不开放 capability availability。
File existing-read、mutation 的最终 existing patch-input/readback 与 Shell managed-validation scratch copy 是具体 producer。
File 的 mutation/recovery 读取事实从 actual bytes 生成，不能借用 receipt 的历史 `BeforeHash`；恢复确认后像与原
执行读前像保持不同 dependency identity。File mutation 实际确认不存在的目标以独立 existence 资源保存原 absence
观察，不冒空文件 bytes；读失败不生成观察，未保存原 receipt 的恢复仍只能记录实际后像，不能重建过去的 absence。
它不枚举全部 preview/manifest/metadata 读取。
Shell 保留本次实际复制的逐文件 bytes/selector，成功和已完成复制后的失败回执均可由原 evidence transaction 接收。
`biz/runtime/shell_owner_receipt_integration_test.go` 配对真实 Shell 失败 receipt、原始文件 hash 与 rejected fact 的完整
依赖投影；复制不是子进程全部读取追踪或跨文件原子快照。
这些事实不替代 assessment/artifact 的实际依赖、current owner observation 或相交资源失效/reopen。
终态每个 `RuntimeRequirementEvidenceItem.OwnerRevisionSet` detached 保全原 evidence 的读取集合，
包括 rejected/stale 历史项；完整正文参与 closeout/material seal hash，raw 校验拒绝非法集合/hash/Definition。
集合是原读取快照，不是 current owner observation；Runtime evidence chronology、当前 binding 或等价 lineage
不能将某个读版本提升为 owner 最新版本，也不能任取最新版掩盖不同证据的依赖冲突。nil 不补造无依赖证明。
terminal top-level 集合对 versioned proof 只消费原 SM-2 current observation 的完整集合，不把 mutation 历史读前像
再次并入当前集合；逐项原读取和 applicability snapshot 仍完整保全。legacy nil 协议保持原读取语义，不升级。
terminal top-level 集合只合并 exact current proof 的依赖，以及 latest satisfied assessment 仍适用的
原 proof/owner-fact consumed-field reads；不再构造 `runtime_authority/accepted_evidence` synthetic refs。
历史/拒绝项仍保全逐项快照，不进入 current union；相同资源冲突版本严格拒绝，nil 不制造 sample。
owner-fact fingerprint 只表示 classifier 实际读取的 catalog 字段，不追溯底层资源或证明当前性。
未采样的 catalog/artifact 资源、currentness/reopen 和完整依赖范围仍须独立接线。`runtime_terminal_source_obligation_test.go` 覆盖原读取快照的
重载保全、历史多版本并存但不恢复 credit、clone 隔离与篡改拒绝。
反馈只采用唯一当前 aggregate 合同：不合格式的输入在 load/drive/material 边界拒绝，不提供迁移或回填路径；
activation 与恢复使用相同合同，从原 aggregate 编译并重放同一 seal。

assessment 的 `RuntimeAssessmentAdjudicationProof.OwnerRevisionSet` detached 保留 classifier 实际选中 evidence 的
原集合。SM-2 commit 与 SM-3 completed dispatch 双账 hash 绑定完整 proof 正文；fresh-load 用原 dispatch evidence cutoff、
sealed binding、completed operation、原 fact hash 和 receipt 来源重编后 exact-match。删除依赖或同时重算两侧 hash
不能代替原来源。proof normalization/raw clone 保留非法 raw 与 nil/empty 表示，独立集合/hash/Definition 门禁仍执行。
逐 proof 集合不被强行合并或任取同资源版本，也不代表 classifier 读取的 catalog/owner postcondition、artifact 或
完整 assessment 依赖；nil 不补造无依赖，现有 disposition、credit、预算、reopen 与 SM-1/SM-4 transition 不变。
`biz/runtime/assessment_proof_dependencies_test.go` 固定 satisfied/repairable、cutoff、重载、隔离与协调篡改；
`biz/runtime/assessment_proof_dependencies_recovery_test.go` 固定完整 aggregate 门禁下的 CAS 前失败与 CAS 后响应丢失，
重启不重复提交或替换原 proof 来源。
`biz/runtime_assessment_proof_dependencies_mainline_test.go` 在既有真实 Shell/File/Run 装配及三 owner ACK 恢复中
反查 receipt→fact→selected proof。provider 仍是脚本替身，这些验证不替代公开正式累计验收或 live。

workorchd 的既有 `/api/v1/workorch/runtime/payloads` 入口接受 `validation-output` 的不可变读取引用，
通过 Track B `OrchestratorReadView.ReadRuntimeValidationOutput`（`workorchdeps.RegisterOrchestratorReadView`；Run/ToolCall/Patch/ValidationResult/CWI/ArtifactContinuation 展示查询同走 `OrchestratorReadView`，Receipt 查询保留 Track A）调用 `queryRuntimeValidationRawOutput`，
作为 Shell 受限原文读取 topic 的唯一生产 sender；Runtime audit 的每阶段 stdout/stderr 投影发布该引用，
Web 只展示下载入口、原字节数/SHA256、保存字节数及不完整/未保存原因。adapter 绑定
Workspace/Run lane 并完整校验 typed response，Shell owner 仍独立反查 persisted receipt、execution key/fence、stage/stream、
Workspace internal directory 与保存引用。返回值为 detached bytes，只读过程不写 aggregate、不授 evidence credit、
不清除 unknown effect，也不改变 SM-1～SM-4 transition 或预算。`runtime_shell_raw_output_receipt_integration_test.go`
覆盖应用 Reader→Orchestrator→Shell→原 receipt 的合法读取、错 identity、异引用、owner/repository 重建与 Workspace retirement 拒绝。
`runtime_validation_output_reader_test.go`、`runtime_validation_output_test.go` 和 `http_cache_test.go` 固定二进制原文、
保存 hash/完整性、投影引用及 no-store 边界；这些只读查询不代替 Runtime 的证据判断。
relay 仅通过 `workorchdeps.ResolveDisplayReadViews` 向 `application/workorchd` 暴露（在库内按 Track B AST 守卫限制 consumer 边界），不能把其它 capability caller 升级为 Shell 的 Orchestrator caller。
`runtime_validation_output_guard_test.go` 固定非法 owner/context、Workspace context 冲突与 execution scope 漂移
在 Shell owner I/O 前拒绝。HTTP 同时保留 capture 遗漏与 storage 遗漏的独立原因，不以保存前缀冒充完整原输出。

`RuntimeAssessmentAdjudication.OwnerFactSources` 在同一 SM-2/SM-3 assessment CAS 中保全实际消费的逐 required
owner postcondition：exact requirement 与 pre-seal catalog snapshot 单独记录，`OwnerRevisionSet` 只绑定该 operation kind
的 surface identity/readiness/proof applicability/ready publication/exact requirement binding observation。scope/selector 与
observation 分域 hash；classifier 与 dependency projection 共用同一字段观察，独立旧 classifier reference 固定布尔结果等价。
整 catalog observed revision、无关 targets 或 diagnostic 不进入 scoped dependency revision。
matching catalog 缺失保留 requirement 和 nil source，不伪造 absence。来源与完整依赖正文进入 adjudication hash，raw clone、
normalization 和 JSON reload 保全 detached 正文；fresh-load 核对原 `AssessmentAuthorityInput` 的 catalog/selector 身份和原结果完整性，不重算历史 postcondition。
`runtime_assessment_owner_fact_sources_test.go` 与 `biz/runtime/assessment_owner_fact_sources_test.go` 固定独立 observation
oracle、无关变化、相交变化、raw/hash/重复/Definition 门禁和协调篡改；既有 recovery 测试覆盖 CAS 前失败与响应丢失。
真实 File/Shell/Run mainline 与三 owner ACK 恢复验证原 catalog 来源。这仍不覆盖 classifier 的所有 binding/lineage/guard
输入、formal artifact、current query 或 terminal union，不改变 disposition、credit、budget、reopen 或 availability。

File 的 `QueryRuntimeFileReadDependencies` 是只读 concrete owner query：adapter 经 Workspace typed read 取得当前目录，
File 核对原 sealed `file/read`、exact Definition、原集合和 receipt hash，再通过 receipt-owner query 的 `ReadSource`
从同次 loaded aggregate 反证原 transaction、operation scope、execution authority/key/fence 与 receipt ledger。
receipt miss 不授执行；current bytes 按原 range/MaxBytes selector 重读并重算 dependency hash，missing 不返回完整 set，
失败不作为 missing。回应 exact echo request/state revision/source receipt hash，adapter 完整校验并 detached 返回。
新查询在 BeginShutdown 后拒绝，已接纳 query 连同 nested source read 等真实结束；原 receipt replay 的 drain 不变。
非空 `ApplicabilitySource` 显式选择原 File mutation receipt 的实际后像双集合协议；SM-4 的
`driveRuntimeEvidenceApplicability` 从有效 aggregate 批量编译当前需要观察的全部 obligations（`EvidenceApplicabilityRead`），按 owner 分组执行 concrete owner query（其中 Shell 经 `QueryRuntimeValidationReadDependencies` 单次批量携带多条 selector 并复用调用内文件摘要缓存），
随后在单次 CAS 提交 SM-2 private `EvidenceApplicabilityObserved`（`EvidenceApplicabilityBatch`）。Shell managed-validation 的非空复制快照同样通过独立
`QueryRuntimeValidationReadDependencies` 重读原 selector；Core 不解释 File/Shell 的 selector 或 bytes grammar。
query 错误零 observation，missing 是 owner 事实。writer 重验原 fact/receipt/body、state/evidence/reconciliation
fence，在单 CAS 追加观察；stale 精确 reopen 原 CWI，退休相应 semantic/reconciliation authority，不改原 effect/预算。
相同结果重复 query 不漂移 equivalent-authority identity，已 stale 的 source 不因 bytes 恢复而复活。
仅在发生 durable 资源变更（`Changed || len(ResourceChanges) != 0 || Durable/Unknown effect`）或 satisfied Definition-proof assessment 结算时推进 `Facts.ResourceMutationEvidenceRevision`；只读 validation、非变更操作及非 satisfied/owner-fact assessment 推进 `EvidenceRevision` 时，现有 `[ResourceMutationEvidenceRevision, EvidenceRevision]` 区间内的观察继续有效，不再对未变更的既有证据重复触发全量重读；仅在新资源变更／结算门槛、新 accepted 证据尚未采样或 Resume/reconciliation request generation 变更时要求 fresh query；versioned proof 未观察不得用于
assessment、无 assessment credit 或消费 fresh-validation continuation。历史 assessment 与
`RuntimeAssessmentAuthorityInput` 通过紧凑前缀栅栏（`ApplicabilityObservationCount` + 链式
`ApplicabilityObservationPrefixHash` + `ApplicabilityObservationHash` + `ApplicabilityResourceMutationEvidenceRevision`）绑定其 append-only 原观察 prefix，
去重后的依赖后像集中存于 append-only `Facts.EvidenceApplicabilityDependencyPool`（观察项仅保存
`DependenciesPoolIndex` 与 `DependenciesDigest`），在单遍 $O(M)$ checkpoint 中完成完整反查而不随每次 dispatch
或重复采样复制依赖快照或观察切片（单 Run 观察账本上限 `65536`），同 EvidenceRevision 的未来观察不能污染旧前像。
SM-4 在 `!semanticPending && Phase != Failed && ActiveDispatch == nil` 时于 `driveRuntimeEvidenceApplicability`
之前前置执行 Tick-1（仅经 `driveOneRuntimeReconciliationTransition` 封存 `Reconciliation.Request`），消除空
`ReconciliationRequestHash` 前哨波次，同时保持 Tick-2（`ReconciliationBatchObserved`）在 applicability 与
semantic 之后的原有序（回归 `TestDriveOneRuntimeTransitionReconcilesBeforeApplicabilityObservation`）。
仍适用的 current/remaining/completed focus 原 source 都参与采样 fence，最后 CWI 先采样不能关闭整个 Run。
未完成读取以 decision-only `evidence_applicability/v1` 投影为既有 `need_prerequisite`，不进入普通 acquisition
`Pending/Satisfied` ledger；identity 绑定原 fact/hash、revision/generation，fresh-load 反查原来源，不赋予 operation
或 provider authority。它不把采样债务伪装成 state-change、validation 或 target-grounding 缺口。
matching 观察提交后复用普通 CWI advance 与 semantic preparation，再 reduce；原候选/调用责任依旧独立管理。
`assessment_applicability_seal.go` 独立反查新 assessment 的观察 prefix 和 reconciliation generation；attempt-begin
及 final seal 都不得越过 fresh query。观察 semantic identity 改变的同一 CAS 退休未封存 candidate/unbound request，
原观察 request 是持久退休原因，不生成 correction 或 attempt-1 权限。submitted provider 的原结算责任优先，
不允许观察丢弃 allocation；bound document 与旧 receipt/effect/预算均保持原值。
SM-4 的 `settleRuntimeSubmittedProviderBeforeObservation` 在新 reconciliation batch／owner采样之前，优先交原
`ProviderRequestTerminalCoordinated` 处理唯一 current-authority 的 recovered submitted session。没有 durable outcome
时仍按原协议结算 unknown 及SM-2 failure，不再次请求 provider；complete document保持原 admission lane。
新 request generation可以先封存，但不得先改变原提交 authority。非唯一／历史 mismatching authority fail-closed，
不能借此重绑定历史 session。真实 File/Shell receipt、file-backed Run、提交切点重建及 settlement CAS前／后响应丢失由
`TestDriveRuntimeShellApplicabilityResumeSettlesSubmittedRequestBeforeSampling` 验证；provider documents是脚本，
durable submission切点不证明远端调用已发生，historical late-settlement不在该测试范围。
终态 current union 对 versioned proof 取已裁决的实际 current set，仍拒绝相同资源冲突版本。
`terminalMaterialSource` 保留 reconciliation ledger；共享材料 compiler 使用 exact revision/generation，而不是
较早 matching observation。成功材料缺少本轮观察 fail-closed，失败/取消/替代材料仍保留历史并正常交付。
本路径不证明持续 freshness、完整 assessment/artifact/catalog currentness，也不开放 availability；SM-1 不变。
`biz/runtime_file_read_dependency_event_adapter_test.go` 使用实际 File 与 typed Workspace/receipt fixture；
`biz/runtime_file_read_dependency_receipt_integration_test.go` 在同一 Hub 连接实际 File、execution adapter、Orchestrator
receipt handler/controller 与 current-query adapter，原 read 经 candidate/claim/receipt/evidence 完整门禁，逐 CAS 校验
完整 aggregate。Workspace、CAS repository、pre-seal semantic 输入与非授信 auxiliary decision 是显式 fixture，
不声称 production reducer 已选择读取。独立 actual bytes/range/bound selector oracle 固定无关／相交变化；协调重算
Definition/operation/dependency 身份不能替代原 receipt，重载／owner 重建、missing/error 和 BeginShutdown 查询均零写入。
`biz/runtime_operation_receipt_source_test.go` 和 `biz/runtime/operation_receipt_test.go` 独立反证原 persisted 来源；
这些组合与局部配对不冒充完整公开 drive、SM-2 freshness 闭环或 live 验证。

`CompileRuntimeOperationReadSource` 从完整有效的 persisted aggregate 重编原 dispatch/operation/execution/receipt
读取来源，反证 exact receipt hash、key/fence、governance binding 与 sealed operation policies；只有原回执带实际依赖
才能返回 detached context、operation 和原集合。它不使用当前 decision、目录投影或进程内原 request，nil 依赖不补造
无依赖证明；`RuntimeOperation.Clone` 复用原 raw-clone helper，隔离参数指针并保留正文与 nil/empty 表示。
File adapter 在原 read 或显式 versioned mutation owner 边界封装 query；Shell adapter 只传原 copied selector 来源。
当前目录由 Workspace typed read 提供，owner 再反查原回执。
`biz/runtime/operation_read_source_compiler_test.go` 固定 claimed/missing/nil 来源拒绝、owner-committed 与重载等价；
实际 File 组合回归对照原执行 request，覆盖 completed dispatch、来源篡改、返回隔离与 owner 重建后重编。
source compiler 和 query 自身不写 CAS/credit/预算；只有 SM-2 private applicability event 可提交观察与裁决。
owner 结果边界统一编译适用性 request 与 detached 原 receipt 读取来源，drive 通过
`RuntimeAggregate.EvidenceApplicabilityRead` 消费当前 `[ResourceMutationEvidenceRevision, EvidenceRevision]` 窗口的普通查询数据。旧 combined raw compiler 仅保留测试 oracle，
仅有独立生产调用方的 operation source 入口仍用于原件边界；无生产用途的 request/next raw wrappers 已撤出生产。私有查询产物不授予 writer 权限；File/Shell typed query 仍核验原
receipt/key/fence，SM-2 观察写入仍核对来源、当前版本及 CAS。SM-4 不重入完整 aggregate 准入，预算、credit 与恢复权威不变。
`runtime_file_applicability_mainline_test.go` 配对真实 File mutation/query 与 SM-2；
其中 matching/changed/missing × CAS 前中断/CAS 后响应丢失重建实际 File owner/controller，并原 JSON reload；
before-CAS 仅重查保存一次、after-CAS 不重复观察，原 receipt/effect/预算不变。相同 Hub 和 Workspace/CAS fixture
不冒 fresh OS-process。`evidence_applicability_candidate_window_test.go` 覆盖 prepared、document-complete、pending、
proposal 的同 CAS 退休/重载/duplicate/来源篡改及延迟 proposal/seal 零写，submitted allocation 不得被退休。
`runtime_shell_applicability_mainline_test.go` 配对实际 Shell/Run owners、原查询 CAS 前中断／CAS 后响应丢失及 owner
重建，恢复不重复 provider/process/receipt。测试使用 scripted provider/private startup，不等于公开 fullflow 或 live。

### 逐源义务与共同 CWI

Workspace 精确确认的项目设计通过 source inventory verification 的 `ProjectDesigns`（逐项原 DoD 引用、设计及验证依据）
进入逐源 `RuntimeSourceObligationCheck`，C1 原图、C3 输入审查和验证输入生成携带同一完整原文。
inventory/check/requirement hash 绑定这些字段；缺一、空白、非法 UTF-8/NUL 或 source 重编译不一致均拒绝。
设计不替代 Criterion/Declaration，不增加 CWI、binding、evidence credit、执行权限或预算。
此变更只扩充 SM-2/SM-3 已有 immutable source 输入，SM-1、SM-4 transition、恢复与 ACK 权威不变。


`evidence-applicability-dependencies/v2` 的历史 effect 用途见
[Evidence Proof Purpose](../../../../docs/00-core/runtime/evidence-proof-purpose.md)。descriptor 发布 owner 用途资格，
`RuntimeHistoricalEffectProofContractForDispatch` 从原普通 Definition dispatch 与 sealed all-of effect+validation binding
编译 execution context；repair／implementation-work commitment 禁止升级中间用途。
SM-3 receipt writer、dispatch/receipt lineage 与 read-source 反查同一原绑定；Core 不以具体 owner 名称选择用途。
SM-2 behavioral matcher 可消费该原行为，但 stale／fresh current 谓词保留，旧 validation stale 仍精确 reopen，
原 effect 不重新执行。Definition assessment 与成功材料须有同 binding 的独立普通当前证明；历史 effect 输入／
后像不进入 terminal current union，逐项历史完整保留。state-change-only／acquisition／v1 不自动升级。
用途资格进入 executable revision；SM-1 不变，SM-4 只驱动真实当前采样、原 seal 与有序三 owner ACK。
历史查询 request 的 `PurposeRef` 由原 receipt／fact 派生，完整来源反证拒绝自报／删除用途，即使重算 request identity。
观察仍遵守原 private CAS 窗口并 append-only 保全实际 stale 结果，但不进入 current applicability semantic hash，
不能退役普通未封存 candidate／request 或改变当前 credit。`biz/runtime/evidence_historical_audit_recovery_test.go`
固定四种候选窗口、CAS 前失败／响应丢失、重载、duplicate 与用途篡改；这是 typed owner-fact fixture。
重载后还以原 transaction 完成普通候选 feasibility／seal，证明审计未将原 request 留在不可继续的旧 action attempt；
新的普通 dispatch 尚无 effect／验收 credit，审计 CAS 的独立完整写集门禁禁止夹带其它状态变化。
共享文件主链的独立实际 File readback 固定旧后像 stale 及终态查询零写，不把该只读查询冒作真实观察 CAS 恢复。

跨 CWI 的 `runtime/cross-cwi-evidence-purpose` pre-seal 来源见同一用途合同。Workspace 独立封存
`EvidencePurposeMappings` 的唯一历史／当前来源，Application 只投影 exact dependency，Web 确认前展示完整两端。
这不自动升级未确认的 state-change-only binding／receipt；ordinary prerequisite 保持原 settled 判断，唯一例外是
由原完整 owner effect 证明的历史进度对 exact acceptance consumer 的准入。mapped bootstrap／seed
由版本化 availability gate 校验原 inventory，bootstrap／seed 仍反证完整 coverage、Profile 与依赖闭包，禁止降级
为旧 same-binding 用途。pre-seal 合同、确认身份、strict schema、克隆／重载与 UI 回归不替代 Runtime 恢复闭环。
`CompileRuntimeSourceObligationChecks` 从原 confirmed mapping 为验收 CWI 合取编译自身与全部点名历史来源的
original verification；历史 CWI 原检查不变。原 Criterion/Declaration 字节保留，consumer check identity 独立绑定
该验收 CWI，shared original verification 仅要求一次。seed、普通 validation requirement、输入评审和逐源材料共用
完整编译结果；`runtime_evidence_purpose_checks_test.go` 固定原文、独立身份、all-of 缺项拒绝、strict review wire、
协调重哈希替换拒绝与重载。该声明接线不授行为或终验 credit。
seed、用途映射与 closeout 的完整逐源校验先克隆并验证同一次调用的 exact inventory，再逐 CWI 编译检查；只复用本次
不可变输入的校验结果，不缓存 hash 成功、不跨调用或恢复复用。公开 check compiler 每次仍完整验证 inventory。
旧逐项重验路径的对照测试固定拒绝顺序、原文字节、缺项／篡改、JSON reload 与后续调用重新验证。
原 inventory compiler 为历史 CWI 生成 `HistoricalAcceptance` 两端与原文／检查身份，普通 semantic obligation 和
sealed binding 保全同一原声明；proof identity 的等价比较不能遗漏用途来源。receiving-owner execution、receipt
admission、dispatch lineage 与 read-source 共用原 dispatch purpose，mapped receipt 拒绝用途缺失／v1 降级和中间
repair／work 升级。`runtime_historical_acceptance_source_test.go` 固定 pure compiler、clone/raw reload、来源替换、
用途降级与等价反例，不替代真实跨 CWI owner 主链。
`RuntimeHistoricalBehaviorCompletion` 只在原 complete receipt/evidence CAS 创建；独立 compiler 重放原 accepted
semantic document／owner feasibility、完整 dispatch、execution/receipt/evidence/processed fence。exact completion
使前驱退出行为执行而保持 `bound/open`，只对原 consumer 放行；共享 consumer 的另一 eligible 历史来源照原准入
继续，前一回执不因等待后继而丢失。`RuntimeHistoricalAcceptanceProof` 在原普通 assessment CAS 内独立反查
封存 cutoff、所有原 checks/native 映射、普通 owner receipt、原 applicability prefix 后追加并结算前驱。
验收 consumer reopened 时撤销前驱 credit，历史 effect 和 acceptance proof history append-only 保全，前驱不重发
effect。SM-4 材料反查同一原用途来源及当前普通 proof，原 Criterion/Declaration/check identity 保留，实际验收 binding
与 evidence 指向独立 consumer；current union 仍排除全部历史输入／后像。`runtime_historical_behavior_test.go`、
`runtime_historical_acceptance_proof_test.go` 与 `runtime_terminal_historical_acceptance_test.go` 是纯 persisted-shape
合同测试；`biz/runtime/historical_behavior_transition_test.go` 是 detached projection／transition gate 测试，均不冒充
真实 owner/CAS 恢复主链、fresh OS-process、公开 fullflow 或 live。

首次历史行为／验收生产中的 semantic-purpose 编译保留原始来源核对；正式结果读取不再触发该编译，
也不登记完整历史图的“已通过”标志。`runtime_historical_preimage_session_reference_test.go` 保留原完整离线
重放对照；`runtime_historical_committed_result_test.go` 覆盖正式结果重载、错域／缺失／原文损坏／成员篡改拒绝及
当前 credit 撤销后的历史保留；完整行为重放与来源完整性读取分属不同责任，不要求两者在任意未接纳原件上首错相同。

完整冷审计使用唯一 `RuntimeStateRecord.validateInSourceSession`，aggregate 仅追加其独有 joins。
工作、semantic、candidate、receipt、assessment 与历史来源的临时纯编译产物只在该同步调用中存在；
公开入口不继承前一调用的成功。正式读取不运行冷审计，也不通过离线重放重新建立 authority。
旧完整算法仅用于显式离线反例对照；同 hash 原文篡改、nil/empty、缺项、重复、错 scope、返回隔离与重载继续覆盖。
`RuntimeAggregate.Validate` 和 `AdmitRuntimeOwnerStateRecord` 是冷入口，不能把任意 completed/hash 当正式接纳。
原 `ValidateRuntimeStateReloadSourcePair`、one-shot preimage 凭据、跨事件历史 compiler 及生产 lineage index 已撤出。

### 当前正式结果的提交与消费边界

`RuntimeStateRecord` 是唯一字段表示；Orchestrator 的 `RuntimeAggregate` 是同一 underlying record 的本地方法类型，
不重复定义字段，不再导出 dispatch/state 的别名 facade。dispatch 直接使用 focused typed contract。
纯内部消费者借用当前只读表示；Run/EventHub、持久化和公开返回边界保持 detached 原值。

`ApplyInternalEvent` 在 envelope/kind gate 后建立一次局部事务。真实 owner Load 取得独立前像，reducer 形成后像；
Commit 只对完整 typed 输入发生变化的规则执行接纳，再执行原前后像不变量，最后由 Run 完成真实 CAS。
同一事件不再次搬运整个 Run 来寻找前像；并发以实际 revision CAS 为最终 fence。
新 CAS 前失败没有已提交结果；CAS 后响应丢失由新 controller 从正式结果幂等续驱，不重做 effect 或消费。
初始／未接纳快照仍走完整 `AdmitRuntimeOwnerStateRecord`／`Validate`，不能把任意调用方的 hash 或 completed 声明当正式接纳。

Run 只保存 opaque Runtime，不执行 SM-2/3/4 业务判定。专用 Runtime CAS 原子写入原值完整性 hash，
持久化原件在物理冷解码并发布到现有不可变存储缓存前核对 hash；正式读取核对 scope/ref/revision，
不重复序列化完整状态计算 hash，再由 Orchestrator 消费当前 header、引用与交付账本。
内存后端只发布已隔离的新写入；不引入业务 PASS 缓存。hash 是原件完整性校验，不是 semantic certificate 或执行权限。普通 SM-1/元数据更新必须保留 opaque state、
hash 与 lifecycle fence。workspace-scoped 持久化继续走底层专用 Runtime CAS，不能借普通 Run CAS 写入。
这是唯一当前存储合同；不增加缺 hash 回退、自动迁移或历史重新接纳。原归档按原样保全，
当前合同未接纳的输入不能通过补算 hash 获得业务 authority。

`QueryRuntimeLifecycleCommand/Result` 是 Run-owned 窄查询，包含 drive 所需 SM-1 状态、revision、bootstrap identity、
阻塞、reconciliation scope 与 lifecycle fence，不携带完整 bootstrap/Runtime。接收 owner 在同一读屏障核对来源和 scope。
SM-4 每步刷新该投影；初始化仍读取一次完整 Run。file/memory repository 在自身读锁内直接投影窄状态，
workspace-scoped repository 委托同一窄入口，不为此查询 clone 完整 Run。该改动没有增加存储分片或新 owner。

Run opaque 写入读取 `RuntimeStateWriteBase`：仅 detached Run 元数据及旧 aggregate revision，
不读取或复制随后被替换的旧 Runtime。workspace head 只判断 retirement，物理 repository 锁内独占
opaque CAS、完整新值 hash/fence 核对与发布；完整新值只有存储隔离的必要 clone，不在 Run 本地 wrapper 再复制。
写入无法编码或 hash 不符是 `ErrRuntimeStateIntegrity`，映射 semantic rejection，不按并发冲突重复尝试。
Orchestrator 的跨 owner 输入隔离、Run 物理 revision rebase、真实 aggregate CAS 和 reader 返回隔离继续保留。

SM-4 的 1024 步仅是一次 drive 调度批次。确有正式 revision 推进时沿既有 persisted-pending 让出并重驱；
无进展仍拒绝，累计工作轮数不成为停止预算。provider、effect、receipt、assessment、terminal seal 和各 ACK 的持久断点不合并。

reconciliation 新 batch 消费原正式 accepted receipt 与当前依赖观察，不执行历史验证方法。正式历史不再重编业务来源，
历史前缀只许原样保留；归档只许移动原 current generation。已有 batch 的 request/result 不可改写，
新 observation 仍须完整证明原执行来源，不能靠自算 hash 授 credit。
原 Definition、semantic 历史、purpose、已成功完成的工作轮、证据和 receipt 不可改写；完成的 dispatch 结果按原值保留。
原未完成、失效或等待治理的 dispatch 的迟到 owner 回执仍可按原身份补齐进度，不能将归档当作全部执行已完成。
SM-2 内部归约/decision seal 只推导本次决定，完整 facts 接纳归统一后像 CAS；独立 raw 归约入口仍完整接纳。

controller 不保留跨事件历史编译器、保留额度或查询影子权威。旧 raw-node 对照算法只存在于显式离线审计测试，
生产 lexical compiler 的临时产物随本次接纳结束释放。完整离线重放不在正式 Load/recovery 的前置路径。
`EvidenceApplicabilityRead` 仅在 drive 实际需要时计算本次 typed 查询；返回值不保存到 aggregate，
不授 receipt/预算/credit，后继 observation batch 仍由原 private event 在单次 CAS 内接纳。

`CompileRuntimeOperationReadSource` 是同一 committed aggregate 的操作来源读取入口，File/Shell/Git 查询、
validation input snapshot 和 reconciliation 共用它；不再以 `aggregate.Validate()` 冷准入重判完整历史。
该入口保留选中 dispatch 的 Workspace/Run/Definition scope、原 executionKey/fence/owner/receiptHash、
原始依赖的完整性及封存 execution authority 核对，不调用 provider、不执行 effect、不授当前 credit。
未接纳外部快照仍须先经过 `AdmitRuntimeOwnerStateRecord`；任意自算 hash 不构成 owner 提交结果。
此读取修正涉及 SM-2/SM-4 的正式来源消费，不更改 SM-1 生命周期或 SM-3 封存与独立验收门禁。
最终 dispatch complete-admission 的全量账本校验以及 CAS full-file 编码/写入成本仍须分别评审，
不得把本入口的局部回归当成整体权威消费或持续推进验收。

SM影响：SM-1 的 opaque CAS/fence；SM-2/3 的新事务接纳与原结果消费；SM-4 的窄读取、恢复和有序交付。
不改变原 Goal/DoD、all-of、权限预算、独立普通验证、assessment 或 Result→Workspace→Run 三 ACK。
真实 owner 测试覆盖 file/workspace-scoped 的 CAS前中断、CAS后响应丢失、重新构造 owner/controller 与 duplicate；
冷审计测试继续覆盖 raw 漂移、真实缺项、原值隔离、并发和预算。整体完成状态以公开流程与部署验收证据为准。

reconciliation 当前来源投影只选择 exact binding 下最近的已完成 validation operation 与正式 receipt；
不回退越过新的 rejected 结果、不选 assessment operation、不重新编译历史 catalog/proof/method。
完整原方法展开只用于既有历史 execution-use 原件的离线审计与完整性回归，不进入当前查询生产链。
confirmed-repair 的候选基线必须严格早于本次 assessment evidence cutoff：原规则要求实际修复 fact 严格晚于
失败基线且不晚于 cutoff。未来／同截止点的 repair 不能满足该消费者，在展开完整历史前排除；所有可能成功的
候选仍完整校验预算、operations、确认、review、receipt/fence 和后继普通验证。历史序号／原件不变，也不截断
历史或重用旧成功。`runtime_confirmed_binding_repair_cutoff*_test.go` 对实际归档逐原 evidence fence、同轮旧完整
消费者和更早独立 oracle 反证；原普通 validation、assessment、CWI、恢复与三 ACK 均保持。

证据归属纯谓词只投影其实际读取的 scope、evidence revision、CWI schema/coverage、current focus 与
applicability observations，再使用原规范化算法；不为每个 evidence/CWI 对复制整份 Facts 的无关诊断、catalog
与其它 focus。该投影不进入 owner admission、CAS、持久化或恢复 authority，也不保留校验结果。
`internal/proof/evidence_lineage_projection*_test.go` 以改前完整 Facts normalization 为独立 oracle，固定
当前绑定/等价 lineage、缺失/漂移、所有顶层 Facts 字段、原文、fresh reload 与只读完整归档。
catalog-revision identity 仅投影原排序键 prerequisite/owner 和原编码的 owner/snapshot/revision；不为这个纯 hash
复制全部 proof/原文。保留 trim、空 prerequisite 排除、stable 排序及重复项原顺序，完整 catalog source admission
仍独立验证 SnapshotID 与正文，不因 identity projection 取得任何 readiness/credit。
`runtime_catalog_revision_projection_test.go` 对照原全量 normalization encoder，固定全部顶层原字段、重复排序键、
nil/empty、无效原输入以及实际 dispatch/assessment catalog 归档。
catalog 直接消费唯一 surface validator 同次生成的 detached canonical 值，不在完整校验后再次复制规范化
同一 surface。public Validate 和内部 compiler 共用一个规则正文；拒绝不返回 partial 产物，集合排序/重复、
输入评审、readiness 和原错误次序不变。surface 的独立旧算法、全字段变异、嵌套 alias 和 catalog 回归同时适用。
证据 currentness 的 stale/observed/fresh/revision 四个纯查询共用单次 observation scan；同一调用仅在首个
适用 source ID/cutoff 上计算一次完整 fact hash，不在每个观察及嵌套查询中重复编码。查询不保留跨调用结果，
不替代完整 owner observation source admission，也不产生 currentness 或验收 credit。所有适用观察仍参与旧失效
判定，先发现 fresh 不能跳过更晚遍历到的旧 stale；空/缺项、不同 raw fact、历史 cutoff 和 reconciliation fence
保持独立。`runtime_evidence_applicability_scan*_test.go` 对照改前四个独立嵌套算法，覆盖原文漂移、重复、
顺序、nil/empty、missing/invalid dependency、跨 generation、冷重载及完整只读归档。
预算 admission、remaining 与 view 使用 call-local consumption lookup 消除逐 allocation 重扫；admission
仍逐项校验来源、hash、重复与状态，未准入 view 保留原顺序 first-match、缺项和 unknown/reserved 的原结果。
`runtime_budget_lookup*_test.go` 对照原完整算法和首错，固定重复、乱序、missing、same-ID drift、重载与增长成本。
以上仅影响 SM-2/3/4 纯计算，SM-1、唯一 owner、原权限/预算、真实重读与 CAS、独立验收和三 ACK 不变；
局部回归与 benchmark 不表示原十分钟完整 fullflow 或 live 已通过。

正式 CAS 对原 accepted attempt/session、semantic document/feasibility、已完成 work、receipt、evidence
和 dispatch 原值执行保全检查。新或变化的候选来源组完整接纳；未变化成员消费真实前像的结果，
当前集合唯一性、scope 与 partition 仍检查。pending、unknown、迟到 owner receipt 仍续原事务。
accepted 标签先于完整 feasibility 结果时不能提前成为 binding authority；完整来源形成后原值不能协调重写。

binding 消费只核对正式投影是否精确保留；新/变化 binding 回到完整源编译。purpose 的输入是 coverage credit、
focus、repair 和原语义/候选事务，无关 failure 或资源观察不触发旧 manifest 的业务重编。
Facts 中未变化的 exact 原 owner catalog 只生成纯读取投影；新/变化 catalog 及当前集合重复仍进入完整门禁。
这些路径不保存成功标志、hash 凭据或跨请求缓存，也不赋予新的 readiness、receipt 或 credit。
`runtime_committed_history_transition_test.go`、`runtime_candidate_committed_sources_test.go`、
`runtime_facts_compiler_test.go` 与 `biz/runtime/semantic_binding_committed_transition_test.go` 覆盖新/旧边界和篡改。

私有 `runtimeRawEqual` 保持完整原值比较语义（含 nil/empty 与 NaN），不持有 Workspace 或校验结论。
公共 raw clone 和持久化返回仍隔离原文及嵌套容器；原始诊断不因最小上下文或成本优化而改写。

普通新 semantic generation 的范围由唯一 `semanticManifestIdentity` 编译。已有 SM-2 current focus 的完整成员
均 ready 时，取其声明 acceptance slice 中的 ready 成员作为本次 request group；未声明 slice 时保留完整 focus。
slice 只作请求分组，不读取其 priority、ID 或 ordinal 来重选执行顺序。current focus 缺失或部分未 ready 时，
保留原完整 eligible 投影，不静默截断任务。work/repair 的 exact 单 CWI 规则不变。每个成员的原证明义务和
依赖保持完整，其他 ready 分支继续留在 canonical ledger/queue；active/bound frontier 不能被无关分支替换。
一个 sealed frontier 的全部成员均有原 current binding，且 settled+satisfied 或原 historical effect 已完整完成后，
SM-2 才可沿 `planning_frontier_completed` 私有 retirement 开启下一独立组；退休保全完整旧 snapshot、
新 eligible IDs 与完成 binding refs，不授 validation、assessment 或 terminal credit。先决依赖解锁仍用原 lineage。
已冻结 generation/request/dispatch 不重写；cold reload 从原 owner 重建同一门禁，旧 manifest 在新范围拒绝。
`semantic_frontier_test.go` 覆盖同组/异组、完整原义务、bound fence、完成后继、stale、duplicate 和冷加载。

immutable Definition proof declaration 复用比较 revision、完整 raw item/focus，返回 detached 纯声明。
当前 catalog acquisition、repair、工作目的、适用性与全部 joins 仍单独执行，不把声明编译当 readiness 或 credit。
没有 historical completion/acceptance consumer 时，不复制完整历史来源；存在孤立 proof 或 committed assessment
时仍走完整原 gate。普通 JSON formal hash 使用 call-local encoder 保持原 Marshal bytes/domain；
原文 feedback hash 只读编码，不为哈希再次复制整张诊断图。所有原 hash、nil/empty、原文顺序和错误行为保留。
`runtime_bounded_processing_test.go` 对照原算法覆盖原文、字段漂移、输出隔离、缺失消费者负例和编译成本。

Facts 冷门禁接入同一私有 semantic compiler：raw catalog 逐项完整校验与 prerequisite 集合去重后，
在本次只读 Facts validator 内消费原编译器的 exact normalized catalog，随后 normalized catalog 的原门禁仍在原位置执行。
该集合不额外要求 owner 唯一（semantic manifest 的独立集合才有这一约束）；raw/normalized 全值变化均须重编。
Definition seed 使用已有 exact raw 子树门禁；不缓存完整 Facts 结果、当前状态 joins 或预算，也不新增跨事件白名单和容量。
公开 Facts.Validate 冷调用同一算法，原 raw gate、全部 current joins、首错边界和完整来源保持。
`runtime_facts_compiler*_test.go` 保留改前完整算法，对照 fixed archive、所有顶层 Facts 字段、同 hash raw 漂移、
重复 prerequisite、同 owner 多 catalog、nil/empty、原件隔离与冷重载；既有 recovery policy 的多字段 map 首错无序单独标明。

可选 trace 进一步区分 `record_admission`、`aggregate_joins`、`semantic_ledger`、`historical_behavior` 与
`assessment_adjudications`。离线公开 fullflow 分别记录 Run/Runtime revision、收敛阶段、CWI 和分配/GC，
超时时先保全完整 failure-poll owner，再保存独立 after-stop owner；每份 bytes/SHA256/revision 索引单独对应原件。
以上影响 SM-2/3 的请求范围和纯编译、SM-4 的恢复/诊断；SM-1、原十分钟期限、权限/预算、独立验证/assessment
与 Result→Workspace→Run 三 ACK 不变。诊断和局部回归不构成完整公开流程或 live 的通过证明。

`TestDriveRuntimeCrossCWIHistoricalAcceptanceOwnerCASRecovery` 使用真实 File／Shell／Git／Run／Workspace／Result
及脚本 provider 固定 create→edit→Git、延期零 credit、普通 all-of 后结算、receipt／assessment／material／delivery
切点恢复和 validation／已结算 acceptance stale 后撤销再验；历史 effect 不重发，proof history append-only。
`TestDriveRuntimeCrossCWIHistoricalAcceptanceProcessRecovery` 在 behavior CAS 后真实退出第一个进程，新进程以
独立 Hub／owners 从原 file-backed aggregate 续驱，核对原 bootstrap、key/fence/hash、单次预算和有序三 ACK。
`TestDriveRuntimeMappedHistoricalBehaviorRepairsAcceptanceAcrossRestart` 固定真实行为失败→精确 owner 修复→fresh
普通 all-of，四切点恢复不增加 provider／effect，原输入与全部来源准则不改写。confirmed repair 的续接消费反查
原匹配观察 prefix；assessment／Resume 新采样债务不复活已消费 directive，也不把旧观察提升为 current credit。
这些 private admitted startup／scripted provider 回归支持版本化用途执行，不开放默认 ImplementationWork，
不冒充公开 authoring fullflow、真实模型或 live 验证。

`runtime/dod-source-execution-proof` 只允许封存的 execution work-round/repair guard 反查用户确认的唯一原 DoD
来源，消费者普通证明仍独立合取。Application 添加 exact source predecessor；SM-2 从原 accepted semantic batch
反查 source 的 CurrentBindingRef、manifest/binding/focus 和普通 Definition purpose，不借用 repair 或退休 binding。
缺失／歧义／漂移均拒绝，不从 Runtime 文本选源，不开放默认 ImplementationWork policy 或 public availability。
完整合同与局部证据边界见 [Cross-Source Execution Proof](../../../../docs/00-core/runtime/cross-source-execution-proof.md)。

`runtime/goal-source-execution-proof` 独立支持经确认的 Goal/root work/repair 消费者到唯一原 DoD 的来源映射。
完整 Goal bytes 及规则随规格确认、startup/inventory 封存；原 DoD 普通当前验收处同时保留全文普通检查及
`GoalExecutionAssertions`，不生成 Goal 工作 CWI、工作轮次或自依赖。Bootstrap/fresh-load 从原 inventory/Profile
独立反编，SM-2 在普通证明后反查 exact current ordinary binding/accepted semantic batch 及真实原 work/repair。
SM-3 复用原 manifest/requirement/composite review/dispatch，SM-4 只重驱与交付；v1 仍拒绝 Goal，旧归档不升级。
`runtime_goal_execution_source_mainline_test.go` 固定真实 owner repair、CAS 切点恢复和 duplicate delivery 边界；
该 private startup/scripted provider 证据不开放默认 ImplementationWork 或宣称公开 fullflow/live 已通过。

`runtime/profile-deliverable-evidence-purpose` 将已确认的 required Profile deliverable 显式映射到唯一原 DoD
普通验收 consumer，不将交付来源伪装成 DoD。确认前封存并展示 Profile ID、deliverable ID、完整单 Profile
snapshot hash 和原 Description 全文；Workspace admission、bootstrap、seed、semantic binding 与重载分别反查
原来源。全 Profile 集合内交付 source ID 必须唯一；optional、重复、漂移、缺项和不符合当前 wire 的输入均拒绝。
source-check compiler 为两端保全 Profile 全文检查，consumer 合取自身全部原 DoD checks，材料重编同一来源。
consumer 的独立工作策略不授终验 credit，历史 behavior 只解锁精确 consumer，终验仍须普通 Definition
all-of assessment 与真实当前 owner observation。SM-1 不变，SM-2/3/4 复用原行为、验收及材料私有 CAS，
current union 不含历史输入／后像，预算及三 ACK 门禁不变。
`TestDriveRuntimeProfileDeliverableHistoricalAcceptanceOwnerCASRecovery` 覆盖真实 File/Shell/Git/Run/Workspace/Result
主链、行为／验收 CAS 前后恢复及 stale 撤销再验；
`TestDriveRuntimeProfileDeliverableHistoricalAcceptanceProcessRecovery` 覆盖真实进程退出、新 Hub/owners 与原
file-backed aggregate 恢复。二者采用 private startup/scripted provider，不代表公开 authoring fullflow 或 live。
Profile 的 `RequiredEvidencePurposeContractRef` 仅声明确认前必须封存的来源关系，空扩展不改变既有 Profile hash。
Workspace 在创作审查、确认及原 inventory 编译边界，从原 candidate Profile 认证原文和单 Profile hash；执行 owner
独立反编 exact candidate inventory 并核对 Definition/seed，拒绝协调重算 hash 或替换原文。新 Start/Restart 使用当前
Profile 的执行/证明方法，required 门禁核对用途身份、唯一完整关系及原 consumer 的适用性，不要求当前整体 hash 或
描述等于历史来源。coverage compiler 以原 inventory 全文生成已映射 deliverable CWI/端点，当前描述不替换原义务；
未映射声明仍按当前 Profile 编译。Bootstrap、facts、semantic request 与 aggregate 重载复用相同适用性/coverage 门禁。
缺失、歧义、退役来源或不可用证明仍在进入 Runtime 前阻塞；不在运行期补映射或升级旧 aggregate。
纯来源冲突通过 `runtime_source_obligation_conflict` 与具体 stage 交付，保留原 cause；启动前错误经 Workspace 执行请求
返回，不伪造 Run 诊断记录，不将 provider/owner I/O 原文并入这一公开错误类型。
`TestMappedProfileHistoricalSourceFourRealWorkRoundsThenOrdinaryAcceptance`
覆盖初始历史 File effect 后，同一文件四轮真实修改、零提前 validation credit、普通终验结算及 Git 后继，
以及普通证明 stale 后原消费者重验。`TestDriveRuntimeProfileDeliverableFourRoundProcessRecovery`
覆盖行为提交后退出进程，再由新 owners 继续四轮及终验，保留原 receipt 和预算。这些是确定性 owner 回归，
不替代公开十分钟 fullflow 或真实项目 live。

owner-fact assessment 的同 CAS handoff 使用刚裁决的 exact proof preimage，不能把新增 assessment sequence 当成
新 owner sampling。Definition／seed／activation／focus、receipt／evidence／applicability／semantic 和 catalog 必须
未变；唯一 committed dispatch／adjudication 与 assessment hash 逐项相同。后继或历史前像不能复用此窗口。
`biz/runtime/assessment_owner_fact_preimage_test.go` 固定 drift、duplicate、CAS 前中断／后响应丢失及重建，
原 receipt／budget 不变、单次 reopen 且无 terminal credit；不证明公开完整多焦点验收或 historical late settlement。

Workspace eligible candidate 的 immutable `RuntimeSourceObligationInventory` 随 Definition/seed/startup/hash
封存；Application 只编译 exact source checks，不创建运行期 authority。每项 verification 的 check identity
绑定完整 inventory、Definition、CWI、ObligationID、RequirementID、VerificationID 和原 Criterion/Declaration。
同 CWI 的全部 source checks 与共同检查进入原 validation requirement 的 all-of 集合，不增加可变闭包 ledger。
Workspace compiler、Runtime bootstrap、fresh facts 与 semantic request 逐次反查 exact
`ProfileID + EvidenceRequirementID + Scope` 及每个 DoD source 的合取声明贡献；库存自洽 hash 不免除适用性校验，
声明存在也不代表 owner readiness 或 proof。`runtime_source_obligation_applicability_test.go` 覆盖缺失、重复、错源、
无 proof operation、wildcard 冒充 exact recipe 与同版本重载；activationcore 回归独立证明启动／fresh facts 的拒绝落点。

inventory hash 的一次编码使用私有短字段缓冲，保留原 SHA256、长度前缀、字段顺序、cardinality 与完整原文字节；
不缓存 inventory 或校验成功，也不改变 SM-1～SM-4、预算或 availability。
`runtime_source_inventory_buffered_hash_reference_test.go` 保留原完整编码，边界／非法 bytes／长原文、重载、
后续漂移、fuzz 与分配对照固定同一身份；完整来源反证门禁仍逐次执行。

SM-2 仍独占 current binding、evidence credit、assessment、reopen 与 terminal；SM-3 持久化完整输入评审和
封存 dispatch，V2 每 source check 必须使用该源 Criterion 而非共同 CWI 或另一义务的文本。
SM-4 从 aggregate 派生完整源 closeout 并幂等交付；SM-1 lifecycle 无新增 transition。
纯 compiler 从 closeout inventory 重编逐源集合，current proof 缺 B、旧 binding 或 CWI 重开不能恢复 credit。
Result/UI 只读投影，不执行 proof 或重裁成功；当前 all-of 投影不报告独立部分源 credit。

`biz/runtime/source_obligation_test.go` 校验 receipt→assessment→terminal、A-only 拒绝与重载；
`biz/runtime_source_obligation_owner_mainline_test.go` 使用实际 File/Shell、Run CAS 和三 owner 交接，provider 为脚本替身。
各交付 owner 持久化后 ACK 丢失从独立 file-backed 前像恢复：保持原 seal、逐源 outcomes、ResultID 和 ordered ACK，
重复投递不增加 provider 消费；B 失败的 rejected closeout 也保持无逐源 credit。
Shell v5 多检查输入包合同归该 capability owner，不在 Core 硬编码 native grammar、软件栈或 adapter identity；
这些回归不代表公开 authoring、非 managed proof、真实模型或 release 验收。

`biz/runtime_execution_handoff_barrier_test.go` 验证 SM-1／SM-4 交接屏障：真实 Workspace handoff 已持久、
slot 为空而 Run 尚 active 时，合法 Restart 只能保留原 Run 的 replacement intent，不能首次激活第二 Run。
无 predecessor 的同请求正例可激活；空 slot Resume 不创建 Run，竞争 request identity 拒绝且不改持久前像。
owner 重启后的原 request 重放仍守住屏障，恢复只交付同一 seal／Result 和有序三个 ACK。
该回归不驱动后继 materialization，也不证明首次 activation 的手动／自动语义去重或真实 provider 验收。

`biz/runtime_restart_terminal.go` 补齐显式 Restart 的另一种交接前像：SM-2 已封存 terminal，SM-1 Run 尚 active。
Run owner 的 typed handoff 必须绑定当前已 claim 的 replacement request、完整 immutable intent hash 与 recovery generation；
SM-4 经真实 owner snapshot 反查 scope、stage、running claim 和剩余 replacement attempts，取得唯一 drive gate 后仅重投
原 `Result -> Workspace -> Run` terminal。不得再写 RuntimeTerminationRecord，不更改原 Decision、Failure、material seal、
Result、预算、receipt 或 CWI credit。原自动 terminal delivery intervention 保留，旧 attempts 不清零；单次同步交付失败
只返回 Run replacement 的既有有界恢复链，不新增自动 SM-4 lease。旧 gate/lease 尚在时拒绝并发抢占。
`TestRestartTerminalPredecessorOwnerMainline` 使用 file owners 和实际 Run recovery/三 owner delivery，覆盖 intervention、
Result 写后丢回复、冷 owner 恢复 running claim、有界 owner 失败、stale generation 和唯一后继 activation。
`TestRestartTerminalDeliveryRejectsUnclaimedOrStaleAuthority` 与 busy-gate 回归固定错源、错身份、预算耗尽及零状态变化。
这只证明 SM-1/SM-4 交接，不证明后继真实模型调用、Loop 业务效果或验收完成；SM-2/SM-3 权威规则不变。

### Semantic and candidate authority

`runtime/cwi-suspension/v1` 的安全暂停／普通重验／原后继恢复见
[CWI Suspension](../../../../docs/00-core/runtime/cwi-suspension.md)（仅作用于 SM-2，SM-1/SM-3/SM-4 职责不变）。SM-2 原 applicability-observation CAS
或 reconciliation-batch CAS
在后继持有唯一 current bound binding 时封存 `Facts.CWISuspensions` 的完整来源；current bound fence 本身不放宽。
若后继尚处于 cleanly unbound 状态（无当前 binding、无 repair 债务/失效/active semantic generation、且已完成或尚无 `ImplementationWork` round，例如 `ImplementationWork` 刚完成写盘后尚未建立 semantic binding），经同一 declared validation-only ordinary consumer、exact owner invalidation source 与无 unknown execution 检查后，直接清理当前 focus-scoped 临时权威并让渡焦点给已重开前驱，不伪造 `RuntimeCWISuspension`、不丢失已完成工作轮次／receipt／预算；当焦点退回未满足且无 binding 的单 CWI 游标（`Unbound`/`Planning` 对应的 Definition seed focus 或规范 `semantic-pending/<cwi>` 游标，或携带非空 `ReopenLineage` 的 `Reopened` 对应的 `semantic-pending/<cwi>`）时，`reactivateBindingFreeFocusPrerequisites` 按唯一 binding-free 游标不变量只移除 exact canonical retired focus-scoped ID 及其 `RetiredPrerequisiteObservations` 以便重新获取 fresh owner observation（绝不恢复旧观察结果），已绑定/已收敛/`semantic-focus-<hash>` 世代焦点、游标错配及篡改的 retired 记录保持 fail-closed。此外，SM-2 单一焦点推进入口 `advanceRuntimeCWIFocusWithSemanticPlanning` 在同一事务中衔接语义规划世代：当当前 sealed 语义世代的 catalog 仍有效且可规划闭包未变、accepted `CoverageOrder` 仍有剩余待处理项或已绑定后继时，直接沿原接受顺序（在原 `PendingCoverageIDs` / frontier 闭包内）推进，避免回弹回 Definition 序导致跨 slice 漂移或重复前置抖动；仅当世代已失效或 frontier 完成时才按标准资格序回退并经 `prepareSemanticPlanningForAdvancedFocus` 退休旧世代。存在 repair 债务、未决／失败工作轮次或缺失普通来源／真实 owner source 时仍以 `cwi_revalidation_source_unavailable` fail-closed。CWI reopen/binding-retirement/binding 谱系上限分别设为 `128`/`128`/`256`（与 `RuntimeHistoricalAcceptanceProofLimit` 对齐）。失效的历史来源经已声明的
AcceptanceCoverageWorkItemID 回到普通验收消费者，多条依赖边归并到同一消费者；多个独立的
validation-only ordinary 消费者各自保留 exact reopen 来源、fresh validation/assessment 与 owner 观察。
选择任务采用前向优先与分波次回归顺序：`RuntimeCWIIsDeferredRevalidation` 区分已收敛后被 `OwnerRevisionSet`/`ReopenedByEvidenceRefs` 延后重验的 `Reopened` 与当前焦点仍在进行的重绑定（`assessment_owner_fact_acquisition_settled` / `validation_failure_repair`），`RuntimeCWIDeferredReopenWave` 将前者按 `ReopenedByEvidenceRefs` 命中的重开波次记为 Wave `1, 2, ...`（后者及未完成收敛记为 Wave `0`）；`RuntimeCWIsEligibleForPlanning` 按 `(Wave, DefinitionOrder, ID)` 稳定排序，`normalizeUnselectedRuntimeCWIs` 在封存绑定时保真未选中的 `Reopened` 与未进入当前世代的 `Unbound` 状态（仅将进入本次 `pending` 的 `Unbound` 转为 `Planning`），`replaceRuntimeCWIFocusProjectionWithPending` 将非阻断重新入队的 focus 置于其余未完成 focus 之后，其余仍沿 Definition 顺序及原 eligibility；`runtimeSemanticPlanningFrontier` 按 `RuntimeCWIDeferredReopenWave` 划分同波次前沿（当从阻断前驱让渡进入高波次且仍有更低波次可用时仅收敛该阻断前驱自身），防止同 slice 的 `CompiledOrder`/LLM `CoverageOrder` 把已延后的重开项重新拉回未完成前向 CWI 之前或阻塞下一 slice；`semanticManifestIdentity` 将刚完成 `implementation_effect` 写盘并选定 `terminal_proof` 的未验证输出（`RuntimeImplementationWorkAwaitingTerminalProofAfterEffect`）以及在途焦点重绑定（`RuntimeCWISemanticRebindingPending`）锁定为单 CWI 前沿，经 `CompileRuntimeSingletonCoverageOrder`（0 LLM）确定性编译后直达当前 CWI 终验；当单 CWI 或已退休世代收敛并推进焦点时，`retainedSemanticOrderForAdvancedFocus` 对齐下一 slice 前沿的历史 `CompileRuntimeRetainedCoverageOrder` 保留序；`retireSemanticPlanningForCurrentReopenedCWIs` 仅当重开项涉及当前 `Manifest`、当前 `Focus`、其声明前置依赖或活动 `CWISuspensions` 时才退休当前语义世代。`source-change-precedes-and-refreshes-dod-validation` 模板屏障采用 `requireSourceSettled: false`。跨 CWI `EvidenceApplicability` 读取、reducer 前置及 provider session 阻塞在 `RuntimeImplementationWorkPurposePending` 期间暂缓，并在选择 `terminal_proof`、进入 `RepairDirective` 或失败路径时立即恢复；没有声明普通来源时明确
`cwi_revalidation_source_unavailable`，不继续请求 blocked 后继候选。暂停内后续正式失效观察追加受影响来源，
不创建嵌套暂停、不覆盖已完成 proof；全部当前依赖恢复后才续接冻结后继。
后继尚无 effect 时也可安全暂停；暂停时封存 evidence revision，后续真实 effect 不追溯改变暂停前像。
已有 frozen binding/effect/receipt/budget 和 repair debt 保留；新普通 assessment 与本轮 owner sampling 后才恢复，
旧 owner qualification 不复用。独立 coordinator 前像／写集与 aggregate/schema reload 双门禁反证来源。
`TestDriveRuntimeCWISuspensionRevalidatesOrdinaryPredecessorWithinOriginalBudget` 配对真实 File/Shell/Run/Workspace/Result、
暂停／恢复 CAS 前后四切点、原预算、单次 effect、来源篡改与三 ACK；scripted provider/controller 重建不冒 live/fresh-process。
`TestDriveRuntimeUnboundImplementationWorkYieldsToStalePredecessorAndResumes` 覆盖 `ImplementationWork` 首轮落盘触发共享普通验收消费者重开、cleanly unbound 让渡、普通重验后返回 Definition seed focus 并重新获取 focus-scoped prerequisite、以及切点恢复与三 ACK。
`TestDriveRuntimeCWISuspensionProcessRecovery` 在暂停／恢复 CAS 后真实退出进程，新 Hub/owners 续驱原 JSON，
保全 pause/receipt/原分配和消费；仍不是公开 authoring fullflow 或 live 模型验证。
`TestDriveRuntimeDurableDispatchBudgetRejectsUndeclaredPredecessorRevalidation` 保留原无普通来源输入作为明确失败负例。

- `RuntimeInternalEventValidationCandidateCompiled`（SM-3 私有事件）：当 `need_validation` 事务的已封存候选契约仅授权单一 `validation/managed_session` 配方、无歧义绑定与目标、无附加必填参数且零参数 conformance 约束时，确定性编译并持久化待核查的 `attempt 0`（记录 `CompiledValidation` 与原始 canonical `CandidateManifest` 前像，不创建 LLM `CandidateRequestSession`）；后续仍完整经过真实 owner feasibility 探针、`RuntimeInternalEventCandidateSealed`、`EvaluateRuntimeCompleteAdmission`、真实 Shell 执行及独立 LLM `need_assessment`，含任何歧义、多配方或已有 operations 会话则回退常规 LLM `need_validation` 路径。同时 `CompileRuntimeSingletonProofBatchWithHistory` 在多文件工作区下（即使 `catalog.TargetRefs` 含多个目标）只要存在单个 `OwnerSelectorRefs` 且与历史已接受的同要求 `consistent` `ValidationInputReview` 匹配，即可复用原审核目标而不触发重复 LLM `proof_batch` 调用；对无 `ValidationInputReview` 要求的已重开普通验证 CWI，当历史非编译 `proof_batch` 已在同声明／配方／操作下选定当前仍合乎边界的目标时，亦可通过 `singleton_unique_direct_validation_surface_reused_target` 确定性复用原目标；首次 `ValidationInputReview` 仍由 LLM 独立完成。
- **焦点修复隔离与确定性评估裁定（`Focus Repair Isolation` + `RuntimeInternalEventAssessmentCandidateCompiled` / `CompiledAssessment`）**：当当前单焦点处于在途修复事务（存在未满足 `RepairDirective`、targetless failure 观察、`FailureInputReview`、待生成 failure-repair 或 `RepairSurfaceConfirmations` 等，由 `runtimeFocusRepairInProgress` / `runtimeEvidenceApplicabilityDeferred` / `runtimeApplicabilityGenerationPendingForActiveScope` 判定）期间，SM-2 与 SM-4 暂缓对非当前焦点 CWI 的跨 CWI `EvidenceApplicability` 读取、prerequisite 拦截与 candidate session 阻塞（同时保持当前焦点自身的 applicability 与不变量严格有效），待当前焦点退出修复或结算后再在进入后续/终态交付前恢复全前沿 applicability 校验。对于无活跃故障/修复缺口、非 `owner_fact_acquisition`、非 `HistoricalBehavior` 交接、且至少绑定一条经评审 managed validation 证明同时不含任何未评审 `EvidenceKindValidation` 证明（全部 `validation` 证明均满足 `ValidationRecipeID != "" && len(ValidationCheckAttestations) > 0`）的单一绑定 `need_assessment` `definition_proof` CWI（覆盖 Wave 0 首次洁净结算、修复后无 `ActiveGap` 洁净结算及 Wave 1+ 重开回归重验；纯 `state_change` 或混合未评审验证证明继续走独立 LLM `need_assessment`），上游 SM-2 门禁 `CanCompileDeterministicAssessment` 与底层 `CompileRuntimeDeterministicAssessmentCandidate` 同步放行，当 `CompileRuntimeAssessmentEvaluation` 独立证实当前 owner 已接受证据与所需 owner facts 完整满足全部证明时，SM-3 通过私有事件 `RuntimeInternalEventAssessmentCandidateCompiled` 确定性编译并接受 `attempt 0`（记录 `CompiledAssessment`，rule=`owner_proof_satisfied` 与原始 canonical `CandidateManifest` 前像；若属于重开回归且同时具备 `ReopenedByEvidenceRefs` 触发与前次结算来源则一并成对封存 `ReopenTriggerRef` + `PriorSettlementRef`；不创建 LLM `CandidateRequestSession`），经既有 SM-2 `assess` CAS 结算并保留回退普通 LLM `need_assessment`（`TestCanCompileDeterministicAssessmentCoversCleanWave0AndPostRepair`、`TestDriveRuntimeDeterministicRegressionReopenedCWIZeroLLMCalls`、`TestDriveRuntimeDeterministicRegressionReopenedFailureSkipsCompiledAssessment`）。

- 输入维护的可执行范围以 Shell 的 [input-maintenance contracts](../../blocks/shell/readme.md#executable-input-maintenance-contracts)
  为准：已有 addition/repair 合同不授权通用验证实现替换。检查身份一致、普通 approval resolution 或外部测试通过
  都不能替代 LLM 对原准则与新验证实现的一致性评审；评审要求见下节。这不增加审批豁免或第五个状态机，也不允许
  通过泛化 repair route 绕过不可用的证明面。
- 普通 state-change 的输入保护由 capability owner 的 `InputTargetOwnerModuleID + InputTargetRefs` 事实经同一 manifest
  compiler 形成 `ExcludedTargetRefs`；三种 target policy（含 selector-only）共同执行。manifest 保留完整
  `MutationInputCatalogs` 前像，accepted attempt、dispatch target authorization、hash 与 restart fence 不得丢失或改写
  排除集合。只有 exact confirmed-validation `InputRepair` 可开放自己的单一 target，其余输入不开放；create-only addition
  与合法实现修改仍走原事务。普通 `RuntimeImplementationWorkContent` 同样经
  `RuntimeImplementationWorkContentExcludedTargets` 携带 canonical `ExcludedTargetRefs` 并在采集阶段跳过受保护输入写入可编辑 `Snapshots`，使受保护验证输入不进入普通可写 `Snapshots`（仅显式 `InputRevision` 解锁的目标除外）；当同 CWI 上一已提交回执轮次通过 `InputRevision` 修改了某个仍处于 `ExcludedTargetRefs` 中的受保护目标时，下一轮在保持 `ExcludedTargetRefs` 写排斥的前提下，通过 `RuntimeImplementationWorkContentReviewTargets` 在同一 manifest revision 边界只读采集该目标当前全文至 `Content.ReviewSnapshots` 专供 `PreviousRoundReview` 与 `ChangeReview` 核对 `before`/`after`；scope 采集、`observeImplementationWorkScope`、working/semantic 校验与 LLM wire 往返均强制一致性。Core 不解析文件名/语言，capability owner 不选择 SM-2/SM-3/SM-4 transition；SM-1 不变。
  这是普通修改准入，不是 LLM semantic review；越界重复只走既有 bounded candidate failure，不能制造治理 ticket。
- 验收扩展只允许与原 Goal/DoD 一致的补充和细化，并与原义务合取；不允许通过 approval、输入版本或外部参考
  覆盖原准则。测试实现不等同于验收准则，修改输入不能从失败本身推导授权。
- 若 Profile 声明的精确验证失败收敛路由设置了 `reopenImplementationWork: true`（且经 `RequiresStructuredObservation() == false`、关联 `ImplementationWorkPolicy` 与 `MaxAttempts` 校验），SM-2 在拒绝 receipt（或 `FailureInputReview` 结论为 `consistent`）后退休当前 `CoverageEvidenceBinding`（进入 `Planning` 与 `BindingRetirementLineage`）、在 `ImplementationWork.Reopens` 追加包含触发证据、路由哈希和 `AfterPurposeChoiceCount` 水位的不可变记录、清除前序 failure/directive 并将活跃 semantic generation 退入历史，从而在不擦除既有 `PurposeChoices`/`Rounds` 与预算历史的前提下重新激活同一 `ImplementationWork` 通道完成多轮修复与强制 fresh validation。默认 `software-dev` Profile 声明 `maxAttempts: 10`（且当 `MaxAttempts > 2` 时由 `NoProgressCount >= 3` 的 `validationFailureRepairBudgetExhausted` 边界阻止重复无进展空转，而不阻断跨阶段的真实正向推进），并为可由重新实施交付物收敛的失败类（`source_compile_failed` over-capacity、`validation_test_failure_unattributed`、`validation_failure_behavior_unobserved`、`validation_failure_reproduction_unavailable`、`validation_failure_sources_over_capacity` 与 `validation_input_compile_failed` `consistent`）配置 `reopenImplementationWork: true` 回退路由，同时继续保持 `validation_failure_input_changed`、`validation_failure_assertions_unavailable` 与 `validation_command_policy_violation` 的 fail-closed 终态门禁。shared contract 的
  `RuntimeValidationInputAddition.MatchesBinding` / `RuntimeValidationInputRepair.MatchesBinding` 对完整原始
  binding 执行唯一映射和别名冲突校验，不能在 normalization 去重后或首条匹配后认可输入维护。
  该检查仍由既有 SM-2/SM-3 owner-private transaction 消费，不新增 event、状态机、预算或组件写入入口；
  SM-1 与 SM-4 不变。`runtime_validation_input_identity_test.go` 覆盖独立补充、重复/替换/别名、排列、重复调用及
  序列化重载。身份一致是必要条件，不是自然语言语义一致证明；未有适用性证明的版本不得发布可用 proof。
- activation 只消费 Run owner 已封存的 `RuntimeBootstrap`。Definition startup input、Profile contract、provider selection、
  Soul/Skill/MCP/Memory snapshot 和 `StartupInputHash` 在既有 Run 中不可改写。
- semantic repair 请求的 C4 execution feedback 由本 owner 从 CWI reopen trigger、retired binding、sealed dispatch、
  committed execution 与 rejected owner receipt 反证后只读投影；不从 mutable failure 或最近 evidence 猜测来源。
  在新建 provider session 前核对来源，缺失时走既有 SM-2 `SemanticContractFailed` 私有事件，不伪造 physical call
  或 budget settlement。SM-3 仍独占请求/dispatch 事务，SM-4 只驱动读取，SM-1 不变；没有新增主写字段、状态或额度。
  同版本 fresh-load 重建 exact feedback，跨 owner 只通过原 typed semantic context；LLM 只渲染和校验 C4，不能选择动作。
  `biz/runtime/semantic_execution_feedback_test.go`、LLM feedback tests 和真实 File/Shell input-addition 主线覆盖来源、
  错源/重复/篡改、无来源零请求、稳定 prefix 与重启，不能据此声称一般 CWI 开发循环或真实模型目标完成。
- Profile identity 的共享纯合同必须保留全部声明供准入拒绝，recipe、required checks、metric、artifact、owner-fact proof identity、capability-state
  owner/kind/subject 均进入封存 hash。SM-2/3/4 消费完整当前 Profile，不从缺字段的旧 hash 推断等价；该防御检查不新增
  transition、operation、预算或 owner。验证见 `workorchruntimecontract/runtime_profile_identity_test.go`。
- required CWI 在 operation candidate 前必须由 SM-2 从 immutable Definition seed、typed owner catalog、SM-3 semantic document
  与 matching owner feasibility 封存唯一 `CoverageEvidenceBinding`。不存在 binding-free operation authority。
- 每个已 admission 且要求 validation 的 exact CWI 必须由 Application 本地纯 compiler 绑定 Definition revision、
  CWI/source identity、source-text hash 与 canonical exact declaration，形成 recipe-neutral
  `RuntimeValidationProofRequirement`。Profile wildcard 只是由 Application 施加到已 admission exact CWI 的声明模板；它可收紧
  quality、target/selector、owner-fact acquisition、repair 与 evidence/operation 上界，但不能贡献 current owner fact、recipe/native check、dispatch 或 credit；capability
  owner 从当前 typed ready catalog 选择兼容 recipe 并返回 exact per-CWI applicability binding。semantic provider 不能编写
  declaration/check，SM-2 也不能把 recipe ID、generic exit 0 或另一个 CWI 的 marker 提升为 proof。
- capability owner 可对尚缺 native check/input 的 exact requirement 返回 revision-bound preparation；它不是 Runtime authority。
  preparation 可携带 owner-authored `OriginalDiagnostic`，其 owner/revision 必须匹配 exact catalog，并进入 snapshot hash。
  SM-2 在既有 owner-fact exhaustion internal event 中把唯一 exact-current 原因封存为 terminal 的 audit-only cause；
  原因文本/code 不选择 transition、不增加 acquisition budget。fresh-load invariant 拒绝 owner、definition、requirement、
  catalog revision 或原文漂移，旧记录缺少该可选字段时不补写。SM-4 Result materializer 与 Application 只 detached 透传。
  只有 Profile 已封存的唯一 owner-fact acquisition/reobserve convergence 能使 SM-2 建立 receiving-owner prospective
  transaction；exact acquisition receipt 会消费对应的 create-only `TargetSelection` lifecycle identity，resource-change
  invalidation 不得重新激活或重发该 selector；receipt 后仍须 capability owner fresh reobserve、SM-2 私有 seal。Orchestrator 不解释 native protocol，
  Application 不自动生成跨 owner convergence，MCP typed validation 也不借用 Shell preparation。
- 不能通过 declared prospective acquisition 补齐的 exact validation requirement，由 capability owner 单独发布
  `ProofRequirementUnavailability`，不能伪装为 preparation。SM-2 在 current prerequisite 结算的既有私有事件/CAS 中，
  对没有原授权内维护来源的事实，以 `owner_fact_convergence_exhausted` 封存原始原因；先于 semantic request、repair directive 与新 acquisition。
  可维护结构观察仅按下述 input revision 合同进入已有工作；不把 owner 错误码或文本变成 Core 路由。
  binding-free cursor 只按 exact CWI 读取 immutable Definition owner-fact declaration，不回填 focus/binding。
  fresh-load 重验 requirement/catalog/owner/diagnostic；缺失或漂移 cause 拒绝。SM-4 只按既有 Result→Workspace→Run
  交付，无额外 provider/operation、acquisition/recovery budget 或新状态机。
- Goal/DoD、prospective constraint、required sequence 和 collective receipt 只支持 conjunctive `all_of`；不存在
  `one_of`/`any_of` terminal escape。Definition gap 只能进入专用 clarification transaction。
- provider-facing manifest、closed JSON Schema、strict decoder、single evaluator 和 owner feasibility 共享一个 sealed
  `RuntimeCandidateContractManifest`；`RuntimeOperationRequiresTargetRefs` 是 SM-3 manifest 编译、LLM candidate schema（`minItems: 1`）与 SM-2 receipt/binding 校验共享的唯一 targetRefs 必需谓词（非空 `exact_target` 与之保持一致，要求提供 `targetRefs`）。Orchestrator 从该 manifest 纯编译 `RuntimeCandidateWireContract`；required slot 仅由
  `requiredOperationRef` 选中，auxiliary rule 仅由 canonical kind 选中。唯一 reachable variant、所有 reachable
  authorization 共有的 singleton binding、required cardinality-one singleton target 和 fixed parameter 均本地派生；
  unreachable variant authorization 不扩大 wire。LLM wire 不包含非-`null` 本地派生值或 operation ID/dependency（在 `strict: true` 阶段级 wire 合同下，不适用或由本地派生的已知字段及 `parameters[]` 未选类型槽位允许显式 `null`，无 provider 参数时使用 `"parameters": []`，绝不改写原始文档 bytes）；本地 compiler
  唯一派生完整 DTO、identity 与 graph。
- owner catalog 可提供 typed target-parameter preimage。SM-3 将完整 bounded existing target literal 或 prospective 无
  preimage 声明封入 manifest/wire/hash，并在选定 singleton target 后纯派生 exact 参数；provider echo 必须拒绝，owner
  ingress 仍重验 catalog/freshness。Core 不解释参数的业务含义，不重新观察资源，也不新增 owner/correction authority；
  nil/empty 扩展保持旧 archive identity。动态声明只影响 C3。
- SM-3 的 ExpectedDocument 固定封存当前 `OperationsContextEncoding=operations/cache-layout` 或
  `SemanticContextEncoding=semantic/shared-work`。所有新请求、reload、recovery 和 correction 使用同一当前合同；
  空值、旧选择字段或不支持的编码直接拒绝，不保留 renderer 版本表、继承分支或自动请求升级。
  exact ExpectedDocument、manifest/wire、原始会话身份、预算及 attempt 仍由私有 writer 在 CAS 前核验；
  SM-4 只重驱已持久事务，不重建权威，SM-1 生命周期及 SM-2 准入不变。
  C3 的等价 schema 子树引用、Focus 引用与 workContext 收敛均须可精确展开回完整输入。
  `semantic_cache_renderer_test.go` 与 `runtime_operations_renderer_test.go` 核对当前编码、重复、reload 和原请求绑定。
- `runtime-candidate-parameter-cardinality/v1` 仅处理完整原文中重复的已声明 provider 参数。strict decoder 保留原首错；
  完整 bounded 文档的 bytes/SHA256、每 operation exact wire identity、scope hash、全部参数 name/type/indexes 和单次值 hash
  成为 SM-3 纯事实。未知字段/类型、动态参数、缺 slot/required、重复 slot、歧义 JSON key 或超界不能产生部分纠错事实。
  `consolidate_parameter_entries` 只打开既有 attempt1：保持操作顺序/数量、slot/kind/variant、target/binding、完整参数集合，
  只有重复 name 的值可重新生成；非重复值必须精确保持。Core 不解释文本编辑、不去重/选择保留值、不修改原文。
  完整后继仍须通过 manifest、owner conformance/feasibility、preimage 和 seal；零局部派发、零终验 credit。
  fact 参与 observation/witness/session hash、raw clone 与 fresh-load；nil 扩展保持既有失败 archive identity。
  CAS 失败/响应丢失/重启不增开修订身份；attempt1 再失败仍 `candidate_retry_exhausted`，预算与四状态机边界不变。
- operations ExpectedDocument 持久化 exact `WireContractHash`，request session 保留 manifest identity；任一 framing 为单一
  JSON object 的 completed document
  进入 accepted 或 rejected candidate attempt 时，都在关闭该 attempt 的同一个 owner-private CAS 中封存 exact
  `CandidateManifest` body。prepared/recovery restart 从 current sealed authority 重编译；
  attempt 0/1、duplicate 和后续 fresh restart 从 exact body 重算。编译错误、缺失或漂移在 provider 前 fail-closed。
  Orchestrator 仍是 admission/attempt/retry/seal 唯一 owner；LLM block 只渲染该合同并返回 opaque document fact。
- Orchestrator 的 typed candidate command保留完整owner facts用于LLM owner的本地integrity/freshness核对；这不授权把raw
  admissibility catalog、prerequisite ledger或无关capability展开给provider。operations C3的operation vocabulary仍只来自
  sealed manifest，supporting context由LLM owner按该manifest有界投影；任一manifest snapshot ref无法绑定同一canonical
  typed fact时，LLM owner必须在physical submission前fail closed并返回事实，不得修改SM-2/SM-3 authority。
- core reducer 只读取 typed feasibility/status、sealed operation descriptor 与 Profile declaration；capability owner 的私有
  diagnostic code/prefix只作为 original diagnostic 保真，不能选择 failure class、repair owner、retry、governance 或 terminal。
- validation-failure convergence 的 `Routes` 是 exact trigger lookup table，不是 terminal alternatives。SM-2 用完整
  `(owner, operation, diagnostic class, evidence target type, owner code)` 查唯一 route；匹配后只编译该 route 的唯一 owner
  catalog/surface。无 route 时，在提交 rejected receipt 的同一个 private event/CAS 中退休 repair authority并封存
  `validation_failure_repair_route_unavailable`，零 semantic/candidate provider、capability effect、governance 或 SM-4 wait。
  structured observation 只有匹配 route 才进入 owner confirmation；`existing_owner_scope` route 缺少 observation 时在同一 receipt
  CAS 封存 `repair_surface_unavailable`，不得调用 semantic provider。只有 `prospective_owner_target` exact route 可在无 observation
  时进入 bounded semantic repair fallback。repair-purpose provider document 返回 Definition gap 时同样走
  `repair_surface_unavailable` private terminal，不得创建 Definition clarification ticket。observation diagnostic hash 绑定完整
  route 字段与 sealed validation scope，并在 receipt admission/fresh-load 从 immutable owner receipt 重算。该 scope 只能来自
  matching operation execution 的 `AdmissibilitySnapshotID + AcquisitionBinding` 所绑定、已随 dispatch 封存的完整 Shell-owner
  catalog `TargetRefs`；per-operation target authorization 只裁决 validation entry，不能代替 diagnostic scope。
- Shell producer、marker/tool 完整 union、shared typed observation 与 File confirmation 采用唯一
  `RuntimeFailureTargetObservationMaxTargetRefs=16`。超界不取子集：原 stage/conjunction/raw 保留完整事实，
  `ValidationFailureDiagnostic.TargetRejection` 保留封闭 code、拒绝边界的候选计数和同一 limit；错误 marker、越 sealed scope
  与超界分别拒绝，不生成 observation 或 repair authority。该诊断字段纳入 clone/hash/receipt 完整性，
  不改变 SM-2 exact route、confirmation、权限或预算。多个必要文件沿同一 dispatch 内多个独立 File operation
  提供逐文件前后像和 executionKey/fence/receipt；不得用多目标 aggregate hash 代替真实版本边。
- 验证输入补充仍由同一 SM-2 receipt/reopen/seal 私有事件处理：exact prospective Profile route 的
  `RequireInputAddition` 要求 owner typed `InputAddition` 精确匹配 completed dispatch 的原 required/native binding，且没有
  existing supplement。缺失/错配同一 CAS 终止，不回退任意文件修复。SM-3 schema/proposal 只允许一个 exact new input；
  创建只结算中间 state-change，必须 fresh owner catalog → 新 binding → 原/补充检查 all-of 才可获 validation credit。
  owner-authored `contentContractRef + contentRequirements` 只作为 bounded typed value 进入 input/hash 与 C3/C4，不由 Core
  解释语法；既有补充输入无效时不允许新 acquisition 穿过 fresh-validation 的 Definition-proof seal guard。
  SM-1 不变；SM-4 重启/投影不能推断该合同。`validation_input_addition_test.go` 覆盖 duplicate/stale/restart、无效合同、
  exact target seal 与创建零 credit；`default_native_validation_integration_test.go` 校准真实 File/Shell receipt 和 matcher。
- criterion-preserving 输入修复复用 confirmed-validation transaction：Profile 的独立 `RequireInputRepair` route 必须匹配
  rejected receipt 的 typed `InputRepair`、原 required/protocol/native/supplement binding 和唯一 input target；普通实现 route
  不可借用该事实。SM-2 初次 decision 与后续 directive 均按 exact route 限制 kinds，不从 capability union 扩权。
  File 确认 existing regular target 后，SM-3 manifest 封存同一 bounded delta，最多一项 operation；File feasibility 的
  ReplayProof 必须证明 exact before/after hash。manifest、pre-seal commitment、source receipt 与 execution proof 在
  final seal/fresh-load 逐一核对，缺失、替换或放宽均拒绝。repair 零 validation credit，仍由原 SM-2 私有事件转 fresh all-of；
  不增加 repair/recovery budget，不修改 SM-1、旧归档或 sealed startup，SM-4 只恢复该 transaction。
  `biz/runtime_validation_input_addition_mainline_test.go` 的 compile-repair 场景覆盖真实 File/Shell、5 个 crash cuts、
  零额外 provider 调用与终态归档 tamper；`biz/runtime/validation_input_repair_test.go` 校准 exact feasibility proof gate。
- candidate proposal 持久化后，SM-3 必须按 manifest-declared `CandidateConstraints` 的 kind 获取 exact owner fact。
  constraints 是 operation-level 与 selected variant-level 的合并合同；无 variant 的 operation 同样受约束，不能创建虚拟 variant。
  已声明 dynamic constraint 的 operation 在缺少 owner admissibility 时禁止走 static capability seal lane。
  `parameter_shape` 在 ordinary feasibility 前通过 typed conformance command 完成，owner 只复用自身 parser/matcher 返回封闭
  outcome/shape且不读写 workspace；`target_applicability` 只能由 ordinary typed feasibility 对 current target/revision 返回
  `candidate_constraint_violated`。两者均以 `attempt + LogicalRequestID + operation + manifest constraint` 持久化 restart fence；
  `nonconformant` 或 applicability violation 与 attempt closure 必须在同一个 private event/CAS 中原子提交，
  `owner_contract_defect` 直接 fail closed。没有声明相应 constraint 的 operation 不发 placeholder call或开启 correction。
- failed attempt 保留 feasibility fact 时，同一失败 CAS 必须保存 exact owner catalog preimage。历史 reverse proof 使用
  sealed manifest snapshot ref + catalog self hash + operation/owner/acquisition/revision；不得读取新 catalog 重建旧拒绝。
  pending attempt 仍只认 current catalog；历史 preimage 不进入 admission、provider projection 或 dispatch authority。
- SM-2 ordinary infeasibility failure 与后继 `equivalent_authority_no_progress` terminal 必须保留 exact matching
  invalidated attempt 的 `OriginalDiagnostic`。guard code 与 owner cause 是独立事实；保留诊断不授权额外 provider、
  correction、repair 或 successor。Application/TUI/Web 只能投影原始 owner、code、target 与 message。
- ordinary owner infeasibility 在当前 binding purpose 为 `validation_failure_repair` 时不得走会清空 directive、保留 binding 的
  通用 failure 路径。Orchestrator 必须在同一个 private event/CAS 中 invalidates candidate、以 exact owner observation 退役该
  intermediate binding，并形成有界 `repair_surface_unavailable` terminal；duplicate/restart 不得重复退役或消耗 effect/budget。
- JSON Schema response format 是可选 transport acceleration。format on/off 都必须经过同一 local decoder/evaluator；format
  failure不授权第二次无 format physical call。
- incomplete/empty/invalid framing 是 no-candidate fact，只使用 request-session whole-document recovery，零 candidate attempt/C4。
  只有 complete-object schema/contract 与 semantic rejection 进入对应有界纠错账本：`operations` 保持 `attempt 0/1`
  （`RuntimeMaxOperationsCorrectionAttempts = 1`），只有 persisted typed correction witness 可开启 attempt 1，且 attempt 1 任意再次拒绝 final；
  `semantic_plan`（`RuntimeMaxSemanticCorrectionAttempts = 3`）支持 `Attempt ∈ [0, 3]` 有界多步纠错，按最新一次拒绝
  `Rejections[len-1]` 生成与当前 `Attempt` 绑定的 `RuntimeSemanticCorrectionDirective`（独立 `LogicalRequestID` 与
  `executionBudget.semantic_correction` 预留结算），**并强制同违例/震荡早停门禁**：只要连续或跨轮重复出现任意历史相同规范化
  `SemanticViolations` 集合（`RuntimeSemanticViolationSetEqual`），立即 fail-closed 终止（`semantic_plan_correction_stalled` →
  `FailureClassCandidateExhausted`），绝不空转；`Attempt = 1..3` 统一复用 `Attempt = 0` 的冻结 `BaseFrozenInput`（`C0–C3` 零漂移）。
  transport/document recovery、owner feasibility、repair 与 governance budget 不得借用该 attempt ledger。
- manifest v7 静态约束普通 durable candidate 的 `(OwnerModuleID, canonical TargetRef)` cardinality 为 1；只有 exact
  `RequiredOperationSequence` 可声明同 owner/target 例外。operation-set correction 必须保持原 owner/target 覆盖与非冲突
  operation 不变，只收敛 exact 冲突组。strict decoder、single evaluator、correction witness 与 final seal 必须
  调用同一 manifest-only 校验，不得根据 mutable facts 重算。
- single evaluator 必须在任何 owner probe 前继续执行 sealed activation 的 executable parameter、per-kind variant 与 effect
  policy fence；final dispatch admission 只重复同一组校验，不能首次拒绝已持久化 proposal。某 kind 的 variant allowlist 是普通
  accepted variants 与 exact required-sequence variants 的并集；其它未声明 variant restriction 的 accepted kind 不受影响。
- owner candidate constraint violation 也只使用同一 attempt 0/1 ledger：C4 仅携带 sealed constraint ref/path、封闭
  actual/required shape及 bounded target observation；attempt 1 在再次调用 provider/owner 前必须证明 constrained parameter value 已
  变化。static shape 只能由新的 owner conformance fact证明，dynamic applicability 只能由新的 current feasibility observation 证明。
  第二次 violation final，不能借 ordinary feasibility/no-progress 另开 retry。
- manifest v7 的 operation/variant `ValueRules` 是 provider-safe 纯合同，不是 owner observation。strict decoder、single evaluator
  与 final validator 在 owner I/O 前复用同一实现；SM-3 只凭 exact rule ref/path 与 closed shape 封存一次
  `operation_value_rule` witness。attempt 1 只允许规则末端参数发生语义变化，还原该参数后必须与 attempt 0 的完整 candidate
  execution-semantic shape 相同，并重新通过全部 selected rules；raw value 不进入 C4，能力 owner、SM-2 与 SM-4 均不取得
  correction transition authority。
- `undeclared_prerequisite` provider document 必须携带 CWI-bound typed `PrerequisiteClaims`。Orchestrator 在 private event/CAS 前只调用
  pure `EvaluateRuntimeDefinitionGapAdmission`，按 sealed proof obligation 与 owner catalogs 区分 already-satisfied、
  declared-with-acquisition、declared-unresolved 和 genuinely-undeclared；只有最后一类能提交
  `RuntimeInternalEventDefinitionGapObserved`。其余分支复用普通 semantic correction ledger，零 governance/ticket/operation effect。
- proof batch 的 `RequestLogicalID` 是 immutable semantic generation identity；有界 semantic correction
  （`Attempt ∈ [1, RuntimeMaxSemanticCorrectionAttempts]`，上限 `3`，`semantic_plan_correction_stalled` 防重复/震荡早停）只推进 ledger 当前 provider
  request-session cursor（独立 `LogicalRequestID` 与 `semantic_correction` 扣减，复用 `Attempt = 0` 冻结 `C0–C3` 前缀）。accepted document hash、owner fact、SM-2 seal 与 fresh-load replay 都必须绑定同一 batch identity，
  禁止 seal 从 ledger cursor、最后一个 session 或下游 projection 选择 generation。
- semantic coverage-order、proof-batch 与 correction 私有事件只封存请求意图；统一 request path 在 causal context/content 和
  LLM rendered preflight 通过后才 CAS 创建 session。新请求预检失败由既有 SM-2 semantic failure 终止，零新 session、
  physical call 或预算 allocation；不伪造结算以调用 provider-terminal。精确 persisted session 绑定原预检的受限完整输入索引（bytes/SHA256），SM-4
  重驱读取原冻结载荷，不按当前文件、预算或新内置合同重渲染；SM-3 仍重验完整 session/expected-document 身份。prepared 继续首次提交，submitted-without-outcome
  只封存 unknown，document-complete 只本地准入。`biz/runtime_semantic_preflight_test.go` 覆盖真实 LLM 渲染拒绝、三个入口、
  session/submitted/document-complete CAS 前中断和 CAS 后响应丢失；SM-1 owner、现有预算与跨 owner 合同不变。
- semantic ExpectedDocument 由 `biz/runtime/semantic_request_contract.go` 的同一 owner-local 纯投影供 rendering 与 session
  writer 复用；writer 在 fresh-load 后反查当前 ledger logical request、active batch/CWI/order、修正身份与 output/recovery
  budget，新建和复用一视同仁。required/order-accepted/proof-batch-document-accepted 不授权 session，旧预检结果不能
  补写身份后入账。`biz/runtime/semantic_request_contract_test.go` 覆盖 owner 准入、精确 batch 和同版本重启复用。
- accepted order 内 `EligibleFocusProjected` 推进 current CWI 后若产生新的 semantic prerequisite，Orchestrator 必须先通过
  typed owner command/result 与 SM-2 private event/CAS 结算，再从 fresh authority transaction 编译下一 proof batch 和
  `RequestLogicalID`。pending 窗口不得创建 request session、调用 provider 或扣减 budget；provider 前 guard 只是 fail-closed
  防线，不能替代 batch identity 之前的 owner-fact convergence。
- missing/empty required field 必须 schema-first 封存 `field_absent -> field_present`；required field（含 non-nullable `operations`/`parameters`/必填 `targetRefs`/`bindingRefs`/必填 `assessment`/`governance`/`semantic_plan` 字段）已存在但为 `null` 或错误
  JSON type 时封存 `<actual_type> -> field_present`，并由 diagnostic 的 `Required`/expected type 证明 schema rule。两类情况都不能
  把 strict decoder 的 field/type vocabulary 当作 target/binding alternative。顶层禁止/未知字段（`$.<field>`）、操作级本地派生/未知字段（`$.operations[i].<field>`，含 `locally_derived_*`）及参数级禁止/本地派生/未知参数（`$.operations[i].parameters[j].name` 与 `[name=...]`）均按唯一 `remove_forbidden_field` 与 `schema_field(<rejected> -> field_absent)` 封存，不与操作语义目标混用；attempt 1 省略上述禁止或本地派生字段并重新通过同一 strict wire decode 即证明跨越 witness（非允许顶层 `summary` 除外，普通 display-only `summary` 仍不得作为重放豁免 witness）。strict decoder 一旦选中 operation wire rule，必须把
  `wireContractHash + operationIndex + requiredOperationRef|operationKind + variantId` 作为
  `RuntimeCandidateWireRuleIdentity` 随 diagnostic 封存；SM-3 只能用该 exact identity 选择 manifest operation，禁止从 `Actual`
  或单 operation manifest 推断。failed attempt 的 diagnostic/correction pair 在 CAS 与 fresh load 都校验 manifest body、wire rule、
  objectives、objective↔witness-dimension、path、actual/shape；attempt 1 必须让完整 document 重新通过 strict typed admission，
  任何 lineage mismatch 零 provider/dispatch/effect。
- fixed declared parameter 被错误放进另一个 `parameters[]` entry 时，SM-3 只封存 provider-safe
  `parameter_entry_encoding` facts 与 `reencode_parameter_entries` objective；不得把合法 parameter 解释为 forbidden-field removal，
  不得本地改写原文后 admission。attempt 1 必须把全部 misplaced parameter 形成独立 named typed entries并重新经过同一 strict
  admission；diagnostic/witness 的 index、kind、container、name、type、manifest 或 hash 任一漂移都在 provider/effect 前拒绝。
- accepted candidate 在 effect 前必须同时持久化 candidate attempt、admission target/binding/recipe commitment、
  `SealedDispatch`、operation execution key/fence 与 `DispatchAuthorityHash`。fresh load 从原始 manifest/document/owner fact
  preimage 反证，不从 current mutable facts重编译。
- assessment purpose 在候选构建和历史 accepted-attempt 校验中共用纯合同解析：先唯一 exact-match binding preimage，再解释该
  obligation 的用途。合法的 current/history repair generation 不污染另一证明的 assessment；匹配 repair-only 的 assessment
  仍拒绝。index 仅 invocation-local，不新增状态机、owner、持久化字段或归档回填，SM-2/3/4 仍只消费本 owner private event。
- semantic repair 的 target-free fresh-validation directive 同时覆盖 binding-free 与重新 sealed 窗口。SM-2 不得在前者用
  generic missing-evidence 覆盖它，在新 validation accepted 后也不得继续保留它；该 evidence CAS 消费 handoff 后才进入
  assessment。SM-3 admission、replay fence 与 aggregate fresh-load 共用 `semantic_repair_continuation.go` 的旧 binding、
  candidate manifest、完整同-dispatch receipt/evidence 反证；旧 closure targets 只留作因果审计，不约束新 Definition 验证目标。
  `consumeSemanticRepairFreshValidationReceipt` 在原 ordinary validation receipt/evidence CAS 内反查唯一
  manifest、closure、当前 binding、completed execution 和原 receipt key/fence/hash，并独立重编旧 repair handoff。
  accepted/rejected 均消费准确续接；只清旧 directive，尚未采样的当前依赖仍阻塞 credit/assessment，不能恢复旧 credit。
  `semantic_repair_receipt_consumption_test.go` 复用原 sealed repair fixture，覆盖来源缺失／漂移零变更、非匹配
  receipt 零消费、完整 CAS 前失败／后响应丢失、JSON 重载及重复零写；真实 owner 回归另校准正常恢复。

semantic request 的 `CoverageProgress` 由 Orchestrator 从当前 aggregate 纯投影：总量使用完整 sealed CWI inventory，
明细仅限当前 manifest/batch，并保留 scope、state/evidence revision 与 hash。当前证据引用数、重开次数不代替
SM-2 的验收状态或 fresh proof。请求前检查 owner facts 完整性，非法来源沿既有 SM-2 私有 failure 处理，不创建新
provider session/allocation。LLM 仅负责 typed 校验与 C4 完整渲染；SM-4 重启重新读取同一 owner，不存第二份账本，
SM-1、原准则、dispatch/repair/预算权限不变。

适用 purpose/proof 请求的 `ExecutionHistory` 只从本 owner 验证过的 aggregate/receipt ledger 投影最近 16 条已提交回执，含总量、
省略数、提交序号、原 binding CWI、owner/kind、receipt fence/hash、target/effect/changed 与 typed validation 事实。
全量来源先检查，再选择有界尾部；不能忽略窗口外坏记录。已完成且不在当前 batch 的原 CWI 仍可作为历史工作观察，
但 bound CWI 和 owner accepted 不产生当前 credit，也不能替代 exact repair origin。无回执的在途/unknown execution
不在此计数内，不授权重试。所有值仅进入 C4 并逐值校验；SM-3 新 session 前的来源失败沿原 SM-2 semantic failure
处理，SM-4 仅重投影，SM-1 不变；无新增账本/状态/预算/操作权限。`biz/runtime/semantic_execution_history_test.go`
及真实 File/Shell input-addition 主线覆盖来源拒绝、成功工作反馈、零虚构验收与同版本重启。

`ExpectedEffectScope`/`RequestedTargetRefs` 分别只取原 sealed execution/operation，与 receipt observed 值分开。
历史及 exact repair feedback 复用 `ProjectRuntimeSemanticExecutionDiagnostic`，从原 receipt feedback 保留
owner/class/code/signature、revision、来源 hash、truncated/redacted 及可选 typed validation diagnostic；修复来源
不得缺失 diagnostic。只读投影不包含 message/reason/preview、私有 detail ref、输入维护或治理权限；自报退出码
不证明检查执行或验收通过。SM-2/3/4 的私有 writer、CAS、预算、状态和调度权限不变，SM-1 无变更。

semantic `ExecutionBudget` 从同一 exact revision 的完整 aggregate 只读派生：复用既有 budget view 的两个 Run 物理
维度、current/history semantic batches 的原 CWI 消费，以及原 accepted dispatch lineage 的逐 CWI durable seal
用量/剩余额度；治理续派不重复占额，失败/失效不退款，不复制 token/repair scope 或持久化第二份计数。
SM-3 新 session 前组装、来源失败沿原 SM-2 semantic failure；SM-4 只重投影当前快照，SM-1 不变。快照先于本次
submission，后者仍独立预留；unknown 保守占额，已消费批次不因退休/重启退款，null 附加 cap 不表示无限工作。
LLM 仅 C4 完整渲染/校验，无 action/credit/预算权限。`semantic_execution_budget_test.go`、原 proof-budget CAS/history
矩阵及真实 File/Shell 主线覆盖 pre-submission 对账、same-version reload、duplicate、unknown 和稳定前缀。

### Validation-input consistency review boundary

The SM-2 semantic fresh-validation guard requires the exact canonical
`validation-failure-repair/<focus>/<attempt>/fresh-validation` identity. A settled semantic reopen lineage can remain
after a later same-binding confirmed repair; it does not make that newer confirmed handoff a semantic continuation.
SM-3 receipt consumption must use its own existing lineage proof, and SM-4 reload/replay retains that distinction.
The checks do not add a transition, forgive a missing receipt, change the original criteria or grant credit; SM-1 is unchanged.

On an aggregate-backed SM-2 reduction, an exact confirmed-repair fresh-validation directive is retired only after
reverse-proving its completed repair transaction and the existing accepted-validation applicability consumption.
This also applies while another prerequisite remains pending. SM-3 preserves the original dispatch/receipts, and
SM-4 reload cannot resurrect the consumed handoff. A historical consumption does not settle fresh sampling debt,
restore stale CWI credit, clear a different directive or forgive missing/tampered observations.

Similarly, once a `validation_failure_repair_settled` semantic handoff is consumed by fresh validation on a
post-settlement binding (`BindingLineage` entries strictly after `ReopenLineage`'s `PreviousBindingRef`, or a distinct
`CurrentBindingRef`), later SM-2 binding retirements (`validation_failure_input_conflict` or
`validation_failure_implementation_work_reopened`) and subsequent revised bindings keep that handoff irreversibly
consumed. Missing `RepairDirective` before consumption, pre-settlement validation facts, or retaining the consumed
`validation-failure-repair/.../fresh-validation` directive after consumption still fail closed.

SM-3 request context may carry the optional `runtime/validation-generation-context/v1` capability-owner observation and
exact source-check mapping. The catalog snapshot covers all observed bytes, identity and completeness outcome; LLM C3 projects
only current preparation/batch members, once per surface. Core does not select project languages or files. This is
request context only: no new SM-1 transition, SM-2 credit/retry, SM-3 write surface or SM-4 recovery authority is introduced.
In particular a conflict report still follows the failure boundary below; generation context does not authorize input
replacement or turn a rejected review into a validation execution failure. Historical raw clones detach the new fields.

验证输入的一致性允许交由 LLM 评审，不要求用户逐项预先确认，也不要求外部参考实现。原 Goal/DoD 仍是唯一基准；
新增验收只能一致地补充、细化，并与原义务合取。LLM 必须评审原准则与准确输入内容，而不是仅复述候选自身的符合性声明。
评审是语义判断，不是确定性等价证明，也不是验收通过事实。

| 完整评审结论 | 唯一合法后续边界 |
| --- | --- |
| 一致 | Orchestrator 校验完整逐项映射、原准则、输入内容身份及当前 request 后，才可由 SM-2 私有事件认可相应绑定；仍须实际执行和证据验收 |
| 冲突 | 不得绑定或取得 credit；只能在已有预算与授权内生成保留原准则的新候选，或明确失败，不能请求审批豁免冲突 |
| 无法判断 | Orchestrator 封存具体未决问题，经既有 typed governance 协作由 Decision owner 创建阻塞 ticket；LLM 不创建票据或修改 Runtime 状态 |

评审身份必须绑定 workspace/run、sealed Definition/startup input、原准则来源、待评审输入的 exact 内容版本和 request。
输入变化或评审过期不得复用“一致”结论。ticket 必须保留相同身份、未决准则和所需信息；ticket 处理结果仅补充事实，
不能改变原准则或直接授予验证 credit，继续执行前必须重新评审适用的准确输入。Decision 独占 ticket 生命周期，
Orchestrator 独占 SM-2～SM-4；恢复、重复结果及重复 ticket 请求必须沿持久化身份幂等处理。

超时、传输故障、空响应、解析失败、缺少逐项结果和身份不匹配不是业务“无法判断”结论，不得直接制造 ticket；它们遵守
既有 request recovery、document admission 和预算合同。ordinary Definition gap/repair 路径也不得猜测评审结论。
生产接线复用 `semantic_plan/proof_batch`，不新增请求种类或状态机。capability owner 的 proof binding 可声明
`InputReview`，封存 activation 选择的 唯一当前 `validation/input-consistency`、完整输入字节/hash、原 required checks/native mapping；LLM
只返回 `validationInputReview` 的逐 check 的 `consistent|conflict|inconclusive`、reason 和逐 obligation 的 input refs。
缺项、重复项、未知字段/结论或身份漂移仍是 document admission error。完整报告持久化后，SM-2 的
`SemanticFeasibilityRequired` 私有事件在 proposal feasibility probe 前分类：一致才进入既有 feasibility/binding seal；冲突走已声明的原准则保留维护路径，或明确失败。

v2 必须由新 activation 的 `RecipeInputReviewProtocolRef` 显式声明，并在 owner-confirmed recipe、catalog、manifest 与
dispatch recipe commitment 中保留。空值沿用旧 owner 协议；不得省略、降级或把 v2 注入未声明的 recipe。
v2 每个 check 另含至多 16 个 `obligations`：原文 `criterionText`、`covered|missing|conflicting|unknown` finding、reason 和
input refs；完整报告 JSON 至多 32 KiB。摘录必须共同覆盖原 CWI 准则全部非空白字符，不能省略限定词或合取项。
该门禁证明文本来源与覆盖完整，不证明断言蕴含准则；语义仍须独立评审，真实验证与 assessment 仍不可缺。
check conclusion 必须与 findings 一致，missing/conflicting 优先于 unknown。只有全报告的非一致项均为已确定的覆盖遗漏时，
SM-2 才使用 `validation_input_review_coverage_incomplete` 区分缺项；真实冲突或混合不明不能被标记为纯缺项。
此分类仍为明确失败，不是 create/patch/supplement 或 retry 授权；不能伪造 validation receipt 接入已有 validation-failure
repair route，不能改写已发布输入、改变原准则或发放 credit。

完整无法判断经本地 governance dispatch（无额外 LLM 调用）封存 `provide_validation_input_facts`，由 Decision
创建 `runtime_governance` ticket。`provide_missing_info` 必须提供非空、完整 UTF-8、最多 2048 bytes 的事实摘要。
SM-2 验证 exact ticket/request/report lineage，在同一个 resolution CAS 中以 `input_review_information` 保留原 semantic
generation，重入 `required`；SM-4 只交付 continuation。新 manifest 仅携带准确 subject 的 preceding resolution facts，
使用新 logical request 重新评审；不改写 Definition/startup、旧报告或历史证据，也不授予 CWI credit。
每个 Run 的同一 exact subject 最多接受一次信息补充；仍无法判断以 `validation_input_review_information_exhausted`
明确失败，不循环开票；历史存储先校验完整结构，按下述分段协议保留全部答案来源，不以固定 generation 条数阻止消费答案。
拒绝 ticket 则沿既有治理 fail 路径终止。既有 history、request/correction、provider budget 不另开账户。
信息预算以同一 Run 的原 CWI/check 为身份；内容、路径、native/recipe/catalog revision 变化和进程重启均不能
刷新额度。预算从 preceding `input_review_information` 原记录反证，不新增跨 owner counter；fresh-load 同样拒绝超额
retirement 或治理 dependency。ticket 事实仍只供 exact subject 使用，不能把旧输入的信息移植为新输入的一致结论。

当前一致性评审必需的[组合证明合同](../../../../docs/00-core/runtime/validation-proof-composition.md)：
Definition requirement、owner subject、catalog、semantic manifest 与报告完整绑定同 CWI 原 lineage declarations。
`proofConsumerRefs` 是无顺序语义的精确集合：逐 obligation 非空、无重复、无外来引用，逐 check 的并集仍须包含普通
`validation_input` 与全部封存 lineage rules。校验不要求模型按字典排序，也不排序、补写或改写原报告；原顺序仍进入
完整报告 hash、克隆与重载身份。缺失、冲突和无法判断仍保留原结论，不由集合格式接纳获得一致性或执行 credit。
provider C3 的 `proofResponsibilities` 从原封存 consumption point 确定性派生：普通输入检查实际断言，execution
规则映射原始回执职责，post-terminal 规则仅审准确职责／来源映射，不要求未来 receipt／Result／ACK 已存在。
规则名称不补行为覆盖，原缺项／冲突仍阻止一致性。生成上下文的 `requiredCoverage` 逐 CWI／requirement 列出完整
required checks，引用 C1 原判据与已供应的原来源声明／完整 owner corpus；不能以通用检查或自报覆盖代替。
输入修订的 `inputCoverageRevisionTasks` 仅索引完整原 report 的 check／obligation，区分需保留的 covered 与仍需解决的
missing／conflict／unknown，不复制长报告或重写 findings。原 input/report 仍完整传递；真实 changed receipt 后仍须
新 subject 独立评审与普通 validation。两类投影均在 C3 完整反查，C0–C2 不携带瞬态内容，不新增验收权限或预算。
`TestDriveRuntimeCompositeCoverageOmissionRevisionAndRecovery` 覆盖真实 File／Shell／Run／Result／Workspace owner 的
遗漏→修订→新评审→验证及 document／retirement／receipt／binding／validation 响应恢复，原定义和 provider 消费不漂移。
此规则仅统一 SM-3 报告准入与 schema；SM-2 一致性/feasibility/credit、SM-4 原事实重载、SM-1 生命周期不变。
每个原准则／来源检查的 obligation 映射必须保留 ordinary `validation_input`，并完整引用该 CWI 的封存规则；
自洽重算 hash 不能替代原 Definition 来源反证。SM-3 仍持久化有界完整报告，SM-2 仍必须先一致性／feasibility
再 seal，并在 assessment 将实际普通证明与 execution guards 合取。未来 delivery 声明不是现存 ACK，
SM-4 只在原 immutable seal 与真实有序三 ACK 后消费；SM-1 不变，review/ticket 零 credit。
所有评审共用 Run 内原 CWI/check 信息额度，换输入、规则映射、路径或重启不刷新预算；普通检查和组合证明均使用唯一当前完整 wire。
`runtime_validation_proof_composition_test.go` 固定完整身份、克隆／重载、协调重哈希来源替换拒绝及 legacy-null
wire 反例；`biz/runtime_proof_composition_mainline_test.go` 使用真实 File/Shell/Run/Result owners，覆盖一致、冲突、
遗漏、信息重评、评审／binding／receipt 与三方 delivery 响应丢失恢复、重复零执行及独立 delivery consumer。
该测试采用 private startup 与 scripted reviewer，不代表公开 fullflow 或真实 provider 已验收，不开放 availability。

当前可选 `validation/diagnostic-source-review/v1` 进一步封存 validation-owner 完整有界的 opaque native 来源与准确
输入，SM-3 原报告事务必须独立覆盖每个来源；SM-2 的一致性分类同时消费普通原检查与逐源 findings，不能以其它
consistent check 隐藏邻接 conflict/unknown。该扩展的未知信息与原 Run/CWI 共享一次既有信息机会，换来源身份、
输入或重启不刷新；已知 source conflict 不能标为纯 coverage omission。Core 不解析 native grammar 或业务测试，
真实 behavior attribution 仍属 capability owner，repair confirmation/effect 仍沿原 exact route/receipt fence。
逐源 execution stage 的原 source ref/behavior targets 进入完整 receipt/fact identity 和 detached reload，不授终验 credit。
rejected receipt writer 与 fresh-load 通过同一中立门禁反查原 dispatch/catalog 的准确来源库存、protocol/stages 和 owner
scope，并核对独立 behavior union；时间顺序、重复来源和版本漂移均拒绝，原输出保存缺失严格拒绝修复授权。旧 noncomplete stage
history 不自动升级。原 binding 选择门禁，删除逐源字段、整个合取或 union 不得保留 structured failure 的修复授权；
failure candidate 必须与逐源归属 union 完全一致。原失败 `FailedSourceRefs` 与独立归属来源 union 必须完整相等；
`DiagnosticReproduction` 区分 exact/changed/not-reproduced，完整诊断 PASS 不覆盖原失败或授 credit。
证据充分时继续原输入重审→资源 owner 确认→受限修复；来源/原文/行为缺失仍精确停止。
C4 的 `DiagnosticComparisons` 传递正式关系，冻结/纠正/恢复及 receipt hash 保持绑定，Core 不解析 native 日志。
`operation_receipt_diagnostic_source_test.go` 固定 ingress／重载同一反查门禁。
普通执行在后续 deadline/storage 失败前观察到的 behavior 只可保留为 rejected 历史，无逐源归属不得授 structured
repair；多失败源的部分归属保留真实旧阶段及精确 union，但后一来源未知时仍零修复／验收授权，不借用旧行为补缺。
真实归属后的原文发布失败也保留逐源历史、原输出 bytes/hash、已保存引用和明确 omission；structured failure
消费者独立要求所有原阶段 stdout/stderr 均已保存，不能从缺失原文的历史取得 repair authority。
`runtime_project_multi_failure_owner_mainline_test.go` 使用真实 File/Shell/Run CAS、原输出读取和
owner 重建，覆盖逐源评审／binding／receipt 响应丢失与未观察到实现的相邻失败；provider 仍为脚本替身。
SM-1 不变，SM-2/3/4 的 writer/CAS、预算、recovery 和 delivery 不新增转换；默认 availability 保持原门禁。

Shell entrypoint/package adapter 是此合同的 capability producer；输入来源不可读、超出完整 review envelope 或 native mapping 不支持时仍不可用。
v4 的逐 CWI 输入/执行范围由 Shell 独占定义；Core 不按语言或路径裁剪评审输入。默认模板只在新 Start/Restart 选择
当前 adapter，不在恢复中自动升级。preparation 的 owner-authored 内容合同随 catalog hash 封存，只在 C3 投影，不授予
File 输入修改、review 或执行 credit。脚本化 provider 主线只能证明事务/owner/恢复合同，不代表真实 LLM
语义可靠性或 release DCE 已验收。

### Receipt, evidence and repair

- 已封存合取的构建／依赖 prerequisite 拒绝与 assertion 行为失败分开消费：validation owner 的 typed diagnostic
  必须绑定原失败 stage、exit、完整持久 stdout/stderr、连续未变化 source 与原 protocol/stages hash；不以行为
  source union 作为结构失败的前提，也不借结构诊断绕过测试行为归属。Core 不解析日志、语言或依赖文件名。
  Shell 的 root-module checksum 诊断通过 software-dev Profile 的精确路由进入 File prospective create 或 existing
  scope confirmation；导入位置、marker 和 validation entry 都不能替代修复 target。修复 effect 保留审计归属，
  当前验收仍须 fresh 输入重审、完整普通验证及 assessment。`TestDriveRuntimeProjectChecksumRepair` 覆盖真实 owner
  与文件型 Run CAS、两种表面、原 receipt 响应丢失和重启，provider 使用固定脚本，不代表真实模型或业务验收通过。

- capability observation 的新版本由 activation-sealed adapter 与 exact owner binding 选择；Runtime 不根据当前模板/Soul、
  diagnostic 或历史文件形态推断升级。能力 owner 对未改写输入的 fresh reobservation 仍只是事实，只有现有 SM-2/3
  transaction 可 seal 并认可同一 CWI 的新证明；SM-4 不迁移历史，SM-1 ownership 不变。
  `TestDriveRuntimeEntrypointValidationUsesSameOwnerTransactionsAcrossRestart` 验证真实 File/Shell 子进程证据沿用既有
  input-addition、receipt、assessment 与 terminal-delivery 链，以及相同 pre/post-CAS/restart/duplicate 约束。

- SM-2 rejected-receipt event 对同一 CWI/recipe/protocol/check/case/assertion 的重复失败进行纯 evidence-ledger 比较，在原 CAS
  更新既有 no-progress debt；不改 transaction signature、RequiredOutputHash、repair closure 或 receipt fence。exact credited
  validation pass 关闭比较窗口，零 CWI credit 的 durable repair 不关闭。SM-3 receipt/evidence hashes 同时绑定 owner 的有界
  check failure details、incomplete checks 与 output truncation；SM-4 fresh load/duplicate 复用原 ledger，零归档 backfill。
  rejected evidence 的 CWI 诊断归属只从 sealed binding 读取；没有 binding 的记录不猜测归属，不能补写验收 credit。
  可选 `validation/check-failure` 的比较使用 owner 提供的 opaque `ComparisonHash`，而 receipt/evidence 仍绑定精确
  `DiagnosticHash`、协议和全部 bounded reported assertion。路径归一与测试语法只在 capability owner；Core 不解析日志。
  未携带扩展的归档及旧比较身份保持原样，不 backfill、不跨版本猜测同一失败，不新增 repair counter 或 transition。
  `validation_failure_comparison_test.go`、Shell reference-grader tests 与既有 repair receipt/CAS/restart matrix 共同验证此边界。
  `TestDriveRuntimeMappedHistoricalBehaviorRepairsAcceptanceAcrossRestart` 以真实 File/Shell/Run 和 scripted provider 验证
  已声明历史行为／普通验收来源的真实失败→诊断→实现修复→fresh validation→CWI/Result/Run 关闭。
  原 state-change-only 前驱输入由 `TestDriveRuntimeAssertionFeedbackCannotInventPredecessorRevalidationAcrossRestart`
  验证合法后继修复后，缺少普通前驱重验来源明确失败；原行为与终态 CAS 前后恢复不复活旧 credit、重复不增加预算。
  两者均不是真实模型求解验收。
- validation entry authorization 与 full diagnostic scope 分离。发送 owner execution、接纳 failure receipt、确认 repair
  surface、commitment 和 fresh-load invariant 必须复用同一个 completed-dispatch scope 投影：取 exact
  admissibility snapshot/acquisition binding 的完整 catalog，不以单 operation entry 的 authorization 集合代替。
  catalog 只提供诊断范围，不扩大 entry 授权；候选修复 target 仍需 capability owner confirmation。
  `shell_owner_receipt_integration_test.go` 用单文件 entry + 多文件真实 Shell catalog 覆盖 SM-3 receipt → SM-2 confirmation/
  repair → fresh validation，以及 SM-4 reload/duplicate；复合回归还覆盖 catalog 更新后再次失败→独立新确认→第二次修复
  成功或 profile budget 耗尽、旧 continuation 消费的反向篡改校验与零候选/provider 旁路。SM-1 lifecycle authority 不变，
  SM-2/3/4 的迁移仍只通过 Orchestrator private internal event/统一 aggregate reducer。
- 已封存 validation-repair effect 的 rejected owner receipt 必须在完成 dispatch 的同一次 private SM-3/SM-2 CAS 中
  退休 target/directive，并封存 `repair_surface_unavailable`；若持有 semantic repair intermediate binding，同步退休该 binding。
  receipt 原诊断、confirmation、commitment 与 evidence lineage 保持不可变；普通拒绝不授权恢复旧修复范围或自动 successor。
  candidate-local applicability 在 dispatch 前使用唯一 attempt 0/1；typed stale、governance 与 unknown effect 仍各走既有独立事件。

- prospective File delta/required-owner satisfaction 的纯 proposal 校验只规范化实际读取的 scope/hash 和 dependency
  catalog 投影，不再为此复制无关 Coverage、义务及普通 owner catalog。原读取字段的规范化次数、value.Validate、
  exact proposal/File delta/catalog 身份、stale 和完整 feasibility/manifest gate 均保留；不新增持久校验位或跨调用缓存。
  `runtime_prospective_manifest_projection_test.go` 使用优化前完整规范化 oracle 对照首个错误、raw/重复/空值、
  accepted/stale、JSON 重载、原值保全、后续变化、返回隔离、fuzz 和分配；此片不改变 SM-1～SM-4 transition 或预算。

- `OperationAdmissibility` 采用绑定当前 focus/scope 的有界投影合同：`OwnerInventoryBudget.MaxItems = 256`（`RuntimeOwnerInventoryItemsMaxCount = 256`）仅计数
  `TargetRefs`，`SelectorRefs` 与 `ConstraintRefs` 不消耗 target 名额；请求编译期先校验
  `ValidateRuntimeRequiredTargetsWithinInventoryBudget` 并保持当前 scope 所需 `RequiredTargetRefs` 100% 不可截断
  （超限时在 provider/owner 执行前 fail-closed 返回 `RuntimeOwnerInventoryBudgetExceededError`），Shell 采集在保留全部
  active focus 目标前提下仅按剩余名额合并 File `TargetRefs`。对于枚举了 `TargetRefs` 的 `existing_owner_scope`
  catalog（`len(TargetRefs) != 0`），当 focus 切换至当前 256 项投影之外的目标时，`CatalogCoversFocusTargets`
  拒绝被 selector 掩盖并触发 `semantic_catalog_focus_scope` 零预算重采集。

- capability owner 只返回 factual catalog/feasibility/receipt。receipt 必须绑定 exact dispatch、operation、execution key/fence、
  target authorization、effect、binding 与 recipe/check；只有 SM-2 private event 可以裁决 evidence kind、credit、CWI settlement
  或 terminal。
- receipt Query/Commit 的 producer 必须与 persisted sealed dispatch 中 exact operation kind 的 descriptor owner 一致；source
  identity 不做 whitespace normalization。empty、whitespace/noncanonical、wrong 或 cross-capability source 在 receipt lookup 或
  CAS 前拒绝。Commit adapter 只把 observed source 映射为 `OperationReceiptObserved` private event；source/operation 校验与 receipt
  mutation 使用同一次 aggregate load/CAS，并统一经 `submitRuntimeInternalEvent` 的 Workspace-retirement fence。该 gate 是 SM-3
  receipt admission；`found=false` 虽由 SM-4 drive 中的 owner executor 使用，也不能成为独立 SM-4 transition authority。
- `rejected` receipt 先保留 owner exact diagnostic；只有 `accepted|no_op` 进入 effect/quality gate。raw stdout/stderr、provider
  reasoning 和 decoder message不能进入 aggregate、Eventstream、projection、memory 或 C4。
- claimed/no-receipt 只在 sealed idempotency 允许时消费 SM-4 operation-recovery budget，并持久化 exact
  `RuntimeOperationRecoveryAuthorization` 后重放。authorization 逐项绑定 workspace/run、dispatch、operation、
  `ExecutionKey + Fence`、全局 recovery attempt 与 issued revision；`issued` 必须先由独立 private event CAS 为带 lease 的
  `in_flight` claim，只有成功 claim caller 获得一次 physical-call handoff。exact receipt 原子 `settled`；返回无 receipt 记为
  `uncertain`；active claim 禁止新 grant，lease expiry/restart 也必须先持久化 uncertain 才可消费下一预算。counter/ledger、顺序、
  identity、claim lease 与 dispatch reverse proof 在 fresh load 全量校验；at-most-once/unknown effect 进入 `outcome_unknown`。
  exact receipt duplicate零 effect、零 evidence revision、零 credit。
  `biz/runtime_project_conjunction_owner_mainline_test.go` 配对真实 Shell 四阶段/原工程失败与文件型 Run CAS，
  在 SM-3 `owner_committed` 原 receipt 已保存但 SM-2 evidence/credit 尚未形成时丢失响应，重建 Shell 和驱动对象后
  沿原 receipt 续驱；实际工程执行计数、原 key/fence/receipt/raw identity、单次 operation 分配/消费、recovery ledger
  和既有 confirmed/unknown 消费事实均独立核验。该回归不改变 SM-1～SM-4 transition、预算或 availability；provider
  是脚本替身且未重建 Hub/进程，不能替代公开 authoring、fresh-process 或 live 验收。
- `Facts.RepairDirective` 是同 focus 唯一 repair action authority。LLM assessment 的文本、missing claim 和 owner diagnostic
  只作为 observation，不能选择 state change、validation、retry 或 terminal。
- owner-grounded repair 必须区分 diagnostic observer 与 effect owner。repair owner 只能由 sealed Profile exact route 的
  `RepairOwnerModuleID`，或 source binding 中 operation descriptor 的唯一 owner 确定；
  `RuntimeRepairSurfaceConfirmation.OwnerModuleID`、candidate 中每个 state-change descriptor owner 与后续 receipt producer 必须
  exact-match。route 的全部 operation descriptor 必须在 Definition pre-seal 共同声明同一个非 `none` confirmation protocol；
  Biz adapter 只按该 technical protocol 发送对应 owner 的 concrete typed command/result。其它 owner 的 catalog/diagnostic 即使
  同时存在也不能进入该 repair manifest。confirmation 后的 repair directive 只能携带 exact route 的 operation kinds，不能继承
  同 owner catalog、current binding 或 capability inventory 中的其它 state-change kinds。
- validation failure target 必须来自 sealed finite scope 内的 structured owner observation，再由上述 resource/effect owner 执行
  read-only confirmation；pending/stale/rejected confirmation 均无 concrete repair authority。只有 `need_state_change`
  repair-effect pre-seal manifest 必须将 purpose 固定为 `confirmed_validation_repair`，并在
  `RuntimeDispatchRepairCommitment.RepairOwnerModuleID` 中封存 owner。confirmed
  surface 在 Decision、owner confirmation 与 commitment closure 中保持 exact；`exact_target` candidate 可选择其中非空子集，
  但不能改写该 surface。该 manifest 的每个 repair operation 必须把 source rejected-validation operation 的唯一 current
  `bindingRef` 声明为 required/allowed 并原样保留；这是 causation lineage，不是 repair receipt 的 terminal validation credit。
  若 source binding 不声明 `state_change` proof，accepted repair receipt 仍按 sealed repair commitment 合法提交，但
  `EvidenceFact.CoverageWorkItemIDs` 必须为空，且不能生成 `coverage_binding_mismatch`；owner-authored
  `EvidenceReason` 必须与 receipt exact-match，SM-2 matcher diagnostic 只允许进入 `FailureFact.OriginalDiagnostic`，不得回写
  receipt projection。普通非 repair binding/proof mismatch 仍必须 fail-closed。
  缺失、额外或漂移的 binding 在 provider correction/admission 边界拒绝，不能留到 commitment fresh-load 校验才成为内部冲突。
  sealed candidate all-of 的每个 matching-owner receipt 都必须形成连续、owner-scoped workspace
  revision edge，最后一项后才生成 target-free fresh-validation directive；该 directive 保留 closure ID、清空 purpose，并生成
  普通 Definition validation manifest，不得再次创建 repair commitment。其后若发生确定性内部失败，SM-2 failure transition
  必须在同一 private CAS 中退休该 continuation 并封存 failed terminal，SM-4 不得循环生成 `persisted_pending` lease。只有显式
  required sequence/collective receipt-set 才要求完整 surface 全部产生 effect。software-dev Profile 的
  `Shell diagnostic → File confirmation/effect` 只是该中立合同的一种 specialization，不是 Orchestrator core 分支条件。
  SM-3 的 `candidateRepairClosureFacts` 复用 fresh-load 的 exact completed-transaction reverse proof，把 final repair evidence
  revision 投影为同一份 invocation-local 因果边界：旧 closure targets 不再限制普通 validation manifest 的入口，且该边界前的
  rejected operation shapes 退休；修复回执仍零 CWI credit，边界后的新 rejection 仍受防重放限制。不能凭 state/purpose/ID
  标签绕过证明。候选准入与最终 seal 必须接受同一合法 manifest，真实验证入口不要求等于修复文件。
  `candidate_repair_closure_mismatch` 显式归入 SM-3 rejected-final，保留原始 code/diagnostic；未知 producer code 才封存
  SM-3 `runtime_contract_defect` failure 并保留有界 source code；SM-2 的 canonical contract-defect terminal vocabulary 不因此改变。
  生产 code 常量、decoder/probe failure 分支由源码导出测试核对 disposition，
  不是运行时第二份 policy registry。SM-2/SM-3/SM-4 仍共享 owner-private event 和 aggregate CAS，SM-1、capability 与投影不选状态。
- `CurrentRuntimeRepairSurfaceConfirmationPlan` 是该 read-only handoff 的唯一 owner-private action classifier；它只从当前持久化
  aggregate、exact VFO confirmation sequence 与 repair transaction lineage 派生，不持久化第二份 phase。`FailureTarget == nil`
  只是 mutable authority shape，不能单独表示“等待确认”。SM-4 delayed drive 必须先 reload/re-plan，再决定是否查询 owner；同一
  VFO 已 `confirmed|rejected`、active partial repair、target-free fresh validation 或 administrative termination 均为零 query。
  reducer、query plan 与 SM-3 candidate/provider guard 共用 `runtimeRepairSurfaceConfirmationObligation`：它从 exact committed
  validation receipt、current focus/definition binding、sealed route、未耗尽 budget 与该 observation 的 sequence 派生待确认义务，
  不依赖它将要生成的 Decision。新的 rejected fresh validation 在同一 receipt CAS 消费旧 target-free continuation，且不授予
  CWI credit；新 VFO 可以形成独立、受限的确认窗口。该义务先于可变 catalog 的普通 target-grounding 判定，确认前禁止
  semantic/operations provider request 与 candidate attempt。catalog refresh 不退休 execution-locked binding、不修改 startup
  input，也不复用旧 confirmed target；已封存 terminal、contract defect 或 budget exhaustion 不能被该窗口重新打开。
  profile repair budget 在 rejected receipt 的同一 CAS 结算，耗尽后无新 owner query。fresh-load 只有 exact rejected evidence、
  processed event、candidate manifest closure、committed execution 和 matching receipt fence/hash 才能证明旧 continuation 已消费。
  plan 必须派生 exact
  `RequestID + IssuedAtStateRevision + protocol-bound SubjectRef + ExpectedSubjectRevision`；protocol descriptor 只向 core 暴露
  owner-neutral resource domain/subject，expected revision 来自 matching current prerequisite observation，不能硬编码 File 或 manifest
  kind。`RequestID` 同时绑定 observation、owner、protocol、subject、expected subject revision、current revision 与 stale refresh lineage。
  concrete File command/result 原样回显全部 fence；actual workspace-tree revision 不同时只返回 stale，只有相同 revision 才能
  confirmed/rejected。SM-2 writer 在 fresh-load 后复用同一 plan 同时执行 query admission 与
  new-response CAS admission。成功 CAS 生成的 record 必须满足
  `RecordedAtStateRevision == IssuedAtStateRevision + 1 == resulting StateRevision`，opaque reload 同时重验该 revision chain 与同一
  VFO 的 subject continuity。stale→prerequisite refresh→reopen 后 plan fence 必须变化，前一窗口的延迟 response 即使此时又处于
  `need_validation` 也只能 conflict 且零写。
  stale confirmation 的同一 SM-2 CAS 必须退休 exact dependency 上的 current owner facts、追加 invalidation record 并结算独立
  prerequisite-refresh budget；不能建立 `FailureTarget`、消耗 validation-only/repair budget或把 refresh 委托给 File/Shell。
  confirmation CAS 前的 crash/response loss 允许同一 read-only query at-least-once 重发；CAS 后必须为零 query。handoff 任一步返回
  error 时先 reload：若 revision 已推进则返回 current aggregate，不得把 termination 或并发 confirmation 误分类为新 drive failure。
  termination 前已持久化的 exact confirmation replay 仍为零 CAS；termination 后到达的新 in-flight response 必须 fail closed。

### 附加 lineage guards

版本化终态材料消费者见 [`terminal-material-proof.md`](../../../../docs/00-core/runtime/terminal-material-proof.md)。
`terminal_result_evidence_index` 反证原 DoD/source 逐项、current proof 与正式 Result 索引；
`terminal_owner_operation_receipt` 只按 exact original source 反证原 operation/receipt/evidence 链，不冒最终 Git bytes。
SM-4 原 material-seal event 在首次材料 CAS 前校验成功材料，fresh-load 重验同一原值；之后仍只消费真实有序 ACK。
V2 `terminal_owner_snapshot` 只允许 bounded typed owner observations，不允许 caller material；原 receipt 封存 snapshot/root
identity，SM-4 adapter 取得 Git V3 实际 clean/head/graph 与 validation/input byte membership，再由 private reducer 独立
反证 exact sources/current binding/revision 和完整原依赖。没有 snapshot rule 仍为 scope-only；seal 后不再 requery Git，
恢复只重放原材料和三 owner ACK。具体语法在 Git adapter，Core 不解释 Git/工程行为；此证明不等于全 owner currentness。
失败／取消／替代终态如实交付，其成功材料义务为 `unsatisfied`，不能冒已满足或阻止已完成的失败交付退出。

SM-4 唯一终态材料 compiler 规范化权威投影时必须另外保留原 `Facts.Failure.OriginalDiagnostic`，不得把比较用规范化副本写入不可变材料。semantic violation 的原序列、空字段及原文字节由 raw clone 保全；JSON 重载和交付重试从同一原来源重编，不能因规范化产生的空集合与持久 wire 不一致而阻断失败交付。材料来源／hash／前像比较门禁不放宽，后续 recovery 仍使用 seal 中的原 generation 与 recovery 前像。
无新账本、预算、state machine 或 topic；SM-1 不变，SM-2/SM-3 只保留原声明与义务映射。
`biz/runtime_terminal_proof_mainline_test.go` 验证真实 owner、原材料/回执、八个 CAS／响应丢失／重启切点、duplicate、
零额外 provider 和来源篡改；private startup/scripted reviewer 不等于公开 fullflow、Git snapshot 或 live。

- `RuntimeLineageAssertionRule` 是 sealed Profile 的 opt-in all-of 声明；`ConsumptionPoint`（配置字段
  `consumptionPoint`）只区分 `execution` 与 `post_terminal_delivery` 的消费时点，不是 Runtime phase、目标状态或
  跨 owner transition command。旧 `phase` 字段不属于当前闭合 wire，必须拒绝，不做兼容读取或持久记录回填。
- SM-3 的 Definition → semantic obligation → `CoverageEvidenceBinding` 保留 exact CWI/source/declaration、完整
  `TargetText` 的字节 hash 与 rule hash。SM-2 在原 assessment CAS 内将普通 proof 与 execution guards 合取；归档复核
  同样使用原 assessment dispatch 的 `Transaction.EvidenceRevision`，未来 receipt/round 不得补成旧 credit。
- `completed_work_rounds` 消费既有 distinct ordinal/dispatch/execution、完整 changed durable receipt set 与 fresh
  observation/input-protection 前像；`owner_operation_receipt` 消费 canonical owner/kind/variant/effect inventory、
  sealed operation、execution fence、唯一 receipt/evidence 和 processed-event 链。guard 不独立授 credit，也不放宽
  rejected receipt 的 effect 校验、ordinary proof、预算或 immutable source。
- `repair_then_fresh_validation` 只接受同一原 rejected validation、exact route/confirmation/closure、全部 changed
  repair receipts 与严格更晚的同 source ordinary all-of validation。fresh binding 的评审必须回指产生该 binding 的
  exact accepted generation/batch/document/request/owner feasibility；不能扫描旧报告或凭 consumed/satisfied 标签恢复成功。
- 可选 `RepairHistoryContractRef=runtime/confirmed-binding-repair-proof/v1`（Profile 配置
  `repairHistoryContractRef`）显式消费同 ordinary binding 的 existing/exact confirmed repair，不要求或伪造
  prospective retirement/reopen。反查原 rejected validation、完整 commitment/accepted admission、sealed Profile
  route、唯一 owner confirmation、原 closure 与全部 evidence-committed accepted durable mutation receipts/fences；
  actual target 必须在确认的有限 scope 内，不把 scope 的每个候选都强制改写。原 mutation fact 的 CWI credit
  必须为空，并保留其原 ledger；accepted owner 行为不等于 accepted CWI proof。rejected validation 的 unknown
  effect 只可作为非 durable 历史诊断来源，不能证明 effect 或授权重发。fresh ordinary validation 必须严格更晚，
  同 binding/closure、完整原 independently-reviewed subject 与 all-of proof；截止点内后来同 CWI 或 exact binding
  失败阻塞，即使原 rejected fact 的 CWI credit 为空；截止点后的事实不补证或改判旧 assessment。
  缺失、duplicate、hash/fence/source 漂移、预算非法均拒绝。空扩展保留原 JSON/hash 与 retired/reopen 消费者。
  这是 SM-2 原 assessment 附加 AND、SM-3 原 receipt/admission 反查与 SM-4 原 aggregate 重载的纯消费者；
  不新增转换、账本、预算、effect 或 credit，SM-1 不变。
  ordinary existing-owner `TargetRefs` 是有限授权范围，不是逐目标全执行要求；每个 fresh validation receipt 仍须
  匹配 exact binding、operation、recipe/native all-of 与原确认 closure。只对显式 `ProspectiveTargetRefs`
  要求完整逐目标成员，空验收集合仍拒绝；不能把目录中的其它文件强加为不存在的验收 operation。
- SM-4 的 `RuntimeDeliveryLineageState` 是只读投影：preterminal `deferred`，terminal 无 seal 或不足有序三 ack 为
  `pending`，exact immutable seal 与 Result → Workspace → Run 三 ack 全部通过共享校验才为 `satisfied`；无声明为
  `not_applicable`。projection 不改变 terminal、Result material 或 coverage credit，不引入 Result-before-Result 循环。
- 纯消费者不持有 I/O/CAS，fresh-load 从完整原值前像反证；仓储 `Load`/`Save` 必须传递 detached raw 深拷贝。
  `RuntimeAggregate.CloneRaw` 保留 nil/empty、全部 dispatch/receipt/seal 内容，不通过 normalization 修复非法前像。

### Recovery, governance and delivery

- 可选 `MaxDurableDispatchesPerCWI` 复用 accepted attempt → original dispatch 的 sealed ledger；SM-3 final admission
  在与 accepted attempt/ActiveDispatch 同一 CAS 中占额，对完整 binding CWI 按 durable dispatch 计数，而非文件/操作数。
  governance resume 不产生新 accepted attempt，继承原额度；失败、失效、换 generation、重启不退额。aggregate/opaque
  state 同时验证 admission lineage 和上限；typed 耗尽复用 SM-4 failure ingress 与 SM-2 terminal，SM-1 不变。
  该逻辑上限不替代物理 claim 预算，不开放通用工作权限，也不保证已有候选 provider 零消费。

- activation-sealed `RuntimeExecutionLimits` 收紧现有 Run 级物理调用/操作维度；bootstrap 与 facts reload 反查对应
  policy 的 scope、limit、unit、单次增量及耗尽合同，不接受重新 hash 后的扩额。SM-3 submission/claim 的原私有
  event/CAS 是 reservation 唯一写入点，SM-2/SM-4 沿用既有耗尽/恢复路径，SM-1 不变；没有第二份账本或一般工作授权。
  `biz/runtime/execution_limits_test.go` 覆盖调用/操作 CAS 前后、duplicate、stale、unknown 占额与同版本重载；
  `TestDriveRuntimeExecutionLimitsPreserveRealOwnerCompletionAcrossRestart` 覆盖显式限额下真实 File/Shell、file-backed
  Run、Result 的完成与重启，并逐项对比物理调用/owner receipt 与原预算视图。provider 为 scripted fixture，不代表真实模型验收。
- 可选 `MaxProofBatchesPerCWI` 只约束原 CWI 的证明规划批次，不是实现迭代数。SM-3 compile 私有事件在 fresh-load
  后汇总 current/history selected CWI 消费并与 requesting batch 同 CAS 提交；pending 窗口不计，预检失败不退还，
  同批次 correction/recovery 不重复计。exact duplicate 零写、身份漂移拒绝、generation retirement 不清零；额度不足
  在 session/provider 前返回 typed budget exhaustion，由原 SM-4 failure ingress 与 SM-2 terminal 处理。
  shared usage 只是原 semantic ledger 的纯投影；aggregate/opaque-state 均检查上限，Application、Run、LLM 不获得计数
  或 transition 权限，SM-1 不变。`biz/runtime/semantic_proof_budget_test.go` 覆盖 CAS/restart/历史占额，真实 owner
  `TestDriveRuntimeProofBudgetExhaustionClosesWithoutAnotherProviderOrEffect` 覆盖零额外请求/effect/ticket 的终态交付与重放。
- provider、operation、CAS、repair、governance、terminal delivery 使用独立 persisted budget/guard。allocation 在 external
  call/effect 前与授权同 CAS 创建；submitted outcome必须 settlement，unknown conservatively占用预算。
- generic nonterminal recovery 仅接收 Run persistence owner 产生的 scoped typed CAS conflict，或带 exact
  `persistence/owner_transient` feedback 的 owner-transient outcome。Orchestrator 从 fresh aggregate revision、typed expected/observed
  revision 与 failed generation 派生稳定 `RuntimeNonTerminalRecoveryRequest`；`nonterminal_recovery_scheduled` 是唯一 writer，并在同一
  private CAS 写入 latest record、CAS-reload guard disposition 与 request-bound scheduled lease。duplicate/response-loss 复用同一
  RequestID，outer drive 只挂载 event 已持久化的 lease，禁止再发第二个 lease event。普通 conflict/timeout/Temporary、provider 与
  operation error 不得进入该 lane；owner transient 不得占用 operation recovery ledger。guard exhausted 保持业务非终态，并以 capped
  successor 继续 owner-local reload，而不是生成 terminal 或无 authority 空转。record 不得超前于 aggregate revision；在其写入 revision
  上，current lease 必须与 record 内嵌 successor normalized exact-match，record-only/替换 lease 的持久状态一律 fail closed。
- scheduled worker 的统一 SM-4 error boundary 在分类任何非 terminal-delivery error 前 reload current aggregate。若另一条
  owner-private CAS 已封存 convergence terminal 或 administrative termination，则 durable terminal 覆盖在途旧 error，只走既有
  Result→Workspace→Run delivery；不得生成新的 semantic failure、recovery budget或 lease。terminal-delivery error 本身先 reload；
  final ack 已完整持久化时零预算结束，否则进入 bounded delivery retry，且不能由 rebase boundary eager 重投。classifier 以显式 handled disposition 区分“terminal 已交付、无需
  retry”和“尚未分类”，panic/preflight 调用点不得在前一种结果后补造 fallback lease或保留旧 gate。
- `RuntimeDriveLease` 是 delayed recovery 的唯一 authority。timer只 claim exact due generation；process-local gate/timer 仅合并
  persisted identity。administrative termination 可在同一 owner-private CAS 退休并发的 running generation `G`；旧 worker 仅在
  terminal delivery 尚未完整 ack 时，才能以 canonical `delivery_retry/terminal-delivery` 在调度 CAS 创建 `G+1` successor。
  旧 timer 的 `end(G)` 不得删除 `G+1` registration。若 final ack 在预算或 lease CAS 前完成，二者均为零写；若 exact running
  `G` 尚在，lease CAS 必须原子退休它并返回 terminal-complete disposition，worker 据此释放 gate，不能留下 zombie running lease。
  acknowledgement 在 budget/lease CAS 间抢先时，SM-4 owner bounded reload/retry：partial ack 仍只消费一次并生成 successor，final ack
  直接完成；budget CAS、new scheduled-successor CAS 或 exact-running cleanup CAS 已提交但返回普通 response-loss error 时，fresh load
  必须分别识别已消费 ledger、已持久化 exact scheduled lease 或 terminal-complete，不得重复 budget、generation 或 timer。预算结果无法
  线性化时只保留 process gate，禁止无预算 lease。
- `provider_transient` 传输恢复使用同一唯一当前合同：semantic-plan 与 operations 请求在 `coordinateProviderRequestRecovery` 的同一 SM-3/SM-4/SM-2 CAS 内，按 `max(指数退避, RetryAfterSeconds)`（退避基准 2s，每轮翻倍，上限 `RuntimeProviderTransportBackoffCap = 120s`；HTTP `429`/`503` 的 `RetryAfterSeconds` 允许长达 `RuntimeProviderTransportRetryAfterMax = 6h`，超过 6h 不消费 `ProviderTransport` 恢复预算并立即 fail closed 封存 terminal 与原诊断）写入 `RuntimeCandidateRequestSession.TransportRetryDueAt`（RFC3339Nano）；单次请求上限 `DefaultMaxProviderTransportAttemptsPerRequest = 12` 次、整 Run 默认上限 `DefaultMaxProviderTransportAttempts = 64`（封存 policy 优先），任一上限耗尽立即封存 SM-3 `terminal` 与 SM-2 `provider_transport_exhausted`（semantic 请求保留原 `semantic_contract_failed` 及 LLM `OriginalDiagnostic`）并清空 `TransportRetryDueAt`。`TransportRetryDueAt` 仅在 `transport_retry_pending` 期间允许非空；SM-3 在 `markCandidateRequestSubmitted` CAS 边界强制拒绝早于 `TransportRetryDueAt` 的提交且零预留，SM-4 在 `TransportPending` 退出并挂接 `RuntimeDriveLease{Reason: provider_retry, DueAt: TransportRetryDueAt}` 定时重驱。`ProviderSubmitted=true` 崩溃后仍保持 `provider_submission_unknown` 零重放，重复/迟到/过早唤醒与进程重启不跳过退避与冷却窗口。
  termination aggregate 上唯一合法 retained lease 是 exact `delivery_retry/terminal-delivery`。
  synchronous `DriveRuntime` EventHub ingress 与 scheduled worker 共用同一 workspace/run gate；两者都先检查 Run-owner durable
  retirement fence，同步入口持 gate 后还必须 fresh-load 并拒绝任何 persisted lease，不得执行 owner/provider work。
  同步退出使用 module lifecycle context 处理 persisted-lease latch，caller cancellation 不能取消已提交 lifecycle successor 的 exact
  timer mount；mount 后仍由同一 gate 持有该 generation。所有非 Stop gate exit 汇入同一个 fresh-load settlement reconciler；本地
  settlement 只是 lifecycle/epoch/gate-token fenced wake hint。仅 pending active entry 通过 one-shot timer 提交 framework
  `BackgroundRoutine` 短任务，失败 exact re-arm，空闲零轮询；它不能持久化 phase、选择 action或作为 lease authority。dormant
  termination/governance handoff 仅等待 exact gate owner exit，release 与 handoff 激活在同一本地锁内线性化，active entry 不得被重新
  dormancy。历史 administrative retired marker 只绑定首代 terminal handoff，不阻止 current exact later-generation request 重物化。
  Stop 清理本地等待但不删除 durable lease，fresh startup从 Run owner inventory恢复。
- framework `Setup` 必须同时注入 EventHub 与 `BackgroundRoutine`，`Run(ctx)` 把 framework context 绑定到全部 owner-local drive、
  timer 和 startup recovery。startup 失败关闭 fresh admission、取消后续本地调度，但保留已获得的逐项订阅、cancel、gate 与依赖，不能提前清理 accepted 队列工作；检查式 Stop 成功后由新实例重试启动。`BeginShutdown` 非等待地关闭新 drive／新事务／新调度，保留原 source、scope、dispatch、grant、binding 与 CAS 校验下的 receipt、治理结果和只读查询入口。`Quiesce` 等待 handler、提交中的工作及 accepted 队列 callback 真实结束，并检查原 lifecycle 读锁；cancel、Timer.Stop 或 Send 超时不等于真实退出。
  `Stop(ctx)` 在预算内排空后封闭全部入站，再次排空，逆序 checked 退订并逐成功移除账本；任何失败或未知 panic 保留剩余账本与依赖供新预算重试。异步 drive、lease timer 与 settlement task 在提交前取生命周期票，拒绝释放票，accepted callback 真实退出才释放。该锁与 context 只做 Module 生命周期同步，不是 SM-1/SM-4 authority；
  durable successor仍只来自 aggregate lease/authorization，重启从 Run owner inventory 恢复。Module 保持 startup weight 30、
  teardown weight 90：前者保证 Orchestrator ingress 先于 Run recovery，后者保证 Orchestrator worker 先于 Run/capability teardown
  停止；两个依赖顺序不得再复用同一个反向权重推导。
  无返回值的 plugin `Teardown(ctx)` 必须检查 `Stop(ctx)`：失败保留原 Biz，并将带原始 cause 的 `*def.Error` panic
  交给现有 plugin guard，由真实 `PluginMgr.TeardownChecked` 返回错误、停止后续插件释放且不标记该 Module released。
  阻塞 handler 真正退出后，新的停机 context 可重试；已完成插件跳过，成功后才清空 Biz，重复 Teardown 幂等。
  这是 Module/manager 检查式失败贯通，不是全进程 Quiescer/Initiator 屏障或完整生命周期验收；不改变 SM-1～SM-4
  的迁移、authority、持久化事实或预算，也不授予超时后的强制释放权限。
- 已提交的 Run active/resume/continuation 异步通知进入 SM-4 后，retirement admission 与 worker submission 都使用
  Orchestrator lifecycle + exact workspace context，不能沿用已结束的 caller context。同步 command 仍尊重 caller cancellation；
  owner Stop/cancel、source/typed fact 校验、retirement/quiescence fence 与 singleflight 不得旁路。该 context 切换不授予
  通知 reducer authority，也不新增状态或恢复路径；`biz/runtime_notification_context_test.go` 覆盖取消请求、owner 关闭、
  retired workspace、错误来源和重复通知。
- startup 只用 Run owner 的 bounded recovery inventory/readiness/opaque record query。unknown/retired current JSON、cursor cycle、
  page/item limit、nil/wrong result直接使启动失败，零 provider/capability/governance side effect。
- Decision/Approval owner 持久化 resolution；Orchestrator只暴露 ticket-resolution 与 approval-resolution 两个具体 typed ingress，
  先从 aggregate 重建 exact persisted binding，再在 owner-private value adapter 中提交 continuation或terminal。不存在 generic
  governance-resolution EventHub command/topic；Application和Governance都不发布 Resume。
- terminal outcome先由 SM-2 seal（administrative termination 由 SM-4 保存 SM-1 intent 的 typed handoff），
  SM-4 在首次 owner I/O 前通过 scope-only private event 封存不可变 `RuntimeTerminalMaterialSeal`，再按
  Result→Workspace→Run 顺序交付。generation 是首次 seal CAS 的 after-image revision；同次 CAS 只增加 seal 与 revision，
  独立加载并校验的持久前像证明材料来源。后续 lease、recovery 与 ack 可以推进，但不能删除或修改 seal。
  各 owner 只执行自身 private reducer；Result ack 携 exact 已持久化 `ResultID` 和完整 `ResultCloseout`，Workspace/Run ack
  不携 Result body/ID。partial/response-loss 重用同一 seal 幂等续驱，不重编材料、不改写 terminal decision。
  terminal 未 seal 且无 ack 可以等待首次交付；无 seal 却有 ack、Result body 缺失或不等于 seal 均 fail closed，不回填旧归档。
- SM-4 的 Result material 从已裁决的 requirement outcomes、evidence 与 receipts 投影逐项 DoD、实现/验证摘要、限制、
  风险和仅供阅读的后续建议；没有 validation evidence 不能描述为验证已执行或失败。terminal guard 与原始 owner cause
  分别保存，Result owner 不重判验收。新 aggregate 初始化时一次封存 `ResultFeedbackVersion=5`；以当前 SM-2
  coverage 判断历史 satisfied assessment 的适用性，当前未满足时显示 indeterminate，不删除历史评估或证据。
  v3 的 input-review terminal diagnostic 另保留完整 blocking batch 的 typed reports（CWI、requirement、subject、review ref/hash、
  逐 check/obligation 事实），并从原 persisted document/binding 反证；删除或篡改反馈不得在 fresh-load 被接受。
  原始报告、诊断文本与控制字符按原值保全，不为脱敏改写；受限读取边界和可逆展示编码保护原文。Result、Web 和 TUI
  仅展示，不能据此选择 action；完整详情不能只剩被裁剪的通用摘要。
  当前只允许版本 5；缺失、旧版或未知版本均在 Run record、aggregate、initialize 和 Result material 入口 fail closed，
  不 fallback、不回填、不改写旧 Result/Run 归档。同版本 response loss、重启及 pending delivery replay 的内容与 hash 必须相同。
- SM-4 交付错误以可解包的 owner／boundary／TerminalDeliveryID／material revision 标记传播；区分 owner command、
  response decode 和 ACK private CAS，保留原 error identity。owner command 失败不表示 owner 尚未落盘。
  同一 Orchestrator 的受限 opaque byte carrier 使用独立 `terminal-delivery-diagnostic/` logical key 保存完整诊断，
  包含调用／观察 Runtime revision、同一 Run-owner 快照内的 Run revision、opaque Runtime revision、已读 ACK 和原错误 bytes；读取失败显式记录，不推断为零 ACK。
  JSON 对错误 bytes 使用可逆 base64，载体保存完整 bytes／SHA256，普通日志仅新增关联元数据和受限 ref。
  诊断写入遵守原 workspace deletion fence；保存失败显式报告，不能覆盖交付原错误、增加重试或改变恢复预算。
  这些只读观察不是跨 owner 原子联合快照、durable-write 证明、SM authority 或验收 evidence；恢复不读取诊断来生成 ACK。
  真实 owner 的写后响应丢失、文件载体重开与原 Error 解包回归覆盖该边界。生产 ACK 故障尚未复现时不虚构执行修复。
- Workspace deletion只允许在 Run owner `draining` fence后排空既有 terminal delivery，包括为已封存终态首次固定 material seal；
  此时仍拒绝 caller material、SM-2/SM-3 推进与普通恢复。Orchestrator 独占自身 quiescence/purge private reducer，
  不终止 Run、不推进 Workspace deletion phase、不跨 owner 删除资源。

## 组件交互及合同

| 交互方 | 方向 | concrete contract | owner 边界 |
| --- | --- | --- | --- |
| `blocks/run` | 双向 | state notification、bounded recovery inventory/readiness、opaque Runtime record read/CAS、lifecycle/terminal ack | Run拥有SM-1与物理opaque store；不解释SM-2/3/4 |
| `blocks/llm` | Orchestrator → LLM | provider ceiling、preflight、semantic/operations request | LLM返回provider/document fact，不创建attempt或transition |
| File / Git / Shell / MCP / Web / SSH | 双向 | 各 owner 支持的 capability/admissibility/candidate-conformance/feasibility/semantic/reconciliation 子集，以及 execute、receipt query/commit | capability owner拥有effect/receipt并只返回自身 static conformance 或 dynamic feasibility fact；不选择next action；Web/SSH不提供CWI reconciliation；仅有 matching manifest constraint 的 operation 请求对应 constraint fact |
| Decision / Approval | 双向 | governance/clarification open、resolution/evidence | 资源owner拥有ticket/approval lifecycle；Orchestrator拥有Runtime continuation |
| Result / Workspace / Run | Orchestrator → owner | sealed terminal delivery fact与exact ack | 三个owner各自迁移，SM-4只记delivery ledger |
| `application/workorchd` | 双向只读 | immutable drive observation、runtime audit query | Application不Drive、不持有aggregate |
| `kernel/governance` | 无直接I/O | 经Decision/Approval/Run owner fact间接协作 | 不存在Governance↔Orchestrator生产topic |
| Skill / Soul / MCP Registry / Memory | 无直接I/O | 只消费Run activation中的detached snapshot | registry或memory更新不改变既有Run |
| Eventstream | 无直接订阅 | owner notification形成审计 | 审计不重建authority |

## 不变量与非职责

- 核心必须领域中立，不写死 profile、语言、测试框架、MCP tool 或业务领域语义。
- 每个 formal state 只有一个 owner；外部 EventHub metadata 只描述 participant，不授权外部 reducer。
- SM-1不选择 action，SM-2不执行 effect，SM-3不选择 next action，SM-4不重建 authority。
- duplicate幂等；stale duplicate、result 或 trigger 不得越过当前 fence，只能进入其 typed refresh、retirement 或 diagnostic
  route。CAS前中断、CAS后响应丢失和fresh-process reload不得重复provider、effect、receipt、evidence、budget或delivery。
- projection/read model/metrics/Eventstream、LLM文本和process-local cache均非authority。
- 禁止 `StagePacket`、`NextAction`、`DispatchNextStep`、`ExecutionContextPatch`、通用 RuntimeAdapter/step dispatcher、
  application continuation queue、auto replan successor、checkpoint authority replay与map/JSON/reflect authority bridge。
- Orchestrator不暴露Start/Resume service facade；生产execution ingress是Workspace-scoped intent，经Run owner SM-1 notification
  触发Drive。
- current persistence只接受current shape；没有legacy decoder、migration/backfill或由projection修复invalid aggregate的路径。
  候选前 authority reconciliation 也必须先校验完整持久前像；历史 focus 的 prerequisite/resource 退休由原 SM-2
  transition 的协调写集完成，不能先加载非法归档再以一个看似合法的 after-image 绕过独立前像 CAS gate。
- provider-facing cache保持C0 system/schema/runtime、C1 Goal/DoD、C2 declarative capability/governance、C3～C5 volatile runtime
  分层；unexpected stable-prefix drift是rendering defect。

## 能力验收

Profile 的独立 `RuntimeImplementationWorkPolicy`（`runtime-implementation-work/v1`）声明有界的 owner、operation、selector、轮次（含可选 `maxUnverifiedEffectRounds` 0..8 与 `initialTerminalProofEvidenceRoles` 至多 8 个精确 role 引用；默认 `software-dev` 声明 `3` 与 `["output_hygiene", "template_closeout"]`，Runtime Core 零领域硬编码）、fresh observation/validation 与输入保护，进入 Profile 身份和 exact CWI 的不可变 Definition 投影。声明本身不授予 effect；`RuntimeExecutionContract.ValidateExecutableAdmission` 与 Workspace promotion 的 availability gate 只接受已接线的 File `file/workspace_deliverable`、无固定 candidate refs 的 write/edit 组合及其 exact prospective 约束，其他组合拒绝。纯 `Validate` 不代表可执行准入，静态 availability 也不代表公开 fullflow/readiness 已通过。

工作事务复用 SM-2/3/4 和同一个 Runtime aggregate，SM-1 不新增迁移。当 focus 的 `EvidenceRole` 命中 `InitialTerminalProofEvidenceRoles`（`runtimeImplementationWorkRequiresInitialTerminalProof`）或处于无在途 round/preview/InputRevision 的干净延后重验（`runtimeCWIDeferredRevalidationSkipsPreValidationWork`）时，SM-2 跳过无失败诊断前的普通预实施，直达独立 `terminal_proof`，仅在存在待处理 `InputRevision`、在途 round/preview 或真实失败触发的 `Reopen` 时解锁 `ImplementationWork`（`InputRevision` 完成后重新直达 `terminal_proof`）。SM-2 私有 scope 事件先 CAS 封存只读 `ScopePreview` 需求，再接收真实 owner 观察；独立来源由 sealed Profile、Definition seed、exact CWI 与当前 manifest 前像重新编译，不能从待验证请求反向构造。File 适配层保留完整有界 inventory、unsupported 负事实和 typed stale；单轮目标上限不能裁剪观察。scope 不写入终验 `Resources.TargetSelection`，也不授 variant、dispatch 或 credit。

SM-4 的下一 scope 只读需求投影必须先检查 SM-2 当前规划资格。保留的 focus 在前驱精确 reopened、bound 或 settled 时不产生新需求，也不因该暂时窗口封存内部语义失败；显式 scope reserve／owner observation 仍独立反查同一资格，不能绕过前驱结算。该 query 零 CAS、零 owner I/O、零轮次或预算变化。

原 accepted semantic `coverage_order` 提议 `implementation_effect`、`terminal_proof`、`implementation_stalled` 或 `implementation_inconclusive`。SM-3（`RuntimeImplementationUnverifiedEffectRounds` 与 `UnverifiedEffectCheckpointRequired`）从最近一次 `terminal_proof` 或 `Reopen.AfterPurposeChoiceCount` 水位起统计连续 `implementation_effect` 次数（已完成的 `InputRevision` 轮次计入后续检查点；当前 `InputRevision` 仍 pending 或 `MaxUnverifiedEffectRounds == 0` 时固定为 `0`）；当达到检查点阈值且 `!RepeatedStateExhausted()` 时，动态 JSON Schema 与文档校验同时禁用 `implementation_effect` 与 `implementation_stalled`，强制先经 `terminal_proof` 建立独立验证事实（仅当信息缺失时允许 `implementation_inconclusive`）；该检查点每次验证或 reopen 后重置，不构成累计工作轮数上限。SM-2 消费该文档并原子退休原请求 generation：effect 才 reserve 原 CWI 的有界 round，terminal 只恢复原完整终验前置。工作 purpose 必须取得 manifest、provider ceiling、capability、capability state 和全部已声明 owner catalogs；仅延后当前 focus 的终验 target/scratch，working binding 点名的 exact snapshot 仍须取得。sealed capability inventory 独立反查 owner 输入保护 catalog，不能通过协调删除 Pending/Satisfied/catalog 缩小 exclusions。普通无工作策略路径保持原前置合同。

SM-3 复用完整 semantic proof、owner feasibility、request session、candidate、sealed dispatch 与 execution。只有原 accepted proof batch 和 matching owner facts 能经 SM-2 私有事务封存 `RuntimeImplementationWorkingBinding`；它与 `CoverageEvidenceBinding` 分离，完整 policy、scope/catalog 前像、输入排除、原 semantic lineage 和前轮 collective receipt 身份进入 working commitment、manifest 与 dispatch。每轮独立请求/dispatch，不能借用 owner-fact acquisition 或 confirmed validation repair 权限。

`OperationReceiptObserved` 的一次 aggregate CAS 同时提交 SM-3 execution/receipt/budget、SM-2 working effect/round 和 SM-4 必要 retirement。完整 collective receipts 齐全并反证资源失效后才结轮；工作 effect 保留 owner 原 quality，零 validation/terminal/CWI credit。后续轮须 fresh owner observation 和新的 accepted semantic proposal/feasibility，预算不重置；逻辑 durable dispatch 使用原 sealed working CWI 和 accepted attempt 来源计数，归档不退款。进入 terminal purpose 后恢复原 all-of 终验、输入审查和 exact repair 合同。

所有 working binding/round/dispatch 必须通过完整连续回执链校验；不设协议版本开关或单回执兼容分支。逐项 receipt consumer、collective validator 与 fresh-load 使用同一纯版本链与效果调度解析门禁（`resolveImplementationWorkExecutionEffectDispatchID` 统一服务 `RuntimeImplementationWorkDispositionForDispatchReceipt` 与 `implementationWorkReceiptMembersBefore`）：起点为原 owner catalog dependency，按 sealed candidate operation 顺序反查同一原 round/dispatch 的 execution key/fence、原 receipt hash 与已提交的无终验 credit evidence，再以 exact owner/domain/subject 的 before→after 推进本次局部游标。后继 before 必须等于已证明前驱 after；遗漏、重复、断链、分叉、循环、跨作用域、未知 outcome 或未提交前驱不得推进。多操作工作轮次中允许已进入 `OperationExecutionEvidenceCommitted` 的早期 `Fence=1` 直接前驱操作或早期 `Fence>1` 已授权治理 hop 操作归属于 `round.GovernanceDispatchIDs` 中的前序 dispatch，而当前轮次提交（`OperationExecutionOwnerCommitted`）仍严格要求其 `effectDispatchID == dispatch.ID` 且禁止 `Fence==1` 携带治理 claim marker 或 grant；治理 hop 仍须唯一原 grant 与匹配 `ResumeDispatchID`/`ResumeFence` lineage，不能借用其它 dispatch 回执。批中 CAS 将新 evidence 按既有 ID 顺序保存，不改写或去重原事实；游标不持久化、不跨事务缓存、不代替 freshness 或授予后继执行权限。`runtime_implementation_work_receipt_chain_test.go`、`runtime_implementation_work_receipt_hop_test.go`（`TestImplementationWorkReceiptChainMultiOpAndMultiHopGovernance`）、`implementation_work_scope_transition_test.go`（`TestImplementationWorkMultiOpMidRoundGovernanceContinuation`）、四目标真实 File driver、`runtime_implementation_work_chain_guards_test.go` 及批中退出的独立进程回归覆盖完整集、部分集、多操作轮中治理延续、重复、隔离、预算与恢复；不代表公开 fullflow/live 已通过。

rejected、stale、missing invalidation 与 unknown 关闭原工作权限，不通过新轮重发；governance continuation 保留同轮原 execution key，新的 fence/dispatch hop 必须与原 grant/receipt lineage 匹配。无 receipt 的原 started claim 进入 unknown 后，只允许 exact original key/fence 的迟到 owner receipt 入账与资源失效同 CAS；不能重开 round、补 terminal credit 或将原 physical unknown consumption 改成 confirmed。fresh-load 同时反证原 unknown allocation/consumption，不能从文件存在、provider 文本或重写 hash 推断 effect 成功。

合同测试包括 `runtime_implementation_work_policy_test.go`、`runtime_definition_implementation_work_test.go`、`runtime_implementation_work_ledger_test.go`、`runtime_implementation_work_receipt_hop_test.go` 与原各 owner 准入反例。`biz/runtime/implementation_work_*_test.go` 覆盖 private transition、完整写集、duplicate/stale、来源篡改、CAS 前后回复丢失和预算；unknown receipt 的独立测试进程使用 test-owned repository，不是公开 Run-owner 全链恢复。
`biz/runtime_implementation_work_scope_test.go` 校验真实 File 只读 scope、完整 inventory 与 revision fence；`biz/runtime_implementation_work_two_round_drive_test.go` 在 private startup fixture 后使用 production outer driver 和真实 File owner 完成同 CWI 两轮，不能替代公开 authoring/activation、终验、Git、正式 Result 和全部 delivery ack 的完整工程验收。availability 不因这些局部证据自动开放。
`biz/runtime_implementation_work_process_recovery_test.go` 使用两个独立测试进程、各自新 Hub/Run/File/Shell owner 和真实 file-backed Run opaque CAS；首进程在真实工作 receipt 的完整 CAS 成功后、向 File 返回回执前退出。该 CAS 已同时结轮、归档 dispatch、退休资源并提交预算和零 terminal credit 的 effect；恢复不能假定仍有 active dispatch。新进程向 fresh File owner 重投原 sealed operation，必须读回 exact key/fence/receipt，完整 aggregate、effect 与预算均不变，再沿原 CWI 开启 fresh scope 的第二轮；原 round/dispatch、startup、consumption/allocation 和 recovery 身份保持不变。父进程从隔离的原 bytes 前像及最终 Run 文件独立核对，避免同路径 repository 进程缓存遮蔽 child 写入。此测试仍采用 private startup 与 scripted provider，只证明 SM-2/3/4 原工作事务的响应丢失恢复，SM-1 不新增迁移；不代表公开 admission、真实 provider、终验或交付已验收。

`make verify-runtime-implementation-work-readiness` 对每个目标包拒绝零测试选择，并包含公开 `internal/integration/implementation_work_fullflow_test.go` 完整正例及 unsupported 反例。公开正例的 failure 使 readiness 和依赖它的 CI 验收失败，不能作为 expected failure、skip 或 bounded-terminal 成功。Git 交付必须将 sealed execution 的 exact key/fence/receipt hash 与实际 commit 对象、最终 HEAD、完整 tree/blob bytes、已评审输入 hash 和正式 Result 的同一 evidence ref 联结；仅 `evidence_committed` 状态、`.git` 存在或 commit 文本不构成该证明。
Git commit owner 的原始对象归档通过既有 `ContentAddress` 与 actual `OwnerRevisionSet` 进入原 receipt/evidence 事务。
`runtime_git_commit_snapshot_test.go` 在真实 File/Shell/Git/Run/Result 主链中独立读回受限 owner 原文，与 Git
`ls-tree/cat-file` 对照全部递归 tree/blob、binary bytes、scope/operation/authority hash；同一原 execution 的 receipt hash、
EvidenceFact hash、材料 seal、正式 Result 的引用及三 ACK 必须齐全。该读取只属于 test oracle，不是 production 跨 owner
文件读取入口；提交时 HEAD 双观察不替代终态 currentness、已评审输入 hash 或最终快照 typed consumer。

`runtime_git_commit_snapshot_event_adapter.go` 仅从完整合法 aggregate 重编原 `ReadSource`、operation、receipt hash、
content address 与 actual object dependencies，经 Git-owner `QueryRuntimeCommitSnapshot` typed topic 读取。
Git 独立反查原 receipt/transaction/execution，Workspace owner 提供 actual directories，raw archive 不跨 owner。
same HEAD 必须完整重读原 commit/tree/blob 且 HEAD 前后相同；changed HEAD 返回实际身份与 nil current set，
archive/object corruption、budget/cancellation 或错 scope 明确失败。adapter 校验 exact protocol/request/state revision/
receipt/address、完整 bounded response 并返回 detached 集合；查询不写 aggregate、material、credit 或 budget。
独立输入成员查询核对 input-byte membership。`CompileRuntimeValidationInputSnapshotSource` 先从完整合法 aggregate 反查
exact evidence-committed ordinary validation、原 receipt、唯一 accepted fact 与 current binding；
`CompileRuntimeBindingValidationInputReview` 再只消费产生该 exact binding 的唯一 accepted semantic batch、owner catalog、
Definition proof purpose、完整 consistent report 和 subject。返回 detached complete input，不扫描无关历史报告或复用新 catalog。
每个 subject file 还必须在原 validation owner 的实际读取集合中唯一匹配 exact workspace-target/path/content hash；
另一 owner/domain/path 的相同内容或自洽重算 set hash 不能补证。Core 只比较 typed resource/bytes identity，不解释文件语法。
本合同有界支持单 operation/single binding subject；未声明评审或缺失实际读取依赖的旧来源明确拒绝，不回填。
`queryRuntimeGitCommitSnapshotWithReviewedInputsFromAggregate` 将同一 aggregate 的两份原来源经 input-membership typed query 发送给 Git，
由 Git 对原 tree/blob 的 exact paths 与完整 bytes 进行独立 membership 核对；Core 不解析 Git paths／blob grammar。
响应校验完整 subject/path/hash/blob、原依赖成员与 HEAD fence，原 membership 在 changed HEAD 时仍不授 current proof。

该 SM-4 participant 的只读接线不新增 SM-1～SM-4 transition，不把 immutable object freshness 或原 input membership 扩为
工作树/index clean、全 owner dependency union 或已封存终态材料证明，也不开放 public availability。
真实 File/Shell/Git/Run/Result fixture 独立校准 production sender→Git→原 receipt handler 的完整来源、输入成员技术字节联结、duplicate、
后来真实 HEAD drift 与零 aggregate mutation；无评审来源不能由 helper 自动提升为 reviewed proof。
`runtime_validation_input_snapshot_test.go` 另以真实 File/Shell/Run 评审主链固定 accepted batch→原 validation→current binding
来源、JSON reload、返回隔离、wrong receipt/dispatch/operation、替换 binding／缺 current/ref/report 拒绝和重启零额外 provider。
`biz/runtime/validation_input_snapshot_source_test.go` 固定 original actual read set 的 owner/domain/path/bytes/Definition、
缺失／歧义与自洽重哈希反例；此逐输入联结不是 validation 子进程的完整读取追踪或全 owner union。
这些配对尚不是 reviewed-source→Git→terminal consumer 的完整组合主线；private startup/scripted provider 不等于公开 fullflow 或 live。
公开脚本 provider 的 input review 必须逐 `sourceObligationChecks.checkRef` 使用该来源的原 criterion/declaration；
非来源检查才使用共同 CWI 判据。`implementation_work_fullflow_review_test.go` 固定 A/B 独立、缺项/重复拒绝及
owner-fact declaration 不得被工程断言替代；该 provider 守卫不提供 terminal proof consumer 或可执行 availability。

同一个 `CoverageEvidenceBinding` 的 proof 按 evidence kind 唯一，不能用多个 validation recipe proof 冒未支持的 build/test/race 合取。validation observation 必须匹配 exact recipe、protocol 与 native-check attestation；另一 recipe 的 passed checks 不授予本 proof credit。复合执行须由 capability owner 实际生产并持久化完整事实；命令名称、检查标签、验证输入内子命令或 README 自述不替代 sealed owner execution 的证明。

| 验收面 | 自动化证据 | 必需维度 |
| --- | --- | --- |
| ordinary validation-input protection | `workorchruntimecontract/runtime_validation_input_protection_test.go`、`biz/runtime_validation_input_addition_mainline_test.go::TestDriveRuntimeOrdinaryMutationCannotWeakenValidationInputAcrossRestart`、`TestDriveRuntimeRepeatedInputWeakeningClosesWithoutEffectOrTicket` | 三策略及 selector-only 排除、source preimage/hash/clone/replay、exact repair 例外；真实 File/Shell + file-backed Run + scripted provider 下，越界拒绝→合法源码修改→独立补充→fresh validation→Result/Workspace/Run 完成；source dispatch/input receipt/拒绝终态切点重启零额外 provider，重复越界零 effect/credit/ticket，不宣称真实模型或 release DCE 验收 |
| validation-input review / factual ticket | `biz/runtime_validation_input_review_mainline_test.go`、`workorchruntimecontract/runtime_validation_input_review_test.go` | SM-2/3/4 共用旧事务；一致→实际验证，冲突/格式错误零 ticket，无法判断→Decision 信息→新请求重新评审；同一 subject 信息上限、reject、exact duplicate、内容/lineage tamper、五个持久化切点恢复与零额外 provider；SM-1 仍由 Run owner 交付 |
| v2 obligation review / full feedback | `workorchruntimecontract/runtime_validation_input_obligations_test.go`、`runtime_validation_input_review_feedback_test.go`、`biz/runtime/validation_input_review_test.go`、`biz/runtime_validation_input_review_mainline_test.go` | 完整原文映射及 Unicode/容量边界、缺项与矛盾分离、Run 内原 CWI/check 信息额度、协议降级拒绝；真实 owner 原输入不变、零虚构 receipt/credit、终态逐项原文反馈及可逆展示、删除/篡改反证、重复和重启幂等 |
| assessment purpose / repair generations | `workorchruntimecontract/runtime_assessment_purpose_preimage_test.go`、`biz/runtime/assessment_purpose_preseal_test.go`、`biz/runtime_validation_input_addition_mainline_test.go` | active/history purpose 隔离、exact binding 唯一反证、repair-only 不授予 assessment、缺失/重复/篡改拒绝；file-backed Run + 真实 File/Shell 的历史 assessment→弱验证拒绝→semantic repair seal→create-only input→fresh validation→assessment→终态投递；SM-2 seal CAS 前后、input receipt 与 fresh validation 提交后重启；终态 duplicate、各切点零额外 provider/预算，旧输入与 startup 不变，SM-1 ownership 不变 |
| target preimage / terminal feedback | `workorchruntimecontract/runtime_target_parameter_binding_test.go`、`blocks/file/target_parameter_test.go`、`biz/runtime/prerequisite_freshness_test.go`、`biz/runtime_result_feedback_test.go`、`biz/runtime/controller_test.go::TestRuntimeControllerInitializeRejectsNoncurrentFeedbackVersionWithoutWrite`、`biz/runtime_result_projection_test.go::TestDeliverRuntimeTerminalRestartsAfterResultPersistenceBeforeOwnerProjection` | SM-3 exact target 派生与 echo 拒绝；SM-2 无进展 guard 保留 root cause 且零额外预算；SM-4 完整且不虚构验收的反馈、非当前版本零改写拒绝、当前版本 partial delivery 重启重放；SM-1 与 capability owner 不变 |
| repair rejection / historical probe lineage | `biz/runtime/repair_rejection_closure_test.go`、`biz/runtime/candidate_owner_conformance_test.go`、`biz/runtime/shell_owner_receipt_integration_test.go::TestShellOwnerObservedFailureTargetBindsThroughEventHubAndFileSnapshot` | first-member/partial-effect rejected repair 同 CAS 退役；candidate correction 的 exact catalog preimage、tamper/协调重封存拒绝、CAS-before/response-loss/restart duplicate；真实 Shell→File correction→effect→fresh validation，历史拒绝不阻塞 current owner fact 推进 |
| Module lifecycle/core dependencies | `plugin_test.go::TestModuleRunBindsFrameworkContextToOwnerLifecycle`、`plugin_test.go::TestModuleSetupRejectsMissingBackgroundRoutine`、`plugin_test.go::TestModuleTeardownCheckedRetainsBlockedOwnerAndRetriesWithoutDuplicateRelease`、`biz/owner_test.go::TestModuleIdentityConfigureStartStopContract`、`biz/owner_test.go::TestModuleConfigureRequiresCoreDependencies`、`biz/owner_test.go::TestFailedStartRemovesAllIngressAndCancelsLifecycle` | identity、Configure/Start/Stop、framework context、required BackgroundRoutine、startup rollback、deadline-aware Stop、canonical evidence repository bundle 与 EventHub dependency fail-fast；真实隔离 PluginMgr + Module/Biz + 阻塞 Runtime read fixture 覆盖错误 guard、未 released/原 Biz 保留、后续插件零释放、解除阻塞后的重试及重复 Teardown；不证明真实 DefaultService→Initiator 的整进程屏障 |
| owner-private dispatcher/CAS/aggregate | `biz/runtime/internal_event_*_test.go`、`biz/runtime/component_facades_test.go`、`biz/runtime/aggregate_invariant_test.go`、`biz/runtime/structure_contract_test.go`、`biz/runtime/failure_authority_transition_test.go`（含 `TestOwnerInfeasibilityAtomicallyTerminatesValidationRepairBinding`）、`biz/runtime/candidate_owner_conformance_test.go::TestOwnerCandidateApplicabilityViolationClosesFactAndCorrectionInOneCAS` | exactly-one payload、primary SM 与 coordinated write-set、single mutation root/CAS、三种 failure-authority policy、candidate feasibility fact+disposition 单 CAS、validation-repair infeasibility 原子退役/terminal、旧 target/directive 不泄漏、duplicate/fresh-load 与 pre/post-CAS failure |
| SM-2 semantic/CWI/binding | `biz/runtime/semantic_*_test.go`、`biz/runtime/cwi_*_test.go`、`biz/runtime/coverage_*_test.go`、`biz/runtime/assessment_*_test.go`（含 prospective effect 后 File `unsupported`、Definition-seeded owner-fact successor、restart/duplicate）、`biz/prerequisite_event_adapter_test.go::TestAcquireRuntimeTargetSelectionPrerequisiteUsesTypedEventHubContract`、`biz/runtime_drive_test.go::TestRuntimeFileBackedNextProofBatchSettlesTargetSelectionBeforeProvider`、`biz/runtime_state_repository_test.go::TestRuntimeStateRepositoryTargetSelectionCommitCrashRestartIsAtomic`、`biz/runtime/cwi_ledger_schema_test.go::TestValidationFailureRepairSemanticRebindingClearsExecutionAuthorityThroughFocusReducer`、`biz/runtime_semantic_drive_test.go::TestRuntimeSemanticFalseUndeclaredPrerequisiteUsesCorrectionAcrossRestart` | all-of、owner fact、typed gap claim 的 satisfied/acquisition/genuinely-undeclared admission、duplicate/stale/ABA、reopen/settle、semantic-pending exact `RuntimeFocusSeed`、batch rollover 的 owner prerequisite→CAS→request identity 顺序与零额外 provider/budget、predecessor execution-authority purge、attempt-1 correction→feasibility→batch-generation seal、proof preimage/fresh-load、false gap 零 governance/effect |
| SM-3 document/candidate/seal | `biz/runtime_candidate_request_content_test.go::TestRuntimeCandidateRequestContentBridgeCompletesDocumentWithoutCandidateAttempt`、`biz/runtime_drive_test.go::TestRequestAndSealRuntimeCandidateNoDocumentUsesBoundedRequestRecovery`、`biz/runtime/candidate_*_test.go`、`biz/runtime/dispatch_*_test.go`；`candidate_owner_conformance_test.go::TestOwnerCandidateConformanceTransitionIsAtomicRestartSafeAndBounded`、`TestOwnerCandidateConformantFactSurvivesRestartAndAllowsDispatchSeal`、`TestOwnerCandidateApplicabilityViolationClosesFactAndCorrectionInOneCAS`；`biz/runtime_operation_admissibility_event_adapter_test.go::TestProbeRuntimeOperationFeasibilityAcceptsManifestBoundCandidateApplicabilityViolation`；`TestRequestAndSealRuntimeCandidateReencodesDeclaredParameterEntriesOnAttemptOne`、`TestRequestAndSealRuntimeCandidateRepairsDeclaredValueRuleOnceAcrossRestart`；`TestCandidateCorrectionFrontierSealsRequiredParametersContainerDefects`、`TestCandidateCorrectionFrontierSealsAndCrossesOperationSetConsolidation`、`TestCandidateCorrectionFrontierSealsCrossesAndRecoversOperationValueRule`、`TestCandidateCorrectionFrontierRejectsUnboundOrDriftedMultiOperationWireRule`；`TestRuntimeCandidateWireDiagnosticRequiresExactPersistedManifestPreimage`；`workorchruntimecontract::TestRuntimeCandidateRequiredFieldTypeCorrectionBindsExactDiagnostic`、`TestRuntimeCandidateProviderWireRejectsNullContainersAndFixedFieldEcho`、`TestDecodeRuntimeCandidatePayloadWithManifestPreservesExactMultiOperationWireRule`、`TestDecodeRuntimeCandidatePayloadWithManifestRejectsDeclaredValueRulesBeforeOwnerIO`、`TestRuntimeCandidateWireContractCompilesAuxiliarySingletonAuthorityLocally`、`TestRuntimeCandidateWireContractRetainsNonSingletonAuxiliaryChoices`；`blocks/llm::TestRuntimeCandidateCorrectionInputAcceptsExactNullRequiredContainer`、`TestRuntimeCandidateCorrectionInputValidatesOperationValueRuleAgainstManifest`、`TestRuntimeCandidateManifestCorrectionProofUsesExactWireRuleAcrossOperationKinds`、`TestRuntimeCandidateAuxiliarySingletonWireIsMinimalWithJSONSchemaResponseOnOrOff`、`TestRuntimeCandidateOutputProjectsExecutableValueRulesIntoC3AndSchema`、`TestRuntimeCandidateRetryProjectsOwnerConstraintOnlyInC4WithoutStablePrefixDrift`；`biz/runtime_state_repository_test.go` 中的 `TestRuntimeMainlineMissingRequiredTargetCorrectionSurvivesRestart`、`TestRuntimeMainlineSchemaCorrectionDocumentCASRestartMatrix`、`TestRuntimeFileBackedSemanticCandidateReplayExhaustionSurvivesCASBoundaries`、`TestRuntimeMainlineCandidateAuthorityExhaustionHasNoCorrectionProviderOrBudgetEffect`、`TestRuntimeMainlineRenderedPreflightStopsBeforeCandidateAttempt` | no-candidate framing 零 attempt、corrupt complete carrier terminal、schema/semantic/value-rule correction、required/auxiliary 最小 wire、multi-operation exact rule identity、operation-set cardinality、schema-first missing/empty/null/wrong-type required field、parameter-entry re-encode、value-rule owner-I/O-before gate、owner conformance/applicability proposal→fact→feasibility→seal、跨组件 typed result exact binding、failure↔correction durable lineage、attempt 0/1、target/binding/effect/dependency；owner fact duplicate/response-loss/fresh restart、atomic violation closure、single retry、correction preflight 零 provider/attempt、document-complete 后 attempt-begin CAS 前中断/CAS 后响应丢失、预算单次扣减、无合法 correction 时零额外 provider/budget、schema rejection 零 dispatch/receipt 均属 SM-3 |
| capability effect/receipt/evidence | `biz/runtime_operation_receipt_source_test.go`、`biz/runtime/capability_receipt_transaction_matrix_test.go`、`biz/runtime/*_owner_receipt_integration_test.go`、`biz/runtime/operation_receipt_test.go`、`biz/runtime/candidate_evidence_*_test.go` | 六类 owner 的 descriptor/source/query 边界矩阵；empty/whitespace/noncanonical/wrong/cross 的 Query/Commit 零 CAS、aggregate 不变；File 的真实 adapter 路径及 Git/Shell/SSH/MCP 的 proof/state-change 路径均覆盖 production-shaped admission→seal→claim→accepted/no-op/rejected Commit/Query；Web 只作为无 CWI credit 的 auxiliary validation 覆盖同一事务，不能被提升为验收证明；retirement fence 与 receipt-loss recovery均有回归 |
| owner-grounded repair | `biz/runtime/validation_failure_repair_test.go`、`biz/runtime/repair_surface_confirmation_test.go`、`biz/runtime/repair_surface_confirmation_plan_test.go`、`biz/prerequisite_event_adapter_test.go`、`biz/runtime/candidate_evidence_repair_transaction_test.go`（含 `TestConfirmedRepairValidationOnlyBindingManifestRetainsSourceLineage`）、`biz/runtime/repair_owner_neutrality_test.go`、`biz/runtime/mcp_owner_receipt_integration_test.go`、`biz/runtime/reducer_test.go` | exact route lookup/no-route same-CAS terminal、唯一 owner-private confirmation plan、request/revision/subject fence、stale refresh、query/CAS response-loss 与 administrative termination rebase、sealed Profile/descriptor→唯一 `RepairOwnerModuleID`、confirmation/operation/receipt owner exact-match、validation-only source binding只保留 causation、零 terminal CWI credit；`confirmed_validation_repair` 仅属于 state-change，fresh validation保留 closure/清空 purpose/可原子 terminal；single/multi all-of、partial/rejected/duplicate/restart/governance；具体 owner specialization不进入 core 分支 |
| governance/clarification | `biz/runtime/governance*_test.go`、`biz/runtime/definition_clarification_test.go`、`biz/runtime_lifecycle_handoff_test.go` | ticket/approval 两个 concrete ingress、无 generic resolution ingress、exact binding、continue/fail、duplicate/stale、response loss、blocked Run ack |
| SM-4 wait/recovery/delivery | `biz/runtime/recovery_budget_test.go`、`biz/runtime/nonterminal_recovery_test.go`、`biz/runtime_nonterminal_recovery_outer_test.go`、`biz/runtime/executor_test.go`、`biz/runtime/drive_lease_test.go`、`biz/runtime/terminal_delivery_rematerialization_test.go`、`biz/runtime_lifecycle_handoff_test.go`、`biz/runtime_drive_result_test.go::TestRuntimeTerminalDeliveryWaitsForCurrentSemanticAuthority`、`biz/runtime_result_projection_test.go` | split CAS budget writer rejection、atomic budget+record+request-bound lease、outer response-loss/exhaustion、singleflight、one-shot gate settlement/rejection handoff、terminal multi-generation/startup rematerialization、timer/Stop epoch、CAS cut points、operation authorization issued→in_flight→settled\|uncertain、claim lease/双 worker/counter/ledger/dispatch fresh-load reverse proof、fresh process、semantic-rebinding provisional terminal 与 SM-3/restart 同分类、budget、three-owner partial ack；`runtime_state_repository_test.go` 中的 correction transaction 不归入 SM-4 |
| Workspace deletion | `biz/workspace_retirement_test.go`、`biz/workspace_runtime_quiescence_adversarial_test.go` | draining/quiescing fence、in-flight writer、retain/purge、pending journal、restart/tombstone |
| LLM request/cache/audit | `biz/runtime/provider_request_recovery_test.go`、`biz/runtime/provider_request_terminal_test.go`、`biz/runtime_candidate_event_adapter_test.go` 与 `../../blocks/llm/biz/runtime_*_test.go` | ceiling、identity、format on/off、submission settlement、raw isolation、C0～C5 stability |
| core neutrality | `biz/runtime/core_neutrality_contract_test.go`、`biz/runtime/semantic_failure_class_test.go`、`biz/runtime_semantic_drive_test.go` | typed feasibility/status 与 descriptor/Profile 驱动分类；不解释 capability owner 常量或私有 diagnostic prefix |
| static owner boundary | `make verify-boundary-contract` | no forbidden surface、no cross-owner service/repository、state owner manifest consistency |

真实 provider、远端 endpoint 和长时间网络故障由
[`deployed-convergence-scenarios.md`](../../../../docs/50-product-interface/deployed-convergence-scenarios.md) 验收；部署事实不能替代
本表的 deterministic contract tests。

显式设置 `WORKORCH_READONLY_RUN_ARCHIVE` 为一个已有 `run.json` 的绝对路径后，可单独运行
`biz/runtime_archive_readonly_test.go::TestRuntimeArchiveReadOnlyCompatibility`。
该诊断只读取并验证原 bootstrap、record 和 aggregate，核对封存 feedback 版本及文件 hash；不启动 Hub、repository、
Runtime drive 或 provider，也不改写归档。默认 CI 不读取本地运行数据；通过该检查不是重新执行或 workspace 验收。

### 完整目标快照容量与推进

实施 scope 与普通 target-snapshot prerequisite 统一消费 File owner 的完整获取合同；默认容量为
`fileevents.DefaultTargetSnapshotBytes`（256 KiB），不继承普通 `file/read` 的 64 KiB 前缀上限。
完整 scope 成员、manifest revision 前后 fence、原 input-revision 来源与前像、独立重审和普通验证保持原义务。
已封存输入／same-contract correction／恢复仍消费原事务原件；成功获取文件不代表请求一定满足模型阶段的容量或预算。
File 的 typed `TargetSnapshotCapacityError` 由 Orchestrator drive 边界映射成
`input_capacity_exceeded/target_snapshot_capacity_exceeded`，SM-2 有界终止，保全原诊断和 target。
该事实不触发模型纠错、same-focus repair、治理确认或自动扩额，不再混为 `runtime_contract_defect`。
SM-3 只消费完整 scope 后封存，SM-4 保持 request/CAS/恢复边界；SM-1 仅接纳正常终态交付，不复活旧 Run。

`TestDriveRuntimeInputRevisionCrossesReadBoundaryAndRecovers` 以真实 File/Shell/Run/Result/Workspace owner 和
scripted provider 覆盖 64,733→72,001 bytes 修订、fresh review→普通 validation→assessment→三 ACK，以及
receipt、retirement、validation receipt、Result persistence 恢复切点零额外 provider。
普通 prerequisite 的独立 File-backed 测试另覆盖 72,001 bytes、CAS 前后、duplicate/stale 与 fresh-process 恢复；
容量负例明确验证 typed 原因、partial 拒绝、终态持久化幂等及预算不变。离线主链通过不等于 live 全目标验收。

### 普通验证失败后的独立输入重审

普通 rejected validation receipt 的唯一 SM-2 接纳 CAS，在原 binding 声明 InputReview、原生 failed checks 完整且存在 exact repair route，或 owner 明确报告
独立重现／行为观察／执行条件／期限不足时，先开启现有 `semantic_plan/proof_batch` 重审事务，再允许原 repair surface acquisition。
`RuntimeValidationFailureInputReview` 绑定原 CWI/binding、原 subject hash、failure fingerprint、evidence hash 和
完整 receipt-backed execution feedback；按 binding manifest 精确定位原 subject，同一 manifest 的相同历史保全
只视为一个来源，同 hash 不同值拒绝。实际 validation owner 的原读取 revision 必须逐文件等于该 subject。
原 binding 的 accepted batch/request generation 与 exact document hash 唯一绑定完整旧正式报告；同 manifest/subject
的其它请求不能替代。C4 保留该报告原文及 ReviewRef/ReportHash，仅作为旧结论与新失败的因果输入，不重判旧报告。
没有原生 failed checks 的结构/build 诊断仍走既有 typed repair；原生断言缺失、损坏或超合同容量时明确
`validation_failure_assertions_unavailable`；完整序列化反馈（含旧正式报告和metadata）超过原64KiB时为
`validation_failure_feedback_capacity_exceeded`，reason携带actual bytes/limit；原输入读取缺失/错版为 `validation_failure_input_snapshot_unavailable`。
已确定的失败与完整原始 transcript 均保留，缺正文不能触发盲修，也不改判为结果未知。

新请求只评审受影响单 CWI 的原完整 Definition 义务、owner exact 输入和适用失败；不是重新执行旧评审。
完整结果由原 `SemanticFeasibilityRequired` 私有事件分类：consistent 以
`validation_failure_input_reviewed` 保存正式报告：已有完整归因则继续原 repair；owner 已明确诊断不可用则以
`validation_failure_diagnostic_unavailable` 终止，不把一致报告当作实现归因。同 `subjectHash`/`bindingRef` 下当当前 check/location 集合及 failed checks 为已有 `consistent` 报告的子集（即使易变运行时诊断输出如计数/uptime 导致精确 `FailureFingerprint` 变化），`openRuntimeFailureInputReview` 直接复用已有 `consistent` 报告避免重复重审，仅当 `subjectHash`/`bindingRef` 改变或出现未审新行/新 check 才开新审查；同因重复计数器（`runtimeValidationFailureSameCauseRepeatCount`）同时匹配精确 `FailureFingerprint` 与结构指纹 `RuntimeValidationFailureStructuralFingerprint` 以保证修停耗尽门禁收敛。conflict 退休原 binding，按 `input_review_revision` 进入已有受保护输入维护；inconclusive 仅能
走既有有界事实 Decision，补充信息保留原 failure source 并产生新请求。缺权限、歧义或不可处理冲突继续明确失败。
本重审不编译 execution binding、不授 validation/assessment/CWI credit，不能把失败断言本身当作输入或实现归因。

source pending 时不适用普通 implementation purpose/scope 或 repair confirmation；信息续办清除 mutable failure
也不能放开这些 lane。新维护来源已提交而 working binding 未封存时，SM-2 保留语义准备需求，不因原 repair 计数
重建 missing-evidence directive。计数及原总预算不归零。working manifest/dispatch 消费其独立的 owner-observed
工作 scope，不重新套用终验 focus 的 target 集合；原候选严格 manifest、owner feasibility、输入 before hash、
权限、fence/receipt/CAS 门禁继续生效。维护/修复 effect 后仍要新 all-of、独立 assessment 和有序三 ACK。
SM-2 独占分流和正式结果，SM-3 保持冻结/纠正身份，SM-4 仅重驱动原事务；SM-1 无新转换。

Shell adapter 从原生 test2json 按 package/case/source frame 拼接跨事件行和多行断言，逐 body 16KiB、总128KiB，
条数上限64；明确普通观察由Shell sealed-source compiler排除，歧义仍保留潜在断言；AssertionText 原文不修补，receipt hash 另绑定 exact bytes。无法保全适用正文明确 incomplete。
不再要求私有 WORKORCH_ASSERTION shape 才能进入 semantic feedback；typed shape 仍可作为附加来源事实。
完整原 transcript 仍由 Shell 原受限读取接口保全，不向模型展开整份日志或无关正文。LLM C3 仅投影 subject 身份，
C4 携带 complete source-bound 原生断言与反馈，并沿原64KiB execution feedback预算拒绝超界，不扩额；C0～C2不受
本轮动态失败影响。冻结、same-contract correction 与恢复逐值保留原请求。

验证入口：`TestFailureInputReviewWholeEnvelopeCapacityFromCommittedReceipt` 从39条完整receipt及原正式报告到SM-2重审，
覆盖whole-envelope溢出精确失败、原receipt/预算不变、duplicate/JSON reload；
`TestDriveRuntimeDynamicObservationsRepairAndRecovery` 使用真实Shell/File/Run/Result/Workspace，只有provider文档脚本化，
动态普通日志→独立来源复现→原receipt重审→File修复→fresh all-of→assessment→三ACK；覆盖receipt、重审文档、修复effect及三owner持久化后响应丢失。
该fixture不代表live项目全部义务或原300秒可行性。SM-2消费Shell正式typed来源/隔离/行为事实，不解析日志；SM-3保持唯一dispatch/key/fence/receipt，
SM-4恢复不重复执行，SM-1无新transition。其它验证入口：`TestFailureInputReviewOpensOnceFromOriginalReceiptAndRecovers`、`TestFailureInputReviewConflictOpensOnlyProtectedInputMaintenance`、`TestDriveRuntimeProjectMultiFailureConfirmedRepair`、
`TestDriveRuntimeFailedValidationInputRevisionAndRecovery`、Shell 原生正文/多行/超界测试及 LLM exact C4 渲染恢复测试。
`TestDriveRuntimeSequentialFailuresToAcceptanceAndRecovery` 在同一 Run 中连接失败后的conflict受保护输入维护、
consistent实施修复、修复引入的真实build失败、另一个body/value变化的业务失败、fresh普通all-of、
消费其正式证据的definition_proof assessment及有序三ACK；Result持久化响应丢失后恢复不增加provider调用或工程执行。
夹具在startup前显式声明三个修复预算和现有profile deliverable证明映射，不扩live/default预算，不改变原operation期限。
真实 owner 主线仅脚本化 provider，覆盖失败→consistent 实现修复与失败→conflict 输入维护、fresh validation/
assessment/三 ACK 及恢复不增加调用；本地通过不代表 live 项目验收或真实模型语义稳定性已通过。

### 阶段内验证输入修订 v1

封存 Profile 可用 `ImplementationWorkPolicy.InputRevisionProtocolRef=validation/input-revision/v1` 声明阶段修订。
SM-2 的 exact complete input-review conflict 私有事件保留旧 generation，以 `input_review_revision` 回到 required；
唯一原 CWI、同一 resource owner 继续使用原普通实施 policy/scope；冲突 findings/owner protected targets/实际读取输入
三者交集只决定额外开放哪些受保护输入，不把整轮限制为只能修改验证输入。缺失交付依赖可按原 prospective
owner 分支创建，已有交付依赖可在原 existing scope 修正；原 findings 和仍未满足的义务继续保留。
受保护输入仅限 validation owner 声明的 `surface.InputTargetRefs`（不含普通可写交付 `*_test.go`），且 `CompileRuntimeValidationInputRevision` 不再通过 `FailedSourceInputs` 解锁主体 `Binding.InputReview.Files` 之外的目标；`RuntimeSemanticExecutionFeedback.PriorInputRevisions` 在 `FailureInputReview` 中按时间顺序携带同 CWI 最多 8 条最近历史修订摘要供独立重审避免重复/震荡，`RuntimeImplementationWorkingBinding.RejectedInputRevisionContents` 与 `RuntimeCandidateOperationManifest.RejectedInputRevisionContents` 携带同 CWI 先前已拒受保护输入的内容 hash 并在 `blocks/file`（`validation_input_revision_reverts_rejected_content`）及 Orchestrator dispatch/commit 边界阻止回退至历史被拒状态。
对于 `RuntimeValidationDiagnosticIsProtectedInputCompileFailure` 判定的受保护输入编译/静态检查失败（`Class = validation_build_failed`、`RecommendedEvidenceTargetType = validation_input`、`OwnerCode = validation_input_compile_failed`、`InputRepair == nil`、带非空 `FailureLocations` 且 `!TimedOut`），即使 `len(FailedChecks) == 0`，SM-2 仍通过 `RuntimeValidationFailureFingerprintForDiagnostic` 打开 `FailureInputReview`（并在 `runtimeFailureInputReviewSource` 按同一指纹反证原 receipt）：若审查结论为 `conflict`，按上述 `InputRevision` 仅解锁受牵连输入；若结论为 `consistent`，则沿 Profile `reopenImplementationWork: true` 路由重开交付实现并保持受保护测试输入处于 `ExcludedTargetRefs`。
新 `RuntimeValidationInputRevision` 保留完整原 binding/input/report 或 typed owner 结构观察，随 scope→semantic work→working binding→candidate manifest
→dispatch 封存；fresh load 反查原拒绝 generation 与 request/session，历史消费不能前向引用。旧 terminal purpose 留存，
待修订来源只允许真实 effect purpose，不允许 unchanged re-review 或借用 post-execution repair。未 opt-in 继续原 conflict/不可用失败。

已有输入的结构缺陷可由 owner 在原 `ProofRequirementUnavailability.Maintenance` 保留 exact binding、完整原文件和同包可维护目标。
SM-2 在 prerequisite-observed 或 focus-advance 的原 CAS 内，仅对当前尚未结算的 exact CWI、原 input revision 协议与 resource owner
登记 `OwnerInputRevision` 历史来源；完整 catalog 和原 prerequisite observation 保留，Required snapshot 不伪造 manifest、模型 request 或语义报告。
有 active dispatch/provider、未知/未完成轮、其它真实不可用义务、无原权限或重复完整物理输入状态时不登记。
历史按原 CAS 排序；同一 CAS 的非维护 retirement 后可追加一次维护来源。原观察失效后，以原 append-only invalidation observation ID
反查来源，不能把已失效观察恢复为 current。scope、fresh-load 和 dispatch 均反证 Definition、Workspace/Run、原来源和 bytes。

只有具体 operation 触及原 InputTargetRefs 时，File opt-in edit feasibility 才预览同一 edit、核对原输入 before hash、
变化后像及 Shell 结构观察；候选/最终 seal/dispatch reload 使用同一逐目标适用性。其它交付目标保持原 owner
权限、prospective/existing feasibility、真实版本边与 receipt，不套用验证输入结构规则、不借用输入 replay proof。
其它受保护输入仍在完整 exclusions 内。修复 effect 只消费这次旧报告的修复来源；新资源事实必须产生新的独立
review/普通 validation/assessment，旧报告不改写、不补 credit、不按原判据重复裁决未受影响历史事实。
修订不按累计次数停止；`InputRevisionProtocolRef` 保留精确输入写入许可，原 `MaxInputRevisionsPerCWI` 仅作不可变来源记录，不进入当前方法投影。完整物理状态重复保护与 proof/provider/capability budget 保留，真实 accepted receipt 零 CWI/validation credit；
资源失效后取得真实当前输入，再独立审查、执行全部原 validation 和终态交付。未知、stale、预算不足或混合/歧义来源不放行。
真实 capability 预算耗尽可在 dispatch 封存后、claim 前停止：SM-4 按原错误交给 SM-2，原 dispatch invalidated、原轮次保持未完成。fresh-load 必须独立核对 capability remaining=0、原执行记录仍 sealed 且无 claim/receipt；有 claim 或未知结果不得借此关闭。不得伪造失败回执、完成 hash 或 CWI credit。
Core 不解释语言/框架/项目语义；具体改法来自原 Profile/project 和完整审查反馈。SM-1/4 不获新决策权。
验证：input-revision 回归、input-review revision drive 回归，后者用真实 File/Shell/Run/Result/Workspace owner，
仅脚本化 provider，覆盖真实修改→fresh review→validation→ACK 与两处 restart；不等同收费 live 或十分钟公开 fullflow。

### File 原结果交付与内容绑定的工作语义上下文

SM-3 原 sealed dispatch/executionKey/fence 和 Run CAS 仍是 receipt 接纳唯一权威。SM-4 在把已 claimed 的 File 变更判为
unknown 前，可通过 File-owned `/file/runtime-operation/deliver-mutation-result` 请求交付已保存的完整原 receipt；
`CompileOperationResultDeliveryRequest` 只是原 claim 的只读投影，不是 physical call token。File 技术 guard、结果文件、
Found 或普通 response 均不授 effect/evidence/完成；驱动必须重读 Run owner。原回执不存在、确定拒绝或有界交付耗尽仍执行
原 unknown/预算门禁。工作 unknown 的同一失败 CAS 保留原 owner diagnostic（阶段、受限引用、bytes/hash），终态投影不得
将它替换为推测底层原因。SM-1 不变、不复活 failed；SM-2 仅消费最终可信事实。

工作 scope 使用唯一当前 `implementation-work-content/v1` exact 原文观察，内容是必需输入。生产 File adapter 在完整 scope target set
中逐目标读取完整正文，并再次真实读 manifest 核对原 revision；各目标保留 File owner 的读取容量，缺失/二进制/截断或漂移显式拒绝。累计 workspace 正文不再受另一个 128 KiB 总量门禁约束；provider context/token 容量仍独立拒绝，不能静默截断。
完整内容随原 scope private event/CAS 冻结，不借修订/重启重读另一个输入。旧封存 scope 不原地升级。
`SemanticWorkContext` 从原同 CWI 完整 round、sealed dispatch/execution、可信 receipt/version 边和历史原用途理由编译 priorRounds，
不受通用 16 receipt history suffix 遗漏影响，不另设完成账本。真实内容及 priorRounds 进入 semantic C3 shared work；C4 保留可信 receipt history 及闭合引用，C0-C2 和稳定前缀不变。

内容绑定请求封存 `semantic/shared-work`。provider `implementationIntent` 仅生成 remainingWork、reason、适用的 requirement reviews/selection
和前轮 outcome/reason；declarationRef、contentHash、前轮 dispatchId/receiptSetHash 由同一 frozen manifest 唯一派生。
provider echo 这四个 authority 字段明确拒绝；内部 typed intent、document hash/clone、owner admission 与重载仍保留全部身份。
字段精简同步 schema、strict decoder、compiler 与当前 provider 编码，不修补原始输出。
代码只检查身份、来源和有限形状；模型的理由不构成语义充分性、readiness、validation 或 CWI credit。
原 Goal/DoD、Profile、protected inputs、单次目标上限与普通独立验证均保持；累计轮次只作审计；业务差异继续在 Profile 和项目上下文。
必要修复仍走既有 revision/repair/fresh validation，不强制切换终验、不把重复抽样直至 PASS 当成稳定性。

### Semantic history segments v1 and work receipt settlement

`runtime-semantic-history-segments/v1` 将完整旧 generation 分为每段 16 条的不可变正文，
与最多 16 条的近期 `History` 同存于原 opaque Runtime record。16 是存储段大小，不再是单 Run 的规划次数预算。
空扩展保留旧 JSON 表示；仅新退休跨段时写入 `HistoryArchive` 并升级 ledger schema 为 v2，旧二进制必须拒绝而不能忽略 archive 后仅消费 tail。不迁移、重算或复活已失败的 Run。
每个 retirement snapshot 同时清除 tail/archive，禁止嵌套历史。原文、顺序、definition、scope、generation、
invalidation signature、provider/owner/binding/repair 来源仍逐项完整反证，不凭 segment hash 或展示投影授信。
归档 `GenerationCount` 必须与完整段正文数相等；丢失整段、缺少 archive 或降级 schema 均拒绝。

SM-2/SM-3/SM-4 仍在一次 Run aggregate CAS 中协调 execution、完整 owner receipt、真实 budget consumption、
工作 effect/collective round 与 generation retirement；段滚动无独立 I/O、提交顺序或可丢失的跨文件窗口。
Scope reservation 与 physical claim 前检查 storage representation。合法结构可以追加后续段，不再在 effect 后因
固定历史条数拒绝 receipt；非法结构在 effect 前拒绝。结构、来源、fence、scope 或证据错误仍拒绝，不能捕获任意
settlement error 后把 receipt 强行记成合法；真正缺原结果仍走原 unknown 合同。File 保存原 receipt、query-first、
有界交付及确定性拒绝即停止的合同不变，不通过重放 effect 或无限重发修复内部错误。

所有 source-ledger、working intent、输入修订/信息补充、assessment、binding preimage、
budget 和 fresh-load 消费者按 `AllHistory()` 的全序访问完整正文。段滚动不退款、不去重或改变原封存预算；
`runtime-execution-limits/v1` 的显式 proof batch 策略上界独立保持 17，不再从段大小派生。
每轮目标限制及 provider/capability/recovery 预算保持，累计工作轮次不作为停止条件，SM-1 生命周期不变。
这是一份记录内的分段存储，尚未减少总记录字节或启用延迟加载；仍须核对完整校验、clone 和 CAS 成本。

`runtime_semantic_history_test.go` 覆盖段边界、完整正文/顺序/反例、clone/raw-clone、重载、scope 与不退额。
`semantic_history_workflow_test.go` 通过真实 File owner、33 轮私有 event/CAS、四次完整 history rollover 和第 67 次退休，
随后以独立进程重读分段记录、重投 exact duplicate，证明零额外 CAS/effect/credit/预算。
它不是公开 fullflow 或真实 provider 验收。进度只读投影将 Runtime 已提交回执、工作轮次、unknown、validation、
CWI 和精确终态 ACK 分轴展示；owner 私存而未被 Runtime 接纳的物理 effect/receipt 不能从该投影推断。


### Original-requirement implementation progress

All implementation-work requests require the complete current owner content.
Original-requirement review is a current framework invariant, not a Profile version switch. The purpose document's
`implementationIntent.requirementReviews` covers the current CWI's complete original `SourceObligationChecks.CheckRef`
set in its original order; without finer checks the exact original declaration is one indivisible requirement.
Each entry contains only the exact ref and `workRequired`, avoiding repeated source text/explanations. The existing
`remainingWork`/`reason` explains the minimal selected changes. `selectedRequirementRefs` for an effect must be a nonempty,
unique subset of the proposed gaps. A terminal-proof purpose requires no proposed gaps and no selected implementation refs.
Missing/foreign/duplicate/reordered originals and contradictory purposes follow the existing bounded semantic rejection path.
This is consistency of a semantic proposal, not code-proven readiness, validation, or completion. Receipt/effect alone never
sets a review to false, satisfies a CWI, or advances terminal delivery. Core does not interpret project text or filenames.

SM-2 consumes the admitted purpose through the existing private event/CAS; SM-3 hashes/clones/persists the complete document,
including reviews and selected refs; SM-4 renders only the exact persisted version/context and re-drives existing transactions.
SM-1, original all-of Goal/DoD/StartupInput, fresh owner facts, protected inputs, original work/provider/capability budgets,
independent validation/repair, and three-owner ACK remain unchanged. No global every-N-round terminal switch is introduced.
Unknown Profile fields, including retired version switches, are rejected.

All semantic ExpectedDocument contracts require `semantic/shared-work`; unsupported request shapes are rejected.
Recovery and same-contract correction preserve exact source identity and budget without historical renderer selection.
An ordinary singleton coverage order with no implementation-purpose choice is compiled by the exact
`singleton_ordinary_order` rule. SM-2 records `CompiledOrder` manifest/document provenance through its private event/CAS;
SM-3 creates no provider session, usage or review for that order. Multi-member ordering, purpose choice and subsequent
proof/feasibility keep their semantic transactions. Compilation grants no readiness, effect, validation or completion credit.
Deterministic singleton proof-batch compilation (`CompileRuntimeSingletonProofBatchWithHistory`) also reuses an
already-committed original `consistent` `ValidationInputReview` when the exact `subjectHash` matches
(`singleton_unique_direct_validation_surface_reused_review`, recording source manifest/document/subject provenance
validated against preceding semantic history), without inventing new validation or skipping changed inputs.
`RuntimeImplementationWorkTerminalPurposeSelected` ignores `PurposeChoices` bound to completed `InputRevision`
rounds so an accepted `terminal_proof` survives intervening input-revision rounds.

### Intent-bound implementation and honest exhaustion

The existing accepted purpose generation is the unique original source of a working intent. The private working binding
retains its complete `RuntimeImplementationWorkIntentBinding` (original request/manifest/document/scope identities and
exact intent). Recovery joins complete semantic history, including archived generations; missing, duplicate, foreign,
stale or rehashed different preimages cannot replace that source. The same binding is committed by the candidate manifest,
required output, sealed dispatch and round hashes. Operations receives it in protected volatile C3. Post-render removal,
replacement or duplicate authority sections fail before a physical provider call; C0-C2 never contain the intent.

The next existing purpose transaction also reviews the preceding completed round, without another per-file model call.
Its `previousRound` supplies the original intent, affected complete before-content (or prospective absence), dispatch and
receipt-set identities. Fresh complete after-content and trusted target receipts retain their existing sources. The typed
`previousRoundReview` is mandatory and distinguishes `addressed`, `partial`, `diverged` and `inconclusive`; it is a semantic
proposal rather than owner-proven semantic correctness. Partial/diverged original gaps cannot disappear or be silently
removed from the original requirement review. The next selected work unit may address another original gap or necessary dependency; remaining gaps persist. Receipt acceptance remains a physical fact, never a review, validation or CWI credit.

The purpose grammar separates observations from permission to work. There is no cumulative work-round allowance.
`MaxRepeatedWorkStates` bounds visits to the same complete original-CWI resource state, independently of ordinal.
The compiler derives `RepeatedWorkStates` from completed original rounds and full target bytes, ignoring request IDs,
mtime/tree revisions and model explanations; fresh-load independently recompiles it from prior collective receipts. Matching prior round ordinals (`RepeatedWorkPriorOrdinals`) are derived by `SemanticWorkContext` into `C3.workContext` without altering `RuntimeSemanticPlanManifest` hashes or C0-C2 prefixes.
Different actual contents do not consume that repeated-state guard. It detects physical state cycles, not arbitrary
semantic wheel-spinning through different states; original provider/token/capability budgets remain mandatory.
`implementation_effect` reserves one bounded transaction. Its proof batch may combine independently feasible
create/edit proposals with the same `state_change` kind; the complete working proof-set gate checks unique disjoint
targets, the collective target bound, exact owner policy and protected inputs. The request schema uses that same
per-transaction bound. Ordinary terminal proof still allows only one proof per evidence kind and CWI. `terminal_proof` may request the original independent all-of
validation while truthfully retaining known gaps; it is neither a readiness declaration nor weaker partial acceptance.
Real validation failures still need exact owner-grounded repair and fresh validation. At repeated-state exhaustion,
`implementation_stalled` preserves unresolved originals and creates `implementation_work_repeated_state_exhausted`
without reserving work. `implementation_inconclusive` selects no effects and requires typed `uncertainty`:
`semantic_information_missing` or `target_scope_unavailable` with exact affected target refs. Owner-derived target
membership, exclusions and prospective policy determine candidate eligibility. A scope-unavailable claim that contradicts
those facts is rejected at semantic admission and follows the bounded semantic correction (`Attempt ∈ [0, RuntimeMaxSemanticCorrectionAttempts]` with same-violation early-stop), preserving its manifest,
stable prefix and original rejection lineage. When `implementation_inconclusive` carries `uncertainty.kind == semantic_information_missing`
within the per-`(Run, CWI)` budget (`MaxImplementationWorkInformationResolutionsPerCWI = 2`, monotonic across workspace manifest changes),
SM-2 raises `FailureClassGovernanceDependency` (`RequestedAction: "provide_implementation_work_facts"`, carrying deterministic owner-observed `stage`/`completedRounds`/`distinctStates`/`repeatedStates` facts alongside targets and question) to pause in `need_governance` /
SM-1 `blocked_on_decision` while keeping `SemanticPlanning` in `coverage_order_accepted` and `ScopePreview` intact; `Outcome == continue`
retires that semantic generation under `implementation_work_information` (`ImplementationWorkResolutionID`), clears `ScopePreview` and `Failure`
so fresh scope observation runs, and injects the resolved `RuntimeImplementationWorkInformation` strictly into C3 of subsequent manifests for
that CWI only (never modifying Goal/DoD, permissions, or budgets). `Outcome == fail` terminates via `FailureClassGovernanceRejected`; budget exhaustion,
`target_scope_unavailable`, and `implementation_stalled` close immediately as `implementation_work_review_inconclusive` /
`implementation_work_repeated_state_exhausted` (`semantic_observation_inconclusive` / `no_progress_exhausted`). No text matching or unbounded retry is used.
Input-review checks may nominate exact `dependencyTargetRefs` under a conflicting conclusion, separate from the actually
reviewed `inputTargetRefs`. The next scope projects those original check dependencies and current manifest membership/
candidate policy options; these are not permission, readiness or credit. Effect intent selects a bounded dependency set;
its frozen proof manifest, complete proof set, working binding and operation sequence retain that selection. Concrete
capability feasibility, permission, CAS/fence and receipts still gate effects. Dependency changes require fresh independent
input review, ordinary validation and assessment under the unchanged all-of criteria. Accepted historical purpose results
are consumed by exact source/content/hash joins, without re-admitting their historical semantic judgment during recovery.
Both preserve the accepted original semantic document. Exhausted-purpose `semantic_ambiguity` is rejected as
`implementation_work_exhausted_review_missing`
at pure admission, private persistence and ticket I/O; it cannot instruct users to alter Goal merely to resolve this internal
conflict. Genuine alternatives/prerequisite gaps retain their existing admission rules.

SM-2 validates sources, consumes observations and seals existing failure authority atomically. SM-3 preserves the bound
intent and exact review identities in existing transactions. SM-4 only re-drives those persisted transactions and delivers
the judged outcome; SM-1 ownership and lifecycle states are unchanged. Ordinary validation, exact repair, all-of CWI
convergence and Result/Workspace/Run ACK remain mandatory for success. Single-transaction target, provider, capability and repair budgets remain. Input-review revisions have no cumulative allowance. The protocol enables exact reviewed-input changes; complete-state cycle guards and original resource budgets still apply. Original source metadata is retained without execution authority; current Profile configuration rejects the retired count field. There is no `8*CWI`
round/choice ledger capacity or lineage minimum upper bound. Governance dispatch handoffs keep their separate
`MaxRuntimeImplementationGovernanceDispatches`. Existing Run facts are never backfilled, migrated or revived; current methods apply only at legal new transaction boundaries.

Progress projections expose current intent, last review, cumulative rounds and the distinct repeated-state guard,
separately from physical receipts, ordinary validation, CWI satisfaction and real execution budgets. Their detached
clones confer no authority. File per-target read, complete owner inventory and provider context capacities stay explicit; cumulative workspace
content has no additional 128 KiB ceiling. Complete history is retained in existing segments and shared-work local
references; no suffix replaces source history. No truncation, global business-context sharing, profile version switch
or domain-specific semantic heuristic is added.

Receipt-proven resource rollback may legitimately return to an earlier content hash. Prerequisite reacquisition may
consume the latest trusted after-image, but never a retired observation ID, an older delayed observation, or a value
superseded by a later stale finding. File manifest mtimes retain nanosecond precision to distinguish subsecond changes.
These are SM-2 freshness and capability observation corrections; SM-4 still only re-drives persisted work. They neither
modify receipt history nor revive failed Runs.


长任务中的前置条件失效记录保留原追加因果顺序，不能按签名排序。前置条件已经 pending 时，后继 owner 回执的 resource changes 仍保全于原索引；CAS 禁止重排、改写或删除既有记录。合法资源回退的 fresh observation 仅能依真实 owner receipt 的完整来源匹配恢复，不能复活 retired observation 或忽略更晚的 stale 事实。该索引不提供 validation 或终态 credit。

### 冻结工作正文与必需操作缺项

SM-2/SM-3 的 current working reservation 是 operations 输入正文的唯一来源：`CandidateWorkContent`
从原 `ScopeObservation.Content` 及 accepted purpose preimage 编译 detached `RuntimeCandidateContext.ImplementationWorkContent`。
SM-4 重驱复用冻结输入，不重新读取文件替换正文。LLM 在渲染前核对完整 content hash、bytes/SHA256、complete 状态和
唯一目标，再仅将 manifest 必需目标的完整正文及有 owner prospective 声明的 absent targets 放入 C4。缺失、漂移、跨来源
或渲染后删改为 context-integrity 失败，在 provider I/O 前拒绝；正文不改变 C0～C2，也不授 receipt/validation credit。

严格 decoder 对缺失必需槽位输出 `required_operations_missing`：原文 SHA256/bytes、manifest hash、完整 missingRefs 以及
所有 retained operation 值 hash。SM-3 可封存 `supply_required_operations` 的一次纠错 witness；LLM 端独立核对该集合为原
manifest 的精确补集。attempt1 必须补齐全部缺项、保留所有已有 operation 值，并重新通过完整 admission 和 owner gates。
不由代码生成语义参数，不接纳空数组为 no-op，不借补项增加目标、替换原选择或增加第三次尝试。未知/重复槽位保持严格拒绝。
回执、预算和 CWI 不因 correction grant 发生 credit；失败终态仍按原 Result→Workspace→Run ACK 链交付。

回归落点：`runtime/candidate_required_operations_test.go`、`runtime/implementation_work_scope_transition_test.go`、
共享 `runtime_candidate_required_operations_test.go` 以及 LLM 的正文 render gate 测试。

### 精确 provider 输入与请求效率

#### 阶段适用性与最小完整输入

Orchestrator 依当前封存任务、scope 和可信来源编译 typed 输入，LLM owner 按对应阶段合同校验并渲染。
完整 aggregate/owner 账本不默认成为每轮 provider 正文；适用成员、身份、权限与预算仍由所属 owner 计算。
阶段投影必须区分必需、条件适用和不适用，不能将“不适用而省略”混同“必需内容缺失”。
实施完整 scope/前轮因果、输入审查全文及全部合取责任、修复精确失败来源继续遵守现有门禁；改变这些门禁必须
同步 producer、typed contract、LLM 投影/integrity、冻结输入、审计与恢复回归，不单独删字段或降级校验。

需要且未变化的正文按精确请求内容复用；新投影只在合法新事务边界使用。SM-3 继续封存实际完整输入与来源，
SM-4 只复用原冻结事务，SM-2 不从缓存或输入选择取得新 credit，SM-1 不变。相关规范见根目录 `AGENTS.md`
及 [LLM 输入适用性合同](../../../../docs/00-core/llm-input-applicability.md)。这是持续收口约束，
不是现有所有阶段已完成最小化的声明。

SM-3 在物理提交前通过 LLM owner 预检冻结完整 ProviderRequest、原角色消息块、schema 与 cache key；配置凭据不进入载荷。
原件存于 Orchestrator 受限 ArtifactContinuation，aggregate request session 仅保存 bytes/SHA256 索引。session CAS 前中断
复用已保存原件；缺失、错域或损坏明确拒绝，不从新文件补造。SM-4 优先处理已持久 document-complete、terminal 或
submitted-without-outcome，未知物理结果仍按 unknown 结算，不因输入原件缺失重发。允许的 correction 保留原 C0–C3、
schema、角色消息块和路由 key，仅投影该合同允许的新 C4/C5。fresh 请求才消费当前布局。

provider token reservation 在唯一 SM-3 submission CAS 中由同一封存 `ProviderCeiling` 与
`ExpectedDocument.MaxOutputTokens` 编译；semantic、operations、correction 和完整文档恢复共用此入口。
没有 exact tokenizer 时，input reservation 覆盖 provider 声明的整个 `ContextWindowTokens`；
不能把字节估算、`MaxInputTokens` 的装配目标或 `context - maxOutput` 当作实际 native input 上界。
output reservation 等于原封存、实际提交的 `max_output_tokens`。新 activation 的默认 token policy
保留 Run 总额，不再把固定 131072 当成所有模型的单次容量；已有 policy/allocations 不重新编译或扩额。
原封存 MaxIncrement 或 Run 余额不足时，在零 physical call 下返回 typed `execution_budget_exhausted`，
携带 dimension、required、remaining 与适用的 maxIncrement。精确 usage 仍按原物理身份原子结算一次；
超出声明容量的 owner fact 不截断、不 top-up，错误保留 logical/physical、dimension、actual 与 reserved。
SM-4 消费原冻结 ceiling/ExpectedDocument 和原账本，SM-2 保留预算失败分类；SM-1 与三 ACK 不变。
此预留不是 exact token 计数或通用内容切片器；完整适用输入仍由原 owner 编译、精确复用和容量门禁处理。
回归：`biz/runtime/provider_token_reservation_test.go`、`biz/runtime_semantic_preflight_test.go`、
`../../blocks/llm/biz/runtime_provider_input_test.go` 与 typed budget contract tests。

C1/C3 的本地引用仅共享同请求内逐值相等的正文或原意图；提交前展开核对完整 owner 输入。普通 order 不携带工作正文
或要求 implementationIntent；purpose/proof、独立输入审查与终验仍保留所需完整语料。实际 bytes、展开 bytes、引用数及
阶段组件来源沿原 audit 投影，既不是 token 估计，也不是第二套预算。共享快照断点仅为 requested hint；远端生效、
native uncached tokens、费用及模型语义稳定性须独立验证。SM-1、原规格/预算、工作回执和终态三方 ACK 均不变。

回归入口：LLM `runtime_*refs_test.go`、`runtime_provider_input_test.go`、`runtime_request_metrics_test.go`；
Orchestrator `runtime_provider_input_test.go`、`runtime_semantic_preflight_test.go`、runtime `semantic_planning_test.go`。


LLM provider 适用性纯投影不改变完整 owner context：普通 order 排除 execution history；purpose/proof 保留其完整工作因果。
operations 的 generation/preparation 仅属于封存 state-change task，InputRevision 依 exact recipe 保留原修订指令；
证据/assessment 按当前 focus、CWI、允许引用及精确失败选择，不能以 recent-N 替代原因果。工作正文可精确引用
同一 frozen request 的 C3 corpus，展开后的两个来源均独立校验。SM-3 仅 fresh 请求使用新分段/选择，SM-4 的原冻结
消息、schema、cache key 和已发操作不重渲染；SM-1/SM-2、权限/预算、原验收、receipt/终态事实与三 ACK 不变。

operations 正文复用由 LLM owner 的唯一闭合 codec 完成：C3 generation corpus 与本次 inputRevision 的适用原文件是
inline 来源；C4 work 仅可引用 C3，changeReview 可引用 C3 或已经展开的 work，最后展开历史 operation values。
渲染门禁与冻结 correction 组合消费同一展开值，核对完整 owner scope/前轮因果及 manifest-bound 原报告、recipe 和来源，
不重新裁决报告语义。changeReview 的完整当前成员与工作正文的 manifest 必需目标各守原适用范围；复用不删除未选写的依赖。
SM-3 新请求编译及 SM-4 原冻结输入消费边界保持不变，不以新编码重渲染旧事务、不扩 provider ceiling 或预算。

验证输入报告的同一 check 内 criterionText 必须唯一；同一 excerpt 的联合消费者使用单条 obligation，finding/reason
保留全部适用缺项、冲突和 unknown，不以某一消费者 covered 抵消其它责任。SM-3 的严格 decoder 从纯 validator
保留精确 checks/obligations 路径、闭合 actual 分类和 owner 规则（重复时包括首次 occurrence 的位置），沿原 semantic
violation/observation/directive 传递到 C4；不以 generic incomplete_or_unbound_review 替代具体报告错误，也不把原始
诊断正文当纠正 authority。schema 说明、初始 C3 规则与 owner 校验一致；同请求 correction/恢复不改变冻结 C0–C3。
SM-2 仍只消费合法报告：真实 missing/conflict 走适用输入修订或明确失败，unknown 走原有有界事实澄清；结构通过
不授 proof binding、普通 validation、CWI 或终态 credit。真实 owner mainline 覆盖重复结构纠正后仍需修订输入、
独立复审/验证及修订退休后的恢复；原 Goal/DoD、预算与历史原件不变。

SM-4 的 Result 错误可保留 receiving-owner typed TerminalDeliveryFailure 阶段和 immutable mismatch 字段路径，
原始 cause 不丢失；同一交付的写入/返回/ACK 仍按原事务和三 owner 顺序处理。该诊断不新增重试、修改 material、
复活 Runtime 或 SM-1 终态权限；生产具体 conflict 根因须由现场原件及确定性重放证明，不能以隔离成功替代。

结构维护闭环回归：`biz/runtime_validation_input_revision_mainline_test.go::TestDriveRuntimeStructuralInputRevisionRealOwnersAndRecovery`
使用真实 File/Shell/Run/Workspace/Result 与 scripted provider，覆盖结构观察→真实输入修改→独立重审→普通 validation/assessment
→三 ACK，以及来源 retirement/receipt 两个恢复切点、原观察删除和 catalog 篡改拒绝；不等同 live 后继验收。


### 输入修订候选的 File/Shell 事实组合

SM-3 原 feasibility 接点读取 File 精确拟写入 bytes/replay proof，再以 Shell receiver-owned typed query
复用其结构规则。Core 不解析 Go，不直连能力 service/repository。结构结论与完整后像保存在原候选
feasibility record；成功封存继续按原规则消费预封存事实，失败候选保留原事实。未声明要求的冻结事务不追加 File 后像读取或 Shell query。
对于面向 `ProofRequirementPreparation` 的新建验证输入操作（`file/write`、`patch/apply:file_write`），manifest 编译器在纯 owner-neutral 边界绑定对应的 `InputPreparation` 与 `RuntimeInputStructureConstraint("content")`，并沿同一 File 后像 Preview 与 Shell `TopicInspectRuntimeValidationInputStructure` 预检通道收敛；结构失败沿原一次候选纠正处理，零磁盘写入，不伪造成执行失败或语义审查。
同样地，当已处于 `bound` 态的 `owner_fact_acquisition` 在 accepted effect 后收到 Shell `ProofRequirementUnavailabilities` 携带的 `Maintenance` 时，SM-2 `retainRuntimeOwnerInputRevision` 在核对当前 acquisition 绑定与一次性消耗条件后，于同一 CAS 内原子重开该 CWI（`owner_fact_acquisition_input_maintenance`）、记录本次 `NoProgressOperationShapes` 并保留该 `OwnerInputRevision` 进入有序结构维护；不符合原条件或物理状态重复时 fail-closed 收口为 `owner_fact_convergence_exhausted`。
manifest 声明的 `authorized_input_owner_structure` 不合格时沿原一次候选纠正，
不伪造成运行失败/语义审查，不产生 File effect。final admission 与 aggregate fresh-load 反查同一
transaction/manifest/operation/原 revision/前后像；丢失、篡改或跨 Workspace 事实拒绝。
完整原 corpus 的容量事实由原 InputRevision 确定性派生并投影到新请求 C3：文件数、总 bytes、上限、剩余 bytes
及每个授权目标的替换后像上限。Shell 对完整合法 File 后像超出 corpus 限制返回
`validation_input_review_capacity_exceeded` 正式观察，adapter 复用原
`candidate_owner_constraint_nonconformant`／`correctable_once`，不新增容量 Loop 或治理票。
坏 hash、来源及传输边界仍拒绝；一次纠正仍超限沿原 `candidate_retry_exhausted` 结束。
不删除 corpus 成员、不扩容，也不以容量可行授予新后像语义审查或普通验收 credit。
SM-2 的原义务、权限、预算和后继选择不变；SM-4 重驱原候选记录，不重复已完成 provider 请求；SM-1 不变。


### 验证方法的冻结声明与维护上下文

新 Shell 输入审查 subject 声明 `EvaluationScope=input_semantics`，subject hash 与 C3 完整投影绑定原范围。
checks 和 diagnosticSources 的 inconclusive 必须携带 `uncertaintyKind=semantic_information_missing`，说明具体
输入含义缺项；未来执行耗时/成功、assessment 与终态交付待观察不属于本阶段信息缺失。SM-3 在原报告准入
入口拒绝错位或未分类的不明结果，沿现有有界 semantic correction 处理（最多 `RuntimeMaxSemanticCorrectionAttempts = 3` 次，同违例集合早停为 `semantic_plan_correction_stalled`），不开事实治理票、不自动改判
consistent。真实语义不明仍由 SM-2 沿原治理路径处理，已知矛盾/缺项仍保留原修订与失败路径。
输入一致不保证后续能在总期限内成功：Shell 按原期限执行全部必需阶段并产生真实耗时/超时，随后独立
assessment/三 ACK 才能授相应 credit。冻结 subject 不追加范围，已提交报告不重新裁决；SM-4 恢复原请求，
SM-1 不变。`TestDriveRuntimeInputReviewDoesNotWaitForExecutionTiming` 覆盖 check/source 错位→同事务纠正
→真实普通验证/assessment/三 ACK 及持久化切点恢复，恢复不比同样纠正的连续执行增加模型调用；这是离线回归，不代表 live 验收。

新 owner input-review subject 可显式声明 `Recipe`，hash 绑定原方法/期限，catalog 完整性检查要求与该 owner
原 recipe 逐值相等。SM-3 input revision compiler 只从原 subject 的声明派生原方法，不能从当前默认值或历史
catalog 推断并追加到未声明的方法中。结构维护来源保留同一原方法及完整原 catalog/observation，fresh-load
反查不可遗漏、替换或借用其他事务。opaque recipe owner 不要求暴露 Shell command。
SM-2 原完整 all-of、输入修订许可、工作物理状态保护、普通验证与验收 credit 均不变；SM-4 仍恢复原 aggregate/
冻结请求，不补写历史原件，SM-1 生命周期与交付三 ACK 不变。
当前 software-dev 新事务方法总期限为 600000ms；原消费预算、已封存 recipe 与更早父 deadline 不扩大。
这是方法容量与上下文事实收口，不建立跨 CWI PASS cache，不把共同 build/test/race 当作逐项行为证明。

当前 Shell project input-review scope 同时声明合法的实际 delivery/新 Go-built 程序观察、原 instrumentation 和共同
deadline/cleanup；purpose 与 operations 从完整原 subject 消费该事实。编辑 targets 不表示执行方法限制。
真实交付断言可执行但目前失败与验证输入缺断言/无条件占位失败分开；前者由普通 validation 产生真实结果，后者
仍需 criterion-preserving 修订。模型不能以交付文件缺失直接推导不可恢复或另造 Definition ambiguity。
验证：`TestDriveRuntimeInputRevisionDeliveryDependencyAndRecovery` 用真实 File/Shell/Run/Workspace/Result owner，
仅脚本化 provider，覆盖缺失依赖创建→同依赖修正→原 input 修订→fresh review/validation/assessment/三 ACK，
并在原报告 retirement 和依赖 receipt 后恢复，调用数与不中断执行一致；不代表已部署 AI Proxy 终验。

### Reconciliation 正式结果消费与依赖续接

reconciliation generation 与已完成暂停都是 append-only 审计事实，条数不作为累计执行预算。
当前请求归档、binding-set retirement 与读取校验不再保留固定 16 条停止门禁；不截断原件、不清零预算。
当前事务成员数量、唯一未恢复暂停、真实来源、权限、资源和单次／repair／provider／capability 预算仍独立约束。

Shell 成员沿原 request 有界批量只读查询。Core 从 exact completed validation binding/operation/receipt
投影只读来源，Shell 检查原件身份并观察其正式依赖 selector；不编译或运行历史 recipe，不共享隐式执行。
无正式结果明确 unavailable，实际依赖变化明确 changed，SM-2 在原 batch CAS 保留或撤销受影响当前 credit。
原结果、历史 effect、raw 与审计用途继续保全，不改判旧语义、不追溯补 credit。

依赖撤销和后继让位由同一 SM-2 迁移完成。历史来源沿原映射普通消费者重验；安全暂停保留后继原 binding、
可选的既有 effect、repair debt 和预算。active dispatch、submitted provider、unknown 等不跨越原事务边界。
恢复要求 fresh ordinary all-of、独立 assessment 和 owner applicability 观察，之后恢复原后继；无合法来源准确失败。
同一暂停保留完整消费者集合，正式新观察只追加 exact 新来源；原 source 和已完成消费者 proof 不可改写。
每次只推进现有 eligibility 允许的消费者，保留后继原绑定/effect/repair debt；全部消费者及当前前置满足后恢复。
多消费者真实 owner 回归覆盖来源逐次到达、暂停/来源归并/消费者完成/恢复切点，独立进程恢复保留同一操作身份和预算。
同一已冻结请求保持原输入与身份；SM-3 最终 admission 的 typed disposition/code 不再被统一包装为 ErrConflict，
SM-4 保留准确失败分类而不据此新增自动 retry 或执行 authority。

SM-1 生命周期不变；SM-2 裁决当前 credit/focus；SM-3 负责封存操作链和最终门禁；SM-4 只恢复正式 aggregate，
按 Result→Workspace→Run 三 ACK 交付。主 Loop 不增加按 CWI、失败文本或领域细节分派的分支。
真实 File/Shell/Run/Workspace/Result 回归覆盖历史 effect→独立验收→后继变化→失效→原消费者重验→原后继→三 ACK，
暂停／恢复 CAS 前后切点及后继 effect 前变化；provider 为固定 fixture，不代表 live 模型或公开 fullflow 验收。


### 输入修订与终态的正式来源消费

受保护输入的增量维护完成后，旧 `InputRevision` 仍只消费一次。SM-2 在普通 work scope/purpose
生成前，从同一次 receipt settlement/CAS 保全的真实 owner 资源变化边判断当前输入或其声明依赖是否相交。
仅有 proposal scope、无关目标/owner 的变更不触发新审查；在途工作、正式 failure、exact repair 和
failure-input-review 继续各自原事务。该需求只由现有工作、原来源及失效记录派生，不新增 pending 队列、
已校验标记、预算或写权限，也不重开旧授权。scope 入口和 semantic manifest 消费同一 owner 内部投影。

需要审查的新后像沿普通 semantic/input-review 路径取得 fresh owner subject 并保留对 `subjectTargets` 内文件后像 `ContentHash` 的精确校验。新 conflict 才产生新 exact
维护来源；consistent 在同一普通证明事务内继续 feasibility、all-of 和独立 assessment，不先退休报告再
发 purpose 请求重判同一输入。SM-3 原冻结/纠正保持原输入，SM-4 从正式聚合恢复；SM-1 和三 ACK 不变。
`TestDriveRuntimeIncrementalNativeMaintenanceAndRecovery` 使用真实 File/Shell/Run/Workspace/Result owners，
从未接 owner runner 的多个旧输入分轮移除旧执行、只加 helper、再接入口，随后串起真实输入冲突、
编译/行为失败修复、fresh all-of、definition_proof 及三 ACK，覆盖 partial receipt 和 Result 响应丢失恢复。
脚本 provider 只证明该机制，不代表线上原项目或真实模型稳定性已验收。
失败输入已审查的历史结果只能为当前 focus/CWI 的 exact binding 保留操作就绪性。
前驱 CWI 保留的 binding 不能跳过后继规划；同 CWI 换 focus/binding 后也不能借用旧审查。
该消费边界不重判原报告，不改写原结果或预算；公开 authoring 多 CWI fullflow 必须验证
真实失败修复、fresh 验证、重开前驱及评估后的后继规划，不用局部修复成功代替完整验收。

输入修订的 accepted review 与 owner observation 在各自接纳入口判定；后续投影不再次接纳整份
semantic document。一次 owner transition 中统一投影完整原来源，反查新 consumer、精确唯一消费及
当前 pending/focus；不逐条历史再递归编译全部 Pending。新或实际变化的 generation 仍按原
Profile/startup 合同接纳，未来报告借用、重复消费及 scope 漂移继续拒绝。原报告与当前事实分开：
已完成且无失败 receipt 的工作才消费 pending，报告本身不创造 effect 或普通 validation credit。

原 provider request 只有在其 generation 与唯一 request 都与正式前像逐值相同时才消费原裁决。
缺失、重复、变化或未完成的 request 回到原来源门禁；owner observation 不伪造 provider 请求。
来源投影只存在于本次调用，不保存 PASS 标记、跨请求缓存或新的 authority。raw 外部输入仍由
唯一 owner admission 判定，原件、CAS/fence、预算及实际文件版本边不变。

SM-4 terminal delivery 与 snapshot-source 消费正式 owner aggregate，不重新接纳全部历史。
当前 exact snapshot/source、首次 fresh owner proof、material seal 和 Result→Workspace→Run
三 ACK 各按原合同执行；恢复重驱同一原材料及交付身份。缺失/变化的实际来源不能由旧结论掩盖。

此收口影响 SM-2 当前输入维护适用性、SM-3 新来源接纳与原 request 来源、SM-4 消费及恢复；
SM-1 生命周期不变。不改变模型 schema/布局、权限预算、Goal/DoD、独立 assessment 或终态准则。

### Semantic schema 的请求适用范围

SM-3 新请求的 input-review schema 仅由本请求精确 CWI 成员生成：proof batch 使用当前 batch 成员，
coverage order 不要求 review 输出，完整 schema 使用当前 manifest 成员。owner catalog 保全的其它
历史 binding 不因此成为本请求输出义务；不能用全 catalog 历史扩张当前请求容量。
manifest 本身仍完整接纳，当前成员的原 subject、全部 checks、合取义务、诊断源和 local evaluator
继续执行；原 provider ceiling、权限、预算、Goal/DoD 及验收 credit 不变。

schema、prompt 中的紧凑 schema 与渲染后完整性检查使用同一个当前请求 compiler。
SM-4 的已冻结输入、same-contract correction 与提交恢复继续消费原 schema，不重新渲染。
SM-1/SM-2 不由此增加迁移、授权、验证成功缓存或新的权威来源。


#### 按当前目标吸纳阶段覆盖项

既有 `driveOneRuntimeTransition` → `advanceRuntimeConvergence` → SM-2/SM-3 事务是唯一执行主链。
开发收口覆盖项按当前事实在分解、实施、验证、评估、恢复及交付阶段调用所属组件；不把开发覆盖表变成每轮
全量预检查或第二执行 authority。新任务只处理完整适用范围，未触发的覆盖项保留而不执行。
普通 validation、owner-fact acquisition、Definition assessment 和 terminal credit 是不同产物，不互相替代。

assessment candidate 的 purpose 消费正式 CWI 行的 exact `CurrentBindingRef`，由原 manifest scope、accepted batch
request/proposal identity 和完整 document hash 唯一定位来源，再读取该 CWI 原 obligation 的 purpose。
相同 manifest hash 的不同请求、retired generation、重复来源、缺失/漂移引用及跨 Workspace/Run 都不能混用。
此处不重编全历史 catalog、binding 和 purpose 索引；完整 raw 接纳及显式离线审计仍由原来源校验负责，
任意自组 struct/hash 不因消费函数存在而成为正式 owner 状态。返回 owner-fact acquisition 值独立复制。

SM-2/SM-3 的 candidate manifest、complete admission、pre-seal 与 owner-fact settlement 消费同一当前来源，
独立 assessment、原 CAS、冻结请求和信用规则不变。SM-4 在续完 terminal/wait/submitted-provider/clarification
原事务后才按当前需要查询 semantic readiness；治理和新操作仍受既有 authority 门禁约束。SM-1 不变。
新事实只由原 owner 在合法事务重验受影响项并产生新结果；旧结果保留其当时含义，不重写历史或重发 effect。


### 新请求的 scoped 变更事实投影

`runtime.ChangeReviewContext` 消费正式 aggregate 的唯一 dispatch/execution/fence/receipt 链，
按 owner 已选择的完整当前目标正文收集全部适用 accepted changed durable effects，保留原 sealed operation 完整参数及 hash，包含辅助 effect，
不使用 recent-N 或本 CWI priorRounds 代替证明集合，不重新执行 effect 或历史业务判定。
阶段适用性由合同闭合限定：`operations` 仅 `need_assessment`（`RuntimeCandidateChangeReviewApplicable`）携带 `ChangeReviewContext`，`need_state_change`、`need_validation`、`need_governance` 等非评估阶段不携带并 fail-closed 拒绝；`semantic` 仅带 `WorkContext != nil` 且 `PurposeChoiceOnly` 的 `coverage_order` 工作审查阶段（`RuntimeSemanticChangeReviewApplicable`）携带，普通 `coverage_order` 与所有 `proof_batch` 均返回 `nil` 并由契约校验拒绝混入。
现有目标的首个前像及合法中途变化的前像沿单一当前合同消费：对 existing target 产生持久变更的操作在 File owner 只读 feasibility 阶段生成 owner 校验的 UTF-8 `Preimage`（受 `DefaultTargetSnapshotBytes` 约束且与原文 SHA-256 及适用 `ReplayProof.BeforeHash` 一致），经 `RuntimeCandidateFeasibilityRecord` 封存进 `RuntimeOperationExecutionRecord.Preimage`（并通过治理续接 `governanceResumeAuthorityFeasibilities` 保留至续接执行记录）。`ChangeReviewContext` 直接校验并消费提交来源对应的 `execution.Preimage`，不再从 `ImplementationWorkCommitment`、`CandidateRequestSessions.MutationInputCatalogs`、mutable current catalog 或历史文件兜底反查前像。
仅投影所选目标及 receipt.BeforeHash；缺失/非 UTF-8/目标或 hash 不匹配/篡改明确拒绝，禁止从当前文件或任意历史相同 hash 伪造 baseline。
当前观察可不同于历史 after-image；它是新事实，不改写旧结果或追补旧 credit。

完整性只覆盖确切的当前目标集合；不将它宣称为整个 Workspace 或已删除资源的完整历史。
当前 receipt 只有单目标 content 版本边时可编译；多目标 aggregate hash 或无法定位原前像时以具体
`semantic_change_review_source_invalid`/`candidate_change_review_source_invalid` 在 provider 前拒绝，禁止伪造 baseline。
完整适用事实仍不可判定时保留原 inconclusive 终态；本改动不增加通用重试、后继 Run 或新 authority。

SM-3 在合法新请求边界携带/冻结事实，SM-4 继续恢复原请求；SM-2 的普通验证、独立 assessment、
credit/reopen 与终态裁决不由该投影替代，SM-1 不变。完整性/来源拒绝不消费 provider 调用或授予验收 credit。


### Semantic request history applicability

普通 coverage order 及 `FailureInputReview` 均不适用 receipt history：`SemanticExecutionHistory` 与 `RuntimeSemanticExecutionHistoryApplicable` 在 `m.FailureInputReview != nil` 时返回精确零值并拒绝非零 `executionHistory` 注入，不扫描和组装整个 receipt/dispatch ledger 再让 LLM 隐藏；purpose choice 和 proof 按阶段作用域筛选已提交回执——仅保留与当前可见 CWI（`RuntimeSemanticVisibleCoverageWorkItemIDs`）或可见目标范围（含 `OwnerCatalogs[*].ValidationSurfaces[*].ProofRequirementBindings[*].InputReview.Files`）相交的回执（保留原始 1-based 稀疏升序 `ReceiptSequence` 与精确 `TotalReceipts`/`OmittedReceipts`）。`ModifiedTargetOrder` 由 `RuntimeModifiedTargetOrder(aggregate.OperationReceipts)` 按 `Changed == true` 的首次修改顺序确定性派生并传入 semantic 与 candidate 请求上下文，供 LLM owner 对 `C3.runtime-shared-files.sharedFiles` 执行稳定性分层排序。完整 `priorRounds` 及 `changeReview` 版本链不受该 suffix 裁剪。对带 `Validation` 的历史回执，仅与当前请求可见 CWI 相交且属该 CWI 最新序列号的回执保留完整 `Validation` 与完整 `Diagnostic`（含 `FailureLocations`）；out-of-scope 或同 CWI 已被更新验证回执替代的历史验证回执只投影有界 `ValidationSummary`（`RuntimeSemanticValidationReceiptSummary`，保留 checks、`DiagnosticComparisons`、`FailedSourceInputRefs` 与 explicit 缺失/截断标记，省略 `CheckFailures` 与 `FailedSourceInputs` 文件正文）及 `ProjectRuntimeSemanticExecutionDiagnosticSummary`（省略历史重复 `FailureLocations` 以避免 64 KiB 容量耗尽），两者在合同中互斥且严格校验。主 Loop 仍只调用现有 owner 编译入口，不新增调度/缓存或历史业务重判。此变化只作用于新 SM-3 请求；SM-1/SM-2 及 SM-4 原冻结恢复和交付合同不变。

### 验证执行语义与不可用诊断收敛

SM-3 候选接纳及有限 correction frontier 共用 owner-private `candidateadmission.OperationReplayShape`。
managed validation 的执行由封存 binding 和 recipe 选定；可选 `targetRefs` 不缩小 owner 完整 scope，
因此有／无该字段不能成为同输入重跑或合法 correction witness。其他操作保留原结构 target 语义。
原 operation ID、结构 hash、dispatch、executionKey/fence 与历史拒绝原件不改写；
manifest/target/权限门禁仍在重放检查前执行。合法新 binding、recipe 或真实修复边界按现有合同履责。

SM-2 在原 rejected validation receipt→fact CAS 中消费准确 `ExecutionConjunction`。
原生输出 incomplete 或 `Storage` 有明确 omission 时，当前 failure 为
`validation_diagnostic_output_unavailable`，记录 stage/stream、原 exit、knownFailure、接收/保存 bytes、
omission 及原 failure code；原 receipt、EvidenceFact、诊断和历史结论不变。
该确定失败直接终止，不猜 repair target、不打开普通修复生成、不消耗新的候选或操作预算，也不授 credit。
完整原文与完整归因分开表达。Shell 的 `ValidationFailureDiagnostic.Unavailability` 是闭合 typed 原因，
包括 assertions/sources/capacity/reproduction/behavior/input/execution/deadline，不依赖 reason 字串推断。
有完整原生断言和精确来源时，即使缺独立重现或行为归因也先走上述受影响输入重审；输入一致不能补足归因。独立诊断实际未复现但已保全完整原失败、所有原 case 的执行及逐源真实行为时，
继续原受限修复链；此分支不是 Unavailability，也不以 coverage 宣称根因。
断言、来源、容量或输入版本不满足时，当前 failure 为 `validation_failure_diagnostic_unavailable` 并精确终止。
原 receipt/failure code/exit/budget 不改写，typed 不可用结果不得携带 repair target/input-maintenance authority。
失败后的 provider feedback 仅投影适用失败检查和其执行/冲突状态，排除无关通过清单；所有 skipped/incomplete
状态及原生断言继续保留，超界仍明确拒绝。原完整观察保留在 receipt，不把普通 native PASS 当作当前 CWI credit。
C4、正式来源 hash、冻结/纠正/恢复和渲染后门禁都绑定该 typed 原因；C0～C2不因动态失败改变。
`validation_diagnostic_output_test.go`、`validation_diagnostic_unavailability_test.go` 覆盖原回执 CAS、重载、duplicate、
响应丢失、预算保留/耗尽、三种重审结论与完整诊断负例。真实 owner 主线核对重审及终态交付不重复执行。
SM-1 生命周期与三 ACK 顺序不变；SM-4 只恢复原 aggregate/receipt，不从分块存储重建 authority。

能力 owner 可在原 stage 内返回 typed `NativeExecutions`（封存 source/native 身份、实际 executable hash/argv、
时间、exit、终止/cleanup 与独立 raw storage identity）及 `NativeSourceFailure`。这不是额外 all-of stage、
dispatch 或 proof credit。接收边界核对来源属于本次 binding、唯一性、父 stage 时间范围和原文完整性；
不解释具体测试语言、进程拓扑或重做能力 owner 的来源裁决。完整合取及可修复诊断均要求其适用子原件完整。
SM-2 继续消费正式失败/重审与原 all-of/assessment；SM-3 保留唯一 sealed executionKey/fence/receipt，
SM-4 只恢复已提交原件；SM-1 与三 ACK 不变。`runtime_native_source_channel_mainline_test.go` 使用真实
File/Shell/Run/Result/Workspace owners，从输入冲突维护到不同实施/构建/业务失败、fresh all-of、独立 assessment
及三 ACK，并核对 receipt 与 Result 响应丢失恢复不增加 provider 请求。这是脚本 provider 的本地机制验证，非 live credit。


### 输入重审引用编译与语义拒绝交付

新 semantic proof-batch 的唯一 provider wire 不含 `checks[].inputTargetRefs` 或
`diagnosticSources[].inputTargetRefs`。模型保留完整原准则摘录、逐义务 finding/reason、精确 observed
`inputTargetRefs` 与全部适用 proof consumers；SM-3 strict compiler 从义务引用并集派生 check scope，
从本次 frozen sourceIndex 解析本次 exact owner/recipe/CWI/declaration binding 的 sourceRef 并派生 source input。
可选 `supportingInputTargetRefs` 仅选择其它已观测 helper/fixture，不得重复 source anchor。
未知/过期/外来引用、缺项、非 canonical 集合与被替代字段明确拒绝；完整 typed report 仍持久化，
报告 hash、scope、容量和 SM-2 consistent/conflict/inconclusive 分流不变。派生身份关系不给语义判断或验收 credit。
`runtime_validation_input_review_wire_test.go` 覆盖无损编译、schema/decoder、引用隔离和负例。
冻结 request、same-contract correction 和恢复仍消费原身份与原件，不重渲染或改写旧报告。

语义拒绝生产入口对不适用的 `RequiredCoverageWorkItemIDs` 保持 nil，避免 `omitempty` 将内存空数组写后
读回为 nil 后，严格 Result closeout 比较冲突。该修复不规范化旧原始诊断、不放宽 Result 比较或重置恢复额度。
`biz/runtime_semantic_failure_delivery_test.go` 从真实 strict decoder 拒绝开始，经 SM-2 原额度耗尽、
SM-4 immutable seal、文件 Result read-back 到 Result→Workspace→Run 有序三 ACK；覆盖三个 owner
持久化后响应丢失与恢复，模型调用数不增加。SM-1 只消费既有 Run owner 终态交接；失败不授普通验证或 assessment credit。

当前 owner transition 的历史定位索引只在一次同步 compiler 内存在，并保存原 typed 值；每次命中仍完整 raw 比较，
不保存校验结果、不跨事务复用。历史保全比较使用已有 DeepEqual 等价纯比较器；CAS、当前 joins 和新输入准入不变。

### 权威结果消费与当前 wire 收口

SM-1 的 lifecycle/recovery inventory 与 SM-4 的 projection/high-watermark 读取只消费必要 owner 元数据；
不因为启动、查询或恢复重新建立历史 authority 图。精确 aggregate 恢复仍消费 Run owner 原件，request/effect 前置持久化、
receipt/CAS/fence 及 Result→Workspace→Run 三 ACK 边界不合并。
SM-3 的 validation input review wire 不包含模型生成 subjectHash；由 compiler 绑定本次 exact subject。
diagnostic source 使用 frozen sourceIndex，内部恢复原 sourceRef 和固定 input ref；集合引用允许排列变化，
但空白、重复、越界及真实缺项继续拒绝。原文、冻结输入、same-contract correction 和 unknown 恢复身份不变。
SM-2 的当前依赖失效只撤销受影响 consumer credit；旧普通 proof 仍作为原历史事实保全，重新开启的 consumer 需要新的
普通验证和独立 assessment。测试覆盖同一 consumer 完成 proof 后再被新的 owner 观察失效，其他 consumer 仍未完成，
及重复新来源不改变 effect/receipt/预算。离线结构与局部回归不覆盖公开全流程或在线验收失败。
### 阶段适用输入与实际执行来源

当前Shell multi-failure输入审查只使用当前requirement的完整适用正文与原义务，实际全项目build/test/race另由
Shell在原operation快照采集来源库存；相邻历史测试仍执行，语义正文不逐CWI累计重判。实际新失败的受影响相邻输入
正文通过原receipt-backed execution feedback进入已有独立重审，缺项/超界保留明确失败，不补credit或盲修。
SM-2/SM-3消费同一typed结果，未增加Loop分支、调度权威、预算或deadline；SM-1不变。
SM-4的Result closeout比较与ACK/duplicate统一按精确持久化表示，消除omitempty空集合读回导致的假冲突，
保留正文/来源/顺序/revision拒绝和有序三ACK；不改旧材料/hash，不自动解除intervention。
回归包括真实Shell顺序两CWI（累计测试正文超过256KiB，历史测试仍实际执行）、完整失败并集/相邻正文及篡改缺项拒绝、
provider C4冻结/稳定前缀与Result文件owner重开/ACK。局部回归不代替公开19CWI、真实provider、原300s目标或全部63CWI。

### Proposal admission and final seal consumption

SM-3 admits a new candidate proposal once, then persists its exact proposal and
repair commitment in the original attempt/request session before owner probes.
Duplicate proposal delivery consumes that result. Final sealing requires the
same committed proposal and manifest body, current authority transaction,
conformance and owner feasibility; it does not rerun CandidateEvaluator or
rederive the original repair judgment. Recovery has the same source requirement
and cannot enter through an alternate final-admission path.

The final complete-admission view borrows the current owner values; historical
receipt, governance, budget and event ledgers are not its inputs. CWI/current
prerequisite applicability, current semantic binding/work reservation, owner
snapshot/source identity and new dispatch joins remain checked. Original raw
inputs and the new aggregate postimage retain their canonical owner admission
and integrity guards. Binding retirement versus historical effects is judged at
that owner boundary, rather than again at final dispatch. Pure activation and
manifest projections read their applicable fields without copying unrelated
assessment/evidence history. These changes affect SM-3 consumption and SM-2
current applicability; SM-1, independent all-of/assessment and SM-4 ordered
Result/Workspace/Run delivery remain separate responsibilities.

Sealed operation-catalog reads select the exact owner/snapshot/acquisition and
join its persisted prerequisite observation. They return a detached original
without normalizing or repeating complete catalog admission. Outbound execution
uses that one selection for diagnostic scope and proof binding. New or changed
catalog bodies still enter the canonical owner admission/transition; raw
snapshot audit remains separate from committed reads.

Validation proof compilation adopts a single current check contract: when
`SourceObligationChecks` is non-empty, `CompileRuntimeValidationProofRequirements`
requires only the exact per-obligation `workorch-obligation-check-*` entries without
adding a duplicate synthetic `workorch-cwi-check-*` check (retaining
`StableRuntimeCWIValidationCheckRef` only when `SourceObligationChecks` is empty).
Shell `OperationAdmissibility` prerequisite requests are scoped to
`RuntimeValidationCatalogScopeCoverageItems(aggregate)` (active CWI or focus/frontier);
when focus advances to a CWI outside the acquired Shell catalog's `ValidationProofScope`,
`NextRuntimeSemanticCatalogScopeGap` invalidates only that Shell catalog at zero
recovery budget via `invalidateSemanticCatalogForFocusScope` (both during
`RuntimeSemanticPlanningRequired` and for resumed bound focuses in
`RuntimeSemanticPlanningSealed` prior to dispatch), and
`NextRuntimeImplementationWorkScopeRequest` defers scope reservation until the
refreshed catalog satisfies the current focus. Superseded
`semantic_catalog_focus_scope_mismatch` invalidations do not permanently retire
an observation on an unchanged workspace tree when focus returns to an earlier
scope, while real stale and receipt invalidations remain strictly enforced.

### 规范队列推进与 `输出 → 验证 → 收口 → 回归` 闭环

- `handoffHistoricalBehaviorFocus`（SM-2）在历史行为前驱退出执行队列时，仅解锁 `AcceptanceCoverageWorkItemID` 资格并按 `RemainingFocuses` 原规范队列顺序选取第一个就绪焦点（避免跨过更早的叶子验证切片直接跳到尾部模板收口切片）；仅当双 CWI 等无更早就绪焦点时才直接接续 `consumer`（`historical_behavior_transition_test.go`）。
- 与 `bootstrapcompiler.assignRuntimeCoverageBuckets` 的 specificity 优先匹配 + `group.Priority` 升序输出配合，形成 `primary_state_change(10) → direct_validation(20) → output_hygiene(22) → template_closeout(25) → supplemental_evidence(30) → version_control_snapshot(40) → SM-4 post_terminal_delivery` 有序闭环；`RuntimeValidationProofPreparation.LineageAssertions` 纳入 `RuntimeOperationAdmissibility` 校验与 snapshot identity（空集保持旧 JSON/hash），打通测试生成到输入/失败重审的唯一 `post_terminal_delivery` 阶段合同。
- 失败进展指纹与止旋分类分离（SM-2/SM-3）：`RuntimeValidationFailureStructuralFingerprint` 在 `ReportedAssertion.Code == ""` 且存在 `AssertionText` 时纳入规范化文本（`normalizeVolatileValidationAssertionText` 仅剥离时间戳、临时路径、十六进制地址、耗时/容量指标与 PID/port 数字，保留子项编号与失败语句），避免多子项失败单调收敛时误判重复停滞；`evaluateValidationFailureRepairStop` 与 `markRuntimeValidationFailureRepairStopped` 严格区分 `validation_failure_repair_stalled`（带 `repeatCount/limit`、`failureSignature`、`repairAttempts/maxAttempts`）与真实轮次耗尽的 `validation_failure_repair_exhausted`。
- Wave 1+ 零 LLM 确定性回归重绑定与同 Slice 洁净前向合批（SM-2/SM-3）：`CompileRuntimeRetainedCoverageOrderWithCarryover` 与 `ValidateCompiledOrderProvenanceWithManifest` 接受 `""` 与 `terminal_proof` 历史 `CoverageOrderDocument` 作为保留序来源（仍严格排除 `implementation_effect`/`stalled`/`inconclusive` 及无 carryover 的全新 CWI）；`SemanticPlanActiveCoverageIDsForDrive` 在多 CWI 延后重验焦点上按拓扑序收束为单 CWI batch，命中既有 `CompileRuntimeSingletonProofBatchWithHistoryAndCarryover`（0 LLM 调用）并继续经过真实 owner feasibility 探测、确定性验证与独立裁决；在无故障/修复指令/`FailureInputReview`/`TargetSelection`/`PurposeChoiceOnly`/`ImplementationWork`/`ValidationFailureRepair` 的洁净前向前沿，`SemanticPlanBatchCoverageIDsForDrive` 在同 `SliceID` 内按 `CoverageOrder` 顺序打包至多 `maxItems`（默认上限 4，受前置依赖闭包预算约束且返回值包含完整新增前置依赖闭包），同时排除含 `ValidationInputReview`（保留单 CWI `conflict → InputRevision` 合同与 C3 容量边界）、`OwnerFactAcquisition`/`HistoricalAcceptance`、延迟重验、历史行为交接以及可命中零 LLM `CompileRuntimeSingletonProofBatchWithHistoryAndCarryover` 的 CWI；SM-3 `compileSemanticPlanBatch` 与 `compileRuntimeSemanticPlanBatch` 共用 `RuntimeSemanticBatchMaxItemsForDrive` 与单一规范 batch 校验合同并由既有 `SemanticContractSealed` 一次封存（`TestSemanticPlanBatchCoverageIDsForDriveSameSliceAndGuards`）；验证失败仍无缝回落 `ValidationFailureRepair`。
- SM-2 失败分流通过 `RuntimeValidationDiagnosticIsProtectedInputContractViolation`、`RuntimeValidationDiagnosticIsProtectedInputAssertionCapacityExceeded` 与 `RuntimeValidationFailureFingerprintForDiagnostic` 将 Stage 3 受保护输入执行契约违约（`Class=validation_contract_violation`、`RecommendedEvidenceTargetType=validation_input`、带非空 `FailureLocations` 与 `IncompleteChecks`、无超时/截断；允许伴随真实 `KnownFailure` 与非空 `FailedChecks`/`CheckFailures` 且不掩盖原已知失败或安全/宿主 fail-closed 边界）及受保护输入原生断言容量超限（`Class=validation_output_inconclusive`、`Unavailability=capacity_exceeded`、`RecommendedEvidenceTargetType=validation_input`、原始流未截断、带非空受保护 `FailureLocations` 与 `FailedChecks`，且无残片泄漏进 `CheckFailures`）纳入 `FailureInputReview`：`conflict` 经 `InputRevision` 原位修正受保护输入后重新预审验证，`consistent` 若未配置交付重开路由（如前两类与 `execution_unavailable`/无位置超时）严格在 `settleRuntimeFailureInputReview` 走 `markValidationFailureDiagnosticUnavailable` / `markRuntimeValidationFailureRepairRouteUnavailable` fail-closed；而对于带精确 `FailureLocations`、未出现主阶段截断或执行环境损坏（`!TimedOut && !CommandPolicyViolation`）的 `validation_failure_deadline_exceeded`（以及 `behavior_unobserved` / `reproduction_unavailable` / `sources_over_capacity` / Stage 1-2 `validation_deliverable_test_hygiene_violation`），`consistent` 后可经 Profile 路由（如 `diagnostic-deadline-exceeded-to-implementation-work`）受控重开 `implementation_work` 修复交付测试并保持 `workorch_validation/` 受保护；同时 Stage 3 单源隔离观察的唯一当前合同 `ValidationReproductionDirectOrigin`（`direct_origin`，`DiagnosticOriginStageID == stage.ID`、`DiagnosticIsolationRef == ""`、`FailedSourceRefs == [DiagnosticSourceRef]`）由 `workorchruntimecontract` 与 `blocks/shell` 同步校验，既通过 `ValidateRuntimeValidationDiagnosticFailureObservation` 完整收据门禁也投影为一致的 `DiagnosticComparisons`（`validation_failure_input_review_test.go`、`validation_diagnostic_unavailability_test.go`、`validation_failure_convergence_matrix_test.go`）。
- 无关 CWI Reopen 与跨世代收敛闭环收口（SM-2/SM-3/SM-4）：
  - **SM-3 封存语义权威与全局收缩对齐**：当 `retireSemanticPlanningForCurrentReopenedCWIs` 因 Reopen 未影响当前 `Manifest`/`Focus`/前置依赖/活动挂起而保留当前已封存语义世代时，即使后续 `applyRuntimeCWIReopen` 收缩了 `Facts.ReconciliationContract.BindingSetHash`，`RuntimeCoverageItemsMatchSealedReconciliation` 仍可在不修改不可变 `SealedBindingSetHash`/`SealedLineageRefs` 的前提下核验当前焦点（或 `sealSemanticContract` 幂等重放对应的提案绑定）精确保留在当前 `ReconciliationContract.Bindings` 中且匹配原 `Manifest.Hash`；当前焦点自身失配仍严格返回 `semantic_authority_invalid`；
  - **SM-2 焦点推进时延迟 Reopen 退休路由**：当当前焦点完成收敛经 `advanceRuntimeCWIFocusWithSemanticPlanning` → `prepareSemanticPlanningForAdvancedFocus` 检测到 `closureChanged` 中包含延迟重开（`CWIConvergenceState == reopened` 且具备规范 `ReopenLineage`）的 CWI 时，强制通过 `retireSemanticPlanningGenerationForCWIReopen` 以 `cwi_reopened` 退休旧世代（允许非空 `PendingCoverageIDs`），避免误走 `frontierCompleted` 触发契约校验冲突，同时在 `retireSemanticPlanningGenerationForEligibilityChange` 中拒绝非空 `PendingCoverageIDs` 的 `FrontierCompleted`；
  - **SM-2/SM-4 失败归约与有限止旋**：`reduceDeterminedFailure` 补齐 `FailureClassRuntimeInvariantDefect`（终态 `runtime_contract_defect`）与 `FailureClassCapabilityUnavailable`（`need_governance`）；`handleRuntimeBusinessTerminalFailure` 保留 `classifyRuntimeDriveFailure` 对 `RuntimeCompleteAdmissionRejection` 细粒度分类契约的同时将逃逸至顶层驱动的未终态 `complete-admission/` 类提升为 `FailureClassRuntimeInvariantDefect` 一次性终态落盘；`ConvergenceStateNeedGovernance` 若尚未密封治理派发则清零自旋计数并返回 `governance-handoff/<rev>` 续驱租约以立即创建工单并阻塞 Run（已密封治理派发时返回 `nil`）；连续同签名 `failure-fact-pending` 租约续期以 `MaxDriveScheduleAttempts` 为上限并保持饱和止旋（直至出现不同签名或显式进展清理），防止 1s 无限刷盘自旋。
- **SM-4 ↔ SM-1 `restart` 活跃驱动终止交接与完整 3-ACK 门禁（C1）**：`handleRuntimeTerminationRequest` 与 `handleRestartTerminalPredecessor` 统一使用 `runtimeTerminalDeliveryFullyAcknowledged` 判定 `Result→Workspace→Run` 全部三方交付确认后方可返回 `WorkspaceReleased=true`；当活跃驱动门禁被占用（或存在活跃 SM-4 交付租约 `DriveLease != nil`）且三方交付尚未完成时，返回类型化 `RequestRuntimeTerminationResult{TerminalDeliveryID, WorkspaceReleased: false, DeliveryDeferredToActiveDrive: true, StateRevision}`（`err == nil`）而不返回 `ErrConflict`，使 `blocks/run` 不在活跃驱动长耗时期间误耗尽 `ReplacementRecovery` 重试预算（`runtime_restart_terminal_test.go::TestRuntimeTerminationRequestDefersToActiveDriveAndRequiresFullThreeAck`、`TestRestartTerminalPredecessorBusyGateDoesNotDeliverOrMutate`）。

### Restart 前驱可验证成果复用（Predecessor Carryover / A1）

- 显式 `restart` 产生的 successor Run 在 `StateRevision == 1` 且 `Lineage.PredecessorRunID != ""`、`PredecessorCarryover` 尚未完成前，Orchestrator 在首次语义规划与任何 LLM 调用前执行零 LLM `evaluateRuntimePredecessorCarryover`：
  1. **纯计算规格无冲突门禁（`PlanRuntimePredecessorCarryover`）**：校验前驱与当前 `WorkspaceID`/`GoalID`/`DoDID`/`DefinitionRevision`/`StartupInputHash` 完全一致（允许全局 `OperationContractRevision` 与纯失败修复路由 `ValidationFailureRepairConvergence` 随内置部署演进，仅逐 CWI 校验 `RuntimeCoverageItem`、验收/证明/检查/策略 `sameRuntimeDefinitionFocusProofContract`、`RuntimeAcceptanceSlice` 与 `RuntimeOperationDescriptorForKind` 可执行性）；若直接前驱同规格且属于启动期零进展 Run（`CompletedFocuses`/`CompletedDispatches`/`AdmittedCoverageWorkItemIDs` 均为空），沿 `Lineage.PredecessorRunID` 有界回溯至最近有进展前驱后再按同套零信任核验准入；
  2. **拓扑前置依赖闭包（`filterCarryoverPrerequisiteClosure`）**：任何前置依赖 CWI 未通过规格或实时核验时，依赖方同步 fail-closed；
  3. **复用既有 `QueryRuntimeCWIReconciliation` / `QueryRuntimeCWIReconciliationBatch` 只读核验（零新 EventHub topic）**：Shell 通过 `CarryoverSourceRunID` 锚定 `OriginRunID` 只读核对不可变原 receipt 与 `OwnerRevisionSet`；File 按 `ExpectedFileDigests` 做精确 SHA-256 逐字节校验（缺失指纹或任意漂移均退回 `open`）；Git/MCP 显式返回 `unverifiable`；
  4. **单次私域 CAS 收敛（`RuntimeInternalEventPredecessorCarryoverObserved`）**：记录 `RuntimePredecessorCarryoverLedger`（含 `SkippedItems` 与审计指纹）、将通过核验且保留前驱 SM-3 封存属性的 CWI 重绑定到新 Run 合法 `carryover-focus/<runID>/<cwiID>`（由 `runtimecontract.ExpectedCarryoverBindingIdentity` 统一生成）、更新当前 `Focus`/`RemainingFocuses`/`CompletedFocuses`，并在覆盖对应 scope 时推进 `Facts.StateChange`；完成后同一 Run 的任何重驱/恢复均幂等跳过重验；对于历史行为 CWI（`HistoricalAcceptance != nil`）：
     - 在消费者结算（`satisfied/settled`）与消费者重开后撤销历史验收信用（`revokeHistoricalAcceptanceCredit` 退回 `open/bound`）期间，保留其活跃 carryover 身份与只增 `HistoricalAcceptanceProofs` 审计记录，不要求 `len(HistoricalAcceptanceProofs) == 0` 才豁免前驱 manifest 的语义谱系校验（`isActiveCarryoverHistoricalBehaviorItem`）；
     - 若其自身继承文件摘要发生漂移，由 `reconcileCoverage` 与 `applyRuntimeCWIReopen` 按 `isActiveCarryoverHistoricalBehavior` 直接重开该历史行为 CWI 并退休 `PredecessorCarryover.Active = false`（仅对本 Run 已执行过 create-only 副作用的 `HistoricalBehavior != nil` 继续重定向至消费者），同时原子级联重开已处于 `satisfied/settled` 的映射消费者（使其移出 `CompletedFocuses`，并通过 `retireSemanticPlanningGenerationForCWIReopen` 去重 `ReopenTriggerRefs`）；当处于当前 `Facts.Focus` 的映射消费者或其下游 CWI 处于干净无绑定状态（`CurrentBindingRef == nil`，含已进入 `Reopened` 的消费者及无绑定下游 CWI）时，`suspendRuntimeSuccessorForStalePredecessor` 通过 `runtimeUnboundYieldPredecessors` 沿精确 owner 失效来源逐边传递核验并无暂停让渡焦点至可规划的已漂移退役 carryover 前置（已绑定/活动挂起路径 `runtimeSuspensionConsumers` 仍严格单跳 fail-closed，不生成 `RuntimeCWISuspension` 也不放宽本 Run `HistoricalBehavior` 禁重放合同），确保重执行后经 `handoffHistoricalBehaviorFocus` 交接并清零过期消费者信用；重开后只增保留的旧 `HistoricalAcceptanceProofs` 由 `retiredCarryoverHistoricalBehaviorReference` 按 `ExpectedCarryoverBindingIdentity` 与 `ReopenLineage` 严格核验，且必须严格早于后续新执行派发，终态 `Satisfied` 信用严格要求最后一条证明匹配当前活跃行为完成记录；
  5. **Reopen 与终态 Result 编译兼容**：后续工作区变更触发 `reopenRuntimeCWIs` 时，对普通 settled CWI 与活跃 carryover `HistoricalBehavior` 交接统一置 `PredecessorCarryover.Active = false` 并重开为 `semantic-pending/<cwiID>`，同步通过 `reconcileCarryoverStateChangeOnReopen` 校验/撤销 `Facts.StateChange`；未重开的活跃 carryover 经 `DeriveRuntimeTerminalRequirementOutcomesFromState` 与 `validateRuntimeTerminalEvidenceApplicability` 编译正式 `Result`，无需伪造当前 Run LLM 评估。
- **非修复 `StateChange` 与子操作变体 `RequireTargetRefs` 收口（SM-2/SM-3）**：
  - `confirmedRepairCommitmentRequiredFromRejectedEvidence` 必须先将 `Facts.Evidence.Rejected` 按 `EvidenceKindValidation`、当前 dispatch `FocusID`、`EvidenceRevision`、有效来源 receipt 观察及所属修复面 owner 精确匹配筛选，再对确认修复派发解析 `confirmedRepairDispatchTargets`；早期无关焦点留存的 rejected validation 不得阻断后续无 `TargetRefs`（如 `git/write` `init`/`commit`）或多 owner 普通 `need_state_change` 派发与聚合校验，同焦点精确匹配的 confirmed repair 仍严格拒绝对缺目标、跨 owner 或漏写 `RepairCommitment`（`TestConfirmedRepairCommitmentIgnoresUnrelatedFocusRejectedValidationForTargetlessAndMultiOwnerStateChange`）；
  - `RuntimeOperationVariantContract` 新增显式 `RequireTargetRefs` 并在 `git/write` 的 `add` 变体设为 `true`（`init`/`commit` 保持 `false`，结构体 tag 带 `json:",omitempty"`，Manifest 规范哈希仅在 `RequireTargetRefs == true` 时写入字段，确保不改动既有历史持久化的 `RuntimeStateHash` 与旧 `CandidateManifest.Hash`），纳入 `RuntimeOperationContractRevision` 静态修订与 `RuntimeCandidateContractManifest` 哈希；SM-3 `BuildRuntimeCandidateWireContract` 与候选校验（`DecodeRuntimeCandidatePayloadWithManifest` / `ValidateRuntimeCandidateAgainstManifest`）、SM-2 `MatchCoverageEvidenceBindingReceiptIdentity` 及上游 `blocks/llm` JSON Schema（对 `targetRefs` 必填分支输出 `"minItems": 1`）统一执行变体级 `RequireTargetRefs`：仅有限单一目标集合（`AllowedTargetRefs` 长度为 1）派生 `DerivedTargetRefs`，纯选择子 `ExistingOwnerScope`（如 `["workspace-repository"]`）则将 `targetRefs` 留在 `RequiredProviderFields`，由严格 wire 解码拒绝缺目标的 `git/write` `add`，并在 `blocks/git` `runtimeOperationFeasibility` 封存前校验 `targetRefs` 与 `pathspecs` 绑定（`runtime_git_carryover_closure_mainline_test.go`）；同时 `RuntimeStateRecord` 历史派发校验对**已终态历史 Run**（`Decision.Terminal != nil || Termination != nil` 且 `ActiveDispatch == nil`）的 `CompletedDispatches` 校验 `Transaction.OperationContractRevision` 非空、等于该 Run 自身 `Facts.Activation.ExecutionContract.OperationContractRevision` 及全套签名/哈希自洽，不再因新二进制演进 `RuntimeOperationContractRevision` 而在 `restart` carryover 拒绝跨部署历史前驱 Run，非终态 Run 与 `ActiveDispatch` 仍严格强制等于当前二进制 `OperationContractRevision`。
  - **Git 终态快照与 `输出 -> 验证 -> 收口 -> 回归` 全链路闭环（SM-2/SM-4/blocks/git/blocks/llm/carryover）**：
    - `RuntimeCapabilityStateSnapshot` 新增有界 `PendingTargetRefs`（最多 1024 项，带 `omitempty` 并纳入规范内容哈希）；`blocks/git` 对未初始化目录（`WalkDir`）及已初始化仓库（`git status --porcelain=v1 -z`）统一采集未暂存/未跟踪交付路径并计入 `ObservedRevision`；`blocks/llm` 在 `C3.runtime-authority.context.resources` 投影适用 `manifest` 与 `pendingCapabilityTargets`（保持 `C0–C2` `RenderedStablePrefixHash` 不漂移，且不将原始 `capabilityStates` 泄漏进 C3 提示）；
    - `blocks/git` 在三个物理门禁闭环：`ProbeRuntimeOperationFeasibility` 按目录段边界校验 `git/write add` 的 `pathspecs` 完整覆盖所有 `PendingTargetRefs`（不完整则以 `git_stage_changes_incomplete` 拒绝且 SM-3 保持 `equivalent_authority_no_progress` 快速失败、零部分提交）；`executeCommit` 提交前校验 `WorkingTreeClean`（存在未暂存/未跟踪工作区残余时拒绝并返回 `git_workspace_not_clean_for_commit`）；`handleRuntimeCWIReconciliationQuery` 对脏仓库返回 `unsatisfied/repository_not_clean`；
    - SM-2 仅当与当前焦点满足的 `PrerequisiteKindCapabilityState` 前置关联的 `CapabilityState` 进入 `Ready` 后才允许 `need_assessment` / `complete`（`focusCapabilityStateSequencePending` 与 `assessment_evidence_gate.go`）；同时 `PlanRuntimePredecessorCarryover` 的 `carryoverTerminalProofCurrentSourceCWIs` **仅排除末端 `terminal_owner_snapshot` 规则**引用的 `ReceiptSource`/`ValidationSource` CWI（以 `terminal_proof_source_requires_current_execution` 跳过结转，确保后继 Run 产生当次收口所需的叶节点回执与 `ValidationInputReview`）；而被 `terminal_owner_operation_receipt` 引用的上游来源 CWI（含已结算项与已完成效果的 `HistoricalBehavior` 交接项 `open/bound`）不再被强制重跑以避免级联重开下游验证，改由 `RuntimePredecessorCarryoverProof.OwnerReceiptProof` 与 owner 核验的 `ExpectedFileDigests` 逐字节 SHA-256 校验实现单跳提取与多跳透传（直接 `HistoricalBehavior` 提取按 `HistoricalBehavior.DispatchID` 精确绑定；缺 proof 或缺摘要时 fail-closed 跳过：`terminal_receipt_source_proof_missing` / `terminal_receipt_source_digests_missing`）；同时普通已结算验证项在 `PredecessorCarryover.ValidationInputReview` 携带（及多跳透传）其前驱已提交且 `consistent` 的独立输入审核证明，供重开后的回归波次在 `SubjectHash`/`RequirementHash` 字节级匹配时经 SM-3 `singleton_unique_direct_validation_surface_reused_carryover_review` 零-LLM 复用（受 `ValidateRuntimeSemanticCarryoverProofBatchProvenance` 复核）；`CompileRuntimeRetainedCoverageOrder` 在单代超集未命中时支持跨多代已接受普通排序的保序合成与拓扑稳定补齐（`retained_composed_ordinary_order`，带 `SourceOrderHashes` 并在 `ValidateCompiledOrderProvenanceWithManifest` 重算校验）；`runtimeTerminalResultIndex` 与 `runtimeTerminalEvidenceRefsForOutcome`（仅 `completed` 终态）认可活跃已结算结转行的 `FreshObservationRef` 而不改变非 `completed` 历史 seal 哈希；SM-2 在封存最终 `complete` 前同时执行 `CompileRuntimeTerminalSnapshotSources` 与 `ValidateRuntimeTerminalReceiptSources`（分别以 `terminal_snapshot_source_incomplete` / `terminal_receipt_source_incomplete` 有界失败）；
    - SM-4 对终态快照观测到的 `runtimeTerminalProofUnsatisfiedError` 确定性失败发射 `terminal_delivery_blocked`（不空转 `delivery_pending` 重试预算、不改写 `Decision.State`、不伪造 ACK）；显式人工 `restart`/`cancel` 对尚未 seal 且 0-ACK 的 `ConvergenceStateComplete` Run 设置 `RuntimeTerminationRecord.SupersedesUnsealedConvergence = true`，在同一 CAS 内清理被覆盖 `completed` 交付遗留的 `TerminalDeliveryAttempts`/`TerminalDeliveryRequest`/`TerminalDeliveryIntervention` 与 canonical `terminal-delivery` 租约（不误放入 `RetiredTerminalDeliveryLease`），并封存 `superseded` 终态材料（`RuntimeCloseout.FailureCode` 取终止类别而非复制 `coverage_satisfied`）及完成 `Result -> Workspace -> Run` 三 ACK 交接，使新 Run 接续收敛并提交清洁快照；增量 CAS 写门禁（`RuntimeStateRecord.validateInSourceSession`）在 `Decision`/`Termination`/`DeliveryAcknowledgements`/`Facts.Recovery`/`Facts.Scope` 变化时与冷校验/读门禁对称执行 `ValidateRuntimeStateTerminalDeliveryLedger`，且 `ValidateRuntimeStateTerminalDeliveryLedger` 仅在 unsealed 0-ACK `SupersedesUnsealedConvergence` 下临时容忍前 `completed` 交付恢复 ID 以便对已落盘记录幂等清理后进入不可变 seal（`TerminalMaterialSeal != nil` 后仍强制匹配当前 `superseded` ID）；当 `blocks/run` 因 `administrative_termination` 阶段耗尽重试而通过显式新 `restart` 将旧意图退役至 `RetiredReplacementIntents` 时，`orchestrator`（`handleRuntimeTerminationRequest` / `resolveEffectiveRuntimeTerminationReason`）承接已退役耗尽谱系精确对应的既有 `superseded` 终止记录，继续清账本、封存与三 ACK 交接（`runtime_git_snapshot_closure_mainline_test.go`）。
    - **已归档存量不可变快照回执（SM-2/SM-3/SM-4/workorchruntimecontract）**：在不新增持久化字段的前提下，`RuntimeReceiptIsVerifiedExistingOwnerSnapshot` 定义唯一业务中立谓词——仅当 `Outcome==accepted`、`ObservedEffectScope` 为 durable、`Changed==false`、`!Evidence.ZeroWork`、`BeforeHash!="" && BeforeHash==AfterHash` 且携带合法 `OwnerSnapshot`（`SnapshotID==AfterHash`）、`ContentAddress` 与 `OwnerRevisionSet` 时成立。`RuntimeOperationReceipt.Validate()` 对未变更但携带 `OwnerSnapshot` 的回执强制满足该谓词；`MatchCoverageEvidenceBindingReceiptIdentity` 与 `runtimeLineageOperationFactFromLedgers` 仅对该谓词成立的回执放行 `state_change` 与终态来源校验，普通 `Changed==false` 回执仍严格拒绝；`implementation_work`、`confirmed_binding_repair` 与 `runtimeEvidenceIsGroundedDurableStateChange` 继续强制 `Changed && BeforeHash!=AfterHash`。SM-2 的 `applyAcceptedEvidenceStateChange` 不得用该未变更快照满足 `StateChange.Required`，`applyAcceptedEvidenceReopen` 跳过误重开，`runtimeReceiptMutatedResources` 返回 `false`（不抬升 `ResourceMutationEvidenceRevision`）。
