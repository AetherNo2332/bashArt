# Gitee replay-4ai-base 移植准备

## 当前阶段

部署实例验收已完成，开始移植准备。已建立独立工作区与分支 `codex/gitee-replay-integration`，基于 PR161，并复制本轮节点选模闭环和 128,000 字节预算改动。当前没有执行 merge/cherry-pick，没有提交或推送，原选模工作区保持独立。

## 固定输入

| 输入 | 当前确认值 |
| --- | --- |
| GitHub main | fd5ed04cce20b5ff2ac9e6defb4a78832426739d |
| PR161 | OPEN，4291b577e7aaed266565882b6ace58775ca6f344；模型查询/句柄/报价合同 |
| PR162 | OPEN，bbe85ede57eeb74961550bccb7912107bc023ea6；两份侦察文档，没有产品实现 |
| Gitee | https://gitee.com/yyvan1/open-ai-canvas/tree/replay-4ai-base/ |
| Gitee 固定提交 | 69d2bfa61a48cfa014fc18d323c59ffdbc2ee8e4 |
| 与 main 共同祖先 | 141afab23ac984a149087025eb0960b9070c55a1 |
| 新增历史规模 | 相对 GitHub main，32 个非合并提交 |
| 源码差异 | 相对 main：315 文件，+17,363/-10,036；相对 PR161 HEAD：382 文件。不是“全是新增功能” |
| 本轮改动重叠 | 22 文件；另外新增的 node_model 实现需要主动接线，Git 无冲突不代表合同兼容 |

2026-12-02完整工作树复核：包含未提交实现后，与固定Gitee端点共有399个差异文件（69仅Gitee、56仅本地、274同名不同），其中39个属于本地未提交修改/新增。相对共同祖先归因165个Gitee侧改动、188个本地侧改动、46个双方均改。原315/382统计只作其命名基准的历史值，不能代替当前工作树规模。逐项结论与逐文件附件见 `2026-12-02-gitee-replay-comparison.md`。

PR162 的 model_list 三套标识描述基于侦察旧快照；当前 PR161 已统一查询合同，本轮再补 patch.model/model.txt 闭环。不得按报告旧描述回退查询接口。其 aspectRatio/params 可见但不可寻址是另一候选，不能算本轮已解决。

## 应移植能力与顺序

1. 先将已验收的 PR161+节点模型改动形成可追踪本地基线；后续每批以此为保留合同，不直接覆盖整个 app 目录。
2. 接入服务端读账本、字段级读集与模型面去 snapshotHash。读账本版本、部分字段交付、审批恢复与失效必须一起移植；selectionId 是模型身份句柄，不能因“去快照令牌”而一起移除。
3. 接入 canvascommand 门面、统一 shell 引擎、字段投影、管道/heredoc、new 回执和调试终端。新 adapter 的 Read/Preview/Write/Land/Footprint 必须使用本轮用户与事务绑定的模型上下文，避免原子函数旁路。
4. 独立审查逐 op 审批。Gitee adapter 明确存在准备期 dataWrite 落库认领；必须明确哪些操作用户未批准前可以写入，保持当前“换模在批准前零写入”。不能因移植而悄悄改变已验收审批合同。批准后停用/撤权/删除同键重建继续拒绝。
5. conversation/status/create/send、prewarm、skill preset、ask_user 表单和 diagnostics 脱敏按依赖接入。Gitee的prewarm执行/普通消息注入函数没有生产调用，conversation_create仍拒绝taskProfile/prewarm；表单前端事件仍只认options，逐op审批UI也未消费opId。均属于移植必补接缝，不能当作Gitee已闭环能力。
6. 两态权限与 subagent 退役单独成批，覆盖工具声明、调度、UI、历史会话和排队运行；删除行表/命令的用户入口同步梳理。前端复用现有面板和适配器，不另建聊天实现。
7. 同步权威 prompt/schema/harness；生成制品重新生成，不手工选一侧覆盖。最后完整门禁、部署实例同场景复验。

## 必须保留或先解决的合同

| 接缝 | 证据与处理 |
| --- | --- |
| 128 KB | Gitee capability_budget 仍 64000，目标必须保持 128000；单工具12000与模型context预算独立 |
| 换模身份 | 两种写入口、available/unset/logical/unavailable 读投影、用户绑定 token 不持久化、同事务权限重验必须保留 |
| 事务与审批 | facade adapter 的 prepare/preview/write/land 重新接入模型解析；批失败原子性、批准前零写、Worker恢复分别测试 |
| 快照去令牌 | ledger 使用原始存储合同，展示 projection 不作为哈希权威；同节点不同字段、目标字段冲突和已读字段截断均验证 |
| 历史迁移 | Gitee 删除 v83 subagent_write_permissions 登记及文件；目标已有 schema113 的历史不得直接删改校验记录。保留历史迁移能力或明确有数据升级策略；不能把空库通过当升级通过 |
| 子代理退役 | Gitee 删除 model/repository 三表相关源码；退役运行时与删除旧数据分开评估，默认保留用户历史数据 |
| 前端画布完整性（用户已要求移植中修复） | 最小 API 画布缺 chatSessions 导致本地持久化异常，已有复现；在导入/同步/恢复的文档规范化层修根因，覆盖最小API画布直接打开、保存刷新和节点模型保留；不能只给测试数据补字段宣称产品已修。Gitee也没有修复，本轮只比较，源码修复待移植实施 |
| 媒体执行 | Gitee明确认为4AI媒体 waiter更强或等价，不引入第二套runtime_media；沿当前生成任务、账单、版本和采用链 |

## Git 合并预检

只针对 PR161 HEAD 与 Gitee 固定提交执行 merge-tree，没有改 index 或工作树。已识别 8 处文本冲突：

- agent/harness/TOOL_SCHEMA.json
- backend/internal/app/agent-tool-descriptions.md
- backend/internal/app/cloud_agent_permission_test.go
- backend/internal/app/cloud_agent_run_create.go
- backend/internal/app/cloud_agent_runtime.go
- backend/internal/app/cloud_agent_storyboard_contract.go
- backend/internal/app/cloud_agent_tool_compile.go
- docs/content/docs/backend/http-api.mdx

此预检不包含未提交节点模型改动；其22处重叠和adapter新入口需要额外语义审查。不可将这8处当作完整冲突面。

## 验证与退出条件

- 所有运行验证继续在独立 KVM guest；本机仅编辑和Git静态检查。VM3验收栈与原6061保持隔离。
- 每批验证入口、调用方、Schema、权限与恢复；最终运行统一适用门禁，禁止扩架构baseline或跳过失败检查。
- 有数据 PG17 schema113 升级/回退演练；历史迁移、Agent记录、画布、账单保留核对。
- 两入口选A换B、回读/清空/逻辑模型保留、审批前零写、批准后停用/撤权/同键重建、批量回滚、实际Worker重启及双Worker同字段/异字段竞争。
- 新读账本验证无关字段变化可通过、目标字段变化拒绝、部分交付不冒充完整读取；conversation两态权限与历史恢复分别验证。
- 正式页面打开、节点保存刷新、选模UI和Agent轨迹；实际生成资源与版本链。真实付费供应商另列凭据/额度和结果边界。
- 更新pending-test、code-map和专题文档；发布阶段按仓库规则更新VERSION/CHANGELOG。当前准备阶段不触发推送或业务部署。

## 已有验收证据

源工作区 `.local/cache/node-model-roundtrip/ONLINE-ACCEPTANCE.md`：27项部署检查通过，含12个运行与双Worker；4项确定性生成检查通过；Chrome正式路由实际保存刷新且模型保留，最终页面异常为空。付费供应商、完整推送门禁和同字段竞争仍未验。
