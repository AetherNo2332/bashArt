# Gitee replay 移植执行记录

## 授权与基线

2026-12-03 用户授权开始执行完整方案，实施阶段只实现与验证。随后用户明确授权「推送PR」：完成版本提交和最终干净提交门禁后，推送移植分支并创建基于 PR161 的后续 PR；不合并或切换正式业务。

- 本地：PR161 `4291b577e7aaed266565882b6ace58775ca6f344` 加已有节点选模与 128000 字节改动。
- 来源：Gitee `69d2bfa61a48cfa014fc18d323c59ffdbc2ee8e4`。
- 差异清单沿用 `2026-12-02-gitee-replay-comparison.md` 及逐文件附件。
- 实施前工作树已归档到忽略目录 `.local/cache/replay-integration/before-port.tar.gz`。
- 三方合并只生成候选；交叠块优先保留本地合同，再逐接缝适配，不整文件覆盖本地演进。

## 阶段与出口

| 阶段 | 内容 | 状态 |
| --- | --- | --- |
| 0 | 固定基线、备份、逐文件处置清单 | 完成；399项最终处置已核销 |
| 1 | subagent 全栈退役、历史运行终止及资源清理 | CAS、等待来源、清理幂等与历史保留测试通过；最终 app 四片通过 |
| 2 | 工具与 Skill 合同、服务端读账本和去模型快照令牌 | 字段交付、空 ID 集合授权与畸形 size 回归通过；原生 read 保留 Worker 冻结 Skill 合同 |
| 3 | 单一 canvascommand 门面、字段投影、管道及 heredoc | 已接入；尺寸与参数适配本地合同，专项通过 |
| 4 | 逐操作审批与节点选模闭环，批准前零受保护写入 | API、真实页面及刷新恢复通过；仅允许项落库 |
| 5 | conversation、表单与最小画布规范化 | 创建/续轮幂等专项、最小画布保存刷新、结构化问询续轮真实页面通过 |
| 6 | taskProfile/prewarm 完整接线或明确不披露 | 执行、冻结、注入、来源、预算及失败重试测试通过；conversation 实际创建及续轮去重通过 |
| 7 | 其余差异核销、架构、制品、文档与 VM3 验收 | 隔离验收完成；实现已提交，按后续授权准备版本与正式推送门禁 |

## 固定保留项

保留本地上下文 v9、选模身份及恢复合同、128000 字节预算、最新队列与 HTTP 修复、
供应商及 ComfyUI 增量、媒体任务/账单/版本链。历史数据库迁移及旧 subagent 表不删除。
架构 baseline 不扩额。Skill `read` 继续由 Worker 读取本轮授权文本。

## 验证边界

VM3 guest 已通过 SSH 确认为 `canvas-vm3`、KVM、192.168.122.171。宿主当前账号无免密 sudo，
不为核对 libvirt 修改权限。guest 内独立测试目录，不改现有 Compose 项目、端口或卷。
本机只编辑、归档、传输和静态 Git 检查，不运行测试或构建。每阶段结果以日志更新，
不把来源仓库测试或旧选模验收当成本轮已通过。

## 本轮实现与验证记录

以下轮次对应 VM3 目录 `.local/replay-logs/` 下的日志，不代表生产部署。

| 轮次 | 范围 | 结果与边界 |
| --- | --- | --- |
| 34（后一次执行） | app 四片全量 | 先前 55 个失败收敛到 3 个；同名日志曾被覆盖，不能作为最初失败快照 |
| 40—41 | 最后三项回归与同批新建后编辑 | 三项通过；修复新节点读依赖按操作顺序计算；先编辑再新建仍拒绝 |
| 43 | 模型、读集、媒体与语义字段专项 | 仅空画幅记账失败；其他匹配用例通过 |
| 44 | 空画幅读后修改与三项回归 | 通过，app 7.556 秒 |
| 45 | Replay、NodeModel、ReadLedger、CanvasCommand | 通过，app 26.216 秒；capability 被正则过滤，不能算完整 capability 测试 |
| 46 | architecture 与 canvas 全包 | architecture、canvas、capability 等通过；commands 仅编辑器能力 fixture 漂移；已用权威生成入口重生成 |
| 47 | 官方四片 app + rest，独立 PG17/Redis | app 三片通过、一片仅事件关联测试失败；rest 尚在执行；尚非最终门禁 |
| 48 | 旧测试合同、subagent 清理、有数据迁移 | app/handler/profile/prompt/protocol 通过；PG 时间持久化规范比较已改为先读回再比 |
| 50 | 换模两通道与逐步参数、完整 ID 读集、v114 PG | app/database/architecture 专项通过 |
| 52 | Worker、Web、后端四片 | Worker 220 通过；Web 3734 通过、0 失败，lint/build 通过；app 四片均通过；rest 暴露仍携带旧 snapshotHash 的跨进程夹具 |
| 53 | 畸形 size 读授权 | `null` 反例先红；存储类型与缺省分开后专项转绿；`go vet` 与可信架构 baseline 通过 |
| 54—56 | 格式、docs、3D 浏览器、PG/Redis 与跨架构 | 20 个 Web 文件按既有格式门禁格式化；Docs build/types 通过；3D Chrome 78/78；PG poll/notify 抢占恢复与 Redis 专项通过 |
| 58 | prewarm 字节预算、统一完整门禁 | 字节预算跳过项不授读权限、严格程序失败无残留且重试成功；完整门禁执行中，不算最终通过 |
| 60—62 | conversation 实际创建、配方与消息续轮 | 新反例发现来源代码建 run 后修改 system 导致冻结策略不匹配；改为在创建事务冻结身份事实、普通执行上下文投影，待复验 |
| 63—64 | 子会话身份、消息重试与参数身份 | round63 已通过创建和发送重试，测试需从完整仓储接口载入 transcript；修正夹具后 round64 专项及架构通过；相同调用身份改换参数被拒绝 |
| 61、65 | 双 Worker 与真实页面 | round61 双 Worker 同字段/异字段均通过，最小画布保存刷新通过；浏览器误操作收起面板，round65 改经真实入口重新打开后复验中 |
| 66 | CLI 页面接线 | 发现组件已导入但未渲染，补齐当前画布挂载和账号/画布分区；VM 类型检查通过，实际命令回执等待浏览器验收 |
| 68—69 | 历史会话立即刷新 | 新反例证明仅延迟保存时 activeId 仍是旧会话；显式切换先等待持久化后展示，控制器23项通过，含迟到历史响应隔离 |
| 71—72 | 最新完整门禁与独立部署 | 重新执行完整26项、实际PG/Redis依赖及SIGTERM；独立镜像重新构建，CLI/问询/审批/双Worker等待最终报告 |
| 70、73 | Redis 实际依赖、有数据升级及备份恢复 | 补齐 guest 内 redis-server 后两项实际执行通过；真实 PR161 旧迁移器建立 v113、有业务数据升级 v114，旧程序拒绝高版本，备份恢复 v113 后旧程序校验通过，7项数据保留与回滚检查通过 |
| 74—76 | ffprobe 环境与 app 四片复验 | Ubuntu ffprobe4.4 不支持产品使用的 stream_side_data，独立命令复现；guest 隔离工具链更换7.0.2，5类媒体回归通过；原 round71 四片失败保留，四片完整重跑中 |
| 72、77—78 | 浏览器问询续轮与流式模型夹具 | CLI 实际提交/历史/跨画布隔离、问询刷新恢复已通过；页面按 Agent 的流式能力要求过滤非流式夹具，已补测试端点 SSE 和流式配置，3项端点测试及30项smoke脚本测试通过，真实页面待复验 |
| 76、80 | 最终后端及依赖检查 | app 四片完整重跑全部通过，与 round71 其余包 JSONL 合并；7654项通过、12项明确跳过、0失败；18项 PostgreSQL/Redis 必须实际执行检查全部 run/pass，通过 check-dependency-tests.py |
| 85—88 | 问询提交准备与错误可见性 | 真实页面及反例定位同步入口绕过规范化；四入口统一规范化，提交失败提示可见且保留输入可重试，相关91项回归通过 |
| 89、91—94 | 云端历史恢复与技能来源 | 真实回答已入队但默认技能误当用户技能；两恢复入口只投影用户来源，两个反例先失败后通过；控制器25项，最新Web3796通过、7跳过，类型/lint/格式及Chrome78项通过 |
| 93、95 | 正式路径最终复验 | 单驻留快捷诊断被另一待审批会话占满；正式Replay双Worker路径完整通过，41项运行检查及14项真实浏览器检查，问询续轮终态与仅允许项落库均通过 |
| 94、96、98—99 | 最终门禁及证据归档 | 最新Web与Chrome全量、独立正式smoke及最终文档复验；按原26项计划核对并保留来源报告，详见验收报告 |

尺寸投影使用本仓库真实合同 `generationSettings.options.size`，没有引入
`options.ratio`。`params` 是现有 `imageParameters` 的受限编辑视图，存储继续
使用 JSON 字符串，普通参数修改保留隐藏服务端参数。读账本版本升至 v9，
指纹覆盖实际存储值、canonical options 和模型身份；旧账本要求重新读取。

读取授权区分字段、整节点和节点 ID 集合：未交付的自定义字段不授予整节点
删除依据；无法解析的像素不按空画幅记账；完整节点 ID 列表（包括空画布）
独立提供新建时的 ID 唯一性依据。最后一项由 round47 回归定位，round50 及 round52 已复验。

架构职责已拆分：页面组装与交付记账分开，字段持久化与合同 option 转换分开。
两条已解决的复杂度 baseline 豁免删除；数据库文件额度从 964 下调至 961。
VM3 使用可信 PR161 Git bundle 建立真实基准，执行
`go run ./cmd/check-architecture-baseline --base 4291b577e7aaed266565882b6ace58775ca6f344`
已通过，未扩额。

Schema 与 harness 由正式入口重生成，编辑器能力 fixture 同步：

```text
WRITE_TOOL_SCHEMA=1 go test ./internal/app -run '^TestAgentToolSchemaArtifactMatchesRuntime$'
node agent/scripts/sync-harness.mjs
UPDATE_EDITOR_CAPABILITIES=1 go test ./internal/canvas/commands -run '^TestEditorCapabilitiesFixture$'
```

独立测试依赖的 Compose project 为
`replay-integration-acceptance-20261203`，仅在 guest 内启动 PostgreSQL 17 和
Redis 7.4，绑定随机 loopback 端口；凭据仅存 guest 的忽略目录，不进入报告。
既有 `canvas-node-model-online-*` 和 `canvas-vm3-*` 服务未切换。

## 最终出口与后续边界

逐文件处置已输出 `2026-12-03-gitee-replay-disposition.md/.csv`：原399项编号
保留，139项保留本地、160项合并适配、74项与来源一致、10项移除运行实现、
16项保留缺席。内容处置和功能验收分别核对，不能凭文件一致宣称验收通过。

- 已通过后端全量及强制PG/Redis检查，明确保留12项skip；最终源码未再改动后端，后续修改须重跑受影响检查。
- 已通过subagent历史活动运行CAS停止、CleanupPending排空、重复清理幂等及历史保留。
- 已通过真实v113旧库升级v114、业务与mutation/hash/checksum保留及备份回退演练。
- 已通过prewarm来源/预算/失败重试，以及conversation创建与跨轮队列幂等。
- 已通过完整正式Compose/Worker恢复、双Worker竞争、问询续轮、逐项审批及最小画布/CLI真实页面。
- 最新Web、Worker、格式、类型、lint、Chrome与文档检查及399项处置已核对，证据见 `2026-12-03-gitee-replay-acceptance.md`。
- 真实付费供应商、跨实例撤权传播和生产升级/回滚未执行；当前没有提交或推送授权。

v114 是增加 revision anchors 的新迁移，保留旧 JSON/hash。旧程序的 schema
版本门禁会拒绝高版本数据库；保留历史列不等于允许旧程序与 v114 混跑。
正式升级回滚需配套升级前数据库备份恢复，当前没有授权生产升级。
