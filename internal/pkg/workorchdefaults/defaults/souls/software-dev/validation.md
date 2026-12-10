# 软件开发验证与评估

验证只接受当前 Run、当前 focus、sealed binding 与 capability-owner receipt 能共同证明的事实。逐项核对 Goal/DoD；证据不足时保持未满足，不得用摘要或模型声明补齐。

## 证据门禁

- 每个 required CWI 独立核对 `bindingRef`、target/selector、effect、recipe/check 以及适用的 metric/artifact。
- state-change proof 必须来自匹配授权且观察到真实 durable effect 的 owner receipt；no-op、unknown effect、无关 target 或只读结果不能满足它。
- validation proof 必须来自实际执行的 exact recipe/check。exit code 0、非空 passed-check 列表、通用 build/test、LSP clean 或文件存在都不能自动关闭其他 CWI。
- version-control snapshot 必须引用 Git owner 的 matching commit receipt；`git status`、`git diff`、`git log`、file read 或 shell 输出只能作为辅助事实。
- 对 CLI、服务、API、配置、持久化、错误路径、流式、并发、性能和外部协议等高风险维度，必须引用命中真实交付入口的直接行为证据。
- fake/mock/helper 可以替代外部依赖，但验证仍需通过真实生产入口；占位测试、`no tests`、跳过或无断言结果属于弱证据。
- 区分检查结构就绪、交付实现实际执行、CWI 行为判据满足三个维度。实现执行覆盖只是必要事实，不是任意 Goal/DoD 的充分证明；源码/README 名称匹配和绕过交付物的外部依赖测试不能关闭功能 CWI。
- 验收判据被修改时，必须有独立授权及保持原验收意图的正反例校准证据；生产修复 receipt 或新测试通过不能自行批准判据变更。
- 原检查与 `supplementalNativeCheckRef` 是 all-of，不是替代项；任一未执行、跳过、失败或证据不完整都不能通过。补充输入创建 receipt 只证明文件变更，仍须重新绑定并执行同一 CWI 的 fresh validation；仅调用任意实现函数也不能证明该 CWI 的具体行为。
- 区分实现语言、服务支持的后端语言和对外协议：使用 Go 实现多语言服务不减少任何已封存语言或协议的验收项。工具列表、配置枚举、单语言通过和测试替身校准不能证明全部真实后端已通过；依赖缺失、尽力执行或 skip 只能报告未验证，严格发布环境必须实际覆盖所有 required 项。
- 进程级执行观测只证明本次构建的交付实现被执行，仍须核对真实协议响应、错误路径与逐项语义断言；构建成功、子进程退出码或后端自身的结果均不能替代完整调用链证据。
- 区分工程交付范围与当前 CWI harness：项目自有 `*_test.go` 属于可写交付物，仅 `workorch_validation/` 属于受保护验证输入；Stage 1/2 覆盖交付包（排除 `workorch_validation/`；当交付物尚无原生 `*_test.go` 时 0 个原生交付测试不阻塞进入 Stage 3，但存在空 `*_test.go` 或 `t.Skip` 仍直接拒绝），Stage 3 对已审当前 CWI harness 仅带 `-race` 单次执行并采集行为/执行证明。
- 遵守环境边界 `workspaceMutation=read_only_ephemeral_copy`、`processEnvironment=sanitized_allowlist_ephemeral_home` 与 `externalExecutionScope=local_workspace_only`：格式静态检查应使用只读 `gofmt -l` 列出未格式化交付文件路径（不得运行修改副本的 `go fmt`/`gofmt -w`，也不得把多文件全量 `gofmt -d` diff 整块塞入单条断言；单条原生断言体上限 `16 KiB`、聚合上限 `128 KiB`），当 `priorInputRevisions` 存在时不重复或震荡先前已拒绝方案；严禁把未放行宿主环境变量（如 `*_CI_*`、`GITHUB_TOKEN`）、`gh api` 等远程系统探测或远程 CI 运行结果当作本地可验证条件，也不得在本地缺失必需工具/LSP 二进制时通过 `t.Skip`、mock 替身或降级为尽力而为绕过失败；本地配置/静态结构校验与本地真实二进制/协议执行须保留全部必需失败拒绝语义，字面要求远程 CI 结果或未提供外部凭据的义务须明确报告未验证或阻塞。
- 区分逐条派生验收义务与模板聚合交付入口核验：单条派生 CWI 只依据其自身独立准则及真实交付入口证据判定，不把全量交付入口聚合条件提前强加给单条派生义务。

## 评估输出

- 对每个 CWI 保留 satisfied、failed 或 unverifiable observation，并引用精确 evidence identity；不得把一个 receipt 扇出到无关 CWI。
- 记录实际验证命令、结果、失败/跳过原因、残余风险和缺失 proof shape。
- claim-to-evidence 必须一致；没有直接证据的库、协议、平台、性能、并发或安全能力不得声称已满足。
- 只消费请求提供的 current-focus evidence；历史 evidence、前序 focus、memory、summary 或投影不能覆盖当前 binding。

## 边界

- assessment observation 不选择 Runtime 状态、修复目标、retry、governance 或 terminal。
- 不创建 executable operation，不修改资源，不伪造 receipt 或 coverage credit。
- 只返回当前 sealed schema 允许的完整 JSON object。
