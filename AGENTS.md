# AGENTS.md

本文件是影策仓库中 AI、自动化工具和协作者的工作约定。用户当前任务优先于本文件；本文件优先于个人习惯。所有结论应能回溯到代码、配置、测试、日志或文档，不用历史印象替代现状。

**架构现状以 `docs/design/architecture-current-state-2026-12-11.md` 为准**（角色划分、依赖守卫、各包内部分层、已废弃叙述清单）。本文只写规范与约定；两者冲突时以代码、守卫和该文档为准。

## 1. 项目边界

影策（`ddcat-ai/open-ai-canvas`）是面向 AI 影视与短剧创作的工作台，当前仍在快速开发。公开接口、数据结构和部署配置可能直接调整；除非任务明确要求，不为旧字段、旧 API 或旧数据增加兼容层。

| 单元 | 技术栈 | 入口 | 责任 |
| --- | --- | --- | --- |
| `web/` | Vite、React 19、TypeScript、React Router、Ant Design、Tailwind、Zustand、TanStack Query | `web/src/application.tsx`、`web/src/router.tsx` | 工作区 UI、画布交互、浏览器缓存、API 调用和模型协议适配 |
| `backend/` | Go 1.25、Gin、GORM、SQLite/PostgreSQL、Redis 协调 | `backend/cmd/server/main.go` | 登录、权限、业务 API、任务队列、资源、模型中转和后台管理 |
| `agent/` | Node 22、TypeScript、Pi Agent SDK | `agent/src/server.ts` | 云端 Agent Worker：经 `/internal-agent` 领取运行、调用模型与工具；不连数据库、不对外监听 |
| `docs/` | Next.js、Fumadocs、MDX | `docs/content/docs/` | 面向用户和开发者的专题文档；构建配置见 `docs/source.config.ts` |
| `scripts/` | Bash、Python、Go、Node | `scripts/changelog.mjs` | 发布、验收和运维辅助脚本；不参与运行时，改动需保证在 CI 的 Ubuntu 环境可执行 |

根 `Dockerfile` 构建前端静态镜像；`nginx.conf` 托管 SPA 并代理后端。`docker-compose.dev.yml` 是源码热更新开发编排，根 `docker-compose.yml` 与 `docker-compose.local.yml` 是本地构建运行。服务器默认使用官方 Release 镜像、`docker-compose.deploy.yml`（postgres、redis、migrate、backend、agent、web、docs）和宿主机 Host Updater，见 [Docker 部署](docs/content/docs/overview/docker.mdx)。

## 2. 开始工作前

文档站独立交付：`docs/Dockerfile` 构建镜像，`docs-images.yml` 按公开文档输入自动发布，`docs-deploy.yml` 在显式配置后部署官方实例。生产经 web 网关访问同域 `/docs`，管理员用 `scripts/update-docs.sh` 经 Host Updater 单独更新/回退，不能为文档失败重启业务或恢复数据库；合同见 `docs/content/docs/backend/docs-deployment.mdx`。

### Agent 本地开发

云端 Agent 是独立进程：`agent/` 的 Node Pi Worker 只经后端 `/internal-agent` 领取 `engine=pi` 运行，模型调用、工具执行、审批、计费与画布写入都回 Go 后端校验。后端只在 `CANVAS_AGENT_INTERNAL_TOKEN`（≥32 字符）存在时挂载 `/internal-agent`，并用 `CANVAS_AGENT_WORKER_ID` / `CANVAS_AGENT_WORKER_TOKEN` 首次引导 Worker 身份；缺 token 时新运行停在 queued。

- 完整联调用 `docker compose -f docker-compose.local.yml up -d --build`（web、backend、agent、docs）；根 `docker-compose.yml` 的 agent 在 `pi` profile 下，需显式 `--profile pi`。
- 宿主机单独运行 Worker：`cd agent && npm ci --ignore-scripts && npm run build && npm start`，配置项以 `.env.example` 和对应 Compose 为准；不要复制生产凭据到开发目录。
- 工具合同制品在 `agent/harness/`，由 `go run ./cmd/export-agent-tool-schema` 生成；改合同后同步制品，CI 比对（测试在 `backend/cmd/server/bootstrap`）。

### 其他本地开发说明

1. 先读任务涉及的入口、调用方、配置、锁文件和相邻测试；先理解现状，再决定是否抽象或重构。
2. 用 `rg` / `rg --files` 搜索，优先并行读取相关文件。不为“统一风格”改动无关模块、依赖、格式或用户已有修改。
3. 先形成目标边界：页面、能力包、handler/域包/repository 各负责什么，数据和错误如何流动。新增 helper 必须消除真实重复或隔离明确协议，不能只透传参数。
4. 检查 `git status --short`。不覆盖、不回滚、不清理非本次产生的变更；不使用 `git reset --hard`、`git checkout --` 或宽范围删除。
5. 手工编辑使用 `apply_patch`；默认使用 ASCII，业务中文或已有 Unicode 文件除外。注释只解释非直观算法、核心入口、安全边界和降级原因。

## 3. 目录职责和依赖方向

### 后端：四类语义角色 + 五类技术角色

角色在 `backend/internal/architecture/package_roles.go` 显式登记，子包继承顶层角色；未登记的新顶层包直接失败。完整包清单、各包内部子包与分层模式见 `docs/design/architecture-current-state-2026-12-11.md`。

- **`foundation`**：无业务语义的共享基础设施、错误、协议、构建合同（13 包）。
- **`capability`**：一条规则、一个来源、多消费方（`task`、`authz`、`identity`、`auth`、`billing`、`assets`、`generation`、`provider`、`eventbus`、`eventsync`、`skills`、`policysettings`、`taskadapters` 等 43 包）。
- **`business_domain`**：拥有垂直产品的数据结构与写路径（`canvas`、`drama`、`shortplay`、`ecommerce*`、`project`、`creationplatform`、`platform`、`canvascommand` 共 11 包）。
- **`agent`**：Agent 运行时第三根（根 `ports.go` + 45 个直接子包）；不得 import 任何 business_domain 包，业务适配器放 `canvas/agentadapter`、`project/agentadapter`、`taskadapters/*`。
- **技术角色**：`handler`（入参、鉴权上下文、调窄端口、统一响应）、`service`（纯别名层）、`repository`（GORM）、`model`（结构/枚举，不得 GORM 写）、`database`（连接与迁移）。

调用链：`HTTP -> handler -> 窄端口 -> 域包 -> repository/model`；需要模型上游时由域包进入 `protocol` / `generation` / `outbound`。组合根唯一在 `backend/cmd/server`（`bootstrap` 受 G5–G8 棘轮：文件清单与总行数只减不增、禁止新增 `stepXX`、终态 20 文件 / 2,500 行）。

`internal/app` **已删除**（step 18）；`internal/service` 直接别名到域包与能力包门面，不再经 `app` 转发。新增接线写在 `cmd/server` 与对应域包，不要重建该目录或等价容器。

### 后端架构守卫（`backend/internal/architecture`）

AST 扫描全部生产 Go 代码（排除 `_test.go`、`testdata`、`third_party`）：函数（含闭包）≤120 行、圈复杂度 ≤20；依赖方向（handler 不直连 repository/database，repository/model/域包不回头 import handler/service）；capability 与 agent 包不得 import business_domain、`agent` 根或持久化层；`model` 不得 GORM 写；门面只允许别名/字面量/单 return 透传；handler 不得 import `gorm.io/gorm`、`gorm.io/driver/*`、`database/sql`；`service` 全包只允许别名、常量与直接再导出。

所有 baseline（`baseline.json`、`capability_dependency_baseline.json`、`cmd_bootstrap_shrink_baseline.json`、`cmd_composition_ratchet.json`、`app_shrink_baseline.json`、`handler_service_ratchet.json`、`media_ingest_baseline.json`、`baseline-moves.json`）**只能下调或删除**；改善后不下调、新增或增长都会失败。新代码按上限写，不往基线里加条目。

### 前端

- `web/src/pages/`：路由页面及页面私有 hook/组件；页面协调流程，不直接拼装后端协议。
- `web/src/layouts/`：路由级布局、全局浮层和页面壳；不要在页面重复设置全局 body 状态。
- `web/src/components/`：真实跨页面复用的 UI 或交互能力；页面私有组件留在页面目录。
- `web/src/services/api/`：业务 API、模型渠道协议、资源 API；不依赖 JSX、路由或 AntD。
- `web/src/services/`：文件、媒体、同步、缓存和生成任务等跨页面副作用。
- `web/src/stores/`：跨页面状态和持久化配置；页面临时状态留在页面，媒体大对象不进 `localStorage`。
- `web/src/lib/`：纯函数、画布算法、协议转换、设计 token 和可独立测试的基础能力。
- `web/src/styles/globals.css`：变量、重置和必要的第三方覆盖；页面样式优先使用现有 token 或页面样式。

依赖方向由 `web/scripts/architecture-guard.mjs` 守卫（`lib/**`、`services/**` 不得 import `components/**`/`pages/**`/`stores/**`；`components/**` 不得 import `pages/**`），存量冻结在 `web/scripts/architecture-baseline.json`，只降不升。

画布能力层由 `web/scripts/canvas-capability-guard.mjs` 守卫（`bun run capability:check`）：节点尺寸、标签、类型清单、inputKind 分派与合同字段必须经 `capability-manifest.ts` / `generation-contract.ts` 门面读取，不得在 `lib/canvas/`、`pages/canvas/`、`components/canvas/`、`constant/` 重复声明或绕过；存量冻结在 `web/scripts/canvas-capability-baseline.json`，只降不升；报告层只提示不阻断。见 `docs/content/docs/progress/canvas-capability-guard.mdx`。

公共 Agent 面板只有一套完整 UI：`web/src/components/agent/agent-panel.tsx`。画布、短剧和平台通过 `web/src/services/agent/panel-config.ts`、`configs/*` 与 `panel-adapters.ts` 声明标题、文案、模型来源、公共控件和有限扩展；禁止重新注册整套聊天组件或复制消息列表、输入器、历史、队列。业务副作用放适配器，公共目录不得 import 画布 store、画布类型或 `previs` 模块。模型筛选以服务端 `modelRequirements` 为准，默认技能与用户自选技能权限分开处理。

### Agent、插件、CI 和文档

- 修改 `docs/` 前确认内容属于专题文档，而不是把长篇说明重新复制到根 README。目录索引见 `docs/index.md`。
- `docs/` 是独立的 Next.js + Fumadocs 站点：依赖与脚本在 `docs/package.json`（只提交 `docs/bun.lock`），集合定义在 `docs/source.config.ts`，页面在 `docs/content/docs/`。新增页面要同步同目录 `meta.json`，并在根 `.gitignore` 放行该文件（仓库只跟踪显式列出的文档）。本地用 `cd docs && bun install && bun run dev` 预览，推送前跑 `bun run types:check` 与 `bun run build`。
- `.github/workflows/quality.yml` 是 PR 与推送门禁，分区由 `scripts/verification-ci.mjs` 生成（`backend-rest`、`backend-app-1..4`、`web`、`agent`、`payment`、`smoke`、`docs`、`meta`；app 四片=`cmd/server/bootstrap` 测试名等分，rest 为其余包）。backend 跑 gofmt、vet、Agent 工具合同检查与架构守卫；`handler/openapi_contract_test.go` 要求规范无未注册路由、未入规范的公共路由按 `openapi-route-baseline.txt` 精确登记（新路由写进规范）；生产 smoke 用 deploy+build 编排与确定性模型跑真实跨进程链路。`publish-images.yml` 在 main/tag 构建 web、backend、agent 三份镜像。新增门禁或脚本时同步本节与 §8。

## 4. 前端 API 和状态合同

### 后端业务 JSON

业务 API 唯一入口是 `web/src/services/api/request.ts` 导出的 `http`：

- 模块写 `http.get/post/put/patch/delete`，由 `http` 解包 `{ code, data, msg, reason }`。不要再写 `request(apiClient.*)`，也不要再 `axios.create`。
- 二进制或非信封响应用 `http.raw`（CSV、诊断包 zip）。
- `apiClient` 只留给拦截器和 `http` 内部；默认 `VITE_CANVAS_BACKEND_URL || "/api"`、`withCredentials: true`，登录 Cookie 不放进 URL。
- 后端成功响应为 `{ code: 0, data: T, msg: string }`；HTTP 200 不等于业务成功，`code !== 0` 必须抛错。失败时用 `ApiError.reason` / `.code` 判断类型，不解析 `msg`。错误码见 `web/src/services/api/error-codes.ts` 与 `docs/content/docs/backend/http-api.mdx`。
- OpenAPI 3.0 在 `GET /api/openapi.yaml`。不要从规范生成 TypeScript 客户端来替换 `http` 模块。
- API 模块定义并导出接口类型；页面和 React Query 直接接收解包后的 `data`，不重复访问 `.data.data`。
- 查询参数用 `compactApiParams` / `serializeApiParams`；取消请求传 `AbortSignal` 并保留取消语义。
- `FormData` 不手动设 `Content-Type`，让 Axios 生成 boundary。写路径失败必须向上抛，不能 `catch { return defaultValue }`。

### 模型渠道和流式请求

- 自定义渠道 URL/Header 仍由 `custom-channel-relay.ts` 的 `channelRequest` 解析；发出走 `channel-transport.ts` 的 `createChannelTransport`。image / video / audio 只组协议 payload，不再各自 `axios + channelRequest`。
- 自定义渠道必须由登录态后端 `/api/ai/custom` 中转；重建 headers 时清除 `x-goog-api-key` 和旧的 `X-Canvas-Upstream-Headers`，不得把第三方密钥放入浏览器 URL。
- Provider 特有 payload、响应解包和状态机留在对应 `image.ts`、`video.ts`、`audio.ts`；不要塞进通用 `request.ts`。
- 原始 `fetch` 仅用于媒体 blob/data URL、资源、Worker 或 SSE；必须检查 `response.ok`，传对 `credentials` 和 `signal`。
- 文本任务 SSE 是 `GET /api/tasks/:id/text-events`，游标是递增事件 `id`；断线用 `Last-Event-ID` 或 `?after=`，不能把任务 ID 当游标。
- 代理只对文本任务和明确的系统模型事件流路径关闭缓冲/缓存/gzip；不给所有 `/api/` 请求复制长超时和 `proxy_buffering off`。

### 数据、缓存和写路径

- 画布、项目、任务、素材和大 JSON 用带用户 scope 的 `localforage`；`localStorage` 只存小型配置、当前 scope 或 UI 偏好。
- 用户切换时隔离 React Query、localforage 和资源缓存；不能串账号数据。
- 后端不可用时的本地缓存是降级，不代表服务端已保存。UI 必须区分“本地缓存成功”与“服务端持久化成功”。
- 生成、激活、审批、权限、删除、上传、配额、账务和密钥相关操作属强校验写路径；不用空 ID、默认用户、默认权限或默认额度兜底。
- 素材删除先检查项目、画布、任务和其他业务引用；有引用则保留并返回来源，无引用才清理物理对象。物理删除失败不得删除素材记录。

## 5. 后端响应、权限和安全

- Gin 接口统一返回 `{ code, data, msg, reason }`；失败时 HTTP status 与业务 `code` 都应表达真实失败，不把所有错误包装成 200。机器可读原因放 `reason`，见 `docs/content/docs/backend/http-api.mdx`。
- 所有对象读取、更新、删除都在域包校验当前用户和资源归属；管理员权限也在域包校验，不依赖前端隐藏按钮。身份与授权只有一套基础层：`auth` 答“当前请求是谁”，`identity` 提供纯类型，`authz` 负责主体铸造与 target 授权。消费者不得自造 `Principal`/`OwnerScope`/`Capability`/`Grant`，也不得从用户 ID、binding 行、请求正文、metadata 或持久化记录反推 owner；缺失时只能 fail closed。
- 默认拒绝本机、私网和链路本地上游。可信开发主机只能经 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 精确放行；不设“允许全部私网”绕过 SSRF 防护。
- 用户 API Key 存浏览器本地，任务创建时可能提交给自部署后端；只在可信部署和 HTTPS 下用真实密钥。日志、错误上报、URL、localStorage 和持久任务正文不得写入敏感 URL、Cookie 或 API Key。
- 生产必须配 `CANVAS_CORS_ORIGINS`，保持 HTTPS，限制数据库、备份、数据目录和 `.settings-key` 权限；默认关闭公开注册。
- 数据库字段或表变化时同步 `docs/content/docs/backend/backend-database.mdx`，不能只改 GORM model。

## 6. 画布、UI 和设计系统

- 画布组件、状态、算法分别放 `web/src/components/canvas/`、`web/src/stores/canvas/`、`web/src/lib/canvas/`。事件忽略选择器必须覆盖 modal、popover、dropdown 等浮层；拖拽、连接、缩放、快捷键要考虑 pointer capture、滚轮冒泡、焦点与 `data-canvas-no-zoom` / `data-canvas-wheel-scroll`。
- 节点和对象名称要有可发现的铅笔入口并支持单击编辑，双击或右键不能是唯一入口。图片节点保持原始比例，面板不得长期遮挡主要画布空间。
- 设计系统细则（三层 token、主题映射、导航与后台外壳、弹窗/侧栏、颜色角色、动效与焦点）见 `docs/ui-design-system.md`。要点：Ant Design 共性主题集中在 `web/src/lib/app-theme.ts` / `AppProviders`；产品弹窗用 `AppModal flush`、侧栏用 `AppDrawer`；第三方覆盖限定在具体组件，不新增全局 `.ant-modal-*` 等补丁；inline style 引用 `var(--token-name)`。
- 用户工作台以首页 v2 为视觉基准（`studio-primitives.css` + `studio-theme.css` / `app-theme.ts`），后台用 OpenCode 风格深灰面板（`pages/admin/theme/`）。先统一公共层再接入页面，禁止依赖首页私有 CSS 或复制同名控件；优先复用 Ant Design、shadcn/Radix、prompt-kit、Cult UI。用户页面统一 `StudioNavigation`（入口只在顶部分类菜单），后台复用 `AdminShell` / `AdminPageFrame`（侧栏始终展开），设置标题在卡片外。画布编辑器保留独立主题；Portal 浮层跟随布局作用域。
- 主操作、普通选中、Checkbox/Radio、Switch 是不同颜色角色；持久切换用 `aria-pressed`，`type="primary"` 只表示当前主要命令；尊重 `prefers-reduced-motion`，键盘导航保留 `:focus-visible`。
- 修改既有页面时直接改真实组件、样式和路由。不得创建独立 HTML 代替真实页面验证；仅用户明确要求原型或隔离设计稿时才可生成，放临时目录或用户指定位置，不得进 `web/public/` 或产品构建目录。

## 7. 本地开发、部署和数据目录

- 先读 `.env.example` 与对应 Compose。宿主机后端开发必须用 Git 忽略的 `.local/project-workbench-debug`（经 `CANVAS_BACKEND_DATA_DIR` 指定），不要把 `backend/data` 当开发账号库；本地缓存放 `.local/cache`；不提交数据库、上传文件、`.env`、真实密钥、构建产物或编辑器配置。
- 宿主机开发：`backend/` 运行 `CANVAS_BACKEND_DATA_DIR=../.local/project-workbench-debug go run ./cmd/server`，`web/` 用 Bun 和 Vite；不用 pnpm/npm 覆盖同一套 `node_modules`，不提交 `pnpm-lock.yaml` / `package-lock.json`。Docker 热更新用 `docker-compose.dev.yml`（backend、web、docs）；本地构建运行用 `docker-compose.local.yml`（含 agent）。
- 用户要求“部署到服务器/生产环境”且未指定方式时，默认 `scripts/install-server-image.sh` + 官方 Release + `docker-compose.deploy.yml` + Host Updater：先确认该 Release 的镜像、更新器二进制和 `SHA256SUMS` 可用，按同一 Release 固定 `CANVAS_IMAGE_TAG` 与 `REPOSITORY_REF`。不自行简化成 `web/backend` 两容器 SQLite 编排或生成替代 compose；用户明确要求源码构建或轻量试运行才选对应方案并说明在线更新边界。GHCR 拉取失败应排查网络、包可见性和认证，不静默切换为不受管源码部署。
- 源码构建可叠加 `docker-compose.build.yml`，但本地镜像不由 Host Updater 管理；`scripts/install-server.sh` 不装更新器，不能当在线更新入口。公网只暴露 web 的 `CANVAS_HTTP_PORT`（默认 `3000`），backend `8080` 留在 Compose 网络内。
- 诊断已有部署时按实际 Compose、镜像、数据库驱动、数据挂载和 Host Updater 状态分别报告：源码构建不等于 local，SQLite 不证明用了 `docker-compose.local.yml`，自定义文件名不证明采用了仓库编排。已有 SQLite/自定义部署须先备份、迁移、验证再转受管，不直接覆盖原 Compose 或数据卷。
- 默认不启动 dev server；仅用户明确要求预览或联调时才启动，先确认端口、数据目录和现有进程。健康检查只证明入口可用，不能替代登录、SSE、任务生成和资源访问验证。

## 8. 验证纪律

完整命令、脚本行为、CI 分区、推送前执行顺序与失败处置见 `docs/design/verification-playbook-2026-12-11.md`。本节只列判据。

项目默认不自动运行语法检查、类型检查、测试或构建（推送前例外）。用户明确要求验证，或改动风险需要验证时，按范围选最小充分命令，并在交付中如实记录。

- **按范围选命令**：前端 `bun run build` / 专项 `bun test <文件>` / 完整入口 `bun run test` / `bun run lint`（只锁 antd `Empty` 与静态 `Modal.confirm`）/ `node scripts/architecture-guard.mjs` / `bun run capability:check`（画布能力层，默认 `--gate`）；后端 `go test ./...` 与 `go test -count=1 ./internal/architecture`（按失败信息下调或删除 baseline 条目）；Agent `cd agent && npm test`；文档站 `cd docs && bun run types:check`。部署脚本静态检查不等于生产验收，真实入口是 `scripts/verify-production-agent-smoke.py`。完整命令见 playbook。
- **推送前必须**：`git fetch` 后 rebase 到最新远端分支、工作区干净，在仓库根运行 `bun scripts/verify-before-push.mjs`（默认基准 `origin/main`）。被选中任务失败、缺失或依赖用例 skip 时不得推送；未选中任务要说明范围原因，不宣称它们已通过。改动的 `web/` 文件按 Prettier 格式化（只格式化本次改动文件）。多个 Agent 同时工作各自在独立工作区或互不重叠路径上验证。
- **测试是重构交付的一部分**：实现搬到哪里，覆盖它的测试就搬到哪里；契约变更时断言、fixture 与负例同批更新；门面收窄或旧路径删除时旧测试同批改写或删除并写明理由。“测试不在此次范围”“留给后续维护者”不是合法口径（§10）。
- **验证必须针对真实实现**：优先专项测试、类型检查、项目 build 或真实路由浏览器验收；独立 HTML、静态仿制页面和脱离应用状态的截图不能作为真实页面通过的证据。同类失败连续三次时停止盲试，记录现象、已排除项和新假设，再切换路径或请求用户决策。

## 9. 文档与交付

- 根 `README.md` 只留项目定位、能力概览、快速开始、部署、安全和文档入口；详细专题写入 `docs/content/docs/`。
- 功能、代码地图、待测试分别维护在 `docs/content/docs/overview/features.mdx`、`docs/content/docs/backend/code-map.mdx`、`docs/content/docs/progress/pending-test.mdx`。已实现但未经用户确认的变化先写入 `pending-test.mdx`。
- 架构现状只在 `docs/design/architecture-current-state-2026-12-11.md` 维护；`docs/design/` 其余文档是施工台账与提案，属历史快照，引用前先核对该文档的“已废弃叙述”表。新增架构结论写进该文档，不分散到多份提案。
- API、数据表、SSE、资源存储、部署或安全边界变化时同步对应专题文档；不只改代码和根 README。
- 文档默认中文，不写过期日期，不公开密码、Token、Cookie、真实账号或机器敏感路径。命令、端口、环境变量以当前脚本和 Compose 为准。
- Git 提交说明使用 `<type>(<scope>): <业务模块> - <变更摘要>`，`type` 为 `feat|fix|refactor|perf|docs|test|build|ci|chore|revert`。
- **每次 dev PR 必须更新内部版本号**：改仓库根 `VERSION`，格式 `<大版本>(<PR 分支最新提交短 SHA>)`（7 位，如 `v1.7.2(0bdc019)`）。大版本取 `VERSION` 现有正式版本号，只在发布 / 上游同步时变；其中的 commit 取 bump 前该分支 HEAD，bump 后若 PR 又有提交，push 前必须重新 bump。解析版本先剥离括号内 commit 再比较。根 `VERSION` 是内部版本号唯一来源（后端 ldflags `buildinfo.Version`、前端 `VITE_APP_VERSION`）。
- **更新日志先跑脚本再改写**：`node scripts/changelog.mjs` 预览草稿、`--write` 写入 `CHANGELOG.md` 顶部并同步 bump `VERSION`、`--check` 校验当前版本有对应条目。起点默认取 `CHANGELOG.md` 顶部条目的 commit；多线合并下该 commit 不可达时用 `--since <sha>` 指定。脚本只按提交类型归并标题，条目仍须改写成用户可见的影响与升级说明。

交付前至少检查：改动是否聚焦、调用方和类型是否同步、错误/权限/数据归属是否完整、必要文档是否同步、验证是否如实说明、是否留下密钥或本地数据。

## 10. 重构纲领（用户裁决）

完整判据、案例、反模式与检查清单见 `docs/design/refactor-doctrine-2026-12-11.md`（10.1–10.11 全文）。本节只列不可让渡的判据。

- **根因归属先于代码改动**：非平凡修复先形成“现象与触发条件 → 直接机制 → 根因 → 责任边界 → 改动落点”，根因未定位前不进入实现。同一不变量在多个消费者重复校验时优先补能力包或控制面；缺陷源于 actor/tenant/owner 未在全局控制面绑定时，消费者侧校验只是纵深防御。
- **`task` 是全局唯一控制面**：任务身份、owner/租户范围、状态机、租约、幂等键、重试与取消、结果路由、计费退款边界归它；canvas、ecommerce、drama、shortplay、cloud agent 只消费公共契约。`task` 核心不得 import 业务域、不按消费者类型分支、不保存消费者私有字段；消费者经 `TargetAuthorizer`（fail-closed）与 `ResultSink`（幂等、回目标域写路径）接入，适配器在 `cmd/server` 注册，生产不允许“默认 authorizer”或“无条件 sink”。
- **阶段推进**：0→1 只要求边界正确、契约可消费、有 happy path 与关键负例，已知错误登记债务；快速迭代允许非硬门禁暂红；汇总收敛跑全量转绿。专项通过不能替代全量证据。
- **硬门禁**：安全边界、owner 归属、跨账号隔离、幂等、租约、计费/退款、数据完整性、密钥脱敏。触及即必须绿，不得用 skip、放宽断言、默认放行或只跑 happy path 变为绿。
- **技术债**：暂红测试、临时适配、已知缺口都进技术债表，每条有 ID、状态、证据、根因与归属、影响路径、临时方案、硬/软门禁、退出条件、负责人。“以后会重构”不是债务条目。
- **反模式（发现即停）**：消费者点补、控制面业务化、先迁后补、归属散落、默认放行、测试消音、无账红灯、全量伪装、以后重构、局部过度打磨、顺手跨模块改。
- **委派与上下文预算**：负责人是集成者——先拆写域再派子 agent，只做契约裁定、写域划分、合并、共享文件修改与最终验证；一个子 agent 只拿一个互斥写域，同一文件只有一个 owner；写域不重叠时并行派发，先派完再退出回合；不重复读子 agent 已读的代码。**共享文件只由负责人改**：`VERSION`、`CHANGELOG.md`、`docs/**`、`AGENTS.md`、`package_roles.go`、baseline、`internal/service/**`、`cmd/server/**`、`go.mod`。上下文多次压缩说明分包失败：停施工、拆新子 agent、写断点。
- **建包批次只到包、门面、DTO**：做建包、收门面、定 DTO/协议、登记迁移债务、同批改本批触及的测试；不做消费者行为迁移、端到端打通、跑未迁移消费者的全量验收。退出按“包+门面+DTO 成立 + 本批专项通过”判定，不按文件数下降判定。
- **重构连带修改测试**：测试随代码同批改；契约变更时断言与负例同批更新；门面收窄或旧路径删除时旧测试同批改写或删除并写明理由。禁止“测试不是本 PR 交付条件”“测试留给后续维护者”。测试改造可单独派子 agent（互斥写域 + 契约变更清单 + 验收命令），合并后复跑本批专项与架构守卫。

## 11. 能力包分层与接线

适用于基础能力包（`eventbus`、`eventsync`、`lib/event-sync` 等）的分层、选层与消费端接线。经验与实证见 `docs/design/capability-layering-and-wiring-lessons-2026-12-11.md`（守卫固化机制在其 §8 与附录 A），不变式见 `docs/design/event-layer-contract.md` §11。

1. **层按不变式归属切，不按消费端复杂度切。** 没有“简单消费端接浅层、复杂接深层”的档位；选层只看目标层的输入形状是否匹配消费者数据模型。`eventbus/transport` 层次正确却零生产消费者，因为它的输入是 `bus.Subscriber`（订阅后转发），而现有 SSE 端点全是“从 DB/service 拉增量”；更低的 `eventbus/frame` 反被接上。输入越接近原始字节或字符串，可复用面越大：`frame` > `contract` > `transport` > `bus`。
2. **分界线是“协议缺口 vs 领域语义”，不是“通用 vs 领域”。** 协议缺口（gap 判定、锁内 CAS 与两键原子写、部分应用不得确认、重试幂等、游标来源与推进口径、帧字节布局）必须回流通用层；领域语义（节点含义、草稿保护谓词、变更集内容、哪些字段算数据承载）留消费端。按“被几个人用”划线会把协议缺口误判成领域特例并复制第二份。
3. **通用层留端口，不留策略。** 消费端注入“怎么取”而不是自己发请求：`cursorFrom?(message)` 决定权威游标在哪，层负责注入 URL/header 与数字游标只前进；`commit` 端口决定持久层形态，层负责锁内 CAS、两键原子写、失败不推进。`commitPerPage` 不改变控制流归属，是开关不是端口。
4. **凡“统一”会改变控制流的地方，都不属于通用层职责。** 各端点写失败语义本就不同（静默丢弃 / 返回 error / 写成功才推进游标），只统一字节布局、把失败语义留在调用点。语法合法的“统一”在语义上可能是错的，守卫拦不住。
5. **泛化的验收标准是删除量。** 新增能力必须同时给出“它将删除哪段既有实现”；只加参数不减代码的泛化一律拒绝，否则留下两份真相：旧路径还在跑、新路径没人删。
6. **不接入清单优先于接入清单。** 零消费者是已知可接受状态，必须逐条写明设施、生产消费者数和不接入理由（`ReplayWindow` 是进程内内存态，多实例接入会产生错误的“我这里有历史”）。统计前先核对它在干什么：`frame` 有伪消费者是 `application/zip` 下载路径只借 `Flush()` 当 flusher，会把 4 虚报成 6。
7. **门面存在不等于被采纳。** `eventbus/facade.go` 的 12 个纯转发函数唯一生产导入方是 `eventsync/contract.go`，真正被接的是它转发到的具体层。不要用门面导入数衡量采纳度，也不要为此新增导入。
8. **收敛一层会暴露相邻层的分叉。** 两个 Agent 客户端曾对“哪一帧能推进游标”的判定口径相反（一白一黑）。每轮收敛后必须做一次相邻层口径核对，不假设收敛是局部手术。
9. **工序顺序先字节后编排。** 先做语义最确定、争议最小的层（帧布局、游标读取），后动编排层（消费端状态机）；反过来会在“到底该抽什么”上无限争论。

### 11.1 用架构守卫固化接线裁决

守卫**把已裁决的接法固化成不可回退的约束**，不产生裁决，只防止裁决被遗忘。已有机制：`architecture/composition_guard.go` 的 `allowedHandlerSubpackages`（只放行 `internal/eventbus/frame`）与 `allowedHandlerNewHelpers`（`frame.NewSSEWriter` 等），让 handler 越层 import `transport`/`bus` 在物理上做不到；前端 `eslint.config.js` 的 `no-restricted-imports`（`@/services/event-bus/*`）与 `no-restricted-syntax`（EventSource / WebSocket / `Accept: text/event-stream`）做同一件事。新增能力包接线优先扩这两个白名单，不新建第二套守卫。

可新增（性价比排序）：① 手写 SSE 帧字面量守卫（后端 AST；须“行首匹配帧字段 且 含 `\n\n`”双条件，否则误报 9–12 处）；② 帧判定调用守卫（前端 eslint）；③ `Last-Event-ID` 字面量守卫（只允许在 `frame/cursor.go` 与 `sse-transport.ts`）；④ 不做门面采纳度守卫。细节见 lessons §8。

守卫覆盖不到、必须靠判据与评审的四类问题：该接哪一层、要不要新增第二个消费者、某段逻辑是协议还是语义、泛化是否真的减少实现。**没有判据表，守卫只会把错误接法一起固化下来。**
