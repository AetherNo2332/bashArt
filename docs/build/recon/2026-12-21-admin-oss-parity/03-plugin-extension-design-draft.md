# 03 · 插件 / 扩展演进设计稿（plugin & extension evolution）

> 核查口径：只读当前 HEAD（分支 `feat/admin-settings-gap-integration`）；老仓 `F:\Trae projects\open-ai-canvas-pr3` 只读参考行为，不抄实现、不迁移、不双写、不兼容。
> 论证基线：`01-ui-parity.md`（前端控件 → 旧接口台账）与 `02-backend-infra-gaps.md`（倒推后端缺口台账）；两份台账的结论、映射表与待裁决项在本文 §4、§6.2 逐条对账。
> 本稿只做只读核查 + 设计建议，不改代码、不跑构建 / 测试。证据格式：`文件:行`。

---

## 0 结论摘要

### 0.1 一句话结论

新项目**不复活旧仓的运行时上传插件包体系**（`.yingce-plugin` 包、RPC/wasm 外置后端、热插拔注册表）；扩展分三层承接：

1. **声明层（选项 A）**：协议能力规格、参数模板、模型目录等"前端需要区分的行为"走 manifest 声明数据 + codegen，与既有设计定稿 `model-protocol-alignment-2026-12-21.md` D1–D4 一致；
2. **行为层（选项 B）**：协议适配器行为（请求翻译、凭据注入、DSL）、存储驱动实现留在代码里，随二进制补丁包编译发版；
3. **持久化与合同层（选项 D）**：新字段 / 新表 / 新端口全部随版本发版，由启动内嵌 migrations 按编号顺序应用，客户升级链路 = 换二进制 + 迁移；本期**不做**外置进程插件（选项 C）。

### 0.2 与旧仓的关键事实对照

| 维度 | 旧仓（open-ai-canvas-pr3） | 新仓（bashArt-greenfield） | 本文判定 |
| --- | --- | --- | --- |
| 协议/渠道扩展 | `plugin-packages/` 110 个源码目录（约 26 个协议 ID、text/image/video/audio 全能力），官方包 `.yingce-plugin` 随镜像发布，运行期可上传安装/停用/卸载（`plugincenter/registry.go:41-118`） | `capability/protocol/manifests/*.json` 声明数据，经 `gen` 编译进 `manifests/generated.go`（`generated.go:1-7`）；registry `New(deps)` 构造后冻结，无后置注册钩子（`registry/registry.go:13-25`） | 声明数据可扩（A）；适配器行为不做运行时插拔（B） |
| 支付/短信扩展 | 支付插件 `runtime.backend = rpc|wasm`，二进制落盘按摘要校验后执行（`plugincenter/payment_runtime.go:17-47`、`reload.go:123-190`）；短信仅宿主适配器（`reload.go:71-75`） | 无对应运行时扩展面；payment 能力包合同与商品模型已落地（`capability/payment/api/contract.go:250-251`） | 旧支付插件体系本期不复活；新支付渠道走 B + 合同扩展 |
| 存储（OSS） | **内置代码**：`backend/internal/storage/` 下 `s3.go`/`volcengine.go`/`location.go`/`quota.go`/`settings.go`，不在 plugincenter 的 contributes 清单内 | 驱动在 `backend/cmd/server/infra/`（`config.go`/`s3.go`/`localfs.go`/`storage.go`/`drivers.go`），编译期接口；凭证现行裁决只走 env（`infra/config.go:117-124`） | OSS 永远不是插件；新供应商驱动走 B，新配置/账本/位置走 D |
| 持久化 | 旧仓 settings / location / grants 表随服务部署 | 单二进制 + 启动内嵌 migrations，已用 `00001`–`00073`（47 个 `.sql`，`00069` 空号），下一可用号 **`00074`**（`migrations/migrations.go:22-23`、目录清单） | 新表/新字段全部进迁移基线（D），不做运行期 DDL 插件 |

### 0.3 批次建议（详见 §6.3）

- **P0**：声明层缺口收口——协议 manifest 能力规格 schema 与 codegen 三件套（对齐 D1–D4）；管理面读面与自检错误分类（承接 02 §5.1 P0-1…P0-5）；不引入任何运行时插件面。
- **P1**：账本 / 位置 / 发放合同落地（迁移 `00074` 起，承接 02 §5.2 P1-1…P1-5）；payment 渠道合同扩展点登记；**多供应商驱动（6 模式）作为明确施工项纳入批次（P1-6）：以旧仓 `internal/storage` 已上线实现为参考移植（只读参考，按新仓架构重写为 `cmd/server/infra` 驱动与配置预设，不搬旧代码结构），不是「按需/需实测」**。
- **P2**：用户自带 OSS、位置版本化、流式端口（先裁决 02 §6.1–6.8 再动工）；外置进程插件（C）维持排除，待真实多租户/私有化需求出现后再立项评审。

---

## 1 老项目插件体系事实（只读侦察，证据备查）

### 1.1 包规模与构成

- `plugin-packages/` 下共 **110 个源码目录**；官方产物以 `.yingce-plugin` 包形式随镜像发布（`plugincenter/official_packages.go:80-108`，目录可由 `CANVAS_OFFICIAL_PLUGIN_DIR` 覆盖）。
- 构成分四类（`plugincenter/policy.go:23-26`）：
  - **协议插件（protocol）**：绝大多数目录，如 `openai-chat-completions`、`openai-responses`、`anthropic-messages`、`aws-bedrock-converse`、`volcengine-ark-seedream`、`dashscope-qwen-image`、`kling-video`、`ollama-chat` 等；
  - **支付插件（payment）**：5 个 `official-payment-*`（alipay-page / epay / wechat-native / xunhupay / zhifufm）；
  - **短信插件（sms）**：阿里云、腾讯云（`policy.go:165-168`）；
  - **应用插件（application）**：工作流/工具类，如 runninghub、eagle-asset-connector、prompt-optimizer 等（`policy.go:45-78`）。
- 协议插件 manifest 形态（`openai-chat-completions/manifest.json`）：`apiVersion: yingce.plugin/v2`、`id/name/version/author/description`、`permissions`、`configuration.fields`、`contributes.providers[]`（`id/label/capabilities/scopes/baseUrl/auth/parameters/create/agent/response/agentResponse`），请求/响应映射用表达式 DSL（`$ref/$omitEmpty/$coalesce/$merge`）。
- 支付插件 manifest 形态（`official-payment-wechat-native/manifest.json`）：`runtime.backend = "rpc"`、`runtime.backendEntry = "backend/provider"`、`surfaces`、`permissions: [payment.create/query/close/reconcile]`、`configuration.fields`（publicBaseUrl/appId/mchId/证书序列号…）。

### 1.2 plugincenter：registry / runtime / reload / policy

**Runtime 结构**（`plugincenter/runtime.go:71-79`）：`mu` 读写锁 + `mutationMu` 变更锁、`registryPath` / `packageDir`、`plugins map[string]Record`、`*protocol.Registry`、`*payment.Registry`。`New(dataDir)` 建目录、bootstrap 内置包、再 `reload()`（`runtime.go:92-117`）。

**内置包引导**（`runtime.go:119-241`）：
- 扫描官方目录 `.yingce-plugin`，逐个校验清单、拒绝 `host:` 执行器、试加载协议适配器；
- 记录已启用状态（重启保留）；`official` 目录硬链接/复制进 `packageDir`，摘要命名；
- 另有一类无包内置清单：工作流工具、支付、短信的 `BundledPluginManifests()`（`runtime.go:188-189`）；
- 每次启动对账：源码/镜像里已不存在的内置记录不允许残留（`runtime.go:229-235`）。

**安装 / 停用 / 卸载**（`plugincenter/registry.go`）：
- `Install(data, fileName)`：包大小上限（`registry.go:44-46`）→ 解析包 → 拒绝 `host:` 后端（`registry.go:52-54`）→ 协议包试加载（`registry.go:55-59`）→ 内置协议包禁止上传覆盖（`registry.go:63-65`）→ 摘要命名落盘 → 写 registry JSON → `reload()` 失败回滚 registry 与文件（`registry.go:99-108`）；
- `SetEnabled(id, enabled)`：改 manifest 启用位 → 写 registry → `reload()`（`registry.go:125-165`）；
- `Uninstall(id)`：内置来源禁止卸载，只允许停用（`registry.go:181-192`）；上传包移除记录与文件。

**reload（冻结重建）**（`plugincenter/reload.go:13-193`）：
- 读 registry JSON，逐条解码清单、去重、大小校验；
- 新建 `protocol.Registry`；逐记录解码清单：
  - 上传支付包后端必须是 `rpc|wasm`，`host:` 拒绝（`reload.go:54-70`）；
  - 短信插件仅系统宿主适配器，上传/非系统 ID 直接 invalid（`reload.go:71-75`）；
  - 纯支付/短信记录不进协议注册表；协议包经 `protocol.LoadInstalledProviders` 解析为 adapter 并 `registry.Register`（`reload.go:85-117`；解析入口 `protocol/manifest.go:108`）；
- 支付注册表单独重建：只取 official/system 且 enabled 记录，按摘要校验包完整性，物化后端目录，`payment.NewRPCProvider` 包装为动态 provider；动态 ID 覆盖同名基础 provider（`reload.go:123-190`；物化 `payment_runtime.go:17-47`）。

**policy（宿主裁决，插件清单不能自选）**（`plugincenter/policy.go:91-111`）：
- 上传插件一律 `kind=protocol`、`scope=system`、配置系统级；
- 内置应用/支付/短信按 ID 查 `OfficialApplicationPolicies` / `SystemPaymentPolicies` / `SystemSMSPolicies` 表决定 activationScope 与 configurationScope（`policy.go:45-89`、`165-168`）；
- 来源三分：`official` / `system` / `uploaded`（`policy.go:19-21`），内置判定 `isBuiltInPluginSource`（`official_packages.go:71-78`）。

### 1.3 协议插件 vs 支付插件的运行时差异

| 维度 | 协议插件 | 支付插件 |
| --- | --- | --- |
| 执行形态 | 清单 + 模板表达式，由宿主协议解析器翻译为上游请求；无独立二进制（`protocol/manifest.go:108`） | 包内含多平台可执行文件，按本机 GOOS/GOARCH 选择解压，RPC 子进程执行（`payment_runtime.go:27-42`） |
| 后端声明 | 无 `runtime` 段；旧 `host:` 适配器禁止出现在上传/官方包 | `runtime.backend = rpc`（wasm 运行时尚未启用，`reload.go:136-139`）；`backendEntry` 指定入口 |
| 注册表 | `protocol.Registry`，adapter 实现 `Metadata()` / 请求翻译 | `payment.Registry`，`payment.NewRPCProvider(descriptor, runtimeDir, entry)` |
| 失败语义 | 解析/校验失败标 invalid，adapter 注册为 `UnavailableAdapter`（`reload.go:89-93`） | 包缺失/摘要不符/物化失败/RPC 构造失败逐条标 invalid（`reload.go:142-173`） |
| 配置 | `configuration.fields` 驱动后台/用户表单 | 同左，但字段为支付凭证与回调地址 |

### 1.4 旧仓 admin / 用户插件面与端点

路由注册 `backend/internal/handler/plugin.go`：
- 状态聚合：`GET /plugins`（用户态）、`GET /admin/plugins`（管理态，`plugin.go:19-37`、`38-55`）；
- 目录：`GET /plugins/catalog`（按 scope/capability 过滤，`plugin.go:99-110`）；
- 上传安装：`POST /plugins`（`MaxBytesReader` 限流，`plugin.go:113-147`）；
- 包下载：`GET /plugins/:id/package`（可见性过滤，`plugin.go:149-190`）；
- 启停：`POST /plugins/:id/enable`、`POST /plugins/:id/disable`（`plugin.go:192-193`）；
- 用户级激活：`PUT /plugins/:id/activation`（`plugin.go:194-212`）；
- 卸载：`DELETE /plugins/:id`（`plugin.go:214-229`）。
- 前端对应：`web/src/pages/admin/plugins/plugins-page.tsx` + `plugin-detail-modal.tsx`；用户侧 `web/src/pages/plugins/`（含文档、目录、开发指南）。

### 1.5 OSS 在旧项目是内置代码，不是插件

- 存储实现全部在 `backend/internal/storage/`：`s3.go`、`volcengine.go`、`location.go`、`location_digest.go`、`quota.go`、`settings.go`、`application_settings.go`、`application_location.go`、`application_url.go`、`application_upload.go`、`delivery.go`、`signing_test.go`、`errors.go`、`migration.go`、`reservation_state.go`、`objects.go`。
- plugincenter 的 contributes 轴只有 `providers`（协议）、`paymentProviders`（支付）、`SMSProviders`（短信）与应用清单（`reload.go:55-76`）；**没有 storage provider 轴**，OSS 驱动 / 凭证 / 位置 / 配额 / 签名 / 投递均不走插件包。
- 旧仓存储配置与账本落库：`settings` 族（`application_settings.go`）、`storage_locations`（`application_location.go`、02 台账 §2.7）、`user_storage_grants`（02 §2.2）；凭证密文存用户 OSS 设置表（02 §6.2）。

> 推论：新仓把 OSS 驱动放在 `cmd/server/infra`、不新建 `capability/storage`（AGENTS.md §3.1、§3.2），与旧仓"内置代码"的事实一致；03 的扩展选型讨论**不覆盖 OSS 运行时插拔**。

---

## 2 新项目现状（HEAD 核查）

### 2.1 单二进制 + 启动内嵌 migrations

- `migrations/migrations.go:22-23`：`//go:embed *.sql`，全部 DDL 内嵌进二进制；`All()` 按版本号升序读取（`migrations.go:34-49`）。
- 已用编号 `00001`–`00073`，共 47 个 `.sql`（`00069` 为空号）；最新三批 `00070_mail.sql`、`00071_announcements.sql`、`00072_billing.sql`、`00073_logicalmodel.sql`。**下一可用迁移号：`00074`**。
- 表归属由 `migrations/ownership.txt` 登记，守卫 G6 校验：建表迁移文件必须归属同一 capability；未登记表即失败，无 baseline、无豁免（`ownership.txt` 头部注释）。
- 迁移幂等应用；服务端事实才是真相，前端不存整份文档快照（AGENTS.md §7.4）。

### 2.2 capability/protocol：manifest 声明编译进二进制，registry 冻结

- 目录：`manifest/`（解析与 DSL）、`manifests/`（JSON 真源 + `generated.go` + `gen/main.go` 生成器）、`registry/`、`surface/http/`、`api/`。
- `manifests/generated.go:1-7`：首行标注 `Code generated by go run ./capability/protocol/manifests/gen; DO NOT EDIT`，真源为 `manifests/*.json`；`documents()` 把各清单字节内嵌进二进制。
- `api/deps.go:6-9`：`Deps{Adapters []Adapter; Manifests [][]byte}`——适配器是显式值，清单在构造期解析；**无包级单例、无构造后注册钩子**（注释原文）。
- `module.go:38-60`：`New(deps)` 把 `deps.Adapters` 与每份 manifest 解析出的 adapter 合并，交 `registry.New` 冻结；能力规格从内嵌清单只读装载（`module.go:55-85`）。
- `registry/registry.go:13-25`：`T` 是冻结注册表，`New` 校验全部 adapter 并冻结查找表；**无变更方法**。
- 协议适配器行为（`BuildCreate/ParseCreate/Poll`、请求翻译、凭据注入、DSL）留在代码里，不进声明、不做运行时插拔（设计定稿 `model-protocol-alignment-2026-12-21.md` §D1 补充论证，行 75–78）。

### 2.3 capability/provider：内置 adapter 表硬编码，无 provider 注册表

- `provider/module.go:23-58`：`New(deps)` 内按固定 kind 清单构造 text（chat-completion / openai-response / claude-api）、image（openai / gemini / ark / grok / jimeng）、video（ark / veo / minimax / newapi）、audio（openai / async / doubao-tts）adapter；`Adapters()` 返回这份内置表的新鲜切片（`module.go:61-63`）。
- 执行侧为中性 transport（`transport/`），`Execute` / `ExecuteProtocol` 经注入的 Fetch 传输执行（`module.go:66-74`）；G2 禁止 capability api 互相 import，合同字段在 `protocolExecuteRequest` 处镜像翻译（`module.go:76-125`）。
- **现状没有**：运行期可注册的 provider 目录、渠道清单第二份实现、按字符串路由工具的表（AGENTS.md §3.1 能力包族表）。

### 2.4 capability/logicalmodel：模型目录与能力规格快照落 DB

- 目录含 `catalog/`（目录）、`defaultmodels/`（默认模型）、`group/`、`routing/`（路由）、`attempts/`、`capabilityguard/`、`store/`、`surface/http/`。
- 模型内容唯一来源是 `logicalmodel`：目录、`Revision.CapabilitySpecJSON`、`DefaultOptionsJSON`（AGENTS.md §3.3 模型内容口径）；`generation` 只消费规格做提交冻结与执行，不拥有模型目录。
- 模型级快照不重算：发布 revision 时由"协议默认值声明 + 管理员覆盖"合成冻结 `capabilitySpecJSON`，前端只读快照（设计定稿 D3，行 66）。

### 2.5 存储驱动在 cmd/server/infra 编译期接口，无注册表

- `cmd/server/infra/`：`config.go`（配置装载）、`s3.go`（minio-go v7.4.1）、`localfs.go`、`storage.go`（端口/组装）、`drivers.go`（数据库驱动注册）、`objectkey.go`、`redis.go`、`smtp.go` 等。
- 现行凭证裁决只走 env：`BASHART_STORAGE_DRIVER` / `BASHART_STORAGE_S3_ENDPOINT/BUCKET/ACCESS_KEY_ID/SECRET_ACCESS_KEY/REGION/SECURE/PATH_STYLE`（`config.go:117-124`）；policysettings 不存凭证。
- 已落地：`storage.system`（`{bucket, endpoint?, cdn_base_url?}`，严格未知字段拒绝）、`allow_user_s3` 独立 bool 键（02 §0.1）；启动一致性校验比对 env 驱动/桶/端点与持久化 `storage.system`（02 §0.1，`cmd/server/main.go:300-326`）。
- 边界：不新建 `capability/storage`；不在 `foundation/` 放存储；不引第二套 S3 SDK；不写 legacy 兼容层（02 台账头部硬边界）。

### 2.6 架构守卫约束（选型必须满足的硬门）

依据 `backend/ARCHITECTURE.md` 与 AGENTS.md：

- **G1 导出白名单**：`api/` 只导出接口 / DTO 值类型 / 常量 / 错误分类；门面唯一 `<sub>.go`、门面外禁导出、恰好一个 `New(deps)`、门面零兄弟 import、一条能力轴一个 New、禁 init / 后置注入（`ARCHITECTURE.md:38`）。
- **G2 依赖方向**：跨域只能 `→ 对方/api`；capability 不 import modules；不得 import assembly / cmd；foundation 只引标准库/foundation；cmd 只引 assembly / foundation / migrations / 自身；禁 dot import（`ARCHITECTURE.md:47`）。
- **G3 deps 引用面**：`api/deps.go` 接口只能被 assembly、本域 module、本域 api 引用；子包声明自己的窄端口（`ARCHITECTURE.md:48`）。
- **子包纪律 S1–S6**：一个子包一个 `<sub>.go`，内脏放 `internal/`，禁 `internal/shared/common/pkg/utils`；门面只做别名/聚合嵌入/常量/单行转发；`New(deps Deps)` 唯一入口，Deps 字段数 = 真实外部能力条数（AGENTS.md §4）。
- **声明驱动 + 跨端清单三件套**：字段表/操作面/端口/工具/装配清单是唯一真源；跨语言跨包清单必须走"唯一真源 + 字节稳定生成命令 + 陈旧检查/禁手写守卫"，缺一件登记为债，不许"先手写以后 codegen"（AGENTS.md §2.1、§6）。
- **禁轮询**：进度/状态变化一律消费 eventbus / SSE 订阅；后端 capability/modules 非测试文件禁用 `time.NewTicker/Tick/After/NewTimer/AfterFunc`（唯一 roster：`capability/generation/polling/`）（AGENTS.md §6、G8）。
- **前端纪律**：Radix + shadcn 通吃，禁 antd；feature 六层依赖方向；跨域只走门面边纯类型/纯函数或端口边注入；浏览器 API 只允许出现在 foundation 适配器与已登记观测点（AGENTS.md §7.1–7.3、§7.13）。

---

## 3 选项对比矩阵

> 维度按任务要求：架构契合、安全、版本兼容、DB 迁移顺序、私有化客户升级成本、开发量、可观测、测试守卫。
> 选项定义：
> - **A 声明式数据插件**：扩展以 manifest/JSON/种子数据形式表达（协议能力规格、参数模板、目录条目、策略键默认值），运行时解析成 adapter 元数据 / 配置；不含可执行行为。
> - **B 进程内 Go 适配器，随补丁包编译**：新协议 adapter、新存储驱动、新支付渠道合同用 Go 实现，进 capability/protocol、capability/provider、cmd/server/infra 或对应子包，随二进制发版。
> - **C 外置进程插件**：独立可执行文件 / 子进程 / 独立服务，经 RPC/HTTP 协议接入（旧支付插件形态）；进程边界、独立发布与升级。
> - **D 补丁包 + 数据库迁移基线**：新字段 / 新表 / 新端口全部随版本二进制发版，内嵌 migrations 按编号顺序应用；配置与合同形状随版本演进，客户升级 = 换二进制 + 迁移。

### 3.1 矩阵总表

| 维度 | A 声明式数据插件 | B 进程内 Go 适配器（随包编译） | C 外置进程插件 | D 补丁包 + 迁移基线 |
| --- | --- | --- | --- | --- |
| **架构契合** | 高：与 design D1–D4、声明三件套、logicalmodel 快照口径一致；不触碰 G1/G2/G3 硬门 | 高：落在既有 capability 子包与 infra 内，遵守 S1–S6；适配器行为本就该留代码（D1 补充论证） | 低：需要新的运行期注册面、进程边界管理、插件包校验/物化目录；与"registry 构造后冻结、无后置注册钩子"（§2.2）直接冲突；进程边界还要新增跨域注入边 | 高：内嵌 migrations、ownership 登记、api 窄端口 + assembly 注入正是现行形状 |
| **安全** | 高：纯数据，无 IO/执行面；解析失败 fail-closed；凭据不进声明 | 高：代码随二进制受编译/评审/守卫约束；凭据由 host 注入，不落地适配器 | 低：执行不可信代码需要包签名/摘要校验/沙箱/资源配额/出站白名单/漏洞响应；旧仓靠摘要 + 平台二进制物化缓解，但新仓无这套设施 | 高：DB 写入走 capability 合同与鉴权；加密 codec 复用 `foundation/credential`（02 §2.8） |
| **版本兼容** | 高：清单 schema 演进可加字段、拒绝未知字段；前端 DTO 走 codegen 对齐 | 中：adapter 接口形状变更影响面在编译期暴露；跨版本协议行为需要兼容策略 | 低：插件与宿主双向版本协商、协议碎碎念；旧仓 wasm 支付即未启用状态（`reload.go:136-139`） | 中：迁移只前进不回滚（greenfield 无存量，AGENTS.md §1.2）；配置键需向前兼容，老 revision 快照不重算 |
| **DB 迁移顺序** | 不涉及 DB（声明内嵌或走 logicalmodel 目录 revision 落库，随版本发布） | 不涉及 DB 或仅随合同加字段；事实列新增走 D 的迁移 | 插件自身状态需独立存储面；宿主要为插件注册表/包目录建表，迁移顺序复杂 | 主路径：`00074` 起编号，按 capability 归属登记 ownership.txt；纯读面可不扩表，事实列/账本/位置必须迁移（02 §5 批次） |
| **私有化客户升级成本** | 低：换二进制即带新清单；无独立发布物 | 低：换二进制；驱动/适配器编译进同一包 | 高：每个插件独立分发、升级、排障；私有化环境出站/端口/证书各自管理；旧仓官方包 85MB 级缓存问题（`official_packages.go:30-32`）在新仓会复现 | 低：换二进制 + 迁移自动应用；无旁路状态；需保证迁移在 SQLite/PG 双库可移植（02 §5.3 P2-5） |
| **开发量** | 中：schema 设计 + parser 校验 + codegen 生成器 + 陈旧守卫；首批清单数据录入 | 中：每个 adapter/驱动一套构造 + 单测；现有 provider 表可扩 kind | 极高：进程管理、RPC 协议、包校验、物化/回收、监控、隔离；旧仓支付运行时约 180 行 + 二进制构建链 | 中：迁移 SQL + store SQL + api 合同 + handler + 前端端口；与 02 批次 P0/P1 重叠，不重复造轮子 |
| **可观测** | 高：清单解析失败原因、缺字段/重复 ID 分类化返回（`module.go:67-81`）；catalog 列表可查 | 高：adapter 元数据进 registry.List；执行错误分类化（G8 错误卫生） | 低：跨进程错误/日志/指标关联面扩大；插件崩溃、超时、僵尸进程需额外看护 | 高：迁移版本、配置 revision、账本记录可审计；assets 现有 audit/offload 链路可复用 |
| **测试守卫** | 高：清单单测 + codegen 陈旧检查 + 守卫 `declaration-mirror`（禁 `protocol ===` 字面量、key→控件/文案表） | 高：逐 adapter 窄测 + contracttest；G2/G3/DAG 静态守卫兜底 | 低/高矛盾：需要新增插件包夹具、签名校验、隔离失败用例；现行守卫体系（G1–G8、S1–S6）无对应覆盖，等于先建第二套测试面 | 高：迁移在 SQLite 实库 Apply（`migrations.go:1-7`）；G6 ownership 守卫；窄测覆盖额度/幂等/撤销 |

### 3.2 选项裁决摘要

- **A 是声明层主路径**：凡"前端选择器/能力编辑器需要区分的值域、默认值、控件元数据、参数模板"，全部走 manifest 声明 + codegen；协议适配器行为不进声明。
- **B 是行为层主路径**：请求翻译、凭据注入、上游 DSL、存储驱动实现留在代码，随补丁包编译；不提供运行时注册口。
- **C 本期排除**：架构契合低、安全成本高、私有化升级成本高，且新仓无插件包校验/物化/隔离设施；仅当出现"第三方渠道在不发版前提下接入"的真实强需求，再单独立项评审（见 §6.2）。
- **D 是持久化与合同层主路径**：02 台账全部缺口（账本、位置、用户 OSS、事实列、读模型维度、新端口）走迁移基线 + 合同扩展；不做运行期 DDL 插件，不建旁路注册表。

---

## 4 扩展点逐条归属判定（对账 01 / 02 台账）

> 判定列：**A** 声明式数据插件；**B** 代码适配器随包编译；**D** 迁移基线 + 合同/端口扩展；**排除** 本期不做。
> 01 引用：`01-ui-parity.md` §1 逐页矩阵、§1B 倒推映射、§5 待裁决；02 引用：`02-backend-infra-gaps.md` §1 映射总表、§2 缺口明细、§5 批次、§6 待裁决。

### 4.1 协议 / 能力规格 / 模型目录 / provider 参数模板

| # | 扩展点（台账出处） | 性质 | 归属 | 理由与落点 |
| --- | --- | --- | --- | --- |
| E1 | 协议渠道目录（协议 ID、label、capabilities、scopes、baseUrl；01 §1B.1 协议选择器；02 §2 provider 轴） | 目录数据，前端从 `Registry.List` 派生（D4） | **A** | 落 `capability/protocol/manifests/*.json`；`generated.go` 内嵌；新增渠道 = 加一份清单，不改前端代码。设计定稿 D1/D2/D4 |
| E2 | 能力规格：ratios / resolutions / durations / voices / quality / maxOutputs / references 及其 `Control`/`Kind` 元数据（01 §1.4 能力编辑器；设计 D1） | 随渠道/模型变化的值域与默认值 | **A** | manifest `capabilities` 段声明；codegen 出前端 DTO；禁 `key === '<字段名>'` 控件/文案表（守卫 `declaration-mirror`） |
| E3 | provider 参数模板：参数名/类型/必填/映射/默认值/枚举（01 §2.1 接入字段；旧 manifest `parameters` 段） | 请求模板元数据 | **A**（模板形状）+ **B**（表达式求值器） | 字段清单与默认值走清单；旧仓 `$ref/$omitEmpty/$coalesce/$merge` DSL 的求值逻辑留代码（新契约不承载旧 DSL，设计 §4 行 93）；若某上游需要新表达式，按 B 扩 parser，不做成运行时可插拔脚本 |
| E4 | 模型目录条目、默认模型、分组、路由规则（02 §2.4 logicalmodel） | 服务端目录事实，落 DB revision | **D**（随版本发布）+ **A**（默认值声明） | 模型内容唯一来源 `logicalmodel`；目录/默认值/路由随 revision 发布；`capabilitySpecJSON` 由"协议默认值 + 管理员覆盖"合成冻结（D3），不前端重算 |
| E5 | 协议适配器行为：请求翻译、凭据注入、上游鉴权、轮询/取消/结果下载（02 §2.3 provider 执行侧） | 稳定、按协议固定、含密钥与行为逻辑 | **B** | 留 `capability/protocol` adapter 与 `capability/provider` 内置 kind 表；新协议 = 新 Go adapter + 清单声明；不做运行时注册 |
| E6 | 新上游协议的流式 / 异步轮询 / 多模态解析（02 §3.1 流式缺口；§6.5） | 行为逻辑 | **B**（实现）+ **D**（合同/端口形状） | 流式端口形状变更先裁决（02 §6.5）；transport 中性执行面扩能力；轮询机遵守 G8 roster |
| E7 | 支付渠道合同：支付方式、回调权限、渠道配置字段（旧支付插件 contributes.paymentProviders；02 §2.5 payment 预留字段） | 合同 + 渠道实现 | **B**（渠道实现）+ **D**（商品/订单合同扩展） | 本期不复活 RPC/wasm 外置后端（§3.2 C 排除）；新支付渠道走 capability/payment 合同 + 代码适配器；渠道配置字段随合同迁移 |

### 4.2 OSS 凭据 / 驱动 / 连通性测试 / 上传测试

| # | 扩展点（台账出处） | 性质 | 归属 | 理由与落点 |
| --- | --- | --- | --- | --- |
| E8 | 平台 OSS 凭证录入与脱敏回显（01 §1.1 凭证字段、§5.1；02 §2.1 接入参数、§6.2） | 敏感凭据存储与回读 | **D**（若裁决入库）；维持 env-only 则 **不做**表单落点 | 现行裁决凭证只走 env（02 头部硬边界）；用户自带 OSS 必须落用户凭证时，复用 `foundation/credential` AES-256-GCM `enc:v1:`（02 §2.8），密钥轮换流程随裁决补齐；**不做成插件凭证轴** |
| E9 | 存储供应商驱动（S3 兼容 / OSS / COS / Kodo / TOS 原生签名；01 §5.2；02 §2.1 模式选择、§3.1 矩阵、§6.4） | IO 行为实现 | **B**（驱动代码）+ **D**（供应商目录/预设声明可选） | 驱动只放 `cmd/server/infra`（AGENTS.md §3.2）；保留 6 模式，以旧仓 `internal/storage` 已上线实现为参考移植（只读参考，按新仓架构重写：阿里云原生签名、七牛 CDN 鉴权签名、TOS region 归一化/内网端点排除、pathStyle/s3Preset/sessionToken），S3 兼容仅通用兜底；不引第二套 SDK；**OSS 驱动不做运行时插件**（§1.5 推论） |
| E10 | 平台连通性测试：写→读回→删、错误细分、限流/并发锁（01 §1.1 连接测试；02 §2.1 测试行、§5.1 P0-4） | IO 行为 + 分类失败语义 | **B**（驱动 Verify）+ **D**（自检合同/读面） | 现状 `POST /assets/admin/storage/test` 已接（02 §0.1）；错误细分（凭证错/桶不存在/端点不可达/读回不一致）留驱动与自检子包；探测对象与结论不落库为现行设计口径（02 §6.4）；历史徽标回显属产品裁决 |
| E11 | 按未落库草稿配置发起测试（02 §2.1 测试行②、§5.1 P0-3） | 合同能力 | **D** | 若裁决需要，扩自检合同接受草稿配置；配置真源先裁决（02 §6.1）；不引入插件式"自定义驱动包"上传 |
| E12 | 用户自带 OSS 全链路：设置表、合同、子包/端口、装配、前端门控（01 §1.4、§5.8；02 §2.3、§5.3 P2-1） | 持久化 + 合同 + 编排 | **D**（迁移 + 子包 + 端口）+ **B**（驱动复用 E9） | 新表随 `00074` 起迁移；assets 新平铺子包（建议 `storageprofile`/`oss`，遵守 S1）；`allow_user_s3` 消费点随此链路接通；凭证入库冲突先裁决（02 §6.2） |
| E13 | 存储位置版本化：locations 表、资源绑定位置、签名/卸载按位置解析（01 §1.1 测试历史行；02 §2.7、§5.3 P2-2、§6.3） | 持久化模型 + 解析规则 | **D** | 新迁移 + 子包；access 解析改写；资源表位置列；切换厂商历史资源可读；与 `storage.system` 真源关系需裁决避免两处配置 |
| E14 | CDN 签名 / 公网源站 / 强制下载头 / 私网代理开关（01 §1.1 CDN 行、§5.9；02 §2.1 CDN 行、§6.6） | 投递行为 + 策略键 | **B**（签名/投递实现）+ **D**（策略键与合同） | 读取出口策略归读取出口合同还是平台策略键待裁决（02 §6.6）；不做成插件投递轴 |
| E15 | 运行策略族：传输超时 / URL TTL / 厂商 TTL / 最大缓冲上传 / 错误体上限（01 §5.7；02 §2.1 RuntimePolicy、§6.7） | 策略配置 | **D**（若本轮保留）或裁剪 | 旧 OSS 页面本身未暴露这些字段；是否在本轮存储范围内补齐待裁决；落地则走 policysettings 键 + 合同，不建独立插件面 |

### 4.3 判定汇总

- **A 承接**：E1、E2、E3 模板部分、E4 默认值部分——所有"前端需要区分的值域/默认值/控件元数据/参数模板"。
- **B 承接**：E3 求值器、E5、E6、E8 驱动侧、E9、E10、E12 驱动复用、E14 实现侧——所有 IO 行为与适配器逻辑。
- **D 承接**：E4 目录落库、E7 合同、E8 入库链路、E11、E12、E13、E14 策略键、E15——所有新表/新字段/新端口/编排闭环。
- **排除**：运行时上传插件包、RPC/wasm 外置后端、插件注册表热插拔、OSS 驱动插件化、独立插件包分发体系（详见 §6.4）。

---

## 5 补丁包 + 数据库迁移基线：新字段 / 新表 / 新端口如何覆盖

### 5.1 新字段

- **纯读面扩字段（不迁移）**：管理面筛选/统计维度（provider/bucket/status/用户 join、byProvider、ready/uploading/blocked、offload 摘要）先在 `api/contract.go` DTO 与 store 查询层补齐，不扩表（02 §5.1 P0-1）；事实列（mime_type/size/provider/bucket/public_url/status）待 P1 迁移补齐（02 §5.2 P1-4）。
- **配置合同扩字段**：policysettings 键形状扩展（provider/region/pathPrefix/s3Preset/pathStyle/publicBaseUrl/sessionToken/CDN 鉴权等）走键合同 + 严格未知字段拒绝；env 与 policy 双源归属先裁决（02 §6.1）。凭证字段是否入库按 §4.2 E8 裁决。
- **前端字段派生**：表单控件/标签/分区从声明（`Field.Control`、`Kind`、`Domain × Control × Writers`）派生；出现 `key === '<字段名>'` 或 key→文案/控件映射表即第二份清单，按三件套处理（AGENTS.md §2.1）。

### 5.2 新表

- **编号与归属**：下一迁移号 `00074`；新表必须在 `migrations/ownership.txt` 登记归属 capability，G6 校验建表迁移与表归属一致（§2.1）。候选新表（承接 02 §5 批次）：
  - 多行容量账本（替代现有单行 `user_storage_grants`，02 §5.2 P1-1）：来源、订单/商品关联、时长/起止、撤销、幂等键、备注；旧单行数据迁一条 `source=admin` 记录；
  - 资源事实列（02 §5.2 P1-4）：`mime_type/size/provider/bucket/public_url/status`；
  - 存储位置版本化（02 §5.3 P2-2）：scope/owner/provider/digest/valueJSON/testedDigest/testedAt/active；
  - 用户自带 OSS 设置（02 §5.3 P2-1）：含加密凭证字段与 association 绑定口径。
- **迁移顺序**：按 capability 依赖顺序编号；账本迁移先于 payment 发放对接（02 P1-1 → P1-3）；位置表先于签名/卸载解析改写（02 P2-2）。
- **SQL 可移植性**：语句写可移植 `?` 占位，交 `foundation/sqldb` 句柄执行一次 Rebind；bool/time/锁方言分支下沉 codec，store 不自写方言分支（AGENTS.md §3.2）；双库（SQLite + PG）实库测试兜底（02 §5.3 P2-5）。
- **回退口径**：greenfield 无存量，迁移只前进、不写 legacy 兼容层、不留过渡期开关（AGENTS.md §1.2）；上线前在 PG 活库验证迁移与额度重算（02 §5.2 P1-1 风险项）。

### 5.3 新端口

- **后端**：能力缺口先扩对应 capability 的 `api/` 合同与实现，再由 `assembly/` 注入（AGENTS.md §3.3 消费端对齐）；端口按能力轴切分，一条轴一个窄接口，不打包依赖袋；端口参数/返回只收本域自有类型，不引用别域或后端能力包业务 DTO（§3.3 例外仅限业务中立纯值词汇）。
- **跨域编排**：域内只做语义映射 + 编排（顺序与补偿是本分）；计价、权限、幂等键、URL 签发、模型能力事实回流能力包，域内不复制第二份实现（AGENTS.md §3.1）。
- **前端**：`features/<域>/model/ports.ts` 声明端口，`app/` 装配注入；适配器只做 DTO 与错误分类翻译，不重算能力规则、不加投影器/缓存（AGENTS.md §7.12、§7.13）；能力包 `web/src/capabilities/<name>/` 只含合同 DTO/错误分类/端口/真实适配器与窄测，不含页面 JSX。
- **清单三件套**：跨端字段表/操作面声明必须有唯一真源、字节稳定生成命令、陈旧检查；生成物与真源不一致即守卫失败（AGENTS.md §6）。

### 5.4 版本兼容与私有化升级链路

- **升级单位**：单二进制 + 内嵌 migrations（§2.1）；私有化客户升级 = 替换二进制 → 启动时 migrations 按编号幂等应用 → 服务就绪；无独立插件包、无旁路注册表。
- **配置向前兼容**：老 revision 模型快照不重算（D3）；新增配置键带默认值，旧部署升级后不强制补录；严格未知字段拒绝的合同形状变更需在批次说明标注"契约变更"（AGENTS.md S6）。
- **状态迁移**：账本/位置/用户 OSS 表的数据迁移随同批迁移 SQL 完成；旧单行额度不丢（迁 `source=admin`）；撤销/过期口径由迁移后账本计算规则统一（02 §5.2 P1-1）。
- **不支持的形态**：运行期热插拔新协议/新驱动/新渠道；不重启加载的插件更新；第三方独立分发的扩展包；这些在新架构下均无落点（§6.4）。

### 5.5 旧仓插件能力在新仓的承接对照

| 旧仓插件能力 | 新仓承接 | 说明 |
| --- | --- | --- |
| 协议清单 + 请求/响应模板（A 类协议插件） | **A**（清单声明）+ **B**（适配器行为/求值器） | 旧 41 处 `protocol ===` 硬编码是债，不搬家；值域默认值声明化，行为留代码（设计 §D1 补充论证） |
| 支付 RPC/wasm 插件（5 个 official-payment-*） | **B + D**（合同扩展，不复活外置后端） | 新支付渠道走 capability/payment 合同与代码适配器；RPC 子进程/二进制物化体系本期排除 |
| 短信宿主插件 | 裁剪（新仓 sms 能力包合同内固化） | 旧短信仅宿主适配器，无运行时扩展价值；不建插件面 |
| 应用/工作流插件（runninghub、eagle 等） | 后续按 skills/tools 能力包合同承接 | 本轮存储/协议范围内不展开；工具契约与 catalog 制品归 `skills`+`tools`（AGENTS.md §3.1） |
| 上传安装/启停/卸载/目录页面（旧 admin plugins 面） | 不对应新仓能力面 | 新仓渠道/模型目录由 admin 设置面与 logicalmodel 合同承接，不做插件中心 UI |
| OSS 存储驱动/凭证/位置/配额 | **B + D**（§4.2） | 旧仓本就是内置代码，新仓延续内置；不插件化 |

---

## 6 推荐路线、待裁决点、施工批次、不推荐事项

### 6.1 推荐路线

1. **声明层先行（A）**：落地协议 manifest 能力规格 schema 扩展与 codegen 三件套（对齐 design D1–D4）；首批清单覆盖用户点名品牌（02 §4 / 设计 §4：deepseek、openai gpt 系列、gemini 等）；前端选择器/编辑器只读生成物，禁硬编码分派。
2. **行为层随包编译（B）**：协议 adapter 与存储驱动按现有子包/infra 结构扩 kind；新上游协议 = 新 Go adapter + 清单声明；不开放运行时注册口。
3. **持久化与合同走迁移基线（D）**：账本 → 发放对接 → 事实列 → 用户 OSS → 位置版本化，按 02 §5 批次与迁移编号推进；新表/新端口先扩 capability `api/`，再 assembly 注入。
4. **外置进程插件（C）维持排除**：不建插件包格式、注册表、物化目录、隔离沙箱；待真实"不发版接入第三方渠道"需求出现后，按安全/版本/升级成本重新立项评审。

### 6.2 待裁决点（承接 01 §5、02 §6，补插件相关项）

**来自 02 台账（§6.1–6.8，逐项仍是 03 的前置依赖）**：

1. 存储配置真源与发放编排（env / policy 双源归属、容量商品归属与发放/回收边界）；
2. 凭证加密入库：哪些凭证可入库、加密/轮换/撤销方案、association 绑定、密钥来源；
3. 存储位置版本化是否落地、位置模型与资源绑定字段、迁移策略；
4. 供应商矩阵范围（Q3：推荐保留 6 模式，以旧仓已上线实现为参考移植；阿里云原生签名、七牛 CDN 鉴权签名、pathStyle/s3Preset/region 归一化/内网端点/sessionToken 均为明确施工项，S3 兼容仅兜底）与探测历史回显口径；
5. 流式端口与大对象路线（`io.Reader`/分片/预签名直传、阈值基准）；
6. `allowUserS3` 页面归属（两对象 vs 一页两分区）与读取出口策略（CDN 鉴权/严格不回源/私网代理）；
7. RuntimePolicy 设置族是否本轮保留；
8. 转码 / 缩略图 / playback 管线归属。

**来自 01 台账（§5.1–5.9）**：凭证表单是否复刻、6 供应商 vs local|s3、开关页面归属、探测结论持久化、统计口径对齐、配额/扩容能力包归属、RuntimePolicy 去留、用户 OSS 合同承接方式、私有代理/CDN 鉴权语义归属。

**03 新增裁决**：

- **Q1 外置进程插件（C）立项门槛**：什么业务信号触发重新评审（如第三方渠道需独立 SLA/独立发版、私有化客户要求外挂供应商）；评审时必须先补包签名/摘要校验/出站白名单/资源隔离/崩溃看护设施，否则不进入设计。
- **Q2 声明数据的存储形态**：协议清单内嵌二进制（现状）与 logicalmodel 目录 revision 落库（D3）之间，哪些条目走内嵌、哪些走 DB；管理员覆盖项是否进目录 revision。
- **Q3 插件式扩展面是否预留端口**：在不实现 C 的前提下，能力包 `api/` 是否保留未来可注入的窄接口形状（如 provider 目录来源端口），避免将来加进程边界时被迫改合同；裁决口径：只增不删的抽象不预留（AGENTS.md §3.1 通用层准入判据）。

### 6.3 文件级施工批次

> 与 02 §5 批次对齐；下列文件路径为预期落点，动工前按当时 HEAD 复核行号。

**P0 — 声明层收口 + 管理面读面（不迁移或仅读面）**

| # | 工作项 | 落点文件 | 依赖裁决 |
| --- | --- | --- | --- |
| P0-1 | 协议 manifest 能力规格 schema 扩展 + parser 校验 + codegen 生成器 + 陈旧守卫 | `backend/capability/protocol/manifest/**`、`backend/capability/protocol/manifests/gen/**`、`manifests/*.json`；前端 `web/src/capabilities/protocol/contracts.ts`（生成物）；`web/scripts/guard.mjs` `declaration-mirror` | 无（D1 待拍板，设计 §3 行 69） |
| P0-2 | 管理面资源筛选/统计维度补齐（读面，不扩表） | `backend/capability/assets/api/contract.go`、`store/store.go`、`store/sql.go`、`surface/http/handler.go`；前端 `contracts.ts`/`ports.ts`/adapter | 无 |
| P0-3 | 配置双源一致性补全（CDN 纳入比对） | `backend/cmd/server/main.go:300-326`、`backend/cmd/server/infra/config.go` | 02 §6.1 |
| P0-4 | 自检错误细分、并发锁与限流 | `backend/cmd/server/infra/s3.go`、`localfs.go`、assets 自检子包；HTTP 响应分类化 | 02 §6.4 |
| P0-5 | 被引用资源引用明细 | `backend/capability/assets/api/contract.go`、`deletion`/`refs` 读取、handler 仲裁 | 无 |

**P1 — 容量运营闭环（迁移 `00074` 起）**

| # | 工作项 | 落点文件 | 迁移 | 依赖裁决 |
| --- | --- | --- | --- | --- |
| P1-1 | 多行账本迁移（来源/订单关联/时长/撤销/幂等/备注）；旧单行迁 `source=admin` | `backend/migrations/00074_assets.sql`；`store/sql.go`；`quota` 子包；`api/contract.go`；`handler.go` | 是 | 02 §6.1 |
| P1-2 | 容量运营 API/UI：admin 用户存储面板、grant/revoke；用户侧 grants 读面 | `api/contract.go`；`surface/http/handler.go`；账本子包；前端 `AssetAdminPort`/account 端口与面板 | 随 P1-1 | 无 |
| P1-3 | payment 存储商品发放对接：订单完成按 `reference_key` 幂等写账本；退款回收规则 | `payment/checkout` 解除拒售；`payment/api` 发放入口；`assembly/slice1.go` 注入；assets `Grant/Revoke` | 复用 P1-1 表 | 02 §6.1 |
| P1-4 | 资源事实列补齐（mime/size/provider/bucket/public_url/status） | 迁移 `00075_assets.sql`；`resourceColumns`；ingest/catalog 写入；DTO 透出 | 是 | 无 |
| P1-5 | 运营读面：offload/deletion 任务列表（status/attempts/last_error/next_attempt_at） | `api/contract.go`；store 查询；`handler.go` 新增 GET；前端告警条接线 | 否 | 无 |
| P1-6 | 多供应商驱动（6 模式，按旧仓已上线实现移植，不设实测前置门）：COS/TOS/Kodo/阿里云 OSS（原生签名）、七牛 CDN 鉴权签名、pathStyle/s3Preset/region 归一化/内网端点/sessionToken；S3 兼容仅兜底 | `cmd/server/infra/<driver>.go` + provider 预设声明 + `ObjectStore` 端口；access 投递语义；移植依据见 02「旧仓各供应商实现移植依据」节 | 否 | Q1/Q2（配置形状/凭证） |

**P2 — 用户 OSS、位置版本化、流式（先裁决再动工）**

| # | 工作项 | 落点文件 | 迁移 | 依赖裁决 |
| --- | --- | --- | --- | --- |
| P2-1 | 用户自带 OSS 全链路：设置表、合同、平铺子包、装配、前端门控、`allow_user_s3` 消费 | 新迁移；`capability/assets/` 新子包；`surface/http` `/assets/settings/oss` GET/PATCH/POST test；`AccountPorts` + adapter | 是 | 02 §6.2、§6.3 |
| P2-2 | 存储位置版本化：locations 表、资源绑定、签名/卸载按位置解析 | 新迁移；子包；`access` 解析改写；资源表位置列 | 是 | 02 §6.3 |
| P2-3 | CDN 公网源站/私网代理/强制下载头等投递语义补齐 | `cmd/server/infra` 驱动投递 + access | 否 | 02 §6.4 |
| P2-4 | 流式端口 / 真实 multipart / 预签名直传 | `api.Objects` 流式化；`Join` multipart；预签名端点；LocalStore/S3Store 同步 | 否 | 02 §6.5 |
| P2-5 | PG 活库验证；故障注入（凭证错/缺桶/5xx/超时/取消）；新仓真实端点联调 | `pg_live` 用例；驱动错误分类与重试注入测试 | 否 | PG 环境 |

### 6.4 不推荐做什么

1. **不复活旧仓运行时上传插件包体系**：不建 `.yingce-plugin` 包格式、包目录、上传安装/停用/卸载 API、插件中心前端页面；新仓渠道/模型目录由 admin 设置面与 logicalmodel 合同承接。
2. **不做外置进程插件（C）**：本期不引入 RPC 子进程、wasm 运行时、独立插件二进制物化/回收体系；安全隔离与版本协商设施在新仓为空，先做即制造第二套测试面与运维面。
3. **不把 OSS 驱动做成插件**：存储实现延续内置代码（旧仓事实 + 新仓 `cmd/server/infra` 边界）；不建 storage provider 插件轴，不在 capability 或 foundation 放存储可插拔注册表。
4. **不搬旧仓硬编码**：旧 41 处 `protocol ===` 与 key→控件/文案表是债，不 elif 搬家；值域默认值走清单声明，前端只读生成物。
5. **不写 legacy 兼容层 / 过渡期开关 / 双写双读**：greenfield 无存量，直接改真实实现并同批更新调用方、类型与测试（AGENTS.md §1.2）。
6. **不在 foundation 放存储 DTO 或能力包业务合同**：业务 DTO 留各自 capability `api/`；foundation 只收业务中立纯值与底层公共契约（AGENTS.md §3.3）。
7. **不引第二套前端 UI 体系**：Radix + shadcn 通吃，不引入 antd，不留"后台切 AntD"例外（AGENTS.md §7.5）。
8. **不预留只增不删的抽象**：未来插件化所需端口不在本轮提前铺开；通用层准入必须命中"自有不变量 / 同构协议多消费 / 真实复用"其一（AGENTS.md §3.1）。
9. **不做运行期 DDL 插件或旁路注册表**：新表/新字段全部进迁移基线与 ownership 登记；不允许插件自带 schema 落地。
10. **不在业务模块直连浏览器/IO 或按字符串路由工具**：IO 走 foundation 端口与已登记观测点；工具/skill 目录归 `skills`+`tools` 能力包，域内不复制第二份清单（AGENTS.md §3.1、§7.13）。

---

## 附：证据索引

**旧仓**
- 插件运行时：`backend/internal/plugincenter/registry.go`（Install/Enable/Uninstall/registry 读写）、`runtime.go`（Runtime/New/bootstrapBuiltInPlugins）、`reload.go`（冻结重建、支付/短信策略、payment registry）、`policy.go`（来源/类型/scope 裁决表）、`official_packages.go`（官方目录/摘要缓存）、`payment_runtime.go`（二进制物化）。
- 协议解析：`backend/internal/protocol/manifest.go:108`（`LoadInstalledProviders`）、`protocol/registry.go:15`（`NewRegistry`）。
- 插件路由：`backend/internal/handler/plugin.go:19-229`。
- 清单样例：`plugin-packages/openai-chat-completions/manifest.json`、`plugin-packages/official-payment-wechat-native/manifest.json`。
- 存储内置：`backend/internal/storage/`（s3.go、volcengine.go、location.go、quota.go、settings.go、application_*.go、delivery.go）。

**新仓**
- 协议能力包：`backend/capability/protocol/module.go:38-85`、`api/deps.go:6-9`、`registry/registry.go:13-25`、`manifests/generated.go:1-7`、`manifests/gen/main.go`。
- 执行侧：`backend/capability/provider/module.go:23-63`。
- 模型目录：`backend/capability/logicalmodel/`（catalog/defaultmodels/group/routing/attempts/capabilityguard）。
- 存储驱动：`backend/cmd/server/infra/config.go:117-124`、`s3.go`、`localfs.go`、`storage.go`、`drivers.go`。
- 迁移基线：`backend/migrations/migrations.go:22-49`、`backend/migrations/ownership.txt`（G6 规则）。
- 设计定稿：`docs/design/gen2/model-protocol-alignment-2026-12-21.md`（D1–D4 行 64–78、§4 行 91–93）。
- 前置台账：`01-ui-parity.md` §0/§1/§1B/§2/§3/§5；`02-backend-infra-gaps.md` §0/§1/§2/§3/§5/§6。
