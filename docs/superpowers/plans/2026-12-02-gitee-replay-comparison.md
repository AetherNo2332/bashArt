# Gitee replay-4ai-base 与当前本地实现逐项对比

## 比较口径

静态核对时间：2026-12-02。本轮只做代码、历史及调用链比较，没有合并、推送、部署或运行测试。

| 项目 | 固定输入 |
| --- | --- |
| Gitee | `https://gitee.com/yyvan1/open-ai-canvas/tree/replay-4ai-base/`，`69d2bfa61a48cfa014fc18d323c59ffdbc2ee8e4` |
| 本地工作区 | `D:\open-ai-canvas\.worktrees\gitee-replay-integration` |
| 本地分支/HEAD | `codex/gitee-replay-integration`，PR161 `4291b577e7aaed266565882b6ace58775ca6f344` |
| 本地比较内容 | HEAD **加当前未提交**节点选模闭环、128000 字节目录预算、相关测试及文档 |
| 共同祖先 | `141afab23ac984a149087025eb0960b9070c55a1` |
| 另作参照的 GitHub main | `fd5ed04cce20b5ff2ac9e6defb4a78832426739d`；不是本报告右侧比较端点 |

没有混入主工作区另一分支的额外修改。PR162 是侦察文档，不能作为当前运行合同覆盖 PR161。

源码、测试、版本与文档合计 **399 个差异文件**：

- 69 个仅 Gitee 有，56 个仅本地有，274 个同名但内容不同。
- 相对共同祖先归因：165 个仅 Gitee 侧演进，188 个仅本地侧演进，46 个双方均改。
- 纳入 39 个本地未提交差异文件，其中 10 个是 HEAD 未跟踪文件。
- 399 包含计划/验收文档及 9 个 request-logs 文件，不等于 399 个产品功能。
- “仅 Gitee 有文件”不等于新增功能；例如旧 system 设置文件在本地已被新的上下文分层取代。
- “双方均改”不等于发生文本冲突，更不等于发生功能冲突。

完整附件：

- [399 个文件逐项表](D:/open-ai-canvas/.worktrees/gitee-replay-integration/docs/superpowers/plans/2026-12-02-gitee-replay-comparison-files.md)
- [可筛选 CSV](D:/open-ai-canvas/.worktrees/gitee-replay-integration/docs/superpowers/plans/2026-12-02-gitee-replay-comparison-files.csv)
- [完整逐文件补丁](D:/open-ai-canvas/.worktrees/gitee-replay-integration/docs/superpowers/plans/2026-12-02-gitee-replay-comparison-changes.diff)

补丁方向是 **Gitee → 当前本地工作树**：`+` 属本地，`-` 属 Gitee；用于审阅，不是移植补丁。仅统一 CRLF/LF 后生成文件存在性及内容比较；附件本身和被 Git 忽略的缓存不计入399。

## 逐项功能对照

下面编号同时对应逐文件附件的领域编号；一项能力可能跨多个领域，按调用链一起审查。“应移植”只代表实现方向，不代表已在目标分支落地或已完成验收。

| 编号 | 对比项 | 当前本地 | Gitee 固定提交 | 移植处理 |
| --- | --- | --- | --- | --- |
| 01 | 读账本、新鲜度与并发保护 | 主要由读结果快照、审批冻结及底层并发保护衔接 | 新增 run 内 `CanvasRead` 账本及 `TargetFields` 字段读集、引用/拓扑/全局档位指纹；版本6 | 移植服务端权威；保留底层 Before/Expected、租约、幂等及事务保护。不能描述成本地没有并发控制 |
| 02 | 模型面去快照令牌 | 多个工具仍声明/回传 `snapshotHash`，由模型复制 | Schema、读写回执、错误与提示文案统一剥版本令牌，部分工具执行时由服务端注入；canvas 不再注入 | 成组移植声明、投影、执行、恢复与错误语义；**保留 selectionId**，它是选模句柄，不是画布快照 |
| 03 | 独立编排与恢复 | `app` 中现有 canvasCommand 编译、读写、生成批次 | 新 `internal/canvascommand` 的 plan/gate/execute/facade 和 app adapter；游标成功结算后回写 | 接入单一引擎，避免多套调度；adapter 必须传入当前用户/事务绑定的选模上下文 |
| 04 | 逐 op 审批 | 当前换模合同是批准前零写；批准后重解析并重验权限/模型记录 | 稳定 `op-N`、持久化认领与决策；destructive/generate 逐项审批，dataWrite 准备期先落库；现有 UI 未消费 opId | **存在行为冲突与UI缺口**。批准前不能落库受审批保护的换模；实现逐项决定、整卡提交、拒绝、恢复的一致闭环 |
| 05 | Shell、管道与 heredoc | 已有 pwd/ls/cat/grep/wc/head/tail/find/new/dup/mv/rm/run/edit/sed/preset/log/help；已有基础 heredoc | 新门面真实消费上一步文本，Filter支持head/tail/grep/wc；新增 `edit <<EOF`、`new --prompt <<EOF` 等挂载形态 | 移植增量，不宣称从零新增 shell/heredoc；核对命令回执、短路、部分失败和事务边界 |
| 06 | 节点字段文件、比例、参数与能力卡 | 基础字段文件和 capability 声明已存在；本轮补 model.txt 的句柄读写 | 从 Field 声明派生 .txt/.num/.bool/.list/.json；新增 params.schema.json、result.* 只读投影；按模型能力裁剪视频字段；语义比例及图片参数校验 | 应移植，保留本地 modelSelection 对象与selectionId合同。读面可降级，写面校验不得因能力解析失败静默放过 |
| 07 | new 的统一回执 | 原有命令/工具回执 | 显式输入只报字段名，默认值截断60 rune；不回显刚提交的长正文，统一投影出口 | 应移植；确认不足以恢复完整字段的摘要不被当作完整读取记账 |
| 08 | 行表节点 Agent 入口退役 | batch-table/script 仍可在能力发现中出现，相关既有接口仍在 | 两类descriptor设置VisualOnly，退出Agent类型发现/new；声明与旧画布兼容仍保留 | 属产品入口收敛，不是删历史画布或所有行表业务。与短剧/分镜既有能力分别处理 |
| 09 | 原 subagent 机制退役 | 六工具、调度、授权策略、三种model/repository仍在 | 删除服务端六工具与多处实现；但canvas adapter仍保留subagent设置、活动和请求字段 | 退役范围必须前后端一起收口；历史数据保留。不能把Gitee称为已经全栈清干净 |
| 10 | conversation 三工具 | 已有会话列表、轮次与绑定；缺这套语义化会话工具 | 新status/create/send；同画布按name寻址、子会话独立上下文、插话/终态续轮、父子关系事件、幂等键及权限上限 | 值得移植。须与本地最新排队/问询/恢复合并；不要把“已有会话系统”误写成没有 |
| 11 | prewarm 与技能preset | 无这套程序预执行/配方裁剪模块 | 有只读程序、256KiB结果预算、技能入口补位、挂载增量、taskProfile裁剪和入口校验；但执行/消息注入函数没有生产调用，conversation_create仍拒参数 | **部分接线，不能当已闭环功能**。补实际执行、canonical注入、缓存/账本、续轮增量、请求指纹冻结顺序与子会话入口 |
| 12 | ask_user 表单 | 单问题+候选项 | 后端新增5种字段、分组/默认/必填、稳定questionId、轮次/重复确认限制及表单测试；前端仍只消费至少两个options | **后端增量+前端缺口**。补共享事件类型、渲染、结构化回答及恢复；默认选择不能冒充用户批准 |
| 13 | diagnostics 头部脱敏 | 有authorization/cookie等脱敏，但匹配也接受空白 | 区分带引号JSON键与裸header，只在冒号/等号后匹配，避免吞普通说明；增加畸形/截断覆盖 | 应移植与定向回归，保留敏感值遮蔽；不能把旧实现说成完全没有脱敏 |
| 14 | 调试终端 | 无此端点/浮层 | 新登录保护的 `POST /agent/canvas-cli/execute`、真实canvas-cli run身份、归属检查、统一工具/审批/回执、会话恢复与全局面板 | 应移植；CLI的Write/Preview/Land同样接本地选模合同与权限。登录不等于允许跨用户/画布会话复用 |
| 15 | 两态权限、Profile与注册 | 公开read_only/request_approval/auto；注册表和scope/profile已存在 | 公开仅request_approval/auto，只读迁入内部profile；工具/模型可见目录与schema同步裁剪 | 行为变化独立成批；历史read_only请求/排队/恢复需明确转换，保留分析profile的强只读 |
| 16 | Schema、Prompt与harness制品 | PR161查询合同与本轮model闭环说明、生成制品 | conversation/表单/去令牌/退役声明和相关harness | 以权威registry/schema/文案合并后重生成；不能单边覆盖harness或丢本地model_list契约 |
| 17 | 建run、冻结与跨功能接线 | 有当前上下文投影、模型选择、审批恢复、请求指纹 | 加prewarm前置校验、preset裁剪等，但来自较旧上下文基座 | 手工合并创建→冻结→编译→消息→持久化链；核对preset修改Prewarm后指纹是否仍覆盖最终冻结请求 |
| 18 | 前端面板、设置与复用 | 共享队列、画布规则设置和上下文细分展示 | CLI新增；但队列回退复制实现、规则设置扩展消失、细分展示减少，subagent残留 | CLI增量可取；其余按本地共享组件接入，保留规则/细分/具体错误；功能描述对应实际后端行为 |
| 20 | 模型查询→选模→报价→恢复 | PR161统一model_list/selectionId查询、报价与准入；本轮补patch.model/model.txt、四态回读、清空/保留、用户与事务绑定、撤权/同键重建拒绝 | 旧model_list投影、旧身份字段和旧准备路径，无本地这批查询/预留/恢复文件 | **本地领先，完整保留**。新字段投影和facade必须接本地解析，不能沿旧逻辑生成channel::key或绕过重验 |
| 21 | 工具目录总预算 | 当前128000字节，单工具12000 | 仍64000字节 | 保留128000；这是现有十进制常量，不是131072。prewarm的256KiB是另一项预算 |
| 22 | 媒体、分镜、批次与账单 | PR161后的统一选择/预留/恢复，已拆media_preparation，继续既有任务和媒体版本链 | Gitee文档判4AI waiter等价或更强，明确不引入runtime_media；旧媒体准备及部分分镜身份仍在 | 保留本地生成/账单/采用链，吸收去令牌/新账本接缝，不引入第二套media运行时 |
| 24 | Agent上下文、Pi协议与计量 | v9，用户指令/执行事实分层、runContext、Pi系统段与Ring分段展示 | v8旧桥接，去掉本地user-instructions、runContext/systemPromptSections等增量 | **本地领先，保留v9全链**；在当前分层内接prewarm/conversation，不能恢复旧拼接 |
| 25 | 账户system设置与规则 | 已按本地上下文分层处理账户指令/画布规则 | 重新出现旧agent/settings及AgentSystemPromptSettings组件，偏好/规则重新拼system | 这是旧基座差异，不按新增功能移植。保留用户已有设置数据和当前指令层语义 |
| 26 | 消息排队、恢复与错误展示 | 有暂停残留、孤儿问询、后台接力等修复，显示具体queueError | 旧队列/调度代码，部分UI错误退为“暂时无法发送” | **保留本地修复**，conversation复用最新队列；避免新会话工具把旧bug带回来 |
| 27 | HTTP兼容、媒体摘要与画布完整性 | Web Locks页内降级、sha256替代等局域网HTTP修复已在；但最小API画布缺chatSessions仍可触发undefined.some | 仍在缺Web Locks时严格throw，缺本地sha256文件；同样未修chatSessions形状问题 | 保留HTTP修复；**用户已要求移植中修复画布规范化**，明确导入/同步/恢复边界，不只改测试数据 |
| 28 | 创作结果、对白与提取流程 | resource定位符展示兜底、对白跟随原文、资产提取完成自动排缺图 | 较旧创作代码，缺这批修复 | 保留本地行为；与对话/字段入口变化做相邻回归 |
| 29 | 图片分辨率、视频枚举、供应商发现 | 1K/2K/4K尺寸透传、ImageResolution优先；不透明视频枚举标签保留；百炼wan3.0发现 | 仍旧尺寸参数，缺本地透传与wan3增量，视频resolution旧归一 | 保留本地修复；投影层使用当前能力声明，不能把新字段投影误当供应商层已同步 |
| 30 | ComfyUI本地插件 | 插件制品、manifest、接口/README与制品测试存在 | 缺本地该批文件 | 保留；Gitee没有替代实现 |
| 31 | 协议表达式 | 独立expression_operators扩展及ref解析 | 缺扩展文件，$ref仅string path，未知operator直接报unsupported | 保留本地增强，避免影响插件协议 |
| 32 | 架构门禁与B6移植守卫 | 当前架构限制和已收缩baseline | 新feature guard及冻结/退役检查；但baseline若直接套用会扩大旧上限，新文件也有超600行 | 吸收行为守卫，禁止扩baseline；按职责拆文件/函数。B6历史RED与产品测试通过分开说 |
| 33 | 迁移、旧schema与数据 | 保留已登记subagent_write_permissions迁移、三表model等历史路径 | 删除迁移登记及文件、AgentRuntimeModels去三类型、迁移脚本同步去表 | 不照抄历史迁移删除。用有数据schema113升级验证，保留旧会话/用户/画布/账单；源码去注册不等于已执行DROP TABLE |
| 34 | 测试及验收脚本 | 本地model查询/报价/撤权/审批恢复、上下文、队列等专项与真实实例证据 | 新读账本/门面/逐op/U5/终端/退役/表单等测试；部分旧E2E仍传channel字段 | 合并覆盖集合并改用最终合同；**本轮未运行Gitee测试**，上游记录不能冒充目标分支已验收 |
| 35 | 共享分派、HTTP API与相邻写入口 | 当前registry、dispatch、checkpoint、undo和本地选择/上下文适配 | 分派转facade、去令牌注入、退役接口、CLI路由与OpenAPI改动 | 检查所有调用方；不要只改canvas主工具，遗漏director/storyboard/bind/undo等入口 |
| 39 | 版本、文档与计划 | 本地PR161、节点闭环、上下文及pending-test记录 | Gitee工具收敛文档及旧基座说明 | 逐主题重写最终状态，不覆盖最新已验收记录；发布时再按规则更新版本与CHANGELOG |
| 40 | 侦察、裁决与移植日志 | 当前工程计划及验收记录 | 新engine-replay日志含审批、U5、CLI、媒体不移植等裁决 | 作为设计与风险证据保留；其中“测试绿/仍RED/待接线”按各自范围解释，不当作当前线上结果 |

## 已核实的关键接缝与证据

所有 `Gitee:path` 均指固定提交69d2bfa；本地文件指上表工作区当前内容。可用 `git show gitee-replay/replay-4ai-base:<path>` 复核，完整差异见补丁附件。

### A. 审批不是同一语义

Gitee：

- `backend/internal/canvascommand/gate/approval.go`：`RequiresApproval` 只对 destructive/generate 返回真；`NeedsLanding` 对 dataWrite 返回真。
- `backend/internal/canvascommand/facade/facade.go`：`PrepareApproval` 遍历dataWrite并调用Landing；`Execute`的“整批零执行”是后续结算阶段门禁，**不能解释成从准备到批准全程没有写入**。
- `backend/internal/app/cloud_agent_canvas_command_facade_adapter.go`：`Land`/`Write`直接调用 `applyCloudAgentCanvasCommandWithLedger(..., nil, recorder)`；本地新增的模型解析上下文尚未存在于该签名。
- `web/src/components/agent/agent-panel-controls.tsx`：审批卡preview item未声明opId，只有整卡onApprove/onReject；`web/src`无该审批字段消费。
- `request-logs/2026-12-01/engine-replay/15-a2-approval-replant.md` 也明确记录“逐项入口依赖UI，前端未改”的集成遗留。

本地：

- `backend/internal/app/cloud_agent_node_model.go`：将公开selectionId解析为普通存储选择，不把用户token存入共享画布。
- `cloud_agent_node_model_preview.go` / `cloud_agent_approval_preview.go` / `cloud_agent_write_approval.go`：预览与执行接当前用户/仓储解析；需要继续保留批准前零写及执行时重验。

移植时先收敛effect/审批策略，再接逐项UI和恢复；单纯解掉Git冲突不能证明这一合同成立。

### B. prewarm有实现文件，但尚未真正跑入创建链

Gitee `cloud_agent_run_create.go` 调用了：

1. `cloudAgentPrewarmBeforeFingerprint`：校验、续轮清空、自动补位。
2. `cloudAgentPresetFreeze`：展开配方、裁剪工具。
3. `cloudAgentPrewarmAdmit`：核对最终工具集。

但在固定提交全部源码中，`cloudAgentPrewarmExecute`、`cloudAgentPrewarmRecords`只有定义/注释，没有生产调用；`cloudAgentPrewarmMountProgram`也只有定义。不能据文件注释宣称预执行已把结果注入canonical历史或已播种运行缓存。

同时 `cloud_agent_conversation.go` 的 `cloudAgentConversationCreate` 仍显式拒绝非空taskProfile/prewarm。因此“创建普通会话的入口校验存在”“预执行本身执行并注入”“父会话创建子会话可使用”是三个不同状态，当前只看见前者部分接线。

另需核对指纹顺序：prewarm初步归一发生在计算指纹前，但preset展开在后续冻结阶段仍会追加prewarm命令/内部项；移植应保证最终影响执行的冻结输入都进幂等身份，而非仅前置原始请求。

### C. 表单后端与真实页面脱节

Gitee `cloud_agent_tool_compile.go` / `cloud_agent_plan.go`支持：

- segmented、single_select、multi_select、textarea、text。
- 最多16个字段、每字段最多8候选；默认最多2轮确认，稳定questionId由字段/候选派生。
- 重复/超轮次返回defaulted；这不构成用户对任何写操作的审批。

但 `web/src/lib/agent/conversation-events.ts` 的user_question分支只投影options，且必须至少两个；`AgentQuestionBar`仍渲染question.options，未消费fields。因此仅传fields的表单不会按后端新增合同出现在现有问题栏。移植需补事件类型、问询UI、回答载荷与刷新恢复，不能只移植后端表单测试。

### D. 字段级读账本需要按真实接线路径描述

`cloud_agent_read_ledger.go` / `cloud_agent_read_set.go`具备字段、引用与边/全局级读集模型；其v5/v6注释描述完整交付字段记账。

但最终adapter中的 `Footprint` 更保守，只接受单条cat字段文件、无-n、无管道、结果与字段原文完全相等。`prepareCloudAgentCanvasCommandPlan`的非nil账本检查仍采用完整账本Revision/非Partial严格判据。

所以不能宣称所有cat/head/tail读取都已获得等价的字段级写准入，也不能把apply_ops的细粒度能力自动算到shell路径。移植时逐入口验证“部分读取→账本→写准入”，覆盖变更无关字段、变更目标字段、输出截断、管道缩短结果及旧版本账本。

### E. Gitee节点模型投影与本地选模闭环要重新接

Gitee `cloud_agent_canvas_field_index.go` 仍按model字段值为selectionId字符串做展示；`ModelDisplayName`走旧 `resolveCloudAgentSelectionID` 及公共目录反查。`cloud_agent_node_field_capability.go` 又按存储中的modelSelection对象解析能力。

本地当前 `cloud_agent_node_model.go` / `_read.go` / `_preview.go`已区分公开身份与存储身份：patch.model/model.txt输入selectionId，存储模型选择对象，回读available/unset/logical/unavailable。不能简单复用Gitee按字符串读model的旧假定。

新门面Read/Preview/Write/Land/Footprint都要接同一用户与事务上下文；否则即使代码编译，仍可能丢失回读、审批重解析或撤权检查。能力卡投影应从当前解析后的模型身份与能力声明派生。

### F. 画布健壮性：用户已要求移植中修复

当前 `web/src/stores/canvas/use-canvas-store.ts:573` 的 `hasGenerationEffectKeys`直接访问 `value.chatSessions.some`。API创建的最小画布可能无chatSessions，真实页面保存时可抛undefined.some。

此前实例验收通过给验收数据补齐字段绕过该异常；**产品源码尚未修复**。Gitee对此位置也没有修复，不能期待移植自动解决。

移植必须在文档进入编辑器/同步/恢复的规范化边界补足缺省集合，并区分缺省兼容与畸形数据；保留既有内容。覆盖最小API画布、旧画布、本地恢复、云端同步、保存刷新、节点模型保留。最终退出条件是正式页面直接打开最小API画布可保存，无需人工修改测试对象。

### G. 迁移和门禁不能照抄

Gitee `backend/internal/database/migrations.go`删除subagentWritePermissions迁移登记，`migrations_subagent_write.go`与对应测试删除；`migrations_agent.go`去三种AgentSubagent模型注册。它描述源码退役，不代表已经安全处理所有已升级实例。移植保留历史迁移与已有数据兼容，运行时退役和数据清理分开。

Gitee `baseline.json`相对当前本地还会恢复/扩大：

- cloud_agent_media.go文件上限694→877，并恢复prepareCloudAgentMedia的复杂度50/166行豁免。
- expression.go文件661→665，函数复杂度118→119、函数行371→375。
- CommitAgentMessageAdmission闭包复杂度25豁免。

这主要包含旧基座缺少本地拆分/修复的差异，不能当成本次移植合理新增豁免。新增conversation753行、prewarm697行、skill_preset881行也超过本地600行限制，需按职责拆分后接入。这里是静态物理行数观察，没有伪称已运行架构检测。

## Gitee独有32个非合并提交逐项对应

此表覆盖 `git log --reverse --no-merges HEAD..gitee-replay/replay-4ai-base`，合并提交不计入32。标题中的WIP或“全绿”都不能替代最终源码与目标分支验证。

| 提交 | 内容与对应领域 | 对照裁决 |
| --- | --- | --- |
| 053b7eb5b | B0基座与B6守卫（32/40） | 读取裁决与行为守卫，不复制旧基座状态 |
| 1dbdbb013 | subagent服务端退役（09/33） | 前端和历史迁移必须另收口 |
| 4e2e2291b | 快照权威转服务端/账本（01/02） | 应移植，核对每条读写恢复路径 |
| 785b0dcf7 | 目录/声明剥subagent与令牌（02/09/16） | 合并本地model_list，保留selectionId |
| e7b142306 | A/B跨文件接缝（17/34） | 只能证明其基座适配，不覆盖本地dirty接缝 |
| e2638a978 | conversation三工具（10） | 新能力，复用最新队列与权限 |
| abc4be1aa | profile孤儿subagent声明（09/15） | 和服务端退役一起处理 |
| edcc8338b | canvas.default补conversation声明（10/15） | 保证注册/编译/运行一致 |
| a2853f0b5 | prewarm+preset（11） | 最终代码仍缺执行/注入生产调用 |
| 7899bba2e | 头部脱敏+表单（12/13） | 脱敏可取；表单补UI/事件/回答 |
| 44d478648 | B6 import归一（32） | 工程守卫，不是新增用户功能 |
| d06b06de0 | read_set冻结值归一（32） | 同上，不照搬冻结值遮蔽差异 |
| 886c88560 | 字段投影+发号（06） | 与本地model闭环重新衔接 |
| 385be8f0e | 104符号单引擎收敛（03/05） | 避免引入第二引擎 |
| d0a90ea69 | 命令测试换Revision账本（01/34） | 目标分支仍需重验 |
| e92561dfc | shortplay工具冻结值（32） | 不改变产品功能 |
| 85a6425b0 | 独立canvascommand与dispatch（03/35） | 核心移植批次 |
| 82637796d | 游标事务成功后回写（03） | 保留该恢复语义并核对失败回滚 |
| c201fbcdc | 退役apply-template/split/batch命令（05） | 当前本地命令表已无这三项，差异不等于新增退役收益；仍有run |
| 534fb0694 | 模型面全面去快照令牌（02/16/35） | 成组移植，不动模型句柄 |
| 6874b9feb | 逐op审批/准备期落库（04） | 改造审批合同并补前端 |
| 4d3c6d040 | 行表退出Agent发现（08） | 保留旧画布与描述符兼容 |
| 5de89250e | U5管道/heredoc/字段账本（05/06/01） | 对照真实adapter覆盖范围，不按注释算已全通 |
| f80f1861d | 媒体waiter对照（22/40） | 明确不移植runtime_media |
| 34b7b7565 | new统一回执（07） | 应移植，核对长正文与读足迹 |
| 3a2dc7446 | 调试CLI/真实会话身份（14） | 新能力，复用最终审批/模型边界 |
| d032a2918 | 两态权限/内部只读（15） | 独立行为变更，覆盖历史恢复 |
| dab0989f5 | commandrun分名/B6写面守卫（03/32） | 保留媒体run与命令编排的职责分离 |
| 78e355249 | 记忆可见性退役测试（09/15/34） | 与最终只读profile合同对齐 |
| 20f228b6e | 权限/目录测试（15/34） | 合并覆盖集合，不能只删本地测试 |
| 5f120d6f6 | 权限夹具去令牌（01/15/34） | 用目标账本路径重新验证 |
| 5f5617899 | canvas注入残留清理/no-op守卫（02/34） | 模型面去令牌最后一段接线 |

## 移植批次与验收出口

1. 固定本地PR161+节点模型闭环+128000预算为保留基线；保留HTTP、上下文v9、队列、供应商与插件修复。
2. 服务端账本与模型面去快照令牌一起接；验证同字段/异字段并发与部分读取，所有相邻写入口/审批恢复使用同一判据。
3. 门面、字段能力、管道/heredoc、new回执一起接；所有新端口注入当前模型上下文，拆分超限职责。
4. 改造逐op审批并补前端，保持受审批换模批准前零写，批准后停用/撤权/同键重建拒绝，Worker恢复和重试不重复执行。
5. conversation接最新队列；补prewarm真实执行/注入/冻结身份、子会话参数、挂载增量及失败语义；表单补真实UI闭环。
6. CLI、两态权限与subagent运行时退役按依赖接入；历史请求和数据库迁移兼容独立验证。
7. **修复画布规范化健壮性问题**；最小API画布直接进正式页面保存刷新，选模/媒体/历史均保留。
8. 在独立guest运行定向、集成与适用完整门禁，再复验正式页面/真实Agent/双Worker/有数据升级；不能把原节点模型实例验收或Gitee日志写成移植后通过。

本轮交付是对照报告、399文件清单及完整审阅补丁。尚未实施上述移植或健壮性修复；没有提交/推送。
