# Semantic request contract repair v1

Status: normative

Type: core-contract

Last Verified: 2026-12-05

当前实现入口：`RuntimeSemanticRequestRepairProof`、Orchestrator 私有 `SemanticRequestRepairPrepared/Resolved` 事件及 Decision 的 `/decision/definition-clarification/runtime/repair-request-contract` 合同。

## 请求编译

工作 proof batch 的 `semantic-render/owner-work-vocabulary/v2` 单独进入 ExpectedDocument 身份。旧空扩展的 hash 和历史读取保持；已有 request 不升级重渲染。只为新请求生成 v2。

Profile `targetSelectorRef` 只标识工作范围观察。proposal 的 selector 来自同 owner、operation、variant、target policy 的能力目录。现有目标必须显式落在已观察范围，prospective 目标服从原 all-of 约束、排除集合和每轮上限。`requiredEffectScopes` 是 owner-derived 内部值，不属于 provider JSON。

schema 与物理提交前使用相同纯交集门禁。不可表达的请求记为技术合同错误，不要求用户补充 Definition；该门禁不证明自然语言需求已完整，也不授可行性、执行或验收 credit。

## 精确恢复范围

只覆盖已落盘、完整响应的 legacy 单 CWI implementation-work proof batch，且原 gap 为单一原来源的 semantic_ambiguity；purpose choice、一般信息不足、混合来源和当前 renderer 的真正歧义不适用。原完整响应须从受限 artifact owner 存储读取，逐字 hash、strict decode 和原 diagnostic/refs 对账，不能使用投影或诊断关键词推断。

当前实现还要求：原 round 尚未绑定/执行；没有 active effect、termination、repair directive、先前普通 governance resolution 或未结算 provider；原 startup、Definition、current owner catalog、request/batch/prefix/authority 均精确；预算与 proof batch/history 上限仍允许后续独立请求。reserved、unknown、耗尽、漂移或缺失均不解锁。该路径不支持任意历史请求迁移。

SM-2 先 CAS 封存原证明意图。Decision 只接受 Orchestrator 的 concrete typed command，验证实际原 ticket/opening binding、创建通知和生命周期；resolution 与 ticket 的分开持久化切点只能续同一 resolution。该 resolution 不进入普通 evidence credit。

原 Run wait 必须先由 Run owner 确认。Decision 的精确回执返回后，同一个 Orchestrator CAS 退休 SM-3 原 generation/request session、保留原完整 proof/resolution 和工作 reservation，并封存 SM-4 精确 continuation lease。Goal/DoD、startup、全部已执行 effect/receipt、evidence/coverage 和已耗预算均保留。恢复不调用 provider 或 capability；随后普通 drive 使用新逻辑请求独立判断，不能依据修复回执认定 Definition 完整。

SM-4 从持久记录向 Run 交付原 clarification fence 的 continuation，Run 独占 SM-1 状态转换。重启、Decision 丢响应、CAS 前失败、CAS 后丢响应及重复回执都只续原身份；后续普通治理与当前 blocker 优先。fresh-load 重新反查 pending/history 的 batch、原 session、工作 reservation 与 Definition 来源。

## 验证边界

对应回归为 `runtime_semantic_work_wire_test.go`、`runtime_semantic_prompt_test.go`、两层 `semantic_request_repair_test.go` 和既有真实 File 两轮 driver/process recovery 测试。纯离线归档证明只确认 source 适用，不代表已修改部署状态。生产部署、真实十分钟 fullflow、项目交付和终态 ACK 须另行实测。
