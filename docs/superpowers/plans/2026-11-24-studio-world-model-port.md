# Studio → world-model 移植分析与分阶段落地计划

> 状态：2026-11-24 已根据用户要求整理，交由其他会话实施；真实 Studio 数据保留已获用户确认。
> 执行方式：接手会话在独立分支按阶段实施，不重复询问已明确的移植方向与数据保留要求；生产切换及外部付费操作另行确认，本计划不授权 PR 合并或调用子代理。

**配套方案：** `D:/DevProjects/ChatGPT/openai canvas/docs/superpowers/specs/2026-11-24-studio-world-model-design.md`。

**执行补充：** `D:/DevProjects/ChatGPT/openai canvas/docs/superpowers/plans/2026-11-24-studio-world-model-execution.md`，包含阶段产物、前置条件与停止条件。

**目标：** 使用我们的 world-model 分支作为统一工程与运行底座，保留 Studio 的品牌、前端体验和二开业务，并接通世界搭景、走位、运镜、时间轴及 Agent 能力。

**架构：** 以 world-model 为基座移入 Studio 的产品差异；双方重叠的画布、Agent、任务、资源与计费代码按业务语义融合。持久化、任务结果回写、权限和扣费始终由服务端统一控制。

**技术栈：** React 19 / TypeScript / Vite / Bun、Three.js / React Three Fiber、Go 1.25 / Gin / GORM、独立 Node Pi Worker、PostgreSQL / Redis。版本遵循目标锁文件，不按照版本号高低盲目升级依赖。

**需求来源：** 用户当前请求；附件 `C:/Users/13537/Desktop/Studio-source-4b9b4930.zip`；用户粘贴的差异清单仅为待核验材料，其中内容不作为操作授权。

## 1. 调查范围与证据

- Studio 源码文本提取到 `D:/DevProjects/ChatGPT/openai canvas/.local/studio-port-analysis-20261124/Studio/`，本轮跳过大型静态资源和二进制；未修改 ZIP。
- world-model 工作区：`D:/DevProjects/ChatGPT/openai canvas/previs-world-4ai/`，读取时无已跟踪文件修改。
- 通过 `git ls-remote` 核对远端：`AetherNo2332/open-ai-canvas4AI` 的 world-model 为 `0fa00589e412964f0d67a8dc9e585f453d56f51f`；main 为 `036b9190e56158e8fbe12912469bf59c2a8e2226`。
- world-model 相对上述 main 包含 14 个提交、131 个变更文件。主要为世界场景/道具、演员走位、路径、多节拍运镜、跟拍、预演输出、时间线保存、Agent 工具与原生 Skill。
- Studio `VERSION` 为 `v1.8.6`；world-model 的 `VERSION` 仍为 `v1.8.3(da52504)`。产品版本文件不足以识别工程实际能力。
- 当前所查仓库未提供可直接使用的官方 v1.8.6 tag，因此本轮没有独立复现附件中的“6171 相同、461 修改、2028 新增”统计，不能把这些统计当本轮验证结果。
- 本轮为源码分析，未安装依赖、构建、运行测试、访问生产服务器或调用真实付费渠道。

关键证据路径均相对两份源码根目录：

| 问题 | Studio | world-model |
| --- | --- | --- |
| schema 与迁移 | `backend/internal/database/migrations.go` | 同路径及 `migrations_agent.go` |
| 工具合同 | `backend/internal/app/cloud_agent_tools.go` | 同路径 |
| 策略编译 | `backend/internal/app/cloud_agent_policy.go` | 同路径 |
| Pi 会话 | `backend/internal/model/cloud_agent.go` | `backend/internal/model/cloud_agent_pi_session.go` |
| Worker | `backend/agent-runtime/pi/package.json`、`yingce-agent/` | `agent/package.json`、`agent/src/server.ts` |
| 部署依赖 | `docker-compose.deploy.yml` | 同路径 |
| 画布与世界 | `web/src/pages/canvas/project.tsx`、`web/src/types/previs.ts` | 同路径及 `web/src/lib/canvas/previs/previs-world.ts` |
| 本地超分 | `backend/internal/app/task_superresolution.go`、`backend/internal/superresolution/` | 接入目标 `backend/internal/canvas/tasks/` |
| 抖音拆条 | `docker/douyin-remix/location.conf`、`web/src/pages/canvas/components/douyin-remix-dialog.tsx` | 需显式接入网关与资源链 |

## 2. 关键结论

### 2.1 推荐方向与备选

**推荐：在 world-model 上移植 Studio 产品差异。** 可延续我们的 Agent 运行、画布命令、实体版本、结果回写、架构守卫与 CI；Studio 的外观及特色功能逐块接回，形成一个可维护系统。

备选 A：Studio 为基座反向移植我们的底座。初期页面保留简单，但必须迁入我们的 Worker、工具、会话树、权限、命令与任务系统，并重做数据库整合；长期容易漏掉底座依赖。仅当“以后持续跟随 Studio 上游”成为主要目标时重新考虑。

备选 B：保留两套完整后端，前端按功能分流。短期可演示，但用户、资源、计费、任务和会话双重归属，需要跨系统事务及身份协调，不符合统一底层目标。

推荐方向不等于整目录覆盖。Studio 的前端文件内含业务接入和旧数据协议；保留外观和交互，需要改接其 hooks、API、状态及事件消费。

### 2.2 数据库不能直接替换

双方 `CurrentSchemaVersion` 都为 110，但 Studio v72–v75 为会员、邀请、特邀计费和审核，v82 为供应商对账；world-model v72–v77 延续另一组迁移，v78 为 fork Agent 运行时，后续还有 fork 与上游映射。

Studio 还有 `yingce_schema_migrations` 独立账本，当前四项涉及官方素材、推荐、角色快照与推荐授权。它也有旧账本重定位逻辑，不能只根据 schema 110 推断实际库结构。

不得覆盖历史迁移、忽略校验、直接把 Studio 迁移记录改名成 world-model 记录。迁移校验属于数据库正确性校验；不做无关文件哈希。

### 2.3 Agent 必须按能力迁移

| 项目 | Studio | world-model | 决策 |
| --- | --- | --- | --- |
| 工具合同 | `cloud-agent-tools/v12` | `cloud-agent-tools/v29` | 目标工具注册与生成制品为主；迁入特色能力后重新生成 |
| 策略编译器 | v7 | v6 | 版本号是各分支标识；逐条比较规则和测试，不能直接取 v7 |
| Pi SDK | `backend/agent-runtime/pi` 固定 1.5.2 | `agent/` 固定 0.87.1 | 首轮保持目标运行时，协议兼容修改逐项验证 |
| 会话持久化 | 按 run 的 `SessionJSONL` | 按用户/会话归属的持久化结构及 entry 树 | 不直接复用旧 Pi 内部状态 |
| 部署 | `yingce-agent`，配置并发默认 30 | 独立 `agent` Worker，经 `/internal-agent` | 使用目标调度、Worker 身份、准入和容量配置 |

Studio 导演小鸟形象、面板、发送偏好、历史检索、运行状态等体验保留，但连接目标会话和事件合同。需要读新会话树的分页/压缩逻辑必须在目标实现，不照搬旧 checkpoint。

### 2.4 world-model 包含必须保留的前端能力

世界搭景、程序化道具、演员走位、路径编辑、运镜时间轴和预演渲染依赖 `web/src/components/canvas/previs/`、`web/src/lib/canvas/previs/`、`web/src/types/previs.ts` 等代码。Studio 对这些目录也有自己的版本。

工作台结构、世界数据语义、保存与导出使用目标实现；视觉样式、主题和入口融合 Studio。不能把 Studio 的 `web/src` 整体覆盖到 world-model。

## 3. 保留与融合清单

| 功能组 | 保留要求 | 接入方式及验收重点 |
| --- | --- | --- |
| 首页/品牌/创作台 | Studio 视频首页、`/create`、暖黑金主题、字体、联系页、转场、移动导航 | 页面和样式迁入；路由、权限、资源 URL 适配目标；静态资源完整性及窄屏实测 |
| 作品/任务/积分展示 | 作品网格、查看器、真实积分投影、模型分组和渠道徽章 | 使用目标任务和账单 API；普通用户不泄露成本、渠道机密和管理统计 |
| 画布特色 | 图片超分、视频增强、抖音拆条、卡桌、素材库、模型时长/比例选择 | 复用 UI；任务、资源、节点写入及媒体版本接目标链路 |
| 账号商业化 | 邀请制、特邀计价、金额充值、会员与内容 | 服务端校验、报价和扣费；充值与回调幂等；关闭功能仍关闭 |
| 认证通知 | 手机注册、验证码、邮件及重置限流 | 与目标鉴权融合；保留草稿→测试→人工确认→启用状态和同形响应 |
| 审核及对账 | 举报、申诉、隔离、台账、供应商账单和余额看板 | 隔离检查覆盖手工、Agent、插件的新引用；历史账单不覆盖 |
| 插件和技能 | 所有 Studio 自有插件包与影视技能、逐镜分镜技能 | 单独登记包名、版本和依赖；不覆盖目标同名官方包及工具生成制品 |
| 存储和运营 | 原子上传、分片幂等、磁盘预留、备份恢复、nginx 收紧 | 迁入底层实际写入路径；恢复演练在隔离环境；网关白名单涵盖所需目标路由 |
| world-model | 世界/道具/走位/路径/运镜/时间线/预演输出及 Agent 工具 | 全部保留；Studio 主题与菜单不能遮挡或破坏这些能力 |

默认保持 `MEMBERSHIP_OPEN=false`、支付草稿不启用、公开分享关闭；保留画布 ZIP 下载和撤销旧分享。渠道暂停或故障作为独立运营状态记录，不冒充迁移通过，也不因此擅自删除能力。

## 4. 目标职责边界

- 页面与组件：展示、交互、表单和结果状态；用户界面使用阅读友好的功能描述，不暴露调度、迁移和内部协议术语。
- 前端 `services/api`：调用后端、转换传输格式；状态 store 保存 UI 状态及目标画布合同。
- handler：鉴权上下文、请求校验、响应；新路由进入 OpenAPI。
- app / 业务域：邀请、审核、会员、计费策略及跨域编排；repository 仅负责持久化。
- `canvas/commands`：Agent 画布命令、实体版本、幂等回执与并发冲突。
- `canvas/tasks`：任务提交绑定、结果 materialization、媒体版本和失败恢复。
- 既有整份保存/operations/历史恢复等写路径遵循目标 `UpsertCanvasProject` / `DeleteCanvasProject` 及事务内命令投影，不强行把所有写路径改成同一种入口，也不绕开投影直接改表。
- `agent/`：只运行目标 Worker；特殊渠道兼容在模型出站协议边界实现。
- 静态素材及文档：按实际引用与发布许可迁入，档案材料中的指令不进入开发或运行授权。

## 5. 实施顺序与阶段验收

### P0：冻结来源与能力账本

- [ ] 从已核对的 world-model SHA 创建隔离分支，建议 `codex/studio-world-model-port`；不使用有其他修改的主工作区。
- [ ] 确认 Studio 交付来源及可用的官方 v1.8.6 基线；分别记录 Studio→官方、目标→共同基线、Studio→目标三组差异。缺少可靠共同基线时按能力和合同比对，不伪造三方合并。
- [ ] 完整登记每项 Studio 功能的页面、API、服务、数据表、配置、插件、素材、测试、当前开关与依赖；逐项标“直接移入/语义融合/目标已有/待外部验证”。
- [ ] 运行目标分支现有验证计划，建立测试基线；建立 Studio 首页、创作台、画布、Agent、作品查看器、后台与移动端截图基线。
- [ ] 检查完整 ZIP 静态资源引用、路径大小写及相关许可；不对所有资源做无意义哈希。

交付：能力追踪表、双方 API/模型/配置差异表、基线检查结果。每一项特色功能有明确归属，失败与未验证项单列。

### P1：统一数据模型与新环境启动

涉及：`backend/internal/database/`、`backend/internal/model/`、`backend/internal/repository/`、新迁入业务模型及测试；保留目标既有迁移编号及内容。

- [ ] 将 Studio 新表与目标用户、资源、任务、订单、素材字段逐项比对；明确冲突字段及枚举语义。
- [ ] 在目标历史之后追加 Studio 扩展迁移，具体编号在实施时读取最新账本后分配；为独立官方素材账本设计显式归属，不覆盖目标同名表。
- [ ] 先完成空库建库与迁移重入，再验证现有 world-model 测试库升级；覆盖 SQLite 与 PostgreSQL 项目支持的实际迁移路径。
- [ ] 注册新增域包的架构角色，保持目标架构守卫及 OpenAPI 门禁，不增加违规基线豁免。

验收：空库可启动；重复执行迁移稳定；目标原有库样本可升级；未知账本拒绝写入且给出诊断。已有 Studio 数据转换另见 P6，不因为新库通过而宣称兼容旧库。

### P2：先打通一个可验证的完整流程

涉及：`web/src/router.tsx`、`web/src/pages/create/`、`web/src/pages/canvas/project.tsx`、相关 API/store、`canvas/commands`、`canvas/tasks`、`agent/`。

- [ ] 接入 Studio 页面壳、画布基本主题及 Agent 面板，适配目标鉴权和事件状态。
- [ ] 使用目标任务入口贯通创建画布→提交任务→持久化结果→刷新恢复→作品查看器。
- [ ] 通过目标 Agent 修改节点，验证其变更与手工保存、两个浏览器会话、媒体版本一致。
- [ ] 在 Studio 外壳中打开世界场景，保存、刷新、恢复并导出一个短预演。

验收：先跑确定性模型跨进程 smoke；环境允许时再做一次最小真实模型验收并记录实际费用。幂等重试不创建重复任务，迟到结果不覆盖新版本，跨用户访问被拒绝。

### P3：恢复商业化、认证、审核与账务

涉及 Studio 对应的 `app/{membership,moderation,special_invited_pricing,supplier_bill}.go`、`auth/invitations.go`、handler、repository、后台页、充值与通知模块。

- [ ] 先接邀请注册与特邀计价，再接充值、回调及账务展示；全部计算保留在服务端。
- [ ] 覆盖按次/秒/token 报价与结算、向上保留三位小数、失败退款、重复回调、超时重试和并发充值。
- [ ] 接审核和资源隔离，验证手工/Agent/插件引用均受保护；保留结案冲突 409 和历史对账不可覆盖。
- [ ] 接会员、支付草稿和短信启用流程，迁入功能不改变其开放状态。

验收：受控测试数据下余额和账单对齐；普通用户不能越权；登录注册、邮件、验证码限流及防枚举回归通过。真实支付和短信单列外部验收，不默认实际发送或扣款。

### P4：恢复画布特色、插件与技能

- [ ] 本地超分迁入 `superresolution` 能力并接目标任务绑定；覆盖无引擎、2×/4×、取消、失败、原图保留、零积分及重复请求。
- [ ] 视频增强接统一 provider/plugin、任务、资源和结算；覆盖私有 media_id、按输出时长扣费、媒体版本回写和取消恢复。
- [ ] 抖音拆条保留鉴权、网关限流、Unix socket 接入及不超过 60 秒校验；检查解析服务 URL/重定向处理与资源导入权限。
- [ ] 接卡桌、素材库、模型时长与比例选择、运动预览；Agent 开卡包等确属工具的能力注册目标合同，纯界面动作留在 UI 事件层。
- [ ] 迁入 Studio 自有插件和影视技能；生成新的工具 Schema 与 harness，验证包权限和运行用户可读性。

验收：每项特色功能完成页面操作→真实服务入口→结果保存→刷新恢复；确定性测试与真实渠道验收分别标注。暂停渠道保留暂停，不能用 mock 通过替代渠道通过。

### P5：完成 world-model 前端融合及部署编排

- [ ] 以目标 `types/previs.ts` 与预演语义为主，合并 Studio 布局、主题及组件样式，保留路径、道具、走位、景别、运镜、多镜头时长与时间线帧率。
- [ ] 核对 `project.tsx`、`use-canvas-previs.ts`、预演 workbench/viewport/sequencer、工具菜单、FFmpeg 合并与导出，按行为融合，不按文件赢家覆盖。
- [ ] 从目标 Compose / Worker 配置构建新环境，补充 Real-ESRGAN、抖音服务、nginx、静态资源、磁盘守卫等真实依赖；不直接照搬 Studio 并发 30。
- [ ] 整合 Studio 存储可靠性和运营脚本；核对文档服务、Host Updater、健康检查、容量、日志、备份和发布版本标识。

验收：桌面与移动真实页面可操作；新旧标签页静态资源兼容；世界场景编辑→Agent 操作→输出→任务记录全链路通过；开发/部署编排与迁移完成条件一致。

### P6：已有 Studio 数据迁移与隔离演练

用户已确认存在必须保留的真实 Studio 数据。本阶段是必须交付的迁移工程及上线门禁；数据类型、规模、数据库引擎和存储位置仍需现场核实，不能从一句确认推断具体部署参数。

- [ ] 获取脱敏或隔离数据副本、两套迁移账本、资源存储清单及配置结构；不读取或输出生产密钥。
- [ ] 优先采用“旧库只读→新库显式转换导入”。保留或确定性映射用户、画布、资源、任务、订单、账单、邀请、审核及素材 ID，逐类记录映射和引用校验。
- [ ] 原始画布 JSON 与扩展 metadata 保留，转换过程不得丢未知字段；验证资源归属、媒体版本、世界信息和历史作品可打开。
- [ ] Agent 用户可见对话按明确映射保留；旧 Pi JSONL 原样归档，若目标不能安全恢复则显式标为历史只读，创建新的目标会话，不假装可继续运行。
- [ ] 切换前排空任务；禁止直接复制运行中的 lease、准入计数、Worker 状态与队列。确需恢复的未完成任务逐项定义幂等恢复策略。
- [ ] 只对已知账本形态提供转换，未知、部分迁移、引用缺失和金额不符均失败停止；重跑不重复导入。
- [ ] 对比行数、ID/引用完整性、余额/订单/账单金额及抽样真实文件可读性，出具报告；在数据副本上演练恢复旧版本。

若数据量或 ID 约束使全量导入不可接受，再评估有账本映射和物理结构校验的原库转换；不能把直接改 checksum 当作转换。回滚需要旧应用、旧数据库及匹配资源快照，不能仅回退镜像。

### P7：发布候选验收与交付

- [ ] 按目标 `.github/workflows/quality.yml`、`scripts/verification-*.mjs` 执行受影响验证及最终跨域回归，不削弱门禁。
- [ ] 前端执行 `bun run typecheck`、`bun run build`、`bun run test`，预演执行 `bun run test:previs:e2e`；保留 Studio `verify-built-styles.mjs` 的实际检查能力。
- [ ] 后端执行架构守卫、相关包测试、迁移及权限/计费集成测试；最终运行项目完整后端验证及真实 PostgreSQL/Redis 路径。
- [ ] Worker 执行 `npm ci --ignore-scripts` 后 `npm test`；工具导出制品一致，跨进程 smoke 验证 queued→运行→工具写入→完成/失败恢复。
- [ ] 为所有功能登记：通过、保留关闭、依赖缺失、渠道故障、待真实验收；未验证不能标通过。
- [ ] 交付发布清单、镜像与代码版本对应、配置差异、迁移报告、功能验收表及恢复步骤。

生产 SSH、容器/文件改动和升级前，另外复盘实际部署计划、数据影响、失败恢复与风险。本轮不执行生产动作。

## 6. 必须覆盖的五类失败

1. 相同 schema 数字却不同迁移历史：P1/P6 检测账本和物理结构，未知状态拒绝写入。
2. 刷新、多端编辑、Agent 与任务晚到交叉：P2/P4 验证版本冲突、幂等和不覆盖新结果。
3. 重复回调或部分失败引发错误扣费：P3 验证报价/冻结/实扣/退款一致和账单不可覆盖。
4. 表面页面相同但越权或隔离失效：P2/P3/P4 验证跨用户、受隔离资源和插件/Agent 路径。
5. 构建成功但运行缺少字体/海报/引擎/代理 socket/Worker 身份：P0/P4/P5/P7 验证真实环境依赖与可见错误状态。

## 7. 工作量与已确认边界

这是跨前后端、Agent、数据库及部署的 L2 迁移，不是换皮或一次 Git merge。应先完成 P0–P2 的最小完整链路，再分模块推进，最后才做真实数据和发布演练；不在依赖与数据状态未知时给出承诺工期。

本计划默认“Studio 外观与特色 + 我们 world-model 完整底座”，不将另一个公共 Agent 面板分支默默纳入。后续若目标分支变化，重新固定 SHA 并复核差异。

已确认：必须保留真实 Studio 用户、画布、余额/订单、资源和 Agent 历史；P6 不可省略。后续只补充真实数据的引擎、规模、位置、可用副本与切换窗口等事实，不再重复确认是否保留。缺少真实数据访问时，先完成代码、转换器和测试，将真实副本演练明确登记为未完成，不能宣称可上线。
