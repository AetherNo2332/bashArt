# 管理员设置面与 runtime_policy 聚合键归属——设计裁定（2026-12-23）

> 状态：**已裁决（含施工授权）**。本批为文档裁定登记，不改代码；施工按第 5 节批次派发。当前进度：B1/B2/B3（含 assembly 接线，提交 `045ad4591`）与后端守卫 A/B/C 已落地；**B5 首批三项已落地（2026-12-23 第三轮：model-defaults 前端 `e22c381e0` / `capability/observability` `934d8696f`+`ca7307d56` / `capability/feedback` `824507f41`+`ca7307d56`）**；新增守卫 `G5-PS-CONSUMER-INDEX`（`36e0106b5`）；B4 已落地（`a0bc94c7a`），B5 其余项与 B6 待开始。
> 证据基线：本仓 HEAD `1a3cdbca9`；老项目只读取证 `F:/Trae projects/open-ai-canvas-pr3`（HEAD `ac650b6e6`）。行号以取证时仓库为准，漂移即失效需重核。
> 用户口径（2026-12-23 拍板，原文）：**「设定本身留在各能力包，前端只做接线整合，方便在一个页面里集成各能力包设置」**；`runtime_policy` 聚合键退场、不做兼容层（`AGENTS.md:24` 未上线无存量、禁兼容层）。

## 1. 状态与用户口径

- 状态：**已裁决**，含施工授权（B1/B2 已落地，提交 `8ac0acefe` / `6bd04457c`；B2 前端测试补齐已落地，提交 `cc5a2d050`；B3 三包 task / identity / assets 已落地，提交 `c7f0cf703` / `bc5a02517`（该提交混入 identity 10 文件）/ `afacae859`；前端 E/F 守卫 G43/G44 已落地，提交 `bc5a02517`；后端守卫 A/B/C 已落地，提交 `c26d158fa`（见 §5.2）；**assembly 接线已落地，提交 `045ad4591`**（组合根注册 `task.policy` / `identity.policy` / `assets.policy` 三条 json KeySpec 并注入持久化适配器；worker 并发与按任务类型执行超时改读 task 策略；assets 仅注入端口、运行时消费未切换；task `active_task_limit` 与 identity `email_code_per_hour` / `login_ip_per_ten_minutes` 仍未接执行点；旧键常量 `policysettings/api/contract.go:111,115` 与守卫 legacy 清单尚待清理，见 §5.1）；B4/B5/B6 待开始）。
- 裁定对象：管理员设置面的归属（`policysettings` 与各能力包）、`runtime_policy` 聚合键退场、前端 admin 三层形态、目录读面、以及相对老项目的功能缺口登记。
- 用户口径：设定（策略键、DTO、校验、默认值、语义）留在各能力包；`policysettings` 只做通用持久化与只读目录；前端只做接线整合，在一个页面里按能力包分组集成设置；`runtime_policy` 聚合键退场，不建兼容层、不双读、不留过渡开关。
- 判据来源：`AGENTS.md:46-77`（按性质判，不按数字判）、`AGENTS.md:96-130`（能力包厚、业务域薄）、`AGENTS.md:132-155`（持久化样板与消费包对齐）、`AGENTS.md:159-199`（子包纪律）。本文不新增判据。

## 2. 五条裁定

### 2.1 裁定 1 · 策略归属

**裁定**：`policysettings` 收敛为**通用持久化**（KV + revision CAS + 同事务审计 + fail-closed 快照 + 只读目录元数据），只保留它自身拥有的站点级公开开关/外观键（`feature_availability`、`site_appearance`、`drawing_engine`、`response_interception`）；其余键与 DTO/语义回各能力包。

**现状证据（通用持久化底座）**：

- 持久化与 CAS：`backend/capability/policysettings/store/store.go:1-12`（唯一写路径，单事务提交 revision 守卫写、回读与审计回调）、`:89-138`（`Set` 的 CAS 事务与 `then` 回滚语义）。
- 同事务审计：`backend/capability/policysettings/module.go:271-336`（`Set` 校验 actor/key/value/revision 后调用 store），审计回调在 `:315`（`Audit.AppendTx`）；`backend/capability/policysettings/storageconfig.go:149,222` 同样走同事务审计。
- fail-closed 快照：`backend/capability/policysettings/snapshot/snapshot.go:1-5`（解析失败即错，不返回零值）、`:30-52`（`Bool/Int64/Strings/String` 缺键/坏值报错）；`backend/capability/policysettings/api/contract.go:45-51`（缺键即配置洞）。
- 内置键目录：`backend/capability/policysettings/module.go:106-129`（构造期冻结，无运行时注册）；键常量见 `backend/capability/policysettings/api/contract.go:85-157`。

**键与 DTO/语义归属表**：

| 键 / 键族 | 现位置证据 | 裁定归属 | 处置 |
| --- | --- | --- | --- |
| `feature_availability`、`site_appearance`、`drawing_engine`、`response_interception` | `api/contract.go:118-124,147-151`；`module.go:113-115,124` | policysettings 保留 | 站点级公开开关/外观键，留 policysettings；公开投影仍走 `surface/http/features.go:41-72`、`surface/http/public.go:55-57` |
| `auto_refund_enabled` | `api/contract.go:86-87`；`module.go:108`；消费 `backend/assembly/slice1.go:1256` | billing | 键、DTO/语义、校验回 billing；policysettings 只保留通用 kind 校验或由 billing 提供 Validate |
| `email_domain_whitelist` | `api/contract.go:88-89`；`module.go:109`；消费 `backend/assembly/slice1.go:620` | mail | 域名白名单准入语义回 mail（`mail` 已具备 `EmailAllowed` 能力，见 `AGENTS.md:118`） |
| `allow_user_s3` | `api/contract.go:90-91`；`module.go:110`；前端 `web/src/features/admin/model/configs/registry.ts:934-944`；assets 侧提及 `backend/capability/assets/oss/oss.go:4` | assets | 键与用户自带 OSS 语义回 assets；是否消费/是否开放待 B5 复核 |
| `sms_email_registration`、`require_email_on_register`、`verification_code_enabled`、`login_mode`、`agreement_title`、`agreement_content`、`linuxdo_enabled`、`linuxdo_oauth` | `api/contract.go:92-93,125-146`；`module.go:111,117-123`；投影 `module.go:968-1072`；前端 `registry.ts:159-212` | identity | 注册/登录/LinuxDO 键、DTO/语义回 identity；`LinuxDOConfig` 等 DTO 一并迁出 policysettings |
| `workbench.enabled`、`workbench.image.enabled`、`workbench.video.enabled` | `api/contract.go:94-103`；`assembly/s2_settings.go:19-51`；消费 `backend/modules/workbench/governance/governance.go:66-83` | workbench（`modules/workbench`） | 键与语义回 workbench；`Deps.Keys` 注入清单随迁 |
| `task.execution_timeout_seconds`、`task.max_concurrency` | `api/contract.go:104-111`；`assembly/s2_settings.go:32-40`；消费 `backend/assembly/workbench_worker.go:123,249` | task | 键与语义回 task；并按裁定 3 将超时升级为按生成类型 |
| `affiliate.enabled`、`affiliate.mode`、`affiliate.rate_bps` | `backend/assembly/affiliate.go:39-57`（键声明在 assembly 构造期注入） | affiliate | 键与校验回 affiliate（`affiliateapi.SettingKey*` 与 `MaxRateBPS` 由 affiliate 拥有）；assembly 只做接线 |
| `storage.quota_policy` | `api/contract.go:152-156`；同形 DTO `api/contract.go:358-388`；第二套默认/校验 `policy/policy.go:341-455`；storagequota 自有 DTO `backend/capability/storagequota/api/contract.go:171-179`、校验 `backend/capability/storagequota/policy/internal/logic.go:143`；两侧映射 `backend/assembly/quota_policy_adapter.go:15-94` | storagequota（真源） | 策略真源归 storagequota；policysettings 只保留通用 kind 校验或由 owner 提供 Validate；**删除同形 DTO 与第二套默认/规范化/校验**；`quota_policy_adapter.go` 收窄为装配接线 |
| `storage.system`、`storage.setting.*` | 键形状 `module.go:33-35`；DTO `api/contract.go:256-332`；校验 `storageconfig.go:513`；masked 投影 `storageconfig.go:449`；自检结论 `storageconfig.go:176`；HTTP 面 `surface/http/storage.go:22-25,92-109`；assets 侧自检 `backend/capability/assets/surface/http/handler.go:327` | 存储位置暂留 policysettings；配置 DTO/校验/自检结论归 assets/infra | 存储位置暂留 policysettings；`PlatformStorageConfig`/`MaskedPlatformStorageConfig`/`PlatformStorageConfigInput`、校验与自检结论迁到 assets/infra；驱动实现留 `cmd/server/infra`（`AGENTS.md:111`） |

**通用持久化边界**：policysettings 不再拥有业务键的 DTO、默认值、校验器与消费语义；`KeySpec` 的 `Validate` 仅作为可选附加门（`api/contract.go:74-76`），默认值由 owner 提供或仅保留通用 kind 校验；`normaliseValue`/`validateKind`（`module.go:741-809`）只做通用 kind 校验。不建兼容层（`AGENTS.md:24`）。

### 2.2 裁定 2 · 作用域

**裁定**：`policysettings` 保持**全局单一作用域**，**明确拒绝**引入 user/tenant scope。用户级差异归各能力包：storagequota overrides、logicalmodel system/user。

**现状证据**：

- policysettings 的 `Setting`/`Store` 只有 key，没有 scope 字段：`backend/capability/policysettings/api/contract.go:19-43`；store 读写按 key（`store/store.go:53-177`）；目录 `keyCatalog` 只有 exact/prefix（`module.go:63-66`）。
- storagequota 用户覆盖：`backend/capability/storagequota/api/contract.go:159-179`（`UserCapacityOverride` 与 `StorageQuotaPolicy.Overrides`）；策略裁决 `docs/design/gen2/storage-capacity-policy-2026-12-22.md:29-46`。
- logicalmodel system/user：`docs/design/gen2/model-defaults-settings-2026-12-21.md:62-65`；端点 `/admin/model-defaults`（system）与 `/api/model-defaults`（user）在 `backend/capability/logicalmodel/surface/http/handler.go:326,341`；前端端口 `web/src/capabilities/logicalmodel/ports.ts:77-92`。

**拒绝理由**：在 policysettings 加 scope 会让用户级策略出现第二个 owner，违反「归属唯一」（`AGENTS.md:54`）；user/tenant 级差异由拥有该事实的能力包自行建模（storagequota overrides、logicalmodel system/user），policysettings 只做全局 KV。

### 2.3 裁定 3 · `runtime_policy` 退场与字段 owner 映射

**裁定**：`runtime_policy` 聚合键退场，不做兼容层；52 字段逐个 owner 映射见第 3 节。**先迁后删**：各 owner 落地自有策略后，再删 policysettings 侧 `KeyRuntimePolicy`、`RuntimePolicy` 类型/默认/校验、`RuntimePolicyView` 读取与前端页/mapper。

**现状证据**：

- 键与内置规格：`backend/capability/policysettings/api/contract.go:112-117`；`module.go:116`。
- 默认与校验：`backend/capability/policysettings/policy/policy.go:222-229`（四组空对象默认）、`:283-305`（仅结构与非负校验）。
- 类型化读面：`policy/policy.go:129-134`（`RuntimePolicyView`）、`:327-337`（只投影 `request.upstream_request_timeout_seconds`，`:333`）。
- 新项目消费点：`backend/assembly/workbench.go:215-221`（provider 请求超时读取 `RuntimePolicy`）。
- 前端页与 mapper：`web/src/features/admin/model/configs/registry.ts:115-123,860-871`；`web/src/app/adapters/admin-capability-ports.ts:695-727`。
- 测试：`backend/capability/policysettings/module_test.go:1254-1299`、`backend/capability/policysettings/store/module_sqlite_test.go:476-480`、`web/src/app/adapters/adapters.test.ts:1498-1560`。

**新项目自有字段**：`request.upstream_request_timeout_seconds`（`policy.go:333`）不在老 52 字段内，由 `assembly/workbench.go:215-221` 消费；随 `runtime_policy` 退场一并迁到 provider 出站策略，不保留在 policysettings。

### 2.4 裁定 4 · 前端三层

**裁定**：前端分三层，设定元数据下沉能力包，框架层只做声明驱动渲染与 CAS 通用交互，整合层按能力包分组。

1. **包层 `web/src/capabilities/<pkg>`**：每包策略 contracts/ports/adapter + 字段元数据。现状：`web/src/capabilities/` 已 18 包（affiliate/agent/announcements/assets/audit/billing/channeladmin/drama/identity/logicalmodel/mail/payment/policysettings/project/protocol/storage-quota/task/workbench）；`policysettings` 有 contracts/ports/adapter（`web/src/capabilities/policysettings/ports.ts:28-90`、`adapter.ts:336-460`），但字段元数据仍在 `web/src/features/admin/model/configs/registry.ts:55-308`；`storage-quota` 的 policy 端口已由 B2 落地（`web/src/capabilities/storage-quota/ports.ts:56-68` 的 `StorageQuotaPolicyAdminPort`，提交 `6bd04457c`），其字段级控件元数据仍需各包声明。
2. **框架层 `web/src/features/admin`**：导航、页面框架、按声明渲染的通用策略表单、CAS 保存/重置通用交互；**删除 `RUNTIME_POLICY_MAPPER`/`mapperFor` 这类 key→形状硬编码**。现状：导航 `web/src/features/admin/ui/admin-top-bar.tsx:85-89`、路由解析 `web/src/features/admin/model/route.ts:51-84`、缺口提示 `web/src/features/admin/ui/page-frame.tsx:18,36-37`、通用表单 `web/src/features/admin/ui/config-form.tsx:133,163`、取数 `web/src/features/admin/hooks/use-admin-data.ts:59-60`；硬编码 key→形状在 `web/src/app/adapters/admin-capability-ports.ts:695-727`；外壳按 id 硬分派在 `web/src/features/admin/ui/admin-shell.tsx:37-42`。
3. **整合层「资源与策略」入口**：按能力包分组。基线时只有一个 `runtime-policy` 原始 JSON 表单入口（`registry.ts:115-123,860-871`）；B2 已新增 `/admin/settings/storage-quota` 专用面板（提交 `6bd04457c`，`registry.ts:934-942`），其余策略入口仍未按能力包分组。**先迁后删** `runtime_policy` 页与键；gap 占位页按「不复刻菜单」原则（`AGENTS.md:26`）接通对应能力包策略或删除。

### 2.5 裁定 5 · 目录读面

**裁定**：`policysettings` 暴露管理员只读 key 目录端点，形式以 `GET /admin/settings/catalog` 为准；只返回 `key/kind/default/prefix/owner?` 等元数据，**永不返回 value、不泄露 storage 凭证**。

- **路径冲突**：`catalog` 是合法 key（`isKeyByte` 允许字母数字与 `_-. :`，`module.go:1133-1134`）；读取先取 `?key=` 再取路径 `{key}`（`surface/http/handler.go:114-127`、`keyFromPath:174`）。裁定：**精确匹配目录路径优先**于 `GET /admin/settings/{key}`；同时把 `catalog` 列为保留键（`buildCatalog` 拒绝注册同名键），消除二义；若集成者评审选择不冲突路径（如 `/admin/settings-catalog`），须在 B1 同批改文档与测试。**B1 已落地（提交 `8ac0acefe`）**：目录端点 `GET /admin/settings/catalog` 已实现（`surface/http/handler.go:24-28,88-109,114-119`）；实际口径为目录路径优先、若注册了同名真实键 `catalog` 则该路径回落为普通键读写（`handler_test.go:664`），未拒绝注册同名键；`PUT /admin/settings/catalog` 返回 405（`handler.go:140-145`、`handler_test.go:732`）。**裁定原文的「`catalog` 列为保留键」措辞待订正**：实现未拒绝注册同名键，行为差异以本段实读（目录路径优先、注册真实 key 时回落普通键读写）为准。
- **元数据来源**：`KeySpec` 原为 `Key/Prefix/Kind/Default/Validate`（`api/contract.go:62-81`），无 `Owner`；**B1 已落地（提交 `8ac0acefe`）**：`KeySpec` 增 `Owner`（`api/contract.go:71-74`），新增只读投影 `KeyDescriptor`（`api/keycatalog.go:11-28`：`key/kind/prefix/builtin/default/owner`，不含 `value`、不含 validator），`KeyCatalog()` 只从构造期冻结目录派生（`module.go:262-272`；内置键 `Owner` 标注见 `module.go:110-131`），不调用 `Values.Get`（`module_test.go:1373` 在 store 不可用时仍成功）。当前行 DTO 含 `Value`（`api/contract.go:34-43`）；目录响应不复用该形状。
- **不泄露凭证**：`storage.system` 密封凭证见 `storageconfig.go:24-25,420-445`；通用读轴仅对 LinuxDO 做值脱敏（`surface/http/handler.go:189,197-221`）；目录不读值即可避免泄露，B1 已由 `handler_test.go:522`（植入 `storage.system`/`linuxdo_oauth` 行，断言响应无 `value` 字段且不泄露凭证）与 `module_test.go:1373`（store 不可用仍返回目录、不触发 store 读取）覆盖。
- **跨端声明**：若暂以运行时目录为真源，须按 `docs/design/gen2/declaration-ledger.md:12-21` 三件套登记（唯一真源 / 生成命令 / 陈旧检查+禁手写守卫），并在 §2 台账（`:25-44`）补行。当前前端字段元数据在 `registry.ts:55-308` 手写、policyKey 字面量在 `registry.ts:160-211`，属跨端清单手写镜像；本批写域不含 `declaration-ledger.md`，转 B6/集成者补登；CI 执行者缺位见 DEBT-DECL-01（`declaration-ledger.md:129-141`）。

## 3. `runtime_policy` 字段 owner 映射表

> 口径：老仓 `open-ai-canvas-pr3` 结构体 `RuntimePolicySetting` 共 **52** 字段（`backend/internal/platform/runtime_policy.go:73-159`）；老页 `runtime-policy-settings-page.tsx` 7 分区实际渲染 **51** 个字段（`:24-133`、`:136-165`），差异字段为 `agentMaxSessions`（结构体 `:110-112` 自述仅兼容保留、不参与准入，老页未渲染）。下表按 7 分区列全 52 字段，并单独标出 `agentMaxSessions` 与新项目自有 `upstream_request_timeout_seconds`。

| 老分区 | 老字段（照抄） | 老项目证据 | 新项目 owner / 落点 | 处置 | 备注（新项目现状） |
| --- | --- | --- | --- | --- | --- |
| resource（policy-resource） | `resourceUploadMB`、`generatedFileMB`、`dailyUploadMB`、`storedFileGB` | 页 `:25-28`；结构体 `:74-77` | storagequota（`backend/capability/storagequota/policy`） | 扩展进 storagequota policy（现字段 `storagequota/api/contract.go:171-179`：default_base/daily_upload/max_upload/max_user/plans/overrides；generatedFile 等由 storagequota 定义） | 现 policysettings 无这四键；`storedFileGB` 对账号容量扩展 |
| resource（policy-resource） | `structuredDataMB`、`taskDataGB`、`assetCount`、`canvasCount`、`taskCount`、`apiCallLogCount` | 页 `:29-34`；结构体 `:78-83` | 各对象 owner：canvas / assets / task / 调用日志 owner | 按对象拆成各自策略，不建聚合配额；`apiCallLogCount` owner 待复核（用户口径「workbench 日志」；新项目调用日志在 `backend/capability/channeladmin/calllog/calllog.go`，管理路由 `/admin/api-logs` `backend/assembly/workbench.go:343`） | 新项目未建聚合配额（storagequota policy 仅容量 `contract.go:171-179`） |
| resource（policy-resource） | `recycleBinRetentionDays` | 页 `:35`；结构体 `:84` | assets 生命周期策略 | 归 assets deletion/retention 策略（assets 现有 deletion/offload 管理面 `backend/capability/assets/surface/http/handler.go:304-339`） | 新项目无该策略字段 |
| storage（policy-storage） | `transferTimeoutSeconds`、`accessURLTTLSeconds`、`providerAccessURLTTLSeconds`、`nonSeekableBufferMB`、`errorBodyKB` | 页 `:39-43`；结构体 `:88-92` | assets 对象访问/读写策略 | 归 assets 策略；驱动实现留 `cmd/server/infra`（`AGENTS.md:111`） | 新项目 assets 有 admin 资源/自检面（`assets/surface/http/handler.go:304-339`），无这 5 项策略 |
| task（policy-concurrency） | `workerConcurrency`、`activeTaskLimit` | 页 `:46,48`；结构体 `:96,98` | task | 归 task 策略；现 `task.max_concurrency`（`policysettings/api/contract.go:108-111`，消费 `assembly/workbench_worker.go:249`）为单一并发键，需扩展账号活动任务上限 | 新项目无 `activeTaskLimit` |
| task（policy-concurrency） | `channelConcurrency` | 页 `:47`；结构体 `:97` | provider（渠道调度与健康） | 归 provider 渠道调度策略 | 新项目 provider 仅有请求超时注入（`assembly/workbench.go:222`），无渠道并发策略 |
| task（policy-timeout） | `imageTimeoutMinutes`、`textTimeoutMinutes`、`audioTimeoutMinutes`、`videoTimeoutMinutes`、`defaultTimeoutMinutes` | 页 `:52-55,57`；结构体 `:99-102,104` | task | 从单一 `task.execution_timeout_seconds`（`policysettings/api/contract.go:104-107`，消费 `assembly/workbench_worker.go:123`）升级为按生成类型超时 + 默认 | 新项目仅单一超时键 |
| task（policy-timeout） | `storyboardTimeoutMinutes` | 页 `:56`；结构体 `:103` | 无（删除） | 删除；老项目无消费点（grep 仅见 `runtime_policy.go:103,217,264,486` 定义/默认/校验与页 `:56`，无运行时读取） | 不迁 |
| task（policy-agent） | `agentStepMaxOutputTokens`、`agentStepTimeoutSeconds`、`agentMaxToolCallsPerStep`、`agentMaxReadToolCallsPerRun`、`agentMaxStepsPerRun`、`agentMaxQueuedMessagesPerConversation`、`agentMaxQueuedMessagesPerUser` | 页 `:63,72,82,91,100,107-108`；结构体 `:107-108,114-119` | 不迁不预建（新项目尚无云端 Agent 运行时，落地时归属该包） | 删除后不建键；待云端 Agent 运行时能力包落地时再定 owner | 新项目 `web/src/capabilities/agent` 是会话管理端口（`web/src/capabilities/agent/ports.ts:26-...`），不是调度运行时 |
| task（结构体独有，老页未渲染） | `agentMaxSessions` | 结构体 `:110-112`（注释：仅兼容保留，不参与准入；fork 云端 Agent 并发/常驻由 AgentSchedulerSetting 控制） | 无（删除） | 删除 | 老页未渲染（老页字段计数 51）；新项目无 AgentScheduler |
| request（policy-rate） | `registerPerHour`、`emailCodePerHour`、`loginIPPerTenMinutes`、`loginAccountPerTenMinutes` | 页 `:117-120`；结构体 `:145-148` | identity | 把常量外置为 identity 自有策略（identity 现有注册门 `assembly/slice1.go:711`，未外置频控） | 新项目无对应策略键 |
| request（policy-rate） | `taskCreatePerMinute` | 页 `:112`；结构体 `:140` | task | 归 task 写入方策略；执行器作为横切能力另行裁定（不塞进 policysettings） | 新项目无该策略 |
| request（policy-rate） | `resourceUploadPerMinute`、`resourceImportPerMinute`、`assetWritePerMinute` | 页 `:113-115`；结构体 `:141-143` | assets | 归 assets 写入方策略；执行器另行裁定 | 新项目无该策略 |
| request（policy-rate） | `canvasWritePerMinute` | 页 `:116`；结构体 `:144` | canvas（`modules/canvas`） | 归 canvas 写入方策略；执行器另行裁定 | 新项目无该策略 |
| request（policy-rate） | `systemRelayPerMinute`、`customRelayPerMinute` | 页 `:121-122`；结构体 `:149-150` | generation/provider 出站策略 | 新项目若尚未做中转则不预建；落地中转时归 generation/provider | 新项目无中转频控 |
| request（policy-relay） | `customRelayConcurrency`、`customRelayRequestMB`、`customRelayResponseMB`、`customRelayTimeoutMinutes`、`systemRelayRequestMB`、`systemRelayResponseMB` | 页 `:126-131`；结构体 `:151-156` | generation/provider 出站策略 | 新项目若尚未做中转则不预建 | 新项目无中转 |
| request（policy-relay；结构体在 request） | `channelCircuitFailureCount`、`channelCircuitOpenSeconds` | 页 `:132-133`；结构体 `:157-158` | provider（渠道调度与健康） | 归 provider 熔断/健康策略 | 新项目无该策略 |
| 新项目自有（非老 52 字段） | `request.upstream_request_timeout_seconds` | `policysettings/policy/policy.go:333`；消费 `assembly/workbench.go:215-221` | provider 出站策略 | 随 `runtime_policy` 退场迁到 provider；不保留在 policysettings | 新项目目前唯一消费的 runtime_policy 字段（`policy.go:333`） |

字段计数核对：11（resource）+ 5（storage）+ 3（policy-concurrency）+ 6（policy-timeout）+ 7（policy-agent）+ 11（policy-rate）+ 8（policy-relay）= **51 个上页字段**；加上结构体独有 `agentMaxSessions` = **52 个结构体字段**。

## 4. 其他与老项目的功能缺口登记表

> 说明：本节**只登记缺口，不声称已实现**。2026-12-19 后新建/变更的能力包（announcements、channeladmin、payment、protocol、storagequota、agentgateway、mail、logicalmodel、identity、audit 等）在施工前必须按最新代码复核是否已闭环；下表「新项目现状」以本次实读为基线。

### 4.1 十域矩阵尚未闭环的 admin/settings 功能

来源：`docs/build/2026-12-19-admin-settings-gap-landing.md:20-31`（十域矩阵）、`:235-239`（仍开债务与范围排除）。

| 编号 | 缺口 | 老项目证据 / 来源 | 新项目现状（实读证据） | 建议归属能力包 | 建议动作 | 优先级 |
| --- | --- | --- | --- | --- | --- | --- |
| GAP-01 | ARK 私域素材库 | gap 落档 `:23`；老页 `web/src/pages/admin/settings/ark-private-assets-settings-page.tsx` 与 `ark-assets/*`（git ls-files） | 无 ark 后端（grep 仅见 account 占位）；`web/src/features/account/ui/panes/ark-assets-pane.tsx:12` 占位；`web/src/app/adapters/account-capability-ports.ts:244` `arkAssetsEnabled:false`；注册表 `ark-private-assets` gap B-06 `registry.ts:946-956` | `assets` 子包（privateasset）或新 `capability/arkasset`（待裁决） | B5 先裁归属，再建合同/表/上游适配/HTTP/前端端口 | P2 |
| GAP-02 | 渠道/逻辑模型聚合读面与上游拉取/测试（含服务商目录向导、线路模拟/报价） | gap 落档 `:24`；报告 `03-channels-models.md` | `channeladmin` 已建并有 admin 路由（`backend/capability/channeladmin/surface/http/handler.go:54-174`，含 export/import/upstream-fetch/upstream-import）；前端 `capabilities/channeladmin`，adapter `listChannels` 真实（`admin-capability-ports.ts:2004-2005`）；注册表 `channels/models/logical-models` 无 gap（`registry.ts:410-478`）。**2026-12-19 后已新建/变更，施工前复核**：服务商目录向导、线路模拟/报价、公共目录投影未在本轮实读命中。**2026-12-26 后置注记**：H-CHANNEL-22 已落（`3453fc265` 等）——`capability/providercatalog` 四端点（目录浏览 / 刷新 / Key 校验 / 一键安装）+ 三步向导在仓并挂载 `channels-workspace`；成本腿缺口另立专项 | channeladmin / logicalmodel / provider / protocol | B5 复核已闭环项；未闭环的模拟/报价另立合同 | P2 |
| GAP-03 | 支付管理写面/导出 | gap 落档 `:25`；债务 `docs/design/gen2/payment-admin-wiring-2026-12-18.md:251-259`（转引 gap 落档 `:135-143`） | `payment` 后端 admin 路由见 `backend/capability/payment/surface/http/handler.go:13-32`（订单/导出/对账/渠道/设置/商品）；前端 `capabilities/payment/ports.ts:33-132` 有端口；但 admin adapter 的 `axisPaymentOrder`/`axisPaymentChannel` **全部 fallback**（`admin-capability-ports.ts:2325-2350`），管理页仍不可用；`payment-products` gap B-06（`registry.ts:585-593`，无商品列表 GET） | payment / billing | B5 接通 adapter 与商品读面，复核 D-1~D-8 债务 | P1 |
| GAP-04 | identity 用户目录与登录日志 | gap 落档 `:26`；报告 `05-identity-access.md` | `/admin/users`（`backend/capability/identity/surface/http/admin.go:13-15`；`assembly/slice1.go:362-363`）；`/admin/audit`（`backend/capability/audit/surface/http/handler.go:29`；`assembly/slice1.go:282`）；前端 adapter `listUsers` 真实（`admin-capability-ports.ts:1574`）、`listLoginLogs` 真实（`:1899`）；注册表 `login-logs` 无 gap（`registry.ts:368-376`）。**2026-12-19 后已建/变更，施工前复核**用户详情、分组编辑、登录日志详情是否闭环 | identity / audit | B5 复核并补详情/分组编辑缺口 | P2 |
| GAP-05 | mail 后台配置/模板/订阅 | gap 落档 `:27`；报告 `06-mail.md` | 配置/测试/日志路由存在（`backend/capability/mail/surface/http/handler.go:66-74`）；前端 `capabilities/mail/ports.ts:18`；adapter `getEmailConfig` 真实（`admin-capability-ports.ts:1934`）、`listEmailLogs` 真实（`:1983`）；注册表 `email`/`email-logs` 无 gap（`registry.ts:910-922,378-394`）。模板/订阅未建（grep 仅见投递 DTO 的 `Template` 字段 `mail/api/contract.go:24`，无模板管理/订阅端点） | mail | B5 复核配置/日志；补模板/订阅或明确不迁 | P2 |
| GAP-06 | 站点外观/公告/Banner/欢迎页/灵感 | gap 落档 `:28`；报告 `07-site-appearance-announcements.md` | 外观经 policysettings（`registry.ts:836-846`；`policysettings/module.go:639`）；公告/Banner 能力包已建（`backend/capability/announcements/surface/http/handler.go:64-72`），adapter `listAnnouncements`/`listBannerAnnouncements` 真实（`admin-capability-ports.ts:2608-2613`），注册表无 gap（`registry.ts:1026-1069`）；欢迎页存在但内容占位（`web/src/features/creation/ui/welcome-page.tsx:17-23`），路由门禁 `creation-route.tsx:63-70`；灵感页缺失（仅开关 `registry.ts:134`、`public-settings-provider.tsx:51`）。**announcements 2026-12-19 后已建，施工前复核**素材选择器/分段样式等细项 | policysettings / announcements / creation（欢迎页内容）/ 新 inspiration 包 | B5 复核已闭环项；补 welcome 内容与 inspirations | P2 |
| GAP-07 | skills/plugins/pose-library/prompt-templates/agent memory | gap 落档 `:30`；报告 `09-skills-tools-extensions.md` | 无对应后端能力包（grep 仅见 `policysettings/policy/policy.go:53-54` 的插件中心开关；`backend/capability` 实读无 skills/tools/plugins/poselibrary/prompts/agentmemory）；注册表 17 个 gap 占位（`registry.ts:696-781,1071-1081`）；adapter 全 fallback（`admin-capability-ports.ts:2373-2384`） | skills / tools（目标清单见 `AGENTS.md:38`，尚未建目录）/ plugins / poselibrary / prompts / agentmemory | B5 按包逐个建合同/表/HTTP/前端端口 | P2 |
| GAP-08 | analytics/feedback/diagnostics | gap 落档 `:31`；报告 `10-analytics-logs-feedback.md` | 分析/调用日志由 channeladmin calllog 提供，adapter `getAnalyticsOverview`/`listAnalyticsLogs` 真实（`admin-capability-ports.ts:2693,2704`），注册表 `logs` 无 gap（`registry.ts:324-332`）；feedback 无后端（grep backend/capability 无 feedback），注册表 `feedbacks` gap B-06（`registry.ts:396-406`）；diagnostics 无后端 | channeladmin / 新 feedback / 新 diagnostics | B5 复核分析已闭环项；建 feedback/diagnostics 或明确不迁 | P2 |
| GAP-09 | 系统更新/系统性能/响应拦截/LibTV（第三方参数） | gap 落档 `:29`；报告 `08-policy-runtime-ops.md` | 响应拦截已由 policysettings 实现（`policy/policy.go:98-101`；`module.go:465-482`；注册表 `:959-969`）；system-update/system-performance 无后端，注册表 gap B-06（`registry.ts:995-1022`）；LibTV 无后端、无注册表项（grep 无 libtv） | infra / 新 systemupdate / 新 observability / 新 thirdparty（LibTV） | B5 建包或按「不复刻菜单」裁决不迁 | P2 |

### 4.2 新项目前端注册表现存 gap 占位

来源：`web/src/features/admin/model/configs/registry.ts`（17 个 gap 对象）；`registry.test.ts:137-160` 固定清单；`registry.test.ts:163-179` 固定 8 个 disabled 动作。

| 编号 | 注册表 id | gap | 注册表证据 | 新项目现状/说明 | 建议归属能力包 | 建议动作 | 优先级 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GAP-10 | `feedbacks` | B-06 | `registry.ts:396-406` | 无 feedback 后端；adapter fallback `admin-capability-ports.ts:1929` | 新 feedback | B5 建合同/表/HTTP/前端端口 | P2 |
| GAP-11 | `payment-products` | B-06 | `registry.ts:576-604` | **已接通（2026-12-23 第二轮）**：后端补 `GET /payment/admin/products`（分页/keyword/active，`backend/capability/payment/surface/http/handler.go`）；前端 `PaymentProductAdminPort.listProducts` + `payment-admin-ports.ts` 真调 + 商品目录列表/行内编辑/上下架 + 去 gap；列定义因 Product 无时间字段改为 price/stock/status | payment | 已闭环（写面保持可用） | 已关闭 |
| GAP-12 | `plugins` | B-05 | `registry.ts:696-704` | 无 plugins 后端；adapter fallback `:2373` | plugins（新包） | B5 裁决建包或删除占位 | P2 |
| GAP-13 | `pose-library` | B-06 | `registry.ts:719-727` | 无 pose library 后端；adapter fallback `:2380` | assets/pose（新包） | B5 建包或删除占位 | P2 |
| GAP-14 | `skills` | B-05 | `registry.ts:731-739` | 无 skills 能力包（`backend/capability` 无 skills；`AGENTS.md:38` 目标清单有 skills/tools）；adapter fallback `:2381` | skills/tools | B5 建包 | P2 |
| GAP-15 | `skill-edit` | B-05 | `registry.ts:743-755`（save/delete disabled） | 同 GAP-14；无后端 | skills | 随 GAP-14 | P2 |
| GAP-16 | `skill-curation` | B-05 | `registry.ts:759-767` | 同 GAP-14；adapter fallback `:2382` | skills | 随 GAP-14 | P2 |
| GAP-17 | `prompt-templates` | B-05 | `registry.ts:771-779` | 无 prompts 后端；adapter fallback `:2383` | prompts（新包） | B5 建包 | P2 |
| GAP-18 | `ecommerce-agent` | B-06 | `registry.ts:785-794`（save disabled） | 无 ecommerce admin 后端；adapter fallback `:2389` | ecommerce | B4 按「不复刻菜单」评估删除占位，不派 B5（退役口径待集成者确认） | P3 |
| GAP-19 | `ecommerce-library` | B-06 | `registry.ts:798-806` | 同上；adapter fallback `:2390` | ecommerce | 同上 | P3 |
| GAP-20 | `library-skills` | B-06 | `registry.ts:810-818` | 同上；adapter fallback `:2391` | ecommerce | 同上 | P3 |
| GAP-21 | `library-categories` | B-06 | `registry.ts:822-830` | 同上；adapter fallback `:2392` | ecommerce | 同上 | P3 |
| GAP-22 | `agent` | B-05 | `registry.ts:885-896`（save disabled）；`AGENT_FIELDS` `:142-149` | 无 agent 调度后端；`AGENT_FIELDS` 的 slotCount/residentEnabled/canvasLimit/dynamicSubagents/webSearch/defaultSkills 与老调度字段不一致 | agent / agentgateway（AgentScheduler 未建） | B5 先裁 AgentScheduler 归属，再建端口/页并核对字段 | P2 |
| GAP-23 | `ark-private-assets` | B-06 | `registry.ts:946-955`（save disabled） | 无 ark 后端；account 占位 `features/account/ui/panes/ark-assets-pane.tsx:12`；adapter `arkAssetsEnabled:false` `:244` | assets 子包或新 arkasset | B5 先裁归属 | P2 |
| GAP-24 | `system-update` | B-06 | `registry.ts:995-1007`（check/rollback disabled） | 无 system update 后端 | 新 systemupdate | B5 建包或明确不迁 | P2 |
| GAP-25 | `system-performance` | B-06 | `registry.ts:1011-1020`（clearCache disabled） | 无 system performance 后端 | 新 observability | B5 建包或明确不迁 | P2 |
| GAP-26 | `agent-lessons` | B-06 | `registry.ts:1071-1079` | 无 agent memory 后端；adapter fallback `:2384` | 新 agentmemory | B5 建包 | P2 |

### 4.3 老项目存在而新项目注册表缺失的管理设置面

| 编号 | 缺口 | 老项目证据 | 新项目现状（实读证据） | 建议归属能力包 | 建议动作 | 优先级 |
| --- | --- | --- | --- | --- | --- | --- |
| GAP-30 | `/admin/settings/third-party`（LibTV 参数配置） | 老页 `web/src/pages/admin/settings/libtv-settings-page.tsx:8,15`（`LibTVSettingsPage`，get/update/testAdminLibTV）；老路由 `web/src/router.tsx:46,316,319`（`/admin/settings/third-party`；`/admin/settings/libtv` 重定向）；老导航 `web/src/pages/admin/components/admin-shell.tsx:145` | 无 LibTV 后端/前端（grep `libtv` 无命中）；注册表无 `third-party` 项（ids 列表无） | 新 thirdparty（或 provider 第三方参数子包，待裁决） | B5 建合同/页；不在 B4 用空壳占位 | P2 |
| GAP-31 | Agent 调度设置（调度并发/驻留会话） | 老页 `web/src/pages/admin/settings/agent-settings-page.tsx:12-17`（dispatchConcurrency/maxResidentSessions/maxResidentPerUser/maxResidentPerCanvas）；老 API `web/src/services/api/admin-agent-settings.ts:12-23`（`/admin/settings/agent-scheduler`、`/status`）；老路由 `router.tsx:310`；老导航 `admin-shell.tsx:119` | 无 `agent-scheduler`/`AgentScheduler`（grep 无命中）；注册表 `agent` gap B-05（`registry.ts:885-896`），但 `AGENT_FIELDS`（`:142-149`）与老调度字段不一致；无端口/页面 | 未建 `AgentScheduler` 能力（可能归 agent/agentgateway，待裁决） | B5 先裁归属，建端口/页面，再核对 AGENT_FIELDS | P2 |
| GAP-32 | `storage-quota` 策略前端页 | 老页 `runtime-policy-settings-page.tsx:24-44`（容量字段）；`docs/design/gen2/storage-capacity-policy-2026-12-22.md:46`（前端策略页后续接） | 后端已有 `GET/PUT /storage-quota/admin/policy`、`POST /storage-quota/admin/policy/reset`（`backend/capability/storagequota/surface/http/handler.go:115-140,264,276,301`）、`PolicyAdmin`（`storagequota/api/contract.go:271-280`）、`PolicyStore`（`storagequota/api/deps.go:67-75`）；前端 `capabilities/storage-quota/ports.ts:56-68` 的 `StorageQuotaPolicyAdminPort`（getPolicy/savePolicy/resetPolicy，CAS）与 `features/admin/model/axes/storage-quota-policy.ts:25-32` 已落地；页面 `/admin/settings/storage-quota`（`registry.ts:934-942`、专用面板 `ui/storage-quota-policy-pane.tsx:29`、适配器 `app/adapters/admin-capability-ports.ts:2612-2652`）已接通 | storage-quota | **B2 已落地**（提交 `6bd04457c`；当前为专用面板 + 自带表单求值 `model/storage-quota-policy-form.ts:138`，字段级控件元数据仍需各包声明，属过渡态） | P1 |
| GAP-33 | `model-defaults` 管理员页 | 老项目默认模型散落（`docs/design/gen2/model-defaults-settings-2026-12-21.md:22-28`）；新设计 system/user 两级（同文 `:62-65`） | 后端 `/admin/model-defaults` GET/PUT（`backend/capability/logicalmodel/surface/http/handler.go:326,341`；挂载 `assembly/workbench.go:360-361`）；前端 `capabilities/logicalmodel/ports.ts:77-92` 只有用户 `/api/model-defaults`；注册表 grep `model-defaults` 为 0 | logicalmodel | B5 补管理员页/端口（system 级） | P2 |

### 4.4 老项目非 admin 功能面缺口

| 编号 | 缺口 | 老项目证据 | 新项目现状（实读证据） | 建议归属能力包 | 建议动作 | 优先级 |
| --- | --- | --- | --- | --- | --- | --- |
| GAP-40 | welcome 欢迎页内容/贡献者 | 老 `web/src/pages/welcome/index.tsx`、`contributors-card.tsx`、`story-reel.tsx`、`story.ts`（git ls-files）；gap 落档 `:28` | `web/src/features/creation/ui/welcome-page.tsx:17-23` 已有页面，路由 `creation-route.tsx:63-70` 已有 `RequireFeature feature="welcomeEnabled"`；页面注释自述「作品 / 贡献者占位」且「门禁合同（B-06）接入后由路由侧裁决可达性」（注释与现状不一致，需复核） | creation | B5 补贡献者/叙事内容与数据，或按「不复刻菜单」裁决删减 | P2 |
| GAP-41 | inspirations 灵感页 | 老 `web/src/pages/inspirations/index.tsx`、`inspiration-detail-modal.tsx`、`inspiration-editor-modal.tsx`（git ls-files）；gap 落档 `:28` | 无 `features/inspirations` 目录（`web/src/features` 实读无）；仅有开关 `inspirationSourcesVisible`（`registry.ts:134`；`public-settings-provider.tsx:51`；`capabilities/policysettings/contracts.ts:71`） | 新 inspiration capability/module（或 creation 子域，待裁决） | B5 先裁归属，再建合同/表/页面/端口 | P2 |

> 已裁定退役的 ecommerce/shortplay **不登记为缺口**；但注册表仍有 ecommerce gap 占位（GAP-18~21），由 B4 按「不复刻菜单」处理。

### 4.5 重复 route 核对

| 编号 | 核对项 | 实读结论 | 证据 | 标注 |
| --- | --- | --- | --- | --- |
| GAP-50 | `logs`/`overview`、`login-logs`/`email-logs`、`access`/`email`、`storage`/`storage-access`、`workbench-tools`/`pose-library` 是否共用 route | **未发现重复 route**：49 条配置对象 route 全部唯一；五对实际路径分别为 `/admin` vs `/admin/logs`、`/admin/login-logs` vs `/admin/email-logs`、`/admin/settings/access` vs `/admin/settings/email`、`/admin/settings/storage` vs `/admin/settings/storage-access`、`/admin/workbench-tools` vs `/admin/pose-library` | `registry.ts:315-332,368-394,708-729,899-944`；`registry.test.ts:8-10`（`routeTemplatesUnique`）；`route.ts:51-61`（顺序匹配、未命中 `matched=false`）；`registry.ts:7`（老地址重定向不迁） | **非缺陷**；无别名/重定向层；老项目 `/admin/settings/libtv` 重定向（`router.tsx:319`）未迁；若后续要保留老地址需显式声明，不在本裁定范围 |

### 4.6 B5 归属裁定（2026-12-23 集成者，按建议执行）

> 依据：本文件 §4.1–§4.4 与老仓只读复核（`F:/Trae projects/open-ai-canvas` HEAD `d2a9b092a`）。`agent` / `skills` 相关项已交外部协作者，不在本裁定内。

| 裁定 | 项 | 一句话理由 |
| --- | --- | --- |
| 已闭环 | `payment-products`（GAP-11） | 后端 `GET /payment/admin/products` + 前端端口/页/去 gap（提交 `b65c9eeb9`、`b928ba76b`） |
| 首批建包/复用 | `model-defaults`（GAP-33，复用 logicalmodel）→ `system-performance`（GAP-25，新建 `capability/observability`，只读快照）→ `feedbacks`（GAP-10，新建小包） | 后端读面已存在或零数据模型；`feedbacks` 已有账户侧死入口，闭环节省一次返工。**三项均已落地（2026-12-23 第三轮）**：model-defaults 前端页 `e22c381e0`、observability `934d8696f`、feedback `824507f41`（前端页未做）、assembly 挂载 `ca7307d56` |
| 单独立项 | `ark-private-assets`（GAP-23） | 4 表 + 26 端点 + 上游控制面/审核/计费冻结，塞进 assets 会污染其定位 |
| 复用（不建包） | welcome 内容/贡献者（GAP-40） | 老项目贡献者也是静态数据，creation 补内容即可，不该建表 |
| 不迁 | `plugins`（GAP-12） | 无插件运行时且归属已判给 skills 域；与外部协作者写域冲突 |
| 不迁 | `pose-library`（GAP-13） | 功能位已被 workbench 场景库占据，重复建=第二份目录 |
| 不迁 | `prompt-templates`（GAP-17） | 价值在 operation 目录与提示词编译器，随 agent/分镜立项 |
| 不迁 | `system-update`（GAP-24） | 属发布管线；当前部署 compose+nginx，移植即第二套部署事实源 |
| 不迁 | LibTV（GAP-30） | 唯一消费方是未迁的 canvas 项目导入；单建凭据页即空壳 |
| 不迁 | `inspirations`（GAP-41） | 迁的是运营流程（静态目录 + 译审 + 定时同步）；保留开关即可 |

不迁项仍需按「不复刻菜单」清理注册表占位与 `registry.test.ts` 固定清单（施工时同步 `bun run i18n:gen` 与 G43/G44）。**已落地（2026-12-23 第四轮，提交 `faaf00321`）**：`plugins` / `pose-library` / `prompt-templates` / `system-update` 四条占位与文案已删（LibTV / inspirations 本就无注册表条目），gap 由 12 降至 8；随后 `18c4dcace` 接通 feedback 与 system-performance 两页，gap 降至 6（余 agent/skills 4 条 + ark-private-assets + agent-lessons）。

## 5. 施工批次与写域

> 写域纪律：同一文件同一时间只能有一个 owner；共享文件（`AGENTS.md`、`docs/**`、`go.mod`、`cmd/server/**`、`assembly/**`、守卫脚本与白名单、根配置）只由集成者修改（`AGENTS.md:44`）。子 agent 完成后立即 `git commit`（`AGENTS.md:530`）。

| 批次 | 目标 | 前置决策 | 写域 | 验证命令 | 状态 |
| --- | --- | --- | --- | --- | --- |
| **B1** | 后端 policysettings 只读 key 目录端点（`GET /admin/settings/catalog`；精确路径优先 + 保留键 `catalog`；只返回 key/kind/default/prefix/owner?，不返回 value/凭证） | 裁定 5；`KeySpec` 增 `Owner` 元数据；目录不调用 `Values.Get` | `backend/capability/policysettings/**`（含测试；路由挂载如需改 `backend/assembly/**`，由集成者改） | `cd backend && go test ./capability/policysettings/... -count=1 && go test ./assembly/... -count=1 && go run ./scripts/arch --quiet`；若涉 SQL/迁移另跑 PG live | **已落地**（提交 `8ac0acefe`）：只读目录 DTO `KeyDescriptor`（`key/kind/prefix/builtin/default/owner`，永不返回 value/凭证；`api/keycatalog.go:11-28`）+ `KeySpec.Owner`（`api/contract.go:71-74`）+ `GET /admin/settings/catalog`（`surface/http/handler.go:24-28,114-119`）；真实 key catalog 优先（注册同名真实键 `catalog` 时该路径回落为普通键读写，`handler.go:99-109`）；挂载沿用 `assembly/slice1.go:307-308` 的 `/admin/settings` 前缀路由，未改 assembly |
| **B2** | 前端 storage-quota 策略端口 + 页面（策略读写/重置，CAS） | 裁定 3（`resourceUploadMB`/`generatedFileMB`/`dailyUploadMB`/`storedFileGB` 扩展进 storagequota policy）；裁定 4（包层端口+页面接线）；后端端点已存在（`storagequota/surface/http/handler.go:115-140`） | `web/src/capabilities/storage-quota/**`、`web/src/features/admin/**`、`web/src/app/adapters/**` | `cd web && bun run i18n:gen && bun run verify` | **已落地**（提交 `6bd04457c`）：端口合约 `StorageQuotaPolicyAdminPort`（`web/src/capabilities/storage-quota/ports.ts:56-68`，GET/PUT/reset + `expected_revision` CAS）与页面路由 `/admin/settings/storage-quota`（`web/src/features/admin/model/configs/registry.ts:934-942`）；当前为专用面板 `StorageQuotaPolicyPane`（`ui/storage-quota-policy-pane.tsx:29`）+ 自带表单求值（`model/storage-quota-policy-form.ts:138`），字段级控件元数据仍需各包声明，属过渡态；**B2 前端测试补齐**：提交 `cc5a2d050`（存储配额策略页测试，修复 StrictMode 加载与极小 GB 回读） |
| **B3** | 各能力包 `runtime_policy` 字段策略落地（按第 3 节 owner 映射逐包实现；先迁后删；assembly 接线由集成者统一改） | 裁定 3 映射表；各包自有 DTO/校验/默认；不建兼容层；policysettings 侧 `runtime_policy` 键/DTO/读取在全部 owner 迁移完成后由 policysettings owner/集成者删除 | 按包逐个派，每包一子 agent：`backend/capability/billing/**`、`mail/**`、`assets/**`、`identity/**`、`task/**`、`provider/**`、`storagequota/**`、`backend/modules/workbench/**`、`backend/modules/canvas/**` 等；`backend/assembly/**` 仅集成者改；`backend/capability/policysettings/**` 删键由集成者收口 | 每包：`cd backend && go test ./capability/<pkg>/... -count=1`（或 `./modules/<mod>/...`）；收口：`go test ./assembly/... -count=1 && go run ./scripts/arch --quiet`；若涉迁移另跑 PG live | **部分已落地（2026-12-23）**：task（提交 `c7f0cf703`：`task.policy` 键 + `policy` 不变量子包）、identity（提交 `bc5a02517` 内：`identity.policy` 键 + `policy` 子包；同提交混入前端 G43/G44）、assets（提交 `afacae859`：`assets.policy` 键 + `policy` 子包）三包已落地；B2 前端测试补齐（提交 `cc5a2d050`）；前端 E/F 守卫 G43/G44（提交 `bc5a02517`）。后端守卫 A/B/C 已落地（提交 `c26d158fa`，见 §5.2）；**assembly 接线已落地（提交 `045ad4591`）**：组合根注册 `task.policy` / `identity.policy` / `assets.policy` 三条 json KeySpec（`backend/assembly/policy_document_adapter.go:23-29`），`taskPolicyStore`/`identityPolicyStore`/`assetsPolicyStore` 注入 task/identity/assets（`backend/assembly/workbench.go:256`、`backend/assembly/slice1.go:699,777`），worker 并发与按任务类型执行超时改读 task 策略（`backend/assembly/workbench_worker.go:72-73,104-116,227-239,280-286`），`backend/assembly/s2_settings.go:18-39` 移除旧键 KeySpec；assets 签名 TTL 与回收站回收、task `active_task_limit`、identity 两项频控已在 2026-12-23 第二轮接上生产调用点（见 §5.1）；旧键常量与 `runtime_policy` 已由 `7ce653664` 清理，守卫 legacy 清单同步收缩 |
| **B4** | 前端 admin 按能力包重整：删 `RUNTIME_POLICY_MAPPER`/`mapperFor` 与 `runtime_policy` 页/键；按能力包分组「资源与策略」；gap 占位页按「不复刻菜单」接通对应能力包策略或删除 | 裁定 4；B3 各包策略合同；B1 目录元数据；`AGENTS.md:26` | `web/src/capabilities/**`、`web/src/features/admin/**`、`web/src/app/adapters/**`、`web/src/app/routes/**`（若需路由调整） | `cd web && bun run i18n:gen && bun run verify` | **已落地（提交 `a0bc94c7a`）**：删 `runtime-policy` 页与 `RUNTIME_POLICY_MAPPER`/`mapperFor` 的 `runtime_policy` 分支、4 个已退役 ecommerce 占位与空 E 组；G44 legacy 收缩（`ADMIN_POLICY_ENTRY_LEGACY` 已空，`ADMIN_POLICY_MAPPER_LEGACY` 余 5 key）；`web/src` 已无 `runtime_policy` 残留；`bun run i18n:gen && bun run verify` 退出 0、`bun test scripts/guard.test.ts` 44 pass（详见 §5.3） |
| **B5** | 缺口补齐批次（按第 4 节表逐包派；含 ARK、payment、mail 模板/订阅、skills/plugins/pose/prompts/agent memory、analytics/feedback/diagnostics、system-update/performance/LibTV、third-party、AgentScheduler、model-defaults、inspirations 等） | 第 4 节缺口表；施工前复核 2026-12-19 后新建包（announcements/channeladmin/payment/protocol/storagequota/agentgateway 等）是否已闭环；每项先裁归属 | 按包逐个派：各 `backend/capability/<pkg>/**` / `backend/modules/<mod>/**` + 对应前端 `web/src/capabilities/<pkg>/**`、`web/src/features/**`、`web/src/app/adapters/**`；共享文件仅集成者改 | 后端按包 `go test ./capability/<pkg>/...`（或 `./modules/<mod>/...`）；前端 `cd web && bun run i18n:gen && bun run verify`；涉迁移另跑 PG live | **待开始** |
| **B6** | 文档口径回写（G12 自检落库口径、G14 文档债；目录跨端声明补登 `declaration-ledger.md` §2） | B1~B5 结果；`declaration-ledger.md:12-21` 三件套；G12/G14 编号出处待集成者确认（本仓 `docs/design/gen2/` 实读未见该两项定义） | `docs/design/gen2/**`（文档 owner/集成者；本批子 agent 不写） | 文档事实核对（`git diff --check`；逐条 `文件:行` 复核）；无需代码测试 | **已落地（提交 `88b0025eb` 及本条同批）**：B4/三包策略端点/provider 策略/assembly 收口回填至 §5.3 与 §8；OD-13 的 B4 状态与关联提交已回填；`declaration-ledger.md` §2 补登「管理员设置目录与能力包策略键」行并扩 DEBT-DECL-01 影响路径；`web/DEPENDENCIES.md:142` 过时措辞已订正；G12/G14 无出处，按「无出处不进入验收」删除该要求（见 §6、§7） |

### 5.1 B3 落地行为变更与缺口 / 待接清单（2026-12-23 实读）

**行为变更登记**（identity，提交 `bc5a02517` 内）：

- 登录尝试窗口 15m → 10m：`backend/capability/identity/module.go:56` 的 `loginAttemptWindow = 10 * time.Minute`（父提交 `bc5a02517^` 为 `15 * time.Minute`），对齐 `login_account_per_ten_minutes` 语义；登录处按 `limits.LoginAccountPerTenMinutes` 取值（`module.go:494-500`）。
- 注册预算默认常量 10 → 30：原 `registerAttemptLimit int64 = 10` 删除，改由 `api.DefaultRegisterPerHour = 30`（`backend/capability/identity/api/policy.go:19`）提供；注册处按 `limits.RegisterPerHour` 取值（`module.go:337-343`）。
- `email_code_per_hour` / `login_ip_per_ten_minutes` 暂未在 identity 内执行（当前仅 `RegisterPerHour` 与 `LoginAccountPerTenMinutes` 有读取点，见 `module.go:337-343`、`:494-500`），待 HTTP 面 / 中间件接线。
- `register_per_hour` 当前语义为 **per 提交标识**（邮箱，缺省用户名；`module.go:330-341`）而非 per IP。

**assembly 接线落地（提交 `045ad4591`，2026-12-23 实读）**：

- 组合根注册：`capabilityPolicySettingSpecs()`（`backend/assembly/policy_document_adapter.go:23-29`）注册 `task.policy` / `identity.policy` / `assets.policy` 三条 `Kind: "json"` KeySpec（无 `Default`，默认值/归一化/范围校验留在各能力包 `policy` 子包），经 `backend/assembly/slice1.go:568` 注入 `policysettings.Deps.Keys`。
- 持久化适配器：`policyDocumentSettings` 窄接口（`Get`/`Set`，`policy_document_adapter.go:34-39`）由 `*policysettings.Module` 满足；`taskPolicyStore`（`:76`）、`identityPolicyStore`（`:101`）、`assetsPolicyStore`（`:126`）为薄 JSON + revision CAS 适配器（`loadPolicyDocument` `:44-57`、`savePolicyDocument` `:61-71`）。
- 注入点：task `Deps.Policy: &taskPolicyStore{policy: slice1.Policy}`（`backend/assembly/workbench.go:256`）；identity `Deps.RatePolicy: &identityPolicyStore{policy: policy}`（`backend/assembly/slice1.go:699`）；assets `Deps.Policy: &assetsPolicyStore{policy: policy}`（`backend/assembly/slice1.go:777`；`backend/capability/assets/module.go:97` 构造 `policy.New`，读写面 `GetPolicy`/`SavePolicy`/`ResetPolicy` 在 `assets/module.go:1257-1270`）。
- task 消费切换：`backend/assembly/s2_settings.go` 移除 `KeyTaskExecutionTimeoutSeconds` / `KeyTaskMaxConcurrency` 的 KeySpec 与 `validateIntAtLeast`（现 `s2SettingSpecs` `:18-39` 仅剩 workbench 图片/视频开关与 drama 开关；`validateIntBetween` `:41-52` 保留给 affiliate）；`backend/assembly/workbench_worker.go` 移除 `WorkerRuntime.policy`、`workerPolicy` 接口、`defaultTaskExecutionTimeout`（30s 兜底）与 `policysettingsapi` import；`taskRuntime` 增 `WorkerConcurrency` / `ExecutionTimeout`（`:72-73`），并发读 `r.tasks.WorkerConcurrency(ctx)`（`concurrencyLimit` `:227-239`），执行超时按任务类型读 `r.tasks.ExecutionTimeout(ctx, taskType)`（`taskExecutionTimeout` `:104-116`）；`backend/assembly/platform.go:249` 的 `newConsumerWorker` 同步去掉 `policy` 字段透传。
- 行为变更（`RunOnce`）：执行超时改在 claim/fence/renew/cancel 之后按 `rule.TaskType` 读取（`workbench_worker.go:280-286`）；超时策略不可用（或非正）时不再于 claim 前返回错误，而是 `return true, r.fail(ctx, lease, "task execution timeout policy is unavailable")` 结束该已 claim 任务（`r.fail` `:833-838`，经 `FailClaimed` 记为 `failed`）。并发上限不可用仍在 claim 前返回错误（`:250-252`）。
- 测试同步：`backend/assembly` 的 `s2_settings_test.go`、`workbench_worker_test.go`、`workbench_e2e_test.go`、`canvas_submit_flow_test.go`、`platform_agent_worker_live_test.go`、`platform_agent_worker_v2_live_test.go`、`platform_m1_flow_test.go` 随提交同步调整。

**仍未接执行点 / 未切换运行时消费**：

- **assets（2026-12-23 第二轮已接）**：`SignedURLTTL` 常量删除，`ResolveURL` 按 `access_url_ttl_seconds`、新增 `ResolveProviderURL` 按 `provider_access_url_ttl_seconds`（`backend/capability/assets/{facade,module}.go`、`access/access.go`）；签名窗口仍 `ttl/4`；策略读失败回落 `api.Default*`（4h）。装配侧 `backend/assembly/workbench_worker.go:407`（任务输入引用）与 `backend/assembly/agent_billing.go:568`（model-step 素材）改调 `ResolveProviderURL`。回收站：`Module.ReclaimTrash` + `store.ListReclaimCandidates` 按 `delete_sealed_at <= now-retention` 回收，显式 0 跳过、nil/负数按 30，已注册 `assets_reclaim_trash` 维护任务（`backend/assembly/maintenance.go`，1h/5m/租约 6m），失败条目转既有 `failed` deletion job 由 `assets_retry_deletions` 重试。
  **仍未接（infra 驱动层）**：`http.Client{}` 未设超时（`backend/cmd/server/infra/aliyun.go:67`、`qiniu.go:215`、`tencent.go:70`）未消费 `transfer_timeout_seconds`；64KB 错误体上限（`aliyun.go:30`、`qiniu.go:31`）未消费 `error_body_kb`；`s3.go` 的 `DefaultS3MaxBufferedUploadSize` 未消费 `non_seekable_buffer_mb`；`qiniu.go:39` 的 `qiniuDefaultPresignTTL` 为无引用死常量。
- **task（2026-12-23 第二轮已接）**：`intake.Submit` 在幂等 replay 之后、计费之前执行 `active_task_limit`（`backend/capability/task/intake/intake.go`），计数口径 `user_id + status ∈ (queued,running) + billing_kind <> 'none'`（排除控制租约，对齐老项目「Agent 自身不占额度」）；超限返回 `api.ErrActiveTaskLimitExceeded` → task HTTP 409 `task.active_task_limit_exceeded`（`surface/http/handler.go`），canvas 提交与 workbench 适配层映射为 409 conflict。已知差异：计数与提交不同事务（TOCTOU），并发极限下可能多放行 1 个。
- **identity（2026-12-23 第二轮已接）**：`email_code_per_hour` 在 `RequestCode`/`RequestAccountCode` 生效（`email_code:<peerIP>`，1h，全 purpose 共桶），`login_ip_per_ten_minutes` 在 `Login`/`LoginWithCode` 生效（`login_ip:<peerIP>`，10m）；api 签名增加 `RequestFingerprint`，HTTP surface 传真实 `RemoteAddr`。**风险**：`peerIP` 只取 `RemoteAddr`，反代部署下全站共享出口 IP 预算（默认 60 发码/h、50 登录/10m），需另裁受信代理头解析。`register_per_hour` 语义仍为 per 提交标识（未改）。
- **已清理（policysettings owner / 集成者，2026-12-23）**：旧 task 键常量 `KeyTaskExecutionTimeoutSeconds` / `KeyTaskMaxConcurrency` 与 `runtime_policy` 聚合键（键/类型/视图/默认/校验/解码）已在提交 `7ce653664` 删除，`runtime-policy-allowlist.txt` 归零、两份 legacy 台账同步收缩；`storage.quota_policy` 同形 DTO 已在 `bbebd9324` 删除，真源归 storagequota。policysettings 生产代码现零引用 `RuntimePolicy` / `Quota` / `quota_policy`。

### 5.2 后端守卫 A/B/C 落地登记（2026-12-23 实读）

提交 `c26d158fa`（`feat(arch): 守卫 - policysettings 消费方契约冻结/策略键单一真源/runtime_policy 冻结三条 hard 规则`）落地三条 **hard** 规则，均以「存量冻结台账 + 增量即红」形态存在；该提交只含 6 个 `backend/scripts/arch/**` 文件，**未混入并行暂存文件**。规则 id 与判据唯一真源仍是 `backend/scripts/arch/rule.go:59` 的 `rules()`（三条登记在 `rule.go:79-81`）。

| 规则 id | 一行语义 | 性质 | 判定面 | 冻结台账 | 实现 / 夹具 |
| --- | --- | --- | --- | --- | --- |
| `G5-PS-API-FREEZE` | `capability/policysettings/api` 只允许导出通用 KV / 持久化端口 / key 目录词汇（`g5_policysettings.go:46-60`）；其它导出类型/常量须在台账登记，与其它 `capability/*/api`、`modules/*/api` 同名导出类型直接红并点名冲突包（`:145-147`） | hard · 存量冻结 | `capability/policysettings/api` 导出面 | `backend/scripts/arch/policysettings-consumer-legacy.txt`（`type` / `const` 逐条注 owner / batch） | `g5_policysettings.go:126`（`g5PSAPIFreeze`）；夹具 `g5_subpackage_props_test.go:160` |
| `G5-PS-KEY-SOURCE` | `assembly/**` 每个 `KeySpec{Key: ...}` 的 key 必须解析为某 `capability/*/api` 或 `modules/*/api` 中唯一一个导出的 `Key*` / `SettingKey*` 常量；policysettings 外来内置键、存量自定义 key、`assembly` 的 `storage.system` / `storage.setting.*` 字面量只允许台账存量；capability/modules 生产代码禁裸字符串读写已知策略 key | hard · 存量冻结 | `assembly/**` 的 `KeySpec`、policysettings `builtinKeySpecs`、`capability/**` / `modules/**` 生产代码 | `backend/scripts/arch/policysettings-key-legacy.txt`（`builtin` / `custom` / `literal`） | `g5_policysettings.go:243`（`g5PSKeySource`，字面量扫描 `:578` / `:612`）；夹具 `g5_subpackage_props_test.go:192` |
| `G5-PS-RUNTIME-FREEZE` | 非 `scripts/` 包的生产 `.go`（测试文件不在扫描面）出现含 `RuntimePolicy` 的标识符或含 `runtime_policy` 的字符串字面量即红，除非文件已登记 allowlist——`runtime_policy` 退场中不得增长引用 | hard · 存量冻结（退场中） | `capability/**`、`modules/**`、`assembly/**` 等非 `scripts/` 包的生产文件 | `backend/scripts/arch/runtime-policy-allowlist.txt`（**2026-12-23 起为空**：`7ce653664` 删除 policysettings 侧全部引用、`47093e4ae` 删除 `assembly/workbench.go`；保留文件与头注释，新增即红） | `g5_policysettings.go:646`（`g5PSRuntimeFreeze`）；夹具 `g5_subpackage_props_test.go:228` |

- **不重复设规则**：policysettings 跨能力 import 已由 G2 覆盖（跨域只允许 → 对方 `api/`，`backend/scripts/arch/g2_import_graph.go:139-145`，注册表条目 `rule.go:62`）；上述三条只冻结导出契约、策略 key 来源与 `runtime_policy` 引用，不另立 import 规则。
- **元测试**：三条规则登记在 `backend/scripts/arch/g5_subpackage_props_test.go:258-266` 的 `newHardRuleFixtures`，由 `:272` 的 `TestHardRules_EveryHardRuleHasFixture` 强制「写错即红、删掉即绿」。

### 5.3 管理员策略端点、provider 策略与 assembly 收口（2026-12-23 实读）

**四包策略键与端点现状**（行号以提交 `47093e4ae` 实读为准）：

| 键 | Owner | 能力包端点 | 错误映射 | assembly 注入 / 挂载 |
| --- | --- | --- | --- | --- |
| `task.policy` | task | `GET/PUT /admin/policy`、`POST /admin/policy/reset`（`backend/capability/task/surface/http/handler.go:50-51`，handler 内精确匹配） | 400 `task.invalid_policy` / 409 `task.revision_conflict` / 503 `task.unavailable`（nil 端口） | `taskhttp.Deps.Policy = taskModule`（`backend/assembly/workbench.go:331-338`）；两条精确路由挂载（`workbench.go:361-366`） |
| `identity.policy` | identity | `GET/PUT /identity/admin/policy`、`POST /identity/admin/policy/reset`（`backend/capability/identity/surface/http/admin_policy.go:19`；刻意放 `/identity/` 前缀，避免被 `/admin/users/{id}` 当作账号 id 吞噬） | 401 未登录 / 403 非管理员 / 400 `identity.invalid` / 409：单测为 `identity.conflict`，真实装配透传 `policysettings.conflict`（见下条） | `identitysurface.Deps.Policy = module`（`backend/assembly/slice1.go:723-726`，必填）；`/identity/` 前缀已挂载（`slice1.go:358`） |
| `assets.policy` | assets | `GET/PUT /assets/admin/policy`、`POST /assets/admin/policy/reset`（`backend/capability/assets/surface/http/handler.go:343-348`） | 400 `assets.invalid_policy` / 409 `assets.revision_conflict` / 503 `assets.unavailable`（nil 端口） | `assetssurface.Deps.Policy = module`（`backend/assembly/slice1.go:785-797`）；`/assets/admin/` 前缀已挂载（`slice1.go:470`） |
| `provider.policy` | provider | 无 HTTP 端点 | — | `providerapi.KeyProviderPolicy` 注册为 `Kind: "json"` KeySpec（`backend/assembly/policy_document_adapter.go:30`）；`providerPolicyStore` 注入 `provider.Deps.Policy`（`workbench.go:211-226`） |

- **provider 策略语义**（提交 `7febabf14`）：`provider.policy` 单 JSON 文档承载 `upstream_request_timeout_seconds`（默认 300、区间 `[10,600]`，`backend/capability/provider/api/policy.go:11-21`）；`Module.UpstreamRequestTimeout` 对 nil store / 读失败 / 越界一律 fail-closed 到 300s（`provider/module.go:177-186`）。assembly 不再读 `runtime_policy.request.upstream_request_timeout_seconds`，`providerRequestTimeout` 闭包改为逐次 `Execute` 调 `providerModule.UpstreamRequestTimeout(context.Background())`（`workbench.go:211-222`）。
- **assembly 收口**（提交 `47093e4ae`）：补齐 identity / assets / task 三处 `Policy` 注入与 task 两条 `/admin/policy*` 路由；`providerPolicySettingSpecs` 增 `provider` 一条；`backend/scripts/arch/runtime-policy-allowlist.txt` 删除 `assembly/workbench.go`。收口后 `go test ./assembly/... -count=1` 全绿、`go run ./scripts/arch --quiet` 0 findings。此前 `c32f24406` 使 `identity/http.Deps.Policy` 必填而 assembly 未注入，曾导致 `assembly.identity.surface: identity/http: Deps.Policy is required for the admin policy endpoints` 装配期红灯。
- **identity CAS 冲突口径**：真实装配下 `identityPolicyStore` 透传 `policysettings.ErrRevisionConflict`，经 `writeClassified` 兜底为 409 `policysettings.conflict`（与 storagequota 现有行为一致），非 `identity.conflict` 字面量。
- **B4 前端退场**（提交 `a0bc94c7a`）：删除 `runtime-policy` 页、`RUNTIME_POLICY_MAPPER` 与 `mapperFor` 的 `runtime_policy` 分支、4 个已退役 ecommerce 占位与空 E 组；`web/scripts/guard.mjs` 的 `ADMIN_POLICY_ENTRY_LEGACY` 已为 `new Set()`。**2026-12-23 第二轮**：`ADMIN_POLICY_MAPPER_LEGACY` 亦清空——5 个 key（`storage.system`、`allow_user_s3`、`auto_refund_enabled`、`response_interception`、`site_appearance`）的形状元数据下沉到 `web/src/capabilities/policysettings/policy.ts` 与 `web/src/capabilities/billing/policy.ts`，`mapperFor` 与 5 个 mapper 常量整体删除，adapter 改走 `POLICY_SHAPE_BY_SCOPE` 查表；G44 判据未放宽（仍在 `guard.mjs:1560-1583` 拦 `function mapperFor` 内的 key 分支），夹具改为「legacy key 分支也判红」。
- **policysettings 退场收口**（提交 `7ce653664`）：删除 `KeyRuntimePolicy` / `RuntimePolicy` / `RuntimePolicyView` 与两个旧 task 键常量（`KeyTaskMaxConcurrency`、`KeyTaskExecutionTimeoutSeconds`）及其默认/归一化/校验/解码与测试；`backend/scripts/arch/runtime-policy-allowlist.txt` 归零（保留文件与头注释），两份 legacy 台账同步收缩。
- **`storage.quota_policy` 同形 DTO 退场**（提交 `bbebd9324`）：storagequota 自持键常量 `storagequotaapi.KeyStorageQuotaPolicy`；assembly 以通用 `{Key, Kind: "json", Owner: "storagequota"}` KeySpec + `storageQuotaPolicyStore`（`policy_document_adapter.go`）取代原 DTO 映射，删除 `assembly/quota_policy_adapter.go` 及其测试；policysettings 删除 `StorageQuotaPolicy`/`QuotaPlanCapacity`/`QuotaUserOverride`、三个 typed 方法与第二套默认/校验，`G5-PS-API-FREEZE`/`G5-PS-KEY-SOURCE` 台账相应收缩。
- **前端 task 策略页**（提交 `81e8069ca`）：`web/src/capabilities/task/policy.ts` 声明 `TASK_POLICY_FIELDS` 元数据（key/wire/区间/默认），`features/admin` 的轴、hook、表单、面板与 registry 条目（kind `task-policy`）全部由其派生，`mapperFor` 零改动（无新增 G44 key）；端口面 22 轴 / 128 方法；i18n 3376 → 3408 keys。`identity.policy` 页与 `assets.policy` 页为后续同构施工。
- **前端 identity 策略页**（提交 `64d7aefcc`）：与 task 页同构，`web/src/capabilities/identity/policy.ts` 声明四个频控字段元数据（`register_per_hour` 30、`email_code_per_hour` 60、`login_ip_per_ten_minutes` 50、`login_account_per_ten_minutes` 10，区间 1..999999）；`mapperFor` 零改动；端口面 23 轴 / 131 方法；i18n 3408 → 3437 keys。
- **前端 assets 策略页**（提交 `c06daab68`）：`web/src/capabilities/assets/policy.ts` 声明六个存储策略字段（`transfer_timeout_seconds` 120/[10,3600]、`access_url_ttl_seconds` 14400/[60,86400]、`provider_access_url_ttl_seconds` 14400/[300,86400]、`non_seekable_buffer_mb` 64/[1,999]、`error_body_kb` 1/[1,1024]、`recycle_bin_retention_days` 30/[0,365] 且可空——留空下发 `null`（等价省略、后端按默认 30），显式 `0` 保留为「永不清理」）；`assets.invalid_policy` → invalid、`assets.revision_conflict` → conflict；`mapperFor` 零改动；端口面 24 轴 / 134 方法；i18n 3437 → 3470 keys。
- **前端测试去竞态**（提交 `cf26062f4`）：`web/src/features/drama/hooks/use-drama-studio.test.tsx` 的固定 `sleep(20)` 改为等待派生门（`studio.confirm`/`advance` 就绪），消除全量并发下既有 flake。

---

## 6. 验证 / 结项条件

**全局命令**：

- 后端：`cd backend && go test ./...`；架构守卫 `go run ./scripts/arch`（收口以 `go run ./scripts/arch --quiet` 0 findings 为准，见 `AGENTS.md:269`）。
- 前端：`cd web && bun run i18n:gen && bun run verify`（`verify` 依次执行 `i18n:check` / `typecheck` / `test` / `build` / `guard` / `size`，见 `web/package.json:16`）。
- SQL/迁移改动：必须补 PG live 验证（设置 `BASHART_TEST_PG_DSN` 并运行对应 `pg_live` 用例；现状债务见 `docs/build/2026-12-19-admin-settings-gap-landing.md:237`）。
- 本批文档自身：只需事实核对（逐条 `文件:行` 实读），不跑代码测试。

**各批验收标准**：

| 批次 | 验收标准 |
| --- | --- |
| B1 | 目录端点只返回元数据（无 `value`、无 storage 凭证）；`catalog` 路径冲突规则有测试；`go test ./capability/policysettings/...` 与 `go test ./assembly/...` 通过；`go run ./scripts/arch --quiet` 0 findings；若涉 SQL/迁移则 PG live 通过 |
| B2 | storage-quota policy 端口（GET/PUT/reset，CAS）与页面接通；`bun run i18n:gen && bun run verify` 通过；不伪造成功/不重写后端规则 |
| B3 | 第 3 节每个 owner 字段在对应包落地（含 DTO/校验/默认/消费）；`runtime_policy` 在全部 owner 迁移后删除，无兼容层/双读/过渡开关；各包窄测 + `go test ./assembly/...` + `go run ./scripts/arch --quiet` 通过；迁移改动 PG live 通过 |
| B4 | 前端三层落地：字段元数据回包层；`RUNTIME_POLICY_MAPPER`/`mapperFor` 删除；`runtime_policy` 页/键删除；gap 占位页接通或删除；`bun run i18n:gen && bun run verify` 通过 |
| B5 | 第 4 节每个缺口按优先级闭环或有明确「不迁/删除」裁定；对应包窄测与前端 verify 通过；迁移改动 PG live 通过 |
| B6 | 文档口径回写完成；`declaration-ledger.md` 补登「管理员设置目录与能力包策略键」跨端声明行（2026-12-23 已补，含 DEBT-DECL-01 同因标注）；**G12/G14 口径裁定（2026-12-23 集成者）**：本仓 `docs/design/gen2/`、`docs/build/`、根 `AGENTS.md` 实读均无该两项编号定义，按「无出处即删除」处理，不再作为 B6 验收项；逐条证据可回溯 |

## 7. 未核实 / 待复核事项

- **老页字段计数**：老页渲染 51 字段、结构体 52 字段（含未上页的 `agentMaxSessions`），差异已在第 3 节标明；若以老页为唯一口径，需确认 `agentMaxSessions` 的删除是否只删结构体字段。
- **2026-12-19 后新建包是否闭环**：announcements、channeladmin、payment、protocol、storagequota、agentgateway、mail、logicalmodel、identity、audit 等在本轮只做基线实读，B5 施工前必须按最新代码复核。
- **`G12 自检落库口径` / `G14 文档债`**：**已裁定（2026-12-23）**——本仓 `docs/design/gen2/` 与 `docs/build/` 实读未见该两项编号定义（grep `G12`/`G14` 仅命中前端守卫的色值字面量/主题单一实现），亦无 AGENTS 口径出处；按「无出处的口径不进入验收」删除该要求，B6 验收只保留「文档事实回写 + 声明台账补登 + 逐条证据可回溯」。
- **`apiCallLogCount` owner**：用户口径记作「workbench 日志」，新项目调用日志在 `backend/capability/channeladmin/calllog/calllog.go`、管理路由 `/admin/api-logs`（`assembly/workbench.go:343`）；B3 需确认归 channeladmin 还是 workbench。
- **`structuredDataMB` / `taskDataGB`**：是跨对象聚合配额，新项目未建聚合账本；B3 需裁决拆给 canvas/assets/task 的方式，避免再造第二份聚合配额。
- **`upstream_request_timeout_seconds`**：新项目自有字段，不在老 52 字段内；B3 需确保随 `runtime_policy` 退场迁到 provider 出站策略。
- **`allow_user_s3` 消费**：assets 侧 `backend/capability/assets/oss/oss.go:4` 提及 gate，但前端与消费链未在本轮完整核对；B5 复核后再决定是否保留键与页面。
- **payment 前端 adapter（已复核，2026-12-23 第二轮）**：`GAP-11` 已闭环——后端读面与前端端口/页/registry 全接通；`admin-capability-ports.ts` 的 payment 轴本就转发注入端口，真实接线点在 `payment-admin-ports.ts`。
- **welcome 注释与现状不一致**：`welcome-page.tsx:21` 自述门禁 B-06 待接，但 `creation-route.tsx:63-70` 已有 `RequireFeature feature="welcomeEnabled"`；B5 复核后订正。
- **重复 route 疑点**：已实读确认 49 条 route 无重复、无别名/重定向层；如后续要保留老地址（如 `/admin/settings/libtv`），需另行显式声明。
- **`storage.system`/`storage.setting.*` 交接**：DTO/校验/自检结论从 policysettings 迁 assets/infra 时，需与 assets 既有 `/assets/admin/storage/test`（`assets/surface/http/handler.go:327`）合并口径，避免两套自检。

### 7.1 第四轮产生的待裁定（2026-12-23 晚，旧站对照所得）

> 证据来源：只读老仓 `F:/Trae projects/open-ai-canvas` + 本仓实读（旧站 dev `http://127.0.0.1:3000/admin/` 的 `/api/admin/users` 返回 401，无凭据未登录，页面级渲染未证实）。

| 事项 | 现状 | 需要裁定什么 |
| --- | --- | --- |
| workbench-tools 写面 | 后端 `modules/workbench/surface/http/handler.go:69-74` 已有 POST/PUT/DELETE，前端包层 `web/src/capabilities/workbench/{ports,adapter}.ts` 已有写方法，但注册表条目零 actions（只读） | **暂缓（2026-12-23 用户裁定）**：workbench 待产品形态重设计后再开发；写面随挂起，本批不派工（见总裁定表 §3 排除项） |
| feedback 处置能力 | 新契约仅 `status/kind` 过滤 + `status/admin_note` 写；老站有归档 / 删除 / 答复 / 关键字 | **后端已落盘·已提交（波次 1）**：按缩减口径落地（`reply`/`replied_at` 用户可见、`q` 关键字、`DELETE /admin/feedback/{id}` → 204、00083 `contact` 列；归档由 `closed` 状态承担，不做独立归档）；前端波次 2 施工中（日志与反馈面） |
| system-performance 缓存清理 | 老站 `POST /admin/system-performance/cache/clear`；本仓 observability 刻意只读 | **裁定不迁（2026-12-24）**：observability 只读；本仓无可清理运行时缓存层，补端点属假动作；不增写端点与审计 |
| `provider.policy` 管理面 | 键与 assembly 适配器已存在，**无 HTTP 端点、无页面** | **已落（2026-12-23 提交 `c065db27f`）**：`GET/PUT /provider/admin/policy` + `POST /provider/admin/policy/reset`，挂载 `backend/assembly/workbench.go` |
| `appearance.logoFrameEnabled` | 老站独立开关；本仓无字段、无 GAP 登记（`brandSlug` 已判零消费删除） | **裁定不迁（2026-12-24）**：全仓 `web/src` 无 `logoFrameEnabled` / `brand-logo-frame` / `data-logo-frame-enabled` 渲染点，零消费删除；与 `brandSlug` 同族 |
| 细节体验债 | 登录日志详情抽屉、服务商目录向导、响应拦截规则编辑器（老站行内表格+本地预览，本仓 JSON 文本） | 分项状态（2026-12-24 二次回填，总裁定表 §2.5 / §2.9 / §5）：登录日志详情抽屉 **已裁定 A 纯前端**（L4，后端字段已含，波次 2 日志与反馈面施工中）；服务商目录向导 **移交 channel 专项**（R4/B，新建 `capability/providercatalog` + 前端三步向导，随专项会话落地；**2026-12-26 后置注记**：H-CHANNEL-22 已落，四端点 + 三步向导在仓并挂载 `channels-workspace`，成本腿缺口另立专项）；响应拦截编辑器 **已还债**（`e20245b40`），A8 规则上下移 / 重复 contains 告警 / replace 多行随波次 2 站点设置面施工中 |

**2026-12-23 晚更新（用户裁定 + 第五轮落地）**：①**workbench** 与 **drama** / **ecommerce** 一并由用户裁定「暂缓，待产品形态重设计后再开发」，本轮不派工（workbench-tools 写面随该裁定挂起）；②**feedback 处置**按「缩减口径 + 答复 / 关键字 / 删除」落地（提交 `7c2f7592f`：`reply` / `replied_at` 用户可见、`q` 关键字、`DELETE /admin/feedback/{id}` → 204；归档仍由 `closed` 状态承担，不做独立归档）；③**provider 策略管理面**已提供（提交 `c065db27f`：`GET/PUT /provider/admin/policy` + `POST /provider/admin/policy/reset`，挂载于 `backend/assembly/workbench.go`）；④**响应拦截编辑器**已还债（提交 `e20245b40`：规则表 + 本地预览 + CAS 冲突提示）；⑤CI 触发点已接（提交 `255ea65e4`：`.github/workflows/guards.yml` 跑 `arch --quiet` / `arch --decl` / `bun run verify`）。**2026-12-24 二次回填状态**：~~性能缓存清理写面~~（**已裁定不迁**：R1/A0）、~~`appearance.logoFrameEnabled`~~（**已裁定不迁**：R2/A0）；登录日志详情抽屉（**已裁定 R3=A 纯前端抽屉**，L4 单行抽屉 + 写线补 `Entry.Reason`、L5 用户快照 `00084_audit.sql` 后端已随波次 1 提交，抽屉随波次 2 日志与反馈面施工中）；服务商目录向导（R4 迁 B，**移交 channel 专项**会话：`capability/providercatalog` + 三步向导，本批不派；**2026-12-26 后置注记**：H-CHANNEL-22 已落地 `3453fc265`，四端点 + 三步向导已挂载 `channels-workspace`）；响应拦截编辑器（已还债 `e20245b40`，A8 规则上下移 / 重复 contains 告警 / replace 多行随波次 2 站点设置面施工中）；feedback 前端消费 `reply`/`q`/删除为**波次 2 施工中**（后端 F1–F3/F5 已随波次 1 提交，00083 `contact` 列已建）。**2026-12-24 分面裁定已收口，总裁定表见 `docs/design/gen2/admin-rulings-2026-12-24.md`（下述 §7.2）。**

### 7.2 2026-12-24 分面裁定收口（总裁定表指针）

九个只读裁定（8 分面 + 1 横切契约）的汇总裁定表已落 **`docs/design/gen2/admin-rulings-2026-12-24.md`**，本文件只记指向与要点：

- **横切约定**：审计词表常量落 `foundation/audit`（`capability/audit/api` 别名；result 仅 `success`/`failure`；metadata 冻结键 `ip/user_agent/session_ref/method/result/reason`）；通用列表框架（`filters` 声明轴 / `use-admin-data` query 贯通 / 通用分页件）；单位定点整数（micro 1e6、bps 1e4、cents 1/100）且换算只在前端 feature model 一份助手；**不新建 `capability/analytics`**（跨包只读方法 + 前端聚合，见 X1）；
- **不迁 / 关闭登记**：`brandSlug`、`logoFrameEnabled`、tldraw license key（A6）、性能缓存清理（A0）、15s 自动刷新（A9，G37 禁轮询）、归档（F4，closed 承担）、商品 4 策略轴（P6）、旧「全局默认倍率表 + 模型独立倍率表」（P10 后半，已被 logicalmodel 用户组倍率 + 模型覆盖取代）、插件「已开放」独立开关（P13）、请求/响应报文 body 不落库（B9）。**2026-12-26 列口径修订**：P6 商品策略轴属未决业务项，需业务裁决；P10 旧倍率表、P13 插件独立开关仍为排除 / 不迁项，不因列许可复活；B9 请求 / 响应报文 body 仍为排除项，不因列许可复活。
- **2026-12-24 用户裁定（推翻原默认口径）**：① **D-1 → 做，对齐老项目**：task 退款任务可重跑（必须带 billing 补扣/免除决策且幂等）、管理员手动恢复/救援媒体（task `AdminRecoverMedia` 单条 + 批量、billing `AdminRestoreCharge`/`AdminWaive`、assets `AdminSalvage`）；**channeladmin 侧（api-logs 路由 / 投影 / 查询 / 恢复动作 UI、Operation 词表）与「重查上游任务」移交 channel 专项会话**；② **D-2 → 做，归营销**：注册赠送 + 每日签到赠送落营销能力包 `capability/affiliate/bonus/`（不新建第二个营销包），策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus`，account `POST /affiliate/checkin` + `GET /affiliate/bonus`，identity 注册经 `SignupHook` 窄端口触发，账本经 billing；`00087_affiliate.sql`；③ **D-5 → 做，归营销**：推广「邀请充值金额」/ 后台充值金额列由 payment 只读按 referrer 聚合端口投影（`recharge_amount_cents` / `recharge_cents`，读时批量不落 affiliate 列），`00082` 仍落 `order_credits_microcredits` + `rate_bps` 快照。**2026-12-26 列口径修订**：跨域只存 ID / 业务键 / 事件时刻快照，本金 owner 仍归 payment/billing；时点快照列按 §11.3 裁决；④ D-3（活动类 KPI 事实源）、D-4（外观品牌素材维持 URL 模型）**维持默认**；
- **范围硬约束（2026-12-24 用户）**：agent / skills / skill-edit / skill-curation / agent-lessons 一律不碰；model / logicalmodel / channel / provider-catalog / model-defaults **整块不碰**（含 channeladmin 与 api-logs / analytics 写域）；**「概览与分析日志」面整体移交 channel 专项会话**（仅保留通用前端框架项如通用筛选 / 分页 / query 贯通）；workbench / drama / ecommerce / ark-private-assets 及六不迁项照旧排除；
- **迁移编号分配**：`00082_affiliate` / `00083_feedback` / `00084_audit` / `00085_payment` / `00086_channeladmin`（移交专项，未建）/ `00087_affiliate`（营销，已建）/ `00088_task`（task，已建）/ `00089_billing_recovery`（billing，复用既有列未建）；
- **阶段二波次**：波次 1 后端按能力包并行（identity / affiliate（营销）/ feedback / audit / payment / billing / storagequota / policysettings / observability / mail / announcements / assets / task（恢复写面））+ 集成者前置与收口，**已全部提交（assembly 接线随 `5f8a87513`）**；波次 2 前端七面控并行施工中（框架 / 用户与分组 / 交易 / 营销 / 日志与反馈 / 站点设置 / 公告资源；名单见 rulings §5「波次 2 面控名单」）+ 守卫与声明面收口；channeladmin / logicalmodel / provider / 概览与分析日志整体移交 channel 专项会话。
- **2026-12-24 落盘状态回填**：波次 1 后端 13 包已落盘（未提交）**待集成**——identity / affiliate / feedback / audit / payment / billing / storagequota / policysettings / observability / mail / announcements / assets / task；assembly 接线（`SignupHook`、X2 目录端口、`AllowUserS3`、announcements←assets、affiliate policy spec 注册、task recovery / assets salvage、audit 快照透传、observability Build/RedisRuntime、policysettings Reset、assets Identity/Fetcher）归集成者收口；前端波次 2 **待派**；channeladmin / logicalmodel / provider / model-defaults / 概览与分析日志整面**移交 channel 专项**待交接；迁移 00082 / 00083 / 00084 / 00085 / 00087 / 00088 已建，00086 移交专项，00089 复用既有列未建。
- **2026-12-24 二次回填**：波次 1 13 包 + 迁移 + assembly 接线 + `G5-AUDIT-VOCAB` 已全部提交（接线 `5f8a87513`、守卫 `e5b435e7b`、波次 2 首批 `10f404738`）；上条「待集成 / 待派」口径已被本条取代；前端波次 2 七面控并行施工中，channel / logicalmodel / provider / model-defaults 与概览分析日志整面仍待交接。

## 8. 关联文档与提交

- 缺口来源：`docs/build/2026-12-19-admin-settings-gap-landing.md`（十域矩阵 `:20-31`、施工波次 `:79-81`、待裁决 `:84`、开发落地与仍开债务 `:224-239`）。
- 跨端声明台账：`docs/design/gen2/declaration-ledger.md`（§1 三件套 `:12-21`、§2 台账 `:25-44`、DEBT-DECL-01 `:129-141`）。
- 存储容量策略：`docs/design/gen2/storage-capacity-policy-2026-12-22.md`；存储配额能力包：`docs/design/gen2/storage-quota-capability-2026-12-22.md`。
- 模型默认设定：`docs/design/gen2/model-defaults-settings-2026-12-21.md`。
- 未决清单：`docs/design/gen2/open-decisions-2026-12-23.md`（本裁定登记为 OD-2026-12-23-13）。
- 老项目只读取证：`F:/Trae projects/open-ai-canvas-pr3`（HEAD `ac650b6e6`）。
- 本批文档提交：`64a618d51`（`docs(design): 管理员设置面与 runtime_policy 聚合键归属裁定登记（OD-2026-12-23-13）`）。
- B1 提交：`8ac0acefe`（`feat(policysettings): 管理员只读 key 目录端点 GET /admin/settings/catalog - KeyDescriptor 投影与目录测试`）。
- B2 提交：`6bd04457c`（`feat(admin): 接通存储配额策略管理页（storage-quota policy）`）。
- B2 前端测试补齐：`cc5a2d050`（`test(admin): 补存储配额策略页测试，修复 StrictMode 加载与极小 GB 回读`）。
- 前端 E/F 守卫（G43/G44）：`bc5a02517`（`feat(web): 前端守卫 - 管理员配置注册表完整性与策略入口冻结（G43/G44）`；**该提交实际同时含 10 个 `backend/capability/identity/**` 文件——并行暂存区混入，identity 策略落地即在此提交内**）。
- B3 assets 提交：`afacae859`（`feat(assets): 自持运行时策略键 assets.policy 与 policy 不变量子包`）。
- B3 task 提交：`c7f0cf703`（`feat(task): task 能力包自持 runtime 策略（task.policy 键 + policy 不变量子包）`）。
- 后端守卫 A/B/C 提交：`c26d158fa`（`feat(arch): 守卫 - policysettings 消费方契约冻结/策略键单一真源/runtime_policy 冻结三条 hard 规则`；`G5-PS-API-FREEZE` / `G5-PS-KEY-SOURCE` / `G5-PS-RUNTIME-FREEZE`，见 §5.2）。
- assembly 接线提交：`045ad4591`（`feat(assembly): 组合根注册 capability/task/identity/assets 策略键并接入 policysettings 持久化适配器`；`capabilityPolicySettingSpecs` 注册三条 json KeySpec、`taskPolicyStore`/`identityPolicyStore`/`assetsPolicyStore` 注入、worker 改读 task 策略、`s2_settings.go` 移除旧键 KeySpec，见 §5.1）。
- B4 前端退场提交：`a0bc94c7a`（`refactor(admin): 退场 runtime_policy 页与映射，清理已退役 ecommerce 占位`，见 §5.3）。
- 三包管理员策略端点提交：`e4f7a315b`（assets：`GET/PUT /assets/admin/policy`、`POST /assets/admin/policy/reset`）、`c32f24406`（identity：`GET/PUT /identity/admin/policy`、`.../reset`；`Deps.Policy` 必填）、`a3ac89edb`（task：`GET/PUT /admin/policy`、`POST /admin/policy/reset`），见 §5.3。
- provider 策略提交：`7febabf14`（`feat(provider): 自持出站请求超时策略 provider.policy（替代 runtime_policy.request 读取）`；`policy/` 子包 + `UpstreamRequestTimeout`，无 HTTP 端点，见 §5.3）。
- assembly 收口提交：`47093e4ae`（`feat(assembly): 收口 identity/assets/task 策略注入与 provider.policy 接线，卸载 runtime_policy 读取`；恢复 `go test ./assembly/...` 全绿并收缩 `runtime-policy-allowlist.txt`，见 §5.3）。
- 交接文档：`4db384e44`（`docs(build): 管理员设置面迁移交接与后续待办`，`docs/build/2026-12-23-admin-settings-handoff.md`）。
- policysettings 退场：`7ce653664`（`refactor(policysettings): 退场 runtime_policy 聚合键与旧 task 键常量`）。
- quota 同形 DTO 退场：`bbebd9324`（`refactor(policysettings): 退场 storage.quota_policy 同形 DTO，真源归 storagequota`）。
- 前端 task 策略页：`81e8069ca`（`feat(admin-web): task.policy 管理员策略页`）。
- 前端 identity 策略页：`64d7aefcc`（`feat(admin-web): identity.policy 管理员策略页`）。
- 前端 assets 策略页：`c06daab68`（`feat(admin-web): assets.policy 管理员策略页`）。
- 前端测试去竞态：`cf26062f4`（`test(drama): 消除全量并发下 use-drama-studio 用例的固定 sleep 竞态`）。
- 跨包消费台账守卫：`36e0106b5`（`feat(arch): 新增 G5-PS-CONSUMER-INDEX 跨包消费台账守卫并正名 drama.enabled 键声明`；台账 `backend/scripts/arch/policysettings-consumers.txt`，基线 17 条）。
- infra 调优：`f131f1d76`（`feat(infra): 对象存储驱动的传输超时/错误体/非 seekable 缓冲上限改为 StorageTuning 注入`；删除死常量 `qiniuDefaultPresignTTL`）。
- observability 能力包：`934d8696f`（`feat(observability): 新增只读系统性能快照能力包（进程/DB 池/Redis/装配摘要）`）。
- feedback 能力包：`824507f41`（`feat(feedback): 新增用户反馈能力包与 00080 迁移（提交/我的列表/管理列表/状态处理）`）。
- 前端 model-defaults 页：`e22c381e0`（`feat(admin-web): 模型默认值管理员页接通 /admin/model-defaults`）。
- 第三轮 assembly 接线：`ca7307d56`（`feat(assembly): 接线 feedback 与只读性能快照面，并把 assets.policy 存储调优投影给 infra 驱动`；`d6b58509b` 同步 cmd/server 维护任务表断言 10→11）。
