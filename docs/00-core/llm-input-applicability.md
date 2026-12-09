# LLM Input Applicability

Status: normative

Type: core-contract

Last Verified: 2026-11-02

## 目标与适用范围

所有模型阶段采用当前任务所需的最小完整输入。完整事实保全、owner 内部确定性校验和 provider 正文是三个不同
边界；owner 持有某项事实，并不自动意味着模型每轮都需要读取该事实全文。动态内容可能连续不变，稳定内容也
不能因为可缓存就成为与任务无关的默认输入。

本合同固化后续开发与验收规则，不宣称现有全部路径已经实现；不新增上下文 owner、状态机、配置/版本选择、
累计工作轮数门禁、自动确认或恢复许可。现有 mandatory typed 字段及 integrity 在生产者、消费者、回归同步
调整前继续生效。本规则不能作为仅删 prompt 字段、绕过缺项检查或改写冻结请求的依据。

## 输入选择的责任与顺序

1. 所属 owner 以当前封存任务、阶段、manifest/binding、scope 与原始来源确定当前语义任务。
2. 对各闭合 typed 输入组，由代码计算必需、条件适用或不适用。条件必须来自正式合同与真实 owner 事实，
   不能来自文件名、业务关键词、模型自行选择、命中率目标或开发者临时 top-N 截断。
3. 必需/条件适用内容验证精确身份、scope、来源、freshness、完整集合和容量；条件未知不能冒充不适用。
4. LLM owner 只渲染适用范围的完整投影；不适用字段明确排除。适用正文支持同一冻结请求内可解析且精确相等的
   局部引用；展开后必须与原 typed 来源逐值一致。hash 不能代替模型确需理解的正文。
5. preflight 与 post-render integrity 使用同一确定性适用规则，同时检测必需字段丢失/改写与不适用内容混入。
   审计记录闭合字段组的用途、来源、范围与包含/排除理由，不将业务任意 JSON key 或原文复制到通用日志。
6. 封存实际输入及来源后，submission、same-contract correction、unknown settlement 和恢复按原 SM-3/SM-4 合同。
   新布局只用于合法 fresh 请求，不能重渲染或追溯改变旧 input、raw output、receipt 或终态事实。

代码可以将多个正式阶段映射到共享纯投影；共享 envelope、相同 CWI 或相同 owner 不能代替适用性判断。
通用选择由代码直接实现，不为每个 Profile 新增通用开关；领域内容及依赖由原 Profile/capability/项目上下文声明。
不要求模型输出机器可确定的身份、完整成员或适用性证书，不把纯编译结果当作 readiness/语义充分性。

## 输入组的处理规则

| 输入组 | 适用边界 | 完整性与排除边界 |
| --- | --- | --- |
| 原 Goal/DoD、来源判据 | 当前 Definition partition 和当前语义任务的原验收依据 | 维持当前 C1 exact member/来源合同，不摘要、不削弱 all-of，不为改善缓存擅自缩减封存规格 |
| 当前输出语法及规则 | 该阶段闭合输出、当前可选项和必要限制 | schema/instruction/compiler 同源；定值由代码派生，禁止要求模型重复猜测或用删 schema 代替布局优化 |
| 当前项目正文 | 实施、依赖理解、验证输入生成/审查或修复确需读取的 owner 范围 | owner 选定范围全文完整；无关范围不默认展开；必要依赖、不同前像和真实变化不能丢弃 |
| 本轮 intent/前轮 review | 当前实施或延续同一因果任务 | 保留当前合同要求的原意图、完整前后像与可信回执关联；非实施阶段不默认携带完整工作历史 |
| 输入审查材料 | 当前 proof/recipe 的独立输入一致性判断 | 被审全文、完整原判据、checks、scope、lineage、全部适用 proof consumers 与补充信息不可遗漏 |
| generation corpus | 准备/修订输入或独立判断必须理解当前实现时 | 不能仅因同 CWI 有 matching surface 就默认全阶段注入；适用时保留 owner 语料完整性，不按文件名猜依赖 |
| 回执、验证结果及失败 | 当前证据评估、修复或明确需要历史因果的规划 | 精确绑定原执行/失败，不以最近任意回执替代；不把物理 effect、self-claim 或 future ACK 当 credit |
| 进度/预算/历史观察 | 当前模型判断确需该观察时 | owner 完整校验、余额和 reservation 始终保留；provider 正文可按同步更新的阶段合同选择，不能丢失适用事实或重置 unknown |
| Soul/Skill/Memory/MCP | 当前 stage/manifest 的适用声明和已授权快照 | 不默认把整个激活快照作为每个阶段正文；不新增能力或跨 Workspace 复用业务上下文 |
| 大内容及跨分区引用 | 当前任务涉及且合同允许解析的引用 | 完整展开来源可追溯；不可解析、错 scope、越权或缺内容显式拒绝，不用摘要冒充全文 |

## 阶段矩阵

下表是输入收口与评审目标，标识各阶段必须保全的语义边界，不授权立即省略当前 mandatory 字段。

| 阶段 | 最小完整的任务输入 | 不应默认携带 |
| --- | --- | --- |
| STEP01 保存草稿 | owner 保存原 Goal/用户验收/资源引用、目录和事务身份 | 保存本身不需要新增模型判断或 Runtime 工作账本 |
| STEP02 派生/规格生成 | 原 Goal/用户验收、当前模板及全部适用声明、资源事实与可选验证范围 | Runtime receipt/history/budget、独立审查结论（首次生成） |
| STEP02 六个独立审查 | 同一精确完整候选、原需求/来源、全部合并声明、本 critic 的任务及必需成员 | 同批其它 critic 的结论；不能为缩短输入删掉跨条目一致性所需候选 |
| STEP02 一次修订 | 原生成输入、原候选、六份原报告/owner 反馈和全部待响应问题 | 无关旧候选和 Runtime 执行历史；新独立六审仍不读取其它新 critic 结论 |
| STEP03/04/05 | 确认、准备、启动的正式 owner 事实和用户意图 | 不为确认/hash/能力读取增加模型重判 |
| 普通 coverage order | 当前可选 CWI、原关系及排序任务必要事实 | 无关文件正文、输入审查全文、非本阶段 intent；确定性 singleton 不增加模型调用 |
| implementation purpose/review | 原义务、完整当前 scope、原前轮 intent/review 与必要前后像/可信 receipt、原限制和选项 | 非当前任务的其它 CWI 全历史、无关 review/corpus；不能把适用前轮因果换成最近若干条摘要 |
| implementation effect | 已封存 intent、manifest 目标和操作约束、完整所需工作正文/依赖 | 不重新选择 purpose，不因同 CWI 全量加入所有 validation surface/corpus |
| 验证输入生成/修订 | 原完整要求、checks/消费者责任、owner generation corpus、已有兼容断言及原修订冲突/前像 | 未绑定该任务的其它 corpus/review；生成不代替独立审查 |
| 独立输入审查/证明方案 | 绑定 recipe/subject 的全文、原判据/全部合取责任/lineage；必要实现 corpus | 不因已有 input 文件就省掉必需实现语义；不能把 future delivery 误当当前输入缺项 |
| 普通 validation 执行 | capability owner 按已封存操作读取正式输入并执行 | 执行本身不新增模型重审、重新生成或共享成功缓存 |
| evidence assessment | 当前完整原验收依据、精确 fresh receipts/observations、证据及真实缺项 | 无关工作历史、其它 CWI 全文或仅因同 CWI 存在而加入的 generation corpus；语义确需原文时仍保留 |
| validation repair | 原失败/validation observation、exact route/confirmation、允许目标、failure-reviewed 只读 `existingInputFiles`、适用旧报告 | 无关历史失败、非失败 check 的输入、重选 repair authority、回填权限或改验收；`latestRejectedEvidence` 当前失败通过 `validationRef` 引用 `currentValidationFailure.validation`，旧失败仅留 `validationSummary` |
| governance proposal | 原阻塞/未决问题、适用选项、证据引用和必要来源 | 其它任务的完整实现语料；票据不授 execution/acceptance credit |
| correction/recovery/delivery | 原冻结输入和该合同允许的 detached 反馈，或无需模型的 owner 重投 | 因布局优化重新渲染旧请求、自动重发 unknown、为 ACK 新增模型判断 |

预算适用性只影响 provider 输入，绝不影响 owner 预算准入；没有模型任务的阶段直接使用 owner 事实。
完整 receipt 历史、原始 provider/业务数据和原始诊断继续按其原 owner 受限保全；provider 视图不是原始归档替代品。

## 复用与缓存

- 需要且未变化：保留精确正文，按变化频率拆分布局与 adapter 支持的缓存边界；本轮 intent、历史追加和纠正反馈
  不应无故破坏前面未变化的大块正文复用。模型 role、拼接原文、授权及输入理解不改变。
- 本阶段不需要：在 provider 投影前依据闭合规则排除，记录可审计理由；不能为了稳定缓存发送已过期正文。
- 需要且已变化：发送真实新内容，沿原文件版本/owner 来源核验；不能用旧正文、摘要或命中率掩盖真实变化。
- C0–C2 维持连续稳定前缀，C3 缓存只是性能机制；不能将 current 状态升级为 immutable authority。adapter 的
  hint/模式/写入边界遵守已选能力合同，不能在失败后自行换模式追加 physical call。
- 不新增跨请求业务字典、全局成功缓存、跨 Workspace 响应复用或旧实现选择。same-request 局部引用必须闭合、
  唯一、无歧义、可逆且来源逐值相等；错源、循环、缺项、同 hash 不同正文均拒绝。

## 代码收口的完整边界

一个输入组的适用性变更必须同时核对：原 owner 生产与必要读取、typed DTO/clone/hash、适用 compiler、provider
projection、prompt/schema/parser、preflight/post-render integrity、frozen input/session identity、correction/recovery、
审计及 UI 已有观测链路。owner 原事实不因 provider 排除而删除；不创建第二份权限/预算/进度账本。

应复用既有 owner 纯计算结果，不新增让调用者自报“已校验/不适用”的绕过标志。确定性派生与模型语义判断分开；
不以代码替模型填写判断结论、不修补原输出、不以 phase selection 掩盖语义缺失或放宽既有验收。

SM-2 仍决定 authority/credit；SM-3 负责实际请求与密封操作；SM-4 复用已持久事务、结算真实预算并交付；SM-1
生命周期不变。新规则仅在合法 fresh 边界生效，原 Goal/DoD、权限、预算、旧执行/Result 与终态 ACK 不变。

## 验收

1. 固定快照逐阶段提供合法包含、条件适用/不适用、必需缺失、错 scope/stale/越权/容量超限、无关内容注入反例；
   原文与 exact local refs 展开逐值相等，阶段选择不修改原输入。
2. 同源码/输入而 intent 改变、历史追加、C3 相同 C4 改变、真实文件变动、重复/stale/进程恢复、unknown、不跨
   Workspace/recipe/profile 混用；冻结原请求不重渲染，不增加调用或退回预算。
3. 原 provider 文档/真实缺项的确定性重放保留接受/拒绝分类；独立输入审查、ordinary validation、all-of CWI 和
   Result/Workspace/Run 三方 ACK 完整，不把缓存或物理 effect 当验收 credit。
4. 按 stage/render contract 记录 included/excluded 原因、body/expanded bytes、exact 来源；native cached/uncached
   tokens 明确 known/unknown，preflight、logical request、physical call 与纠正各自计数。bytes 不冒充 token。
5. 同时核对绝对未缓存输入、物理调用/真实预算费用、语义拒绝/纠正与实际实现/验收推进。百分比提高、一次 PASS
   或离线共同前缀变长均不单独证明完成；收费 live 验证按已有授权且与离线回归分开记录。

可执行合同和 fixture 随源码维护，不依赖本地 docs。尚未接通的适用性分支或真实 gateway 命中/成本改善明确记为未完成。

实施意图的确定性身份由当前 frozen work manifest 派生：provider 不回填 declarationRef/contentHash/前轮 dispatchId/receiptSetHash；
只提出当前剩余工作、理由、适用义务审阅和前轮 outcome。内部 authority 仍保留完整身份并逐项反证。
input revision provider 投影保留当前任务的完整原 binding 与语义报告，或 typed owner 结构观察/文件/诊断；
不展开完整无关 owner catalog、其它 CWI 权威或不存在的语义 request。完整来源由 owner 保留，重复正文仅在同冻结请求内精确引用复用。

## 普通规划的当前请求组

普通 fresh generation 由 Orchestrator 唯一 typed compiler 从已选 current focus 派生。完整 focus 均 ready 时，
本次 scope 为其声明 acceptance slice 的 ready 成员；slice 仅作 request grouping，不决定 priority/rank。
未声明 slice 时保留完整 focus；focus 部分未 ready 或缺失时保留原全 eligible 路径，不静默截断。
未选中分支仍在完整 owner ledger/queue，每个选中 CWI 的全部原义务保持完整。
active/bound fence、exact work/repair scope、独立验证/assessment 和 all-of terminal gate 保留。
旧请求保持冻结；当前 frontier 全部完成后，SM-2 保全原 snapshot 与 exact completion binding refs，
沿 planning_frontier_completed 新事务编译后继独立组，不赋予证明或终态 credit。

owner 内复用不可变 Definition 声明须比较完整 raw revision/item/focus 并返回 detached 值；
当前 catalogs、权限、预算、feasibility 与所有 joins 不是该声明的缓存结果。
