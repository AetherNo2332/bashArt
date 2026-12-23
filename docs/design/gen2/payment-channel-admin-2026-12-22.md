# 支付渠道管理面（老仓 `/admin/payments` 缺口）策划案

> 日期：2026-12-22　状态：**策划 + 施工完成（2026-12-22）；§9 裁决结果见文首「裁决记录」**。落地批次：P0 声明层 `916a06a53` → P1b 5 适配器 `02f9d8a18` → P1a 管理面后端 `68175e832` → P1c 接线 `d80daadc2` → P2 前端 `e91c34c16`。遗留：商品读列表接口未实现（前端 gap B-06）、用户侧下单未接（Q4 另立）、双库 PG live 验证待补。
>
> **裁决记录（2026-12-22）**：Q1 **首批 5 渠道全做**（支付宝 `alipay-page-pay`、微信 `wechat-native`、虎皮椒 `xunhupay-aggregate`、支付FM `zhifufm-pay`、易支付 `epay`）；Q2 **不做真实商户联调**——老仓已上线验证过协议用法，直接照搬协议行为，以进程内 Go 适配器 + 契约测试 fail-closed 落地，不接真实通道。其余按策划建议默认值：Q3 货币/汇率归 `capability/payment` 新 `settings` 子包；Q4 用户侧下单流程不在本轮（另立）；Q5 商品写面与渠道配置同批；Q6 路由 `payments`(订单)/`payment-reconciliations`(对账)/`payment-channels`(渠道)/`payment-products`(商品)/`payment-settings`(设置)。协议字段真源见 `backend/capability/payment/manifests/`（P0 声明层）。
> 证据口径：三路只读侦察（老仓支付页面 / 新仓后端支付架构 / 新仓前端 admin 体系）+ 设计定稿 `payment-*.md`、`03-plugin-extension-design-draft.md`（E7）、`declaration-ledger.md`。所有结论带 `路径:行` 定位，动工前按当时 HEAD 复核行号。
> 铁律：老仓 `open-ai-canvas` 只读参考行为，不抄实现、不迁移、不双写、不兼容；new greenfield 无存量，不写 legacy 兼容层。

---

## 0 结论摘要

1. **缺口不是"支付能力"，是"配置管理面"**。新仓 `capability/payment` 已完整落地「充值下单 → 回调入账 → T+1 对账 → admin 订单/对账读、导出、查单/关单写（含审计）」；`billing` 是唯一账本、`channeladmin` 是 **AI 模型渠道**（与支付无关）、`modules/drama/billing` 是纯编排无越界。订单/对账两 Tab 已补齐，**真正缺的是老仓另外两个 Tab：支付渠道配置、充值商品配置，外加货币/汇率设置**。
2. **不复活外置插件体系**。E7 裁决（`03-plugin-extension-design-draft.md:206,268`）明确：新支付渠道走 **进程内 Go 适配器（B）+ 迁移基线/合同扩展（D）+ 配置字段声明（A）**；老仓 `.yingce-plugin` 包、RPC/wasm 外置后端、热插拔注册表本期**排除**（C）。支付宝/虎皮椒作为**随二进制发版的进程内适配器**实现，不做运行时上传/启停/卸载。
3. **一条能力轴，归属唯一**。渠道配置表、写接口、读模型、密钥全部落 `capability/payment`（同一下单/回调能力轴的配置面，配置写者只能有一个）；不新建 capability、不塞进 `channeladmin`（混 AI 渠道轴）、不塞进业务域（域只做顺序与补偿）。
4. **低耦合的三个支点**：① 配置字段/支付方式/渠道 ID 走**声明真源 + codegen + 陈旧检查 + 禁手写守卫**（跨端清单三件套），前端零手写第二份清单；② 密钥复用 `foundation/credential` AES-256-GCM，脱影投影 + `CredentialReader` 模式（参考 `channeladmin`），不新造加密；③ 厂商适配器实现边只在 `cmd/server/infra`（进程内、随包发版），由 `assembly/` 注入，`capability/payment` 只持有 `api/deps.go` 窄端口。
5. **路由冲突要先解**：前端 `/admin/payments` 已被"支付充值订单列表"占用（`registry.ts:464-492`），文案却写"商品、订单与支付渠道配置"（`messages/zh-CN.ts:473-474`）。按声明驱动的注册表重组为三条配置对象：`payments`(订单)、`payment-reconciliations`(对账)、`payment-channels`(渠道配置)，商品/设置归入其中或另立，见 §9 待裁决。

---

## 1 事实基线

### 1.1 老仓 `/admin/payments` 功能面（只读侦察）

入口 `web/src/pages/admin/payments/payments-page.tsx:103` `AdminPaymentsPage`，4 个 Tab、约 30 个 HTTP 路由、**平台不提供退款**（仅查单/关单/对账补发，`:723`）。

| Tab | 功能 | 关键定位 |
| --- | --- | --- |
| 支付渠道 | 只读渠道表（品牌/ID/支付方式/状态/自动关单分钟/配置版本 vN）；"配置"抽屉：`enabled`、`closeAfterMinutes`(5~1440)、按 `configFields` 动态表单、密钥只显占位符、保存生成新配置版本 | `payments-page.tsx:462-504,260-288,1000-1069` |
| 充值商品 | 默认货币 CNY/USD + 汇率输入；商品 CRUD（kind=credits/storage、货币、售价、权益、4 种上架策略、排序、上架开关，无删除） | `payments-page.tsx:506-567,290-352,1071-1193` |
| 支付订单 | 关键词/状态/渠道/时间口径/日期筛选；详情、同步状态、关闭、CSV 导出（≤10000 行） | `payments-page.tsx:569-665,921-998` |
| 支付对账 | 手动触发（渠道+账单日期）、汇总表、明细抽屉、7 种结果筛选、3 类 CSV 导出 | `payments-page.tsx:667-702,436-458,1195-1244` |

**5 个渠道 / 5 个插件包**：`alipay-page-pay`（支付宝电脑网站/redirect，查单+关单+验签+账单）、`wechat-native`（微信 V3 Native 扫码）、`xunhupay-aggregate`（**虎皮椒**，聚合微信/支付宝，qr_code/redirect，**无独立关单、无交易账单**）、`zhifufm-pay`（支付FM，无账单）、`epay`（易支付，V2 不支持查单/关单/账单）。字段级 `secret:true` 的密钥管理端不回显，只返回 `secretConfigured[field]`（`payment_providers.go:208-214`）。

**插件架构**：manifest `contributes.paymentProviders[]` 声明 ID/标签/图标/收银方式/配置字段/回调词表；宿主启动扫描校验 SHA-256、按 GOOS/GOARCH 物化二进制，对每个 provider 建 `NewRPCProvider` 组成 `payment.Registry`（`protocol_plugins.go:450-523`）。协议 `yingce.payment/v1` 6 个 operation：`validate_config/create_order/query_order/close_order/verify_notification/download_trade_bill`（`payment/rpc.go:35-39`）。配置存 `payment_provider_configs`（不可变版本化，AES-GCM 密文 + digest），货币/汇率存 `system_settings.payment_settings`。
> 这套"宿主守不变量（订单/幂等/密钥/入账/对账）+ 插件只做渠道协议"的**边界**值得借鉴；但"运行时上传/物化/RPC 子进程"的**形态**按 E7 不迁。

### 1.2 新仓现状（HEAD 侦察）

| 组件 | 现状 | 定位 |
| --- | --- | --- |
| `capability/payment` | 已落地充值→回调→对账→admin 读/导出/查单/关单写；**单一 `Provider` 字符串 + fail-closed 空网关**，零渠道配置表/写接口/插件发现/密钥管理 | `api/contract.go:41-363`、`api/deps.go:25-214`、`facade.go:6-16`、`module.go:37`、`assembly/slice1.go:1286-1313` |
| `capability/billing` | 唯一计价/账本/退款补偿；与 payment 经 `Creditor` 接缝，无重复实现 | `billing/api/contract.go:99-235,800-814` |
| `capability/channeladmin` | **AI 模型上游渠道**（目录/模型/价格档/调用日志），与支付零依赖；其"脱敏展示 + `CredentialReader` + 写操作审计"模式可参照 | `channeladmin/api/contract.go:1-13,42-73,444-524` |
| `modules/drama/billing` | 纯函数编排，不算钱/不判权限/不拼 URL/不自开账本 | `modules/drama/billing/billing.go:43-112` |
| 迁移 | 已用 `00001`–`00078`；payment 5 表登记 owner=payment；**下一可用 `00079`** | `migrations/ownership.txt:45-49`、`migrations/` 目录 |
| 密钥底座 | 平台 AES-256-GCM `foundation/credential` + `BASHART_CREDENTIAL_KEY` | `foundation/credential/credential.go`、`infra/config.go:48-53,466-484` |
| 前端 admin | React 19 + TS + Vite，声明驱动单页注册表 `ADMIN_CONFIGS`；`/admin/*` 一条路由，页面/菜单/搜索/表单/列表全派生；能力包统一五文件模板（contracts/ports/adapter/index/test，无 JSX） | `features/admin/model/configs/registry.ts:297`、`app/router.tsx:125-133`、`web/src/capabilities/*` |
| i18n | 自研内核（非 vue-i18n），`{x}` 单花括号占位符，两语言占位符集合强校验 | `web/src/i18n/index.ts:158`、`scripts/gen-i18n.mjs:97,170-172` |

### 1.3 设计定稿裁决（不可违背）

- **E7**（`03-plugin-extension-design-draft.md:206,268,343-344`）：支付渠道 = B + D；不复活 RPC/wasm 外置后端、不建插件包格式/注册表/物化目录/隔离沙箱、不做运行时热插拔。
- **payment-admin-wiring**（`payment-admin-wiring-2026-12-18.md:53,258`）与 **write-surface**（`payment-admin-write-surface-2026-12-18.md:45`）：明确"渠道/商品/支付设置写面 不迁（本设计），另立设计"——**本策划案即这份"另立设计"**。
- **payment-extraction**（`payment-extraction-2026-12-18.md:143-166`）：旧 `payment_provider_configs`/`model_pricings` 因零引用删除；本策划要重建的是**新形状**的配置表，不是恢复旧表结构。
- **声明三件套**（`declaration-ledger.md:12-21,25-44`）：跨端清单必须"唯一真源 + 字节稳定生成 + 陈旧检查 + 禁手写守卫"；前端出现 `key === '<字段名>'`、key→文案/控件映射表即第二份清单。

---

## 2 功能面对照表（老 → 新 → 缺口 → 归属）

| 老仓 Tab | 老仓功能 | 新仓现状 | 缺口判定 | 归属 |
| --- | --- | --- | --- | --- |
| 支付订单 | 筛选/详情/查单/关单/导出 | `payment` 已落地 `AdminRead/AdminWrite/AdminExport` | ✅ 无缺口（仅 `facade.go` 缺 `AdminExport` 别名，D-4 词表未导出，属小补） | 已有 |
| 支付对账 | 手动触发/汇总/明细/导出 | `payment` 已落地 | ✅ 无缺口 | 已有 |
| **支付渠道** | 渠道列表 + 配置抽屉（启停/关单分钟/密钥字段/版本） | 无配置表/接口/UI，仅单一 Provider 空网关 | ❌ **全缺** | `capability/payment` 新子包 + infra 适配器 + manifest 声明 |
| **充值商品** | 商品 CRUD + 上架策略 | 表 `topup_products` 在、DTO `api.ShopProduct` **只读**，无写面/UI | ❌ **写面 + UI 缺** | `capability/payment` 扩 `ShopProduct` 写轴 |
| **货币/汇率设置** | 默认货币 + USD/CNY 汇率 | 无 | ❌ **缺** | 归属待裁决（§9-Q3） |
| 用户侧下单 | 收银台跳转/二维码/轮询/幂等键 | 老仓在 `web/components/payment`，新仓用户侧未见对应 | ⚠️ 需确认是否 in-scope（§9-Q4） | 若做，归用户侧 capability/payment |

---

## 3 缺口清单（结构化）

### 3.1 后端（9 项）

| # | 能力项 | 判定 | 定位 / 说明 |
| --- | --- | --- | --- |
| B1 | 渠道配置持久化表（版本化不可变、密文+digest、启停、关单分钟） | 缺失 | `migrations/` 现 5 表无配置表；旧表已删（`payment-extraction:143-166`）。新迁移 `00079`，owner=payment |
| B2 | 渠道配置写接口（增/改/启停/测试连接） | 缺失 | `api/contract.go` 无渠道接口；`handler.go:103-142` 无路由；需扩 `api.Admin*` + HTTP |
| B3 | 按 provider 分发的网关路由 + 进程内适配器（支付宝/虎皮椒） | 缺失 | 现单一 `api.Deps.Provider`(`deps.go:214`)、`paymentGateway` 全 fail-closed(`slice1.go:1286-1313`)；需 provider 路由表 + 2 个 Go adapter |
| B4 | 密钥字段声明 + 安全存储 + 脱敏投影 | 缺失（有底座） | `payment/api` 无 secret DTO；复用 `foundation/credential` + `channeladmin` 的 `CredentialReader` 模式 |
| B5 | 渠道/支付方式/配置字段跨端清单 | 缺失 | `web/src/capabilities/payment/contracts.ts` 无 provider DTO；`declaration-ledger.md` 无 payment 条目；状态/kind 词表未导出（D-4） |
| B6 | 门面导出面 | 需扩展 | `facade.go:6-16` 缺 `AdminExport` 别名；无渠道配置轴；`handler.go:42-63` Deps 无渠道端口 |
| B7 | admin 渠道配置读模型（脱敏列表/详情/启用态/支付方式声明字段） | 缺失 | 订单/对账读模型齐备(`contract.go:58-78,118-190`)，渠道读模型缺 |
| B8 | 商品管理写面（topup_products CRUD） | 缺失 | 表在(`ownership.txt:45`)、`api.ShopProduct` 只读(`deps.go:98-101`)，无写轴/UI |
| B9 | 审计 + admin 鉴权 | **已有/复用** | `requireAdmin`(`handler.go:550-558`)、`Deps.Audit`(`deps.go:201-206`)、同事务审计(`checkout:499-521`)，渠道配置写沿用同一口径 |

### 3.2 前端（6 项）

| # | 项 | 落位 |
| --- | --- | --- |
| F1 | `/admin/payments` 路由占用冲突，需按注册表重组 | `registry.ts:464-492` C 组 |
| F2 | 渠道配置页声明对象（gap 诚实空壳先行） | `registry.ts` C 组新增 `payment-channels` |
| F3 | 能力包扩 `ChannelAdmin` 能力轴（DTO/端口/适配器/窄测） | `web/src/capabilities/payment/` 五文件 |
| F4 | 配置字段表单从声明生成（零手写字段清单） | 消费 §4.2 codegen 产物 + `config-form.tsx` |
| F5 | i18n 两语言 key + 生成 | `features/admin/messages/{zh-CN,en-US}.ts` + `i18n:gen` |
| F6 | 装配注入（能力适配器 → AdminPorts） | `app/adapters/payment-*.ts`、`route-modules.ts:230-284` |

---

## 4 低耦合分模块设计

### 4.1 后端模块划分

**在一个能力包内，按能力轴切平铺子包**（遵循 S1–S6：一个子包一个 `<sub>.go` 门面、内脏放 `internal/`、禁 `internal/shared/common/pkg/utils`、唯一 `New(deps)`）：

| 模块 | 位置 | 职责（一条能力轴） | 不做什么 |
| --- | --- | --- | --- |
| 现有 `checkout` | `capability/payment/checkout` | 下单/回调/对账/订单写 | 不动 |
| 现有 `records` | `capability/payment/records` | 订单/对账读 + 导出 | 不动 |
| 现有 `store` | `capability/payment/store` | 5 表 SQL | 扩渠道配置表 SQL（同 owner） |
| **新 `channels`** | `capability/payment/channels/` + `channels/internal/` | **渠道配置生命周期**：配置版本化写入、启停、脱敏读、测试连接编排；只经 `api/deps.go` 端口消费 credential/gateway/audit | 不持有厂商 SDK、不算钱、不判权限、不拼 URL |
| 新 `settings`（或并入 `channels`，§9-Q3） | `capability/payment/settings/` | 默认货币 + 汇率读写（若归 payment） | 不建第二份货币表 |
| 适配器实现边 | `cmd/server/infra/paymentproviders/` | 支付宝/虎皮椒的 `Open/Parse/Settlements/Query`（进程内 Go，随包发版） | 不放 capability、不 fork 子进程、不运行时注册 |
| 网关路由 | `assembly/` | 按 provider ID 分发到适配器；构造期注入，冻结 | 无包级可变全局、无 `Register*` 钩子（G4） |

**依赖方向（DAG）**：
```
capability/payment/api  ←  assembly  ←  cmd/server/infra/paymentproviders (适配器)
        ↑ (端口注入)            ↑
foundation/credential   foundation/tx, foundation/sqldb, foundation/audit
```
- `capability/payment` **不 import** `billing`/`affiliate`/`channeladmin`/`storagequota` 实现；只经 `api/deps.go` 端口 + foundation。
- 厂商适配器实现边**只**在 `infra/`、`assembly/`；`capability/payment` 只认 `api.Gateway` ABI。

### 4.2 声明层：跨端清单三件套（关键）

把老仓"配置字段写在 manifest 又硬编码在宿主"的双份清单病根，改造成单一真源：

| 清单 | 唯一真源 | 生成物 | 陈旧检查 | 禁手写守卫 |
| --- | --- | --- | --- | --- |
| 渠道 ID / 标签 / 收银方式 / 能力（是否支持关单、对账） | `capability/payment/manifests/*.json`（首批 alipay-page / xunhupay） | `manifests/generated.go`（Go，gen 确定性生成，无包级 var 过 G4）+ 前端 `web/src/capabilities/payment/contracts.ts` 的生成段 | `generated_test.go` 逐字节比对磁盘 JSON 与 `Documents()` | 前端 `protocol === '<provider>'`、`key === '<字段名>'`、key→文案/控件映射表由 `guard.mjs` 禁 |
| 配置字段 `configFields`（name/type/secret/required/校验） | 同上 manifest `configuration.fields` | 随生成物进前端；表单从声明派生 | 同上 | 前端不得手写字段数组/控件映射 |
| 回调结果词表（success/failure 判定） | 同上 manifest `notificationSuccess/Failure` | 随生成物 | 同上 | 同上 |
| 支付方式枚举 | 同上 manifest `checkoutMode/methods` | 随生成物 | 同上 | 同上 |

- **校验字段"怎么用"**：字段声明带 `Control`（text/password/textarea/select/switch）+ `Kind`，与 `declaration-ledger.md:28-30` 的 canvas 控件形状同构；表单分区/控件/标签从声明派生，不靠字段名字面量。
- **虎皮椒能力差异进声明**：`supportsClose=false`、`supportsReconcile=false`，前端据此**禁用**相应按钮，避免老仓"对账名不副实"（§1.1 风险 5）。
- **登记债务**：在 `declaration-ledger.md` §2 新增 payment 行，状态"已收敛"或"待施工"。

### 4.3 密钥与安全

- 复用 `foundation/credential` AES-256-GCM（`enc:v1:` 前缀 + `BASHART_CREDENTIAL_KEY`），**不新造加密、不落盘主密钥**（老仓 `.settings-key` 明文落盘是反面案例，§1.1 风险 2）。
- 渠道配置表存密文 `config_cipher` + `config_digest`，版本不可变；写新版本不改旧行（回调钉住配置版本，对齐老仓订单钉住 `ProviderConfigID/Version` 的正确做法）。
- 管理端读模型**只返回脱敏投影**（字段名 + `configured:bool` + 占位符），密钥明文只经 `CredentialReader` 端口给装配侧适配器（`channeladmin/api/contract.go:520-524` 先例）。
- 验签用恒定时间比较（老仓 `strings.EqualFold` + 错误信息拼期望签名是隐患，§1.1 风险 8）。

### 4.4 前端模块划分

- **能力包** `web/src/capabilities/payment/` 扩 `ChannelAdminPort` 轴：`contracts.ts`（wire DTO + 分类化 error）、`ports.ts`（渠道读/配置写/启停/测试连接，一条轴一个窄接口）、`adapter.ts`（`requestJson` + `classify`）、`index.ts` 窄再导出、`adapter.test.ts`（伪造 fetchImpl）。**不复用 `channeladmin` 的 AI 渠道 DTO**（混轴）。
- **admin 页面**：`registry.ts` C 组加配置对象（声明 `id/group/route/titleKey/kind/port/columns/actions/rowActions`），`router.tsx`/`admin-top-bar.tsx` **零修改**；优先复用 `config-list.tsx` + `controls/{stat-card,status-badge}.tsx`；配置抽屉另建 `ui/dialogs/payment-channel-dialog.tsx`（对标 `channel-dialog.tsx:26-74`，凭证留空保留旧值）。
- **诚实空壳**：后端合同未到位前，页面以 `gap`/`gapLabelKey` 声明 + disabled 动作落位，**不造假数据**（`api/unavailable-ports.ts:24-29` 无状态回退）。
- **i18n**：`features/admin/messages/{zh-CN,en-US}.ts` 增 key（前缀 `admin.config.<id>.*`、`admin.action.*`、`admin.field.*`），`bun run i18n:gen` 更新 generated registry，`bun run i18n:check` 校验占位符一致。

### 4.5 明确不落位（解耦红线）

| 不放 | 原因 |
| --- | --- |
| `capability/channeladmin` | 管 AI 模型渠道，复用混轴、跨能力越界（G2/G5） |
| `capability/billing` / `affiliate` | 唯一账本/返佣，渠道配置非其能力轴 |
| `modules/*` | 业务域只做顺序与补偿，不算钱/不判权限/不拼 URL（`AGENTS.md` §3.1 薄厚原则：业务域薄、能力包厚） |
| `foundation/` | 只放业务中立纯值；渠道配置 DTO 是 payment 业务合同（`AGENTS.md:3.3`） |
| 运行时插件包 / RPC 子进程 / 注册表热插拔 | E7 排除（C），无签名/沙箱/隔离设施，先做即造第二套测试面 |
| 前端第二套 UI 体系 | Radix + shadcn 通吃，禁 antd（§7.5） |

---

## 5 分批次施工计划

> 每批收尾：`go build`/`go test`（逐包）+ 前端 `bun run verify` + `bun run i18n:check` + **立即 commit**（写域隔离，见 §6）。动工前复核行号与迁移号。

### P0 — 声明层收口（无业务代码，先定真源）

| # | 工作项 | 落点 | 依赖 |
| --- | --- | --- | --- |
| P0-1 | 支付渠道 manifest schema（渠道/配置字段/能力/回调词表）+ parser 校验 + `gen` 生成器 + 前端 DTO 生成段 | `capability/payment/manifests/*.json`、`manifests/gen/`、`generated.go`、`web/src/capabilities/payment/contracts.ts` | 首批渠道范围（§9-Q1） |
| P0-2 | 陈旧检查 + 禁手写守卫（generated_test 逐字节 + `guard.mjs` declaration-mirror 扩展 + `declaration-ledger.md` 登记） | `generated_test.go`、`web/scripts/guard.mjs`、`declaration-ledger.md` | P0-1 |

### P1 — 后端合同 + 迁移 + 实现（能力面落地）

| # | 工作项 | 落点 | 迁移 |
| --- | --- | --- | --- |
| P1-1 | 新表迁移（渠道配置版本表 + 可选 settings 表）+ ownership 登记 | `migrations/00079_payment.sql`、`ownership.txt` | 是 |
| P1-2 | `api/` 扩渠道配置/商品写轴 + 脱敏 DTO + 词表导出；`facade.go` 补 `AdminExport` 别名 | `api/contract.go`、`api/deps.go`、`api/errors.go`、`facade.go` | 随 P1-1 |
| P1-3 | `channels` 子包（配置版本化/启停/脱敏读/测试连接编排）+ `settings` 子包（若定） | `capability/payment/channels/**`、`settings/**` | 随 P1-1 |
| P1-4 | `store` 扩渠道配置 SQL（条件更新 + 版本唯一 + 双库方言下沉） | `store/store.go`、`store/internal/query/` | 随 P1-1 |
| P1-5 | HTTP 面扩 `/payment/admin/channels*` + 商品写路由 + 审计接线 | `surface/http/handler.go` | 否 |
| P1-6 | 进程内适配器（支付宝、虎皮椒）+ provider 路由 + assembly 注入 | `cmd/server/infra/paymentproviders/`、`assembly/` | 否（Q1/Q2：渠道范围/真实凭据） |
| P1-7 | 契约测试扩渠道配置用例 + 双库实库验证（PG `pg_live`） | `api/contracttest/`、`migrations` 测试 | 随 P1-1 |

### P2 — 前端接通（页面落地）

| # | 工作项 | 落点 | 依赖 |
| --- | --- | --- | --- |
| P2-1 | 能力包 `ChannelAdmin` 轴（contracts/ports/adapter/index/test） | `web/src/capabilities/payment/` | P1-2 合同 |
| P2-2 | admin 注册表重组 + 渠道配置页 + 配置抽屉（从声明生成表单） | `registry.ts`、`ui/dialogs/payment-channel-dialog.tsx` | P0-1、P2-1 |
| P2-3 | 装配注入 + 移除 gap + i18n 两语言 + 守卫/测试 | `app/adapters/payment-*.ts`、`route-modules.ts`、`messages/*.ts` | P2-1、P2-2 |

---

## 6 写域隔离与并行策略

| 写域 | owner | 说明 |
| --- | --- | --- |
| `docs/**`、`go.mod`、`cmd/server/**`、`assembly/**`、`migrations/ownership.txt`、守卫脚本/白名单 | **集成者（主 agent）** | 共享文件，子 agent 不碰 |
| `capability/payment/manifests/**`、`generated.go`、`gen/**`、`generated_test.go` | 子 agent A（P0） | 声明层写域 |
| `capability/payment/{channels,settings}/**`、`store/**`、`api/**`、`facade.go`、`surface/http/**` | 子 agent B（P1-2…P1-5） | 后端能力写域，与 A 不重叠（A 只写 manifests/generated） |
| `cmd/server/infra/paymentproviders/**`、`assembly/**` 中 payment 段 | 子 agent C（P1-6） | 适配器/装配写域；`assembly/**` 由集成者合并 |
| `web/src/capabilities/payment/**`、`features/admin/**`、`app/adapters/payment-*.ts`、`messages/*.ts` | 子 agent D（P2） | 前端写域 |

- 每个子 agent **只动自己写域**，完成后主 agent 验证 + `git commit --only -- <pathspec>` 精确提交（本工作区有并发 session，禁止混入他人 staged 改动；`.codegraph/`、`web/dist/` 不提交）。
- P0 真源未定前不派 P1/P2（避免前端手写清单返工）；P1 合同未定前 P2 只落诚实空壳。

---

## 7 验证口径

- **后端**：逐包 `go build` / `go test`（R4 逐域，不混跑 `./...`）；`api/contracttest` 覆盖配置版本化、启停、脱敏、幂等、fail-closed；迁移在 SQLite 实库 Apply + PG `pg_live` 双库验证（新 SQL/事务按 `AGENTS.md` §10 施工与验证纪律「数据库双目标验收」）。
- **守卫**：G1 导出白名单、G3 deps 引用面、G4 无全局注册钩子、G6 ownership、G8 禁轮询；`declaration-mirror` 禁第二份清单。
- **前端**：`bun run verify` + `bun run i18n:check` + `registry.test.ts`（路由唯一/前缀/缺口清单）+ `adapter.test.ts`（伪造 fetchImpl）+ `admin-page.mount.test.tsx`。
- **禁止**：E2E/RUM/SSR/浏览器自动化（无稳定页面时造假的证据，§1 边界）；非窄测试不接真实支付通道（无商户凭据）。

---

## 8 老仓风险 → 新仓规避（不做什么）

| 老仓风险 | 新仓规避 |
| --- | --- |
| manifest 与宿主硬编码双份清单（风险 1） | 声明真源 + codegen + 守卫（§4.2） |
| 加密主密钥落盘无轮换（风险 2） | `foundation/credential` + env 注入（§4.3） |
| 支付域直写多域表（风险 3） | 端口注入 + 唯一账本，payment 不 import 别域实现（§4.1） |
| 导出标签与前端文案双份（风险 4） | 导出列/文案从声明派生 |
| 虎皮椒/支付FM/易支付无账单，对账名不副实（风险 5） | `supportsReconcile` 进声明，前端禁对应操作（§4.2） |
| 货币/汇率强耦合硬编码（风险 6） | 设置归单一模块（§9-Q3），配置字段进声明 |
| 插件无 OS 沙箱、RPC 每请求起进程（风险 7） | 进程内 Go 适配器，E7 排除 C |
| 非恒定时间验签（风险 8） | 恒定时间比较（§4.3） |
| 巨型 390 行 Handler（风险 11） | 路由按能力轴拆，动作表驱动 |

---

## 9 待裁决点（开工前需拍板）

| # | 问题 | 建议 | 影响 |
| --- | --- | --- | --- |
| Q1 | 首批渠道范围？ | **支付宝（alipay-page）+ 虎皮椒（xunhupay）** 两个起步（覆盖用户点名），微信/支付FM/易支付按声明追加即可 | P0 manifest 数量、P1-6 适配器数 |
| Q2 | 是否有真实商户凭据可做联调？ | 无则 P1-6 只做适配器 + 契约测试（fail-closed），不接真实通道 | 验证口径（§7） |
| Q3 | 货币/汇率设置归哪里？ | 建议归 `capability/payment` 新 `settings` 子包（owner=payment，避免跨域）；若已有 policysettings 约定则改走其键 | P1 表结构、模块划分 |
| Q4 | 用户侧下单流程（收银台/二维码/轮询/幂等键）是否 in-scope？ | 本策划聚焦 admin 配置面；用户侧另立策划，除非你要求一并补 | 范围（可能新增前端用户侧批次） |
| Q5 | 商品管理写面是否本批一起做？ | 建议与渠道配置同批（同属"配置管理面"，复用 P1-2/P2-2 骨架） | P1-8、P2 范围 |
| Q6 | 前端路由重组命名：`payments`(订单) / `payment-reconciliations`(对账) / `payment-channels`(渠道) / 商品与设置归哪 | 建议商品+设置合并到 `payment-channels` 页内分区，或另立 `payment-products` | F1/F2 注册表条目 |

---

## 附：证据索引

- 老仓：`web/src/pages/admin/payments/payments-page.tsx`、`backend/internal/app/payment*.go`、`backend/internal/payment/rpc.go`、`plugin-packages/official-payment-*/manifest.json`、`backend/internal/model/models_payment.go`。
- 新仓后端：`backend/capability/payment/**`、`capability/{billing,channeladmin}/api/contract.go`、`modules/drama/billing/billing.go`、`assembly/slice1.go:1172-1319`、`cmd/server/infra/config.go`、`foundation/credential/credential.go`、`migrations/ownership.txt:45-49`。
- 新仓前端：`web/src/features/admin/model/configs/registry.ts:464-492`、`features/admin/model/types.ts`、`features/admin/messages/*.ts`、`web/src/capabilities/{payment,channeladmin}/**`、`app/adapters/payment-admin-ports.ts`、`app/router.tsx:125-133`、`web/src/i18n/index.ts:158`、`scripts/gen-i18n.mjs`。
- 设计定稿：`payment-extraction-2026-12-18.md`、`payment-admin-wiring-2026-12-18.md`、`payment-admin-write-surface-2026-12-18.md`、`affiliate-payment-integration-2026-12-18.md`、`03-plugin-extension-design-draft.md`（E7）、`declaration-ledger.md`。
