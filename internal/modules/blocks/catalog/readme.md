# Catalog Registry & Memory Block

Status: active

Type: stateful-block-contract

Last Verified: 2026-12-06

## 功能范围与边界

`blocks/catalog` 将系统内四个静态/半静态知识与定义资源 owner 收口为单一状态化 Block：

1. **Soul 子域**：拥有 Soul definition（identity、monotonic revision、canonical content hash、source provenance、`SoulMD`、5 组 context allowlist）、有界 list、allowlist 校验与内置默认资源同步。
2. **Skill 子域**：拥有 Skill registry definition（`ID`、`Name`、`Version`、bounds、content hash provenance）、有界 list 及只读无过滤 preparation catalog 观察（`TopicObserveRegistryCatalog`）。
3. **MCP Registry 子域**：拥有受单聚合 CAS 保护的 `Server` / `Capability` 注册表（reference-only `EnvironmentRefs`）、有序 snapshot/selection 读取及内置默认资源同步；不持有 MCP 运行连接或执行能力。
4. **Memory 子域**：拥有 workspace-scoped `MemoryItem` CRUD/search、`MemoryRecallTrace` immutable once-create 审计与 `MemoryOwnerRepositories` 捆绑；发布 post-commit notification。

`blocks/catalog` 不拥有 SM-1~SM-4 状态机、capability execution/readiness、Run/Workspace authority 或 next action 选择。

## 组件交互及合同

| 交互方 | 方向 | typed EventHub 合同 | 调用/授权语义 |
| --- | --- | --- | --- |
| `application/workorchd` | Application → Catalog | Soul / Skill / MCPRegistry / Memory 写操作与 preparation catalog/inventory Track A 查询；展示型 get/list/search 通过 Track B `CatalogReadView`（`workorchdeps`） | exact source 鉴权；所有写操作严格同步且校验 `WorkspaceID` / 输入边界，`CatalogReadView` 返回 detached clone |
| `application/workorchd/startup-defaults` | Application startup → Catalog | `EnsureSoulDefaultsCommand/Result`、`EnsureMCPDefaultsCommand/Result` | 仅接受 exact `application/workorchd/startup-defaults` source |
| `blocks/mcp` | Capability → Catalog | `TopicMCPCommandGetServer`、`TopicMCPCommandReadRegistrySnapshot` | 仅读取 server 引用与一致性快照；secret 引用由执行块按边界解析 |
| `blocks/run` | Run → Catalog | `TopicMemoryRecallTraceCommandUpsert` | 仅接受 exact `blocks/run` source；create-once duplicate/conflict |
| `blocks/catalog` | Catalog → Consumers | `TopicMemoryCreated/Updated/Deleted/RecallRecorded` | post-commit 通知；repository 提交失败不发布 |

每个 topic 的 concrete command/result/notification 合同定义在 [`pkg/events`](pkg/events)，模型定义在 [`pkg/models`](pkg/models)，常量与写策略定义在 [`pkg/common`](pkg/common)。四个子域共享 [`owner.go`](biz/owner.go) 与 [`owner_lifecycle.go`](biz/owner_lifecycle.go) 的统一生命周期与 hub 订阅账本，内部保持隔离的子域 service（`soulService`、`skillService`、`mcpService`、`memoryService`）。

## 不变量与非职责

- `ModuleID` 为 `"blocks/catalog"`，通过 `workorchdeps.ResolveCatalogRepositories(ModuleID)` 获取统一 `CatalogRepositories`（`Souls`、`Skills`、`MCPRegistry`、`MemoryOwner`），对外不暴露 repository 或 service。
- 所有写 topic 均拒绝 Fire-and-forget `Post`（`result == nil` 时零变更），所有 returned model / slice / notification payload 均 detached deep clone。
- Soul/Skill/MCP 默认值 ensure 仅同步 `builtin_seed`，不覆盖定制 provenance 资源，也不改写已封存 Run 快照。
- Skill / Memory 准备期观察（`ObserveRegistryCatalog`、`ObservePreparationInventory`）在 owner 侧一次读锁内完成全量校验或整体 fail closed，不截断、不清洗、不授予 DoD credit。
- Memory recall trace 为 immutable create-once，重放同内容返回 duplicate，字段漂移返回 conflict；workspace 写操作通过 `BindRuntimeWorkspaceContext` + workspace lock 串行化。
- `BeginShutdown` 拒绝新变更并保留只读查询 / preparation 观察 / 已接纳 recall 交付 drain；`Quiesce` 等待真实 handler 退出；`Stop` 逆序checked退订后清理全部子域服务引用。
- Boundary fence：[`boundary_test.go`](boundary_test.go) 禁止 `kernel/orchestrator` 和 `blocks/llm` 直接引用 `SkillRepository` 或 `/skill/command/` 主题。

## 能力验收

| 能力/维度 | 可执行证据 | 覆盖结论 |
| --- | --- | --- |
| 模块身份、四子域装配与生命周期 | [`module_test.go`](module_test.go) (`TestModuleIdentityConfigureStartStopContract`)、[`module_lifecycle_test.go`](module_lifecycle_test.go) (`TestModuleStagedLifecycleRetainsOwnerAndErrorCause`)、[`biz/owner_lifecycle_test.go`](biz/owner_lifecycle_test.go) (`TestOwnerLifecyclePartialSubscriptionLedger`、`TestOwnerLifecycleWaitsForActualHandlerExit`) | 覆盖 |
| Soul CRUD、allowlist 校验与内置同步 | [`soul_module_test.go`](soul_module_test.go)、[`biz/soul_service_test.go`](biz/soul_service_test.go)、[`biz/soul_defaults_test.go`](biz/soul_defaults_test.go) (`TestStartupSynchronizesProgramOwnedSoulAfterReopen`)、[`biz/soul_owner_test.go`](biz/soul_owner_test.go) | 覆盖 |
| Skill CRUD、边界、catalog 观察与隔离 | [`skill_module_test.go`](skill_module_test.go)、[`boundary_test.go`](boundary_test.go) (`TestRuntimeCoreAndLLMDoNotReadSkillRegistryDirectly`)、[`biz/skill_preparation_catalog_test.go`](biz/skill_preparation_catalog_test.go)、[`biz/skill_service_test.go`](biz/skill_service_test.go) | 覆盖 |
| MCP Registry 单聚合 CAS、引用环境、快照与内置默认 | [`mcp_module_test.go`](mcp_module_test.go)、[`biz/mcp_service_test.go`](biz/mcp_service_test.go)、[`biz/mcp_defaults_test.go`](biz/mcp_defaults_test.go)、[`biz/mcp_preparation_snapshot_test.go`](biz/mcp_preparation_snapshot_test.go) | 覆盖 |
| Memory 作用域、向量检索与 trace 幂等 | [`memory_module_test.go`](memory_module_test.go)、[`biz/memory_service_test.go`](biz/memory_service_test.go)、[`biz/memory_preparation_inventory_test.go`](biz/memory_preparation_inventory_test.go) | 覆盖（Workspace purge 由 Workspace 目录原子移入 `.trash/` 统一收口） |
