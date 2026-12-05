# Runtime 参数基数与有界结构修订 v1

Status: normative

Type: core-contract

Last Verified: 2026-12-05

源码入口为 `internal/pkg/workorchruntimecontract/runtime_candidate_parameter_cardinality.go`、Orchestrator 与 LLM 组件 `readme.md`。

## 参数合同

每个 operation 的 provider 参数名唯一；必需参数恰好一次，可选参数至多一次。跨 operation 同名合法。基数声明从同一个 wire rule 的 ProviderParameterNames、RequiredProviderParameterNames 生成，strict decoder 继续拒绝重复。

新请求使用 operations-render/parameter-cardinality/v3。闭合参数集合用 Draft2020-12 的 contains/minContains/maxContains 表达按名计数，maxItems 是真实可选名数；uniqueItems 无法替代按名约束。动态参数保持 sealed 前缀与原容量，v3 修正前缀 regex 的过度转义；任意动态名称唯一仍由本地 decoder 判定。是否真正启用服务端 strict 必须由 provider 事实证明，不能从请求 schema 推断。

File adapter 的 file/edit 仅一对 oldText/newText。多处变更从完整当前原文整合为连续片段，保留中间未改文本。不能重复参数模拟 edits[]、选择 first/last-wins、分裂 required slot 或切换未授予的 capability。Core 只处理纯 typed 结构，不解释文本编辑或项目领域。

## 完整诊断事实

runtime-candidate-parameter-cardinality/v1 保存原始 document bytes/SHA256、operationCount、全部操作的 exact wire rule identity、操作 scope hash、parameterCount、全部参数名/type/原位置索引，以及单次出现值的 hash。索引完整、不重叠；操作与名称顺序确定。值 hash 按既有 executable DTO 规范化计算，不修改或替代原始输出；原始 bytes 由原受限 owner 存储保留。

只对完整可识别的已声明参数建立事实。未知字段/类型、额外 null 值字段、非法或缺失 selector、缺 required 参数/slot、重复 slot、动态参数、重复的 variant discriminator、JSON object 重复 key 或超界，均不能获得部分事实。既有首错位置、类别和原诊断保持；收集失败不将失败改为 unknown。

## 生产与消费

SM-3 唯一决定是否 correctable_once。objective=consolidate_parameter_entries，witness dimension=parameter_cardinality，路径为整个 operations；只使用原既有 attempt1 和 allocation。不能因可结构修订就授予额外预算、执行或验收 credit。

必须重发完整文档，保持 operation 数量/顺序、slot/kind/variant、targets/bindings、所有参数集合和所有单次值。只允许重复 name 的值必要重写；不能添加/删除参数或扩大权限。后继完整经过 strict decoder、manifest、owner conformance/feasibility、preimage 与 sealed dispatch，所有操作全部接纳前无局部 effect。该 witness 不证明模型保留全部意图，更不证明语义充分或资源 readiness；真实效果与普通 validation 仍独立判定。

fact 进入 diagnostic/witness/observation/correction/session hash 和 raw clone。消费者核验原首错、完整 fact 与精确 manifest；fresh-load 从原持久失败重导合法修订。CAS 前失败、CAS 后丢响应、重复与重启不创建新 lineage。attempt1 再失败按 candidate_retry_exhausted 终止，无 attempt2。

## 渲染身份与状态机

同一 authority/manifest 的既有 session 决定 renderer；空引用及 v2 按原版本重放，不因部署升级。fresh 使用 v3，引用进入 ExpectedDocument hash 与实际 provider cache scope；attempt0/1 的 C0–C3、wire/schema 和 stable prefix 相同，修订只出现在 C4。C4 带结构事实及值 hash，不混入原 provider 值/Cause。

SM-1 不变；SM-2 的 focus/原准则/credit 不变；SM-3 增加纯诊断和封存修订分支；SM-4 沿原会话恢复、预算与交付。无新状态机、owner、Topic、跨 owner repository 或服务 facade。
