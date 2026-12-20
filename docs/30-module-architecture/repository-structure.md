# WorkOrch Repository Structure

Status: normative

Type: module-architecture

Last Verified: 2026-12-20

## Baseline

WorkOrch 是单 `go.mod` 仓库。这里的 “Module/Block” 是 framework 运行单元分类，不是多个 Go module。

当前 16-unit baseline：1 Initiator、4 Modules、11 Blocks（4 个资源 Owner Block + 7 个能力 Block）。

```text
application/workorch/                    binary entry
internal/
  initiators/workorchruntime/            repository provider/factory (1 Initiator)
  modules/
    application/workorchd/               HTTP/SSE/bootstrap/startup-defaults/projection (1 Module)
    kernel/{orchestrator,governance,workspace}/                  (3 Kernel Modules; 4 Modules total)
    blocks/
      {run,result,catalog,eventstream}/                          (4 Resource Owner Blocks)
      {llm,file,git,shell,ssh,web,mcp}/                          (7 Capability Blocks; 11 Blocks total)
        shell/biz/toolchain/                                     (shared language-neutral toolchain contract)
        shell/biz/toolchain/golang/                              (isolated Go validation/AST/closure adapter)
    base/                              shared Base Biz; not a framework unit
  pkg/                                 shared values/contracts/infrastructure
  services/workorch/                   process CLI/TUI/session; not a framework unit
web/workorch-console/                  React console source
web/consoleassets/                     generated embedded assets
docs/                                  current normative documentation and plans (`docs/validation-reports/` excluded)
config/                                runtime configuration
scripts/                               verification and operational helpers
```

## Unit Roles

| Kind | Allowed role |
| --- | --- |
| Initiator | 创建 repository provider/factory；不导出 EventHub、Runtime policy 或 bootstrap |
| Module | 多 owner 协调或 application composition |
| Stateful Block | 单一或收口后的资源聚合 owner，内部拥有 model/repository/lifecycle |
| Capability Block | 执行 concrete typed operation，并返回事实结果 |
| Base Biz | 同 owner 内复用生命周期辅助，不是跨 owner facade |
| Process service | CLI/TUI/local-remote backend 和 agent session orchestration |

## Typical Unit Shape

```text
module.go
plugin.go
biz/
service/        optional protocol adapter
pkg/
  events/       owner-defined concrete EventHub command/result
  models/       owner-local model
  common/       owner-local constants
readme.md       component interaction and implementation contract
```

不是每个 unit 都必须有每个可选目录。owner unit 不导出供 sibling 直接调用的 service/repository facade。

## Stable Shared Packages

| Package group | Role |
| --- | --- |
| `workorchruntimecontract` | neutral Runtime bootstrap/state/candidate/dispatch/evidence/governance contracts |
| `workorchdefinitioncontract`, `workorchgovernancecontract` | typed Workspace/Template/Goal/DoD authoring and Memory/Skill governance contracts |
| `workorchprojectioncontract`, `workorchresultcontract` | read/output value contracts and detached-clone `*ReadView` interfaces |
| `workorchdeps`, `workorchmanagementcontract`, `workorchquerycontract`, `workorchport`, `workorchclient` | Hub-scoped view/repository resolution and protocol/client boundaries |
| `eventcontract`, `runtimeevent`, `workorcheventpayload`, `workorcheventrecordcontract` | typed event infrastructure/value contracts |
| `workorchconfig`, `workorchdefaults`, `workorchmanagedconfig`, `workorchruntimepolicy` | configuration/default/policy assembly |
| `repository`, `workorchrepo` | memory/file repository interfaces and implementations |
| `common`, `runtimepath`, `dialoglanguage`, `doditems`, `soulbinding` | shared value helpers |

Shared packages不能成为隐藏的状态 owner、service locator 或 map-based authority bridge。

## Generated And Runtime Data

- `web/consoleassets` 由 console build 生成并嵌入二进制。
- `.workorch-data`、`.workorch-workspaces`、`bin` 和 `node_modules` 不提交。
- 当前事实以本文件、组件 `readme.md` 和源码为准；历史结构通过 Git 查询，不在 `docs/` 复制维护。

## References

- [Architecture overview](architecture-overview.md)
- [Block boundaries](block-boundaries.md)
- [Component alignment](../01-overview/component-documentation-alignment.md)
- [Runtime contract](../00-core/runtime-stage-contract.md)
