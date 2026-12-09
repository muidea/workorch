# Runtime Cache Partitioning Contract

Status: normative


Type: core-contract-part

Last Verified: 2026-09-10

## Provider-Neutral Cache Model

Core 只定义缓存友好的 section、hash 与顺序，不绑定 provider 私有 cache-control 字段。provider/model/baseURL、
physical call identity 和 adapter options 不能进入稳定前缀；adapter 可以从 sealed `ProviderCachePlan` 映射私有字段，
但不能改变 section 内容、顺序或 hash。

## C0-C5 Partition

| Section | Content | Stability |
| --- | --- | --- |
| C0 | 中立 Runtime rules、schema 与 owner-neutral contract | long-lived stable |
| C1 | immutable `DefinitionPartitionEnvelope` 与 current partition exact Goal/DoD members | Definition-revision stable |
| C2 | declarative capability/governance/validation/acceptance-slice/template-profile policy | activation stable |
| C3 | current focus、required output、decision bundle、sealed manifest 与 manifest-scoped execution context | authority-current |
| C4 | provider-safe current failure、attempt diagnostic、recent evidence identity、detached correction input | volatile |
| C5 | bounded large refs、trace 与 cross-partition expansion | ref-oriented volatile |

Provider-facing 第一段必须是连续的 C0→C1→C2。C3→C4→C5 只能出现在其后。canonical Goal/DoD 在 owner/aggregate
完整保留，C1 exact member 正文不得摘要；raw stream、full provider payload 与 large artifact 默认 ref-only。

## Operations Request Rules

- C3 operation kind、variant、parameter、effect、coverage 与 target policy 只从 persisted
  `RuntimeCandidateContractManifest` 渲染，不能从 profile、owner inventory 或错误文本拼第二份合同；
- operations/parameters 都使用 array wire；parameter 必须是独立 `{name,<typed-value-field>}` entry，不能把参数名改成 object/map
  sibling key。required sequence 的 canonical layout 覆盖全部 required slots；auxiliary-only manifest 只给一个非强制 shape
  example，完整可选集合仍以 schema/wire rules 为唯一权威；
- typed candidate command 可以携带完整 owner facts供 LLM owner执行本地 integrity/freshness 校验，但 provider-facing C3
  不得展开 raw operation-admissibility catalog、prerequisite-observation ledger、capability-state 或 validation scratch。
  target snapshot、target-selection 与 MCP activation supporting fact 只能按当前 manifest 的 owner、target policy 与
  snapshot refs 投影；与当前 manifest 无关的 owner catalog/capability 必须省略。manifest 引用的 prerequisite 或
  admissibility snapshot 在完整 typed facts 中缺失、内容漂移或 owner/kind 不匹配时，LLM owner 必须在 physical submission
  前 fail closed，不能把静默省略后的 C3 发送给 provider；
- active rejected shape、failure lineage、current owner readiness 与 admissible operation set 属于 C3/C4，不得回写 C2；
- 可选 input-repair 的 exact target/check identity、pre/postimage hashes 与 bounded corrections 只由 sealed manifest 投影到
  C3；compiler 的 bounded path/line/column/code/symbol 属于 C4 diagnostic facts，不能变成 raw output 或另一路 operation
  authority。没有该合同的旧请求不增加字段，C0～C2 不因本轮输入故障漂移。
- C4 correction 只包含 provider-safe rejection 与 Orchestrator persisted `CorrectionDirective` 的 detached
  `correctionInput` 投影。`correctable_once` 必须投影 manifest、objectives、concrete schema/parameter-entry/
  owner-constraint/operation-set/semantic witness 和 exact alternative；correction/request-session identity 只绑定 failure 与该
  detached input，不携带 persisted `Disposition`/`TerminalCode`。C4 不得包含 owner raw diagnostic、Run/repair/recovery action、
  governance continuation、raw evidence summary 或未封存 allowed value；
- incomplete、empty、non-JSON、scalar/array root、multiple JSON roots 与 trailing bytes 都是 attempt 前的 no-candidate
  document framing；它们只推进相同 C0～C3 的 request-session whole-document recovery，不产生 C4 correction；
- operation variant 的 owner-defined `candidateConstraints` 属于 C3 sealed manifest authority。其 attempt-1 C4 只能引用 exact
  constraint ref、parameter path、closed actual/required shape；rejected parameter、parser text 与 ordinary feasibility fact
  不得进入任何 C0～C5 section。后继 owner conformance result 是 required shape 的唯一证明，不改变 C0～C3 section hash；
- external capability receipt 只把 owner-normalized bounded summary/hash放入C4 evidence tail；raw payload只能作为
  opaque C5 ref，不能展开provider body、transport endpoint或diagnostic；
- C4 current validation failure 独立于 recent evidence 的裁剪窗口，以 exact failure signature 绑定其 receipt；typed check/case、
  location/line、assertion digest 与显式 missing/truncated 状态保持有界。C3 不得直接序列化完整 `RuntimeRepairDirective`
  的 diagnostic、rejected candidate parameters 或历史 failure；它只投影 current repair authority。failure detail 变化不得
  改写 C0～C2，同一 transaction 的 correction 仍不得改变 C0～C3。
- 可选 failure detail v2 的协议、精确/比较 digest 与封闭自报 assertion shape 也只在 C4；缺少报告不能用 location/hash
  充当语义完整反馈。旧请求没有扩展时不补默认字段；新诊断不能刷新 C0～C3，也不能回填旧 request/evidence identity。
- operation kind、variant 与 target policy 必须来自同一 owner fact；具体 owner/kind/target 只存在于 C3 manifest。

attempt 0 与 same-contract attempt 1 必须复用相同 C0～C3 section hash、manifest、authority transaction 与
`StablePrefixHash`。attempt 1 只能改变 C4，并在 provider call 前从 persisted attempt 0 重新验证相同 manifest/witness、
再投影唯一 detached input；
任何要求改变 C0～C3 的修正都不是 same-contract correction。

## Semantic-Plan Request Rules

semantic-plan 复用同一 section 顺序：

- C0 保存中立 semantic schema/rules；
- C1 保存 current immutable partition 的完整 exact members；
- C2 保存 immutable execution contract、DefinitionFocus declaration、profile-declared owner-fact requirement 与激活已封存的常量 `planning` Soul guidance（operations 阶段 Soul 保留在各自 C3 `runtime-shared-context.activation`）；
- C3 保存 Definition seed、sealed semantic manifest/schema、current owner admissibility snapshot/revision 以及 bounded target/selector/constraint/recipe vocabulary；Soul只提供context，不能新增或裁剪manifest authority；
- C4 保存 attempt 0/1、provider-safe rejection、当前只读 coverage progress、Run 内有界 committed receipt history、执行预算观察
  和适用的 exact causal repair feedback；
  C5 保存 acceptance-slice/cross-partition refs。

coverage progress 的整体数量来自完整封存 CWI inventory，明细只覆盖当前 manifest/batch。当前证据引用数与重开
次数只是事实摘要，不是执行计数或验收权限；它的 source revision/hash 与内容均不得进入 C0～C3。同一快照恢复
必须重现相同值，合法 CAS 后只读 revision 可变化；同合同 correction 仍不得改写 manifest 或稳定前缀。

receipt history 是提交顺序下最近 16 条的只读观察，旧条目的省略数必须显式保留；它不表示完整执行清单、当前 owner
readiness 或新的操作 vocabulary。其历史 bound CWI 可不在当前 manifest 内，但必须属于同一 sealed Definition；
历史 accepted receipt 不授予当前 CWI credit。scope/revision/hash 与全部选中反馈均只在 C4，并做逐值保护。

历史的 requested target/expected effect 与 observed target/effect 分开，前者只投影原封存 operation/execution。
历史及 exact repair feedback 的 owner diagnostic 只投影 code/revision、完整来源 hash、truncated/redacted 及有界
typed validation diagnostic；原文、私有 detail ref 与维修/治理权限不透传。该 C4 投影不可重写 C0～C3，
自报 exit code、timeout 或历史故障码不能成为新的操作授权或验收 credit。

执行预算观察包括 Run provider/capability 物理余额与可见原 CWI proof-batch、durable-dispatch 消费，从当前 owner 账本派生；
reserved/unknown、current/history 批次、原 accepted dispatch lineage 和显式 null 附加上限不可裁剪或改值。它是本次 submission 前快照，不是请求或
工作授权，也不是全部策略额度清单；只改变 C4，不改变 C0～C3 或 stable prefix，不在重启时创建第二份计数。

上一 generation 的 operation、target、binding 和 owner readiness 只能进入 volatile lineage，不能回写 C2。
`RuntimeOwnerFactRequirement` 在 C2 只描述 owner、fact kind 和 operation kind；current readiness、recipe identity、
input binding 与 proof applicability 只能来自 C3 current catalog。catalog revision 变化必须产生新 manifest 和 logical
request，不能 continuation 旧 complete document。

`validation/input-consistency/v2` 的协议-specific schema/instruction、逐 check 原准则摘录映射、exact 输入、
subject hash 与事实澄清信息只属于当前 proof batch 的 C3。协议选择来自 activation 已封存的 recipe policy；
同一 activation 内输入、评审或信息变化不得改写 C0～C2/`StablePrefixHash`。完整受保护内容不能截断为摘要；
V1 的缺省字段、schema 与历史请求哈希保持不变。

显式 `validation/input-consistency/v3` 的完整同 CWI lineage declarations、逐 obligation `proofConsumerRefs`、
组合评审 schema/instruction 同样仅进入当前 proof batch C3。C2 只保留原 sealed Profile 声明，不混入
owner subject、评审发现或未来 delivery ACK；实际消费者事实也不由 LLM 生成。输入或映射变化不得改变
C0～C2/StablePrefixHash；v1/v2 不注入该扩展，细则见
[Validation Proof Composition](runtime/validation-proof-composition.md)。

semantic owner 的 `stale|prerequisite_required` original diagnostic 只进入 aggregate audit，不进入 C4。只有带 exact
revision fence 的 stale 可触发 SM-2 有界重获；当前无 owner-defined acquisition contract 的 prerequisite-required
必须保留事实并 fail-closed，不能伪装为 refresh。generation history 与完整 owner diagnostic 不进入 C0～C5。

`validation_failure_repair` 的 failed-focus identity、stable failure signature、closed trigger diagnostic class、Profile-sealed
convergence 与 exact repair vocabulary 属于 C3。它不得进入 C2，也不得携带 raw diagnostic、receipt、Runtime action、retry
或 terminal disposition。专用 provider instruction 只在 current proof batch 含 repair obligation 时出现；相同 Definition
下普通 generation 与 repair generation 的 C0～C2 bytes/hash、`StablePrefixHash` 必须一致。

## Canonical Rendering

开发与验收同时遵守 [LLM Input Applicability](llm-input-applicability.md)。动态 section 不等于全阶段必需；
先由代码确定当前阶段的适用范围，再完整渲染并验证。需要且未变化的正文可以在 adapter 支持的边界精确复用，
但 C3 的缓存断点不改变 C0～C2 的稳定身份或把动态事实升级为权威。不适用字段应按同步更新的 typed 合同排除，
不能只删正文；当前已冻结请求及 same-contract correction 继续保留原 section/messages/来源。

- section 顺序与 section ID heading 固定；
- schema 字段顺序稳定；无业务顺序的 refs/IDs stable sort；
- event/timeline/validation/tool output 等具有过程语义的集合保留原顺序；
- normalization 只能做无语义损失清理；
- renderer、schema、decoder、evaluator 与 request audit 必须对同一 vocabulary/shape/hash 达成一致。

`ProviderCachePlan.sectionHashes` 必须能与实际 provider-facing section 逐项对齐。`StablePrefixHash` 意外漂移、
动态 binding 渗入 C0～C2、protected content 压缩或 section hash 与 rendered bytes 不一致均是 request rendering defect，
不能归因于 provider cache miss。

## Adapter Boundary

Core 保留 section 分层、stable/volatile boundary、canonical rendering 和 provider-neutral audit。provider 私有
cache-control/key、request-log 文件布局、raw ref、model capability/config loader 与实际 wire mapping 只属于
[LLM Block implementation contract](../../internal/modules/blocks/llm/readme.md)。adapter 不得以 provider 特性重排 C0～C5、
改变 stable prefix 或覆盖 context-integrity gate。

Runtime operations and semantic-plan renderers select the existing `section_messages/v1` transport. Responses preserves
the C0-C5 section content and roles as `"type": "message"` items (one unsplit `input_text` block per section, without
`prompt_cache_options` or `prompt_cache_breakpoint`), carrying a 36-char RFC 4122 v5 `prompt_cache_key` for implicit
prefix caching. The adapter recomputes the prefix key from
actual rendered bytes and Workspace/provider/model/schema-family/format/reasoning scope; caller hashes do not grant trust. Volatile
authority, observations and execution feedback remain after that boundary. The sealed Runtime stable-prefix identity
and the actual rendered wire-prefix hash remain distinct audit facts. This mapping does not promise provider cache hits.

For the LLM owner's exact known Runtime C0 contract, `workorch.section-cache/v2` uses the stable operations or semantic-plan
schema family rather than the current manifest/step/batch schema bytes. The adapter checks the actual C0 bytes and prompt
layout/version; a claimed version or caller hash alone does not select a family. Unknown contracts retain exact schema
isolation. The complete current schema still travels unchanged when strict provider output is enabled, and every response
must pass the same local manifest/schema admission. Actual provider JSON-schema capability, explicit schema format and raw
text mode remain separate cache scopes. A common cache key is neither response reuse nor a successful admission fact.

## C3/C4 物理前缀与局部变量布局

Orchestrator 与 LLM Block 对 semantic 与 operations/assessment 仅采用唯一当前渲染合同（`semantic/shared-work` 与 `operations/compact-context`）。既有已冻结 session、reload、whole-document recovery 与同合同 correction 直接消费原冻结消息（含历史多块 M[3]）与原 cache key，不重新渲染或改写旧请求。

采用 7-section（`0..6`）消息布局，将稳定可复用的 `C3` 前导上下文拆分为独立只读 `user` 消息（`DisplayOrder: 3`），再在其后发送易变权威体 `C3.*-authority` `user` 消息（`DisplayOrder: 4`）与 `C4.*-tail`（`DisplayOrder: 5`），并由 `wireCachePrefixes`（`wireCacheMode="implicit_prefix"`、`wireCacheBreakpoints=0`、`requestedHints="implicit_prefix_key"`）依次记录 `MessageIndex=3, BlockIndex=0` 的共享消息前缀边界与 `MessageIndex=4` 内按变化频率组织的逻辑前缀边界：
- `semantic-shared`：`C3.semantic-shared-files`（`DisplayOrder: 3`）携带 `workspaceId`、`runId`、`definitionSeed`、去重并按 `(targetRef, contentHash, content)` 严格升序排列的 `sharedFiles` 与 `referenceRule`（仅由稳定 corpus/work scope：`work_snapshot`/`work_review_snapshot`/`generation` 生成，per-CWI `input_review`/`input_revision` 仅在与现有 `sharedFiles` 精确一致时通过 `sharedFileRefs` 复用，不向 `C3.semantic-shared-files` 注入 per-CWI 独有条目），并以独立完整消息结束在 `MessageIndex=3`；`C3.semantic-authority`（`DisplayOrder: 4`）采用静态在前、易变在后的顶层布局：`referenceRule`、可选 `workContext`、`manifest`（内部 `ownerCatalogs` 与 `validationGenerationContexts` 置于 `coverageItems`/`failureInputReviewSubjectHash`/`hash`/`proofObligations`/`implementationPurpose` 之前），其后依次是批次/阶段相关字段 `planStep`/`outputInstruction`/`schema`/`sharedFileRefs`/`intentRefs`/`batchId`/`batchSequence`/`batchCoverageWorkItemIds`；`proof_batch` 通过 `RuntimeSemanticBatchApplicableProposalScope` 将 `schema`（`proposals.items`）与 `manifest.{ownerCatalogs,allowedOwnerModuleIds,allowedOperationKinds,allowedTargetPolicies}` 收口为当前批次适用的 owner/kind 集合（同时完整保留 `prerequisiteClaims`/`definition_clarification_required`、`ProofObligations`、`InputReviews` 与 `ValidationGenerationContexts`）；`sectionLogicalC3PrefixEnds` 在 `C3.semantic-authority` 内单调递增标定前导逻辑边界（`semanticManifestPrefixEnd`、`workContext` 存在时的 `semanticContentPrefixEnd`/`semanticWorkPrefixEnd`、`semanticManifestGenerationPrefixEnd`）以及完整 `C3.semantic-authority` 末尾。
- `operations/cache-layout`：`C3.runtime-shared-context`（`DisplayOrder: 3`）作为独立 `user` 消息顺序前置 `workspaceId`、`runId`、`definitionRevision`、`requiredState`、`activation`（含 `operations` Soul）、仅由非当前活跃编辑目标的稳定 corpus `validationGenerationContexts[*].context.files` 构成的 `sharedFiles`/`sharedFileReferenceRule`，以及适用时的 `changeReview`，以完整消息结束在 `MessageIndex=3`；`C3.runtime-authority`（`DisplayOrder: 4`）采用静态在前布局，先放 `outputContract`（内部静态字段及 `operationContracts`/`schema` 置于 `requiredOperationSequence`/`manifestHash`/`wireContractHash` 之前），再放易变 `context`（`requiredEffectScopes`/`requiredEvidenceKinds`/`implementationIntent`/`validationProofPreparations`/`allowedAcceptedEvidenceRefs`/`targetSelectionInstruction` 在前，`validationGenerationContexts`/`repairDirective`/`resources`/`evidenceRevision`/`focus` 在后）、`decision` 与 `transaction`；当 `outputContract.operationContracts[*].inputRevision`、`context.validationGenerationContexts`（含 `existingInputFiles`）或 `C4.implementationWorkContent` 的正文与 `C3.runtime-shared-context.sharedFiles` 完全一致时通过局部 ref 复用，活跃编辑目标及非 corpus `existingInputFiles`/`input_revision` 保持内联在 `C3.runtime-authority` 中；`need_assessment` 将完整 `ChangeReview`（含内部 `changeReviewBaselineRefs` 及支持整段/切片/多段 `segments` 链式差分的 `changeReviewValueRefs`）置于 `C3.runtime-shared-context.changeReview`，并在 `C4.execution-tail` 使用 `changeReviewRef="C3.runtime-shared-context.changeReview"`（禁止内联 `C4.changeReview`），让连续 assessment 共享 `C0..C2 + C3.runtime-shared-context` 消息级隐式前缀；`sectionLogicalC3PrefixEnds` 在 `C3.runtime-authority` 内标定 `outputContract` 末尾（`operationsAuthorityPrefixEnd`，位于 `context`/`decision`/`transaction` 之前）以及完整 `C3.runtime-authority` 末尾的逻辑前缀边界；`C4.execution-tail` 对 `latestRejectedEvidence` 中与 `currentValidationFailure.evidenceId` 一致的当前失败回执通过 `validationRef="currentValidationFailure.validation"` + `validationReferenceRule` 去重引用，已被新回执替代的更早失败回执仅投影 `validationSummary`。
- 相等且自包含的重复 parameters schema 可在 prompt 内用本地 `$defs` 完整复用，native strict schema 与 local decoder 保持完整原 grammar；精确相等的 `decision.Focus` 用闭合 `FocusRef="context.focus"` 引用当前 focus，integrity gate 在提交前闭合展开并逐值核验，不以 hash 替代正文。

`runtime_semantic_plan` 继续使用单一 `prompt_cache_key` 族；不存在进程级输入/成功缓存或跨 Workspace 数据复用。共同字节前缀增长不等于 native token 命中；实际收益须结合部署期日志区分冷/热调用，记录 known/unknown native usage、绝对 uncached input、拒绝/纠错类别、成本与真实推进。该布局不能授 readiness、effect、CWI/终态 credit 或改变任何预算；模型稳定性需单独评测，不用离线等价代替。
