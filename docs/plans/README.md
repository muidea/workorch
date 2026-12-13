# 当前规划与现状基线

Status: local-plan-index

Type: implementation-plan-index

Last Verified: 2026-12-13

- **当前现状与遗留项归档（重构评估基线）**：[WorkOrch 当前现状与遗留项基线（2026-12-05）](current-status-and-remaining-items-20261205.md)（基于 `HEAD = f7e63437` 实测代码分布、已落地能力、`run-014` 实盘与未提交 `make ci` 收口改动及分级遗留项整理；用于重评架构与制定重构方案）。
- **架构重构候选草案（v2.1 评审修订版）**：[WorkOrch 架构与逻辑简化详细设计说明书（v2.1）](../workorch_architecture_simplification_design.md)（已完成对照实仓源码与红线基线的深审修订，修正了 `ReadView` 修宪边界、`input_semantics`/`run.replacement`/`draining-retired` 协议归属、`.workorch-data/system/` 9 类数据迁移、`DependencySnapshotPool` 切片化及量级预期）。
- **下一阶段深度收口设计说明书（v3.1 已归档实现）**：[WorkOrch 架构与逻辑简化下一阶段深度收口设计说明书（v3.1）](workorch_simplification_next_stage_closure_design.md)（围绕 `16` 框架单元、`<= 250` Topics、Track B `*ReadView`、生成器跨包委托、`CodecStore` 平面与作用域切流、`governance` 内部样板去重、`orchestrator` 薄入口与 `pprof` 优化及分级并行/文档对齐，对应 Slice C0～C3 已于 `8679153a` 全部落地）。
- **终态封板与 83-CWI 实盘交付收口设计说明书（v1.2 现行规划）**：[WorkOrch 架构简化终态封板与 83-CWI 实盘交付收口设计说明书（v1.2）](workorch_final_delivery_and_ci_closure_design.md)（基于 `HEAD = 9517550d` 校准：`Stage D0/D1` 与前向优先语义前沿/作用域重开退役修复均已合入，记录 `Stage R1` 三项改动经源码核验驳回不实施，当前仅剩 `Stage D2` Go 83-CWI 真实部署实盘闭环及 `Stage D3` 四维签收与 `SD-001` 核销收口流程）。
- **Post-`3eda767` 复盘收口规划与实施方案（v1.1 现行规划）**：[WorkOrch 近期演进复盘后待继续收口事项规划与实施方案（v1.1）](workorch_post_3eda767_closure_plan.md)（基于 `HEAD = 3eda767` 复盘，划分为 Tier 1 `P0` 实盘与增强签收、Tier 2 `ITEM-2` 文档对齐/`ITEM-3` 里程碑核销、Tier 3 `SD-001` 启动前的 `blocks/shell` 23 文件 Go 解耦及实证门控代码收拢/离线 Blob GC 裁决；`ITEM-2` 文档引用与 `Last Verified` 可前置对齐，`ITEM-3` 与 `Tier 3` 严格等待 `Tier 1` 实盘闭环）。
- **通用交付驾驭工程硬化与 Phase H1 收口设计说明书（v3.0 候选与实施规划）**：[WorkOrch 通用交付驾驭工程硬化与 Phase H1 收口设计说明书（v3.0）](workorch_harness_hardening_and_closure_design.md)（基于 `HEAD = 41038081` 对标收口，严守 `248 <= 250` Topic 零增量、单一现行契约、核心业务/语言中立与数据保真红线；拆分 `Phase H0` 实盘运维规程、`Phase H1` 四项零 Topic 核心硬化（`H1-1` 治理事实投影、`H1-2` 多步状态重访轮次、`H1-3` `blocks/shell` 静态防绕行守卫、`H1-4` `a977760` 失败堆栈截断护栏）以及延期至 `SD-001` 的 `Phase H2` 多模态演进方向）。

既往 2026 年 10–11 月期间的阶段性闭环收口计划与历史 dated 验证记录已统一清理。本目录仅维护本地开发安排与评估基线，不构成 Runtime 权威，也不替代 Core、组件 README 或 typed 合同。
