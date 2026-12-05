# WorkOrch Runtime Request And Cache Contract

Status: normative

Type: core-contract-index

Last Verified: 2026-09-01

## Purpose

本文件是 LLM request、完整文档、context integrity 与 cache stability 的稳定入口。下列 focused contracts
同时生效；本页不复制字段级正文。

## Contract Set

| Topic | Contract | Scope |
| --- | --- | --- |
| request transaction | [Runtime Request Provider Contract](runtime-request-provider-contract.md) | `DocumentKind`、provider ceiling、ExpectedDocument、whole-document recovery、audit 与 context integrity |
| cache organization | [Runtime Cache Partitioning](runtime-cache-partitioning.md) | C0～C5、stable prefix、canonical rendering 与 adapter cache boundary |
| assembly flow | [Context Assembly Flow](runtime-request-context-assembly.md) | typed context 如何从 persisted facts 和 sealed authority 组装 |
| input applicability | [LLM Input Applicability](llm-input-applicability.md) | 各阶段最小完整输入、必需/条件适用/排除、精确复用及验收边界 |
| Definition partition | [Definition Context Strategy](definition-convergence/context-strategy.md) | exact C1 partition、C5 expansion 与大 Definition 预算 |

## Global Invariants

- `DocumentKind` 必须显式为 `semantic_plan | operations`；两类字段互斥，但复用同一 request session、完整文档恢复、cache plan 与 audit。
- provider-facing token 值只有 LLM owner 的 sealed `ProviderCeiling` 一个权威；submission 前任何不一致均零 physical call。
- attempt 0 与 same-contract attempt 1 复用同一 C0～C3、authority transaction、manifest 与 `stablePrefixHash`。
- operations C3 的 output contract 必须携带从 sealed manifest 纯编译的 exact `wireContractHash`、canonical
  wire layout、per-slot rules 与适用 operation/selected-variant `valueRules`。operations 与 parameter-entry 均为 array wire；
  auxiliary-only layout 只展示一个非强制 shape example，不能把所有可选 operation 提升为 required。attempt 1/restart 只能重算同一 hash；wire 规则漂移属于请求身份缺陷，不是
  provider correction input，且不得通过改写 C4 绕过。
- operations attempt 1 的 C4 必须携带 attempt 0 persisted directive 的 provider-safe detached correction input：manifest、
  objectives 与 concrete schema/parameter-entry/owner-constraint/operation-set/semantic witness；failure 与该 input 的 normalized
  identity 进入 correction/request-session hash，persisted `Disposition`/`TerminalCode` 不跨 owner。LLM 只渲染该 detached fact，
  不能重新选择 alternative。缺失、漂移或无法由相同 manifest 重验的 witness 在 physical provider call 前 fail-closed。
- incomplete、empty、invalid framing（含 non-JSON、scalar/array、multiple roots、trailing bytes）没有 candidate document，
  因此不进入 C4、不创建 attempt，也不进入 cache-visible correction identity；仅 request-session sequence 与恢复结果变化。
- rule-selected operation field schema correction 的 C4 lineage 必须包含 strict decoder 选中的 exact
  `RuntimeCandidateWireRuleIdentity`（wire contract hash、operation index、required ref/canonical kind、variant），并进入
  request-session correction hash。它只在 C4 证明该 field rule 的来源，不改变 C0～C3；LLM 不得从 `Actual` 或单 operation
  manifest 猜测规则。
- `operation_value_rule` correction 的 C4 只携带 C3 已声明的 exact rule ref、parameter path、closed
  `actual_shape -> required_shape` 与 objective；不得携带 rejected/corrected raw value。attempt 1 保持 C0～C3、manifest、wire
  contract 与 `stablePrefixHash` 不变，并且只可修改规则点名参数；selected variant 或其它 execution-semantic 字段漂移必须在
  physical call/owner I/O 前 fail-closed。JSON Schema 仅可做 unary rule 的 transport acceleration，local manifest evaluator 才是
  字节范围和跨参数关系的最终权威。
- `owner_candidate_constraint` correction 的 C3 authority 保留 manifest-declared `candidateConstraints`；C4 只携带 exact
  constraint ref、parameter path、closed `actual_shape`/`required_shape`、bounded target observation 与 objective，不得携带 rejected
  parameter、owner parser text 或普通 feasibility diagnostic。attempt 1 仍复用同一 C0～C3 与 `stablePrefixHash`；静态 required
  shape 只能由 capability owner 的后继 typed conformance result 证明，target applicability 则只能由后继 typed feasibility 对
  current target/revision 的 observation 证明。两类结果都不授权 LLM 改写 C0～C3 或自行判断 owner constraint。
  C3 declaration 是 operation-level 与 variant-level constraints 的归一并集；具体 candidate 只适用 operation-level
  加 selected-variant constraints。无 variant 的 operation 不得漏投影其约束或生成占位 variant。
- required field missing/empty 的 schema witness 使用 `field_absent -> field_present`；required field 为 `null` 或错误 JSON type
  时，C4 必须携带 strict decoder 的 exact rejected type、同 path 与 expected schema rule，并使用
  `<actual_type> -> field_present`。两者都只要求重写完整 document，不改变 C0～C3、wire contract、stable-prefix hash 或
  candidate attempt budget，也不授权 decoder/LLM owner 修复原文。
- C0～C2 是连续稳定前缀；C3～C5 是 current/volatile tail。意外 stable-prefix 漂移属于 rendering defect。
- exact Goal/DoD partition、current authority 与 P0～P4 integrity 优先于 cache hit；缺失保护字段必须 fail-closed。
- 原始 provider prompt/body/stream 与诊断按所属 owner 的受限存储及显式 typed 载荷边界保全，不默认展开到 aggregate
  或后续 provider request。配置凭据、无关 endpoint/config 不进入通用上下文；当前阶段确需的业务原文按完整合同
  传递，不以“未脱敏”为由改写原文，也不以保真为由绕过读取权限或扩大输入范围。
- LLM owner result 只允许 `Stale | Feedback | DocumentOutcome` 三者恰好一个；physical response mode 只允许
  `streaming | non_streaming`，旧 `streaming` 布尔值只能由该 owner fact 派生，不能成为第二份事实。
- provider physical call的allocation/usage/unknown consumption遵守
  [Execution Budget](runtime/execution-budget.md)；cache hit、whole-document recovery与candidate attempt不能互相借用预算。

## Ownership

Orchestrator 封存 expected-document、context identity、section hash 与 request-session facts；LLM block 解释已选
provider/model ceiling并执行 provider transaction；adapter 只映射 provider 私有 cache 字段。Application、Web、TUI、
profile 和 capability owner 均不得维护第二份 token ceiling、stable prefix 或 request authority。

具体实现落点见 [LLM Block implementation contract](../../internal/modules/blocks/llm/readme.md)，验证入口见
[Core Runtime Verification](runtime/verification.md)。


失败后输入重审复用 semantic proof-batch 请求。owner manifest 中的 failureInputReview 是来源合同；C3 只投影
exact subject 身份，完整 receipt-backed native assertion feedback 按原64KiB预算放在 C4，C0～C2保持稳定。
Shell 原生 frame 内 body 原文保全，超界/未知续行不得假称完整；完整受限 transcript 不等于每次 provider 全量展开。
同一冻结请求、纠正与恢复不重渲染，不用 hash 或不可解析引用替代适用正文。离线 bytes 与缓存前缀验证不证明
native token、费用、真实模型语义或 live 项目推进收益。
