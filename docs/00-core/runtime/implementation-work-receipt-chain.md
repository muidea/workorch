# Implementation work receipt chain v1

Status: normative

Type: core-contract

Last Verified: 2026-12-05

本合同是 working binding 的技术回执解释版本，不修改 Profile 或人工封存 Goal/DoD，不新增 owner、操作权限、工作轮次或预算。生产入口为 Orchestrator 私有 working binding seal 与 OperationReceiptObserved。

新 binding 封存 ReceiptProtocolRef=runtime-implementation-work/receipt-chain/v1，字段进入原 binding、round 与 dispatch 身份。空值保留旧单份回执语义和既有 hash；未知版本拒绝。旧绑定不原位升级，已交付失败不因新版部署重开。

SM-2 从原 sealed candidate operation 顺序读取前驱，逐一反查 exact Workspace/Run/round/dispatch、operation hash、execution key/fence、原 owner receipt hash、owner admissibility catalog、已提交 accepted working evidence 及治理 grant/hop。前驱必须全部存在，不能从任意历史 receipts 或投影拼链。起点为原 catalog observation 的完整 owner/domain/subject/revision dependency，每次变化的 BeforeRevision 须等于当前已证明 revision，AfterRevision 非空且不是重复或循环；每个 working receipt 至少贡献一条相交的真实变化。与 dependency 相交的重复/分叉/断链均拒绝。游标仅是本次纯反证局部值，不进入持久化、不导出成功凭据。

SM-3/SM-2 在同一 aggregate CAS 保存原 receipt、物理预算、execution、无终验 credit 的 working effect 和资源失效。批未齐全时保留 sealed dispatch 和工作 authority；完整 collective set 齐全并通过原全部 join 才允许结轮。批中 effect ledger 按既有 ID 顺序排列，不清洗、去重或改写原始事实。顺序只负责存储规范，实际 chronology 来自 sealed operation 与 receipt chain。

fresh-load 对部分 accepted working effects 和完整 collective set 重做同一原来源反证；失败 disposition 也按原版本和原 receipt 反查。SM-4 仍从持久 aggregate 幂等恢复；迟到/重复 receipt、原 key/fence、unknown consumption 和预算不退款的合同不变。SM-1 不新增迁移。

File 专用语义只在能力 owner 和测试 fixture；Core 只消费 typed resource-change 与原工作绑定。工作 effect 不满足 CWI、普通 validation、全项目完成或终态成功。
