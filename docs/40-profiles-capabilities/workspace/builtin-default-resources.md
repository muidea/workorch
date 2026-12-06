# Built-In Workspace Default Resources

Status: normative

Type: profile-capability

Last Verified: 2026-12-05

## Purpose

本文定义内置 Workspace Template 与 Soul 资源的 inventory、embedded layout、owner ensure 和 activation boundary。
二者共同属于 startup default seeding contract，但正式状态仍分别由 Workspace/Template owner 与 Soul owner 管理。

## Exact Inventory

`internal/pkg/workorchdefaults/defaults` 当前包含：

- 6 templates：`generic-governed`, `weather-query`, `software-dev`, `code-review`, `doc-generator`, `data-analysis`；
- 每个 template 对应 `planning|execution|decision|approval|validation|artifact` 六个 Soul，共 36 个；
- template `defaultSoulId` 等于其 execution-role binding。

Inventory 是当前 exact baseline，不是最低数量。新增/删除资源必须同步 defaults tests、owner ensure 和本文。

## Embedded Layout

```text
internal/pkg/workorchdefaults/defaults/
  templates.json
  souls.json
  souls/<template>/<role>.md
  mcp_servers.json
  mcp_capabilities.json
```

`souls.json` 保存 metadata 与 required `soulMDRef`；default JSON 禁止 inline `soulMD`。Ref 必须是
`souls/<template>/<role>.md` 下的 relative path，无 traversal/empty segment，目标存在且内容非空。Loader 返回
owner-neutral management DTO，不写 repository。

## Current Built-In Ownership

内置 Workspace Template 由当前 binary 的 embedded declaration 提供，Workspace owner 启动时校验、读取时直接解析；
不创建或升级持久 catalog 副本。同 ID 历史持久行不能覆盖当前内置声明，原 bytes 留存；自定义 Template 仍由 repository 管理。
内置 ID 的普通编辑不能覆盖系统声明，需要独立配置时使用自定义 Template。

Soul owner 保留独立资源存储。启动时幂等创建缺失默认项，将 `builtin_seed` 来源的项同步为当前内嵌内容；
自定义来源的 Soul 保留。System 仅通过 typed EventHub command 协调，不读写其它 owner repository。
MCP defaults 沿用 MCP Registry owner 的独立合同，不由 Template/Soul 提供升级框架。

不维护历史指纹、升级登记表、版本选择或 builtin-defaults preview/upgrade API。内置内容升级不是业务规格变更，
不要求清空数据或另建 Workspace。Template 的默认声明不作为需要人工同步的项目配置文件持久化。

## Automatic Configuration Loading

新 Start/Restart 使用当前部署的 Template、Profile、Soul 和内部处理实现；原候选、人工确认、Goal/DoD、
权限、预算及历史 Run/Result 保持不变。

- 已确认创作复用原 exact eligible admission 与原业务来源；当前执行声明在 detached 视图中编译，不改写历史确认。
  原始 TemplateSnapshot 用于区分继承字段与项目覆盖，不是固定旧实现的版本选择器。
  继承默认跟随当前声明，退役默认字段不先按当前 schema 拒绝；显式项目覆盖仍须满足当前合同。
- 执行预算作为原授权整体保留；不能由新默认增加、替换或删除。原 Goal/DoD、目录和来源必须与正式封存一致。
  当前有效配置或证明方法不满足原准则时，报告具体原因，不以历史整体 hash 不同作为原因。
- `WorkspaceConfigurationHash` 是同一次 owner 事务的完整配置前像，包含独立存储的 Soul 绑定与当前默认模型选择。
  STEP04 的 `AuthoringConfigurationHash` 绑定本次观察，不是历史确认配置。归档同时保存完整 ExecutionInputs，
  hash 命中不能替代完整内容核对。完成确认后的幂等重放不要求恢复旧默认值。
- 首次确认／准入尚未完成时，原 journal、资源、Goal/DoD 正式行及配置前像继续约束同一事务；
  新内置声明不会替换这份原审查快照。单次已封存准备、请求或操作使用其原选择输入，重复与恢复不能混合两次观察。
- Soul 在新 bootstrap 编译时由 Soul owner 提供当前绑定的内容及身份。Run 内部已封存请求与已执行操作保持原来源；
  后续合法事务按当前组件合同编译，不在已发出操作中途热换规则，不回填旧证据或更改终态。
- 新执行是明确的用户 intent。升级不会创建继任 Run、复活 failed 或自动授予 acceptance credit。

影响范围为 Workspace pre-SM-1 准入、准备与执行输入编译；SM-1 lifecycle、SM-2 authority、SM-3 dispatch 和
SM-4 delivery 的 ownership/transition 不变。原候选来源、当前执行配置和具体 Run 封存来源须分别展示，
不能用当前 catalog 内容补写历史记录，也不能把“部署成功”当作“已有 Run 已采用新输入”的证明。

## Template And Soul Contract

Template 可以声明 starter Goal/DoD、default Soul/role binding、context/evidence/capability policy 与 execution constraint。
这些字段是 admission/bootstrap declaration，不能选择 SM-2 state、seal dispatch 或写 evidence。

`contextHints.profileContracts` 只允许当前 typed Profile decoder 消费的字段与精确类型，不保留看似政策却未被消费的
扩展。软件开发模板的隔离提示、受限前台执行、禁止 detached 验证与清理要求放在实际进入 activation 的
`contextHints.validationPolicies[].notes`；`validationScratchRequired=true` 与 bounded safety 声明保持不变。
不再声明未被 Runtime 消费的 `validationEnvironmentPolicy`。notes 是声明性 guidance，不创造隔离保证或执行权限；
实际进程、超时、effect、scratch 和清理仍由 sealed operation 与 capability owner 合同约束。原 Goal/DoD、required CWI、
proof requirements 和验收依赖不因该表示调整而改变；旧模板/Run 归档不回填，也不提供旧字段 fallback。

Soul exposes owner metadata and full `soulMd` guidance；它可以约束 Skill/MCP/capability reference 与模型行为，但不能
授予 owner catalog 中不存在的 operation、绕过 governance、选择 Runtime action 或接受 evidence。API/projection exposes
`soulMd`；`soulMDRef` 只是 embedded implementation detail，Template stores Soul ID/binding 而不是 path。

Fresh Start/Restart 在合法执行事务中解析当前 Template/Soul 声明并封存本次实际来源；单次已封存事务恢复保持原输入，
不在恢复时改写原操作或证据。Active guidance 不得要求 StagePacket、NextAction、graph authority 或其它 forbidden provider schema。

## Verification

- `go test ./internal/pkg/workorchdefaults -count=1`；
- `go test ./internal/modules/blocks/catalog/... ./internal/modules/kernel/workspace/... -count=1`；
- `make verify-workspace-template-soul`；
- `make verify-runtime-profile-software-dev`。

验证覆盖 exact inventory、ID/path/role 一致、non-empty body、path traversal、inline-body rejection、owner ensure idempotency、
binding validity 与 forbidden authority vocabulary。
当前加载回归覆盖内置 Template 直接读取、Soul 同步与自定义来源保留、当前配置编译及预算保持、
首次执行正常补写默认模型后再次准入、STEP04 当前配置观察、准备完成归档重放、已完成确认在 file repo 重开后零写重放、
旧继承字段退出与显式未知覆盖拒绝，以及 Goal/DoD／目录／执行输入篡改的负例。
`TestSoftwareDevRestartCompilesReviewedDefaultForFullSizeDefinition` 通过正常 HTTP authoring 与生产 restart compiler，
核对完整定义的 40 个 CWI／38 个 proof requirements；默认模型已补写后两次编译仍保持原 StartupInputHash 与来源，
不新增 provider 调用。该测试未消费首次准备门禁，显式执行仍被拒绝且 Run 数为 0；不表示 fullflow 或 live 运行成功。

## Related Contracts

- [Soul Routing](soul-routing.md)
- [Workspace Setup Draft](setup-draft-session.md)
- [Profiles And Capabilities](../overview.md)
