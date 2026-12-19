# 08 · 运行时策略 / 功能开关 / Agent 后台设置 / 运维：admin/settings 缺口侦察

> 侦察方式：只读静态代码分析（不改代码、不跑构建/测试、不 git 操作、不打开网页）。
> 旧仓 `F:\Trae projects\open-ai-canvas`（功能来源，只读）；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页；`feature_availability` 中的 ecommerce / ecommerceVideo 开关随整体缺口列出，但电商业务本身不在本报告结论内。
> 判据：「已实现」必须以后端路由/代码/测试与前端真实接线为准；宣传文档与前端占位外壳不算实现。不确定处显式标注「不确定/待确认」。

---

## 0. 结论摘要（先看）

1. **旧仓本领域是 12 组后台/账号设置面**：运行时策略（资源/存储/任务/Agent 预算）、功能开放开关、绘图引擎、模型响应拦截、LibTV 接入、系统更新、系统性能、Agent 调度配置、Agent 联网搜索（Tavily）、Agent 默认技能、RunningHub 工作流拉取、用户提示词偏好定制。其中前 10 组挂在 `/admin/...`（鉴权在服务层经 `RequireAdmin` 校验），后 2 组挂在用户 `/settings/...`（RunningHub 走 `RequireWorkflowPluginForUser`，提示词定制走登录态）。
2. **当前仓已建成的只有「policysettings 通用 KV 底座」**：`system_settings` 表 + 乐观并发 revision + 写入同事务审计 + 通用 `GET/PUT /admin/settings/{key}` 面（`backend/capability/policysettings/`、`assembly/slice1.go:204-210`、`migrations/00002_policysettings.sql:5-14`、`00013_policysettings.sql:8`）。已注册目录键仅覆盖退款/域名白名单/用户 S3/注册开关/workbench 开关/任务限额/affiliate 与存储桶（`api/contract.go:85-111`、`assembly/s2_settings.go:19-51`、`assembly/affiliate.go:38` 起）。
3. **逐项状态**：
   - **半实现**：运行时策略复合配置、功能开放开关（底座在，目录键/校验器/消费门禁/公开投影面缺）；绘图引擎、响应拦截、LibTV、Agent 调度、Agent 联网搜索、默认技能、RunningHub 拉取、提示词偏好——**后端主体缺失**，前端多为注册表占位外壳、端口回退 unavailable。
   - **缺失**：系统更新（hostupdate 集成）、系统性能快照与缓存清理，当前仓后端无对应能力包/端点/迁移，前端仅有禁用表单骨架。
4. **后端最缺包/子包**（详见 §4）：policysettings 复合键目录与校验扩展；Agent 调度运行态新包（`capability/agentruntime` 或 agentgateway 内 `scheduler` 子包）+ 两张表；技能默认能力包；响应拦截消费路径；systemupdate 能力包；observability 性能快照包；provider 内 RunningHub 协议；prompts 能力包与两张表。
5. **前端最缺实现/接线**（详见 §5）：admin 注册表 9 个占位配置对象的字段模型与旧形状不符且端口未接；`getPolicySetting/savePolicySetting` 仅映射 `storage.system`；account 的提示词偏好 / 提示词模板 / RunningHub / 功能开关四个面板无适配器；缺对应前端能力包。
6. **施工顺序**（详见 §6）：P0 复用 policysettings 注册复合键并接通通用面 → P1 Agent 调度/联网搜索/默认技能 + 拦截器接入错误投影 → P2 性能快照 / RunningHub 拉取 / 提示词模板 → P3 hostupdate 部署集成（先留端口）。

---

## 1. 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 后台「资源与策略」`web/src/pages/admin/settings/runtime-policy-settings-page.tsx`

| 功能/行为 | 证据（file:line / 符号） |
| --- | --- |
| 页面标题「资源与策略」，描述「账号配额、任务调度与请求安全策略」，分资源配额 / 存储 / 任务调度 / Agent 预算等分区 | `runtime-policy-settings-page.tsx:415,437,469`（`AdminPageFrame`）；后端策略结构见 `backend/internal/platform/runtime_policy.go:76-120`（`RuntimeResourcePolicy / RuntimeStoragePolicy / RuntimeTaskPolicy` 及 Agent 预算段） |
| 资源配额字段：单次上传 MB、生成文件 MB、每日上传 MB、存储 GB、结构化数据 MB、任务数据 GB、资产/画布/任务/API 日志计数上限、回收站保留天数 | `runtime_policy.go:76-88`（`RuntimeResourcePolicy`） |
| 存储策略字段：传输超时秒、访问 URL TTL、上游访问 URL TTL、不可寻址缓冲 MB、错误体 KB | `runtime_policy.go:90-96`（`RuntimeStoragePolicy`） |
| 任务/Agent 策略：Worker/渠道并发、各类型任务超时分钟、Agent 单步输出 token、单步墙钟、会话数、每步工具调用、每轮读调用、每轮步数、每会话/每用户排队消息上限 | `runtime_policy.go:98-120` |
| 读取 / 保存 / 重置 / 自用策略读取四条操作，经 `services/api/auth.ts` 中的 runtime policy 函数；后端对应 `AdminRuntimePolicySetting / UpdateRuntimePolicySetting / ResetRuntimePolicySetting / AdminSelfUseRuntimePolicy` | 路由证据见 §2.1；服务证据 `backend/internal/platform/runtime_policy.go:331`（`AdminRuntimePolicySetting`） |

### 1.2 后台「绘图引擎」`web/src/pages/admin/settings/drawing-engine-settings-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 引擎选择（excalidraw / tldraw）与 tldraw 许可证密钥录入；按 `isDrawingEngineAvailable` 判定当前引擎是否可用 | `drawing-engine-settings-page.tsx:6,13-19,135,138,162,172` |
| 读取 `getAdminDrawingEngineSetting()`、保存 `updateAdminDrawingEngineSetting()`，回填用户 store 引擎状态 | `drawing-engine-settings-page.tsx:8,57-58,62`；后端 `backend/internal/app/drawing_engine.go:50,57` |

### 1.3 后台「模型响应拦截」`web/src/pages/admin/settings/response-interception-settings-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 总开关 + 规则列表（`contains` 匹配文案 / `replace` 替换文案），规则增删改 | `services/api/response-interception.ts:3-11`；后端结构 `backend/internal/app/response_interception.go:22-30` |
| 读取 / 保存配置；后端在用户可见文案投影时逐条命中替换，不改上游原始内容 | `response-interception.ts:13-19`；`response_interception.go:81-103`（`InterceptResponseText / interceptResponseMessage`） |
| 校验：规则上限 100、匹配文案 ≤200 字符、替换文案 ≤500 字符，两端文案非空 | `response_interception.go:16-20,138-157` |

### 1.4 后台「LibTV」`web/src/pages/admin/settings/libtv-settings-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 启用开关、Token（密文保存，回读仅 `hasToken`）、连接测试、从 LibTV 项目导入画布 | `services/api/libtv.ts:4-11,61-75`；后端 `backend/internal/auth/libtv.go:21,180` |
| 导入结果：节点/连接数、跳过项、告警、多结果/陈旧/复用失败/占位/特殊转换计数 | `libtv.ts:13-59`；适配 `backend/internal/auth/libtv_adapter.go:86-171` |

### 1.5 后台「系统更新」`web/src/pages/admin/settings/system-update-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 更新状态读取（是否支持、是否连接、当前版本、最新发布、预检项、最近备份、回退版本、进行中操作与阶段日志） | `services/api/system-update.ts:21-78`；后端 `backend/internal/app/admin_update.go:12-17`（`UpdateManager` 端口） |
| 检查更新 / 开始更新（目标版本）/ 回退（原因）三类操作；未安装 updater 时返回 unsupported 状态 | `system-update.ts:80-94`；`admin_update.go:23-84` |

### 1.6 后台「系统性能」`web/src/pages/admin/settings/system-performance-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 主机（hostname/OS/arch/核数/GOMAXPROCS/PID/uptime/goroutine/活跃任务/负载）、内存（系统/堆/GC）、磁盘、数据库（驱动/连通/延迟/schema/连接池/PG 段）、Redis（模式/延迟/内存/策略/键/客户端/命中/淘汰/连接池/缓存组）、构建信息快照 | `services/api/system-performance.ts:21-109`；后端 `backend/internal/app/admin_system_performance.go:23-80` |
| 运行时缓存清理（按组删键） | `system-performance.ts:111-125`；后端 `backend/internal/handler/admin_system_performance.go:26` |

### 1.7 后台「Agent（beta）」`web/src/pages/admin/settings/agent-settings-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 调度配置四项：调度槽 `dispatchConcurrency`、执行器驻留会话上限 `maxResidentSessions`、用户驻留上限 `maxResidentPerUser`、画布驻留上限 `maxResidentPerCanvas`，带 revision 乐观并发 | `agent-settings-page.tsx:12-17`；`services/api/admin-agent-settings.ts:3-13`；后端 `backend/internal/app/agent_scheduler_policy.go:13-19` |
| Worker 状态列表：实例 ID、在线/就绪/降级/排空、原因、驻留/容量；15s 轮询刷新 | `agent-settings-page.tsx:26,43-56,103-115`；`admin-agent-settings.ts:14-23`；后端 `agent_scheduler_policy.go:62-75` |
| 校验：调度槽 1–16、驻留上限不小于调度槽、画布上限不大于驻留上限；脏状态/修订号展示 | `agent-settings-page.tsx:57-71,160,173` |
| 联网搜索分区（Tavily）与默认技能分区（见 1.8 / 1.9） | `agent-settings-page.tsx:176-181` |

### 1.8 后台「Agent 联网搜索 · Tavily」`web/src/pages/admin/settings/components/agent-web-search-section.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 启用开关、API Key 录入（留空保留、可清空）、`hasApiKey` 回显、revision 冲突保护；启用前必须已配 Key | `agent-web-search-section.tsx:15-35,60-78,84-100`；`admin-agent-settings.ts:25-38`；后端 `backend/internal/app/settings_agent_web_search.go:13-29,49-102` |
| 密钥加密落库；清空密钥联动关闭搜索 | `settings_agent_web_search.go:74-82`；`agent-web-search-section.tsx:89-98` |

### 1.9 后台「Agent 默认技能」`web/src/pages/admin/settings/components/agent-skill-defaults-section.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 作用域三档：`global`（画布和短剧）/ `canvas` / `drama`；行含技能、版本、位置、启停 | `agent-skill-defaults-section.tsx:10-14`；后端 `backend/internal/app/admin_agent_skill_defaults.go:18-24` |
| 视图附带技能名/版本标签/状态/文件数/字节数/上下文估算；总计只统计启用行 | `admin_agent_skill_defaults.go:27-49,61-100` |
| 技能搜索（公开、已启用）后追加；行内启停/排序/移除；revision 乐观并发；悬空引用（技能已删/停）保留行并暴露 | `agent-skill-defaults-section.tsx:32-69`；`admin_agent_skill_defaults.go:70-98` |

### 1.10 后台「功能开放」`web/src/pages/admin/components/feature-availability-panel.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 13 个可编辑开关：短剧创作、短剧工作台、图片生成、视频生成、电商 Agent、商品视频、插件中心、系统插件可见、任务中心、自定义渠道、积分计费、素材来源署名、前台模型目录 | `feature-availability-panel.tsx:16-29,53-67`；后端常量 `backend/internal/platform/feature_availability.go:18-31` |
| 分组：创作功能 / 插件与记录 / 模型与计费 / 页面辅助；父子开关依赖（电商 Agent 依赖图片生成、商品视频依赖视频生成）与「缺少依赖」部分可用态 | `feature-availability-panel.tsx:69-177,185-194,397-403` |
| 切换即保存；关闭积分计费 / 关闭前台模型需二次确认；保存后回读校验一致；未配置时展示系统默认徽标 | `feature-availability-panel.tsx:259-310,346-357,478-494` |
| 欢迎页开关 `welcomeEnabled` 由独立组件维护，同一份功能配置 | `settings/components/welcome-setting.tsx:7-45,61`；后端 `feature_availability.go:35-50` |

### 1.11 用户设置「RunningHub」`web/src/pages/settings/runninghub-settings-pane.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 配置 RunningHub 接入（BaseURL / API Key / 钱包 Key / 钱包开关），按 workflowId 拉取工作流参数，或按 webappId 拉取 App 参数；字段归一为输入源/角色/类型/必填/种子随机等 | `services/api/runninghub.ts:4-27`；后端 `backend/internal/app/runninghub_management.go:16-25,27-54,56-82` |
| 工作流字段分类：prompt / media / business / internal，标注可覆盖性与自动输入源 | `runninghub_management.go:145-244,246-324` |

### 1.12 用户设置「提示词偏好」`web/src/pages/settings/prompt-preferences-pane.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 按创作类型（operation）选择定制方式：继承 / 追加 / 重写；填写个人要求；模板更新后标记「已过时」 | 后端 `backend/internal/prompts/prompt_template.go:224-233,245-258`；模型 `backend/internal/model/models_project.go:435-445` |
| 读取偏好 / 保存定制 / 重置定制三条用户端点；占位符校验；个人要求长度校验 | `prompt_template.go:210-235,237-279,281-289,329-363`；路由 `backend/internal/handler/user_data.go:79-122` |

---

## 2. 旧后端 HTTP 端点 / 服务 / 表（file:line 证据）

> 路由总注册：`backend/internal/handler/api.go:12-75`（`RegisterCanvasAPI`，挂在 `/api`）。除 RunningHub / 提示词偏好外，本领域端点均经 `RequireAdmin` 鉴权。

### 2.1 端点清单

| 面 | 方法 + 路径 | handler 证据 | 服务/实现证据 | 持久化 |
| --- | --- | --- | --- | --- |
| 运行时策略 | `GET /admin/settings/runtime-policy` | `handler/admin_setting_routes.go:132-144` | `platform/runtime_policy.go:331` `AdminRuntimePolicySetting` | `system_settings` 键 `runtime_policy`（`runtime_policy.go:15`） |
| 运行时策略 · 自用 | `GET /admin/settings/runtime-policy/self-use` | `admin_setting_routes.go:145-157` | `platform/runtime_policy.go`（`AdminSelfUseRuntimePolicy`，经 `platform_bridge.go:101` 暴露） | 同上 |
| 运行时策略 · 保存 | `PUT /admin/settings/runtime-policy` | `admin_setting_routes.go:158-176` | `platform/runtime_policy.go`（`UpdateRuntimePolicySetting`） | 同上，写入同事务审计 |
| 运行时策略 · 重置 | `DELETE /admin/settings/runtime-policy` | `admin_setting_routes.go:177-189` | `platform/runtime_policy.go`（`ResetRuntimePolicySetting`） | 同上 |
| 绘图引擎 | `GET /admin/settings/drawing-engine` | `admin_setting_routes.go:101-113` | `app/drawing_engine.go:50` `AdminDrawingEngineSetting` | `system_settings` 键 `drawing_engine`（`drawing_engine.go:15`） |
| 绘图引擎 · 保存 | `PATCH /admin/settings/drawing-engine` | `admin_setting_routes.go:114-131` | `app/drawing_engine.go:57` `UpdateDrawingEngineSetting` | 同上，审计 `drawing_engine.update`（`drawing_engine.go:94`） |
| 功能开放 · 公开投影 | `GET /features`、`GET /public/welcome` | `handler/feature_availability.go:22,12` | `platform/feature_availability.go:80` `FeatureAvailability` | `system_settings` 键 `feature_availability`（`feature_availability.go:15`） |
| 功能开放 · 管理读 | `GET /admin/settings/features` | `feature_availability.go:35-47` | `feature_availability.go:88` `AdminFeatureAvailability` | 同上 |
| 功能开放 · 管理写 | `PATCH /admin/settings/features` | `feature_availability.go:49-66` | `feature_availability.go:95` `UpdateFeatureAvailability` | 同上，审计 `feature_availability.update`（`feature_availability.go:114`） |
| 功能门禁 | 服务内 `FeatureEnabled / RequireFeature` | — | `feature_availability.go:120-157,159-199` | 按开关拦截短剧/工作台/任务中心/积分/渠道/插件/素材署名/转写/图片/视频/电商 |
| Agent 调度 · 读 | `GET /admin/settings/agent-scheduler` | `handler/agent_scheduler.go:10-21` | `app/agent_scheduler_policy.go:30` `AdminAgentSchedulerSetting` | 表 `agent_scheduler_setting`（`model/agent_admission.go:8-17`） |
| Agent 调度 · 写 | `PUT /admin/settings/agent-scheduler` | `agent_scheduler.go:23-40` | `agent_scheduler_policy.go:38` `UpdateAgentSchedulerSetting` | 同上，CAS revision + 审计 + wake 事件（`repository/agent_admission.go:25-59`） |
| Agent 调度 · Worker 状态 | `GET /admin/settings/agent-scheduler/status` | `agent_scheduler.go:42-56` | `agent_scheduler_policy.go:62` `AdminAgentSchedulerStatus` | 表 `agent_runtime_instances`（`model/agent_scheduler.go:39-49`） |
| Agent 联网搜索 · 读 | `GET /admin/settings/agent-web-search` | `handler/agent_web_search.go:10-21` | `app/settings_agent_web_search.go:49` `AdminAgentWebSearchSetting` | `system_settings` 键 `agent_web_search`（`settings_agent_web_search.go:11`），密钥加密 |
| Agent 联网搜索 · 写 | `PUT /admin/settings/agent-web-search` | `agent_web_search.go:23-38` | `settings_agent_web_search.go:59` `UpdateAgentWebSearchSetting` | 同上，revision 冲突 409 |
| 默认技能 · 读 | `GET /admin/agent/skill-defaults` | `handler/admin_agent_skill_defaults.go:12-23` | `app/admin_agent_skill_defaults.go:53` `AdminAgentSkillDefaults` | 表 `agent_skill_defaults`（`model/agent_skills_config.go:7-17`）；修订号存 `system_settings` 键 `agent_skill_defaults_revision`（`repository/agent_skill_defaults.go:73`） |
| 默认技能 · 写 | `PUT /admin/agent/skill-defaults` | `admin_agent_skill_defaults.go:25-37` | `app/admin_agent_skill_defaults.go`（更新 + CAS，错误码 `agent_skill_defaults_invalid / _revision_conflict`） | 同上；另有表 `agent_conversation_skills`（迁移 v51，`database/agent_skills_config_test.go:18-23`） |
| 响应拦截 · 读 | `GET /admin/settings/response-interception` | `handler/response_interception.go:12-24` | `app/response_interception.go:36` `AdminResponseInterceptionSetting` | `system_settings` 键 `response_interception`（`response_interception.go:14`） |
| 响应拦截 · 写 | `PATCH /admin/settings/response-interception` | `response_interception.go:26-39` | `response_interception.go:47` `UpdateResponseInterceptionSetting` | 同上，审计 `response_interception.update`（`response_interception.go:74`） |
| LibTV · 读 | `GET /admin/settings/libtv` | `handler/libtv.go:13-24` | `auth/libtv.go:180` `AdminLibTVSetting` | `system_settings` 键 `libtv`（`auth/libtv.go:21`） |
| LibTV · 写 | `PATCH /admin/settings/libtv` | `libtv.go:26-43` | `auth/libtv.go`（更新，密钥密文） | 同上 |
| LibTV · 测试 | `POST /admin/settings/libtv/test` | `libtv.go:45-61` | `auth/libtv.go`（连通测试） | — |
| LibTV · 导入画布 | `POST /canvas-projects/:id/import/libtv` | `libtv.go:63-80` | `auth/libtv_adapter.go:86-171` | 节点/连接落画布项目 |
| 系统更新 · 状态 | `GET /admin/system-update` | `handler/admin_update.go:12-23` | `app/admin_update.go:23` `AdminUpdateStatus` | 无表；外部 `hostupdate.UpdateManager`（`admin_update.go:12-17`） |
| 系统更新 · 检查 | `POST /admin/system-update/check` | `admin_update.go:25-36` | `admin_update.go:37` `AdminCheckUpdate` | 同上 |
| 系统更新 · 开始 | `POST /admin/system-update/start` | `admin_update.go:38-57` | `admin_update.go:51` `AdminStartUpdate` | 同上 |
| 系统更新 · 回退 | `POST /admin/system-update/rollback` | `admin_update.go:59-80` | `admin_update.go:69` `AdminRollbackUpdate` | 同上 |
| 系统性能 · 快照 | `GET /admin/system-performance` | `handler/admin_system_performance.go:12-24` | `app/admin_system_performance.go:139` `AdminSystemPerformance` | 无设置表；DB 池统计经 `repository.DatabaseRuntimeStats`（`admin_system_performance.go:29`） |
| 系统性能 · 清缓存 | `POST /admin/system-performance/cache/clear` | `admin_system_performance.go:26-40` | `app/admin_system_performance.go`（运行时缓存清理） | — |
| RunningHub · 工作流 | `POST /runninghub/workflow-info` | `handler/runninghub.go:41` | `app/runninghub_management.go:27` `FetchRunningHubWorkflowInfo` | 无表；直连上游 RunningHub |
| RunningHub · App | `POST /runninghub/app-info` | `runninghub.go:42` | `runninghub_management.go:56` `FetchRunningHubAppInfo` | 同上 |
| 提示词偏好 · 读 | `GET /settings/prompt-templates` | `handler/user_data.go:79-91` | `prompts/prompt_template.go:210` `UserPromptPreferences` | 表 `prompt_templates`（`model/models_project.go:422-433`）+ 表 `user_prompt_customization`（`models_project.go:435-445`） |
| 提示词定制 · 写 | `PATCH /settings/prompt-templates/:operation` | `user_data.go:92-110` | `prompt_template.go:237` `UpdateUserPromptCustomization` | 同上 |
| 提示词定制 · 重置 | `DELETE /settings/prompt-templates/:operation` | `user_data.go:111-122` | `prompt_template.go:281` `ResetUserPromptCustomization` | 同上 |

### 2.2 表 / 模型汇总

| 表名 | 模型证据 | 用途 |
| --- | --- | --- |
| `system_settings` | `model/models_platform.go:21-27`（`SystemSetting{Key, ValueJSON, UpdatedBy, CreatedAt, UpdatedAt}`） | 运行时策略、绘图引擎、功能开放、响应拦截、LibTV、Agent 联网搜索、技能默认修订号等 KV 配置 |
| `agent_scheduler_setting` | `model/agent_admission.go:8-17`（单行 `ID=1`，并发/驻留上限/revision/审计人） | Agent 调度准入配置 |
| `agent_runtime_instances` | `model/agent_scheduler.go:39-49`（实例/驻留/容量/预约/派发/排队/排空/就绪状态/原因/应用修订号） | Worker 心跳与状态 |
| `agent_skill_defaults` | `model/agent_skills_config.go:7-17`（scope+skillId 唯一、版本、位置、启停、revision） | Agent 默认技能集合 |
| `agent_conversation_skills` | `database/agent_skills_config_test.go:23`（迁移 v51 建表） | 会话级技能挂载 |
| `prompt_templates` | `model/models_project.go:422-433`（operation+version 唯一、内容、输出类型、启停） | 提示词模板版本库 |
| `user_prompt_customization` | `model/models_project.go:435-445`（user+operation 唯一、模式、内容、基线模板 ID） | 用户提示词定制 |

---

## 3. 当前实现状态逐项对照（证据：当前仓代码 + 路由 / 测试）

### 3.1 已建成的底座（复用判断依据）

| 能力 | 当前仓证据 | 说明 |
| --- | --- | --- |
| 通用设置 KV 存取 | `backend/capability/policysettings/api/contract.go:19-30`（`Get/Set/Snapshot`）；`module.go:231-241,249-309,338-355`；`store/store.go`（`system_settings` 适配器） | 单键读、CAS 写、多键快照；值保留原始 JSON，类型解码归读取方 |
| 乐观并发 + 写入审计 | `module.go:266-300`（`expectedRevision`、同事务 `Audit.AppendTx`）；`api/deps.go:19-24,29-45`（`Values` 端口 + `Audit` 必需）；`migrations/00013_policysettings.sql:8`（`revision` 列） | 治理写入必须归因；审计落库与值写同事务 |
| 键目录与校验器 | `module.go:102-112`（内置 7 条规格：退款开关、域名白名单、用户 S3、注册开关、workbench.enabled、存储桶 + 存储 profile 前缀）；`module.go:472-527`（bool/strings/int/json/storage 五类校验）；`module.go:116-151`（构造时冻结目录，禁运行时注册） | 未注册键写入返回 `ErrUnknownKey`（`module.go:258-261`） |
| 已注入业务键 | `assembly/s2_settings.go:19-51`（`workbench.image.enabled`、`workbench.video.enabled`、`task.execution_timeout_seconds`、`task.max_concurrency`、`drama.enabled`）；`assembly/affiliate.go:38` 起（affiliate 策略键）；`assembly/slice1.go:314-325`（`wirePolicysettings` 合并规格） | 任务限额与 workbench 开关已有 typed 读取方 |
| 通用管理面 HTTP | `capability/policysettings/surface/http/handler.go:22,34-48,51-67,70-118`；`assembly/slice1.go:209-210`（挂载 `/admin/settings` 与 `/admin/settings/`） | `GET /admin/settings?key=` / `PUT /admin/settings/{key}?expected_revision=`；错误分类映射 `handler.go:155-174` |
| 审计能力 | `backend/capability/audit/`（journal / query / store / surface/http）；`assembly/slice1.go:202`（`/admin/audit`） | 设置写入审计已有落点 |
| 前端通用 KV 适配 | `web/src/capabilities/policysettings/adapter.ts:142-181`（`get/set`）；`contracts.ts:20-35`（wire DTO） | 仅协议翻译，不含业务规则 |

### 3.2 逐项对照

| # | 旧面 | 当前状态 | 当前仓证据与缺口说明 |
| --- | --- | --- | --- |
| 1 | 运行时策略复合配置（资源/存储/任务/Agent 预算） | **半实现** | 通用 KV 底座、CAS、审计、快照均在（见 3.1）；但 `runtime_policy` 键未进目录（`api/contract.go:85-111` 无此键），无复合结构校验器，无 `RuntimeResourcePolicy/Storage/Task/Agent` 类型读取器，旧 30+ 限额字段在当前仓无模型与消费方。任务侧仅 `task.execution_timeout_seconds / task.max_concurrency` 两条限额键已注册（`s2_settings.go:31-41`），旧仓的资源配额、存储 TTL、Agent 步/轮/会话预算均无对应。 |
| 2 | 功能开放开关（13 项 + 欢迎页） | **半实现** | KV 底座在；`feature_availability` 复合键未注册，无 `RequireFeature/FeatureEnabled` 门禁消费方，无公开 `/features` 投影端点，无父子开关依赖与部分可用态模型。当前仓开关仅 workbench 图片/视频、drama、任务限额、affiliate、退款/注册/域名白名单等（`contract.go:87-111`、`s2_settings.go:20-49`）。 |
| 3 | 绘图引擎默认引擎 + 许可证密钥 | **缺失** | 后端无 `drawing_engine` 键、无校验、无读取面；前端注册表有占位对象 `drawing-engine`（`features/admin/model/configs/registry.ts:506-517`）与简化字段（`registry.ts:64-68`：默认模型/并发/引擎 flags JSON），端口回退 unavailable（`api/unavailable-ports.ts:63-64`），未接真实 KV。 |
| 4 | 模型响应拦截规则 | **缺失** | 后端无 `response_interception` 键与校验器；无 `InterceptResponseText` 错误投影消费路径。前端占位 `response-interception`（`registry.ts:618-629`、字段 `registry.ts:126-129`），端口未接。 |
| 5 | LibTV 接入（开关/Token/测试/导入） | **缺失** | 后端无 `libtv` 键、无密钥密文、无测试端点、无导入适配；`capability/provider/` 各协议包无 LibTV 适配（provider 目录仅 text/image/audio/video/transport）。前端占位 `third-party`（`registry.ts:631-642`、字段 `registry.ts:131-134`），未接。 |
| 6 | 系统更新（状态/检查/开始/回退） | **缺失** | 当前仓后端无 hostupdate / updater manager 端口、无四个端点、无阶段日志模型；`cmd/server/infra/` 现有驱动为 storage/s3/localfs/smtp/redis/resp/database/memory_commander，无 updater 驱动。前端占位 `system-update`（`registry.ts:644-658`、字段 `registry.ts:136-139`），检查/回退动作禁用。 |
| 7 | 系统性能快照 + 缓存清理 | **缺失** | 当前仓无 observability/性能快照能力包；无主机/内存/磁盘/DB 池/Redis/构建信息聚合端点；无缓存清理端口。`cmd/server/infra/` 与 `foundation/` 无对应观测件。前端占位 `system-performance`（`registry.ts:660-671`、字段 `registry.ts:141-146`），清缓存动作禁用。 |
| 8 | Agent 调度配置（并发/驻留上限/revision） | **缺失** | `capability/agentgateway/` 仅负责调用方鉴权、委托签发、转发 B01 `/agent/*`、审批凭证与 owner 检查（`config.go:1-9` 包注释）；`operations/store/` 为工具调用日志台账（`migrations/00045_agentgateway.sql:3-26`），无调度配置表、无 Worker 心跳实例表、无准入限额读取面。当前仓迁移清单无 `agent_scheduler_setting / agent_runtime_instances`（`backend/migrations/` 全部文件名核对）。 |
| 9 | Agent 联网搜索（Tavily 密钥/开关/清空） | **缺失** | 后端无 `agent_web_search` 键、无密钥加密落库、无启用前必配 Key 校验；agentgateway 配置不含搜索凭证。前端占位 `agent` 对象内含 `webSearch/defaultSkills` 字段（`registry.ts:84-91,545-556`），端口未接。 |
| 10 | Agent 默认技能集合（作用域/版本/排序/启停/估算） | **缺失** | 当前仓无 `agent_skill_defaults / agent_conversation_skills` 表与迁移；无技能默认视图与 CAS 更新服务；技能目录侧仅有 `modules/workbench` 工具目录（`00019_workbench.sql:32` `prompt_template` 为工具字段，非提示词模板）。前端 `skills / skill-edit / skill-curation` 列表端口回退 unavailable（`registry.ts:387-426`、`unavailable-ports.ts:54-56`）。 |
| 11 | RunningHub 工作流 / App 参数拉取 | **缺失** | `capability/provider/transport/` 无 RunningHub 协议；无管理面字段归一（旧 `runninghub_management.go:145-244,246-324`）；无 `/runninghub/workflow-info`、`/runninghub/app-info` 端点。用户面板 `runninghub-pane.tsx:15-45` 输入框全禁用，注释标注 provider 合同未对齐（B-03）。 |
| 12 | 用户提示词偏好定制（继承/追加/重写/过时标记） | **缺失** | 后端无 `prompt_templates / user_prompt_customization` 表与迁移；无模板编译器片段与用户定制服务。前端 `prompts-pane.tsx:16-60` 模板选择/正文/保存/重置全禁用；`preferences-pane.tsx:31-45` 除语言外写链路 disabled；account 端口 `getPromptTemplates/getPreferences` 回退空（`features/account/api/unavailable.ts:31-39`）。 |

### 3.3 边界与排除说明

- drama / ecommerce / workbench 消费业务包与电商后台配置页不纳入本报告缺口结论；功能开放开关中 `ecommerceEnabled / ecommerceVideoEnabled` 随 #2 整体缺，电商业务本身不在范围内。
- 当前仓 `web/src/features/admin/registry.ts` 的 `gap` 标注：`capability` 表示可接现有能力包；`B-03` 渠道/模型目录；`B-05` 技能/工具；`B-06` 业务 module / 专属 capability 先占位（`registry.ts:9-15` 注释）。本报告对照沿用该口径。
- **不确定/待确认**：Agent Worker（Node 侧）是否已在自身契约中上报容量/就绪状态，Go 侧当前仓未见实例台账；若 Worker 侧已有上报通道，#8 的表与心跳面可复用该通道，需结合 Node 侧代码二次核实。

---

## 4. 后端缺失包与子包（按 gen2 架构建议路径）

> 架构判据（`AGENTS.md` §3 / §4、`backend/ARCHITECTURE.md`）：能力包 `api/` 只导出接口/DTO/常量/错误分类；`api/deps.go` 声明端口由 `assembly/` 注入；跨域只走 `api/`；迁移按域前缀集中；门面唯一 `<sub>.go`、唯一 `New(deps)`；store 适配器留各自 `store/`。

### 4.1 复用并扩展 policysettings（不新建 capability）

**归属**：`backend/capability/policysettings/`。旧仓 KV 类配置（运行时策略、绘图引擎、功能开放、响应拦截、Agent 联网搜索、LibTV）与现有底座同构，应作为目录键接入，不再另开 `feature_flags` 或第二张设置表。

| 缺什么 | 建议路径 / 落点 |
| --- | --- |
| 复合键常量与规格 | `api/contract.go`：补 `KeyRuntimePolicy / KeyFeatureAvailability / KeyDrawingEngine / KeyResponseInterception / KeyAgentWebSearch / KeyLibTV` 常量；在 `module.go:102-112` 内置规格或由 `assembly` 经 `Deps.Keys` 注入（参照 `s2_settings.go:19-51` 形状）。Kind 用 `json` + 自定义 `Validate` 边界闸 |
| 复合结构读取器 | 新子包 `policysettings/policy/`（或扩 `snapshot/`）：`internal/` 内实现 RuntimeResourcePolicy / RuntimeStoragePolicy / RuntimeTaskPolicy / Agent 预算、FeatureAvailability、DrawingEngine、InterceptionRules、WebSearchSetting、LibTVSetting 的解码与 fail-closed 校验；门面只导出读取方法 |
| 取值边界校验 | 旧仓限额上下限与字符/条数闸（如 `runtime_policy.go:17-50`、`response_interception.go:16-20,138-157`、`drawing_engine.go:138`、`settings_agent_web_search.go:70-85`）迁为 KeySpec.Validate；密钥类值（web-search/LibTV）需密文端口，不明文落 `ValueJSON` |
| 组装注册 | `assembly/` 新增 `admin_settings.go`（或并入 `s2_settings.go`），把上述规格传入 `wirePolicysettings` 的 `Keys`（`slice1.go:325`） |
| 迁移 | 复用 `system_settings`，无需新表；如引入 revision 之外的派生索引，再按 policysettings 前缀补迁移 |

### 4.2 Agent 调度运行态（新 capability 或 agentgateway 子包）

**归属判断**：`agentgateway` 包注释明确「never reads or writes Agent tables, never schedules work」（`config.go:1-9`），调度配置与实例台账不宜塞进该边缘包。

| 方案 | 建议路径 | 缺什么 |
| --- | --- | --- |
| 方案 A（推荐，按不变量独立） | 新 `backend/capability/agentruntime/`：`api/contract.go`（准入配置 / 实例状态 DTO 与端口）、`api/deps.go`（存储 + 时钟 + 审计端口）、`store/`（`agent_scheduler_setting` 单行表 + `agent_runtime_instances` 台账）、`surface/http/`（`/admin/settings/agent-scheduler`、`/status`）、`internal/`（校验、CAS、心跳新鲜度判定）、`module.go` / `facade.go` | 两张表迁移（`agentgateway`/`agentruntime` 前缀，参照 `00045_agentgateway.sql` 形状）；CAS revision + 审计；Worker 上报容量/就绪的写入端口；实例在线判定（旧仓 45s 窗口，`agent_scheduler_policy.go:72`）；配置变更唤醒事件端口 |
| 方案 B（挂靠 agentgateway 内子包） | `backend/capability/agentgateway/scheduler/`（`api/store/surface/http/internal`），与现有 `operations/` 子包并列 | 同上；需先放开 agentgateway「不写 Agent 表」的边界注释，评审确认不违反 R1/R3 |

### 4.3 技能默认集合（技能能力包缺口）

| 建议路径 | 缺什么 |
| --- | --- |
| 新 `backend/capability/skills/`（或先归 `modules/workbench` 工具目录子包，按评审归属） | `api/`：默认技能视图 DTO（技能/版本/位置/启停/状态/文件数/字节/上下文估算）与 CAS 更新合同；`store/`：`agent_skill_defaults`、`agent_conversation_skills` 两表读写；`surface/http/`：`/admin/agent/skill-defaults` GET/PUT；`internal/`：悬空引用保留、作用域归一、预算估算；迁移按 skills 前缀建两表（旧仓 v51，`agent_skills_config_test.go:18-23`）。与 4.2 的 Agent 调度配置通过 `api/` DTO 协作，不互导实现 |

### 4.4 响应拦截消费路径

| 建议路径 | 缺什么 |
| --- | --- |
| 键归 4.1 policysettings；拦截器归任务/Agent 错误投影所在域（`capability/task` 或 `agentruntime` 的错误出口） | 用户可见文案替换读取端口；失败消息投影时逐条命中替换、不改上游原始内容（旧 `response_interception.go:81-103`）；规则上限/字符校验在设置写入侧完成 |

### 4.5 系统更新（hostupdate 集成）

| 建议路径 | 缺什么 |
| --- | --- |
| 新 `backend/capability/systemupdate/`：`api/`（`UpdateManager` 端口：Status/Check/Start/Rollback + 状态 DTO）、`surface/http/`（`/admin/system-update` 四端点）、`module.go`；具体 updater 实现作为 `cmd/server/infra/` 驱动由装配注入 | 部署形态相关：版本发布检查、备份、回退、阶段日志模型（旧 `system-update.ts:21-78`）；未安装/不可连接时返回 unsupported 而非 500（旧 `admin_update.go:27-33,86-94`）。无业务表；若后续落库操作历史，再按 systemupdate 前缀补迁移 |

### 4.6 系统性能快照

| 建议路径 | 缺什么 |
| --- | --- |
| 新 `backend/capability/observability/`（或 `foundation/observability` 只读快照层，评审定归属）：`api/`（快照 DTO + 采集端口）、`store/` 或 deps 端口聚合 DB 池/Redis 统计、`surface/http/`（`/admin/system-performance`）；缓存清理经对应能力包端口下发 | 主机/运行时/堆/GC/磁盘/DB 池/Redis/构建信息采集（旧 `admin_system_performance.go:23-80`）；采集超时（旧 3s，`admin_system_performance.go:21`）；运行时缓存分组清理端点。注意后端禁轮询规则（`AGENTS.md` §6）：性能快照走请求触发，不建后台 ticker |

### 4.7 RunningHub 协议与管理拉取

| 建议路径 | 缺什么 |
| --- | --- |
| 扩 `backend/capability/provider/transport/`：RunningHub 协议适配器；字段归一规则（输入源/角色/类型/必填/种子随机/可覆盖性）归 `provider/` 或 `generation/` 纯值子包；管理面端点挂 `provider` 或 `channeladmin` 的 surface/http | 工作流 `getJsonApiFormat` 与 App `apiCallDemo` 两类上游调用（旧 `runninghub_management.go:38,67`）；URL 出站校验（旧 `runninghub_management.go:136`）；字段分类与默认输入源推导（旧 `runninghub_management.go:145-244,246-324`）；钱包 Key / 钱包开关接入 |

### 4.8 提示词模板与用户定制

| 建议路径 | 缺什么 |
| --- | --- |
| 新 `backend/capability/prompts/`：`api/`（模板定义/偏好/定制 DTO 与端口）、`store/`（`prompt_templates`、`user_prompt_customization`）、`surface/http/`（用户 `/settings/prompt-templates` GET/PATCH/DELETE）、`internal/`（模板编译器片段、占位符校验、过时判定）；迁移按 prompts 前缀建两表 | 多 operation 模板版本库与启用版本；用户继承/追加/重写三档；个人要求 ≤12000 字符与占位符校验（旧 `prompt_template.go:245-259`）；基线模板跟随启用版本更新的「已过时」标记（旧 `prompt_template.go:231`）；服务端编译器注入动态上下文与输出契约（旧 `models_project.go:435` 注释） |

### 4.9 迁移现状核对（当前仓 `backend/migrations/`）

- 已存在：`system_settings` 建表 + revision 列（`00002_policysettings.sql`、`00013_policysettings.sql`）；`agent_platform_operations` 工具台账（`00045_agentgateway.sql`）。
- 缺口表：`agent_scheduler_setting`、`agent_runtime_instances`、`agent_skill_defaults`、`agent_conversation_skills`、`prompt_templates`、`user_prompt_customization`（当前迁移清单核对无同名对象；`00019_workbench.sql:32` 的 `prompt_template` 属工具目录字段，不等同提示词模板表）。
- 不需要表：系统更新、系统性能、响应拦截、LibTV、绘图引擎、功能开放、运行时策略、Agent 联网搜索（均走 `system_settings` 或外部驱动）。

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 admin 后台面（`web/src/features/admin/`）

| 旧面 | 当前前端现状 | 缺什么 |
| --- | --- | --- |
| 运行时策略 | 占位对象 `runtime-policy`（`registry.ts:519-530`），字段仅 `maxConcurrent/rateLimit/workerCount/selfPolicy`（`registry.ts:70-75`），与旧资源/存储/任务/Agent 四组 30+ 字段不符 | 复合设置 DTO 合同；按旧分区的限额表单与边界校验；读取/保存/重置接线；自用策略读取；脏状态与 revision 展示 |
| 功能开放 | 占位对象 `features`（`registry.ts:532-543`），字段仅 4 个开关（`registry.ts:77-82`） | 13 开关 + 欢迎页的完整分组模型；父子依赖与部分可用态；二次确认；公开投影读取；开关依赖提示跳转 |
| 绘图引擎 | 占位 `drawing-engine`（`registry.ts:506-517`），字段为默认模型/并发/flags JSON（`registry.ts:64-68`） | 引擎选项与许可证密钥录入；可用性判定；读取/保存接线 |
| 响应拦截 | 占位 `response-interception`（`registry.ts:618-629`），字段为总开关 + 规则 textarea（`registry.ts:126-129`） | 规则行编辑器（匹配/替换成对增删改）；条数/字符校验；读取/保存接线 |
| LibTV | 占位 `third-party`（`registry.ts:631-642`），字段仅 endpoint/key（`registry.ts:131-134`） | Token 密文回显、连接测试、导入结果展示；读取/保存/测试接线 |
| 系统更新 | 占位 `system-update`（`registry.ts:644-658`），检查/回退动作禁用（`registry.ts:655-657`） | 状态/版本/预检/备份/操作阶段日志视图；检查/开始/回退动作接线；unsupported 态展示 |
| 系统性能 | 占位 `system-performance`（`registry.ts:660-671`），清缓存禁用（`registry.ts:670`） | 主机/内存/磁盘/DB/Redis/构建信息卡片；采集状态；缓存分组清理接线 |
| Agent 调度 + 联网搜索 + 默认技能 | 占位 `agent`（`registry.ts:545-556`），字段混合槽位/常驻/画布限制/动态子代理/联网搜索/默认技能（`registry.ts:84-91`）；技能列表对象 `skills/skill-edit/skill-curation`（`registry.ts:387-426`）端口回退空 | 调度四项配置 + Worker 状态列表（在线/就绪/容量/原因）；Tavily 密钥录入/清空/必配校验；默认技能作用域/版本/排序/启停/上下文估算编辑器；revision 冲突处理 |
| 通用接线 | 端口 `getPolicySetting(scope)/savePolicySetting(scope,draft,revision)`（`model/ports.ts:85-90`）；装配层仅把 `storage.system` 形状映射到表单行（`app/adapters/admin-capability-ports.ts:28-54,94-115`）；其余走 fallback（`api/unavailable-ports.ts:63-64`） | 每类设置的 DTO ↔ 表单行映射；`policyKey` 与旧键对齐；保存回执分类（冲突/无效/不可用）；未接入面保持空态不造假成功 |

### 5.2 用户账号面（`web/src/features/account/`）

| 旧面 | 当前前端现状 | 缺什么 |
| --- | --- | --- |
| 提示词偏好 | `preferences-pane.tsx:31-45`：除语言（i18n 内核）外通知开关/默认张数/Agent 语言/语气/细节/格式全部 disabled；端口 `getPreferences` 回退 null（`api/unavailable.ts:31-33`） | 偏好读取/保存接线；与后端定制模式（继承/追加/重写）对齐 |
| 提示词模板 | `prompts-pane.tsx:16-60`：模板选择/正文/保存/重置禁用，空态占位；`getPromptTemplates` 回退空（`unavailable.ts:37-39`） | 模板列表/版本/启用态读取；按 operation 定制保存与重置；过时标记展示 |
| RunningHub | `runninghub-pane.tsx:15-45`：Key/workflowId/appId/映射 JSON 全禁用，注释标注 provider 合同未对齐（B-03） | 接入 4.7 的拉取端点；配置保存（旧仓该面板为独立工作流设置，不进 ModelChannel） |
| 功能开关门控 | `settings-sections.ts:41-45`：channels/runninghub/ark-assets 按 `AccountFeatureFlags` 门控；`getFeatureFlags` 回退全 false（`unavailable.ts:11-15,25-27`）；装配层只接 `getProfile`（`app/adapters/account-capability-ports.ts:17-32`） | 功能开关快照适配器（经 policysettings 读取）；门控入口与后端开关对齐 |

### 5.3 前端能力包缺口（`web/src/capabilities/`）

- 已有：`policysettings`（通用 KV 协议翻译）、identity、assets、billing、payment、affiliate。
- 缺：与 4.2/4.3/4.7/4.8 对应的前端合同包（Agent 运行态、技能默认、RunningHub、提示词模板/偏好）；当前 account/admin 端口直接面向后端形状，尚无这些能力轴的窄端口与真实适配器。
- 接线落点：`app/adapters/` 现有 `policysettings-runtime.ts`、`admin-capability-ports.ts`、`account-capability-ports.ts` 为既有注入点；新能力轴按同样形状补适配器与端口映射，不在 feature 内直连后端实现。

---

## 6. 优先级 / 施工顺序与复用判断

### 6.1 施工顺序

| 批次 | 内容 | 复用与前置 |
| --- | --- | --- |
| P0 | **policysettings 复合键接入**：注册 `runtime_policy / feature_availability / drawing_engine / response_interception / agent_web_search / libtv` 目录键与校验器；接通通用 `/admin/settings` 面；前端 policy 适配器按键补 DTO 映射，先落地运行时策略、功能开放、绘图引擎、响应拦截四组的只读闭环 | 直接复用 3.1 底座；不新建表、不新建 capability；键规格在 `assembly` 注入，目录构造时冻结 |
| P1 | **Agent 治理三件套**：调度配置 + Worker 状态（4.2）、联网搜索（4.1 键 + 4.4 消费）、默认技能集合（4.3）；补三张/四张表迁移；响应拦截器接入任务/Agent 错误投影 | 与现有 agentgateway 经 `api/` DTO 协作；技能包与调度包不互导实现；CAS revision + 审计沿用 policysettings/audit 既有模式 |
| P2 | **运维与创作侧补齐**：observability 性能快照 + 缓存清理（4.6）；provider RunningHub 协议与管理拉取（4.7）；prompts 模板库与用户定制（4.8） | 性能快照请求触发、禁后台轮询；RunningHub 字段归一为纯值规则；prompts 编译器片段服务端注入 |
| P3 | **系统更新集成**：systemupdate 能力包端口与端点（4.5），updater 驱动由部署形态决定后注入 `cmd/server/infra/` | 先留 `UpdateManager` 端口与 unsupported 状态；无业务表；依赖部署联调，不阻塞 P0–P2 |

### 6.2 复用判断（避免重复造轮子）

1. **设置 KV 一律复用 policysettings**：旧仓 7 类 KV 配置与当前底座同构，禁止另开 `feature_flags` 表或第二张设置表（对齐 `AGENTS.md` §3.1 policysettings 行：策略与限额快照归该包）。
2. **审计复用 audit 能力包**：治理写入同事务归因已有落点（`module.go:286-300`），新设置面不再自写审计台账。
3. **agentgateway 只做边缘转发**：鉴权/委托/审批/owner 检查可复用；调度配置与实例台账不进该包（其边界声明见 `config.go:1-9`），按 4.2 独立成包。
4. **provider transport 扩展而非另建**：RunningHub 作为协议适配器接入现有 `provider/transport/`，字段归一规则下沉纯值子包，不复制上游调用细节到业务域。
5. **既有裁决不冲突**：沿用「不新建 `capability/storage`、驱动放 `cmd/server/infra/`、凭证只走 env」（`docs/design/gen2/storage-s3-construction-2026-12-18.md`）；本领域密钥类设置（web-search/LibTV）若要落库加密，需先与该裁决核对凭证口径，评审后定。
6. **前端复用既有注入点**：admin/account 端口与 `app/adapters` 适配器形状已固定，新能力轴按窄端口补齐，不在 feature 内直连 services 实现。

### 6.3 待确认项

- Agent Worker（Node 侧）容量/就绪上报通道现状（见 3.3 不确定项），影响 4.2 心跳表是新建还是复用既有通道。
- 旧仓 `agent_runtime_instances` 新鲜度窗口（45s）与调度唤醒事件在新架构中的等价落点，需结合 agentgateway / agentruntime 合同评审确认。
- 提示词模板编译器与 Agent 上下文注入的边界（旧仓 `prompts/prompt_template.go:291-299` CompilePrompt），新架构中归属 prompts 包还是 Agent 运行时，待设计定稿。
