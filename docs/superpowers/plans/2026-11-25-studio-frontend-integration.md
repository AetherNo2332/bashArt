# Studio 前端剩余增量合入计划

> 实施时按下列任务逐项验收和提交。项目级设计见 [Studio → world-model 迁移设计](../specs/2026-11-24-studio-world-model-design.md)。

**目标**　把上传的 `Studio-source-4b9b4930.zip` 中已经接入页面的二开前端能力，按功能合入 `codex/studio-world-model-port`。本计划补充 [原移植计划](2026-11-24-studio-world-model-port.md) 的前端后续工作。

**基线**　目标为 `75d63059aa89d38f3370569695ea350d60efecb3`，已部署的前端源码对应 `c50ed79cc`。上游参照为 ddcat `v1.8.6`，提交 `f33c39c0dfd8853f2b2c89c7dee15028ef54bb4e`。比较顺序是先找 Studio 相对 ddcat 改过的行为，再核对目标分支是否已有等效能力。

**架构**　沿用目标分支的 React 路由、组件、`services/api/http`、功能开关和 Go 服务。Studio 组件按业务入口逐项接入。服务端负责权限、任务、报价、扣费、恢复和资源写回。世界搭景、时间线、Agent Worker 及协作、分镜确认写回继续使用当前实现。

## 范围与顺序

| 批次 | 可交付成果 | 依赖 |
| --- | --- | --- |
| 1 | 内容审核台、供应商账单面板、邀请码管理与注册 | 已有后端。邀请策略需随注册设置公开给表单 |
| 2 | 手机导航、项目转场、作品查看器、画布任务恢复、右侧 Studio Agent 面板、发送偏好与视频比例图示 | 当前工作区、主题和任务状态，Studio 源码包的 Agent 组件与样式 |
| 3 | 片场灵感卡桌、运镜预览、火山人物入口 | ZIP 中的资源及许可清单、当前画布插入和资源引用入口 |
| 4 | 图片 AI 超分、抖音同款拆条 | 各自的服务、运行环境与任务边界，可独立交付 |
| 5 | 直充与特邀计费、短信启用向导、供应商余额、二春渠道差异 | 当前支付／模型合同及可用的沙箱、渠道或引擎 |

已合入的电影首页和六语切换、黑金主题、联系二维码、前台举报页、会员页及后台内容编辑，只纳入回归。会员购买需要单独确认开售。公开分享按当前产品策略继续走现有入口，Studio 的 ZIP 下载交互可单独复用。

相对深度视频、双图对比、微信登录、MCP、官方素材管理与推荐审核、站点流量、模型批量改价、剪映草稿预览属 ddcat 上游能力。目标有缺口的项目可以按上游合同单独补齐。本计划只把「火山人物」使用的最小官方素材读取和引用合同列为功能依赖。开发首页实验页和未接入生产页面的创作会话同步原型留在源包。

## 实施约束与回归重点

- 每批用目标分支正常入口验证，可独立提交和回退。现有工作树中的 `backend/internal/model/models_canvas_history.go` 和 `backend/internal/canvas/repro_studio_migration_test.go` 是其他工作，提交时按路径核对。
- 共享宿主优先复用现有组件。路由涉及新增直达路径时，同时更新侧栏权限和 `nginx.conf` 的 SPA 白名单。移动端、主题和字幕修改要通过真实组件验证，覆盖六语布局、窄屏、键盘和减少动态效果。
- 管理权限以服务端为准。审核状态冲突应重新读取案件，邀请码明文只在创建回执中展示，账单写入记录不可覆盖。
- 刷新、切画布、切账号和迟到回执都要验证。生成结果对应提交时的节点与版本。状态待确认时走查询入口，重复提交和重扣交给服务端防止。
- 外部渠道错误要显示真实状态。缺引擎、解析服务、支付方式或渠道凭据时，功能按可用性关闭或显示不可用。生产实际扣费、发短信、启用配置和切换容器须依据对应发布任务授权。

## 批次 1　接通已有后端

### 1.1 内容审核与供应商账单

- [x] 依据 Studio 审核工作流，用目标后台组件实现 `web/src/pages/admin/moderation/moderation-page.tsx`，接入 `web/src/router.tsx`、`web/src/pages/admin/components/admin-shell.tsx` 和 `nginx.conf`。复用 `web/src/services/api/moderation.ts`。案件列表、证据、巡查、隔离／解除、结案和导出使用 `backend/internal/handler/moderation.go` 的合同。证据走受权的案件资源入口。
- [x] 在 `web/src/pages/admin/components/api-log-detail-drawer.tsx` 加供应商账单面板，并在 `web/src/services/api/supplier-bills.ts` 接 `GET/POST /admin/api-logs/:id/supplier-bills`。字段和返回值以目标 `backend/internal/app/supplier_bill.go` 为准。导出使用服务端已返回的记录。
- [ ] 用管理员和普通用户实测 `/safety` 提交举报、后台查看与结案、非管理员访问受限。两个管理员处理同一案件时，后提交方看到冲突并能刷新。同一业务身份重复登记账单应显示服务端 409，刷新后仍只显示原记录。审核和对账可各自提交。

### 1.2 邀请码与注册

- [x] 将邀请码标签接入 `web/src/pages/admin/users/users-page.tsx`，新增 `web/src/services/api/invitations.ts`。按 `backend/internal/handler/invitations.go` 接列表、创建、使用记录和撤销。明文展示限于本次创建弹层。
- [x] 在 `backend/internal/auth/auth.go` 的 `PublicAuthSettings` 和 `web/src/services/api/auth.ts` 增加 `invitationRequired` 合同，注册请求透传 `inviteCode`。复用 `/register` 与登录补全共享的 `web/src/components/auth/auth-login-form.tsx`。邀请模式打开时必填，关闭时允许提供有效码，首用户初始化以服务端引导策略为准。验证码票据与邀请码校验沿用各自服务端合同。
- [ ] 本地开关两态分别验证。覆盖有效码、过期、撤销、用尽、重复提交、首用户引导。普通用户无法读取管理接口，关闭邀请模式时现有注册路径可用。实际开启线上邀请内测作为独立配置变更。

### 第一批本地验收

- TypeScript 检查、生产构建、23 项 Web 专项测试及 Go 认证、审核、账单、OpenAPI 回归通过。构建仍提示现有的大分块和重复导入警告。
- 隔离实例经 HTTP 验证管理员和普通用户权限、举报到结案、旧版本处置返回 409 后可刷新、重复账单返回 409 且原记录保留。Vite 预览验证审核、用户管理和注册直达地址返回应用入口。
- 邀请注册经 HTTP 验证首用户引导、有效码、用尽、过期、撤销、缺码和无效码，关闭邀请开关后可直接注册。Go 回归覆盖邀请模式下第三方新身份不能自动开户、已绑定身份仍可登录，以及关闭该模式后的 OIDC 私有组准入。
- 浏览器环境未能启动，真实页面交互、双管理员会话和移动端验收待补。全量画布与 Worker 回归及生产发布留待集成验收。

## 批次 2　合入用户交互

- [ ] **手机导航和转场。** 从 `workspace-mobile-nav.tsx`、`workspace-mobile.css` 和 `use-workspace-entry-transition.ts` 取实现，适配 `web/src/components/layout/app-top-nav.tsx`、`web/src/pages/projects/index.tsx`。复用目标移动抽屉和路由装载组件。窄屏验证返回、菜单焦点、系统安全区、键盘弹出和画布工具操作。减少动态效果或按 Escape 时可直接完成导航。
- [ ] **作品查看器和创作台。** 在 `web/src/pages/tasks/index.tsx` 接 `TaskWorkViewer`。保留当前任务诊断、重试、查上游、下载和回画布入口。积分展示取当前接口的实际、冻结、退款或待核对字段。创作台复用已有最近作品、灵感和历史抽屉，仅接入 Studio 的浏览布局与页内登录。验收从作品打开、下载、转到画布，以及失败任务回详情重试。
- [ ] **画布工程下载。** 在现有分享弹窗内复用 Studio 的 ZIP 下载交互，导出继续走目标画布打包服务，分享与撤销依据当前分享策略展示。验收在分享可用和关闭两种配置下下载并重新导入画布，核对节点、素材和引用关系。
- [ ] **视频比例和任务恢复。** 在 `web/src/components/video-settings-panel.tsx` 与 `web/src/pages/create/creation-workspace.tsx` 接图示选择，比例、默认值和校正使用目标 `model-capabilities`。在 `web/src/components/canvas/canvas-node-status-content.tsx` 和画布已有恢复逻辑接「同步中／待确认／重新查询」。覆盖切模型后的旧比例、刷新中的异步任务、查询超时、旧回执在新版本之后抵达。
- [x] **画布右侧 Studio Agent 面板。** 以用户提供的 `Studio-source-4b9b4930.zip` 和截图为准。从源码包 `Studio/web/src` 下的 `components/canvas/canvas-agent-welcome.tsx`、`canvas-cloud-agent-panel-parts.tsx`、`canvas-cloud-agent-chat-ui.tsx`、`canvas-cloud-agent.css`、`pages/canvas/studio-canvas-material.css` 和 `lib/canvas/agent-appearance.ts` 提取面板结构、主题样式和品牌配置，适配当前分支的 `web/src/components/canvas/canvas-cloud-agent-panel.tsx`、`canvas-agent-welcome.tsx`、`canvas-cloud-agent-composer.tsx` 和 `canvas-cloud-agent.css`。范围包括面板顶部会话栏、Studio 头像和品牌文案、黑金双列欢迎卡片、底部输入区与工具布局。头像与文案接入现有后台外观配置，新增界面文案走现有翻译体系。
- [x] **欢迎卡片接线。** 「选择技能」打开现有技能入口。「从灵感构想故事」「一起梳理当前画布」「打磨提示词」「拆解剧本分镜」复用输入草稿入口，由用户确认后发送。梳理卡展示实际节点数，空画布时禁用。
- [x] **Agent 发送偏好。** 从 Studio 同名组件迁移快捷键选择，在 `web/src/components/canvas/canvas-cloud-agent-composer.tsx` 接 `Enter` 或 `Ctrl/⌘ + Enter`，作用于开始新轮时的发送。运行中的排队、插话和停止沿用当前规则。
- [ ] **Agent 面板浏览器验收。** 桌面按截图核对会话栏、卡片与输入区，窄面板验证卡片可读、内容可滚动、输入和发送可达，键盘可操作全部入口。覆盖空会话、历史会话和运行中的面板状态。联调输入法组合输入、换行、运行中插话、子代理、开启新一轮时上下文读数连续性及分镜确认后写回。
- [ ] **界面细节。** 以当前设计系统承接 Studio 的导航、工具搜索、模型来源展示及作品卡交互。核对后台和普通用户的模型来源信息。真实设备验收记录挂到 `web/src/pages/settings/diagnostics-panel.tsx`，区分用户手工记录与浏览器能力检测。每项可单独提交。

Agent 面板的本地构建和 58 项专项测试已通过，覆盖欢迎卡填入草稿、技能入口、账号隔离的发送偏好、输入法组合事件、运行中键盘语义、上下文读数、会话同步及分镜确认和写回。头像已打包为独立的 WebP 资源。真实浏览器布局及 Worker 联调待验。截图中的连接器入口依赖目标分支尚未接入的连接器功能。

## 批次 3　创作资产与灵感

- [ ] 在 ZIP 的 `web/public` 中按入口列出电影海报、主题素材、字体及运镜预览文件，随来源及许可逐项验收。按页面懒加载和按需取图核对首页及画布首屏。资源引用以生产构建内实际可取为准。
- [ ] 将 `web/src/pages/canvas/film-cards/` 接入当前 `web/src/pages/canvas/project.tsx` 的工具入口。先交付海报、静态卡包与按用户隔离的本机卡册。AI 萌友走当前模型选择及任务服务。若加入 Agent 开卡，沿用当前 Go 工具合同并重新导出 Worker schema。验证开包、入册、刷新、账号切换和海报署名。
- [ ] 在 `web/src/components/canvas/canvas-workspace-tool-panel.tsx` 接运镜预览，资产加载和播放保持独立于世界模型的真实运镜路径。验证资源缺失时工具仍可选，预览返回画布后拖动、缩放正常。
- [ ] 「火山人物」入口接 `web/src/pages/assets/index.tsx`。先核实目标官方素材列表和引用 HTTP 是否可用，需要补齐时移植最小的只读列表与授权引用，不顺带引入整套审核和素材后台。重复添加复用同一引用，验证跨账号读取限制、素材撤下和分页。

## 批次 4　媒体任务

- [ ] **图片超分。** 从 Studio 的 `canvas-super-resolution-dialog.tsx` 和 `services/api/super-resolution.ts` 取交互与能力查询。Go 端在当前任务管线接 Real-ESRGAN，支持 2×／4×、照片／动漫与服务端能力报价。输出走当前画布任务绑定、媒体版本与写回服务。验收无引擎不可提交、同一请求重复提交只创建一次、取消／失败后保留原图、刷新可恢复，以及不同模型档位的真实图片输出。
- [ ] **抖音拆条。** 将对话框挂到现有画布工具入口。服务端验证素材使用权限及 1–60 秒范围，解析和下载地址及重定向沿用目标出站安全校验。复用目标资源上传和新增节点命令。测试链接失效、解析不可用、范围越界、导入后刷新和重复操作。解析服务部署和图片超分各自独立。

## 批次 5　支付、短信与渠道

- [ ] **积分直充与特邀计费。** 在 `web/src/components/layout/workspace-wallet-modal.tsx` 和 `web/src/services/api/payments.ts` 接金额选择和服务端报价。Studio 的预设为 6／10／50／100／200／500 元，自定义 1–10000 元，精度到分。汇率、计费身份、资费精度、实际扣费和退款以服务端合同为准。验证边界金额、报价与实扣一致、重复回调不重复入账、退款后余额对齐。支付 sandbox 与会员开售分开。
- [ ] **短信向导。** 接 `web/src/pages/admin/settings/sms-settings-page.tsx`，沿用当前验证码与通用认证入口。实施顺序为草稿、通道启用、试发、人工确认送达、开放手机号注册。验证无模板、无凭据、测试失败、限流和登录回退；试发需独立的测试通道。
- [ ] **余额与渠道差异。** 从 Studio 余额页提取账户余额、Key 额度和手工记录三种展示。渠道接入可独立启用，余额查询失败保留查询状态和时间。核对 Studio 二春视频增强的私有 `media_id`、输出帧率和按输出长度报价与当前已有实现的差异，仅移植缺失合同。覆盖同一任务的报价、写回、刷新恢复和供应商失败。

## 合入与验收

- [ ] 每个子任务先写下入口、使用角色、所需后端合同与预期结果。对高风险路径补专项回归，使用 `cd web` 后的 `bun run typecheck`、`bun test <相关测试文件>`。首批在 `backend` 运行 `go test ./internal/auth ./internal/handler ./internal/app -run 'Test.*(Invitation|Moderation|SupplierBill)' -count=1`，新增接口核对 OpenAPI。每批结束运行 `bun run build`。
- [ ] 在隔离环境启动真实前端、后端和 Worker。桌面与手机尺寸覆盖本批交付，预演和任务路径使用已有 `bun run test:previs:e2e` 及真实页面验证。固定回归为「打开旧画布 → 搭景与运镜 → 时间线编辑与回写 → Agent 多轮与上下文读数 → 局部拆镜确认后落表」。已有全量失败要复跑并确认归因。
- [ ] 合入目标前，在干净的集成工作树按实际合入基准运行 `bun scripts/verify-before-push.mjs --base <集成起点>`。每批记录静态、隔离环境及真实外部依赖的验收状态。范围合同有限的外部功能可以保持关闭，由后续验收单决定启用。
- [ ] 发布如仅涉及前端，保留前一版前端镜像和配置，按现有 Compose 单独发布 Web。接口有变化时先验证新后端兼容当前页面，再发布 Web。涉及 schema 的任务验证空库及旧库升级，并单独记录恢复条件。上线后核对 `/`、`/create`、画布直达、后台路由、就绪接口和 Worker 状态。
