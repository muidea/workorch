# 当前规划与现状基线

Status: local-plan-index

Type: implementation-plan-index

Last Verified: 2026-12-20

- **当前唯一现行清理与简化实施规划（v1.1 `active`）**：[WorkOrch 实盘验收通过后全仓代码清理与架构简化详细设计说明书（v1.1）](workorch_post_rt001_cleanup_and_simplification_design.md)（基于 `HEAD = 34ea86269`、`16` 框架单元、`249 <= 250` 活跃 EventHub Topic 与实盘验收闭环基线制定，分 `Phase S0 ~ S4` 收口文档刷新、零引用死代码与废弃入口壳、存储/缓存单轨化与 Git 批量读取、零生产写入旧仓储与旧 Step 展示面退役、`workorchd` 微型文件归并及 `blocks/shell` Go 工具链内聚化）。

既往已完成的过渡计划与历史现状快照已按 Git 历史追溯原则清理。本目录仅维护当前活跃开发计划，不构成 Runtime 权威，也不替代 Core、组件 README 或 typed 合同。
