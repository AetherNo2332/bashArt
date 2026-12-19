# 09 · Skills / Tools / 扩展（插件、工作台工具、姿势库、分镜提示词、Agent 记忆）缺口侦察

> 侦察口径：只读静态对照，不改代码、不跑构建/测试、不做 git 操作。
> - 旧仓：`F:\Trae projects\open-ai-canvas`（后端 handler 在 `backend/internal/handler/`，业务逻辑在 `backend/internal/service/`、`backend/internal/app/`，模型在 `backend/internal/model/`）。
> - 当前仓：`F:\Trae projects\bashArt-greenfield`（gen2：`backend/capability/<x>/{api,store,surface/http,module.go,facade.go}`、`backend/modules/*`、`backend/assembly` 注入、`backend/migrations` 按域前缀 + `ownership.txt` 登记）。
> - 排除范围：电商后台配置/电商技能/知识库、workbench 消费业务包本身（仅作边界说明）。
> - 证据原则：「已实现」须有代码 + 路由/测试证据；宣传文档不算；表名/端点不确定处标注「待确认」。

## 1. 旧页面功能与行为清单

### 1.1 后台技能管理 `web/src/pages/admin/skills/`

- `skills-page.tsx`（270 行）：后台技能列表；筛选关键词/状态/来源/标签，行内查看详情、基本信息编辑、上架/下架、删除；文件浏览与编辑器抽屉。数据经 `@/services/api/admin-skills`（`skills-page.tsx:1-9`）。
- `admin-skill-workbench-page.tsx`（16 行）：旧工作台技能管理占位页，已退化为说明壳（文件全文仅提示文案与跳转）。
- 旧 service 封装 `web/src/services/api/admin-skills.ts`：
  - `listAdminSkills` → `GET /admin/skills`（`admin-skills.ts:49-50`）；
  - 详情 `GET /admin/skills/:id`、基本信息 `PUT /admin/skills/:id`、上下架 `PATCH /admin/skills/:id/status`、删除 `DELETE /admin/skills/:id`（路由证据见 §2）；
  - 文件：`GET/PUT /admin/skills/:id/files`、`GET /admin/skills/:id/file`、`GET /admin/skills/:id/file/raw`（`admin-skills.ts:45-47` 起）。

### 1.2 技能策展 `web/src/pages/admin/skill-curation-page.tsx`

- 根节点（rootTag/图标/排序/启用）与分类（rootTag/名称/排序/启用）两级编辑；技能 → 根/分类归属分配；按关键词/分类搜索；数据来自 `getSkillCuration` / `updateSkillCuration`（`skill-curation-page.tsx:7,21-33`）。
- 旧 service `web/src/services/api/skill-curation.ts`：`GET /admin/skill-curation`、`GET /skills/curation`、`PUT /admin/skill-curation`（`skill-curation.ts:7-10`）。

### 1.3 插件管理 `web/src/pages/admin/plugins/`

- `plugins-page.tsx`：插件列表（协议插件/应用插件/支付插件混排），平台可用性开关、用户启用数、只读详情；`plugin-detail-modal.tsx`（180 行）：大弹窗只读详情，身份/管理态/清单分组 + 说明文档阅读（`plugin-detail-modal.tsx:35-45`）。
- 旧 service `web/src/services/api/plugins.ts`：`GET /plugins`、`GET /plugins/status`、`POST /plugins`（上传）、`PUT /plugins/:id/activation`、`GET /admin/plugins`、`PUT /admin/plugins/:id/availability`、`DELETE /plugins/:id`（`plugins.ts:39-70`）。
- 插件目录定义 `web/src/services/api/plugin-catalog.ts`：`GET /plugins/catalog?scope&capability`，返回 provider 协议/工作流定义（`plugin-catalog.ts:40-43`）。

### 1.4 姿势库 `web/src/pages/admin/pose-library/pose-library-page.tsx`

- 后台姿势条目分页列表；筛选关键词/来源/体系/状态；导入姿势包（文件 + baseUrl + 体系勾选）、远端图片同步、新建条目、编辑、删除、批量启用/停用/删除/重同步；体系/来源/统计侧栏。
- 旧 service `web/src/services/api/pose-library.ts`：
  - 用户侧：`GET /pose-library/poses`、`GET /pose-library/items/:id/thumb`、`GET /pose-library/items/:id/image`、`POST /pose-library/use`（`pose-library.ts:110-118`）；
  - 后台侧：`GET /admin/pose-library/items`、`POST /admin/pose-library/import`、`POST /admin/pose-library/sync`、`POST /admin/pose-library/items`、`PATCH /admin/pose-library/items/:id`、`DELETE /admin/pose-library/items/:id`、`POST /admin/pose-library/bulk`（`pose-library.ts:120-157`）；
  - 前端本地仅做包预览/成人向体系默认不勾选（`pose-library.ts:168-202`）。

### 1.5 工作台工具 / 预设 `web/src/pages/admin/workbench-tools/workbench-tools-page.tsx`

- 后台工具与预设维护：工具 CRUD、上架/下架；预设 CRUD、启用/停用；按 kind 过滤。
- 旧 service `web/src/services/api/workbench.ts`：
  - 用户侧：`GET /workbench/tools`、`GET /workbench/tasks`、`POST /workbench/tasks`（`workbench.ts:104-126,229-237`）；
  - 后台侧：`GET /admin/workbench/tools`、`POST /admin/workbench/tools`、`PATCH /admin/workbench/tools/:id`、`POST /admin/workbench/tools/:id/publish|unpublish`、预设 `POST /admin/workbench/tools/:id/presets`、`PATCH .../presets/:id`、预设发布开关（`workbench.ts:114-116,178-225`）。

### 1.6 分镜提示词模板 `web/src/pages/admin/storyboard-prompts/storyboard-prompts-page.tsx`

- 按 operation（生成动作）分组的模板列表；关键词/动作/状态筛选；新建模板版本、编辑内容、启用/停用、复制、删除；操作定义（label）随目录返回。
- 旧 service 挂在 `@/services/api/auth`：`listAdminPromptTemplates`、`createAdminPromptTemplate`、`updateAdminPromptTemplate`、`deleteAdminPromptTemplate`、`listAdminPromptTemplates`（`storyboard-prompts-page.tsx:11-18,67-69,138`）；用户侧覆盖在 `/settings/prompt-templates`（见 §2.6）。

### 1.7 Agent 设置（调度 / Web 搜索 / 默认技能）`web/src/pages/admin/settings/`

- `agent-settings-page.tsx`（191 行）：聚合三段——调度并发/常驻会话策略、Web 搜索开关与 API Key、默认技能清单（scope/版本/位置/启用）。
- `components/agent-skill-defaults-section.tsx`（225 行）：默认技能条目表（技能名/版本/状态/文件数/体积），增删排序与保存。
- `components/agent-memory-documents-panel.tsx`（158 行）：管理员只读按用户查看长期记忆正文与条目。
- 旧 service：
  - 调度：`GET/PUT /admin/settings/agent-scheduler`、`GET /admin/settings/agent-scheduler/status`（`admin-agent-settings.ts:12-23`）；
  - Web 搜索：`GET/PUT /admin/settings/agent-web-search`（`admin-agent-settings.ts:37-38`）；
  - 默认技能：`GET/PUT /admin/agent/skill-defaults`（`admin-skill-defaults.ts:8-14`）。

### 1.8 用户侧：Agent 记忆与共享偏好 `web/src/pages/settings/`

- `agent-memory-pane.tsx`：长期记忆条目（关于用户/工作笔记）新增/编辑/删除 + 修订历史；容量与字符数展示。
- `agent-shared-preferences-pane.tsx`（73 行）：语言、语气、详略、输出格式等 Agent 输出偏好读写。
- 旧 service：
  - 记忆：`GET/PUT /agent/memory`、`PATCH /agent/memory/settings`、`GET /agent/memory/revisions`、`POST /agent/memory/revisions/:id/undo`、`POST /agent/memory/revisions/:id/decide`（`agent-memory.ts:64-90`）；
  - 共享偏好：`GET/PUT /agent/settings/shared-preferences`（`agent-shared-preferences.ts:11-19`）；
  - 管理员只读：`GET /admin/agent-memory-documents`（`admin-agent-memory.ts:12-19`）。

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 路由注册位置

- 总注册：`backend/internal/handler/api.go:12-75`（`RegisterCanvasAPI`），本域相关挂载点：
  - `RegisterAgentMemoryRoutes`（`api.go:22`）、`RegisterAdminRoutes`（`api.go:24`）、`RegisterAgentMemoryAdminRoutes`（`api.go:25`）、`RegisterAdminAgentSkillDefaultsRoutes`（`api.go:27`）、`RegisterAdminAgentWorkerRoutes`（`api.go:28`）、`RegisterWorkbenchRoutes`（`api.go:46`）、`RegisterSkillRoutes`（`api.go:50`）、`RegisterAdminSkillRoutes`（`api.go:51`）、`RegisterToolRoutes`（`api.go:52`）、`RegisterPoseLibraryRoutes`（`api.go:53`）、`RegisterUserDataRoutes`（`api.go:55`）、`RegisterPluginRoutes`（`api.go:62`）。

### 2.2 技能包（用户侧 + 后台侧）

| 方法 | 路径 | handler 证据 | service / 模型 |
|---|---|---|---|
| GET | `/skills` | `internal/handler/skills.go:94` | `internal/service/skills_bridge.go`；模型 `Skill`/`SkillVersion`/`SkillFile`/`UserSkillState` |
| GET | `/skills/library-categories` | `skills.go:124` | 分类模型（旧 `skill_library_categories`，表名待复核） |
| POST | `/skills/library-categories` | `skills.go:138` | 同上 |
| DELETE | `/skills/library-categories/:id` | `skills.go:157` | 同上 |
| GET | `/skills/presets`、`/skills/recommendations`、`/skills/added` | `skills.go:170,180,213` | 目录/推荐/附加态 |
| GET | `/skills/:id` | `skills.go:227` | 详情 |
| PATCH | `/skills/:id/library-category` | `skills.go:241` | 分类归属 |
| GET/PUT | `/skills/:id/files`、`/skills/:id/file`、`/skills/:id/file/raw` | `skills.go:260,274,294,308` | 包文件浏览/批量保存 |
| POST | `/skills/install/preview`、`/skills/install`、`/skills/install/github` | `skills.go:20,38,74` | 三来源安装（Markdown/ZIP/GitHub） |
| POST | `/skills`、`PUT /skills/:id`、`DELETE /skills/:id` | `skills.go:369,388,407` | 自建技能增改删 |
| POST/DELETE | `/skills/:id/add`、`/skills/:id/like`、`PATCH /skills/:id/agent-mode` | `skills.go:429-433` | 附加/收藏/Agent 模式 |
| GET | `/admin/skills` | `internal/handler/admin_skill_catalog_routes.go:10` | 后台列表 |
| GET | `/admin/skills/:id` | `admin_skill_catalog_routes.go:32` | 后台详情 |
| PUT | `/admin/skills/:id` | `admin_skill_catalog_routes.go:47` | 后台基本信息 |
| PATCH | `/admin/skills/:id/status` | `admin_skill_catalog_routes.go:67` | 上架/下架 |
| DELETE | `/admin/skills/:id` | `admin_skill_catalog_routes.go:89` | 后台删除 |
| GET/PUT | `/admin/skills/:id/files`、`/admin/skills/:id/file`、`/admin/skills/:id/file/raw` | `internal/handler/admin_skill_file_routes.go:11,26,46,61` | 后台文件编辑 |

### 2.3 技能策展

| 方法 | 路径 | handler 证据 | 模型（GORM 默认表名，待复核） |
|---|---|---|---|
| GET | `/skills/curation` | `internal/handler/skill_curation.go:27` | `SkillCurationSetting` → `skill_curation_settings` |
| GET | `/admin/skill-curation` | `skill_curation.go:28` | `SkillCurationRoot` → `skill_curation_roots`；`SkillCurationCategory` → `skill_curation_categories`；`SkillCurationRootAssignment` → `skill_curation_root_assignments`；`SkillCurationAssignment` → `skill_curation_assignments`（`internal/model/skill_curation.go`、`skill_curation_roots.go`） |
| PUT | `/admin/skill-curation` | `skill_curation.go:29` | 同上，带 `expectedRevision` 乐观并发 |

### 2.4 插件

| 方法 | 路径 | handler 证据 | 模型 |
|---|---|---|---|
| GET | `/plugins` | `internal/handler/plugin.go:74` | `UserPluginState` → `user_plugin_states` |
| GET | `/plugins/status` | `plugin.go`（`/plugins/status`，见 service 封装 `plugins.ts:43-45`） | 状态聚合 |
| POST | `/plugins` | `plugin.go`（上传） | 插件包登记 |
| PUT | `/plugins/:id/activation` | `plugin.go`（用户启用/停用） | 用户态 |
| DELETE | `/plugins/:id` | `plugin.go`（卸载） | 用户态/登记 |
| GET | `/admin/plugins` | `plugin.go:37-49` | `PluginPlatformState` → `plugin_platform_states` |
| PUT | `/admin/plugins/:id/availability` | `plugin.go:50-69` | 平台可用性 |
| GET | `/plugins/catalog` | `plugin.go`（目录 provider 定义，`plugin-catalog.ts:40-43`） | 协议/工作流定义（内存/配置登记） |

### 2.5 姿势库

| 方法 | 路径 | handler 证据 | 模型 |
|---|---|---|---|
| GET | `/pose-library/poses` | `internal/handler/user_pose_library_routes.go:11` | `PoseLibrarySource` → `pose_library_sources`；`PoseLibraryItem` → `pose_library_items`（`internal/model/models_pose_library.go:13,26`） |
| GET | `/pose-library/items/:id/thumb`、`/image` | `user_pose_library_routes.go:31-32` | 图片二进制 |
| POST | `/pose-library/use` | `user_pose_library_routes.go:33` | 复制为用户资源 |
| GET | `/admin/pose-library/items` | `internal/handler/admin_pose_library_import_routes.go:13` | 后台分页 |
| POST | `/admin/pose-library/import` | `admin_pose_library_import_routes.go:33` | 包导入 |
| POST | `/admin/pose-library/sync` | `internal/handler/admin_pose_library_mutation_routes.go:12` | 远端图片同步 |
| POST | `/admin/pose-library/items` | `admin_pose_library_mutation_routes.go:30` | 新建 |
| PATCH | `/admin/pose-library/items/:id` | `admin_pose_library_mutation_routes.go:52` | 编辑 |
| DELETE | `/admin/pose-library/items/:id` | `admin_pose_library_mutation_routes.go:70` | 删除 |
| POST | `/admin/pose-library/bulk` | `admin_pose_library_mutation_routes.go:82` | 批量动作 |

### 2.6 工作台工具 / 预设

| 方法 | 路径 | handler 证据 | 模型 |
|---|---|---|---|
| GET | `/workbench/tools` | `internal/handler/workbench.go:46` | `WorkbenchTool` → `workbench_tools`；`WorkbenchPreset` → `workbench_presets`（`internal/model/models_workbench.go:11,32`） |
| GET | `/workbench/tasks` | `workbench.go:59` | 提交历史（任务表归 task 域） |
| POST | `/workbench/tasks` | `workbench.go:77` | 提交任务 |
| GET | `/admin/workbench/tools` | `workbench.go:79-91` | 后台列表 |
| POST | `/admin/workbench/tools` | `workbench.go:92-109` | 新建工具 |
| PATCH | `/admin/workbench/tools/:id` | `workbench.go:110-127` | 编辑工具 |
| POST | `/admin/workbench/tools/:id/publish`、`/unpublish` | `workbench.go:128-129` | 上架/下架 |
| POST | `/admin/workbench/tools/:id/presets` | `workbench.go:130` 起 | 新建预设 |
| PATCH | `/admin/workbench/tools/:id/presets/:presetId` | `workbench.go`（openapi 基线 `openapi-route-baseline.txt:209`） | 编辑预设 |
| POST | `/admin/workbench/tools/:id/presets/:presetId/publish`、`/unpublish` | `openapi-route-baseline.txt:282-283` | 预设发布开关 |

### 2.7 提示词模板

| 方法 | 路径 | handler 证据 | 模型 |
|---|---|---|---|
| GET | `/admin/prompt-templates` | `internal/handler/admin_channel_routes.go:200-211` | `PromptTemplate` → `prompt_templates`（`internal/model/models_project.go:422-433`） |
| POST | `/admin/prompt-templates` | `admin_channel_routes.go:213-230` | 新建版本 |
| PATCH | `/admin/prompt-templates/:id` | `admin_channel_routes.go:232-249` | 编辑 |
| DELETE | `/admin/prompt-templates/:id` | `admin_channel_routes.go:251-257` | 删除 |
| GET | `/settings/prompt-templates` | `internal/handler/user_data.go:79` | 用户可见模板 |
| PATCH | `/settings/prompt-templates/:operation` | `user_data.go:92` | 用户自定义覆盖 |
| DELETE | `/settings/prompt-templates/:operation` | `user_data.go:111` | 重置覆盖 |
| 模型 | — | `models_project.go:436-445` | `UserPromptCustomization` → `user_prompt_customizations` |

### 2.8 Agent 记忆 / 共享偏好 / 默认技能 / 调度 / Web 搜索

| 方法 | 路径 | handler 证据 | 模型 / service |
|---|---|---|---|
| GET | `/agent/memory` | `internal/handler/agent_memory_document.go:15-27` | `AgentMemoryDocument` → `agent_memory_documents`；`AgentMemoryEntry`（内嵌条目 JSON）；`AgentMemoryProposal` → `agent_memory_proposals`；`AgentMemorySetting` → `agent_memory_settings`（`internal/model/models_agent_memory_document.go`、`models_agent_memory_proposal.go`、`models_agent_memory_setting.go`） |
| PUT | `/agent/memory` | `agent_memory_document.go:28-45` | 记忆正文更新 |
| PATCH | `/agent/memory/settings` | `agent_memory_document.go:46-63` | 记忆模式/容量设置 |
| GET | `/agent/memory/revisions` | `agent_memory_document.go:64-77` | 修订历史 |
| POST | `/agent/memory/revisions/:revisionId/undo` | `agent_memory_document.go:78-90` | 撤销 |
| POST | `/agent/memory/revisions/:revisionId/decide` | `agent_memory_document.go:91-108` | 批准/驳回 |
| GET | `/admin/agent-memory-documents` | `agent_memory_document.go:113-130` | 管理员只读 |
| GET/PUT | `/agent/settings/shared-preferences` | `internal/handler/agent_settings.go:22-65` | `AgentSharedPreferences` / `UserAgentSharedPreferences`（`internal/model/agent_context_policy.go:3-13`；表名 `user_agent_shared_preferences`，待复核） |
| GET/PUT | `/admin/agent/skill-defaults` | `internal/handler/admin_agent_skill_defaults.go:12,25` | `AgentSkillDefault` → `agent_skill_defaults`（`internal/model/agent_skills_config.go`）；会话级归属旧仓另有会话技能表（待复核） |
| GET/PUT | `/admin/settings/agent-scheduler` | `internal/handler/agent_scheduler.go:10,23` | 调度并发/常驻策略（service `internal/app/agent_scheduler_policy.go`、`agent_scheduler.go`） |
| GET | `/admin/settings/agent-scheduler/status` | `agent_scheduler.go:42` | Worker 实例在线/常驻/心跳 |
| GET/PUT | `/admin/settings/agent-web-search` | `internal/handler/agent_web_search.go:10,23` | Web 搜索开关/Key（service `internal/app/agent_web_search.go`、`settings_agent_web_search.go`） |

### 2.9 旧 legacy 快捷工具库 `internal/tools`

- 路由 `internal/handler/tools.go:13-104`：`GET /tools`、`GET /tools/:id`、`POST /tools`、`POST/DELETE /tools/:id/favorite`、`DELETE /tools/:id`；旧 `internal/tools/` 含 seed/legacy 兼容（`tools_seed.go`、`tools_legacy.go`、`repository.go`）。gen2 是否保留该快捷工具库**待确认**。

## 3. 当前实现状态逐项对照

> 当前仓后端清单（已核实）：`backend/capability` = affiliate, agentgateway, assets, audit, billing, channeladmin, eventbus, generation, identity, logicalmodel, mail, payment, policysettings, protocol, provider, task；`backend/modules` = canvas, critique, drama, project, workbench；`backend/agent/` 目录为空（无文件）。

### 3.1 后台技能目录 / 管理 —— **缺失（后端），半实现（前端）**

- 后端证据：
  - `backend/capability/` 下无 `skills`/`tools` 域包；全后端 grep `/admin/skills`、`/skills` 路由注册 **0 命中**（`backend/` 全量检索）。
  - `backend/migrations/ownership.txt` 无任何 skill 表；`migrations/*.sql` 中 skill/pose/memory/plugin/prompt 关键词仅命中无关注释与 drama/workbench 列。
  - `backend/foundation/toolcatalog/catalog.go:1-246` 仅在装配期从显式 provider 列表构建**只读内置工具目录**（注册即不可变，`catalog.go:138-163`），不承载持久化技能包/版本/文件。
- 前端证据：
  - `web/src/features/skills/` 完整骨架：`ui/skills-page.tsx`、`ui/skill-ide-page.tsx`、`ui/skill-editor-drawer.tsx`、`ui/skill-install-modal.tsx`、`ui/ide-conflict-dialog.tsx`、`ui/category-management-dialog.tsx`；端口声明 `model/ports.ts:20-64`（listSkills/getSkillDetail/installSkill/updateSkill/toggleFavorite/toggleAdded/listCategories/readSkillFiles/saveSkillFiles）。
  - 回退实现 `api/unavailable.ts:30-52`：读类返回空/null，写类拒绝；`available:false`（`unavailable.ts:37-38`）。
  - 后台注册表 D 组已声明 `skills`（`web/src/features/admin/model/configs/registry.ts:387-398`）与 `skill-edit` 表单（`registry.ts:399-414`）。
  - **接线缺失**：`web/src/app/` 装配层 grep 不到 `SkillsPorts` 真实适配器注入；`web/src/services/api/` 仅 `canvas.ts` + `http.ts`，无旧扁平 `admin-skills.ts`/`skills.ts` 对应物。

### 3.2 用户技能目录 / 安装 / 收藏 / 附加 —— **缺失（后端），半实现（前端）**

- 后端：同 3.1，无路由、无表、无包。
- 前端：`features/skills` hooks（`use-skill-library.ts`、`use-skill-install.ts`、`use-skill-detail.ts`、`use-skill-editor-drawer.ts`、`use-ide-session.ts`、`use-plugin-center.ts`）与 model（`catalog.ts`、`filters.ts`、`manifest.ts`、`file-tree.ts`、`conflict.ts`、`shortcuts.ts`）齐备；Agent 侧端口 `listSkills` 已声明（`web/src/features/agent/api/ports.ts:72`）。回退为空/拒绝，未接真实后端。

### 3.3 技能策展（根 / 分类 / 归属） —— **缺失**

- 后端：无 curation 包、无表、无路由（同 3.1 grep 0 命中）。
- 前端：仅后台注册表 `skill-curation` 声明（`registry.ts:415-426`，端口 `listSkillCategories`）；`features/skills/model/catalog.ts` 等有分类/归属模型，但无 curation 管理端口与适配器。旧仓根节点/图标/排序/归属分配 UI 未在当前仓复现。

### 3.4 插件目录 / 平台可用性 / 用户开关 —— **缺失（后端），半实现（前端）**

- 后端：无 `plugin` 域包、无 `plugin_platform_states`/`user_plugin_states` 表；目录 provider 定义无对应持久化/装配位。
- 前端：
  - `features/skills/ui/plugins-page.tsx`、`ui/plugin-card.tsx`、`ui/plugin-settings-modal.tsx`；端口 `listPlugins`/`setPluginEnabled`/`savePluginSettings`（`features/skills/model/ports.ts:59-63`）。
  - 后台注册表 `plugins`（`registry.ts:351-362`，端口 `listPlugins`）。
  - 回退 `unavailable.ts:48-50`；无适配器接线。
- 边界待确认：旧仓协议插件与 channeladmin/provider 协议层的关系，gen2 建模前需核对，避免重复造目录。

### 3.5 工作台工具 / 预设 —— **半实现（后端 + 前端）**

已具备（有代码 + 路由 + 测试证据）：
- 服务合同 `backend/modules/workbench/api/contract.go:14-23`：`Submit / ListTools / ListPresets / SaveTool / DeleteTool / SavePreset / DeletePreset / ListTasks`。
- 目录校验与编排 `backend/modules/workbench/catalog/catalog.go:1-60`（CRUD、排序、输入合同与引用槽校验）；治理 `governance/`；批量 `batch/`；视图 `views/`；存储 `store/store.go`。
- 表：`workbench_tools`、`workbench_presets`、`workbench_submissions`（`migrations/ownership.txt`；迁移 `00019_workbench.sql`）。
- HTTP 面 `backend/modules/workbench/surface/http/handler.go`：用户 `GET /api/workbench/tools`、`GET .../presets`、`POST/GET /api/workbench/tasks`（`handler.go:55-67,117-166`）；后台 `POST /api/workbench/admin/tools`、`PUT/DELETE .../tools/:id`、`POST /api/workbench/admin/presets`、`PUT/DELETE .../presets/:id`（`handler.go:68-93,168-230`）。
- 装配挂载 `backend/assembly/workbench.go:234-284`（模块构造 + `out.Routes.Handle("/api/workbench/", workbenchHandler)`）。

缺口：
1. **后台列表不含停用项**：`ListTools(ctx, false)` 固定 `includeDisabled=false`（`handler.go:100-105`），旧后台需查看/管理已下架工具与预设（旧 `workbench.go:79-91`）。
2. **publish/unpublish 独立端点缺失**：旧仓工具/预设上下架是独立动作端点（`workbench.go:128-129`、openapi 基线 `:282-285`）；当前实现把 `Enabled` 塞进 SaveTool 负载，无独立发布/下架路由。
3. **旧工具扩展字段未建模**：旧 `WorkbenchTool` 含 `inputContract`、`resultExample`、`searchKeywords`、`supportedModes`、`recommended`、`recommendationOrder`、`inputHint`（`workbench.ts:48-73`）；当前 `api.Tool`（`contract.go:84-102`）仅 `CategoryID/Subtitle/Description/IconResourceID/CoverResourceID/SortOrder/CapabilityJSON/GuideJSON/Enabled/Version`，缺口需逐项核对迁移。
4. **前端未接线**：后台端口 `listWorkbenchTools`（`features/admin/model/ports.ts:72`）在 `app/adapters/admin-capability-ports.ts:91-142` 未提供真实实现；注册表动作全部 `disabled`（`registry.ts:363-374`）。

### 3.6 姿势库 —— **缺失**

- 后端：无 pose 域包、无 `pose_library_sources`/`pose_library_items` 表、无路由；`ownership.txt` 无登记。
- 前端：仅后台注册表 `pose-library`（`registry.ts:375-386`，端口 `listPoseLibrary`，`features/admin/model/ports.ts:73`）；无独立 pose feature/端口实现，回退空。用户侧姿势目录/选用复制 UI 未在当前仓复现。

### 3.7 提示词模板（后台 + 用户覆盖） —— **缺失（后端），骨架半实现（前端）**

- 后端：无 prompt-template 域包、无 `prompt_templates`/`user_prompt_customizations` 表、无路由。
- 前端：
  - 后台注册表 `prompt-templates`（`registry.ts:427-438`，端口 `listPromptTemplates`，`ports.ts:76`）。
  - 用户侧 `features/account/ui/panes/prompts-pane.tsx:16-39`：模板选择/编辑骨架，合同未对齐前写按钮 disabled；账户端口 `getPromptTemplates`（`features/account/model/ports.ts:29`）回退空。

### 3.8 Agent 长期记忆（用户 + 管理员只读） —— **缺失（后端），骨架半实现（前端）**

- 后端：`capability/agentgateway` 是 Node Worker 转发网关，`config.go:1-10` 明确「never reads or writes Agent tables, never schedules work」；无记忆文档/修订/设置持久化，无 `agent_memory_*` 表。
- 前端：
  - `features/account/ui/panes/agent-memory-pane.tsx:12-60`：条目列表/新增/编辑/删除/历史骨架，写按钮 disabled，空态兜底；账户端口 `getAgentMemory`（`account/model/ports.ts:31`）回退 `[]`。
  - 后台**无**记忆文档只读端口：`features/admin/model/ports.ts:44-102` 未声明 memory-documents 方法；旧 `agent-memory-documents-panel.tsx` 未迁移。

### 3.9 Agent 共享偏好 —— **缺失（后端），骨架半实现（前端）**

- 后端：无 `user_agent_shared_preferences`（旧表名待复核）持久化，无 `/agent/settings/shared-preferences` 路由。
- 前端：`features/account/ui/panes/preferences-pane.tsx:35-136`：语言走 i18n 内核实时切换；通知/默认张数/Agent 语言/语气/详略/格式控件全部 `disabled`；账户端口 `getPreferences`（`account/model/ports.ts:25`）回退 `null`；无保存端口。

### 3.10 Agent 调度 / Web 搜索 / 默认技能 / Worker 管理 —— **缺失**

- 后端：agentgateway 无调度并发/常驻策略、Web 搜索开关/Key、默认技能清单、Worker 实例状态的配置表与端点；grep `scheduler|web_search|skill-defaults|preference|memory` 在 `capability/agentgateway` 仅命中无关注释/头文件。
- 前端：
  - 后台注册表 `agent` 表单占位（`registry.ts:545-556`，字段 `slotCount/residentEnabled/canvasLimit/dynamicSubagents/webSearch/defaultSkills`，定义 `registry.ts:84-91`），端口复用 `getPolicySetting`，保存动作 disabled。
  - 无调度策略端口、无 Web 搜索端口、无默认技能清单端口、无 Worker 状态端口；旧 `agent-skill-defaults-section.tsx`、`agent-settings-page.tsx` 未迁移。

### 3.11 legacy 快捷工具库 `/tools` —— **缺失（存废待确认）**

- 后端：旧 `internal/tools` + `handler/tools.go:13-104` 在当前仓无对应包/路由；当前仓无 `tools` capability。
- 前端：未在 `features/` 见到对应快捷工具库页面（待确认是否并入技能目录或工作台工具）。

### 3.12 现有可复用资产（非缺口）

- `backend/modules/workbench`：工具/预设目录、提交编排、历史、准入治理已落地（见 3.5）。
- `backend/capability/assets`：资源二进制/文件夹/版本/引用（`ownership.txt` resources/assets 段），姿势原图、工具图标/封面应复用其 ResourceID 引用，不另建对象存储。
- `backend/capability/audit`：管理面写操作可接审计下沉（workbench 装配先例 `assembly/workbench.go:240` `Audit: auditSink`）。
- `backend/capability/policysettings`：纯策略键（开关/限额）可挂靠；带修订号、独立多表的域不挂靠。
- `backend/capability/agentgateway`：保持转发/签发职责；新 agent 持久化域由 assembly 注入其所需端口，不改网关语义。

## 4. 缺口明细：Go 缺失包与子包（gen2 建议路径）

> 命名/分层遵循 `backend/ARCHITECTURE.md`：`api/` 只导出接口/DTO/常量/错误分类；门面唯一 `<sub>.go` + 一个 `New(deps)`；`store/` 内做 SQL 适配；`surface/http/` 对外投影；跨域只走对方 `api/`；迁移按域前缀并在 `ownership.txt` 登记。

### 4.1 建议新 capability：`backend/capability/skills`（技能包域）

- `api/contract.go`：DTO `SkillSummary / SkillDetail / SkillPackageFile / SkillInstallDraft / SkillEditorDraft / SkillLibraryCategory / CurationRoot / CurationCategory / CurationAssignment`；Service 端口（建议）：`ListSkills / GetSkillDetail / InstallSkill / UpdateSkill / ToggleFavorite / ToggleAdded / ListCategories / ReadSkillFiles / SaveSkillFiles / ListCuration / UpdateCuration`。
- 子包划分（参考 `modules/workbench` 结构）：
  - `skill/`：技能元数据、版本、文件清单与乐观并发（baseVersionId/revision）。
  - `curation/`：根、分类、归属分配与修订号。
  - `catalog/`：目录查询、过滤、搜索、收藏/附加态投影。
- `store/`：SQLite/PG 适配；建议表（旧 GORM 默认名，落地前复核 schema）：`skills`、`skill_versions`、`skill_files`、`user_skill_states`、`skill_library_categories`、`skill_curation_settings`、`skill_curation_roots`、`skill_curation_categories`、`skill_curation_assignments`、`skill_curation_root_assignments`。
- `surface/http/`：用户面 `/api/skills/...`；管理面 `/api/admin/skills/...`、`/api/admin/skill-curation`。
- 缺口清单：api 合同、store 适配器与实库测试、迁移 DDL 与 ownership 登记、HTTP 投影、assembly 装配（模块构造 + 路由挂载 + 审计/资源端口注入）。
- 备注：安装来源 Markdown/ZIP/GitHub 三态的解析与同步属于本域内规则；GitHub 远端同步的轮询约束遵守 G8（事件推送，不允许定时轮询循环）。

### 4.2 建议新 capability：`backend/capability/plugins`（插件目录域）

- `api/contract.go`：DTO `PluginSummary / PlatformState / UserPluginState / PluginCatalogItem`；Service 端口：`ListPlugins / SetPlatformAvailability / ListCatalog`（用户激活/停用是否纳入本域待边界确认）。
- 子包：`catalog/`（目录与协议/工作流定义投影）、`state/`（平台态/用户态）。
- `store/`：建议表 `plugin_platform_states`、`user_plugin_states`；插件本体登记形态（bundled 清单 vs 上传包记录）gen2 待确认。
- `surface/http/`：`/api/admin/plugins/...`、`/api/plugins/...`、`/api/plugins/catalog`。
- 边界：与 channeladmin/provider/protocol 能力包的协议插件建模先对齐，避免重复目录。

### 4.3 建议新 capability：`backend/capability/poselibrary`（姿势库域）

- `api/contract.go`：DTO `PoseSource / PoseItem / PoseLibraryPage / PoseImportResult / PoseSyncResult`；Service 端口：`ListItems / Import / Sync / CreateItem / UpdateItem / DeleteItem / BulkAction`。
- 子包：`source/`（来源登记与远端同步）、`item/`（条目 CRUD 与批量）。
- `store/`：建议表 `pose_library_sources`、`pose_library_items`；姿势原图/缩略图二进制走 assets ResourceID，不在本域另建对象存储。
- `surface/http/`：`/api/admin/pose-library/...` 与 `/api/pose-library/...`（目录/缩略图/原图/选用）。
- 缺口：导入包解析校验、远端图片同步（遵守 G8）、批量动作、迁移与登记。

### 4.4 建议新 capability：`backend/capability/prompts`（提示词模板域）

- `api/contract.go`：DTO `PromptTemplate / PromptOperationDefinition / UserPromptCustomization`；Service 端口：`ListTemplates / CreateTemplate / UpdateTemplate / DeleteTemplate / UserList / UserCustomize / ResetCustomization`。
- 子包：`template/`（运营模板版本与启停）、`user/`（用户覆盖与重置）。
- `store/`：建议表 `prompt_templates`、`user_prompt_customizations`。
- `surface/http/`：`/api/admin/prompt-templates/...`、`/api/settings/prompt-templates/...`。
- 归属判断：模板是运营内容而非策略键，不建议挂 policysettings；独立 capability。

### 4.5 建议新 capability：`backend/capability/agentmemory`（Agent 记忆 / 偏好 / 默认技能 / 运行策略）

- `api/contract.go`：DTO `AgentMemoryDocument / AgentMemoryEntry / AgentMemoryRevision / AgentMemorySettings / AgentSharedPreferences / AgentSkillDefaultItem / SchedulerPolicy / WebSearchSetting`；Service 端口（建议）：`GetMemory / UpdateMemory / UpdateMemorySettings / ListRevisions / UndoRevision / DecideRevision / AdminListDocuments / GetSharedPreferences / UpdateSharedPreferences / ListSkillDefaults / UpdateSkillDefaults / GetSchedulerPolicy / UpdateSchedulerPolicy / GetWebSearchSetting / UpdateWebSearchSetting / ListWorkerStatus`。
- 子包：`memory/`（文档/条目/修订/提案）、`preference/`（共享偏好与默认技能）、`policy/`（调度策略、Web 搜索开关、Worker 状态投影）。
- `store/`：建议表（旧表名待复核）：`agent_memory_documents`、`agent_memory_proposals`、`agent_memory_settings`、`agent_skill_defaults`、`user_agent_shared_preferences`；会话级技能归属表按需补建。
- `surface/http/`：`/api/agent/memory/...`、`/api/agent/settings/shared-preferences`、`/api/admin/agent/skill-defaults`、`/api/admin/settings/agent-scheduler[|/status]`、`/api/admin/settings/agent-web-search`、`/api/admin/agent-memory-documents`。
- 边界：agentgateway 只做转发与 delegation/approval 签发；本域是唯一读写 Agent 持久化表的 Go 侧能力包。Agent SDK v2 计划字段 `SkillIDs / AllowUserSkills / Memory`（`docs/design/gen2/agent-sdk-v2-interfaces.md:206-208`）在合同对齐时需一并核对。

### 4.6 模块内修补：`backend/modules/workbench`

- 不新建 capability；在现有包内补：
  1. 后台列表支持 `includeDisabled=true`（工具与预设）；
  2. 独立 publish/unpublish 路由（工具 + 预设）；
  3. 补齐旧工具扩展字段（inputContract/resultExample/searchKeywords/supportedModes 等）或在合同中显式裁剪；
  4. 对齐旧预设发布/停用语义。

### 4.7 未建包 / 迁移 / 端口 / 装配缺口汇总

- 未建 Go 包：`skills`、`plugins`、`poselibrary`、`prompts`、`agentmemory`（4.1–4.5）；workbench 为模块内修补（4.6）。
- 缺迁移：上述 4.1–4.5 各域 DDL；`migrations/ownership.txt` 对应表登记（G6）。
- 缺 api 合同：各域 Service 端口与 DTO（含乐观并发修订号）。
- 缺装配：`backend/assembly/` 内各模块构造、路由 `Handle` 挂载、审计/资源/身份端口注入；当前 `assembly/workbench.go:262-284` 是唯一参照样板。

## 5. 前端缺失实现与后端接线缺失

### 5.1 域适配器与端口接线

- `web/src/app/adapters/` 当前仅接通 identity / assets / billing / payment / affiliate / policysettings 轴（`admin-capability-ports.ts:85-142`、`account-capability-ports.ts:17-33`、`billing-admin-ports.ts`、`payment-admin-ports.ts`、`assets-capability-ports.ts`、`identity-auth-ports.ts`）。
- 缺失：
  - skills 域适配器：将 `SkillsPorts`（`features/skills/model/ports.ts:20-64`）接到新 `capability/skills`；当前 `api/unavailable.ts:30-52` 回退需被真实实现替换。
  - admin D 组写端口：`features/admin/model/ports.ts:70-76` 目前只有读列表；需补技能保存/删除、插件可用性、姿势条目增改删、模板增改删等写端口，并解除注册表 `actions` 的 `disabled`（`registry.ts:399-414` 等）。
  - agent 域：`features/agent/api/ports.ts:51-75` 的 transport 端口（openSession/sendMessage/subscribeEvents/decideApproval/listModels/listSkills/listSessions）尚未接真实后端；记忆/偏好/默认技能需在 agent 或 account 端口补写链路。
  - account 域：`getPreferences / getPromptTemplates / getAgentMemory`（`account/model/ports.ts:25-31`）回退 null/[]；需接 `agentmemory`/`prompts` 能力包。
- `web/src/capabilities/` 现状仅 affiliate/assets/billing/identity/payment/policysettings；缺 skills/plugins/poselibrary/prompts/agentmemory 对应的 `ports.ts / contracts.ts / adapter.ts`（对齐现有模式，如 `capabilities/assets/`）。

### 5.2 后台页面/配置对象缺口

- 注册表已声明但无后端：`plugins`、`workbench-tools`、`pose-library`、`skills`、`skill-edit`、`skill-curation`、`prompt-templates`（`registry.ts:351-438`）；`agent` 表单（`registry.ts:545-556`）字段与旧调度/搜索/默认技能三段不一致，需重构。
- 未迁移的旧页面/面板：
  - 技能策展管理页（旧 `skill-curation-page.tsx`）；
  - 插件详情大弹窗（旧 `plugin-detail-modal.tsx`）；
  - 姿势库后台页（旧 `pose-library-page.tsx`）；
  - 分镜模板后台页（旧 `storyboard-prompts-page.tsx`）；
  - Agent 默认技能配置段（旧 `agent-skill-defaults-section.tsx`）；
  - 管理员记忆文档面板（旧 `agent-memory-documents-panel.tsx`）。
- 后台端口缺方法：管理员只读记忆文档列表；默认技能清单读写；调度策略读写与 Worker 状态；Web 搜索设置读写；策展更新。

### 5.3 用户侧页面缺口

- 技能目录/详情/安装/收藏/附加：UI 骨架在 `features/skills`，缺真实数据接线（3.1–3.2）。
- 插件中心：`features/skills/ui/plugins-page.tsx` + 设置弹窗骨架，缺接线。
- 姿势目录与选用：当前仓无对应用户侧页面与端口（3.6）。
- 偏好/记忆/模板：`features/account` 三个 pane 骨架在，写链路全部 disabled（3.7–3.9）。

### 5.4 服务层形态说明

- 当前 `web/src/services/api/` 仅 `canvas.ts`、`http.ts`；旧扁平 `admin-skills.ts`/`skills.ts`/`plugins.ts`/`plugin-catalog.ts`/`workbench.ts`/`pose-library.ts`/`admin-agent-memory.ts`/`agent-memory.ts`/`agent-shared-preferences.ts`/`admin-skill-defaults.ts`/`admin-agent-settings.ts` 不整体回迁。新域按 gen2 走 `features/<域>` 端口 → `app/adapters` 适配器 → 后端 api 合同；HTTP 收发集中在 `services/api/http.ts` 模式。

## 6. 优先级 / 施工顺序与复用判断

### 6.1 建议顺序（收益/依赖排序）

1. **workbench 模块内修补（最近已实现，先收尾）**
   - 后台列表含停用项；独立 publish/unpublish；旧扩展字段对齐；前端 `listWorkbenchTools` 接线。
   - 理由：服务/store/HTTP/装配已落地，缺口局部；先消除 D 组最接近可用的一块。
2. **`capability/skills`（技能包 + 策展）**
   - 后台技能目录/管理 + 用户目录/安装/收藏 + curation 根/分类/归属；迁移、合同、HTTP、装配一次成型。
   - 依赖：assets（图标/展示图引用）、audit（写操作审计）。
3. **`capability/poselibrary`（姿势库）**
   - 来源/条目/导入/同步/批量；图片二进制复用 assets。
4. **`capability/plugins` + `capability/prompts`**
   - 先与 channeladmin/provider/protocol 对齐插件边界；模板域独立落地。
5. **`capability/agentmemory`（记忆/偏好/默认技能/调度/搜索）**
   - 依赖 agentgateway 转发合同与 Agent SDK v2 字段对齐；最后接通管理面策略与用户记忆/偏好写链路。
6. **legacy `/tools` 快捷工具库**：先做存废裁决；保留则并入 skills 或 workbench 目录建模，不单独起包。

### 6.2 复用判断

- **assets**：工具图标/封面、姿势原图/缩略图一律 ResourceID 引用；本域不建对象存储、不复刻上传分片。
- **policysettings**：仅纯策略开关/限额键挂靠；多表 + 修订号的域（记忆、默认技能、模板、姿势、插件）独立成包。
- **audit**：管理面写操作接审计下沉，参照 `assembly/workbench.go:240`。
- **task**：工作台提交经现有 task capability 适配器（`assembly/workbench.go:236` `workbenchTasksAdapter`），不另起提交链路。
- **agentgateway**：不改其转发/签发职责；新 agentmemory 包由 assembly 注入网关所需端口。
- **foundation/toolcatalog**：继续只承载装配期只读内置工具目录；持久化技能/插件目录不写入该包。

### 6.3 待确认事项（不得在施工前当作既定结论）

- 旧 GORM 模型是否存在 `TableName()` 覆盖；上文表名按 GORM 默认蛇形复数推断，落地前需核对旧 schema/迁移实录。
- 旧插件本体登记形态（bundled 清单 vs 上传包记录）与 gen2 持久化方式。
- 旧 `/tools` 快捷工具库是否在 gen2 保留。
- Agent SDK v2 合同中 `SkillIDs / AllowUserSkills / Memory` 与 Go 侧 agentmemory 合同的字段映射（`docs/design/gen2/agent-sdk-v2-interfaces.md:206-208`）。
- 会话级技能归属表（旧仓 `agent_conversation_skills` 类）是否在 gen2 重建。
