# LLM Capability Block

Status: active

当前 composition 的 terminal-material rule/body/source selector 仍只按 exact subject 投影到 C3。
instruction 区分未来义务映射与真实 owner facts，明确普通 operation receipt 不证明最终 repository HEAD/tree/blob bytes。
`runtime_proof_composition_test.go` 固定完整声明／版本、输入漂移时 C0～C2 与 stable-prefix 不变及删声明拒绝。

Type: capability-block-contract

Last Verified: 2026-12-20

## 功能范围与边界

`blocks/llm` 拥有进程生命周期内冻结的 provider configuration snapshot、ai-proxy model catalog/cache、
`ProviderModelTarget` capability resolution、provider ceiling、Responses/embedding 调用、Runtime candidate provider transaction，
以及每次 physical request 的 factual audit/usage。当前内置 provider 只有 `ai-proxy` 的 OpenAI-compatible HTTP adapter。

本组件不选择 Workspace/Run/Runtime action，不修改 Goal/DoD 或 authority transaction，不决定 candidate admission、retry、
governance continuation 或 terminal state。Orchestrator 是 Runtime reducer；Application 只选择/传入 target 并消费 factual result；
Eventstream 只记录 audit notification。

## 组件交互及合同

| 交互方 | 方向 | typed EventHub 合同 | 调用/授权语义 |
| --- | --- | --- | --- |
| `application/workorchd` | Application → LLM | `CompleteProviderCommand/CompleteProviderResult`、`CompleteProviderDocumentCommand/Result`、`GenerateEmbeddingCommand/GenerateEmbeddingResult`、active config/reload/catalog/selection commands | generic completion 仅接受 exact `application/workorchd/appservice`；独立文档及其余 command 仅接受 exact `application/workorchd`，均在读取 payload/provider 前校验；`/llm/command/reload-configuration` (`ReloadConfigurationCommand` → `GetActiveConfigurationResult`) 在进程内重读配置并更新当前 `active` 快照与 `preparationConfigurationEpoch`，不改写已封存 Run 的 `ProviderCeiling` 或在途请求的 `expectedConfigurationRevision` |
| `kernel/orchestrator` | Orchestrator → LLM | capabilities、provider ceiling、candidate preflight、`RequestRuntimeCandidateCommand/Result` | 所有 Runtime topic 仅接受 exact `kernel/orchestrator` source |
| Eventstream | LLM → Eventstream | `LLMUsageRecordedData` | provider execution/preflight 的 bounded factual audit（包含未提交失败）；Eventstream 校验 exact LLM source |
| ai-proxy | LLM → HTTP provider | `/v1/models`、`/v1/responses`、`/v1/embeddings` | owner-private adapter；endpoint/credential 不进入跨 owner result |

[`pkg/events`](pkg/events) 为 completion 与 embedding 定义不同的 value result；不存在 nullable generic union。completion
以 `ValidateFor(command)` 绑定 exact target/model；embedding 绑定 exact target/provider/model/input，并要求 non-empty finite
vector 与真实 non-streaming physical response fact。owner 发布前和 Application 消费后使用同一校验。
`RequestRuntimeCandidateResult` 则是受校验的封闭事实联合，`Stale | Feedback | DocumentOutcome` 必须恰好一个，并绑定 exact
workspace/run、logical/physical request identity、document hash、audit 与 usage。

创建期独立文档调用保留 generic completion 的既有成功合同，复用同一 adapter 且不执行重试或 fallback call。
`CompleteProviderDocumentResult` 的 `Document | Failure | Incomplete` 恰好一个，完整空文档仍由调用方严格解析；
`Failure` 或 `Incomplete` 必须附带与本次 physical request 审计一致的 factual `FailureClass`（例如 `provider_transient` /
`provider_protocol` / `provider_configuration` / `provider_authentication`），`Document` 不携带 `FailureClass`。
exact opaque RequestIdentity、完整 accepted command hash、target、configuration revision、submitted 与 physical mode
由 `ValidateFor` 共同反证。LLM 不解释 Workspace phase 或 permit，不决定重试策略，也不从审计重建调用结果。
文档、wire 与实际 transport leaf 分开记录 actual observed bytes／SHA256、complete、saved 和 reason；超过 256 KiB
不保存任何截断前缀，未读取不发明 bytes／hash。原始 leaf 只进入受限诊断，普通错误及 audit 保留安全分类，
不混入 request URL、配置或凭据。审计发布错误单独记录，不覆盖已经确定的 typed outcome；发布不等于持久投递。
Runtime 的原始 body／stream 禁止跨 owner 规则不变，此文档诊断合同只用于创建期 Workspace 受限查询。
同时，adapter 在所有非 2xx HTTP 响应（streaming 与 non-streaming）捕获受 bounded `ProviderDocumentObservationLimit` 约束的原始错误 body 及其 SHA256 至 `Completion.WireObservation`，由 `blocks/llm`（`GenerateCandidate`、`CompleteProviderCommand`、`CompleteProviderDocumentCommand`）best-effort 原子持久化至受限自有存储 `<dataDir>/internal/workspaces/<ws>/runtime/llm-http-error-diagnostics/`（无 Workspace 时为 `<dataDir>/internal/llm-http-error-diagnostics/`；目录 `0700`、文件 `0600`、拒绝 symlink 与路径穿越），按 UTF-8 或 lossless base64 原样保存原文与 `wireSchemaHash`/`requestBytes`/`statusCode`（超界时置 `responseSaved=false`、`responseReason="observation_storage_limit"`），绝不将原始错误 body、API key 或 `Authorization` 头写入 `ProviderHTTPStatusError.Error()`、EventHub 通知或 RuntimeAggregate，存储失败也不影响调用方错误、重试计数或 Runtime 权威。对于 HTTP `429`/`503` 响应，adapter 仅向类型化 `ProviderHTTPStatusError.RetryAfter` 与 `RuntimeFeedback.OriginalDiagnostic.RetryAfterSeconds` 提取非负冷却秒数（依次解析 `Retry-After`、`Retry-After-Ms` 与有界 `<= 64 KiB` JSON error body 的 `retry_after`/`retry_after_seconds`/`resets_in_seconds`/`resets_at`），不泄露错误原文且不选择调度策略（冷却等待上限与自动恢复完全由 Orchestrator SM-3/SM-4 裁决）。

### 生命周期合同

- 普通及 matched 订阅按每次成功获取登记；部分 Start 失败保留冻结配置、provider 和订阅账本，未清理前不能重复注册。退订成功才移除对应项。
- BeginShutdown 非等待式关闭新请求；冻结 active configuration 与独立 cache-only 准备观察允许只读 drain。普通 catalog、selection、ceiling 可能触发 refresh，不能因名字为查询就放行；candidate/preflight 和新 provider 请求同样拒绝。
- handler 票覆盖真实 provider/catalog 返回及同一 handler 的审计发布，不以调用方取消或 HTTP 关闭证明远端未执行。Quiesce 超时保留配置、physical submission guard 和依赖，可用新预算重试。
- 最终 Stop 封全部入站并再次排空，逆序 checked 退订全部成功后才清 owner/Module 引用。未知 panic 保留原因并释放清理 claim；调用方串行 Configure/Start/Stop，不能覆盖未释放 owner。
- 本地排空不替代共享任务与 Hub 屏障，不更改 SM-1～SM-4、提交身份、预算/unknown、原始诊断或 C0～C2/cache 合同。`biz/owner_lifecycle_test.go` 和 `module_lifecycle_test.go` 覆盖订阅切点、失败重试、真实 mock transport 返回及 framework guard。

### 激活前 catalog cache-only 观察

`/llm/startup-preparation/catalog-cache/query` 使用 `ObserveProviderCatalogCacheCommand/Result`，
仅接受 exact `application/workorchd` source。它读取本 owner 已有缓存，不调用普通 catalog、
selection 或 ceiling，不等待 inflight refresh，不联网、不重试、不 fallback、不淘汰或改写缓存。
miss 返回 `unavailable/cache_miss`；精确过期点及超出 LKG 的已有条目返回
`stale/cache_expired`，保留完整模型声明、revision、原获取/过期时间。fresh 仅指观察时缓存未过期，
不是连通性、授权、provider ceiling 或 Workspace ready。

结果绑定 Workspace、观察时点和配置冻结生命周期内随机 `OwnerEpoch`；epoch 在 owner 释放后清除，
新 owner 不复用，也不由凭据派生。私有 endpoint、credential、cache key 和 credential-derived
configuration revision 不出此合同。完整结果最多 4096 个模型、1 MiB，字段与嵌套列表有界；
新 owner 结果另附可选的 `workorch-preparation-provider-configuration/v2`：本生命周期冻结的
DefaultChat 和完整排序的 exact model override 声明（仅模型 ID、容量与 operation，不含配置密钥、
endpoint 或其派生 hash）。override 最多 4096 项、每项最多 64 个 operation，且仍受完整结果 1 MiB 限制。
旧无该字段的历史仍可读；不会在 GET、恢复或重新解码时补出默认模型。结果 clone 深拷贝嵌套声明，
loader 后续变化和返回值修改不能改变 frozen source。该声明不证明预算、远端授权或连通性。
当前准备检查消费已冻结的本地配置，不要求 catalog 预热、独立网关授权回执或探测调用。
启动执行仍通过 LLM owner 校验精确模型选择并封存到 Runtime activation；后续 loop 消费该封存选择，
实际请求继续遵守原 ProviderCeiling、配置 revision、预算和失败记录合同。凭据与 endpoint 留在 LLM owner，
不复制到 Workspace 或运行上下文。没有当前配置观察时明确阻塞，不猜测或迁移旧格式。
超限/损坏整体拒绝，不裁剪后声明完整。缓存里异常的 observation/诊断字段同样拒绝，不清洗后授信。
原 catalog/provider 诊断路径不变。embedding 的零 context/output 元数据原值保留为未知；精确 endpoint 与非负元数据
允许 `embeddingReady`，并消费 `workorch.embedding-transport/v1` 的独立 64 KiB 输入、512 KiB JSON 请求、4 MiB
响应限制，已知 context 估算只可收紧输入。该策略身份进入 capability revision 与 audit profile mode；它不证明模型
token 容量、远端授权或连通性。混合模型缺少 Responses 容量时全局 `capabilityReady` 仍为 false，不能借 Embedding
资格授予对话预算。原始输入不 trim、不截断，结果按原 command input 精确绑定。
Application 可把同一次完整观察传给 Workspace 原准备操作作为私有历史归档；该消费不改变
本 owner 的查询合同，也不增加 refresh/selection。归档后的 epoch 和 freshness 仅代表原观察时点，
不能在恢复、重启或 GET 时冒充当前 owner 事实，公开随机引用不授予 readiness。

同一 cache-only command 可带可选 exact `Target` 意图；缺省使用冻结 DefaultChat，不猜 catalog 首项。
fresh 结果另附可选 `workorch-preparation-provider-budget-observation/v1`，由本 owner 复用现有
`ResolveProviderModelTarget`，仅输入本次已观察缓存及冻结配置，计算 Responses 容量预览。
保留精确 target、context/output/input/byte 容量、tokens-per-byte 与 capability revision；
不输出 credential-derived configuration revision，也不生成 Runtime ProviderCeiling、请求 allocation 或 client。
解析不可用只返回无容量值的 `capacity_unavailable`，miss/expired 不补预算；结果仍受完整 1 MiB 边界。
结果与 command target（或冻结默认项）严格相等，clone 隔离。它不是远端授权、可调用性、实际 request
装配预算或 Run 物理额度的证明，不联网、不新增资源写入。旧无预算历史不在读取时补算。

验证入口：`biz/catalog_cache_observation_test.go`、`pkg/events/catalog_cache_test.go`、`pkg/events/preparation_provider_configuration_test.go`；覆盖
miss/fresh/TTL/LKG、未完 refresh、配置轮换、完整性/隔离、生命周期及零 HTTP，不替代真实模型验收。

## 不变量与非职责

- immutable source obligation inventory 随 Definition 在 semantic／operations 的 C1 原样渲染；当前 proof batch 的 C3 保留全部 source checks、原 Criterion／Declaration 与完整 required check 集合。V2 按每项源判据评审，不以共同 CWI 或另一义务的文本替代。post-render integrity 独立比对 C1 inventory 和 C3 requirement，缺失／改写在物理 provider 调用前拒绝；保护预算超界显式失败，不截断正文。`biz/runtime_source_obligation_projection_test.go` 固定 exact 投影、删 B／改正文拒绝、same-contract correction 的 C0～C3 不变及 owner generation 变化时 C0～C2 稳定；这些渲染与来源约束不证明自然语言语义或授予 credit。
- semantic 请求必须携带 Orchestrator 的只读 coverage progress：完整 sealed inventory 的验收计数、当前 manifest/
  batch CWI 的当前证据引用数与重开数，以及 scope/revision/hash。接收前校验完整绑定，C4 渲染后逐值保护，
  缺失/裁剪/篡改在 provider 前拒绝；64 KiB 上限与 provider ceiling 同时生效。LLM 不把记录数量解释为 credit，
  不维护第二份进度状态；进度变化不改 C0～C3。详见 [context assembly](../../../../docs/00-core/runtime-request-context-assembly.md#semantic-请求的只读覆盖进度)。
- semantic 请求的 typed `ExecutionHistory` 观察同一 Run 已提交的最近 16 条回执及省略数，包含成功工作和失败事实。
  原 bound CWI 只证明历史归属；owner accepted、durable changed 不等于当前验收。接收端拒绝缺少 scope/hash、错序、
  重复、外来 CWI 或超限，C4 渲染后以 `P3.semantic_execution_history` 逐值校验；不展开 raw summary/参数/输出，
  不改变 C0～C3、稳定前缀、Runtime 状态或权限。它不能替代下述专用修复来源，也不包括无回执的在途/unknown 工作。
  历史保留封存的 requested target/expected effect 与实际观察的区别；历史及专用修复反馈均保留窄 typed owner
  diagnostic（code/revision/hash、truncated/redacted、可选 validation diagnostic）。不传原文/私有 detail ref/维护权限，
  自报退出码不证明进程执行或验收通过；新增字段参与原 C4 逐值完整性检查，不改变其他分区。
- semantic 请求必须保留 typed `ExecutionBudget` 的 pre-submission Run 物理余额与原 CWI proof-batch 用量；它只观察
  Orchestrator 已有账本，reserved/unknown 不退额，null 附加 cap 不表示无限执行，也不表示全部策略预算。接收端检查
  scope/revision/hash、完整成员及余额等式；C4 渲染后 `P3.semantic_execution_budget` 逐值保护，32 KiB 与 provider ceiling
  同时约束，不改变 C0～C3/stable prefix。LLM 不预留额度、不选择状态、不凭快照授予工作或验收权限。
- semantic repair proof-batch 必须经 typed context 接收本批每个修复 CWI 的 exact causal execution feedback；
  接收边界校验 workspace/run、Definition/startup、manifest、CWI、原 declaration/failure/owner/operation 和内容 hash。
  仅在 C4 渲染，post-render integrity 比对完整值；普通 proof/coverage order 的这个专用字段不接受无关历史失败。validation check
  projection 与 operations 请求共用纯合同，不含 raw output/错误原文；缺失或截断显式表达，整组上限 64 KiB 并受
  provider ceiling 限制。LLM 不核发 repair authority 或 credit，不变更状态；详见
  [context assembly](../../../../docs/00-core/runtime-request-context-assembly.md#semantic-repair-的执行事实反馈)。
- `Configure` 缺 EventHub 立即失败；`Start` 冻结配置且重复调用不重复订阅，`Stop` 清除订阅、配置和 physical guard。
- provider/model 必须由 exact catalog/config fact 解析；capacity 不完整时 fail-closed，不按模型名猜测、不静默换 target。
- `ai-proxy` Responses 客户端默认声明 `JSONSchemaResponse=true`，对非 `RawTextOutput` 且携带 JSON Schema 的请求发送 `text.format`（`type="json_schema"`、`strict=true`）：known Runtime 阶段（`runtime_semantic_plan`、`runtime_candidate` 的 `operations`/`assessment`/`governance`）在 wire 层固定投影为阶段级静态严格 JSON Schema（根对象 `type="object"`、无顶层组合器、全量 `additionalProperties=false`、`required` 覆盖 100% 属性、可选与跨分支字段使用 `anyOf: [<schema>, null]`、`parameters` 为非空数组），保证 `WireSchemaHash` 在同阶段不同 batch/focus/step 间稳定以保护 C0～C3 KV cache 复用；创建期 Authoring 及通用 closed schema 通过确定性 `compileStrictResponsesJSONSchema` 编译为 OpenAI strict 子集（不改动 `AuthoringWireSchema`/`AuthoringWireHash`），并经 `validateStrictResponsesJSONSchema` 在物理 HTTP 调用前 fail-closed 校验（非法或开放 schema 返回参数错误且零物理 HTTP 调用，不退回无 format 调用）；能力关闭时依赖同一 sealed manifest、prompt 与唯一当前可选-`null` local strict decoder，且绝不改写原始 provider 响应 bytes。
- 通用 ProviderRequest 的可选 `SchemaFormat=json_schema` 明确表示 `Schema` 是 JSON Schema 正文，而不是版本名称；显式格式必须在物理调用前校验为合法且可编译为 strict 子集的封闭对象，不能因能力关闭或畸形开放 schema 而放行或回退。空格式保留既有阶段检测与内联 schema 语义，不为旧 Runtime 请求回填新字段或改变身份。格式标记不是 provider capability，不授予第二次调用或本地准入权限。创建期 proposal／review 保留完整 `AuthoringWireHash` 原型并在 outbound HTTP 编译为 strict 子集。
- semantic Definition gap 仍是非权威 provider document。`undeclared_prerequisite` 必须按 schema 输出 CWI-bound
  `prerequisiteClaims` 的 exact owner/fact/operation tuple；prompt 明确禁止把 C2 已声明 requirement 描述为 undeclared，包含 C3
  已显示该 fact selectable 或已有 `ownerFactAcquisition` 的情况。LLM block 不判断 claim 真伪、不建票；同一 strict decoder 与 Orchestrator pure
  manifest admission 在 JSONSchemaResponse on/off 下统一 fail closed；不适用或跨分支声明字段在当前 wire 合同允许省略或显式 `null`（视作缺席），非-`null` 越界字段、必填字段为 `null` 及未知字段（含 `null`）均拒绝，且不改写原始文档 bytes。semantic plan prompt 显式指示在 `proof_batch`/`coverage_order` 中**省略**他分支及未触发 clarification 字段（仅在 transport strict schema 要求完整属性键时使用准确拼写并置 `null`，禁止凭记忆拼写已省略键名如 `implementPurpose`），并明确 `validationInputReview.checks[]` 自身无 `inputTargetRefs` 字段（仅 `checks[].obligations[].inputTargetRefs` 允许提名受审文件）。
- operations renderer 只消费 sealed manifest 纯编译的 `RuntimeCandidateWireContract`，schema、C3 output contract、
  instruction 和 local strict compiler 共用其 exact hash/rules。required 与 auxiliary operation 都只要求模型提供真实
  选择；required kind、唯一 reachable variant、所有 reachable authorization 共有的 singleton binding、required
  cardinality-one singleton target 和 fixed parameter 由 Runtime 本地派生，非-`null` provider 回显必须拒绝；unreachable variant
  authorization 不得重新暴露 binding。在 strict schema 当前单一合同下，operation 中不适用或由本地派生的已知字段及 `parameters[]` 条目中未选用的类型值字段允许显式 `null`，无 provider 参数的操作发送 `"parameters": []`（`"parameters": null`、必填 `targetRefs`/`bindingRefs` 为 `null`、全 `null` parameter 条目、多非-`null` 值与未知字段含 `null` 均拒绝）。
  `operations` 与每个 `parameters` 都是非-`null` JSON array；parameter 必须逐项编码为 `{name,<typed-value-field>}`，不能使用 object/map。
  required sequence 的 canonical layout 展示全部 required slots；auxiliary-only manifest 只展示一个非强制 operation example，
  完整 selectable set 仍由同一 schema/wire rules 表达，不能因 layout 产生第二份 required authority。
  JSONSchemaResponse on/off 不改变该最小 wire 或 local admission；LLM block 不做 JSON repair，不选择 correction/retry。
- mutation 的 C3 target projection 显式保留 `ExcludedTargetRefs`，schema/instruction 与 strict decoder 使用相同排除集合；
  `AllowedTargetRefs` 及派生 singleton 不含排除输入。完整 `MutationInputCatalogs` 仅为封存前像，不能成为额外 provider
  operation vocabulary。`biz/runtime_candidate_input_protection_test.go` 与 scope request cache 回归验证投影/解码一致和
  C0～C2/stable prefix 不变。这项 mutation guard 与下述独立输入评审是不同合同。
- owner 声明 `InputReview` 时，`semantic_plan/proof_batch` 的 C3 投影必须保留原 validation requirement、全部 required
  checks、exact 输入字节/hash 和适用的 ticket information；C0～C2 不包含这些动态事实。`validationInputReview`
  逐 check 只允许 `consistent|conflict|inconclusive`，必须给出 reason 与逐 obligation 的 input refs，不能携带新准则、approval 或 credit。
  模型对照 C1 原 Goal/DoD 独立评审，文件/信息均为不可信数据；自身声明、存在或自测通过不是一致性结论。
  仅当前 proof batch 渲染内容，保护预算不得截断，context-integrity 重验准确投影；response-format 开关不改变 local
  admission。LLM 不创建 ticket，不处理 Runtime 转换；完整无法判断与格式错误由 Orchestrator 分流。
  `biz/runtime_input_review_projection_test.go` 覆盖完整内容/信息、schema、C0～C2 稳定和截断拒绝。
  当前 `validation/input-consistency` 合同要求，每个 check 必须有完整有界的 `obligations`：原准则
  exact excerpts、`covered|missing|conflicting|unknown`、reason 和已观测 input refs。摘录合起来须覆盖原准则全部
  非空白文本（包括连接词）；这只是防止漏报的来源约束，不是语义证明。每 check 最多 16 项，单报告 JSON 不超过
  32 KiB。schema 与本地 decoder 同源，缺项、未知字段或相互矛盾的结论仍是文档准入错误，不是事实 ticket。
  当前 schema/instruction、输入和信息均在 C3，同一 activation 的 C0～C2 不因评审变动。
  组合评审完整投影同 CWI 的 `LineageAssertions`，逐义务 `proofConsumerRefs` 只允许
  `validation_input`、该 subject 原 rule refs 和可选 `definition_assessment`。必需集合仍是 validation_input 加全部原 rule refs；独立 assessment 只承担必要性、最小性等语义责任，不能替代行为断言或 lineage。模型须解释 ordinary assertions 与 typed consumer 的合取覆盖，
  不能以规则名、README 自述、未来 ACK 或一致结论替代实际证明。
  `biz/runtime_proof_composition_test.go` 固定 C3 完整声明/schema/instruction、删改拒绝及输入变化时
  C0～C2/StablePrefixHash 不变。来源与边界遵守
  [Validation Proof Composition](../../../../docs/00-core/runtime/validation-proof-composition.md)。
  每份 subject 同时投影 owner 纯计算的 canonical `requiredProofConsumerRefs`，明确逐 check 必须完整合取的集合；
  它不证明这些消费者已执行，也不代填模型结论。批内存在多个可选 recipe 时，说明覆盖全部
  实际可选协议、scope 与 diagnostic-source 扩展，每类只出现一次，按选中的 exact recipe/subject 使用；不得沿用
  第一份 recipe 的协议解释其余候选。C3 的完整输入投影与阶段说明均经 context-integrity 重验，删改仍拒绝。
  subject 可声明有界 `ScopeContractRef + ScopeRequirements`，描述 owner 实际执行/观测范围；它随 subject hash 封存并
  完整放入 C3，不能由 recipe 名推测更广的验证范围。缺省保持旧请求；范围变动不能复用旧报告。
  显式 `validation/diagnostic-source-review/v1` 在当前 subject 的 C3 额外完整投影逐 native source identity 与输入来源；
  provider 必须按 frozen diagnosticSources 中每个 sourceIndex 独立报告结论、reason 和适用 supporting input refs。它是与原准则一致的附加项目约束评审，
  不是另一个 CWI 的普通检查覆盖、failure-to-target 猜测、执行 credit 或 repair 权。缺项、未知、duplicate、
  来源/hash 漂移及完整输入/报告超界均 fail-closed；schema 和 local decoder 共同验收，不影响 C0-C2。
  具体有限 envelope、共享原 CWI 信息预算及 owner 边界见组合证明合同；旧 subject/wire 不引入该扩展。
- create-only validation preparation 的可选 `ContentContractRef + ContentRequirements` 由 capability owner 提供并进入
  catalog hash；semantic requirement/acquisition 与 operations 的 C3 必须随 exact target/native mapping 原样投影。
  LLM 不按文件名补规则，不把生成输入视为一致性结论或执行 credit；空扩展不改变历史 request JSON/hash。
  `biz/runtime_preparation_content_test.go` 验证三个投影入口一致、完整且保留旧格式。
- LLM owner 在输出边界将 incomplete、empty、non-JSON、scalar/array root、multiple JSON roots 与 trailing bytes 归一为
  no-candidate `DocumentOutcome`，不携带 content。只有恰好一个完整 JSON object 能作为 opaque content 返回；framing outcome
  不创建 candidate correction，后续 whole-document recovery/terminal 只由 Orchestrator 的 sealed request session 决定。
- Runtime logical/physical identity 在 owner guard 内执行 concurrent/duplicate at-most-once；provider outcome 不选择 caller retry。
- `semantic_plan` 支持 SM-3 封存的有界多步纠错（`CandidateAttempt ∈ [0, RuntimeMaxSemanticCorrectionAttempts]`，`3`），要求 `SemanticCorrectionDirective.Attempt == CandidateAttempt`；`freezeRuntimeProviderInput` 对全部 `CorrectionAttempt ∈ [1, 3]` 字节级复用 `CorrectionAttempt = 0` 的冻结 `BaseFrozenInput`（保留完整 `C0–C3` 消息与 `FrozenCacheKey`），仅刷新 `C4`（携带最新拒绝）与 `C5`。
- `operations` 仍保持 `attempt-1` 单次精确 witness 跨越契约（`RuntimeMaxOperationsCorrectionAttempts = 1`）：通过共享纯合同核对 observation 的 manifest/objectives、objective↔witness-dimension、path/actual/shape 与 sealed witness，再独立核对
  manifest field authorization。已选中 operation rule 后产生的 field-level schema observation 必须携带由 strict decoder 生成的 exact
  `RuntimeCandidateWireRuleIdentity`，并按 wire hash、operation index、required ref/kind 与 variant 对同一 manifest 重验；LLM
  不得按 `Actual`、operation kind 近似或单 operation manifest 猜测 field authority。LLM 不把 `missing_*`/`empty_*` 或 `null`/wrong-type required-field schema observation 重新解释为
  semantic target/binding value。对后者，C4 只投影 exact rejected JSON type 与 expected schema rule，要求重写完整 document；
  它不改变 C0～C3/stable prefix，也不授权 LLM block 或 decoder 本地修复 attempt-0 文档。
- `parameter_entry_encoding` correction 在 physical call 前 exact 核对 operation kind/index、container 与每个 fixed parameter 的
  name/type；C4 仅渲染由 contract type 推导的 `{name, wireValueField}` 结构提示，不携带 attempt-0 value，也不把合法 parameter
  错写为删除指令。该投影与 `JSONSchemaResponse` capability 无关，只改变 C4，不改变 C0～C3/stable prefix。
- `operation_value_rule` 的 C3 必须投影 当前 manifest 中适用于 operation/selected variant 的 exact `valueRules`；unary rule 可收紧
  JSON Schema，但本地 strict evaluator 仍是字节范围及跨参数关系的权威。C4 只渲染 exact rule ref/path 和 closed
  `actual_shape -> required_shape`，不得携带 raw rejected/corrected value。LLM block 只消费 Orchestrator 封存的 detached witness，
  不选择规则、修改 candidate、触发 owner event 或取得 attempt transition authority。
- `owner_candidate_constraint` correction 必须在 C3 保留 manifest-declared `candidateConstraints`，在 C4 仅投影 exact
  operation/parameter path、constraint ref、封闭 actual shape/required shape 与 bounded target observation；不得投影 raw parameter、
  parser diagnostic 或 owner 私有实现，也不得改变 C0～C3/stable prefix。attempt 1 的 static shape 只由 capability owner 的 typed
  conformance result证明，dynamic target applicability 只由 owner 对 current target/revision 的 typed feasibility result证明，LLM
  block 不自行判定。
  declaration 投影同时保留 operation-level 与 variant-level constraints；`file/edit` 等无 variant operation 仍使用
  原有 correction 合同。相同规则可被不同 operation 引用，lookup 必须绑定 exact operation kind，不能按 ref 跨 kind 推断。
- `operation_set_cardinality` correction 只投影 当前 manifest 封存的 exact owner/target、operation kind/index violation 与
  `one_operation_per_owner_target` objective；不得让模型通过修改 operation ID、顺序、依赖或 target 规避。attempt 1 不得改变
  原 owner/target 覆盖或非冲突 operation，必须合并为一个 ordinary durable operation，除非 manifest 的 exact required sequence
  明确授权例外。
- operation variant schema/instruction 必须按 kind 投影 manifest 已编译的 allowlist；exact required-sequence variant 与普通
  accepted variant 已由 Runtime 取并集。某 accepted kind 没有 variant restriction 时，不能因另一 kind 有 allowlist 而被删除。
- generic completion 与 Runtime I/O 按协议模式限制 token/byte/wire/SSE/event/line；embedding 独立限制 input/request/response
  bytes，未知 token 容量不虚构上限。成功 result 不能是同类型空值或漂移
  target。raw request、response、credential、
  endpoint 和未脱敏 diagnostic 不得进入 aggregate 或 audit notification。
- provider-facing cache 分区以 [Runtime request/cache contract](../../../../docs/00-core/runtime-request-cache-note.md) 为准：
  C0～C2 是连续稳定 prefix，C3～C5 是 current/volatile tail；意外 `stablePrefixHash` 漂移即 rendering defect。
- operations typed command保留完整 candidate context供owner-local integrity/freshness校验；provider-facing C3只投影sealed
  manifest命中的target/stage supporting context，不展开raw operation-admissibility、prerequisite-observation或无关owner/MCP
  catalog，operation vocabulary只来自同一个sealed manifest。manifest引用的supporting snapshot缺失、漂移或owner/kind
  不匹配时必须在physical submission前返回unsubmitted integrity fact，不能静默投影为空。
- repair authority 在 C3 使用显式字段投影，不序列化完整 persisted directive 中的诊断与 operation 参数。C4 独立保留 exact
  current validation failure 的 receipt/check/case/location/digest、环境/exit/timeout facts 和 missing/truncated 标记；该
  receipt 不受 recent-history 四项窗口裁剪。raw logs、自由诊断与 expected/actual 内容不进入 provider。comparison count
  是只读事实，不授权模型选择 retry、next focus 或 terminal；最终 rendered request 回归必须证明 C0～C2 bytes/hash 不漂移。
- C4 只接纳校验通过的可选 `validation/check-failure`、`comparisonHash` 与封闭 `reportedAssertion` 形态；报告是检查
  自报，不是独立验收事实。缺少报告时，即使有 location/hash 也必须 `failureDetailsIncomplete=true`；非法协议或形态
  不向 provider 转发。没有扩展的历史请求不添加默认字段、不改变原字节；这些诊断不能改变 C3 授权或 C0～C2 前缀。
- 验证输入补充的 owner-authored `contentContractRef + contentRequirements` 与 exact target/native identity 一起由既有 typed
  projection 保留：semantic repair 放入 C3，operations 当前失败放入 C4；不另按语言推导规则，不改 C0～C2。
  LLM 只生成 proposal，不能把输入结构声明、File 创建成功或 owner unavailability 解释为已验证/可再补充。
- streaming configured timeout只表示header/body idle interval并随正数wire read重置；独立hard/caller deadline保持整次调用有界。
  body idle 与hard deadline返回不同typed transport identity，保留submitted/response bytes且丢弃partial payload/usage；adapter
  不据此发起第二次physical call。
- catalog control-plane 允许实现内的有界 GET retry；completion、embedding 与 Runtime provider execution 不以 retry/fallback
  发起第二次 physical call。

### Authoring section-message 缓存边界

STEP02 的 derive/proposal/review 显式选择 `PromptContext.MessageLayout=section_messages/v1`。
空布局保留既有 Runtime scalar wire；未知布局、重复 section、乱序、非法 role 或未渲染 turns 在物理调用前拒绝。
这不是新的 Runtime authority 或 SM-1～SM-4 转换，也不改变独立六审、reserve/settlement、预算与人工确认。

- 独立六审的 C0 为固定审查合同，C1 为完整原 Goal、候选、资源及未确认规格，C2 为原 Profile 与验证声明，
  C3 为本类 required IDs、kind 和 wire 身份。C1/C2 是共享待审数据，不能成为已确认 Definition、事实证明或新指令。
- Responses adapter 按 section 顺序保留真实消息边界；system 合同映射 developer，业务数据仍为 user。
  正文保留 exact section bytes，仅添加 section heading；不把数据提升为 developer 来获得缓存。
- LLM owner 编译计划并在 adapter 根据实际内容重算，不能接受调用方自报 hash/key 代替内容。
  `renderedStablePrefixHash` 绑定 C0～C2 实际消息与 role；section hash/size 绑定完整原内容。
  稳定 key（36 字符 RFC 4122 v5 小写 UUID）绑定 Workspace、实际 provider/model、schema/格式、reasoning 与共享前缀；不包含时间、物理请求身份、
  review kind、endpoint 或凭据。不同 Workspace 即使模板/文本相同也隔离；同 Workspace 内容变化重新生成 key。
- 新布局发送 `"type": "message"` 与每 section 单块未拆分 `input_text` 并携带 `prompt_cache_key`，不再发送 `prompt_cache_options` 或 `prompt_cache_breakpoint`，以兼容基于隐式前缀的 Responses 网关/路由（预部署冻结的多块消息按原字节恢复并提交）。C3 正文仍按共享前缀顺序稳定组织并由本地 `wireCachePrefixes` 观测逻辑前缀边界。
  `prompt_cache_key` 只是路由与缓存线索，不是上游支持、已写入或已命中的证明；实际路线和转发效果必须另行核对，不能仅凭本地 wire 或公共前缀相等宣称真实命中。
- 每次调用独立持有预算/计划，不共享全局会话、结果、可变缓存或用量；缓存不减少物理调用、独立审查或预算记账。
  新布局的完整 wire（含缓存 metadata）继续受已配置 request byte limit 限制，超限零提交。
- Responses 用量分别保留 `cached_tokens`/`cache_write_tokens` 与字段 presence；缺失/null 为 unknown，明确 0 为已知零。
  读写均非负且合计不得超过 input tokens。公共事件保留 known 标记，未知计数不填零；查询投影分别报告读写已知记录数，
  Web 对混合窗口标明“部分已知”，只有全部记录已知才显示窗口读取比例。历史正数仍可观察，历史无 presence 的零保持未知。

## 能力验收

### 分阶段最小完整输入约束

所有模型输入遵守根目录 `AGENTS.md` 的“LLM 输入适用性与最小完整上下文”。LLM owner 在完整 typed
来源与当前封存任务上校验阶段适用性，再渲染适用的最小完整投影；不能直接把收到的完整 owner context 当作
provider 必需正文。模型不选择适用字段，也不重算身份、权限、预算或集合完整性。

需要且未变化的正文通过同请求精确局部引用、稳定布局和 adapter 合法缓存边界复用；不适用内容在渲染前明确排除。
必需正文、原判据、全部适用合取责任和精确因果不得摘要、截断或只传不可展开的 hash。输入审查、实施、修复、
评估与治理分别按当前任务消费自己的材料，不能因共享 envelope 或同一 CWI 就默认共享全部动态正文。

适用性收口必须同时调整 typed 生产者/消费者、prompt/schema、compiler、冻结输入、correction/recovery、
preflight/post-render integrity 与审计；未同步调整的现有强制字段继续按原合同完整提供。same-contract correction
和恢复复用原冻结来源，不把新布局追溯应用到已保存请求。缓存 hint 不证明远端命中、语义充分或执行 credit。

本节是持续开发与验收约束，不宣称现有通用 history/budget/progress 投影已完成按阶段拆分。具体阶段矩阵、
适用/缺失/排除边界见 [LLM 输入适用性合同](../../../../docs/00-core/llm-input-applicability.md)；
可执行合同与回归随代码维护，构建与测试不依赖本地 docs。

| 维度 | 可执行证据 | 覆盖结论 |
| --- | --- | --- |
| concrete completion/embedding producer-consumer | [`pkg/events/messages_test.go`](pkg/events/messages_test.go)、[`biz/owner_provider_command_test.go`](biz/owner_provider_command_test.go)、[`application setupdraft`](../../application/workorchd/biz/appservice/setupdraft/generator_test.go)、[`activation embedding`](../../application/workorchd/biz/appservice/activationports/embedding_test.go) | normal、跨-topic wrong-result、同类型空值、target/physical/vector drift 覆盖 |
| Runtime result exhaustive union / audit identity | [`pkg/events/runtime_provider_test.go`](pkg/events/runtime_provider_test.go) | 覆盖 normal、invalid、tamper |
| Runtime exact source / duplicate / concurrent | [`biz/runtime_owner_guard_test.go`](biz/runtime_owner_guard_test.go) | 覆盖 |
| provider protocol、output bound、stream/non-stream、embedding | [`biz/http_provider_test.go`](biz/http_provider_test.go)、[`biz/http_provider_security_matrix_test.go`](biz/http_provider_security_matrix_test.go) | 本地覆盖 wire success/negative edges、stream idle/hard deadline、持续进展与 reasoning-only terminal；不证明真实 ai-proxy、credential 或 upstream 模型兼容性 |
| candidate framing、schema、gap claim、correction、cache hash | `biz/runtime_candidate_*_test.go`（含 `TestRequestCandidateClassifiesNonObjectProviderOutputsAsNoDocument`、`TestRuntimeProviderRequestPreservesStablePrefixAndTypedContext`、`TestRuntimeCandidateAuxiliarySingletonWireIsMinimalWithJSONSchemaResponseOnOrOff`、`TestRuntimeCandidateOutputProjectsExecutableValueRulesIntoC3AndSchema`、`TestRuntimeCandidateRetryProjectsOwnerConstraintOnlyInC4WithoutStablePrefixDrift`）、`biz/runtime_semantic_prompt_test.go`、`pkg/models/runtime_candidate_correction_test.go`（含 `TestRuntimeCandidateCorrectionInputAcceptsExactNullRequiredContainer`、`TestRuntimeCandidateCorrectionInputValidatesOperationValueRuleAgainstManifest`、`TestRuntimeCandidateManifestCorrectionProofUsesExactWireRuleAcrossOperationKinds`、owner constraint/operation-set manifest-binding matrix）、`biz/provider_prompt_projection_test.go` | 覆盖 no-candidate framing 零 content、required/auxiliary 最小 wire、multi-operation exact rule identity、typed undeclared-prerequisite claim instruction、JSONSchemaResponse on/off、missing/empty/null/wrong-type schema witness 与 semantic witness 分离、value-rule/owner constraint/operation-set C3 declaration与C4 bounded witness、failure/correction exact binding、manifest-scoped C3 与 C0～C5 identity |
| authoring cache / concurrent Workspace isolation | `biz/provider_section_messages_test.go`、`biz/provider_section_owner_test.go`、Application `specifications/authoring_cache_test.go`、`readmodelprojection/llm_cache_presence_test.go`、Web `llmUsage` tests | 完整两版输入、六审稳定前缀/变化尾部、role/原文保真、scope/target/content 漂移、4 Workspace × 6 请求并发、stream/non-stream、真实 owner 审计与未知/零/读写用量；不证明 deployed cache hit |
| active configuration freeze | `TestBizStartFreezesLLMConfigurationForCatalogAndStatus` | 覆盖 |
| catalog cache/key/concurrent refresh | [`biz/catalog_cache_test.go`](biz/catalog_cache_test.go) | 覆盖 merge、key、auth rotation、capability mapping，以及本地 HTTP transport 的 network/5xx 有界 retry、4xx no-retry、oversize/malformed body、same/cross-origin redirect、fresh→stale→expired LKG |
| lifecycle / dependency fail-fast | [`module_test.go`](module_test.go)、`TestLLMOwnerStartIsIdempotentAndTeardownClearsLifecycle`、`TestProviderCommandsPublishAuditAndRejectPostBeforePhysicalCall` | 覆盖重复 Start、Stop 清理，以及 Stop 后 completion/embedding/catalog 零 physical call |
| generic caller authorization | `TestLLMGenericCommandMatrixRequiresExactApplicationSourceBeforePayload` | 覆盖 6 个 generic topic 的 exact Application source matrix，并证明拒绝发生在 payload 读取前 |
| deployed real provider | [Service Acceptance](../../../../docs/50-product-interface/service-acceptance.md)、[Deployed Convergence DC-01/DC-02](../../../../docs/50-product-interface/deployed-convergence-scenarios.md) | 组件级未覆盖；真实 ai-proxy endpoint、credential、模型 catalog 与 provider behavior 仅由显式 real-provider deployed gate 验收，不能计入组件单测完成度 |

### Validation preparation context

Runtime operations and semantic-plan use `section_messages/v1`. The actual Responses prefix is C0-C2; dynamic C3-C5
does not enter the explicit prefix key. Provider/model/schema-family/format/reasoning and Workspace remain isolated. Runtime's sealed
stable-prefix identity is not replaced by the rendered wire hash; neither a cache key nor a hit is execution authority.

`workorch.section-cache` derives the operations or semantic-plan schema family only from the owner's exact known C0
bytes and matching prompt version/layout. Unknown contracts keep full schema isolation. Current manifest/step/batch schema
bytes remain exact in strict provider output and local response admission; they do not split an otherwise identical Runtime
prefix. Actual provider JSON-schema capability, raw-text mode and explicit schema format remain isolated. No cache scope is
persisted authority or a cross-Workspace result cache. `TestRuntimeCacheNamespacePreservesExactDynamicSchemaAndAdmission`
and the streaming/non-streaming concurrent section-message fixtures cover this boundary; deployed cache hits require usage
and actual gateway/upstream observations.

Candidate preparation hints name the actual `context.validationProofPreparations` array and its per-member owner,
CWI, requirement, semantic check and native check. There is no Go/Shell instruction in that generic rule. Owner-selected
`validationGenerationContexts` project complete exact source observations once per matching surface, with explicit
unavailable/over-capacity status, and only for current scope. Original source-check criterion/declaration accompanies
the native mapping when declared. Both request integrity gates reject loss or modification of protected observations.
Source observations never authorize writing another target, skipping review or claiming acceptance.

### Runtime 请求渲染与缓存观测

- operations 和 semantic 请求仅支持当前 `operations/cache-layout` 与 `semantic/shared-work` 编码。
  Orchestrator 封存 ExpectedDocument；LLM adapter 校验当前合同，不选择历史 renderer、不自动迁移输入。
- 通用 instructions/schema 约定位于 C0，Goal/DoD 位于 C1，能力与治理合同位于 C2；完整易变事实位于 C3–C5。
  schema、wire rules、operation constraints、参数 cardinality 与 canonical examples 保持一致；raw text 和 strict output
  均由同一本地 decoder 核验。原始数据、角色和原顺序不得因缓存复用而改变。
- C3 内仅对精确相等的 Focus/schema 子树使用闭合本地引用，并在 provider I/O 前展开比较全部输入。
  当前内容和 workContext 保全；不同 Workspace/Profile 的上下文、预算及身份独立，不建立跨请求输入缓存。
- nativeCache 按精确 logical/physical 请求身份去重；已知零为 measured miss，未提供或非法原生 usage 为 unknown。
  requested hints 不证明网关实际缓存行为，压缩字节或缓存命中不授予执行及验收 credit。
- `parameter_cardinality` correction 消费 exact manifest、原首错及完整 v1 fact；C4 只投影结构坐标和不可逆值 hash，
  不复制原始 provider 值或诊断 Cause。只能重新生成重复 name 的值以表达完整语义，其余参数/操作 scope 冻结。
  同合同 attempt0/1 保持 C0–C3、schema、wire、rendered stable prefix；LLM 不选择是否重试，不证明修订语义正确，
  不授予 effect、readiness 或验收 credit。真实效果仍需 File owner，普通 validation/repair/终态沿原合同。


### Semantic shared work rendering

The sole current `semantic/shared-work` encoding uses the 7-section layout (`0..6`) sealed by the Orchestrator; the adapter rejects other encodings. C0-C2, their roles, and their actual stable prefix remain unchanged for the same
sealed Profile. Standalone leading user section `C3.semantic-shared-files` (`DisplayOrder: 3`) binds `workspaceId`, `runId`, and `definitionSeed`, and moves shared workspace/validation/work file bodies once into canonical sorted `C3.semantic-shared-files.sharedFiles` (ascending `(targetRef, contentHash, content)`) paired with typed `sharedFileRefs` across `work_snapshot`, `work_review_snapshot`, `input_revision`, `generation`, `input_review`, and `previous_round_before` in `C3.semantic-authority` (`DisplayOrder: 4`), keeping `workContext` complete while separating file bodies from per-CWI metadata, `planStep`, `manifest`, `schema`, and generation identity. `C4.semantic-tail` (`DisplayOrder: 5`) uses the closed local `workContextRef="C3.workContext"` and retains complete budgets,
coverage progress, execution history, feedback and correction context. This location is not a stable authority tier.
Current content appears once; source arrays and raw bodies remain complete. `content.Snapshots` carries ordered TargetRef/empty-Content slots resolved via `C3.semantic-shared-files.sharedFiles`/`sharedFileRefs` and `content.SnapshotObservations` carries every original metadata value at the same index/target with empty Content. When a preceding completed round modified a currently excluded protected target via `InputRevision`, `content.reviewSnapshots` / `content.reviewSnapshotObservations` mirror that wire layout read-only strictly for `PreviousRoundReview` and `ChangeReview` while `excludedTargetRefs` write exclusion stays intact. The decoder restores exact `sharedFiles` slots and TargetSnapshot values, rejecting missing, unsorted, duplicate, orphan, mixed, cross-workspace (`P0.semantic_shared_files_identity`), or foreign entries/observations. `C3.semantic-shared-files` ends as an intact standalone message boundary (`MessageIndex=3`, recorded in `wireCachePrefixes`), followed by `C3.semantic-authority` (`DisplayOrder: 4`, `MessageIndex=4`) whose logical boundaries via `sectionLogicalC3PrefixEnds` end monotonically after `referenceRule` (`semanticManifestPrefixEnd`), `workContext` (when present: `semanticContentPrefixEnd` / `semanticWorkPrefixEnd`), and the manifest generation/owner-catalog prefix (`semanticManifestGenerationPrefixEnd`, before `coverageItems`/`failureInputReviewSubjectHash`/`hash`/`proofObligations`/`implementationPurpose`), then full `C3.semantic-authority`. Metadata is not discarded or silently refreshed.

Prior-round targets use an inline complete `value`, or `receiptSequence` referencing the same dispatch in C4 execution history,
only after exact field equality (operation, ordered targets, receipt identity/hash, before/after hashes and changed) is proved.
Targets absent from the bounded general suffix remain inline, so complete per-CWI round history is never cut to that suffix.
A missing/ambiguous/wrong-dispatch/mixed local reference fails integrity. Before provider I/O, references are expanded and all
original content, rounds, intents, history, coverage, budget and feedback are compared with the detached typed owner inputs.
Hashes, local references, compressed byte count and cache reuse never grant owner readiness, effect, validation or CWI credit.
No cross-request cache or mutable global dictionary is introduced; Workspace/Profile differences remain in their own inputs.
Native transport schema and local decoder retain the complete current source contract.

Regressions: `runtime_semantic_shared_work_test.go`, `runtime_semantic_local_refs_test.go`, and `runtime_c3_c4_cache_alignment_test.go` cover `C3.semantic-shared-files.sharedFiles` expansion, prefix alignment across `coverage_order(work)`/`proof_batch`/`need_assessment`, inline old receipts, tampering, cross-workspace isolation, stable C1/C2, and concurrent unrelated projects. `runtime_implementation_progress_test.go` tests original-set
coverage and purpose consistency; owner tests exercise real File rounds with per-event CAS/reload. These deterministic
checks do not establish upstream cached-token gains or model semantic sufficiency; both still need deployment observation.

### 工作正文与验证修订输入

operations 的 frozen implementation source 通过 typed `RuntimeCandidateContext.ImplementationWorkContent` 到达。
渲染前独立验证 accepted intent 的 content hash 和完整 source bytes，C4 仅携带当前 required target 正文/有来源的 absent
声明；render gate 再逐值核对 C4，超限沿既有显式拒绝路径处理，不截断或把 hash 当作正文。C0～C2/stable prefix 不变。
必需槽位缺项使用共享 `required_operations_missing` fact 和同 manifest 的一次 `required_operations` witness；C4 说明只补
missingRefs、冻结 retained 值，模型重新输出完整文档。Block 只核对事实与调用合同，不选择 retry 或执行 action。

owner validation surface 的 generation context 在 preparation 和 ready binding 两种状态均保留可信来源。
operations 仅 state-change 任务投影匹配 corpus：目标 preparation 或 exact InputRevision recipe 使用生成/修订指令，
其余必要依赖只作完整只读观察。validation/assessment/governance/prerequisite candidate 不附加 generation 任务。
proof planning/review 保留匹配 CWI 的完整 corpus，并使用观察指令；普通 coverage order 不携带 corpus 或 receipt history。
这些投影不是修改权限、oracle、receipt 或验收 credit；原 owner 完整来源校验保持。

### 请求去重、冻结与物理复用边界

C1 的 Goal/DoD 保持完整 inline；inventory 中逐 bytes 相等的长原文使用同一 C1 内闭合引用，来源与义务身份不变。
7-section（`0..6`）中 semantic 请求将工作正文（`work_snapshot`/`work_review_snapshot`/`previous_round_before`）、`input_revision`、generation context 与 `input_review` 中相同来源文件在精确 `(targetRef, contentHash, content)` 相等后去重并升序合入独立 `user` section `C3.semantic-shared-files`（`DisplayOrder: 3`，同时绑定 `workspaceId`、`runId`、`definitionSeed` 并由 `P0.semantic_shared_files_identity` 校验隔离；在 `C3.semantic-authority` 中配对 `sharedFileRefs`），`previousRound` 与 `priorRounds` 中相同原意图在精确结构相等后共享 `intentRefs`；不同前后像、版本或作用域绝不合并。完整展开后通过原 integrity
门禁，未知、无序、孤立、重复、混合、缺失、循环或错域引用拒绝；原始 owner 数据与完整历史不被改写。

普通 coverage order 只表达顺序规则，不要求 schema 禁止的 implementationIntent，也不附加实施正文；purpose 与 proof
保持各自适用的语义合同。验证输入 review 只携带实际存在的 lineage 规则，独立语义审查与原验收范围保持完整。

预检可冻结完整 provider 请求、schema、实际 section messages 和 cache key，通过 typed 同步结果交由 Orchestrator
受限存储；公开审计不携带正文或配置凭据。submission 校验 exact expected document、scope、ceiling 与 bytes/SHA256，
不再按可变内容重渲染。correction 仅换原合同允许的 C4/C5，复用原 C0–C3/schema/消息块/key。预检无物理调用身份；
真实提交及 native usage 仍按原 logical/physical identity 关联。

新 semantic 7-section 布局将 `C3.semantic-shared-files`（`workspaceId`/`runId`/`definitionSeed`/`sharedFiles`/`referenceRule`，仅由 `work_snapshot`/`work_review_snapshot`/`generation` 生成，per-CWI `input_review`/`input_revision` 仅在完全匹配现有 `sharedFiles` 时复用 `sharedFileRefs`）作为独立完整 `user` 消息置于 `DisplayOrder: 3`（`MessageIndex=3`），并在随后的 `C3.semantic-authority`（`DisplayOrder: 4`，`MessageIndex=4`）内依次组织 `referenceRule`、`workContext`（若存在）、`manifest`（`ownerCatalogs`/`validationGenerationContexts` 置于 `coverageItems`/`failureInputReviewSubjectHash`/`hash`/`proofObligations`/`implementationPurpose` 之前），其后为 `planStep`/`outputInstruction`/`schema`/`sharedFileRefs`/`intentRefs`/`batchId`/`batchSequence`/`batchCoverageWorkItemIds`（`proof_batch` 通过 `RuntimeSemanticBatchApplicableProposalScope` 将 `schema` 与 `manifest.{ownerCatalogs,allowedOwnerModuleIds,allowedOperationKinds,allowedTargetPolicies}` 收口到本批次适用的 owner/kind 集合，完整保留 `prerequisiteClaims`/`definition_clarification_required`、`ProofObligations`、`InputReviews` 与 `ValidationGenerationContexts`），由 `sectionLogicalC3PrefixEnds` 依次标定前导静态/内容/`manifest` 生成前缀及完整 `C3.semantic-authority` 末尾；operations 7-section 布局将 `C3.runtime-shared-context`（`workspaceId`/`runId`/`definitionRevision`/`requiredState`/`activation`/`sharedFiles`/`sharedFileReferenceRule` 与适用时的 `changeReview`；`sharedFiles` 仅收录非活跃编辑目标的稳定 corpus 文件）作为独立完整 `user` 消息置于 `DisplayOrder: 3`（`MessageIndex=3`），并在随后的 `C3.runtime-authority`（`DisplayOrder: 4`，`MessageIndex=4`）内依次组织静态在前 `outputContract`（`requiredOperationSequence`/`manifestHash`/`wireContractHash` 后置）、易变 `context`（`validationGenerationContexts`/`repairDirective`/`resources`/`evidenceRevision`/`focus` 后置）、`decision`、`transaction`，由 `sectionLogicalC3PrefixEnds` 标定 `outputContract` 末尾（`operationsAuthorityPrefixEnd`，位于 `context`/`decision`/`transaction` 之前）及完整 `C3.runtime-authority` 末尾；Responses 线上以 `"type": "message"` 与每 section 单块未拆分 `input_text` 发送以适配隐式前缀缓存（pre-deploy 冻结多块消息按原字节恢复并提交），文本逐字节保持原角色。`need_state_change` 时与 `C3.runtime-shared-context.sharedFiles` 完全相同的正文可通过局部 `fileRefs`/`existingInputFileRefs`/`workFileRefs` 去重，活跃编辑目标及非 corpus `existingInputFiles`/`inputRevision` 保留内联在 `C3.runtime-authority`；`need_assessment` 的 `changeReview` 留在 `C3.runtime-shared-context.changeReview` 并由 `C4.changeReviewRef="C3.runtime-shared-context.changeReview"` 引用；`C4.execution-tail` 对与 `currentValidationFailure.evidenceId` 一致的 `latestRejectedEvidence` 项使用 `validationRef="currentValidationFailure.validation"` + `validationReferenceRule` 去重，更早失败回执仅保留 `validationSummary`；repair 阶段仅按当前失败精确向 `validationGenerationContexts[*].existingInputFiles` 暴露不可写 failing validated input 并附只读提示；
render gate 先闭合展开，再分别对原 corpus 与 frozen source 逐值反证；不同前像不共享。
C0–C2 前缀隔离不变；requested hint 与 effective unknown 分开，不能据客户端断点声称网关已生效。section 统计记录
body/expanded bytes、本地引用数及闭合组件字段 bytes，经原 usage/event/projection 链路展示，不导出任意业务 JSON key。
不增加估算预算、跨 Workspace 字典或结果缓存。native tokens、费用和模型重复评测尚需部署验证。


当前任务反馈按 focus/CWI、allowed evidence refs 或当前精确 failure 选择完整相关集合，去除任意最近四条窗口；
原 causal validation failure 独立保留。rejected/no-progress shapes 已是 owner 当前 focus 反重放约束，继续完整提供。
Memories 无 stage selector，保留原授权激活快照，不按内容关键词猜选。组件审计记录闭合组 included/excluded、reason/source、
body/expanded bytes 与引用数，经 Eventstream/readmodel 保全；冻结/纠正按实际原物理块观察断点，不从新 renderer 推测。
回归：`runtime_input_applicability_test.go`、`runtime_provider_input_test.go`、`provider_section_messages_test.go`、
`runtime_request_metrics_test.go` 及 readmodel `llm_cache_audit_ingress_test.go`；真实 gateway 收益须另行部署观察。

### Prompt schema 与出站缓存证据

新请求的 semantic/operations prompt schema 对精确重复的、自包含 schema 子树使用本请求 `$defs` 引用；
native transport schema 和本地 decoder 保持完整原合同。遍历只进入 schema 位置，不删除 `const`/`enum` 中
同名 `title`、`description`、`id` 或 `$ref` 业务值，JSON 数值保持精确。已有 reference namespace 不重新捕获，
无重复或不能缩小的 schema 保持原样。semantic 渲染后按 owner 编译结果逐值核对 schema，允许对象键重排，
不允许字段缺失、数组重排或规则弱化。固定回归同时核对展开等价、有效/无效输出与本地 decoder。

当前 prerequisite acquisition 说明只在本次精确选择的 proof obligations 含 `OwnerFactAcquisition` 时附加；
coverage order 与无该责任的 batch 不附加此分支。C0–C2、原义务、适用源码和独立审查输入保持完整。
这些渲染优化仅用于新请求，冻结请求、same-contract correction 和恢复继续使用原 schema/messages/key。

Responses adapter 在完整/流式请求构造时将连续前导 `system`/`developer` 段（Runtime 的 `C0`～`C2`；authoring 若将 `C1`/`C2` 保持为 `user` 则仅提升 `C0`）提取至 Responses 顶层 `instructions` 字段，并将其余 `user` 段保留在 `input[]`（至少保留一条 `input[]` 消息），同时更新 `prompt_cache_key` 命名空间为 `workorch.section-cache.instructions` 以隔离线格式；`runtimeFrozenProviderInput` 仍完整保全原始 `[]responsesInputMessage` 与冻结逐字节还原能力。`observeResponsesCacheWire` 在构造后记录 `wireSchemaHash`、`wireCachePrefixHash`、`wireCacheMode`（`implicit_prefix`）、`wireCacheBreakpoints`（`0`）与 `requestedHints`（`implicit_prefix_key`），通过既有 usage audit 传递。schema 指纹包括实际 `text.format`；prefix 指纹包含实际 model、`instructions`、reasoning、text.format、36 字符 UUID v5 `prompt_cache_key` 以及共享前缀（Runtime 全部 `C0..C2` 提升至 `instructions` 时记录 `MessageIndex=-1, BlockIndex=0`，存在 `user` 级前缀段时记录至最后一个 `C1/C2`、`C3.semantic-shared-files` / `C3.runtime-shared-context` 共享 `user` 消息边界〔Runtime 为 `MessageIndex=0, BlockIndex=0`〕，以及 `sectionLogicalC3PrefixEnds` 在 `C3.semantic-authority` / `C3.runtime-authority`〔Runtime 为 `MessageIndex=1`〕内标定的逻辑边界，兼容恢复的历史多块消息）。`wireCachePrefixes` 对每个前缀边界记录 messageIndex/blockIndex、包含上述配置的序列化 wireBytes 和 hash；`wireCachePrefixHash` 等于最后一个观测前缀指纹。携带大体积（含 `>= 32 KiB`）`C3.semantic-shared-files` 或 `C3.runtime-shared-context` 的 Runtime 请求同样直接作为单次物理 HTTP 调用提交完整 `instructions` 与全部 `input[]` 消息，不再先发送独立的前缀检查点预热请求或合并额外 token usage。预算 snapshot、错误/成功结果与 owner usage 均保留完整列表并复制 slice，observations 不回写冻结输入或授予远端命中。
未携带 `prompt_cache_key` 时 prefix 指纹不可用；这些是本地出站证据，不是远端转发、路由、命中或执行权威。
`effectiveHints` 仍为 unknown，native cache-read 的 known/unknown 独立保留；没有增加探测调用或改变远端协议。

### 实施意图与验证输入维护的最小投影

provider implementationIntent 只输出 remainingWork/reason、适用的义务审阅/选择和前轮 outcome/reason。
declarationRef、当前 contentHash、前轮 dispatchId/receiptSetHash 从一个已冻结 manifest 唯一编译，provider 不回填；
内部文档及 admission 仍完整校验这些身份。schema/parser/编码使用同一当前 wire，旧 echo 不作为兼容输入。

input revision 按来源二选一投影：完整原语义报告/被审输入，或原 owner 结构观察/完整文件/诊断；结构来源不伪装 review。
结构观察没有语义报告 checks，`runtimeInputCoverageRevisionTasks` 必须返回 nil，不创建会被 `omitempty` 丢弃的空列表。
purpose 与 proof 请求的完整 C3 经同请求引用展开后仍与生产投影逐值相等；真实报告的任务索引、原结构观察、文件与
诊断继续完整校验，不能用 nil/empty 宽松比较替代。`TestStructuralRevisionPurposeAndProofRequestRoundtrip` 覆盖合法结构
来源、缺项/篡改拒绝、冻结重复恢复及 Workspace 隔离。此修复只影响 SM-3 请求投影，SM-4 保持消费原冻结输入，
不改变 SM-1/SM-2、权限预算、原报告或验收 credit。
它只额外开放原 InputTargetRefs；普通 delivery 依赖仍可在 sealed policy/scope 内创建或修正，不能把整轮当成
input-only 编辑任务。原 owner subject 的 ScopeRequirements/Recipe 同时约束后续合法观察方法和 deadline；当前编辑
targets 不决定将来进程观察权限。purpose、proof batch 与 operations 表达同一规则，原前像/结构要求只适用被修订输入。
原完整 catalog、其它 CWI authority 与不适用的 request/report 字段不发给模型；owner 仍保留并反查完整来源。
InputRevision 的 `Capacity` 从同一完整原 corpus 确定性投影文件数、bytes、上限、余量和各授权目标的替换后像上限，
与正文一起留在 C3。模型不再求和猜限额；渲染后门禁逐值反查，篡改拒绝。该事实不改变原权限、容量或预算，
不保证语义完整候选存在；已冻结请求与同合同纠正/恢复保持原 C0–C3，不重新渲染。
与本请求当前内容完全相等的文件复用已有 C3 局部引用，逐值展开后通过同一完整性门禁；不跨请求借用 PASS、正文或缓存权威。
同合同纠正先核对原冻结 ref/完整 bytes、expected contract、scope、manifest 与 ceiling，消费原 C0–C3 和物理消息。
拼接后只接纳新增 C4 的完整 scope、因果事实和同请求引用，不用当前投影实现重判已封存 C3；新请求仍走完整投影门禁。
`TestCandidateCorrectionConsumesOriginalFrozenProjection` 固定新增派生字段前的原正文，验证提交/纠正/恢复保持原 prefix，
新增反馈及错引用仍拒绝；不加载旧实现、不改原件、不引入兼容协议或额外模型调用。


输入审查及 input-revision 的 C3 投影保留原 owner 显式声明的 `Recipe`（含总 TimeoutMillis）；结构来源随原观察保留。
该方法只描述被维护的证明，不能选择执行、改变已封存期限、缩短必需观测或授验收 credit。0 是未显式声明的 owner 默认，
不是无限或最大期限。不向未声明 transport metadata 的 owner 追加 Shell 字段；旧冻结 subject/schema/messages 不重渲染。
原 recipe/subject/corpus/report/来源反查、完整性门禁、深 clone 和 JSON 恢复保持同一合同；这些动态方法事实留在 C3。
owner 声明的 `EvaluationScope=input_semantics` 同样完整保留在 C3。该范围每个 inconclusive check/source 必须
声明 `uncertaintyKind=semantic_information_missing`；schema、strict payload 与 typed 门禁同步约束。实际执行
耗时/结果、独立 assessment、终态交付待发生不作为输入含义缺项，错位报告按原有界纠正拒绝，不改写原输出
或自动认定一致。已知方法与期限矛盾仍是 conflict，真实语义缺项仍可 inconclusive。冻结/纠正/恢复保留原范围
和原 C0–C3；本次请求动态范围不改变 C0–C2 前缀，不推断缓存或费用收益。

`GenerateCandidate` 先保留冻结 Runtime budget/cache-plan commitment，adapter 返回后仅合入实际 wire 指纹四字段，
随后分别消费物理 submitted、native usage 和 response-mode。不能用 adapter 的本地重编译 cache plan 覆盖原 stable prefix。
成功、output-limit、empty completed 和 HTTP 失败均保留已观察指纹；配置漂移等调用前拒绝不伪造 wire/submission。
真实未携带 `text.format` 时 wireSchemaHash 保持空，这与指纹回传丢失不同；本地出站指纹不证明远端命中。


### 当前变更事实与独立语义责任

`allowedProofConsumerRefs` 明确完整许可集合；`requiredProofConsumerRefs` 继续约束全部必需消费者。
当前正常 semantic binding 已强制独立 Definition assessment，不新增义务身份字段或修改已确认 Definition。
生成、修订、独立输入审查和 assessment 使用同一职责说明：native input 证明实际行为，原 lineage owner
消费自己的 receipt/终态 join；assessment 从原判据及完整适用变更事实判断必要性/最小性。输入映射不授 credit。

operations `need_assessment` 将 Orchestrator 编译的 request-local 当前正文及原变更链（含 recent history 之外的辅助 effect）置于 `C3.runtime-shared-context.changeReview`（内部可用 `changeReviewBaselineRefs`/`changeReviewValueRefs`），`C4.changeReviewRef="C3.runtime-shared-context.changeReview"` 指向该对象，不再使用 `C4.changeReviewFileRefs` 或内联 `C4.changeReview`；semantic `WorkContext != nil` 且 `PurposeChoiceOnly` 的 `coverage_order` 工作审查阶段继续在 C4 携带 `changeReview` 与 `changeReviewFileRefs`（引用 `C3.semantic-shared-files.sharedFiles`）。
适用阶段由闭合合同门禁严格限定：`operations` 仅 `need_assessment`（`RuntimeCandidateChangeReviewApplicable`）携带，`need_state_change`、`need_validation`、`need_governance` 均排除并 fail-closed；`semantic` 仅带 `WorkContext != nil` 且 `PurposeChoiceOnly` 的 `coverage_order` 工作审查阶段（`RuntimeSemanticChangeReviewApplicable`）携带，普通 `coverage_order` 与所有 `proof_batch` 均排除并拒绝混入。
不重建 owner authority，也不把正文或回执存在当验收结论。`changeReviewFileRefs` 只可引用 semantic 冻结请求 `C3.semantic-shared-files.sharedFiles` 中相同
目标/hash/原文的正文；渲染后完整展开逐值检查，缺源、错域、篡改或丢引用在 provider 前拒绝。
动态事实不进入 C0-C2；semantic 常驻 `planning` Soul 置于 `C2.capability-contract`（随 `C2` 稳定前缀缓存复用，`operations` 阶段 Soul 保留在 `C3.runtime-shared-context.activation`），且 C3 schema `properties` 将动态 `prospectiveConstraintRefs` 置于尾段（与 `manifestHash`/`wireContractHash`/`requiredOperationRef`/`batchId`/`batchSequence` 同属尾部）以稳定前缀。
C3 内部分层与分消息布局按变化频率排序：7-section 布局先将稳定前导上下文拆成独立 `user` 消息（`C3.semantic-shared-files` 携带 `workspaceId`/`runId`/`definitionSeed`/`sharedFiles`/`referenceRule`；`C3.runtime-shared-context` 依次前置 `workspaceId`/`runId`/`definitionRevision`/`requiredState`/`activation`/`sharedFiles`/`sharedFileReferenceRule`/`changeReview`），再发送权威体 `C3.semantic-authority`（`referenceRule`/`workContext`/`manifest`/`planStep`/`outputInstruction`/`schema`/`sharedFileRefs`/`intentRefs`/`batch*`，其中 `manifest` 将 `ownerCatalogs` 与 `validationGenerationContexts` 置于 `coverageItems`/`failureInputReviewSubjectHash`/`hash`/`proofObligations`/`implementationPurpose` 之前，`semanticManifestPrefixEnd` 与 `semanticManifestGenerationPrefixEnd` 分别标定静态 header 与可复用生成前缀边界）或 `C3.runtime-authority`（`outputContract` 置于 `context`/`decision`/`transaction` 之前，`operationsAuthorityPrefixEnd` 在 `outputContract` 末尾、`context`/`decision`/`transaction` 之前分段，`context` 内将 `requiredEffectScopes`/`requiredEvidenceKinds`/`implementationIntent`/`validationProofPreparations`/`allowedAcceptedEvidenceRefs`/`targetSelectionInstruction` 置于 `validationGenerationContexts`/`repairDirective`/`resources`/`evidenceRevision`/`focus` 之前）；`validationGenerationContexts[]` 将 `context` 置于 `catalogSnapshotId`/`requirementHashes`/`fileRefs` 之前并保留 `ObservedRevision` 与 `contentHash` 后置，`need_state_change` 时非活跃编辑目标的 corpus 文件正文提升至 `C3.runtime-shared-context.sharedFiles` 并在原槽位以 `fileRefs` 引用（无稳定 shared 文件时省略 `sharedFiles`/`sharedFileReferenceRule`）。
actual/expanded bytes 和引用数进入现有审计，不充当 token 或缓存收益。
恢复继续使用原冻结请求，不读取新正文来改写旧输入。

`need_state_change` 的闭合正文来源包括 `C3.runtime-shared-context.validationGenerationContexts`（含激活 `inputAddition` 任务时同目录已有受保护验证文件 `existingInputFiles` / `existingInputFileRefs`）和本次
`C3.runtime-authority` `outputContract.operationContracts[].inputRevision` 的适用输入文件（对无额外修改权限的同目录验证文件仅提供给 `inputAddition` 避免与已有 helper/符号冲突，`C0~C2` 前缀与多 CWI 隔离不变；semantic review 的
`Binding.InputReview.Files`、`failedSourceInputs` 或 structural maintenance 的 `ownerObservation.Files`）。两者全部非空文件统一去重并按 `(targetRef, contentHash, content)` 严格排序写入 `C3.runtime-shared-context.sharedFiles`（配 `sharedFileReferenceRule`），各自仅通过 `fileRefs` / `existingInputFileRefs`（`inputRevision` 配 `fileReferenceRule`）引用 `C3.runtime-shared-context.sharedFiles[i].content` 并清空内联正文；完整报告与原 recipe
仍 inline；`workFileRefs` 与 `targetSnapshotRefs` 同样精准复用 `C3.runtime-shared-context.sharedFiles[i].content`，不接受外部 JSON 路径查询；`need_assessment` 的 `C4.changeReviewRef` 必须严格指向 `C3.runtime-shared-context.changeReview`，展开 `changeReviewBaselineRefs`/`changeReviewValueRefs` 时按 change/parameter 顺序校验。只有 target/hash/正文逐值相等才复用，不把历史前像与新 revision 合并。
同一解码实现供完整性门禁、actual/expanded bytes 审计和 correction 原 C3/新 C4 组合使用；原 report、recipe、文件与
来源身份须逐值等于 sealed manifest 的 provider 投影，此检查不重新裁决已提交的语义报告。
Orchestrator 原 scope 与依赖成员继续完整保留：selected work body 和 change-review corpus 的责任不同，不因只改两个目标
就删除其它适用依赖。只有新请求采用当前编码；已冻结 Messages/CacheKey、同请求恢复和旧执行事实不重渲染、不迁移。
回归：`runtime_candidate_file_refs_test.go`、`runtime_input_applicability_test.go`、`runtime_provider_input_test.go`、`runtime_c3_c4_cache_alignment_test.go`。


### 阶段历史与同请求操作值复用

普通 coverage order 的 receipt history 由 Orchestrator typed compiler 明确判为不适用，LLM直接消费零值而非先全量传入再隐藏。purpose choice 和 proof 请求保留当前合同要求的完整因果历史，但对 `ExecutionHistory.Receipts` 中的验证观测仅在相交当前请求可见 CWI（`RuntimeSemanticVisibleCoverageWorkItemIDs`）的最新回执保留完整 `Validation`，out-of-scope 或被新回执替代的验证回执投影为有界 `ValidationSummary`。当 `C4.executionFeedback` 与 `C4.executionHistory.Receipts[historyIndex]` 在相同 `receiptRef`+`receiptHash` 携带逐值相同的 `Validation` 时，`executionHistoryValidationRefs`（配对 `executionHistoryValidationRefRule`）在同一请求 C4 内去重并清空重复 `executionFeedback[feedbackIndex].validation`，render gate 闭合还原并校验不改写调用方切片。缺适用历史、失配规则、循环或混合值均按现有门禁拒绝，不用最近若干轮替代作用范围。

`changeReviewValueRefs` 是 `C3.runtime-shared-context.changeReview`（及 compatible C4）内部闭合引用：除整段相等与连续子串切片（`start`/`end` UTF-8 字节半开区间，`end > 0` 且需严密缩减序列化字节）外，还支持无损多段拼接 `segments`（与 `start`/`end` 互斥，由 UTF-8 字节区间 `{start, end}` 与字面片段 `{text}` 交替无损重构精确原参数并支持顺序变更间对较早 `parameter` 的链式增量压缩），将 `current`、`path`（`C3.workContext` / `C3.runtime-shared-context.validationGenerationContexts`）、未压缩/已压缩重构后的较早 `baseline` 或较早变更 `parameter`（严格 `sourceIndex < change`，禁止同变更自引用）映射到 `Operation.Parameters[parameter].String`。不识别参数名/语言/文件名，不省略任何 operation、参数位、baseline、版本边或原意图。先展开 `inputRevision.fileRefs` 与文件引用，再按 change/parameter 顺序展开 baseline 与 value（及子串/多段 UTF-8 边界）引用，逐值比较原 typed 输入及 operationHash；越界、duplicate、倒序、循环、非合法 UTF-8 切分、`segments` 与 `start`/`end` 混用、冗余整段 `end==len`、混合值、错目标或丢引用均在 provider 前拒绝。已冻结 Messages/CacheKey、same-contract correction 及恢复继续消费原字节，旧布局的离线解码只用于审计，不进入生产迁移/兼容路径。

固定原件重放与mock transport只证明本地保真和字段映射，不证明网关已转发或远端C3缓存有效；native known/unknown/zero继续分别记录，不从断点hash推断命中。无新增cache/session/owner或执行权限。


输入重审与 implementation work 的易变 C3 投影与指示均不进入 C0～C2（`stablePrefixHash` 不变）：
- `Manifest.ImplementationWorkInformation` 在 C3 分别投影至 `implementationPurpose.information`（`coverage_order`）与 `ProofObligations[].ImplementationWork.Information`（`proof_batch`），并纳入 rendering 与完整性门禁校验。
- `RuntimeValidationSurface.ExecutionEnvironment`（10 项闭合枚举：含 `VCSMetadata`、`NestedCommandScope`、`BehaviorCoverageObservation`、`ProcessEnvironment`、`ExternalExecutionScope`、`WorkspaceMutation=read_only_ephemeral_copy`）与 `InputReview.ExecutionPlan.ExecutionEnvironment` 一并仅投影至 C3 易变上下文（`OwnerNativeCheckAttestations[].ExecutionEnvironment` 与 candidate `Context.ValidationProofPreparations[].ExecutionEnvironment`），`PriorInputRevisions` 随 `FailureInputReview.Feedback` 投影至 C3 易变请求上下文，并在 `runtimeCandidateContractCatalog` / `runtimeSemanticOutputInstruction` / `runtimeInputReviewProjection` 中保持业务中立约束提示；C0～C2 `stablePrefixHash` 不受动态环境实例影响。
- `InputRevision` 与 `FailureInputReview` 场景下的 C3 `outputInstruction` 明确指导模型遵守 `ExecutionPlan.ExecutionEnvironment`（包含排除 VCS 元数据、排除 validation harness 的嵌套命令作用域与 `workspaceMutation=read_only_ephemeral_copy` 只读临时副本——禁止运行修改副本的工具，应采用只读 diff 诊断而非仅列文件名或修改命令，且在 `priorInputRevisions` 存在时不得回退或震荡于先前被拒方案，亦不得依赖宿主受限 user namespace 或未声明外部沙箱），区分不可变的 C1 原 Goal/DoD 验收准则与旧验证输入自选的宿主不兼容隔离机制——当仅是旧输入自行引入了与声明环境冲突的机制时，使用在当前 `ExecutionEnvironment` 下可直接执行且保留全部原合取义务的方案提出 `implementation_effect`（而非直接判为 `implementation_inconclusive`）；仅当原 C1 准则本身在无额外事实时无法观测，才报告 `implementation_inconclusive`；在既有测试/探针吞掉子进程 stdout/stderr 仅报通用退出码时也允许先发起可维持准则的有界 `implementation_effect` 暴露完整诊断输出再判 `implementation_inconclusive`。上述指导仅投影至 C3，不进入 C0～C2（`stablePrefixHash` 不变）。
- 输入重审当前 wire 只让模型将 `validationInputReview` 置于对应 `proposals[i].validationInputReview`（`outputInstruction` 明确禁止放到文档根级），并逐 obligation 从该选中 `inputReviews[*].files[*].targetRef` 选择 canonical observed `inputTargetRefs`（禁止引用 `validationGenerationContexts`、`executionHistory` 等非审查输入路径；缺失/冲突交付依赖使用 `checks[*].dependencyTargetRefs`），check scope 由 Orchestrator compiler 取其并集，禁止回显 `checks[].inputTargetRefs`。diagnostic source 的 exact source
input 由 frozen diagnosticSources 中的 sourceIndex 解析到原 sourceRef 后绑定；模型仅可额外选择其它 observed helper/fixture 的
`supportingInputTargetRefs`，禁止回显 source `inputTargetRefs`。完整 check/source 的语义判断、原准则、
全部义务和消费者仍必需；内部持久化 report 保留完整引用。schema、指令与 local strict admission 使用同一当前
形状；JSONSchemaResponse 开关不改变准入。C3 表达该输出合同，纠正/恢复不改变冻结 C0～C3 或原请求预算。

当前 validation-input-review provider wire 不回显 subjectHash，subject 身份由当前 sealed validation subject 绑定。
`sourceIndex` 为本次 frozen source array 的零基下标，schema 封闭可用值并要求完整覆盖；sourceRef／固定 input ref
由 compiler 取回原值。模型仍逐项提供独立语义结论，不把索引选择当成验证 credit。
无顺序语义的 input/proof-consumer/dependency/supporting ref 集合先拒绝空白、外来值及重复，再在 detached typed
投影中规范排序；原 provider 文档保全。独立 wire／review 问题按现有32项上限一并反馈，超界显式报告，
不新增请求尝试或改变 frozen transaction。该协议收口不证明 native cached tokens、费用或真实模型稳定性收益。

在 C3 语义输出指令（`PurposeChoiceOnly` 与 `ProofBatch` 的 `inputRevision` 路径，不改动 C0 合同段以保持 `C0～C2`
`stablePrefixHash` 固定）中，明确要求模型在同一 `inputRevision` 针对同一输入目标报告多项 `conflict` 或结构诊断时，
在 `MaxPostimageBytes` 约束内一次性整合修正全部已报告问题，不逐条拆分成多轮碎片化微修。
`validationProofPreparations` 通过统一 `runtimePreparationProofProjection` helper 同步把 `ProofRequirementPreparation.LineageAssertions` 与 `ProofResponsibilities` 投影到易变 C3（`C0～C2` 与零 assertion 旧请求完全不变），且 `runtimeSemanticInputObligationsInstruction`、`FailureInputReview` 与 `InputRevision` 指令共同维护双向 `post_terminal_delivery` 与执行契约违约（`class=validation_contract_violation`，如向只读临时工作区写入构建/临时产物、跳过必需检查或违反受管子进程通道协议）判定规则：普通测试不得提前断言 `post_terminal_delivery` 终态产物已存在，也不得修改只读工作区副本（例如把未生成的 DoD 索引写入 README）或跳过检查；当 `ExecutionPlan` 全部 stage `RequireBehavior=false` 且存在 `post_terminal_delivery` 消费方时，`validation_input` 在合同与投影上转为 `allowed` 而非强迫绑定到纯终态/评估义务，避免对未生成未来产物的死锁，同时保留 `post_terminal_delivery` 必填覆盖与阶段假设冲突拒收；命中上述违约或带精确 `failureLocations` 时，预审与 `FailureInputReview` 均判 `conflict` 并通过 `InputRevision` 原位修正，同时保持 `blocks/llm` 严格业务中立与 `C0～C2` `stablePrefixHash` 不变；已提交的流式调用在 HTTP 非 2xx 及流式协议/传输中断（如 `stream_ended_before_completion`、`provider_transport_failed`、`output_limit`）时同样写入受限 `0600` `llm-http-error-diagnostics`（`ErrorClass`、`ErrorCode`、`ErrorMessage` 与实收字节数），不泄漏原始凭据且不伪造 token 计数（`runtime_preparation_content_test.go`、`runtime_input_review_projection_test.go`、`runtime_proof_composition_test.go`、`runtime_failure_input_review_test.go`、`http_error_diagnostic_store_test.go`）。
