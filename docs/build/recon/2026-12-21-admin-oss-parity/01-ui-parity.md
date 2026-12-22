# 01 — 新旧项目 Admin OSS / 存储界面 UI 差距矩阵（前端视角只读侦察）

> 侦察日期：2026-12-21。分支：`feat/admin-settings-gap-integration`。
> 旧仓 `F:\Trae projects\open-ai-canvas-pr3` 只读；本报告只写新仓 `docs/build/recon/2026-12-21-admin-oss-parity/` 下本文件，未改任何代码、未跑构建。
> 复用既有档案（不重复其结论）：
> - `docs/build/recon/2026-12-19-admin-settings-gap/01-storage-oss.md`
> - `docs/build/impl/2026-12-19-admin-settings-gap/storage.md`
> - `docs/build/impl/2026-12-21-admin-wiring-closure.md`
> - `docs/build/storage-s3-debt-ledger-2026-12-18.md`
> - `docs/design/gen2/storage-s3-construction-2026-12-18.md`

## 0 结论摘要

### 0.1 复刻完成度（静态代码可见口径；按四块界面分别计数，非后端对后端 diff）

| 界面块 | 复刻度 | 结论 |
| --- | --- | --- |
| ① 后台「存储服务」配置页 | ≈ 25% | 已接通 `storage.system` 三字段（bucket / endpoint / cdnBaseUrl）+ 保存（policy CAS）+ 连接自检按钮与结论徽标；旧页的模式/provider 选择、14 个接入字段、凭证录入与脱敏回显、草稿脏状态离开保护、撤销/刷新确认、保存回读一致校验、品牌前缀快捷、逐字段校验文案均未复刻。 |
| ② 后台「存储资源」面板 | ≈ 55% | 已接通列表、多维筛选（keyword/kind/location/state/sort/userId/projectId/canvasId/scopeType/scopeId）、分页、全选/半选、批量删除与 deleted/failed/referenced 摘要、预览（图/视/音/文件）、下载链接、统计卡；缺 provider 六类筛选、状态/规格/对象名/规格列、行内删除、被引用明细弹窗、offload 告警条明细、readyCount/Logical/Physical/Remote 统计口径、页大小切换与筛选 chip。 |
| ③ 后台用户详情「用户存储」面板 | ≈ 0% | 新仓用户详情抽屉只有概览 + 联邦绑定，无存储用量面板、无扩容授予/撤销端口、无 grants 记录 DTO；`AdminUserDetailView` 无任何 storage/quota/grant 字段。 |
| ④ 用户侧「我的 OSS 存储」设置页 + account 存储面板 | ≈ 10% | 新仓 `StoragePane` 为全 disabled 外壳（endpoint/bucket/region/prefix/accessKey/secretKey 六个纯输入框）；无 provider/模式、S3 预设、CDN/鉴权/代理开关、SessionToken/PathStyle、保存、连接测试、allowUserS3 门控、用量与扩容记录入口。 |

**整体复刻度 ≈ 23%**（四块算术平均；口径为「旧页面控件/动作/文案是否在新仓有对应实现」，不代表后端能力缺口大小，后端细粒度缺口由 02 报告承接）。

### 0.2 最关键缺口（Top 10）

1. **用户侧 OSS 合同整体未接**：旧 `/settings/oss` GET/PATCH/POST 三件套 + 用量 `/resources/storage-usage` + 扩容记录 `/resources/storage-grants`，新仓 account 域无对应端口、无 DTO、无面板（详见 §1.4、§1B.4）。
2. **后台用户存储面板（配额/授予/撤销/grants 记录）整体缺失**：旧 `/admin/users/:id/storage`、`/admin/users/:id/storage-grants`、`/admin/storage-grants/:id/revoke` 三端点在新仓前端装配未见接线；后端路由存在性由 02 终核（§1.3、§1B.3）。
3. **平台存储配置的凭证与多厂商字段未入表单**：旧页可录入 AccessKeyId/Secret/SessionToken（留空保留、`hasAccessKeySecret` 徽标）、按 6 家厂商切换 provider 并带出 region/endpoint/预设；新设计凭证只走 env、provider 不入设置值，`storage.system` 仅 bucket/endpoint/cdn_base_url（§5 裁决点 1、2）。
4. **平台 OSS 页草稿脏状态离开保护缺失**：旧页 `useBlocker` + `beforeunload` + 放弃/继续确认弹窗；新 `ConfigForm` 仅在记录异步到达时回读重置草稿，无离开拦截（§1.1 行 7）。
5. **保存后回读一致校验缺失**：旧页 `storageResponseMatches` 逐字段比对回读值与本次保存内容，不一致即报错并要求重新读取；新仓保存成功后只 reload，无字段级回读比对（§1.1 行 9）。
6. **资源面板被引用明细不可见**：旧批量删除返回 `blocked[]`，每条含 `references[]`（kind/id/title，前 4 条 + 总数）并弹窗展示；新仓 `Referenced` 仅 ID 数组，无引用方明细（§1.2 行 6）。
7. **offload / 删除失败告警条明细缺失**：旧 `stats.offload` 含 pending/pendingBytes/failed/oldestPending/lastErrorCode 并渲染告警条；新仓仅 `pendingOffload`/`failedDeletion` 两个计数卡，无告警文案与明细（§1.2 行 2）。
8. **资源行信息列缺失**：旧列 9 列（资源名+ID、用户、类型、状态徽标、存储厂商、大小、规格宽高/时长、创建时间、操作）；新列 6 列（id/user/kind/location/size/time），缺状态徽标、厂商、规格、对象名、mimeType、physicalBytes（§1.2 行 8）。
9. **用户用量/扩容记录入口缺失**：旧钱包弹窗展示已用/总量、基础+扩容、宽限期/只读状态与 grants 记录；新仓 account 钱包面板无存储用量块，账户侧无扩容记录入口（§1.4 行 7）。
10. **统计口径与旧不一致且未对齐**：旧区分 readyCount / logicalBytes / physicalBytes / localBytes / remoteBytes / byProvider；新为 totalResources / totalStoredBytes / byKind / byLocation / pendingOffload / failedDeletion；前端列与后端聚合的对齐需 02 核查（§5 裁决点 5）。

### 0.3 证据口径说明

- **「静态可见」**：代码、类型、接口声明、注册表文案可直接读出，无需运行。
- **「需运行验证」**：实际保存/测试/预览/回读一致性、错误分类、持久化行为只有跑起来才能确认；本报告不对运行结果下结论。
- 旧仓 UI 基于 antd（旧项目既有形态）；新仓按 AGENTS.md §7.5 统一 Radix + shadcn，**不得引入 antd**，差距矩阵只比对页面内容与行为，不要求复刻旧组件外观。

---

## 1 逐页面差距矩阵

> 权限可见性口径：旧仓四块界面均挂在后台 / 用户自助路由下，逐按钮 RBAC 权限、菜单可见性守卫不在本路前端侦察范围；新仓 admin 面由装配层身份/角色守卫，端口未接通即 fail-closed。逐接口鉴权与权限矩阵归属 02 后端核查。空态 / 错误态在各矩阵行内逐条列出。

### 1.1 后台「存储服务」配置页（旧路由 `/admin/settings/storage`）

旧页面文件：`web/src/pages/admin/settings/storage-settings-page.tsx`；模型：`web/src/pages/admin/settings/storage-settings-model.ts`；预设/校验：`web/src/lib/oss-settings.ts`；旧服务：`web/src/services/api/auth.ts`（661–671）。
新仓落点：`web/src/features/admin/model/configs/registry.ts`（`storage` 对象 829–843；`STORAGE_FIELDS` 224–228）、`web/src/features/admin/ui/config-form.tsx`、`web/src/app/adapters/admin-capability-ports.ts`（`STORAGE_MAPPER` 365–386）。

| # | 旧行为 / 内容 | 旧证据 file:line | 新项目现状 | 新证据 file:line | 缺口说明与落点 |
| --- | --- | --- | --- | --- | --- |
| 1 | 读取平台存储配置：`GET /admin/settings/oss` → `{setting: AdminOSSSetting}`；响应含 enabled/provider/region/endpoint/cdnBaseUrl/cdnAuthMode/requireCDN/allowPrivateProxy/bucket/accessKeyId/hasAccessKeySecret/sessionToken/hasSessionToken/pathStyle/allowUserS3/publicBaseUrl/pathPrefix/testedAt/testedDigest/updatedAt 等 | `web/src/services/api/auth.ts:661-663`；类型 `auth.ts:299-326`；模型 `storage-settings-model.ts:51-70` | **部分**：经 `getPolicySetting('storage.system')` 读取，映射出 bucket/endpoint/cdnBaseUrl/revision；其余字段无落点 | `registry.ts:835-837`；`admin-capability-ports.ts:365-375`；端口 `web/src/features/admin/model/ports.ts:270` | 缺字段：provider/region/凭证/CDN 鉴权/代理/prefix/preset/pathStyle/publicBaseUrl/allowUserS3（allowUserS3 已拆到独立对象，见行 11）。后端键 `storage.system` 已存在（见 §4）。 |
| 2 | 保存平台存储配置：`PATCH /admin/settings/oss`，请求体 `StoragePayload`（enabled/provider/region/endpoint/cdnBaseUrl/cdnAuthMode/requireCDN/allowPrivateProxy/bucket/accessKeyId/accessKeySecret/sessionToken/publicBaseUrl/pathPrefix/s3Preset/pathStyle/allowUserS3）；回写 `{setting}` | `auth.ts:665-667`；`storage-settings-model.ts:30-49,107-134` | **部分**：`savePolicySetting(scope, draft, expectedRevision)` 逐键 CAS 保存；草稿只含 bucket/endpoint/cdnBaseUrl | `config-form.tsx:156-172`；`admin-capability-ports.ts:376-385`；端口 `ports.ts:271-275` | 缺字段：同 1；凭证与多厂商参数不落库。保存后 reload 基线（`config-form.tsx:167`）已具备。 |
| 3 | 连接测试：`POST /admin/settings/oss/test`，请求 `OSSConnectionTestInput`（provider/s3Preset/region/endpoint/cdnBaseUrl/bucket/accessKeyId/accessKeySecret/sessionToken/pathPrefix/pathStyle）；响应 `OSSConnectionTestResult{ok,message,testedAt,testedDigest}`；local 模式直接跳过；测试不保存配置、不迁移资源 | `auth.ts:669-671`；`oss-settings.ts:7-28`；页面 `storage-settings-page.tsx:250-278` | **部分**：`testStorageConnection()` 端口已接，后端 `POST /assets/admin/storage/test` 返回 `AdminStorageProbe{OK,Message,TestedAt,Digest,Bytes,Reason}`；表单用 notice 展示成功/失败与 digest/bytes | `ports.ts:285`；`config-form.tsx:174-192`；`admin-capability-ports.ts:1745-1752,825-832`；`capabilities/assets/adapter.ts:544-551`；`contracts.ts:312-321` | 结论轴已复刻；缺口：① 旧页加载时回显已存配置的 `testedAt/testedDigest` 徽标（`page.tsx:73`），新 probe 结论不持久化（设计口径 `storage-s3-construction-2026-12-18.md §3`），加载态无历史徽标；② 测试入参字段子集；③ local 跳过逻辑未体现。 |
| 4 | 凭证录入：AccessKeyId / AccessKeySecret（密码框，留空保留旧密钥，`hasAccessKeySecret` 决定 placeholder 与标签）；S3 SessionToken（可选，留空保留）；切换厂商不复用 Secret | 页面 `storage-settings-page.tsx:595-618`；模型 `storage-settings-model.ts:125-127,163-164` | **缺失**：新设计凭证只走环境变量，不进后台表单；注册表注释明确「凭证（AccessKey/SecretKey）只走环境变量，不进后台表单」 | `registry.ts:220-223`；`storage-s3-construction-2026-12-18.md §1/§3` | 裁决点 §5-1：env-only 是否保留；旧表单凭证字段（含脱敏回显、留空保留语义）是否复刻需产品/后端裁决。 |
| 5 | 模式 / provider 选择：六张卡片（local 服务器本地 / aliyun 阿里云 OSS / tencent 腾讯云 COS / qiniu 七牛云 Kodo / volcengine 火山引擎 TOS / s3 S3 兼容）；切厂商带出默认 region/endpoint/preset；选择只影响新增资源，不迁移历史 | `storage-settings-page.tsx:34-41,174-193` | **缺失**：新 `storage.system` 形状不含 provider；表单无模式/厂商选择控件 | `registry.ts:220-228`；`admin-capability-ports.ts:366-386` | 裁决点 §5-2：是否需要多厂商目录；旧 region/endpoint 自动换算、厂商专属提示文案随 provider 一并缺失。 |
| 6 | 接入字段分组：存储位置（region / bucket / pathPrefix + 品牌标识按钮）；连接与读取出口（endpoint / cdnBaseUrl / cdnAuthMode / requireCDN / allowPrivateProxy）；凭据（accessKeyId / accessKeySecret / sessionToken / pathStyle）；S3 预设（aws/r2/b2/rustfs/custom）联动回填 region/endpoint | 页面 `storage-settings-page.tsx:473-619`；模型 `storage-settings-model.ts:11-28`；预设 `oss-settings.ts:30-64` | **部分**：仅 bucket（必填文本）、endpoint（文本）、cdnBaseUrl（文本）三字段；无分组标题/说明、无预设联动、无开关类字段 | `registry.ts:224-228`；`config-form.tsx:39-113,221-240` | 缺字段：region、endpoint 厂商占位/校验、cdnBaseUrl 根地址校验、cdnAuthMode 三态、requireCDN 严格开关、allowPrivateProxy 代理开关、pathPrefix 及去斜杠规范化、s3Preset、pathStyle、sessionToken。 |
| 7 | 草稿脏状态离开保护：`useBlocker` 路由拦截 + `beforeunload` 浏览器提示；有未保存调整时弹「放弃存储调整？」确认（放弃并离开 / 继续编辑，回到触发焦点）；保存中不拦截 | 页面 `storage-settings-page.tsx:107-144` | **缺失**：`ConfigForm` 仅在记录异步到达后 `initDraft` 重置草稿；无 dirty 判定、无路由/卸载拦截、无离开确认弹窗 | `config-form.tsx:124-144` | 落点：admin 域端口/hook 增加脏状态与导航守卫；旧 `hasStorageChanges` 变更检测语义（模型 `storage-settings-model.ts:136-142`）未迁移。 |
| 8 | 撤销调整 / 刷新确认：脏态下「撤销调整」回退到服务端值；「刷新状态」在脏态时二次确认「放弃调整并重新读取？」 | 页面 `storage-settings-page.tsx:146-172` | **缺失**：表单无 reset 动作；保存成功后直接 reload；无刷新确认 | `config-form.tsx:156-172`；注册表 actions 仅 save/probe（`registry.ts:838-842`） | 落点：注册表动作 + 表单草稿重置路径。 |
| 9 | 保存后回读一致校验：`storageResponseMatches` 逐字段比对回读 setting 与本次 payload；凭证/SessionToken 新填但回读无 `hasAccessKeySecret/hasSessionToken` 即判不一致；不一致报错「服务端返回的存储配置与本次保存内容不一致，请重新读取后核对」 | 页面 `storage-settings-page.tsx:211`；模型 `storage-settings-model.ts:181-187` | **缺失**：保存成功仅 `reload()`，无字段级回读比对；冲突由后端 CAS revision 兜底 | `config-form.tsx:165-168`；CAS revision 读取 `config-form.tsx:136-139` | 落点：保存回执与回读基线的一致性校验；是否需要前端逐字段比对由裁决 §5-1 关联。 |
| 10 | 品牌前缀快捷：从外观 store 取 `brandSlug`，一键回填 `pathPrefix`；前缀说明「可自行填写；也可采用外观管理中的英文品牌标识」；保存时自动去除首尾斜杠 | 页面 `storage-settings-page.tsx:195-202,520-528`；模型 `storage-settings-model.ts:129` | **缺失**：admin 域无品牌标识端口；表单无品牌按钮 | `registry.ts:224-228` | 落点：assembly 注入品牌 slug 端口（或外观能力包导出）；前缀规范化规则未迁移。 |
| 11 | `allowUserS3` 开关：旧页同表单内「允许个人 S3 兼容存储」开关（switch，允许/不允许） | 页面 `storage-settings-page.tsx:631-636`；模型 `storage-settings-model.ts:27,68` | **已复刻（形态拆分）**：新仓独立配置对象 `storage-access`，单字段 `allowUserS3`（switch）；适配器为标量 bool 映射 | `registry.ts:234-236,845-855`；`admin-capability-ports.ts:440-445` | 验收注意：旧为一页内同表单，新为两个菜单对象；是否合并回一页见 §5-3。 |
| 12 | 校验规则：local 模式校验 publicBaseUrl（http/https、不含 query/fragment、不含 /api）；对象模式必填 bucket；endpoint 必填并按厂商给文案；s3/volcengine 必填 region；volcengine 域名/地域正则；endpoint 必须 http/https；cdnBaseUrl 必须根地址（无用户名/密码/路径/查询/片段）；accessKeyId 必填；accessKeySecret 仅当新填或换厂商时必填 | 模型 `storage-settings-model.ts:144-179,238-254`；火山正则 `oss-settings.ts:71-85` | **部分**：新仓通用校验器仅支持 empty/invalid/range/json 四类；`STORAGE_FIELDS` 只标 bucket 必填；无 URL 根地址、厂商地域、CDN 鉴权取值等规则 | `config-form.tsx:128,149-154`；`registry.ts:224-228` | 落点：字段级声明校验规则（声明单一真源，不另写第二份映射）；旧错误文案逐条对齐。 |
| 13 | 加载 / 错误态：首屏 Skeleton；读取失败展示「无法读取平台存储配置」+ 重新读取按钮；内联 alert 展示 loadError/saveError；保存错误提示「未自动重试，请重新读取当前配置后再决定是否保存」 | 页面 `storage-settings-page.tsx:280-311,342-347,220-224` | **部分**：新表单有 notice 位（成功/失败文本）；unavailable 锁定表单；无独立加载骨架与失败重读取骨架 | `config-form.tsx:117-131,165-171,242-248` | 落点：PageFrame 级加载/失败态（旧骨架与 alert 文案）。 |
| 14 | 状态徽标：脏态「待保存/有调整」；配置就绪「已配置」；未配置「待配置」；连接测试「尚未测试 / 测试通过 · 时间 / 配置已变化，请重新测试 / 测试失败」；命令栏「当前使用：厂商」+ 更新时间 | 页面 `storage-settings-page.tsx:320-339,396-409,657-662` | **部分**：probe 成功/失败 notice；无脏态徽标、无就绪/待配置徽标、无 stale 重测徽标、无当前使用厂商与更新时间展示 | `config-form.tsx:174-192,242-248` | 落点：状态派生模型 + 徽标声明；旧 stale 判定（变更连接字段即置 stale，`page.tsx:428-433`）未迁移。 |

### 1.2 后台「存储资源」面板（旧路由 `/admin/resources`）

旧页面：`web/src/pages/admin/components/storage-resources-panel.tsx`；旧服务：`web/src/services/api/admin-storage.ts`。
新仓落点：`web/src/features/admin/ui/storage-resources-panel.tsx`；注册表 `resources` 对象 `registry.ts:993-1009`；端口 `ports.ts:282-289`；适配器 `admin-capability-ports.ts:1731-1768`；能力包 `capabilities/assets/adapter.ts:522-564`、`contracts.ts:238-253,279-309`。

| # | 旧行为 / 内容 | 旧证据 file:line | 新项目现状 | 新证据 file:line | 缺口说明与落点 |
| --- | --- | --- | --- | --- | --- |
| 1 | 统计卡 4 块：资源记录（总数 + 可用 readyCount）；逻辑体积（logicalBytes，含失败与待处理）；实际可用体积（physicalBytes，仅就绪）；存储分布（remoteBytes，本地 localBytes · 远端） | `storage-resources-panel.tsx:197-202`；类型 `admin-storage.ts:36-47` | **部分**：4 张统计卡——资源总数（+总字节 hint）、待卸载任务 pendingOffload、删除失败任务 failedDeletion、已用容量 totalStoredBytes；DTO 另含 byKind/byLocation 但面板未展示 | `storage-resources-panel.tsx:281-290`；`types.ts:252-259`；`admin-capability-ports.ts:808-822` | 缺口径：readyCount / logicalBytes / physicalBytes / localBytes / remoteBytes / byProvider；byKind/byLocation 聚合已有数据但未渲染。对齐口径见 §5-5。 |
| 2 | offload / 删除失败告警条：`stats.offload{pending,pendingBytes,failed,oldestPending,lastErrorCode}`；pending>0 或 failed>0 时渲染 Alert（失败为 error 否则 warning），文案含「N 个作品（X）等待同步到对象存储」「最早一条保存于 …」「最近错误 …」「另有 N 个作品本地文件丢失，无法自动同步…」 | `storage-resources-panel.tsx:203,405-411`；类型 `admin-storage.ts:48-54` | **缺失**：仅 pendingOffload/failedDeletion 计数卡；无告警条、无 oldestPending/lastErrorCode/failed 文案 | `storage-resources-panel.tsx:287-288`；`types.ts:257-258` | 缺字段：offload 明细聚合；落点：能力包统计 DTO + 面板告警渲染。 |
| 3 | 筛选：keyword（资源 ID 或对象路径，防抖）；user（用户名/昵称/邮箱/用户 ID，防抖）；kind（image/video/audio/file/live2d）；status（pending/ready/failed/deleted）；provider（local/aliyun/tencent/qiniu/volcengine/s3）；筛选状态写 URL query，active filter chip 可单条移除，一键重置 | `storage-resources-panel.tsx:21-29,206-241,327-350` | **部分**：筛选 keyword/kind/location/state/sort/userId/projectId/canvasId/scopeType/scopeId；scope 成对校验；无 URL 同步、无 filter chip、无重置按钮；kind 无 live2d；location 仅 local/objectStorage 二态；state 为 active/trashed 二态 | `storage-resources-panel.tsx:77-86,101-130,292-366`；`resource-query.ts:26-48`；`ports.ts:67-86`；`contracts.ts:238-253` | 缺：provider 六类筛选（新为 location 二态）、status 四态（新为 active/trashed）、live2d kind、防抖、筛选 chip/重置。后端 filter 合同已含 project/canvas/scope/sort（新仓比旧更细，见 §4）。 |
| 4 | 分页：page/pageSize；页大小档位 20/50/100；分页条；末页越界回第 1 页 | `storage-resources-panel.tsx:16,26-27,270,359-362` | **部分**：固定 PAGE_SIZE=20，上一页/下一页；无页大小切换、无越界回退 | `storage-resources-panel.tsx:27,468-485` | 缺：pageSize 档位控件；分页计数文案已有（`storage-resources-panel.tsx:470`）。 |
| 5 | 行选择 / 全选 / 半选：checkbox 行选；本页全选/半选（indeterminate）；跨页保留选择（preserveSelectedRowKeys）；单次最多 100 条，超出警告并截断；清空选择 | `storage-resources-panel.tsx:36,257-265,242-248` | **部分**：行选、本页全选、半选（indeterminate ref）、清空选择；无跨页保留选择、无 100 条上限与警告 | `storage-resources-panel.tsx:93,184-194,215-240,377-381` | 缺：选择上限/告警、跨页保留语义。 |
| 6 | 批量删除：二次确认弹窗（「检查并删除」/「确认删除」+ 危险按钮）；调 `POST /admin/resources/delete`；回执 `deleted[]` + `blocked[]`；成功提示「已删除 N 个资源」；blocked 弹 warning 明细 | `storage-resources-panel.tsx:163-193,242-248`；类型 `admin-storage.ts:73-82` | **部分**：ConfirmDialog 二次确认；调 `deleteStorageResources(ids)`；回执归一 deleted/failed/referenced 数组；成功/部分失败 notice 摘要（已删除/失败/被引用计数） | `storage-resources-panel.tsx:247-275,487-496`；`ports.ts:89-93,283`；`admin-capability-ports.ts:1736-1743`；`contracts.ts:104-108` | 缺：被引用明细（旧 blocked 含 references kind/id/title，前 4 条 + 总数，弹窗 `storage-resources-panel.tsx:292-312`）；新 Referenced 仅 ID 数组。需后端补引用方明细字段。 |
| 7 | 行内操作：预览（仅 status=ready 可点）；下载（仅 ready，loading 态，blob + saveAs 文件名）；删除（行内危险按钮） | `storage-resources-panel.tsx:133-145,151-161` | **部分**：行内「预览」按钮；预览弹窗内 image/video 内嵌、audio/文件给下载链接；无行内删除按钮；无独立下载动作与 loading；预览入口不按 status 禁用 | `storage-resources-panel.tsx:242-245,455-459,498-521`；`use-resource-preview.ts:19-53` | 缺：行内删除、独立下载流（blob/saveAs/文件名回退）、状态门控。 |
| 8 | 行信息列：资源（objectKey 文件名 + id 等宽）；用户（userName 或 userId + userId）；类型 kind 标签；状态徽标（pending 警告 / ready 成功 / failed 错误 / deleted 中性）；存储 provider 标签；大小（formatBytes）；规格（width×height 或 durationMs 时长）；创建时间；操作 | `storage-resources-panel.tsx:94-149`；行字段 `admin-storage.ts:3-21` | **部分**：列 id / user / kind / location / size / time；无状态徽标、无 provider 列、无规格列、无 objectKey/文件名展示、无 mimeType、无 physicalBytes | `storage-resources-panel.tsx:401-463`；注册表列 `registry.ts:1002`；DTO `contracts.ts:36-66` | 缺字段：状态枚举、provider、宽高/时长、mimeType、physicalBytes、objectKey 文件名。DTO 已有 Width/Height/DurationMillis/ObjectKey/StorageLocation/DeletionPending/DeletionError（`contracts.ts:40-65`），渲染层未用。 |
| 9 | 空态 / 失败态：筛选空态「暂无资源记录 / 资源上传或生成后会显示在这里」；读取失败 message.error；加载 skeleton 列数 | `storage-resources-panel.tsx:52-91,269` | **部分**：空态 EmptyState（标题/描述）；loadFailed 危险 notice；未接通/null 归为空表 + 失败提示；无 skeleton 列骨架 | `storage-resources-panel.tsx:90-147,386-397` | 缺：加载骨架；失败/空态文案已对齐（i18n `admin.resources.*`）。 |
| 10 | 后台文件 URL：`GET /admin/resources/:id/file?download=1`，鉴权后回原始字节；预览直链 `adminResourceFileUrl(id)`；下载 blob 失败时解析 `msg` 错误体 | `admin-storage.ts:97-115`；后端 handler `admin_storage.go:73-89` | **部分**：`readStorageResourceFile(id)` → `GET /assets/admin/resources/:id/file` 回 Blob；对象 URL 生命周期由预览 hook 收敛；无直链地址暴露给复制/下载 | `ports.ts:289`；`admin-capability-ports.ts:1762-1768`；`adapter.ts:553-564` | 缺：直链复制/签名 URL 展示口径（旧按后台鉴权 file 接口）。 |

### 1.3 后台用户详情「用户存储」面板（旧抽屉页签「存储空间」）

旧面板：`web/src/pages/admin/components/admin-user-storage-panel.tsx`；抽屉挂载：`web/src/pages/admin/components/admin-user-detail-drawer.tsx:158-162`；旧服务：`web/src/services/api/storage-grants.ts`；用量模型：`web/src/services/api/resources.ts:64-75`；旧后端 handler：`storage_grants.go:26-57`。

| # | 旧行为 / 内容 | 旧证据 file:line | 新项目现状 | 新证据 file:line | 缺口说明与落点 |
| --- | --- | --- | --- | --- | --- |
| 1 | 用量总览卡：基础容量 + 扩容容量；已用 / 总量；进度条（超额/满量 exception）；状态文案（只读 / 宽限期 / 已满）；数据来自 `GET /admin/users/:id/storage` → `{usage: AccountFileStorageUsage, grants: UserStorageGrant[]}` | `admin-user-storage-panel.tsx:75-94`；用量字段 `resources.ts:64-75`；计量 `lib/account-storage-usage.ts:51-75` | **缺失**：新仓用户详情抽屉无存储面板；`AdminUserDetailView` 无 usage/quota/grant 字段；admin 端口无用户存储读轴 | `user-detail-drawer.tsx:51-113`；`types.ts:449-463`；`ports.ts:115`（仅 getUserDetail） | 缺口归属：缺基础设施端口 + 缺能力包合同（用户存储汇总 DTO）；旧 `/admin/users/:id/storage` 在新后端是否已有路由由 02 终核（本路前端装配未见接线）。 |
| 2 | 扩容授予表单：容量 GB（整数 1–100000）；有效天数（整数 0–3650，0 永久）；备注（可选 ≤500 字）；「赠送空间」按钮；提交 `POST /admin/users/:id/storage-grants {bytes, durationDays, note}`；成功后重读 | `admin-user-storage-panel.tsx:36-48,96-109`；请求 `storage-grants.ts:37-39`；后端 `storage_grants.go:39-57` | **缺失**：无授予表单、无端口、无 DTO | —（新仓无对应实现） | 缺口归属：缺能力包合同（grant 写入轴）+ 缺基础设施端口；后端路由存在性由 02 终核。容量/天数/备注校验规则随表单一并缺失。 |
| 3 | 撤销授予：仅生效中（未撤销且未到期）的 grant 展示撤销按钮；确认弹窗内必填撤销原因（≤500），空原因拦截；提交 `POST /admin/storage-grants/:id/revoke {reason}`；成功后重读 | `admin-user-storage-panel.tsx:50-72,134-139`；请求 `storage-grants.ts:41-43`；后端 `storage_grants.go:58-76` | **缺失**：无撤销动作、无端口 | — | 缺口归属：缺能力包合同（revoke 轴 + reason 分类）+ 缺基础设施端口；后端路由存在性由 02 终核。 |
| 4 | grants 记录表字段：生效时间 startsAt；来源 source（productName 优先，admin 显示「管理员赠送」）；容量 bytes（+N）；有效期 durationDays + expiresAt（空=永久）；状态（已撤销 / 生效中 / 已到期）；备注 note（撤销时显示「撤销：revokeReason」）；操作（撤销） | `admin-user-storage-panel.tsx:111-145`；grant 类型 `storage-grants.ts:4-22` | **缺失**：无记录表、无行字段映射 | — | 缺口归属：缺合同（grants 列表投影）。旧 grant 字段全集见 §2.3。 |
| 5 | 用量 / 宽限期数据语义：usedBytes / totalBytes / baseBytes / purchasedBytes / nextExpiresAt / overLimit / overLimitSince / readOnlyAt / readOnly；宽限期内禁止上传生成，宽限期结束只读；撤销后已用超额同样进入 7 天宽限期 | `resources.ts:64-75`；`account-storage-usage.ts:78-83`；面板注释 `admin-user-storage-panel.tsx:11,56` | **部分（仅个人配额读模型）**：新仓 assets 能力包有 `AssetQuotaPort.status()` → `GET /assets/quota`，返回 UsedBytes/ReservedBytes/GrantedBytes/DailyUsedBytes/DailyBudgetBytes/OverLimitSince/OverLimit/GraceExpired；语义口径与旧 usage 不完全对齐（宽限期/只读/基础+扩容拆分待 02 核） | `capabilities/assets/ports.ts:50-52`；`contracts.ts:22-33` | 缺口归属：缺能力包合同（管理面用户存储汇总）；旧宽限期/只读/扩容口径与新 quota DTO 的映射需 02 对照后端实现。 |
| 6 | 限额与 allowUserS3 展示：旧面板响应体携带全局容量与 `allowUserS3` 上下文（旧 `AdminUserStorage` 由 `AdminUserStorage{usage, grants}` 组成；allowUserS3 属平台设置，见 §1.1 行 11） | `storage-grants.ts:24-27`；旧平台设置 `auth.ts:316` | **缺失**：抽屉无限额/开关展示；新仓 `allow_user_s3` 仅在 admin 设置对象内可写 | `registry.ts:234-236,845-855` | 落点：用户存储汇总 DTO 是否回带限额与开关上下文，由后端合同裁决。 |

### 1.4 用户侧「我的 OSS 存储」设置页 + account 存储面板

旧页面：`web/src/pages/settings/index.tsx:193-199`（storage 分区）；旧表单：`web/src/components/layout/user-oss-settings-form.tsx`；旧服务：`web/src/services/api/resources.ts:230-244`、`storage-grants.ts:29-31`；旧后端 handler：`user_data.go:55-108,130-142`。
新仓落点：`web/src/features/account/ui/panes/storage-pane.tsx`；分区注册表 `model/settings-sections.ts:10-23,37`；端口 `model/ports.ts:29-88`；回退 `api/unavailable.ts:24-76`；适配器 `app/adapters/account-capability-ports.ts`（无 storage/quota 接线）。

| # | 旧行为 / 内容 | 旧证据 file:line | 新项目现状 | 新证据 file:line | 缺口说明与落点 |
| --- | --- | --- | --- | --- | --- |
| 1 | 读取个人 OSS 配置：`GET /settings/oss` → `{setting: UserOSSSetting}`；响应含 enabled/provider/s3Preset/region/endpoint/cdnBaseUrl/cdnAuthMode/requireCDN/allowPrivateProxy/bucket/accessKeyId/hasAccessKeySecret/sessionToken/hasSessionToken/pathStyle/allowUserS3/publicBaseUrl/pathPrefix/testedAt/testedDigest | `resources.ts:230-232`；类型 `resources.ts:30-54`；表单 `user-oss-settings-form.tsx:55-71` | **缺失**：`StoragePane` 为全 disabled 外壳，六个本地 useState 纯输入框（endpoint/bucket/region/prefix/accessKey/secretKey），不调用任何端口；account 端口无 OSS 读取方法 | `storage-pane.tsx:14-83`；`ports.ts:29-88`；`unavailable.ts:24-76` | 缺口归属：缺基础设施端口（account 域 OSS 读轴）+ 缺能力包合同（用户 OSS DTO）；旧 `/settings/oss` 后端路由存在性由 02 终核。 |
| 2 | 保存个人 OSS：`PATCH /settings/oss`，请求 `UserOSSSettingInput`（enabled/provider/s3Preset/region/endpoint/cdnBaseUrl/bucket/accessKeyId/pathPrefix/pathStyle + accessKeySecret/sessionToken/cdnAuthMode/requireCDN/allowPrivateProxy）；回写 `{setting}`；成功提示「已启用 / 已停用」；未登录态展示登录要求 | `resources.ts:234-236`；类型 `resources.ts:56-62`；表单 `user-oss-settings-form.tsx:77-109,73-75` | **缺失**：保存按钮 disabled；无提交链路、无成功/失败分类回执 | `storage-pane.tsx:76-80` | 缺口归属：缺端口 + 缺合同；后端路由存在性由 02 终核。 |
| 3 | 连接测试：`POST /settings/oss/test`，请求 `OSSConnectionTestInput`；响应 `OSSConnectionTestResult{ok,message,testedAt,testedDigest}`；草稿校验（bucket 必填）；测试不保存；结果徽标（通过 · 时间 / 失败 / 需重测） | `resources.ts:238-240`；表单 `user-oss-settings-form.tsx:111-130,339-349`；校验 `oss-settings.ts:118-121` | **缺失**：无测试按钮、无测试结果徽标、无 stale 重测状态 | `storage-pane.tsx:14-83` | 缺口归属：缺端口 + 缺合同；后端路由存在性由 02 终核。 |
| 4 | 模式 / provider 选择：enabled 开关；provider 下拉（aliyun/tencent/qiniu/volcengine/s3）；切换厂商清空接入字段；S3 预设（aws/r2/b2/rustfs/custom）联动回填 region/endpoint；各厂商 placeholder 与 extra 提示 | 表单 `user-oss-settings-form.tsx:150-186,163-179`；预设 `oss-settings.ts:30-64` | **缺失**：无 provider 下拉、无 enabled 开关、无预设联动；外壳只有纯文本输入 | `storage-pane.tsx:16-21,26-74` | 缺口归属：缺合同（provider/preset 取值）+ 缺端口。 |
| 5 | 接入字段：region / endpoint / cdnBaseUrl（URL 校验）/ cdnAuthMode（"" 未配置 / public 公开 CDN / qiniu 七牛私有签名，qiniu 仅 qiniu 可选）/ requireCDN 严格开关 / allowPrivateProxy 代理开关 / bucket / pathPrefix / accessKeyId / accessKeySecret（密码框，留空保留）/ sessionToken（可选，留空保留）/ pathStyle（S3） | 表单 `user-oss-settings-form.tsx:187-275`；类型 `resources.ts:15-31` | **部分**：外壳含 endpoint/bucket/region/prefix/accessKey/secretKey 六框；缺 region/endpoint 厂商提示、cdnBaseUrl 校验、cdnAuthMode 三态、requireCDN、allowPrivateProxy、sessionToken、pathStyle、留空保留语义、密码框留空占位 | `storage-pane.tsx:26-74` | 缺口归属：缺字段（合同形状未对齐）+ 缺端口。 |
| 6 | allowUserS3 门控：平台开关关闭时，provider 下拉 S3 选项 disabled；保存时再次校验 `enabled && provider==='s3' && !allowUserS3` → 错误「s3NotAllowed」 | 表单 `user-oss-settings-form.tsx:161,79` | **缺失**：account 域无 allowUserS3 读取/门控；无对应校验 | `ports.ts:29-88` | 缺口归属：缺合同（平台开关下发到用户面）+ 缺端口。 |
| 7 | 用量 / 扩容记录入口：钱包弹窗读取 `GET /resources/storage-usage`（used/total/base/purchased/nextExpiresAt/overLimit/readOnly 等）与 `GET /resources/storage-grants`（grants[]）；展示已用/总量进度条、宽限期/只读/剩余/扩容文案、扩容记录；存储套餐购买后失效用量与记录缓存 | 服务 `resources.ts:242-244`；`storage-grants.ts:29-31`；钱包弹窗 `workspace-wallet-modal.tsx:116-118,269-286,321-322,176-179` | **缺失**：新仓 account 钱包面板无存储用量块；账户侧无 grants 记录入口；account 端口无 usage/grants 方法 | `ports.ts:53-56`（仅钱包余额/流水）；`wallet-pane.tsx` 无 storage 字段；`account-capability-ports.ts:112-118` | 缺口归属：缺端口 + 缺合同；`/resources/storage-usage`、`/resources/storage-grants` 后端路由存在性由 02 终核。 |
| 8 | 状态徽标 / 文案：启用/未启用状态徽标；密钥已加密 / 缺失 Tag；最近保存时间 savedAt；未登录提示；连接测试通过时间/失败文案；厂商专属字段标签（SecretId/SecretKey/AccessKey/Access Key ID/Secret Access Key 等） | 表单 `user-oss-settings-form.tsx:134-148,280,296-301,52-53,230-264` | **缺失**：外壳无徽标、无保存时间、无密钥加密状态、无厂商标签切换 | `storage-pane.tsx:24,81` | 缺口归属：缺字段（hasAccessKeySecret/hasSessionToken/updatedAt 回显）+ 缺端口。 |
| 9 | 分区可见性：旧 settings 分区表中 `storage` 属 integrations 组；旧页面未对 storage 分区做功能开关隐藏（仅 provider 选项受 allowUserS3 门控） | 旧 `pages/settings/index.tsx:30,47` | **部分**：新仓 `storage` 在 integrations 组；`GATED_SECTIONS` 未给 storage 挂开关（始终可见）；与旧可见性一致 | `settings-sections.ts:19,37,42-48` | 无结构差距；门控数据缺（行 6）。 |

---

## 1B 倒推映射表（前端控件/动作 → 旧后端接口 → 新前端对应 → 新后端路由/合同）

> 口径：从前端需要什么倒推后端；后端细粒度缺口核查由 02 报告承接。「缺口归属」四类：**缺路由**（后端无对应端点）、**缺字段**（合同/DTO/设置值字段缺失）、**缺能力包合同**（能力包对外形状未覆盖）、**缺基础设施端口**（前端域端口/装配未接）。

### 1B.1 后台「存储服务」配置页

| 控件 / 动作 | 旧后端接口（method + path + 请求 + 响应） | 新项目前端对应 | 新项目后端路由 / 合同现状 | 缺口归属 |
| --- | --- | --- | --- | --- |
| 读取平台配置 | `GET /admin/settings/oss` → `{setting: AdminOSSSetting}`（字段见 §1.1 行 1） | `getPolicySetting('storage.system')` 端口；`STORAGE_MAPPER.toRow` 投影 bucket/endpoint/cdnBaseUrl/revision | 后端 policy 键 `storage.system` 已存在；`STORAGE_MAPPER.toValue` 只回写三字段 | 缺字段（provider/region/凭证/CDN 鉴权/代理/prefix/preset/pathStyle/publicBaseUrl/allowUserS3） |
| 保存平台配置 | `PATCH /admin/settings/oss`，body `StoragePayload`（§1.1 行 2）→ `{setting}` | `savePolicySetting(scope, draft, expectedRevision)`，CAS revision | 后端 policy 键 CAS 已接；草稿形状为子集 | 缺字段（同上）；凭证入库语义待裁决 §5-1 |
| 连接测试 | `POST /admin/settings/oss/test`，body `OSSConnectionTestInput` → `{ok,message,testedAt,testedDigest}` | `testStorageConnection()` 端口 → `POST /assets/admin/storage/test`，body `{}`，响应 `{probe: AdminStorageProbe{OK,Message,TestedAt,Digest,Bytes,Reason}}` | 路由已存在；probe DTO 已含 testedAt/digest/bytes/reason | 部分：测试入参字段子集；历史 testedAt/testedDigest 回显缺口（设计 §3 不持久化） |
| 凭证录入 / 留空保留 / 脱敏徽标 | 旧请求含 accessKeyId/accessKeySecret/sessionToken；响应 `hasAccessKeySecret/hasSessionToken` | 无（新设计凭证不进表单） | env-only 口径见 `storage-s3-construction-2026-12-18.md §1/§3` | 缺字段 + 裁决 §5-1 |
| 模式 / provider 选择与联动 | 旧请求 `provider` + `s3Preset`；响应回显厂商配置 | 无 provider 字段；无预设联动 | `storage.system` 形状不含 provider（registry 注释 221-222） | 缺能力包合同 + 裁决 §5-2 |
| 草稿脏状态离开保护 | 纯前端交互（旧无后端调用） | 无 dirty 判定 / 无导航守卫 | 不涉及后端 | 缺基础设施端口（admin 域脏状态 hook） |
| 撤销调整 / 刷新确认 | 纯前端交互 | 无 reset 动作；保存后 reload | 不涉及后端 | 缺基础设施端口 |
| 保存回读一致校验 | 旧前端比对回读 setting 与 payload；后端回写 `{setting}` | 保存成功 reload，无字段级比对 | 后端 CAS revision 兜底 | 缺字段（回读基线形状）/ 校验策略待裁决 §5-1 |
| 品牌前缀快捷 | 纯前端（读外观 brandSlug 回填 pathPrefix） | 无品牌标识端口 | 不涉及后端 | 缺基础设施端口 |
| allowUserS3 开关 | 旧平台设置字段；响应 `allowUserS3` | 独立对象 `storage-access`，`allowUserS3` switch；`ALLOW_USER_S3_MAPPER` 标量 bool | 后端 policy 键 `allow_user_s3` 已接 | 已复刻；页面归属裁决 §5-3 |

### 1B.2 后台「存储资源」面板

| 控件 / 动作 | 旧后端接口 | 新项目前端对应 | 新项目后端路由 / 合同现状 | 缺口归属 |
| --- | --- | --- | --- | --- |
| 统计卡 | `GET /admin/storage/stats` → `{stats: AdminStorageStats{resourceCount,readyCount,logicalBytes,physicalBytes,localBytes,remoteBytes,byKind[],byProvider[],offload{...}}}` | `storageStats()` 端口 → `GET /assets/admin/resources/stats` → `{stats: AdminStorageStats{TotalResources,TotalStoredBytes,ByKind,ByLocation,PendingOffload,FailedDeletion}}` | 路由已存在；聚合形状与旧不同 | 缺字段（readyCount/logical/physical/local/remote/byProvider/offload 明细）；口径对齐 §5-5 |
| 资源列表 + 筛选 | `GET /admin/resources?keyword&kind&status&provider&user|userId&page&pageSize` → `{items,total,page,pageSize}` | `listStorageResources(query)` → `GET /assets/admin/resources?keyword&kind&location&state&sort&user_id&project_id&canvas_id&scope_type&scope_id&page&page_size` | 路由已存在；filter 合同含 project/canvas/scope/sort（比旧细） | 缺字段（provider 六类、status 四态、live2d）；location/state 与旧 provider/status 映射待 02 核 |
| 批量删除 | `POST /admin/resources/delete`，body `{resourceIds}` → `{deleted[], blocked[]{id,reason,references[]{kind,id,title}}}` | `deleteStorageResources(ids)` → `POST /assets/admin/resources/delete`，body `{resource_ids}` → `{Deleted[],Failed[],Referenced[],NotFound[]}` | 路由已存在；仲裁三分组已接 | 缺字段：被引用方明细（旧 references kind/id/title），新 Referenced 仅 ID |
| 行预览（取字节） | `GET /admin/resources/:id/file` → 原始字节 blob | `readStorageResourceFile(id)` → `GET /assets/admin/resources/:id/file` → Blob；对象 URL 生命周期在预览 hook | 路由已存在 | 已复刻 |
| 行下载（blob + saveAs） | `GET /admin/resources/:id/file?download=1` → blob；文件名回退 objectKey | 预览弹窗内下载链接（object URL）；无独立下载动作/loading | 同上 | 缺基础设施端口（下载流/文件名）；旧 `?download=1` 语义新后端是否支持待 02 核 |
| offload / 删除失败告警条 | `GET /admin/storage/stats` 响应 `offload{pending,pendingBytes,failed,oldestPending,lastErrorCode}` | 仅 pendingOffload/failedDeletion 计数卡 | 新 stats DTO 无 offload 明细字段 | 缺字段 + 缺能力包合同（offload 聚合投影） |
| 行状态徽标 / 厂商 / 规格 / 对象名 | 旧行字段 `status/provider/width/height/durationMs/objectKey/mimeType/physicalBytes` | 新行 DTO `AssetsResource`（ID/UserID/Kind/ObjectKey/StoredBytes/StorageLocation/Width/Height/DurationMillis/TrashedAt/DeletionPending/DeletionError…）；渲染仅用 id/user/kind/location/size/time | 后端行 DTO 已有宽高/时长/对象键/位置/删除态 | 缺字段（状态枚举、provider、mimeType、physicalBytes）；渲染层未消费已有字段 |
| 行内删除 | 同批量删除端点（单 ID 调用） | 无行内删除按钮 | 同上 | 缺基础设施端口（行内动作接线） |

### 1B.3 后台用户详情「用户存储」面板

| 控件 / 动作 | 旧后端接口 | 新项目前端对应 | 新项目后端路由 / 合同现状 | 缺口归属 |
| --- | --- | --- | --- | --- |
| 用户存储汇总（用量 + grants） | `GET /admin/users/:id/storage` → `{usage: AccountFileStorageUsage, grants: UserStorageGrant[]}` | 无；`AdminUserDetailView` 无 storage/quota/grant 字段 | 前端装配未见接线；后端路由存在性由 02 终核 | 缺基础设施端口 + 缺能力包合同（路由终核归 02） |
| 扩容授予 | `POST /admin/users/:id/storage-grants`，body `{bytes,durationDays,note}` → `{grant: UserStorageGrant}` | 无 | 前端装配未见接线；后端路由存在性由 02 终核 | 缺能力包合同（路由终核归 02） |
| 撤销授予（必填原因） | `POST /admin/storage-grants/:id/revoke`，body `{reason}` → `{grant}` | 无 | 前端装配未见接线；后端路由存在性由 02 终核 | 缺能力包合同（路由终核归 02） |
| 配额 / 宽限期读模型 | 旧 `usage{usedBytes,totalBytes,baseBytes,purchasedBytes,nextExpiresAt,overLimit,overLimitSince,readOnlyAt,readOnly}` | 新仓 assets `AssetQuotaPort.status()` → `GET /assets/quota` → `{quota: AssetsQuotaStatus{UsedBytes,ReservedBytes,GrantedBytes,DailyUsedBytes,DailyBudgetBytes,OverLimitSince,OverLimit,GraceExpired}}` | 路由已存在；字段语义与旧 usage 不完全对齐 | 缺能力包合同（管理面用户存储汇总）；口径映射待 02 核 |
| 限额 / allowUserS3 上下文展示 | 旧响应体携带全局容量与平台开关 | 无 | `allow_user_s3` 仅 admin 设置可写 | 缺字段（汇总 DTO 上下文） |

### 1B.4 用户侧「我的 OSS 存储」设置页 + account 面板

| 控件 / 动作 | 旧后端接口 | 新项目前端对应 | 新项目后端路由 / 合同现状 | 缺口归属 |
| --- | --- | --- | --- | --- |
| 读取个人 OSS 配置 | `GET /settings/oss` → `{setting: UserOSSSetting}` | 无（`StoragePane` 外壳不调端口） | 前端装配未见接线；后端路由存在性由 02 终核 | 缺基础设施端口 + 缺能力包合同（路由终核归 02） |
| 保存个人 OSS | `PATCH /settings/oss`，body `UserOSSSettingInput` → `{setting}` | 无（保存按钮 disabled） | 前端装配未见接线；后端路由存在性由 02 终核 | 缺端口 + 缺合同（路由终核归 02） |
| 个人连接测试 | `POST /settings/oss/test`，body `OSSConnectionTestInput` → `OSSConnectionTestResult` | 无 | 前端装配未见接线；后端路由存在性由 02 终核 | 缺端口 + 缺合同（路由终核归 02） |
| provider / 预设 / 接入字段 | 旧请求体字段见 §1.4 行 4–5 | 外壳六纯输入框 | 无用户 OSS 设置形状 | 缺字段 + 缺合同 |
| allowUserS3 门控 | 平台开关随 `/settings/oss` 响应下发；保存侧二次校验 | 无门控读取/校验 | 无下发链路 | 缺合同 + 缺端口 |
| 用量 / 扩容记录入口 | `GET /resources/storage-usage` → `{usage}`；`GET /resources/storage-grants` → `{grants[]}` | 无（account 钱包面板无存储用量块） | 前端装配未见接线；后端路由存在性由 02 终核（assets 自助轴不含 usage/grants） | 缺端口 + 缺合同（路由终核归 02） |

---

## 2 旧项目表单字段全量清单

### 2.1 后台「存储服务」配置页字段（`OSSFormValues` / `StoragePayload`）

证据：`storage-settings-model.ts:11-49`；校验 `144-179`；默认值 `51-70`；后端请求 DTO `internal/storage/application_ports.go:126-144`；Settings 结构 `internal/storage/settings.go:18-38`。

| 字段名（线格式） | 控件类型 | 必填 | 默认值 | 校验规则 | 脱敏 / 只读规则 | 文案含义 / 说明 | 证据 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `mode`（隐藏） | hidden Input（本地状态） | — | `local` | 由 `enabled` 推导：`enabled=false` → local | — | 选择新资源存储位置；切厂商走 `providerDraftValues` 带默认值 | `storage-settings-page.tsx:436-438`；`model.ts:53,72-105` |
| `enabled` | （服务端布尔，由 mode 推导） | — | — | `mode==='local'` → false | — | 平台是否启用对象存储；local 模式不迁移已有资源 | `model.ts:116`；`settings.go:20` |
| `provider` | 厂商选择卡片组（radio 语义） | 非 local 必填 | `aliyun`（后端兜底） | 取值 local/aliyun/tencent/qiniu/volcengine/s3 | — | 存储厂商；不同厂商字段标签与 Endpoint/Region 占位不同 | `page.tsx:34-41`；`model.ts:109,194`；`settings.go:21` |
| `publicBaseUrl` | 文本 Input（url inputMode） | local 模式必填 | 空 | http/https 协议；hostname 非空；不含 query/fragment；pathname 不以 `/api` 结尾；允许本机/局域网/HTTP | 普通文本 | 本地模式浏览器访问根地址，用于生成本地资源短时签名链接；不带 `/api`、查询参数或片段 | `page.tsx:440-460`；`model.ts:168-179`；`settings.go:28` |
| `region` | 文本 Input | s3 / volcengine 必填；tencent/qiniu 可由 Endpoint 留空 | 空 | s3 必填 Region；volcengine 必填 Region 且地域正则 `^[a-z0-9]+(?:-[a-z0-9]+)+$`；火山域名/地域正则校验 | 普通文本 | 云厂商控制台地域；tencent/volcengine 留空 Endpoint 时由 Region 生成 | `page.tsx:489-516`；`model.ts:148-160`；`oss-settings.ts:75-85` |
| `endpoint` | 文本 Input（url inputMode） | 对象模式必填 | 空 | 必须 http/https 完整地址；按厂商给错误文案；volcengine 原生域名换算 tos-s3 | 普通文本 | 服务端写入出口；与 CDN 读取出口分离 | `page.tsx:536-564`；`model.ts:148-161,238-245` |
| `bucket` | 文本 Input | 对象模式必填 | 空 | 非空；trim | 普通文本 | 对象存储容器名 | `page.tsx:517-519`；`model.ts:112,147` |
| `pathPrefix` | 文本 Input + 「使用品牌标识」按钮 | 否 | `DEFAULT_OSS_PATH_PREFIX="open-ai-canvas"` | 保存时去除首尾斜杠；可回填外观 brandSlug | 普通文本 | 隔离当前应用写入的对象目录；品牌标识按钮一键回填 | `page.tsx:520-529`；`model.ts:129`；`oss-settings.ts:5` |
| `cdnBaseUrl` | 文本 Input（url inputMode） | 否 | 空 | 若填：http/https 根地址；无 username/password；无 path/query/fragment；去尾斜杠 | 普通文本 | CDN / 绑定域名读取出口；只填域名根地址，不含路径/查询/认证 | `page.tsx:565-571`；`model.ts:120,162,247-254` |
| `cdnAuthMode` | Select（三态） | 否 | `""`（未配置，回源或按兜底策略） | 取值 `""` / `public` / `qiniu`；`qiniu` 仅七牛私有下载签名 | — | CDN 访问鉴权；阿里云/腾讯云/火山私有 CDN 暂不自动签名 | `page.tsx:572-580`；`model.ts:17,121` |
| `requireCDN` | Switch（严格 / 允许回源） | 否 | `false` | 布尔 | — | 开启后 CDN 鉴权配置不完整时直接失败，不静默回源 | `page.tsx:581-583`；`model.ts:18,122` |
| `allowPrivateProxy` | Switch（允许 / 禁止） | 否 | `false` | 布尔 | — | 仅允许服务端向第三方模型提交参考素材时读取私有源站；浏览器展示/复制/下载/本地处理始终直连 OSS/CDN，不经平台中转媒体正文 | `page.tsx:584-591`；`model.ts:19,123` |
| `accessKeyId` | 文本 Input（autoComplete off） | 对象模式必填 | 空 | 非空；trim；标签随厂商切换（tencent SecretId / qiniu AccessKey / volcengine Access Key ID / aliyun AccessKey ID） | 普通文本（回显已存值） | 厂商访问密钥 ID | `page.tsx:598-600`；`model.ts:125,163,230-232` |
| `accessKeySecret` | Password Input（autoComplete new-password） | 新填或换厂商时必填 | 空（永不回显） | 非空条件：当前厂商已存密钥 `hasAccessKeySecret` 可留空；否则必填；trim | 密码框；留空保留原密钥；标签带「已配置密钥」标识 | 厂商访问密钥 Secret；切换厂商不能复用另一厂商 Secret | `page.tsx:601-603`；`model.ts:126,164,234-236` |
| `sessionToken` | Password Input（autoComplete new-password） | 否（仅 s3 展示） | 空（永不回显） | volcengine 强制清空；留空保留当前 Token；trim | 密码框；留空保留 | 临时凭证 Session Token | `page.tsx:604-612`；`model.ts:127,131` |
| `s3Preset` | Select（五预设） | 否 | `custom` | 取值 aws/r2/b2/rustfs/custom；切换预设回填 region/endpoint 提示 | — | S3 预设快速填写 Region/Endpoint；自定义填兼容 S3 根 URL | `page.tsx:476-487`；`model.ts:25,130`；`oss-settings.ts:30-64` |
| `pathStyle` | Switch（强制 / 自动） | 否 | `false`（volcengine 强制 false） | 布尔；volcengine 不支持 path-style | — | 开启强制 path-style；关闭由后端按 Endpoint 自动选择 | `page.tsx:614-618`；`model.ts:26,131` |
| `allowUserS3` | Switch（允许 / 不允许） | 否 | `false` | 布尔 | — | 允许用户配置个人 S3 兼容存储；个人配置停用仍回退平台存储 | `page.tsx:631-636`；`model.ts:27,132` |
| 响应徽标字段 `testedAt` / `testedDigest` | 只读徽标（不进表单草稿） | — | 空 | 加载时回显已存配置测试结论；连接字段变更置 stale | 只读 | 测试通过时间 + 配置摘要；stale 提示「配置已变化，请重新测试」 | `page.tsx:73,154,217,657-662`；`auth.ts:319-320` |

### 2.2 用户侧「我的 OSS 存储」表单字段（`OSSFormValues`）

证据：`user-oss-settings-form.tsx:15-31`；默认/回显 `303-321`；校验 `118-121`；请求 `resources.ts:56-62`。

| 字段名（线格式） | 控件类型 | 必填 | 默认值 | 校验规则 | 脱敏 / 只读规则 | 文案含义 / 说明 | 证据 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `enabled` | Switch（开 / 关） | 否 | 服务端值 | 布尔；保存时 `enabled && provider==='s3' && !allowUserS3` 拒绝 | — | 启用个人 OSS；停用回退平台存储 | `form.tsx:151-153,79`；`resources.ts:31` |
| `provider` | Select（五厂商） | 必填 | `aliyun` | 取值 aliyun/tencent/qiniu/volcengine/s3；切换厂商清空接入字段；allowUserS3=false 时 S3 选项 disabled | — | 个人存储厂商选择 | `form.tsx:154-181,161`；`resources.ts:32` |
| `s3Preset` | Select（五预设，仅 s3） | 否 | `custom` | 取值 aws/r2/b2/rustfs/custom；联动回填 region/endpoint | — | S3 预设 | `form.tsx:182-186`；`oss-settings.ts:30-36` |
| `region` | 文本 Input | 否 | 空 | 回填预设地域；trim | 普通文本 | 厂商地域 | `form.tsx:187-189`；`resources.ts:34` |
| `endpoint` | 文本 Input（url） | 否 | 空 | trim；预设/厂商占位提示 | 普通文本 | 服务端写入出口 | `form.tsx:190-211`；`resources.ts:35` |
| `cdnBaseUrl` | 文本 Input（url） | 否 | 空 | `type: url` 校验；trim | 普通文本 | CDN / 绑定域名 | `form.tsx:212-220`；`resources.ts:36` |
| `cdnAuthMode` | Select（三态；qiniu 仅 qiniu 可选） | 否 | `""` | `""`/`public`/`qiniu` | — | CDN 鉴权模式 | `form.tsx:221-229`；`resources.ts:37` |
| `requireCDN` | Switch | 否 | `false` | 布尔 | — | 严格走 CDN | `form.tsx:230-232`；`resources.ts:39` |
| `allowPrivateProxy` | Switch | 否 | `false` | 布尔 | — | 允许模型输入代理读取私有源站 | `form.tsx:233-235`；`resources.ts:40` |
| `bucket` | 文本 Input | 否 | 空 | 回填厂商占位 | 普通文本 | 存储桶名 | `form.tsx:236-238`；`resources.ts:38` |
| `pathPrefix` | 文本 Input | 否 | `DEFAULT_OSS_PATH_PREFIX` | 回填默认前缀 | 普通文本 | 对象目录前缀 | `form.tsx:239-241`；`resources.ts:48` |
| `accessKeyId` | 文本 Input | 否 | 空 | 标签随厂商切换；trim | 普通文本 | 密钥 ID | `form.tsx:242-248`；`resources.ts:41` |
| `accessKeySecret` | Password Input | 否 | 空（永不回显） | 留空保留；标签带保留提示 | 密码框；留空保留 | 密钥 Secret | `form.tsx:249-265`；`resources.ts:42` |
| `sessionToken` | Password Input（仅 s3） | 否 | 空（永不回显） | 留空保留 | 密码框；留空保留 | 临时凭证 | `form.tsx:268-270`；`resources.ts:43-44` |
| `pathStyle` | Switch（仅 s3） | 否 | `false` | 布尔 | — | 强制 path-style | `form.tsx:271-273`；`resources.ts:45` |
| 响应徽标 `hasAccessKeySecret` / `hasSessionToken` / `testedAt` / `testedDigest` / `updatedAt` | 只读 Tag / 徽标 / 保存时间 | — | 空 | 加载回显；密钥加密/缺失 Tag；测试通过时间；最近保存时间 | 只读 | 密钥状态、测试结论、保存时间展示 | `form.tsx:144-146,64,101,280,296-301`；`resources.ts:42-53` |

### 2.3 后台用户存储面板 — grant 记录字段（`UserStorageGrant`）

证据：`storage-grants.ts:4-22`；旧模型 `internal/model/models_storage.go:14-36`；面板列 `admin-user-storage-panel.tsx:117-140`。

| 字段名（线格式） | 类型 | 展示含义 | 证据 |
| --- | --- | --- | --- |
| `id` | string | 记录 ID；撤销操作目标 | `storage-grants.ts:5` |
| `userId` | string | 归属用户 | `storage-grants.ts:6` |
| `source` | `"payment"` \| `"admin"` \| string | 来源；admin 显示「管理员赠送」，payment 显示 productName | `storage-grants.ts:7`；面板 `119` |
| `paymentOrderId` | string? | 关联支付订单 | `storage-grants.ts:8` |
| `productId` / `productName` | string? | 套餐产品 ID / 名称（来源展示优先） | `storage-grants.ts:9-10` |
| `bytes` | int64 | 授予容量（展示 `+N` 格式化） | `storage-grants.ts:11`；面板 `120` |
| `durationDays` | int | 有效天数；0 永久 | `storage-grants.ts:12`；面板 `121` |
| `startsAt` | RFC3339 string | 生效时间 | `storage-grants.ts:13`；面板 `118` |
| `expiresAt` | RFC3339 string? | 到期时间；空=永久有效 | `storage-grants.ts:15`；面板 `121` |
| `revokedAt` | RFC3339 string? | 撤销时间；非空展示「已撤销」 | `storage-grants.ts:16`；面板 `126` |
| `revokedBy` | string? | 撤销操作人 | `storage-grants.ts:17` |
| `revokeReason` | string? | 撤销原因；备注列展示「撤销：…」 | `storage-grants.ts:18`；面板 `128` |
| `note` | string? | 授予备注（≤500） | `storage-grants.ts:19`；面板 `103-105,128` |
| `createdBy` | string? | 创建人 | `storage-grants.ts:20` |
| `createdAt` | RFC3339 string | 记录创建时间 | `storage-grants.ts:21` |

用量字段（`AccountFileStorageUsage`）：`usedBytes` / `totalBytes` / `baseBytes` / `purchasedBytes` / `nextExpiresAt?` / `overLimit` / `overLimitSince?` / `readOnlyAt?` / `readOnly`（证据 `resources.ts:64-75`；计量 `account-storage-usage.ts:51-75`）。

---

## 3 旧项目端点与表清单

### 3.1 后端端点（旧仓）

#### 3.1.1 后台管理面

| 方法 | 路径 | 请求字段 | 响应字段 | Handler / 服务证据 |
| --- | --- | --- | --- | --- |
| GET | `/admin/settings/oss` | — | `{setting: AdminOSSSetting}`（§2.1 字段 + testedAt/testedDigest/historyCount/referencedResourceCount/updatedBy/createdAt/updatedAt） | `admin_setting_routes.go:20-32`；前端 `auth.ts:661-663` |
| PATCH | `/admin/settings/oss` | `StoragePayload`（§2.1）；Body 上限 64KB | `{setting: AdminOSSSetting}` | `admin_setting_routes.go:33-51`；前端 `auth.ts:665-667` |
| POST | `/admin/settings/oss/test` | `OSSConnectionTestInput`（provider/s3Preset/region/endpoint/cdnBaseUrl/bucket/accessKeyId/accessKeySecret/sessionToken/pathPrefix/pathStyle）；限流 6 次/分钟；Body 上限 64KB | `OSSConnectionTestResult{ok,message,testedAt,testedDigest}` | `admin_setting_routes.go:52-73`；前端 `auth.ts:669-671`；`oss-settings.ts:7-28` |
| GET | `/admin/storage/stats` | — | `{stats: AdminStorageStats{resourceCount,readyCount,logicalBytes,physicalBytes,localBytes,remoteBytes,byKind[],byProvider[],offload{ pending,pendingBytes,failed,oldestPending?,lastErrorCode? }}}` | `admin_storage.go:33-45`；前端 `admin-storage.ts:88-91,36-54` |
| GET | `/admin/resources` | query：`keyword` `kind` `status` `provider` `user`|`userId` `page` `pageSize`（默认 20） | `AdminResourcePage{items: AdminStorageResource[],total,page,pageSize}`；行字段 §1.2 行 8 | `admin_storage.go:47-71`；前端 `admin-storage.ts:84-86,3-28` |
| POST | `/admin/resources/delete` | `{resourceIds: string[]}` | `AdminResourceDeleteResult{deleted[], blocked[]{id,reason,references[]{kind,id,title}}}` | `admin_storage.go:14-31`；前端 `admin-storage.ts:93-95,73-82` |
| GET | `/admin/resources/:id/file` | query：`download=1`（attachment  disposition）；Range 头 | 原始字节 blob（private, no-cache） | `admin_storage.go:73-89`；前端 `admin-storage.ts:97-115` |
| GET | `/admin/users/:id/storage` | — | `AdminUserStorage{usage: AccountFileStorageUsage, grants: UserStorageGrant[]}` | `storage_grants.go:26-38`；前端 `storage-grants.ts:33-35` |
| POST | `/admin/users/:id/storage-grants` | `{bytes: int64, durationDays: int, note?: string}`；Body 上限 16KB | `{grant: UserStorageGrant}` | `storage_grants.go:39-57`；前端 `storage-grants.ts:37-39`；请求 DTO `storage/quota.go:36-40` |
| POST | `/admin/storage-grants/:id/revoke` | `{reason: string}`；Body 上限 16KB | `{grant: UserStorageGrant}` | `storage_grants.go:58-76`；前端 `storage-grants.ts:41-43`；请求 DTO `storage/quota.go:42-44` |

#### 3.1.2 用户自助面

| 方法 | 路径 | 请求字段 | 响应字段 | Handler / 服务证据 |
| --- | --- | --- | --- | --- |
| GET | `/settings/oss` | — | `{setting: UserOSSSetting}`（§2.2 字段 + testedAt/testedDigest/historyCount/referencedResourceCount/updatedAt） | `user_data.go:55-67`；前端 `resources.ts:230-232,30-54` |
| PATCH | `/settings/oss` | `UserOSSSettingInput`（§2.2）；Body 上限 64KB | `{setting: UserOSSSetting}` | `user_data.go:68-86`；前端 `resources.ts:234-236,56-62` |
| POST | `/settings/oss/test` | `OSSConnectionTestInput`；限流 6 次/分钟；Body 上限 64KB | `OSSConnectionTestResult{ok,message,testedAt,testedDigest}` | `user_data.go:87-108`；前端 `resources.ts:238-240` |
| GET | `/resources/storage-usage` | — | `{usage: AccountFileStorageUsage{usedBytes,totalBytes,baseBytes,purchasedBytes,nextExpiresAt?,overLimit,overLimitSince?,readOnlyAt?,readOnly}}` | `user_data.go:130-142`；前端 `resources.ts:242-244,64-75` |
| GET | `/resources/storage-grants` | — | `{grants: UserStorageGrant[]}` | `storage_grants.go:13-25`；前端 `storage-grants.ts:29-31` |

### 3.2 旧数据表（支撑上述页面）

| 表 / 模型 | 用途 | 关键字段 | 证据 |
| --- | --- | --- | --- |
| `system_settings`（`SystemSetting`） | 平台键值设置（含 OSS 配置 / 策略键） | `Key` PK、`ValueJSON` text、`UpdatedBy`、`CreatedAt`、`UpdatedAt` | `internal/model/models_platform.go:21-27` |
| `user_oss_settings`（`UserOSSSetting`） | 个人 OSS 配置 | `ID` PK、`UserID`、`Enabled`、`ValueJSON` text、`CreatedAt`、`UpdatedAt` | `models_platform.go:122-129` |
| `storage_locations`（`StorageLocation`） | 不可变对象存储地址（凭证可轮换，资源引用 location ID） | `ID`、`Scope`、`OwnerID`、`Provider`、`LocationDigest`、`ValueJSON`、`TestedDigest`、`TestedAt`、`Active`、`CreatedAt`、`UpdatedAt` | `models_platform.go:133-145` |
| `user_storage_grants`（`UserStorageGrant`） | 扩容授予记录（§2.3 全字段） | 见 §2.3；含过期/撤销索引 | `internal/model/models_storage.go:14-36` |
| `user_storage_states`（`UserStorageState`） | 用户超额观察起点 | `UserID` PK、`OverLimitSince`、`UpdatedAt` | `models_storage.go:38-41`；表名映射 `cmd/migrate-sqlite-postgres/main.go:413` |
| `resources`（`Resource`） | 资源主行（面板列表/预览/删除来源） | `ID`、`UserID`、`Kind`、`Status`、`Provider`、`Endpoint`、`Bucket`、`ObjectKey`、`PublicURL`、`MimeType`、`Size`、`StoredBytes`、`Width`、`Height`、`DurationMs`、`ETag`、`PlaybackStatus`、`PlaybackObjectKey`、`PlaybackError`、`Thumbnail*`、`UploadKey`、`Error`、`CreatedAt`、`UpdatedAt` | `internal/model/models_project.go:39-76` |
| `resource_offload_jobs`（`ResourceOffloadJob`） | 对象存储写入失败后先落本地、等待补传的作品 | `ID`、`UserID`、`ResourceID`、`TaskID`、`Size`、`LocalObjectKey`、`TargetProvider/Endpoint/Bucket/StorageSettingID/ObjectKey`、`Status`、`Attempts`、`LastErrorCode`、`LastError`、`NextAttemptAt`、`LeaseOwner/ExpiresAt`、`LocalPlaybackKey`、`LocalDeleteAfter`、`LocalDeletedAt`、`CreatedAt`、`UpdatedAt` | `internal/model/models_resource_offload.go:20-45` |
| `resource_deletion_jobs`（`ResourceDeletionJob`） | 数据库删除与物理对象清理之间的持久交接 | `ID`、`UserID`、`ResourceID`、`Provider`、`Endpoint`、`Bucket`、`StorageSettingID`、`ObjectKey`、`Status`、`Attempts`、`LastError`、`NextAttemptAt`、`LeaseOwner/ExpiresAt`、`CreatedAt`、`UpdatedAt` | `models_project.go:78-98` |
| `user_daily_upload_usages`（`UserDailyUploadUsage`） | 用户每日上传用量 | `ID`、`UserID`、`Day`、`Bytes`、`CreatedAt`、`UpdatedAt` | `models_platform.go:147-154`；表名映射 `cmd/migrate-sqlite-postgres/main.go:428` |

---

## 4 新项目独有已有能力（复刻时不能丢的既有实现）

> 以下为新仓已经落地、且在旧仓形态之外的能力；差距补齐时必须保留，不得回退成旧实现。

1. **assets 能力包自助轴完整落地**：预留 / 分片 / 合并 / 直传登记、签出读 URL、回读密封描述符、删除、取消上传、本人列表 / 回收站、移入回收站 / 还原 / 彻底删除、文件夹目录、scope 绑定/解绑、媒体纯解析探测。证据：`web/src/capabilities/assets/ports.ts:58-147`。
2. **assets 管理面轴已接通**：跨用户分页查询、存储统计、仲裁批量删除（Deleted/Failed/Referenced/NotFound 分类）、平台存储连接自检（写→读回→删，结论不持久化，读回不一致 `read_back_mismatch`）、跨用户读取原始字节。证据：`ports.ts:153-167`；`adapter.ts:522-564`；`contracts.ts:104-108,312-326`。
3. **配额读模型已接入能力包**：`AssetQuotaPort.status()` → `GET /assets/quota`，返回已用 / 预留 / 授予 / 日用量 / 日预算 / 超额起点 / 超额 / 宽限期过期标志。证据：`ports.ts:50-52`；`contracts.ts:22-33`。
4. **policysettings 键级 CAS 写轴**：`storage.system`（对象）、`allow_user_s3`（标量 bool）、`auto_refund_enabled`（标量 bool）逐键 CAS 搬运；冲突返回 `conflict`；未接通返回 null/空，不造假回执。证据：`admin-capability-ports.ts:365-386,440-445`；`contracts.ts:20-35,124-143`。
5. **筛选轴比旧仓更细**：后端 filter 合同含 `project_id` / `canvas_id` / `scope_type` / `scope_id` / `sort` / `state` / `trashed`，scope 成对约束由后端裁决。证据：`contracts.ts:238-253`；`adapter.ts:788-805`；前端 `resource-query.ts:26-48`。
6. **对象 URL 生命周期收敛**：预览字节经设备下载轴创建/回收对象 URL，组件不直碰 `URL.*`；卸载时回收持有 URL。证据：`use-resource-preview.ts:19-53`。
7. **分类化写结果与空态外壳**：写操作回执 `{ok:true,key,revision}` 或 `{ok:false,kind,message}`，不用 boolean/null 含糊失败；端口未接通/分类失败时面板保持空态外壳，不造假数据。证据：`ports.ts:59-61,109-110`；`config-form.tsx:156-192`；`storage-resources-panel.tsx:131-147`。
8. **声明驱动注册表单一真源**：字段 / 列 / 动作 / 端口 / 路由 / 文案 key 全部从 admin 注册表派生；新增控件不得在视图层另写第二份映射。证据：`registry.ts:1-17,224-228,829-855,993-1009`。
9. **前端架构纪律已落地**：feature 六层依赖、端口边/门面边分流、IO 名册、Radix + shadcn 通吃（不引 antd）、主题 token 单一真源；补齐旧页内容时遵循 AGENTS.md §7，不复刻旧 antd 外观。证据：`AGENTS.md §7.1–7.5, §7.12–7.13`。
10. **探测结论不持久化的设计口径**：后台存储自检对当前活动驱动跑一轮写→读回→删，探测对象与结论不落库；读回不匹配以 `OK=false` + `Reason=read_back_mismatch` 上报。证据：`ports.ts:160-164`；`contracts.ts:319-326`；`storage-s3-construction-2026-12-18.md §3`。

---

## 5 待裁决 / 冲突点

1. **凭证入库 vs 只走 env**：旧平台 OSS 凭证可在后台表单录入并落库（`hasAccessKeySecret` 回显徽标、留空保留、SessionToken）；新设计凭证只走环境变量，不进后台表单（`registry.ts:220-223`；`storage-s3-construction-2026-12-18.md §1/§3`；债务台账 `storage-s3-debt-ledger-2026-12-18.md`）。**裁决问题**：旧表单凭证字段（含脱敏回显、留空保留语义）是否复刻？若保留，凭证入库链路与审计边界如何划定；若不保留，旧页对应控件在新仓直接标记为不做。
2. **6 供应商 vs local|s3**：旧平台/用户 OSS 支持 aliyun/tencent/qiniu/volcengine/s3 + local；新 `storage.system` 只表达 bucket/endpoint/cdn_base_url，provider 不入设置值（`registry.ts:221-222`）。**裁决问题**：是否需要多厂商目录与厂商专属默认值/校验？若需要，归哪个能力包（provider/logicalmodel 类）；若不需要，旧厂商卡片与联动文案确认为不做。**口径更新（2026-12-21）**：旧仓腾讯 COS、火山 TOS、七牛 Kodo、阿里云 OSS 及 CDN 鉴权、内网端点排除、region 归一化等均为**已上线验证过的实现**，无需以实测为前置门；Q3 推荐默认已改为保留 6 模式、以旧仓 `internal/storage` 为参考移植（按新仓架构重写为 `cmd/server/infra` 驱动与配置预设，不搬旧代码结构），S3 兼容仅作通用兜底。
3. **allowUserS3 页面归属**：旧合并在 OSS 配置页同一表单；新仓拆为 `storage` / `storage-access` 两个菜单对象（`registry.ts:829-855`）。**裁决问题**：验收形态是维持两对象，还是合并回一页两分区？
4. **探测结论持久化 vs 仅运行时**：旧 setting 携带 `testedAt/testedDigest` 并在加载时回显徽标；新 probe 结论不持久化（设计 §3）。**裁决问题**：加载态历史测试徽标缺口如何处理——不展示、由后端补存测试摘要、还是前端只展示本次会话结论？
5. **统计口径对齐**：旧区分 readyCount / logicalBytes / physicalBytes / localBytes / remoteBytes / byProvider；新为 totalResources / totalStoredBytes / byKind / byLocation / pendingOffload / failedDeletion。**裁决问题**：前端统计卡与后端聚合以哪套口径为准；旧 offload 明细（pending/pendingBytes/oldestPending/lastErrorCode/failed）是否需要在新仓重建聚合。
6. **配额 / 扩容能力包归属**：旧 grants 表 + 宽限期/只读逻辑由平台存储域承担；新仓 assets 有 quota 读模型，授予/撤销/记录链路缺失。**裁决问题**：扩容授予/撤销/grants 记录归哪个 capability（billing？assets？新建 capability？），宽限期与只读口径以旧实现还是新 quota DTO 为准。
7. **旧 RuntimePolicy 设置族是否保留**：旧后端 `RuntimePolicy`（传输超时 / 访问 URL TTL / 厂商访问 URL TTL / 最大缓冲上传 / 错误体上限）独立于 OSS 表单，走 `/admin/settings/runtime-policy` 族端点；新仓注册表有 `RUNTIME_POLICY_FIELDS`（JSON 文本字段）。**裁决问题**：该设置族是否在本次存储范围内补齐，还是另立条目；旧 OSS 页面本身未暴露这些字段。
8. **用户侧 OSS 合同整体缺失的承接方式**：旧 `/settings/oss` 三件套 + `/resources/storage-usage` + `/resources/storage-grants`；新仓 account 域无端口、无 DTO、无面板。**裁决问题**：先接 assets 能力包既有自助/配额轴，还是新建用户 OSS 合同；account 存储面板的字段范围按 §2.2 全量对齐还是先骨架后补。
9. **旧用户 OSS 私有代理 / CDN 鉴权语义**：旧 `allowPrivateProxy`（模型输入代理读取私有源站）、`cdnAuthMode`（public/qiniu）、`requireCDN`（严格不回源）属读取出口策略；新仓设置形状无对应字段。**裁决问题**：这些策略在新存储架构下是否仍有位置，归读取出口合同还是平台策略键。
