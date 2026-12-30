# Admin OSS/存储复刻与扩展接入设计（2026-12-21）

> 状态：**侦察完成 · 设计建议稿（待拍板）**。本文整合本次「前端控件 → 旧接口 → 新项目前端承接点 → 新项目后端合同/基础设施」三步倒推的结论，是后续 `storage` / OSS 界面 1:1 复刻与扩展接入施工的入口文档；细粒度证据与逐行台账见三份侦察报告（同目录不复制证据，仅给指针）：
>
> - `docs/build/recon/2026-12-21-admin-oss-parity/01-ui-parity.md` — 旧页面按前端视角的完整清单（控件/字段/校验/脱敏/按钮/状态/空错态）+ 控件→旧接口（方法+路径+请求/响应字段）→ 新前端承接点
> - `docs/build/recon/2026-12-21-admin-oss-parity/02-backend-infra-gaps.md` — 以 01 为基准倒推的新项目前端/后端/能力包/基础设施缺口台账、旧债务核销、批次建议
> - `docs/build/recon/2026-12-21-admin-oss-parity/03-plugin-extension-design-draft.md` — 插件/扩展演进设计稿（选项矩阵、扩展点逐条归属、补丁包+迁移升级链路）
>
> 复用而不重复的既有档案：`01-storage-oss.md`、`03-channels-models.md`、`09-skills-tools-extensions.md`、`L0-索引.md`（2026-12-19 侦察）、`storage.md`（storage lane 实现报告）、`storage-s3-debt-ledger-2026-12-18.md`、`storage-s3-construction-2026-12-18.md`、`admin-wiring-closure-2026-12-21.md`、`model-protocol-alignment-2026-12-21.md`、`model-channel-coordination-2026-12-21.md`。
> 口径：老仓 `F:\Trae projects\open-ai-canvas-pr3` 只读参考；新仓 `HEAD = feat/admin-settings-gap-integration`（86 commits ahead of `origin/main`）。本轮未改代码、未跑构建。
> 硬边界不变：不新建 `capability/storage`；存储驱动只放 `backend/cmd/server/infra`；不在 `foundation/` 放存储业务 DTO；不引第二套 S3 SDK；不写 legacy 兼容层；前端不引 antd（Radix/shadcn 对齐内容与行为，不复刻组件外观）。

---

## 0. 结论先行

1. **界面复刻完成度 ≈ 23%（静态代码可见口径）**：后台「存储服务」配置页 ≈25%、后台「存储资源」面板 ≈55%、后台用户详情「用户存储」面板 ≈0%、用户侧「我的 OSS 存储」+ account 存储面板 ≈10%。底座（配额/上传/目录/删除/卸载/探测/自检/admin 三端点+文件预览）已建，差的是**旧页面全量字段/交互/状态**与**用户存储运营、用户自带 OSS**两块整链路。
2. **后端缺口由前端控件倒推得出**（02 §1 映射总表）：① 平台存储配置合同严重缩水——旧页 6 种模式 + 18 个后台字段（凭证/region/pathPrefix/预设/pathStyle/CDN 鉴权/代理开关等）只有 `{bucket, endpoint?, cdn_base_url?}` 三字段，且凭证只走 env 与「后台可配置」的页面预期冲突；② 用户自带 OSS 无表/无合同/无路由/无装配/无前端端口，`allow_user_s3` 没有消费方；③ 容量配额仍是单行绝对额度，缺多行账本（来源/订单/时长/撤销/幂等）及 admin 用户存储面板三端点；④ 管理面资源读模型缺 provider/bucket/status/用户 join、byProvider/ready/uploading/物理字节/offload 摘要、被引用明细；⑤ 驱动层仅 local + s3（minio-go），无 Range/流式/下载头/CDN 签名；旧仓 6 种供应商（含阿里云原生签名、七牛 CDN 鉴权签名、腾讯 COS、火山 TOS region 归一化/内网端点排除、pathStyle/s3Preset/sessionToken）都是**已上线验证过的实现**，作为参考移植依据（只读参考，按新仓架构重写为 `cmd/server/infra` 驱动 + 配置预设）。
3. **旧债务核销**：S-01 部分关闭（自检端点+前端 probe 已落，真端点未联调）、S-03 部分关闭（启动期 env↔policy 比对已落，含 CDN base URL 双侧比对，投递参数无比对落点、真源未裁）、S-05/S-08 部分关闭；S-02（Join 真 multipart）、S-04（PG 活库）、S-06（整包 `[]byte`）、S-07（真实端点故障注入）**未动**。**下一可用迁移号 = 00074**（已用 00001–00073，00069 空号）。
4. **插件接入裁决建议**：**不复活旧仓运行时上传插件包体系**（`.yingce-plugin`、RPC/wasm 外置后端、热插拔注册表）。扩展分三层承接：**A 声明式数据**（协议 manifest/能力规格/参数模板 → codegen，对齐既有 D1–D4）+ **B 进程内 Go 适配器/驱动随补丁包编译**（协议 adapter、存储驱动）+ **D 补丁包 + 内嵌数据库迁移基线**（新字段/新表/新端口随版本发布，启动按编号幂等迁移）。**OSS 在旧仓本就是内置代码、不是插件**，新仓延续内置驱动 + 配置驱动；外置进程插件（选项 C）本期排除，待真实「不发版接入第三方渠道」需求出现再单独立项评审。
5. **客户升级路线**：私有化/客户升级 = **换二进制（补丁包）+ 启动内嵌 migrations 自动迁移**（当前 `migrations.ApplyDialect` 在 `main` 启动顺序内），不设独立插件包、不设旁路注册表、不做运行期 DDL 插件；新增配置键带默认值、老 revision 快照不重算。

---

## 1. 复刻差距总表（4 块界面）

> 细节与 file:line 见 01 §1/§1B/§2、02 §1。下表只列决定施工范围的主要内容缺口。

| 界面块 | 复刻度 | 已就位 | 主要缺口 |
| --- | --- | --- | --- |
| ① 后台「存储服务」配置页 | ≈25% | `storage.system` 三字段读写（逐键 CAS）、连接自检按钮+结论、`allow_user_s3` 独立开关对象 | 模式/provider 六选一与联动默认值；凭证录入（AccessKey/Secret/SessionToken、掩码回显、留空保留）；region/bucket/pathPrefix（品牌前缀快捷）/publicBaseUrl/s3Preset/pathStyle/CDN 鉴权/requireCDN/allowPrivateProxy；字段级校验与文案；脏状态离开保护/重置/刷新确认；保存回读一致校验；加载骨架/失败重试/状态徽标（待配置/已配置/待保存/测试通过·时间/已变更请重测）；测试历史 `testedAt/testedDigest` 回显；草稿态连接测试 |
| ② 后台「存储资源」面板 | ≈55% | 列表、多维筛选（keyword/kind/location/state/sort/userId/projectId/canvasId/scope 成对）、分页、全选/半选、批量删除（deleted/failed/referenced 摘要）、预览/下载、统计卡 | 筛选缺 provider/bucket/status/用户名称；列缺状态徽标/厂商/规格宽高时长/对象名/mime/物理字节；被引用明细 `references[]`（kind/id/title）弹窗；offload/deletion 告警条明细（pending/pendingBytes/failed/oldestPending/lastErrorCode）；统计口径 readyCount/logicalBytes/physicalBytes/localBytes/remoteBytes/byProvider；行内删除与筛选 chip/页大小切换；`download=1` attachment、Range、Content-Type |
| ③ 后台用户详情「用户存储」面板 | ≈0% | 后端仅有 `GET /assets/admin/quota?user_id=`（单行额度读模型）与 `POST /assets/admin/grants`（绝对值） | 旧三端点：`GET /admin/users/:id/storage`（usage+grants+limits+allowUserS3）、`POST .../storage-grants`（bytes/durationDays/note）、`POST .../storage-grants/:id/revoke`（reason）；grants 记录表 14 字段（source/order/product/bytes/starts/expires/revokedBy/reason/status 等）；宽限期/只读提示；前端面板与端口 |
| ④ 用户侧「我的 OSS 存储」+ account 存储面板 | ≈10% | `StoragePane` 全 disabled 外壳；`assets-capability-ports` 已映射 `QuotaStatus` 但 account 端口未暴露 | 旧 `/settings/oss` GET/PATCH/POST test 三件套（模式集合同后台、非 local；掩码回显；s3 需平台 `allowUserS3`；不落库自检）；`/resources/storage-usage`（base/purchased/nextExpiresAt/readOnlyAt）；`/resources/storage-grants` 记录；`AccountPorts` 与 `storage-pane` 接线、门控 |

**旧项目支撑端点**（01 §3，全部已映射到新仓去向，见 02 §1）：
- 后台：`GET/PATCH /api/admin/settings/oss`、`POST /api/admin/settings/oss/test`、`GET /api/admin/resources`、`GET /api/admin/storage/stats`、`POST /api/admin/resources/delete`、`GET /api/admin/resources/:id/file`、`GET /api/admin/users/:id/storage`、`POST /api/admin/users/:id/storage-grants`、`POST /api/admin/storage-grants/:id/revoke`。
- 用户自助：`GET/PATCH /api/settings/oss`、`POST /api/settings/oss/test`、`GET /api/resources/storage-usage`、`GET /api/resources/storage-grants`。
- 旧表：`resources`、`resource_deletion_jobs`、`resource_offload_jobs`、`upload_reservations`、`user_storage_states`、`user_storage_grants`、`user_oss_settings`、`storage_locations`、`system_settings`、`user_daily_upload_usages`。

**新仓不能回退的既有能力**（01 §4）：assets 自助轴完整、管理面轴（含自检 `read_back_mismatch`）、quota 读模型、policysettings 逐键 CAS、更细的 scope 筛选轴、对象 URL 生命周期、分类化写回执、声明驱动注册表、前端架构纪律、自检结论不落库的现有设计口径。

---

## 2. 倒推的后端缺口（按归属）

> 完整映射（旧控件/动作 → 旧接口 → 新前端 → 新后端 → 状态 → 缺口）见 02 §1；逐缺口明细见 02 §2/§3。这里只给归属摘要。

| 归属 | 缺口 |
| --- | --- |
| `capability/assets/api` + DTO | `Resource` 缺 provider/bucket/mimeType/size/physicalBytes/publicUrl/status/etag；`AdminResourceFilter` 缺 provider/bucket/status/userQuery；`AdminStorageStats` 缺 byProvider/物理字节/local·remote 拆分/ready·uploading·blocked/offload·deletion 任务摘要；`DeleteResult` 缺被引用明细；容量合同缺多行账本 `ListGrants/Grant/Revoke`；缺用户 OSS 合同；`Objects` 仅整包 `[]byte` |
| `capability/assets/quota` | 单行 `user_storage_grants(user_id PK, granted_bytes)` 绝对值 upsert → 需多行账本（source/payment_order_id/product_id/product_name/bytes/duration_days/starts_at/expires_at/revoked_at/revoked_by/revoke_reason/reference_key UNIQUE/note/created_by/created_at）；有效容量 = 基础 + 未撤销未过期之和；7 天宽限/只读读模型；payment 存储商品发放/回收（当前 checkout 对 `Kind=storage` 拒售） |
| `capability/assets/{ingest,deletion,offload,access,probe,store}` | ingest 完成时未落 mime/size 等事实列；deletion/offload 无任务列表 GET（运营读面）与 oldest/lastError 摘要；access 无 CDN 签名/公网源站/强制下载/按资源固定位置解析（admin 文件端点 Range/attachment/Content-Type 已有，但为整包读入内存再切片，Range 上限 16 MiB）；probe 已够用但转码/缩略图/playback 生成方全仓未见（归属待确认）；store 管理面查询维度与聚合不足、PG 活库未跑 |
| `policysettings` | `storage.system` 校验形状固定 3 字段且 `DisallowUnknownFields`（新增字段被拒）；`allow_user_s3` 无消费方；无测试历史/digest 落点；无位置版本化 |
| `cmd/server/infra` | 仅 `local|s3`（minio-go）；无 provider 注册/预设；凭证 env-only（`BASHART_STORAGE_S3_*`），`sessionToken` 不支持（`NewStaticV4` 空 token）；无运行期配置真源（启动后改配置不生效）；超时/重试/错误分类注入测试缺失；无启动期连通性探测 |
| `assembly` / `main.go` | `checkStorageConsistency` 已比对 driver/bucket/endpoint/CDN base URL（local 禁持久化 CDN、s3 不一致 fail-fast）；投递参数（鉴权模式/requireCDN/私网代理）无比对落点；`CredentialKey` 仅用于 mail；billing/payment 未注入 assets 账本端口；真源未裁决 |
| `migrations` | 下一号 `00074`：多行账本重建（旧单行迁 `source=admin`）；`00075`：资源事实列（mime_type/size/provider/bucket/public_url/status）；位置版本化表、用户 OSS 表顺延；新表须登记 `ownership.txt`（G6） |
| `foundation/credential` | 已具备 AES-256-GCM `enc:v1:`（供 `mail_config.password`），可直接复用于入库凭证；无密钥轮换流程（登记债务）；association 建议绑定 domain + ownerID + field |
| 前端能力包/装配 | `web/src/capabilities/assets` 缺 grants/用户存储/撤销/草稿自检端口；`features/admin` 配置表单缺字段/校验/状态/回读一致；`features/account` 缺 storage 端口与 OSS/用量/扩容记录消费；`allow_user_s3` 无门控 |

**多供应商定位（以旧仓已上线实现为参考移植）**：旧仓 `backend/internal/storage` 的腾讯 COS、火山 TOS、七牛 Kodo、阿里云 OSS（含阿里云原生签名、七牛 CDN 鉴权签名、region 归一化、内网端点排除、pathStyle、s3Preset、sessionToken）均为**已上线验证过的实现**，不以实测作为前置门；新仓按架构重写为 `backend/cmd/server/infra` 驱动 + 配置预设（只读参考，不搬旧代码结构），旧仓文件清单与关键行为（签名/endpoint 规则/CDN 鉴权/特殊坑）见 `02-backend-infra-gaps.md` 的「旧仓各供应商实现移植依据」节。AWS S3 / R2 / B2 / RustFS / MinIO 等 S3 兼容端点仅作为通用兜底。当前新仓尚未实现的投递能力：CDN 签名（public/qiniu 两种模式）、公网源站选择、强制下载头、`allowPrivateProxy`。

---

## 3. 旧债务现状核销（S-01…S-08）

| ID | 状态 | 说明 |
| --- | --- | --- |
| S-01 真实 S3 未联调 / 连接测试端点缺失 | **部分关闭** | `POST /assets/admin/storage/test` + `Verify`（写→读回→删）+ 前端 probe 已落；S3 仍只在 httptest 假端点验证（不校验 SigV4）；结论按现行设计不落库；真端点未联调 |
| S-02 `Join` 非真实 multipart | 未动 | 仍 StatObject + 顺序 Get + 单次 PutObject |
| S-03 env↔policy 双源一致性 | **部分关闭** | 启动期 `checkStorageConsistency` 已落（driver/bucket/endpoint/CDN base URL，local 禁持久化 CDN，s3 不一致 fail-fast）；投递参数无比对落点、凭证 env-only、真源未裁决 |
| S-04 PG 活库 | 未动 | 环境无 PG/DSN；admin SQL 仅 SQLite 实库覆盖 |
| S-05 前端真实联调 / 批量删除 UI | **部分关闭** | 批量删除 UI 闭环已建；真实信封/鉴权仍只单测覆盖（项目规则不做浏览器 E2E） |
| S-06 整包 `[]byte` 端口 | 未动 | `Put/Read` 仍整包；无流式/预签名/大对象基准 |
| S-07 真实 provider 故障路径 | 未动 | 无重试/超时/5xx/取消注入测试，无 SigV4 校验端点 |
| S-08 其它 admin 配置与端到端 | **部分关闭** | 存储相关接线已收口；其余配置对象不在本域 |

---

## 4. 扩展接入裁决建议（插件 vs 补丁包 + 数据库迁移）

> 论证与证据见 03（旧仓插件事实 §1、新仓现状 §2、选项矩阵 §3、扩展点逐条归属 §4、升级链路 §5）。

### 4.1 旧仓事实（只读）

- 协议/渠道扩展：`plugin-packages/` 约 110 个源码目录 + 113 个 `.yingce-plugin` 归档；协议插件 = **声明式 manifest**（请求/响应模板、能力规格），运行期由 `plugincenter` 安装/启停/卸载并 reload 重建协议 registry；`web/src/pages/admin/plugins` 提供上传安装/平台开关/用户启用/卸载。
- 支付插件另类：带多平台可执行文件，`runtime.backend = rpc|wasm`，二进制物化落盘按摘要校验后执行。
- **OSS 在旧仓是内置代码**（`backend/internal/storage/**`），不在插件 contributes 轴；因此「老项目 OSS 支持是不是通过插件接入」的答案是：**旧项目本身就不是插件**。
- 旧协议 manifest 有 41 处 `protocol ===` 硬编码在前端（`model-capabilities.ts`），正是已在 `model-protocol-alignment-2026-12-21.md` 裁决要声明化消灭的债。

### 4.2 选项矩阵结论（03 §3）

| 选项 | 定位 | 结论 |
| --- | --- | --- |
| A 声明式数据插件（manifest/JSON + codegen，无行为） | 协议目录、能力规格、参数模板、目录默认值 | **采用**（声明层主路径；唯一真源 = manifest，字节稳定生成 + 陈旧检查 + 禁手写镜像） |
| B 进程内 Go 适配器，随补丁包编译 | 协议 adapter/求值器、存储驱动、支付渠道实现 | **采用**（行为层主路径；`capability/protocol`、`capability/provider`、`cmd/server/infra`；不开放运行时注册口） |
| C 外置进程插件（RPC/wasm 子进程） | 第三方独立发布、独立升级 | **本期排除**（架构契合低、需新增包签名/摘要/沙箱/出站白名单/崩溃看护，私有化升级与排障成本高） |
| D 补丁包 + 内嵌数据库迁移 | 新字段/新表/新端口/配置合同/账本/位置 | **采用**（持久化与合同层主路径；单二进制 + 启动 `ApplyDialect`，迁移只前进） |

### 4.3 对用户问题的直接回答

1. **老项目的 channel/model 协议能否用插件接入？**
   - **协议声明数据（协议目录/能力规格/参数模板）→ 能，且新仓已在用同一形态**：`capability/protocol/manifests/*.json` 内嵌进 `generated.go`，新增协议 = 加一份 manifest（+ 必要时新 Go adapter），不改前端代码。**不建议复活旧仓「上传 .yingce-plugin 包 → 运行期安装/启停/卸载」的插件中心**：它是旧形态的债（包物化、安全校验、版本协商、热插拔），新仓无这套设施，且与「registry 构造后冻结、无 init 后置注册」的设计冲突。
   - 需要代码行为的协议（非标准签名、复杂轮询、multipart 等）→ **加 Go adapter，随补丁包发版**（B），不做运行时加载。
   - 若未来出现「第三方渠道不发版就要接入」的强需求 → 先立项评审 C，评审门槛：包签名/摘要校验、出站白名单、资源隔离、崩溃看护、版本协商，设施补齐前不进入设计。
2. **OSS 支持能否插件化？**
   - **不建议、不必要**：旧仓 OSS 就是内置驱动；新仓把 OSS 当基础设施驱动（`cmd/server/infra` 实现 `ObjectStore`/`Local`），供应商只做 **配置化预设 + 声明数据**（模式列表、region/endpoint 默认值、校验规则），驱动实现随补丁包发版。OSS 驱动涉及大对象流、凭据、CDN 签名、可观测，进程外插件只会放大安全与运维面。
3. **继续发「补丁包 + 数据库迁移」供客户升级？**
   - **是，推荐主路线**。当前部署就是单二进制 + 启动内嵌 migrations（`migrations.ApplyDialect` 按编号幂等；PG advisory lock / SQLite 幂等），私有化/客户升级 = 换二进制 → 启动迁移 → 服务就绪，无独立插件包、无旁路状态。本次倒推出的所有后端缺口（账本 `00074`、资源事实列 `00075`、位置版本化、用户 OSS、运营读面、新端口）全部走「capability `api/` 合同扩展 + 新迁移 + assembly 注入 + 前端端口/适配器」随版本发布；新增配置键带默认值、老 revision 快照不重算。

### 4.4 按台账的扩展点归属（03 §4）

- **A**：E1 协议渠道目录、E2 能力规格/控件元数据、E3 参数模板形状、E4 目录默认值声明。
- **B**：E3 DSL 求值器、E5 协议 adapter 行为、E6 流式/轮询/多模态行为、E9 存储驱动、E10 连通性自检实现、E12 用户 OSS 驱动复用、E14 CDN/投递实现。
- **D**：E4 目录 revision 落库、E7 支付合同、E8 凭证入库链路、E11 草稿自检合同、E12 用户 OSS 表/子包/端口、E13 位置版本化、E14 策略键、E15 RuntimePolicy 族。
- **排除**：运行时上传插件包、RPC/wasm 外置后端、插件注册表热插拔、OSS 驱动插件化、独立插件包分发体系。

---

## 5. 已拍板事项（2026-12-21 用户裁决）

> **裁决：Q1–Q12 全部按下表「建议默认（推荐）」执行，不再待拍板。** 连带裁定：
> ① **场景 1**（写入路由：用户自有 OSS 优先 → 平台存储并扣账号配额；多行 grants 账本 `00074`、宽限期/只读、支付发放回收、`allow_user_s3`、`StoragePane`、用户存储面板三端点）**必做**；
> ② **场景 2**（`storage_locations` 不可变位置快照、resources 绑定创建位置、读写分离解析、切换不静默回退、旧位置引用保护、后台可选批量迁移任务、用户 OSS 换绑/撤销后历史只读语义、升级回填）**必做**；
> ③ 旧项目 admin OSS/存储相关功能**全部接上，不留裁剪**；Q3 按修订后口径（6 模式保留，COS/TOS/Kodo/阿里云 OSS 以旧仓已上线实现为参考移植为 `cmd/server/infra` 驱动 + 配置预设，含原生签名、CDN 鉴权、region 归一化、内网端点处理、sessionToken；S3 兼容端点仅作通用兜底）。
> ④ 施工组织：小批次派工，写域不重叠且无依赖的可并行，共享文件与依赖链串行；单批派一名窄范围子 agent，完成验收后再派下一批（见 §6.1 队列）。
> ⑤ **配额口径裁决（2026-12-22）**：用户自有 OSS 落盘资源**不计入账号配额**（账号已用容量 / 超额判定 / 宽限期只读门槛只统计平台位置 ready 资源；管理面总量指标仍含用户 OSS 资源）；落 B8b quota 聚合与窄测，详见 §8.1。

| # | 裁决点 | 建议默认（推荐） | 备选 / 风险 |
| --- | --- | --- | --- |
| Q1 | **配置真源**：env vs `policysettings.storage.system` | 推荐把后台平台存储配置做成运行期真源（扩展 `storage.system` 形状），env `BASHART_STORAGE_*` 降级为「首次引导默认」（复用 2026-12-21 B5 `mail_config` 模式：持久化即真源，env 只引导）；写入后需重启或显式重载驱动，不做热切 | 维持双源+补全比对（CDN 纳入）——实现小但后台配置无法真正生效，1:1 复刻不成立 |
| Q2 | **平台/用户 OSS 凭证入库** | 推荐放开并加密入库：复用 `foundation/credential`（`enc:v1:`，association 绑定 domain+owner+field）；平台 `accessKeySecret/sessionToken` 加密存 `storage.system` 或位置表；用户 OSS 凭证加密存用户表；登记「密钥轮换」债务；不再强制 env-only（env 仅引导） | 维持 env-only → 凭证表单标「不做」，用户自带 OSS 整体不可做；与用户「复刻旧项目全部内容」冲突 |
| Q3 | **供应商矩阵** | 推荐**保留 6 模式**（local/aliyun/tencent/qiniu/volcengine/s3），以旧仓 `internal/storage` 已上线实现为参考移植（只读参考，按新仓架构重写为 `cmd/server/infra` 驱动与配置预设，不搬旧代码结构，**无需以实测为前置门**）；COS/TOS/Kodo/阿里云 OSS 驱动能力（含**阿里云原生签名、七牛 CDN 鉴权签名、pathStyle、s3Preset、region 归一化、内网端点处理、sessionToken**）作为**明确施工项**纳入批次（P1-6，依赖 Q1/Q2 配置形状）；S3 兼容端点仅作为通用兜底 | 只保留 `local|s3` 收口 → 与旧界面六模式不符且丢弃旧仓已验证能力，需向用户确认裁剪（不建议） |
| Q4 | **存储位置版本化** | 推荐落地 `storage_locations`（平台/用户位置不可变快照 + 测试摘要 + active），资源绑定创建时位置（`resources.storage_location_id`）；`storage.system` 只存当前平台配置，位置表存快照，避免两处配置真源。**旧仓已上线验证（见 §8.2）：这是切厂商/换绑后历史资源仍可读的前提，建议与 P1-4 事实列同窗口前置** | 不做 → 切换厂商/用户换绑后历史资源可能不可读（旧仓行为丢失） |
| Q5 | **测试历史徽标** | 推荐自检成功后把 `testedAt/testedDigest` 摘要写入平台存储配置（探测对象仍不残留）；页面加载回显「测试通过·时间」；连接字段变化置 stale。**2026-12-26 列口径**：状态 / 测试摘要可采用强类型列；徽标落库形态待产品裁决；自检安全口径不变。 | 维持不落库 → 旧页「已测通·时间」徽标无法复刻，仅显示本次会话结论 |
| Q6 | **`allowUserS3` 页面归属** | 推荐合并回「存储服务」页同页两分区（复刻旧页），后端可保留独立 `allow_user_s3` 键；同时扩公开读/account 门控供用户 OSS 入口使用 | 维持独立 `storage-access` 菜单对象 → 与旧页结构不同 |
| Q7 | **统计口径** | 推荐后端 `AdminStorageStats` 对齐旧口径：readyCount/logicalBytes/physicalBytes/localBytes/remoteBytes/byKind/byProvider/offload{pending,pendingBytes,failed,oldestPending,lastErrorCode}/failedDeletion；依赖资源事实列（P1 迁移） | 维持现有精简口径 → 资源面板统计卡无法 1:1 复刻 |
| Q8 | **配额/账本归属** | **已改判（2026-12-22，用户裁决）**：存储配额脱离 assets，独立为 `capability/storagequota` 能力包（拥有 grants 账本/状态/预约/宽限/只读判定/读模型；表 `user_storage_grants`/`user_storage_states`/`upload_reservations` 归属随之迁移；不新建 `capability/storage`）；payment 订单完成经 assembly 注入 `storagequota` 端口按 `reference_key` 幂等发放，退款回收边界与 04-billing-payment 对齐。详见 `docs/design/gen2/storage-quota-capability-2026-12-22.md` | 留在 assets → 资产域与横切配额轴混杂，billing/payment/account/admin 被迫依赖 assets |
| Q9 | **用户侧 OSS 合同承接** | 推荐挂 `capability/assets` 新平铺子包（如 `storageprofile`/`oss`，S1 一子包一能力轴），HTTP 挂 `/assets/settings/oss` 族（或经 assembly 映射保持 `/settings/oss` 面包），account 域只声明端口、由 `app/` 注入适配器 | 新建 capability → 与既有裁决「不新建 capability/storage」冲突 |
| Q10 | **RuntimePolicy 设置族** | 推荐本轮不并入 OSS 表单（旧 OSS 页本身未暴露这些字段），另立设置族批次；`allowPrivateProxy/cdnAuthMode/requireCDN` 作为读取出口策略随 Q3 的投递配置声明与 CDN/下载头批次一并落地（不并入 storage 表单） | 本轮硬塞进 storage 表单 → 扩大范围且旧页无对应控件 |
| Q11 | **流式/大对象** | 推荐 P0 先补管理面文件读的**有界/流式读**（现为整包入内存再切片，`download=1` attachment / Content-Type / 切片 Range 已落）；`[]byte` 端口流式化/预签名直传/真实 multipart 按大对象占比在 P2 裁决 | 立即改端口形状 → 面广风险高 |
| Q12 | **插件面** | 推荐按 §4 三层（A/B/D），不预留 C 的空端口（AGENTS §3.1「只增不删的抽象不预留」）；协议 manifest 仍内嵌 `generated.go` 为唯一真源，不建运行目录热加载 | 预留运行期插件目录 → 第二真源/绕过代码评审 |

---

## 6. 施工批次（已拍板，按 §6.1 小批次串行派工）

> 原按 P0/P1/P2 归类的缺口清单保留在下（P0 已在施工收尾），**实际派工队列以 §6.1 为准**：每批一个子 agent、窄上下文、单批独立验收。

### 6.1 串行小批次队列（每批单人、可独立验收；完成验收后才派下一批）

| 批号 | 范围（目标） | 文件范围 | 设计指针 | 验收 |
| --- | --- | --- | --- | --- |
| B0 | P0 收尾验收（已派出：读模型/自检/一致性/资源面板前端/测试） | 由 P0 回报清单 | §6 P0、02 §5.1 | 收 P0 回报 → 复核 diff → 窄测 + `go run ./scripts/arch --quiet` 0 findings |
| B1 | `00074_assets.sql` 多行 grants 账本迁移（旧单行→`source=admin,note='legacy'`；`reference_key` UNIQUE；索引 `(user_id,expires_at)`；`ownership.txt` 登记） | `backend/migrations/00074_assets.sql`、`ownership.txt` | §5 Q8、02 §2.2、§8.1 | SQLite 实库迁移测试：旧数据迁移、有效容量求和、幂等键冲突 |
| B2 | quota 子包有效容量改为「基础 + 生效 grants 之和」；admin 用户存储三端点（`GET /assets/admin/users/{id}/storage`、`POST .../storage-grants`、`POST .../storage-grants/{id}/revoke`）+ 用户侧 `GET /assets/grants`；合同/存储/HTTP/装配 | `capability/assets/{quota,store,surface/http,api}`、`assembly` | §5 Q8、§8.1、02 §5.2 P1-1/P1-2 | 账本/端点窄测：叠加、过期、撤销、鉴权、403 只读语义 |
| B3 | `00075_assets.sql` 资源事实列（`mime_type/size/provider/bucket/public_url/status`）+ ingest/catalog 写入 + DTO 透出 | `backend/migrations/00075_assets.sql`、`capability/assets/{ingest,store,api}` | §5 Q7、02 §5.2 P1-4 | 迁移 + 窄测：事实列落库/透出 |
| B4 | 统计口径对齐（`AdminStorageStats`：readyCount/logicalBytes/physicalBytes/localBytes/remoteBytes/byKind/byProvider/offload{pending,pendingBytes,failed,oldestPending,lastErrorCode}/failedDeletion）+ 运营读面 `GET /assets/admin/offload-jobs`、`deletion-jobs` | `capability/assets/api`、`store/sql.go`、`surface/http/handler.go` | §5 Q7、02 §5.2 P1-5、§2.6 | SQLite 实库聚合测试（空表/有数据/分组） |
| B5 | payment→assets 发放端口（assembly 注入，`reference_key=payment:<orderId>` 幂等；解除 checkout `Kind=storage` 拒售；退款/过期回收按 Q8） | `capability/payment/*`、`capability/assets` 端口、`assembly` | §5 Q8、02 §5.2 P1-3 | 幂等回调窄测 + 发放账本记录断言 |
| B6 | 自检收口（错误细分/同 actor 并发锁 + 6 次/分限流/local 跳过语义/测试摘要回显写入 `storage.system` per Q5） | `cmd/server/infra`、`capability/assets/{probe,surface/http}` | §5 Q5、02 §3.3/§5.1 P0-4 | 假端点故障注入窄测：凭证/缺桶/端点/读回不一致 + 限流 |
| B7 | `00076_assets.sql` `storage_locations` + `resources.storage_location_id` + 位置解析器（access/store/delete/offload 共用；缺凭证分类错误，不静默回落） | `backend/migrations/00076_assets.sql`、`capability/assets`（新平铺子包 `location` 或等价）、`store`、`access/deletion/offload` | §5 Q4、§8.2、02 §5.3 P2-2 | SQLite 实库：位置快照不可变、历史资源按位置解析、缺凭证分类错误 |
| B8 | `00077_assets.sql` 用户自带 OSS（`user_oss_settings` 版本行/位置 + 合同 + `/assets/settings/oss` 三件套 + `allow_user_s3` 门控 + 写入路由：用户 OSS 优先 → 平台 → local，fail-closed 不回退；凭证走 `foundation/credential`） | `backend/migrations/00077_assets.sql`、`capability/assets` 新子包、`assembly`、`surface/http` | §5 Q2/Q6/Q9、§8.1、02 §5.3 P2-1 | 路由决策表窄测（启用/不完整/门控/平台/local）+ 历史版本保护 |
| B9 | 存储配置真源切换（Q1/Q2：`storage.system` 扩展为运行期真源 + env 首次引导 + 凭证加密入库 + 归档凭证）+ 后台表单所需契约 | `policysettings`、`foundation/credential`、`cmd/server/infra`、`assembly`、前端 contracts/ports | §5 Q1/Q2、02 §6.1/§6.2 | 配置读写/重载/加密/双源一致性窄测 + arch |
| B10–B15 | 六供应商驱动逐个移植（`cmd/server/infra`）：阿里云 OSS（原生 V1 签名）→ 腾讯 COS → 火山 TOS（region 归一化/内网排除）→ 七牛 Kodo（上传 token/私有 URL/CDN 签名）→ S3 兼容兜底（预设/pathStyle/sessionToken）→ local 收口 | `backend/cmd/server/infra/<provider>.go` 等；参照 02 §3.1.1–3.1.4 | §5 Q3、02 §3.1 | 每批窄测：签名/URL/endpoint 规则/错误映射/已知坑夹具 |
| B16 | CDN 投递语义 / 强制下载头 / 有界流式 Range（含 `allowPrivateProxy/cdnAuthMode/requireCDN` 与投递参数比对） | `capability/assets/access`、`surface/http`、`cmd/server/infra`、`assembly/main.go` | §5 Q10/Q11、02 §3.6/§5.3 P2-4 | 206/416/attachment/CDN 签名窄测；大对象不整包入内存 |
| B17 | 后台可选批量迁移任务（`00078_assets.sql` `storage_migration_jobs` + worker + 列表标记/只读语义/回填） | `capability/assets`（新子包或 offload 扩展）、migration、`surface/http` | §8.2-5、02 §5.3 P2-2 | 迁移状态机窄测（失败保留原位/成功切换绑定） |
| B18 | 前端各面板：存储服务配置页全量（6 模式/凭证/测试徽标/离开保护）、资源面板补齐（provider/status/offload 告警条/chip/页大小/引用明细）、用户存储面板（grants 发放/撤销）、用户侧 `StoragePane`/OSS 设置、`allowUserS3` 合页 | `web/src/app/**`、`web/src/features/**`、`capabilities/*` 端口与 adapter | §1、01、§5 Q6 | `pnpm typecheck` + 窄测 + `web/scripts/guard.mjs` |

> **执行状态（2026-12-21 阶段快照）**：已完成并验收 — B0（P0）、B1（00074 账本）、B2（账本 quota + admin 用户存储三端点 + `/assets/grants`）、B3（00075 资源事实列）、B4（事实列接线 + 统计口径 + offload/deletion 运营读面）、B5（payment→assets 发放，幂等 `payment:<orderId>`；退款回收待 payment 退款链存在后接）、B7a（00076 `storage_locations` + `resources.storage_location_id`）、B7b1（位置快照仓储/合同 + 资源创建绑定）、B8a（00077 `user_oss_settings`）、B10a–B10e（infra 六厂商：阿里云 OSS V1 / 腾讯 COS / 火山 TOS / 七牛 Kodo / S3 通用兜底补全 / local 现状）、B17a（00078 `storage_migration_jobs`）、B18a（后台用户存储面板）、B18b（资源面板对齐新读面）。
> **队列待做**：B5b（账本 `payment_order_id/product_id/product_name` 回填：扩 `IssueGrantRequest` + payment 适配器转发）；B6 自检收口主体已随 B0 落地（错误细分/同 actor 并发锁/6 次每分限流/local skipped），仅剩 Q5 `testedAt/testedDigest` 摘要回写平台配置归 B9；B7b2（access/deletion/offload 按绑定位置解析、legacy 反查、缺凭证分类错误、不静默回落）；B8b（用户 OSS 设置/位置版本/`/assets/settings/oss` 三件套/写入路由用户 OSS 优先→平台→local/`allow_user_s3` 门控/凭证加密；**quota 聚合排除用户自有 OSS 位置资源并补「不占配额」窄测——2026-12-22 裁决**）；B9（配置真源 Q1 + 凭证加密入库 Q2 + 平台位置快照激活 + 表单契约）；B10f（local publicBaseUrl 校验 + 链接签发）；B16（CDN 鉴权/公网源站/强制下载头/有界流式 Range/投递参数比对）；B17b（迁移任务 worker/列表/成功后切绑定/失败保留原位）；B18c（存储服务配置页全量 6 模式/凭证/测试徽标/离开保护）；B18d（用户侧 StoragePane/OSS 设置/用量）。
> **2026-12-22 Q8 变更改派（存储配额独立为 `capability/storagequota`，详见 `storage-quota-capability-2026-12-22.md`）**：已验收 B8b-core（`capability/assets/oss/`：Current/Save/Test/Route，`/assets/settings/oss` 三端点，未接线 503）；B9a1（policysettings `storage.system` 真源 + `CredentialCodec`）已验收，B9a2（assembly 启动读 + 平台位置快照 + `LocationBackendFactory` 注入）运行中。改派批次：**Q1** 迁移改属（删 `00004_assets.sql` 三表 CREATE，`00074_assets.sql` → `00074_storagequota.sql` 直接建最终 `user_storage_grants`/`user_storage_states`/`upload_reservations`，取消 legacy 单行 COPY/staging；`ownership.txt` 改归 storagequota，取代原 B1 形态）；**Q2** 新建 `backend/capability/storagequota/**`（api 合同/store/quota 纯求值/预约与日预算/宽限与只读判定/读模型/surface/http `/storage-quota/grants|status|admin/users/{id}/storage*`，取代原 B2 的 assets 归属）；**Q3** 消费方重接线（assets 删 `quota` 子包与配额 SQL，经 `api/deps.go` 窄端口上报/查询由 assembly 注入；payment 发放/回收端口改接 storagequota，保留 `reference_key=payment:<orderId>` 与三关联字段回填；account 用量/admin 面板改接 `/storage-quota`；前端新能力包 `web/src/capabilities/storage-quota/` 并迁移 B18a 面板与 StoragePane 端口）；B8c（assembly 注入 UserOSS/CredentialCodec/AllowUserS3、ingest 路由绑 user-scope 位置）、B9b（配置 HTTP）、B16、B17b、B18c/B18d 照原范围并行不冲突。配额净口径（不算 scope='user' 位置资源）与 over-limit 标记/清除 SQL 在 storagequota 内实现。
> **Q8 改派执行结果（2026-12-22 验收通过）**：Q1 迁移改属（`00004_assets.sql` 移除三表；`00074_storagequota.sql` 直建最终三表；`00008_assets.sql` 的 `upload_reservations.upload_key` 折叠进 00074；`ownership.txt` 三表归 storagequota、删 staging 登记；`storagequota_grants_migration_test.go`）、Q2 新能力包 `capability/storagequota`（`api` 合同 QuotaReader/GrantReader/GrantAdmin/ReservationBooker/UsageExclusion + 净口径排除端口；`/storage-quota/{grants,status,admin/users/{id}/storage*,}` 五路由）、Q3 消费方重接线（assets 删 `quota/` 子包并经 deps 窄端口调配额、assets HTTP 移除旧配额端点、payment `StorageGrant` 端口字段对齐 `IssueGrantRequest`、assembly 注入 `assetsQuotaAdapter`/`storageExclusionAdapter`/`paymentStorageGrant` 并挂 `/storage-quota/`、`Slice1.StorageQuota` 导出；assembly 全套测试含 HTTP 端点迁移断言通过）、Q4 前端 `web/src/capabilities/storage-quota/`（contracts/ports/adapter，三轴调 `/storage-quota/*`；assets 能力包删配额轴；`app/adapters` 注入；typecheck/1587 tests/guard/i18n-check 通过）。遗留：BaseBytes 策略 lookup 未接（走 20GiB 常量）；`/storage-quota/admin/*` 匿名返回 403（非旧 assets 401）；account 个人用量面板尚未消费新包端口；PG 活库验证未跑。
> **2026-12-22 续批执行结果（验收通过）**：
> - **容量策略（A + 装配）**：`storagequota/policy` 策略子包 + `storage.quota_policy` 持久化 + 三管理员路由已落地；`storagequota` 按 `base(user)`/`grace` 求值；`assembly/quota_policy_adapter.go` 已注入 `storagequota.New(Deps.Policy)`（`quotaPolicyStore` 字段一一映射 + revision 透传，`quota_policy_adapter_test.go` 固定）。详见 `storage-capacity-policy-2026-12-22.md §4`。
> - **鉴权 401 修复**：`/storage-quota/admin/*` 匿名 401 `storagequota.unauthenticated`、非管理员 403。
> - **E B9b 平台存储配置 HTTP**：`policysettings/surface/http/storage.go` 三路由（GET masked / PUT CAS+reconcile / POST 草稿自检）；`assembly/admin_auth.go` 加 `adminActorAuthFirst`（未登录 401 / 非管理员 403）；`assembly/storage_admin_http_test.go`。
> - **F/G B16+B17b 接线**：admin 文件读面改有界流式（Range 206/416、`Accept-Ranges`、RFC5987 `Content-Disposition`）；`LocationSnapshot/UpsertLocationRequest` 补 `CDNBaseURL` 并随 store value_json 持久；`assembly` resolver/reconcile 与 `cmd/server/main.go` 把 `CDNAuthMode/RequireCDN/AllowPrivateProxy/PathPrefix/CDNBaseURL/Region/S3Preset/PathStyle` 经 `infra.StorageConfig.Delivery` 下发每个后端，三 env 键 `BASHART_STORAGE_CDN_AUTH_MODE/REQUIRE_CDN/ALLOW_PRIVATE_PROXY` 解析；`migrate` 子包挂入 `assets.Module`（List/Backfill/Retry/Drain）、HTTP 三 admin 路由、`assembly/maintenance.go` `assets_drain_migrations` 作业；测试见 `handler_migration_test.go`、`handler_admin_test.go`、`module_test.go`、`migration_jobs_sqlite_test.go`、`config_storage_test.go`、`main_test.go`。
> - **D 退款/过期回收**：`storagequota` 增 `GrantAdmin.RevokeGrantByReference`（payment 来源才可回收、重复幂等、缺 key `ErrNotFound`、行不删只写撤销列；过期行留痕）；`payment` 增可选端口 `StorageGrantReclaimer` 与 DTO，assembly `paymentStorageGrant` 已实现绑定；payment 当前无退款状态机，消费待后续。
> - **C 账号用量/账本 + B18c/B18d 前端**：account `StoragePane` 用量/账本/Notice 接 storage-quota 端口；admin 平台存储配置页与个人 OSS 设置卡片接 `/admin/settings/storage`、`/assets/settings/oss`（masked 读/CAS 保存/自检徽标/条件字段/离开保护）；`bun run typecheck`、`bun test --isolate`（1612 pass）、`guard.mjs`、`gen-i18n --check`（3191 keys × 2）全绿。
> - **续批遗留**：`PlanResolver` 无分组/套餐事实源未注入（套餐档暂靠 `overrides[]`）；`MaxUploadBytes` 未做准入层单文件闸门；qiniu 私域 CDN 签名读路径无调用方、driver 构造未用 `PathPrefix` 拼 key；`00078` 无 `last_error_code`/取消列（错误码折 `last_error`）；payment 退款链未建（回收端口已备）；前端无 SPA 内路由离开守卫（仅 `beforeunload`）。

> 依赖说明：B2 依赖 B1；B4 依赖 B3；B5 依赖 B2；B7 依赖 B3（事实列）；B8 依赖 B6/B7、B9；B16 依赖 B10–B15 对应驱动；B17 依赖 B7；B18 分面板按需可拆成多次小批，依赖对应后端批次完成。迁移号 `00074`–`00078` 仅作计划占位，实际以每批开工时 `migrations/` 最大号顺延为准并同步 `ownership.txt`。

### P0 — 无裁决依赖，可立即开工（读面收口 + 后台闭环）

1. **管理面资源读模型补齐**（assets api/store/handler + 前端 contracts/ports/adapter）：补 `byProvider`、ready/uploading/blocked、offload 摘要（可先由现有 outbox 表聚合）、被引用资源 `references[]` 明细。admin 文件端点现状：`download=1` attachment、Content-Type、切片 Range（含 416、上限 16 MiB）与 404 已落地（`handler.go:1135-1186`），缺口是**整包读入内存再切片** → 补有界/流式读（不整包入内存）。
2. **自检收口**：错误细分（凭证错/桶不存在/端点不可达/读回不一致）、同 actor 并发锁/限流（旧仓 6 次/分）、local 跳过语义。
3. **配置双源一致性补全**：CDN base URL 双侧非空比对已落地（`main.go:300-329`，local 禁持久化 CDN，s3 不一致 fail-fast）；残留缺口是 CDN 单边留存约束与投递参数（鉴权模式 / requireCDN / 私网代理）无比对落点，补比对（依赖 Q1 的字段归属）。
4. **资源面板前端补齐**（不依赖新列的部分）：行内删除、过滤 chip、页大小切换、告警条文案（依赖 #1 新字段后再接）。
5. **契约测试/单测**：SQLite 实库覆盖新增筛选/聚合空表与有数据；`go run ./scripts/arch --quiet` 0 findings。

### P1 — 容量运营闭环（需要迁移 `00074` 起）

1. `00074_assets.sql`：重建 `user_storage_grants` 为多行账本（字段见 02 §2.2；旧单行迁 `source=admin, note='legacy'`；`reference_key` UNIQUE；索引 `(user_id, expires_at)`）；`store/sql.go` 有效容量 = 基础 + 未撤销未过期之和；`quota` 子包；`api/contract.go`（`ListGrants/Grant/Revoke`）；`handler.go` 新增 `GET /assets/admin/users/{id}/storage`、`POST .../storage-grants`、`POST .../storage-grants/{id}/revoke`、用户侧 `GET /assets/grants`；前端 admin 用户存储面板 + account 用量/扩容记录。
2. `00075_assets.sql`：资源事实列 `mime_type/size/provider/bucket/public_url/status`（ingest/catalog 写入、DTO 透出、列表/筛选/统计接线）。
3. payment 存储商品发放：解除 `checkout` 对 `Kind=storage` 的拒售条件前，先经 assembly 注入 assets 账本端口，按 `reference_key=payment:<orderID>` 幂等发放；退款/过期回收规则按 Q8 延续。
4. 运营读面：`GET /assets/admin/offload-jobs`、`GET /assets/admin/deletion-jobs`。
5. **多供应商驱动与配置预设（明确施工项，旧仓已验证实现移植，不设实测前置门）**：保留 6 模式；在 `cmd/server/infra` 按旧仓 `internal/storage` 已上线实现重写驱动——腾讯 COS、火山 TOS（region 归一化、内网端点排除）、七牛 Kodo（含 CDN 鉴权签名 `qiniu`/`public`）、阿里云 OSS（原生签名）、S3 兼容兜底（aws/r2/b2/rustfs 预设、pathStyle、sessionToken）；provider 预设/校验走配置声明；依赖 Q1/Q2 配置形状与凭证入库裁决。移植依据（旧仓文件清单、签名方式、endpoint 规则、特殊坑）见 `02-backend-infra-gaps.md`。

### P2 — 用户自带 OSS、位置版本化、流式（已拍板 Q1–Q5/Q8/Q11，按 §6.1 B7–B18 落地）

1. 存储配置全量复刻（后台表单字段/校验/状态/离开保护/回读一致/草稿自检/测试历史）+ 驱动配置真源切换（Q1/Q2）。
2. 用户自带 OSS 全链路（表 `user_oss_settings` + 位置 `storage_locations` + assets 子包 + `/assets/settings/oss` 三件套 + `allow_user_s3` 门控 + account `StoragePane` 接线）。
3. PG 活库 + 故障注入（S-04/S-07）+ 新仓真实端点联调（S-01）+ CDN 公网源站/私网代理/强制下载。
4. 流式端口 / 真实 multipart / 预签名直传（S-02/S-06）。

---

## 7. 诚实边界 / 未验证

- 多供应商驱动以旧仓已上线实现为参考移植（旧仓已验证，不把实测作为前置门）；新仓移植后的驱动尚未在新仓真实端点做联调（保留 S-01）；PG 活库、真实浏览器走查未验证（环境无 PG/DSN；项目规则不做浏览器 E2E）。
- 本卷第 4 节（扩展/插件）为**设计建议稿**，尚未经用户逐项拍板；本次（2026-12-21）用户已拍板的是 §5 Q1–Q12 与场景 1/2（§6.1 队列），§4 插件面（Q12）按推荐默认执行：不预留 C 空端口，协议 manifest 仍内嵌 `generated.go` 为唯一真源。
- 证据以 2026-12-21 `HEAD` 静态代码为准；动工前按当时 HEAD 复核行号（尤其 `registry.ts`、`main.go`、`api/contract.go`）。
---

## 8. 场景取证与承接设计（2026-12-21 追加，旧仓实码取证）

> 以下两节基于旧仓 `open-ai-canvas-pr3` 实际实现（非仅文档）取证；证据格式 `文件:行`。新仓缺口编号与 01/02 台账对齐。

### 8.1 场景 1：存储路由、用户自带 OSS 优先、配额与宽限期

**旧仓取证**

1. **写入路由顺序（创建时冻结）**：`ActiveResourceOSSSetting(userID)`（`backend/internal/assets/resource/oss.go:21-40`）：
   - 先读用户最新 `user_oss_settings` 与平台 `storage.system`；`userAllowed := value.Provider != s3 || systemValue.AllowUserS3`（个人 S3 受平台 `allowUserS3` 门控，`oss.go:30`）。
   - 用户有设置行 && `Enabled` && allowed → 走**用户 OSS**（`validateActiveOSSSetting` 校验 provider/bucket/endpoint/AK/SK；不完整直接报「用户 OSS 尚未启用」/「你的 OSS 配置不完整」，**不回退平台**，`oss.go:31-34`、`storage/location.go:150-163`）。
   - 否则平台 `Enabled` → 走**平台 OSS**（不完整报「管理员尚未启用 OSS」/「平台 OSS 配置不完整，请联系管理员」，`oss.go:35-39`）；平台未启用 → **local**（`useOSS=false`，`store_write.go:33-50`；`ForceLocal` 跳过 OSS 判定）。
   - 选定后 `prepareResourceWrite` 冻结资源行的 `provider/endpoint/bucket/storage_setting_id/object_key`（`store_write.go:27-52`）。
2. **「媒体优先存用户前端」的真实口径**：浏览器优先只针对**生成产物直取（direct）**——`assets.Decide()` 仅在无字节体、无请求头鉴权、非私网源、URL 已签名未过期、CORS 放行时走 `direct`（浏览器侧直取/IDB，不计配额），否则 `store`（走服务端存储，计入配额）（`backend/internal/assets/ingest.go:59-110`；`stored_media_ingestor.go:84`）。落服务端时的出口顺序才是**用户 OSS → 平台 OSS → local**（`docs/design/browser-first-media-delivery-design.md:150-160`；`settingsapp/write.go:81-116,181-204`）。生成物另有 opt-in 回传服务端（`media_sync.go:56-63 ResolveMediaSync`，默认 false，按 resource>canvas>project 取最具体规则）。
3. **额度/账本**：
   - 有效容量 = 全局基础 `StoragePolicy().StoredFileGB`（默认 **20 GB**，`backend/internal/platform/runtime_policy.go:179,193`）+ 生效 grants 之和（`revoked_at IS NULL AND starts_at<=now AND (expires_at IS NULL OR expires_at>now)`，`repository/storage_grants.go:15-41`）；`CapStoredFileLimit` 上限 1 TiB；`nextExpiresAt` 取最近到期（`storage/quota.go:64-83`、`application_capacity.go:18-28`）。
   - 用量 `UserStoredFileBytes`：该用户 `ready` 且 `ingest_mode ∈ {store, direct_mirror, ''}` 的资源，按物理对象 `(provider, endpoint, bucket, object_key)` 去重后的 `stored_bytes` 求和（`repository_storage_resources.go:127-147,182-216`）。**旧仓代码未按 provider 区分用户自有 OSS——落用户 OSS 的 `store` 资源同样计入账号容量**；`direct`（仅浏览器）不计费。
   - **新仓已裁决口径（2026-12-22，明确偏离旧仓）**：**用户自有 OSS 位置落盘的资源不计入账号配额**。新仓「账号已用容量 / 超额判定 / 宽限期只读门槛」只统计落在**平台位置（非用户自有 OSS 位置）**的 `ready` 资源（平台位置 = `storage_locations.scope='platform'` 绑定的资源，或历史 `storage_location_id=''` 且 `provider ∈ {local, 平台当前激活 provider}` 的资源；`storage_locations.scope='user'` 绑定的资源一律排除出配额分子）；用户自有 OSS 资源仍计入管理面总量指标（`logicalBytes`、`byProvider`、`byKind` 等）供管理员查看，但不进用户配额。B8b 的 quota 聚合须按 `resources.storage_location_id → storage_locations.scope` 过滤并补「用户 OSS 资源不占配额」窄测用例。
   - 购买/赠送：`user_storage_grants` 多行账本（source payment/admin、paymentOrderId、productId/Name、bytes、durationDays、startsAt、expiresAt（空=永久）、revokedAt/By/Reason、`reference_key` UNIQUE、note、createdBy；`model/models_storage.go:12-34`）。admin 赠送 1–100000 GB 整数且 days 0–3650（`quota.go:93-101`、`application_capacity.go:178-209`）；撤销必须填原因（`application_capacity.go:212-236`）；支付入账同事务写 grant，`reference_key` 冲突即状态不一致拒收（`repository/payment.go:356-375`），并清 15s 状态缓存（`application_capacity.go:238-253`）。
   - 超额/宽限期/只读：首次观察到的超额时刻写 `user_storage_states.over_limit_since`（`application_capacity.go:44-91`；管理端 observe=false 不写）；宽限 **7×24h**（`quota.go:11-20`）；到期后中间件对**除豁免外**的非 GET/HEAD/OPTIONS/DELETE 请求返回 403 `reason=storage_read_only`（code 40302，details usedBytes/totalBytes/readOnlyAt，提示「…请删除素材腾出空间或购买存储空间」）（`handler/storage_guard.go:12-96`、`quota.go:103-113`）；删除/支付/账户/设置等已列豁免 → 可删可扩容解除；回到容量内清空 `over_limit_since`。
   - 上传准入：单文件 ≤ `ResourceUploadMB`、日上传 ≤ `DailyUploadMB`（默认 2048 MB）、`stored + pending < limit` 且 `size < limit - stored - pending` 才放行，失败「账号存储容量不足」（`repository/upload_reservations.go:26-71`、`storage/application_upload.go:14-93`）；PG advisory lock / SQLite 写锁串行（`upload_reservations.go:15-24`）。
4. **用户 OSS 不可用/超额语义**：用户启用但配置不完整 → 上传直接报「你的 OSS 配置不完整」，不回退；用户 `provider=s3` 且平台 `allowUserS3=false` → 视为用户 OSS 不可用 → 回落平台（`oss.go:30-39`）；写对象失败 → 资源行置 `failed`+error 并返回，不自动换平台重写（`store_write.go:55-66`）；平台启用但不完整 → 报「平台 OSS 配置不完整，请联系管理员」；平台未启用 → local。超额/只读提示见上。

**新仓对照与承接结论**

- 已有：`assets/quota` 读模型已含 `used/reserved/granted/dailyUsed/dailyBudget/overLimitSince/overLimit/graceExpired` 与 `CanWrite/Reserve/Release`（`backend/capability/assets/quota/quota.go:87-160`；`api/contract.go:544-555`）；但 `granted` 仍是单行绝对值，无来源/到期/撤销/幂等。
- 缺（对应 02 §2/§5）：多行 grants 账本（`00074`）+ 有效容量按生效记录求和；admin 用户存储面板三端点 + 用户 grants 读面；payment 存储商品发放（`reference_key=payment:<orderId>` 幂等、退款回收）；`user_oss_settings` 表/合同/路由/子包；`allow_user_s3` 消费；account `StoragePane` 接线；**用户 OSS 优先 → 平台 OSS → local 的路由决策**（新仓目前只有单一活动驱动，无 per-user 路由；落点应在 assets 新平铺子包 + ingest/store 写入冻结位置，不在 policysettings 复刻规则）；`UserStoredFileBytes` 物理对象去重计费语义需在 P1 与新 quota 聚合对账。
- 批次：① P1-1/00074 多行账本 + 有效容量 + 宽限/只读写拦截；② P1-2 管理/用户 grants 面板；③ P1-3 payment 幂等发放；④ P2-1 用户 OSS 全链路 + 写入路由（用户启用但不完整 fail-closed、不回退；写失败置 failed 不回退；`s3` 受 `allowUserS3` 门控）；⑤ **已裁决（2026-12-22）**：用户自有 OSS 资源**不计入账号配额**（与旧仓不同），详见上方「新仓已裁决口径」——落 B8b quota 聚合与窄测；管理面总量指标仍含用户 OSS 资源。

### 8.2 场景 2：切厂商 / 换绑后历史资源的读取、删除与迁移

**旧仓取证**

1. **位置不可变快照**：`storage_locations(id, scope[platform|user], ownerId, provider, location_digest, value_json(加密), tested_digest, tested_at, active, ...)`（`model/models_platform.go:131-145`）；证书/密钥可原地轮换而资源仍引用同一位置 ID（模型注释）。测试成功即 upsert 位置并写 `testedDigest/testedAt`（`storage/application_location.go:48-117`）。
2. **切厂商时凭证保留**：平台保存设置时 `archiveOSSProviderCredentials(next, current)` 把当前厂商的 `AccessKeyID/Secret` 归档到 `archivedCredentials[provider]`（map 按 provider 保留历史密钥，切回该 provider 时移出归档），随 setting 加密落库（`settingsapp/rules.go:79-90`、`storage/settings.go:18-38`、`settingsapp/credentials.go:12-38`）。用户 OSS 设置是 **append-only 版本行** `user_oss_settings`，每次保存新增一行，资源记录其行 ID（`settingsapp/write.go:168-179`、`model/models_platform.go:122-129`）。
3. **资源绑定创建位置**：创建时冻结 `provider/endpoint/bucket/storage_setting_id/object_key`（`store_write.go:42-50`）；`storage_setting_id` = 激活的 StorageLocation ID，或用户设置版本行 ID（`oss.go:31-39`）。
4. **读/删按位置解析**：`OSSSettingForResource(userID, resource)`（`assets/resource/oss.go:42-98`）：
   - 有 `storage_setting_id` → 取不可变 Location 快照（或用户历史版本）；仅当资源位置与当前用户设置一致时沿用当前 CDN/Delivery 策略，否则**清空 CDN 回源**（`oss.go:50-62,89-93`）；
   - 无 ID 的旧资源 → 在用户 OSS 历史版本里按 provider/endpoint/bucket 反查 → 回落 `Settings.System()` → `SettingForProvider(setting, resource.Provider)` 取该 provider 的归档密钥（缺归档报「历史对象存储访问密钥不可用」，`storage/location.go:165-181`）；endpoint/bucket 以资源自身值覆盖；TOS 从资源 endpoint 反推 region（`oss.go:81-88`）；AK/SK 缺失报「对象存储访问密钥不可用」（`oss.go:94-96`）。
   - `resource.AccessAuthority` 走它 → **预览/下载读路径**（`resource.go:53`）；**删除**（`delete.go:112-142`）、offload 目标清理（`offload_worker.go:136,191`）同样走它；解析失败 → 删除 job 持续重试失败并保留行，不回退当前厂商。
5. **是否有 A→B 搬运**：**没有**。`resource_offload_jobs` 只做「本地兜底 → 目标 OSS」补传（`offload_worker.go:18-26,131-183`）；`storage/migration.go` 只做旧版 data URL → 资源对象的一次性 SQLite 迁移，不是厂商间搬运。切厂商**不改写历史资源行**；历史资源仍按创建时位置解析到 A（前提：A 的凭证仍可解析——平台走归档、用户走历史版本）；CDN 不同则被清空（历史资源不走新 CDN，回源或 local）。
6. **旧厂商配置被覆盖/凭证失效的真实表现**：归档密钥或用户历史版本缺失 → 解析报「历史对象存储访问密钥不可用」/「对象存储访问密钥不可用」；资源行仍是 `ready` 但读/签 URL/删除失败（删除报「无法读取…配置：…」）；不会自动降级到 B。用户 OSS 停用/换绑：旧资源仍绑定旧版本可读；新写入回落平台；`allow_user_s3=false` 时用户 s3 设置视作不可用（新写入回落平台），但旧 s3 资源仍按旧版本解析。
7. **新仓现状**：`resources` 无 `storage_location_id`；只有单一活动驱动；无位置快照/归档凭证/per-resource 解析/迁移任务（02 §2.3、§2.7、§5.3 P2-2）。

**新仓设计建议（承接旧仓已验证语义）**

1. **位置不可变快照**：新表（下一可用迁移号起，`00074` 已被账本占用时顺延 `00076`）`storage_locations(id, scope, owner_id, provider, location_digest, value_json[凭据密文]，tested_digest, tested_at, active, created_at, updated_at)`，唯一键 `(scope, owner_id, provider, location_digest)`；`value_json` 凭证走 `foundation/credential`（`enc:v1:`）；`storage.system` 承载当前平台配置，每次激活/切厂商先 upsert 不可变位置快照并把旧 active 置 false（不删除）；用户 OSS 设置版本化（append-only）或同样落位置表。
2. **资源绑定创建位置**：`resources.storage_location_id`（与 P1-4 事实列同批或紧邻迁移），ingest/写入创建资源时写当前 active location id；历史空值按 `provider/endpoint/bucket` 反查位置，查不到标 legacy（按当前配置解析并在 UI 标注）。
3. **读路径解析**（assets access/store/delete/offload 共用一个 resolver）：有 `storage_location_id` → 按快照解析密钥/endpoint/bucket（与当前设置位置一致才沿用当前 CDN/Delivery，否则清空回源）；缺凭证 → 分类化错误（如 `storage_credentials_unavailable`），列表显示「位置不可用」，不假成功、不静默回落当前厂商。
4. **凭证保留**：平台切厂商归档历史 provider 凭证（或位置快照自带其加密凭证副本，不因切换丢失）；用户 OSS 历史版本 append-only；仍被资源引用的版本禁止删除（只能停用）；凭证轮换原地更新同一 location 的 `value_json`（同 ID 不新开位置）；「历史位置凭证丢失/轮换」登记债务 + 审计。
5. **A→B 可选批量迁移**：新表 `storage_migration_jobs` + worker（复用 offload worker 形状：租约、重试、last_error）：按 source location 选资源 → 从 A 读 → 写 B → 成功后切资源行到 B location（原 A 对象保留期后清理）；迁移期读路径仍走 A 不受影响；失败保留原位并记原因；列表标记「待迁移/迁移中/已迁移/失败」。不自动改写历史绑定，只有显式迁移才改。
6. **用户 OSS 撤销/换绑**：旧资源绑定旧版本 → 只读可用（凭证在）或标记不可用；删除旧配置只影响新写入（回落平台）；有资源引用的版本保留；提供「把历史资源迁到平台存储」动作（同 5）。UI 明示「仅新内容用新位置，历史资源按旧位置读取」。
7. **需新增的合同/迁移/端口**：
   - 迁移：`storage_locations`、`resources.storage_location_id`、`storage_migration_jobs`（可选）、`user_oss_settings` 版本表（或统一走 locations 的 user scope）；
   - 合同（`capability/assets/api/contract.go`）：位置读写/测试摘要/引用计数（旧 `LocationPublicInfo` 的 HistoryCount/TestedAt/TestedDigest/ReferencedResourceCount，`application_location.go:155-183`）、`LocationResolver` 窄端口（access 用）、分类错误 `ErrLocationUnavailable/ErrCredentialsUnavailable`、可选迁移任务 DTO；`storage.system` 扩展 archived credentials 或由 locations 承载；
   - 端口/装配：`cmd/server/infra` 按 Location 构造/缓存 `ObjectStore` 实例（provider → driver registry，按 location ID 取）；assembly 注入 assets access/delete/offload；admin 位置历史/引用计数面板；
   - 对 Q4 的影响：**位置版本化是历史可读性的前提（旧仓已上线证明），建议与 P1-4 事实列同窗口前置，不要等用户 OSS 落地后再补**。
