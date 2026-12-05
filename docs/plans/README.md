# 当前规划与现状基线

Status: local-plan-index

Type: implementation-plan-index

Last Verified: 2026-12-05

- **当前现状与遗留项归档（重构评估基线）**：[WorkOrch 当前现状与遗留项基线（2026-12-05）](current-status-and-remaining-items-20261205.md)（基于 `HEAD = f7e63437` 实测代码分布、已落地能力、`run-014` 实盘与未提交 `make ci` 收口改动及分级遗留项整理；用于重评架构与制定重构方案）。
- **架构重构候选草案（v2.1 评审修订版）**：[WorkOrch 架构与逻辑简化详细设计说明书（v2.1）](../workorch_architecture_simplification_design.md)（已完成对照实仓源码与红线基线的深审修订，修正了 `ReadView` 修宪边界、`input_semantics`/`run.replacement`/`draining-retired` 协议归属、`.workorch-data/system/` 9 类数据迁移、`DependencySnapshotPool` 切片化及量级预期）。

既往 2026 年 10–11 月期间的阶段性闭环收口计划与历史 dated 验证记录已统一清理。本目录仅维护本地开发安排与评估基线，不构成 Runtime 权威，也不替代 Core、组件 README 或 typed 合同。
