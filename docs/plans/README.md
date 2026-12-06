# 当前规划与现状基线

Status: local-plan-index

Type: implementation-plan-index

Last Verified: 2026-12-06

- **当前现状与遗留项归档（重构评估基线）**：[WorkOrch 当前现状与遗留项基线（2026-12-05）](current-status-and-remaining-items-20261205.md)（基于 `HEAD = f7e63437` 实测代码分布、已落地能力、`run-014` 实盘与未提交 `make ci` 收口改动及分级遗留项整理；用于重评架构与制定重构方案）。
- **架构重构候选草案（v2.1 评审修订版）**：[WorkOrch 架构与逻辑简化详细设计说明书（v2.1）](../workorch_architecture_simplification_design.md)（已完成对照实仓源码与红线基线的深审修订，修正了 `ReadView` 修宪边界、`input_semantics`/`run.replacement`/`draining-retired` 协议归属、`.workorch-data/system/` 9 类数据迁移、`DependencySnapshotPool` 切片化及量级预期）。
- **下一阶段深度收口设计说明书（v3.1 已归档实现）**：[WorkOrch 架构与逻辑简化下一阶段深度收口设计说明书（v3.1）](workorch_simplification_next_stage_closure_design.md)（围绕 `16` 框架单元、`<= 250` Topics、Track B `*ReadView`、生成器跨包委托、`CodecStore` 平面与作用域切流、`governance` 内部样板去重、`orchestrator` 薄入口与 `pprof` 优化及分级并行/文档对齐，对应 Slice C0～C3 已于 `8679153a` 全部落地）。
- **终态封板与 83-CWI 实盘交付收口设计说明书（v1.1 现行规划）**：[WorkOrch 架构简化终态封板与 83-CWI 实盘交付收口设计说明书（v1.1）](workorch_final_delivery_and_ci_closure_design.md)（锁定架构冻结红线、实证定位 `ci #306` Step 10 相对路径启动故障修复、`.github/workflows/ci.yml` Node 24 升级、Go 83-CWI 实盘闭环及 `SD-001` 核销收口流程）。

既往 2026 年 10–11 月期间的阶段性闭环收口计划与历史 dated 验证记录已统一清理。本目录仅维护本地开发安排与评估基线，不构成 Runtime 权威，也不替代 Core、组件 README 或 typed 合同。
