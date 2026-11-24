# Studio → world-model 来源与基线冻结

本文件是 P0（冻结来源与能力账本）的基线记录。所有结论都对应可重跑的命令或本工作区内的报告文件；机读证据保存在 `.local/studio-world-model-evidence/reports/`，该目录被 Git 忽略，只在本机可读。

## 1. 结论摘要

1. 官方基线确认为 **ddcat v1.8.6**（tag `bce8afb625be27fb317424fe790f5809c7ece6e2`，2026-11-17）。用交付 ZIP 与该 tag 全量逐字节比对，得到 **6171 相同 / 461 修改 / 2028 新增 / 1 删除**，与交付方自述数字完全一致；以 v1.8.7 为基线反向比对得到 **5865 相同 / 767 修改 / 2028 新增 / 80 缺失**，也与自述的「767 改 / 80 缺失」一致。两个方向互相印证基线判定正确。
2. 目标分支 `world-model` 在核对时仍为 `0fa00589e412964f0d67a8dc9e585f453d56f51f`，与交接文档记录一致；`main` 为 `036b9190e56158e8fbe12912469bf59c2a8e2226`。本次未改用其他分支。
3. 三棵树的关系不是「Studio = 官方 + 二开」这么简单：world-model 已经按自己的映射吸收了官方 v78–v93 的迁移（映射到 fork v86–v101），但**缺官方 v94–v105 共 12 个迁移及其功能代码**。因此本工程包含三份独立差异：
   - A. 官方 v94–v105 的上游增量（world-model 未吸收）；
   - B. Studio 二开增量（相对 v1.8.6 的 2028 新增 / 461 修改 / 1 删除）；
   - C. world-model 自有能力（预演、Agent 运行时、画布命令与任务回写等），必须保留。
4. 数据库账本三方对照：官方 v1.8.6 主账本 103 项（最大 v105）+ 独立 `yingce_schema_migrations` 4 项；Studio 主账本 108 项（最大 v110）+ 同一份 yingce 4 项；world-model 主账本 94 项（最大 v110）、**完全没有 yingce 账本**。三方数字相同（110）但历史不同，恰好是计划 §6 第 1 类失败，不能据数字相等判断可直连。
5. Studio 的 `openapi.yaml` 与官方 v1.8.6 **完全相同**（218 个操作，0 差异），说明二开从未把新接口写进规范。二开的接口清单只能从路由代码取；本次从路由片段差分得到 28 条二开路由。
6. 文件级三方分类（对能力判断有参考价值，但不能冒充能力结论）见 §5；`backend/internal/agent/*`、`backend/agent-runtime/pi/*`、`cloud_agent_*` 等区域的路径缺失主要是 fork 重写/改名所致，必须按能力比对，不能按文件复制。

## 2. 工作区与固定版本

| 项 | 值 |
| --- | --- |
| 实施工作区 | `previs-world-4ai/.local/worktrees/studio-world-model-port`（由 `previs-world-4ai` 的 `git worktree` 创建） |
| 分支 | `codex/studio-world-model-port` |
| 固定基线 | `0fa00589e412964f0d67a8dc9e585f453d56f51f`（= 远端 `world-model`） |
| 远端 | `canvas4ai = https://github.com/AetherNo2332/open-ai-canvas4AI.git`；`origin = https://github.com/ddcat-ai/open-ai-canvas.git` |
| 远端 refs 核对时间 | 2026-11-24，`git ls-remote canvas4ai world-model main` |
| 克隆的官方 tag | `v1.8.6` = `bce8afb625be27fb317424fe790f5809c7ece6e2`；`v1.8.7` = `0b2bb534eeeb24eeaf5bce16429d1c75fe6093e9`（仅用于反向校验基线） |

本工作区不修改 `previs-world-4ai` 主工作区。主工作区在核对时无已跟踪修改；本工作区在自己的分支上提交。

## 3. 来源物料

| 物料 | 路径 | 事实 |
| --- | --- | --- |
| 交付 ZIP | `C:/Users/13537/Desktop/Studio-source-4b9b4930.zip` | 488,769,459 字节，mtime 2026-11-24 04:08；9499 个条目（839 个目录 + 8660 个文件），全部位于 `Studio/` 前缀下 |
| 文本提取树 | `.local/studio-port-analysis-20261124/Studio`（父仓库内） | 6111 个文件；早前分析轮跳过大型静态资源与二进制，**不能用于打包发布** |
| 差异清单（用户粘贴） | `C:/Users/13537/.codex/attachments/aebf5a14-.../已粘贴的文本.txt` | 122 行；其统计本轮已独立复现（§4） |
| 方案 | `docs/superpowers/specs/2026-11-24-studio-world-model-design.md` | 已复制入本工作区并纳入交付 |
| 主计划 | `docs/superpowers/plans/2026-11-24-studio-world-model-port.md` | 同上 |
| 执行补充 | `docs/superpowers/plans/2026-11-24-studio-world-model-execution.md` | 同上 |
| 官方 v1.8.6 树 | `git archive v1.8.6` 解包到 `D:/oawm-evidence/v186` | 6633 个文件 / 578,410,291 字节。放在仓库外短路径，因为证据目录路径加上 `web/public/inspiration-thumbs/...` 会超过 Windows 260 字符上限 |

## 4. 官方基线确认（独立复现）

方法：`zip_vs_tag.py` 一次性读取 ZIP 全部条目与 tag 全部 blob，两侧都把 CRLF 折成 LF 后比较 SHA-256；二进制同样折叠，保证比较对称。

| 基线 | 相同 | 修改 | 新增 | 缺失 | 自述数字 | 结论 |
| --- | --- | --- | --- | --- | --- | --- |
| v1.8.6 | 6171 | 461 | 2028 | 1 | 6171 / 461 / 2028 / 1 | 完全一致 |
| v1.8.7 | 5865 | 767 | 2028 | 80 | 767 改 / 80 缺失 | 完全一致 |

新增 2028 的分布（相对 v1.8.6）：`web` 1783、`backend` 104、`.taste-skill` 57、`scripts` 39、`plugin-packages` 28、`docker` 6、`docs` 6、`.agents` 5。相对 v1.8.7 时 `modified` 升到 767、`missing` 升到 80，正是因为基线后退到了错误的版本，进一步说明 v1.8.6 才是 Studio 的父基线。

唯一的删除项：`web/src/pages/tasks/task-detail-modal.tsx`（被作品查看器取代），与交付方描述一致。

## 5. 三组差异

### 5.1 Studio → 官方 v1.8.6（= 二开增量）

见 §4。这是二开的权威清单，共 2490 个路径发生增删改。

### 5.2 目标 → 共同基线

- `git merge-base 0fa00589e v1.8.6` = `db2bb37336dfaa8c498d5715a5292adf732451f0`（2026-11-10，`fix(ecommerce): 保留相邻草稿轮次边界并忽略已归档任务重放 (#1014)`）。
- 从共同基线到 `world-model`：1464 个提交不在 v1.8.6 中；`git diff --shortstat db2bb3733 0fa00589e` = 2134 文件 / 257,678 插入 / 85,978 删除。这是 fork 自有能力的规模，绝大多数要保留。
- 从共同基线到 `v1.8.6`：132 个提交；`git diff --shortstat db2bb3733 v1.8.6` = 1596 文件 / 130,933 插入 / 25,741 删除。
- 但「132 个提交不可达」高估了真实内容缺口：world-model 通过自己的迁移映射已经吸收了官方 v78–v93 的内容。按账本名比对，真实的上游缺口是 **官方 v94–v105 共 12 项**（§6）。

### 5.3 Studio 与目标的全路径分类

`three_way.py` 把每一条路径归入唯一类别。Studio 侧「是否存在」取自交付 ZIP 的条目列表（权威），内容哈希取自文本提取树；提取树里没有的大资源标记为 `asset_unverified`，不做猜测。

| 类别 | 数量 | 含义与处理方向 |
| --- | --- | --- |
| `identical` | 3562 | 三方一致，无需动作 |
| `studio_modified_only` | 236 | 只有 Studio 改了，目标仍是官方内容 → 可直接移植 Studio 版本（P4/P5） |
| `target_modified_only` | 952 | 只有目标改了 → 保留目标实现 |
| `conflict_both_modified` | 199 | 双方都改且不同 → 必须按行为融合，不能选边（P5 重点） |
| `converged` | 0 | 文本层面双方没有改出同一结果 |
| `studio_new` | 2028 | Studio 新增（= 二开新增清单），其中 1728 是静态资源，300 是代码/文档/脚本 |
| `upstream_gap` | 924 | 官方 v1.8.6 与交付都有、目标没有 → 上游同步 + 二开移植的主要工作量 |
| `target_new` | 1352 | 目标新增 → world-model 自有能力，必须保留 |
| `studio_deleted` | 1 | `web/src/pages/tasks/task-detail-modal.tsx` |
| `target_deleted` | 0 | 目标没有删除官方保留的文件 |
| `asset_unverified` | 759 | 二进制/静态资源，只核对了路径存在性，未比内容 |

`upstream_gap` 的区域分布（按关键词粗分，用于排期，不作为能力结论）：`web` 508（其中 198 个是 woff2 字体、152 个 `.ts`、121 个 `.tsx`）、`backend` 363（346 个 `.go`）、`plugin-packages` 28、`docs` 16、`yingce-agent` 5、`assets` 3、根 1。按功能粗分：字体 198、MCP 40、官方素材/角色 33、上游旧 Agent 运行时 27、站点流量 17、微信登录 12、创作历史 9、渠道站点 9、API 日志内容 6、剧集造型 4、方舟私有资产 2、其他 567。

**必须强调的边界：** `upstream_gap` 里的 `backend/internal/agent/*`、`backend/agent-runtime/pi/*`、`cloud_agent_*` 等，是上游旧 Agent 运行时；world-model 已用独立 `agent/` Worker 与 Pi 集成替换。这些路径「缺失」不等于能力缺失，必须按能力和合同比对（计划 §2.3 已给出同样判断）。本文件只冻结路径事实，能力结论留到 P2/P5。

## 6. 数据库迁移账本对照

抽取方式：读取 `backend/internal/database` 全部非测试文件中的 `migration{version,name,checksum}` 声明，按 `yingceSchemaMigrations` 声明位置切成两个账本；排除 `migrationsForDatabase` 里为兼容旧顺序而运行时生成的 v6/v7 字面量。

| 账本 | 官方 v1.8.6 | Studio | world-model |
| --- | --- | --- | --- |
| 主账本项数 | 103 | 108 | 94 |
| 主账本最大版本 | v105 | v110 | v110 |
| yingce 账本 | 4 项（最大 v4） | 4 项（同官方） | **无** |

- **官方 v1.8.6 有、world-model 没有的 12 项**（上游缺口）：`drama_cast_styles_import`(v94)、`ark_private_asset_binding_identity`(v95)、`canvas_unified_text_nodes`(v96)、`channel_websites`(v97)、`api_log_generation_content`(v98)、`site_traffic_events`(v99)、`agent_mcp_connections`(v100)、`creation_conversation_history`(v101)、`wechat_oauth`(v102)、`mcp_tenant_boundaries`(v103)、`agent_storage_limits`(v104)、`image_usage_billing`(v105)。
- **world-model 的映射**：官方 v78–v93 共 16 项已改名映射到 fork v86–v101（名称与 checksum 不同，语义对应）；fork 自有迁移占 v78–v85、v108–v110。
- **Studio 二开新增的 5 项**：`studio_membership`(v72)、`studio_invitations`(v73)、`studio_special_invited_pricing`(v74)、`studio_content_moderation`(v75)、`supplier_bill_reconciliation`(v82)。Studio 为插入这 5 项，把官方 v72–v105 整体后移到 v76–v81、v83–v110，并给 `name`/`checksum` 加 `-studio-` 后缀。
- **含义**：即使某库 `schema_migrations` 最大版本同为 110，三方的 (version, name, checksum) 三元组也可能互不相同。任何连接真实库的动作都必须先按账本逐项校验，不能只看版本号。
- **yingce 账本**：官方 v1.8.6 就带有 `official_assets` 等 4 项独立账本，不是 Studio 二开独有。world-model 完全没有这张表，属于上游缺口的一部分。

## 7. API 规范差异

| 比较 | 左 | 右 | 共享 | 仅左 | 仅右 |
| --- | --- | --- | --- | --- | --- |
| 官方 v1.8.6 ↔ Studio | 218 | 218 | 218 | 0 | 0 |
| 官方 v1.8.6 ↔ world-model | 218 | 267 | 140 | 78 | 127 |
| 路由片段（官方 ↔ Studio） | 682 | 710 | 682 | 0 | 28 |
| 路由片段（官方 ↔ world-model） | 682 | 660 | 593 | 89 | 67 |

- Studio 的 OpenAPI 与官方完全相同 → **二开没有把新接口写进规范**，二开 API 面只能从路由代码取证；本次取到 28 条（§`api-data-map.md`）。
- 官方规范里有 78 个操作在 world-model 规范中不存在（MCP、memories、微信登录、飞书、创作会话、渠道站点、剧集演员、`/auth/register`、`/payments/orders` 等）。这既可能是实现缺口，也可能只是规范没跟上；**本轮只登记规范差异，未据此判定实现缺失**，实现级核对留到 P1/P3。

## 8. 基线验证

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 后端编译 | `cd backend && go build ./...` | 通过（exit 0，日志 `logs/backend-build.log`） |
| 后端全量测试 | `cd backend && go test ./...` | 见 `validation-log.md` |
| 前端依赖 | `cd web && bun install --frozen-lockfile` | 见 `validation-log.md` |
| 前端 typecheck / build / test | `bun run typecheck`、`bun run build`、`bun run test` | 见 `validation-log.md` |
| 架构守卫 | `go test -count=1 ./internal/architecture` | 见 `validation-log.md` |
| Agent Worker | `cd agent && npm ci --ignore-scripts && npm test` | 见 `validation-log.md` |
| 真实 Studio UI 截图基线 | 需运行 Studio 全栈（数据库、渠道、账号） | **未执行**：无授权启动其服务栈，也没有可用账号/渠道；仅记录为待外部条件项 |

`bun scripts/verify-before-push.mjs --base 0fa00589e --mode full --plan-only` 已执行，输出的检查计划包含 `web`（格式/typecheck/lint/test/E2E）、后端四片 app + rest + gofmt + vet + 架构基线 + 工具合同、`agent`、`docs`、部署命令与真实 Agent smoke。本机缺少 Chrome E2E、PostgreSQL/Redis、真实渠道等条件，逐项取舍写进 `validation-log.md`，不把未跑写成通过。

## 9. 真实数据库副本（用户 2026-11-24 提供）

用户提供的副本：`D:/open-ai-canvas/.local/archive/zaojing-open_ai_canvas-20261124T073810.dump`（不在本工作区，未提交，未修改）。只做了只读检查：

| 项 | 实测 |
| --- | --- |
| 格式 | PostgreSQL 自定义格式（`PGDMP`），gzip 压缩，pg_dump 17.11 |
| 大小 | 36,613,790 字节（约 34.9 MiB） |
| 库名 | `open_ai_canvas` |
| 导出时间 | 2026-11-23 23:38:10 UTC（= 2026-11-24 07:38 +08:00） |
| 表数量 | 172 张基础表（`information_schema` 实测；TOC 里 344 条 = 172 张表 + 172 条 TABLE DATA） |
| 主账本 | `schema_migrations` 109 行，版本 1–110，**只缺 v44**（保留号），无重复版本 |
| 独立账本 | `yingce_schema_migrations` 4 行 |

主账本指纹（与 Studio 交付完全一致，证明这是 Studio 库而不是 world-model 库）：

| 版本 | name | checksum |
| --- | --- | --- |
| 72 | `studio_membership` | `sha256:studio-membership-v72-20261027` |
| 73 | `studio_invitations` | `sha256:studio-invitations-v73-20261028` |
| 74 | `studio_special_invited_pricing` | `sha256:studio-special-invited-pricing-v74-20261030` |
| 75 | `studio_content_moderation` | `sha256:studio-content-moderation-v75-20261030` |
| 76 | `referral_center` | `sha256:referral-center-studio-v76-20261027` |
| 82 | `supplier_bill_reconciliation` | `sha256:supplier-bill-reconciliation-studio-v82-20261103` |
| 105 | `agent_mcp_connections` | `sha256:agent-mcp-connections-v100` |
| 110 | `image_usage_billing` | `sha256:image-usage-billing-v105` |

独立素材账本的真实名字（此前是按代码推断的，**已被真实数据纠正**）：

| 版本 | name |
| --- | --- |
| 1 | `official_assets` |
| 2 | `official_asset_recommendations` |
| 3 | `official_character_snapshots` |
| 4 | `official_recommendation_consent`（原先误写为 `official_asset_recommendation_authorization`） |

对计划的影响：

- P6 的「拿不到副本」前置条件**已解除**：引擎为 PostgreSQL 17，副本大小 34.9 MiB，位置在本机归档目录。仍缺：这份副本对应哪个环境（`zaojing`）、是否为脱敏副本、切换窗口。
- 「同 schema 号不同历史」从推断变成实测：目标库若直接连这个副本，v72 的期望名是 `referral_center`，实际是 `studio_membership`，`MigrateSchema` 会以「名称不一致」拒绝——这正是我们要的行为。
- 172 张表是物理结构清点的新基线，P6 的 inspect/plan 应以它为对照，而不是只看迁移号。

### 9.1 已恢复并核对（隔离容器，未写回源）

副本已被恢复到一个**隔离 PostgreSQL 容器**（`--network none`、无发布端口、独立数据卷、dump 目录只读挂载），`pg_restore --exit-on-error` 退出码 0。恢复后核对：

| 项 | 实测 |
| --- | --- |
| 基础表 | 172 |
| 主账本 | 110（`max(version)`） |
| yingce 账本 | 4 行 |
| 规模（约） | 用户 18、邀请 23/使用记录 13、画布 `canvas_projects` 39（`projects` 表为 0，勿混）、资源 1274、素材 1457、任务 1151、订单 1089、积分流水 2497、API 调用日志 2759、任务日志 3266、Agent 事件 4371、电商知识条目 79475、技能文件 6817 |

规模结论：这是一个**小体量但真实在用**的库。邀请功能确实在用（23 张码、13 次使用），会员授权、审核案子、供应商对账都是 0 行——功能上线了但没被使用，迁移时仍要保留结构与代码。

### 9.2 表清单差异（Studio 172 张 vs 目标 v115 193 张）

只出现在 Studio（17 张）——全部落在已知的上游缺口：

`official_assets`、`official_asset_imports`、`official_asset_recommendations`、`yingce_schema_migrations`（U01）；`mcp_connections`、`mcp_connection_grants`、`mcp_server_templates`、`mcp_storage_usages`、`mcp_tool_executions`（U02）；`channel_websites`（U05）；`site_traffic_events`（U04）；`creation_conversations`、`creation_conversation_messages`、`creation_conversation_resources`（U08）；`agent_storage_usages`（U08）；`channel_catalog_snapshots`、`channel_protocol_selections`。

最后两张表在 Studio 里**不由迁移创建**：模型定义在 `model/channel_website.go`，`migrations.go` 里没有任何 AutoMigrate 引用，只有测试直接建表。移植时应把它们并入「渠道站点」迁移（v116+ 一侧），而不是照抄 Studio 的运行时建表方式——否则账本与实际结构会再次脱节。

只出现在目标（38 张）：fork 的 Agent 运行时（`agent_*` 20 张）、画布命令与任务回写（`canvas_command_*`、`canvas_entity_versions`、`canvas_media_versions`、`canvas_task_*` 等 13 张）、创作平台（`platform_*` 3 张）、`cloud_agent_pi_entries`、`user_agent_shared_preferences`。这些是 world-model 自有能力，Studio 侧没有，**必须保留**。
- 本轮**没有**恢复这份副本，也没有读用户/订单等业务行；只提取了账本与表清单。任何恢复必须进隔离 PostgreSQL 实例并确认不会写回原库。

## 10. 未验证项与需要的外部事实

- 真实 Studio 库：引擎（PostgreSQL 17.11）、副本（2026-11-24 提供，34.9 MiB）、存放位置（本机归档目录）已确认，见 §9；**仍未知**：这份副本对应哪个环境、是否脱敏、行级规模、切换窗口。不据「schema 同为 110」推断兼容——副本已证明其账本与目标完全不同。
- 副本尚未恢复、未做行数/引用/账务核验；P6 的 inspect→plan→import→verify 与中断续跑演练仍未执行。
- 真实支付、短信、支付宝、微信登录外发：未授权，未执行。
- 真实模型渠道验收：未执行（无渠道凭据）。
- Real-ESRGAN 引擎、抖音解析服务、`.taste-skill` 素材的可用性与许可：仅核对路径存在，未运行、未做法务判断。
- Studio 的 `web/public` 大资源（1654 个）内容未与官方比对（只在 `asset_unverified` 中登记路径存在）。

## 11. 复现命令

```bash
# 基线事实
git -C <worktree> rev-parse HEAD
git ls-remote canvas4ai world-model main
git fetch origin tag v1.8.6 --no-tags
git merge-base 0fa00589e v1.8.6

# 官方树（短路径，避免 Windows 长路径）
git archive --format=zip -o .local/studio-world-model-evidence/v186.zip v1.8.6

# 三组差异
python -B .local/studio-world-model-evidence/tools/zip_vs_tag.py \
  --zip <Studio zip> --repo . --tree v1.8.6 --strip-prefix Studio/ \
  --out .local/studio-world-model-evidence/reports/studio-vs-v186.json
python -B .local/studio-world-model-evidence/tools/three_way.py \
  --official D:/oawm-evidence/v186 --studio <Studio extraction> \
  --studio-zip <Studio zip> --strip-prefix Studio/ --target . \
  --out .local/studio-world-model-evidence/reports/three-way.json
python -B .local/studio-world-model-evidence/tools/migrations.py \
  --root D:/oawm-evidence/v186 --root <Studio extraction> --root . \
  --out .local/studio-world-model-evidence/reports/migrations.json
python -B .local/studio-world-model-evidence/tools/openapi_paths.py \
  --left <official>/backend/internal/handler/openapi.yaml \
  --right backend/internal/handler/openapi.yaml \
  --left-name official --right-name target \
  --out .local/studio-world-model-evidence/reports/openapi-diff-official.json
python -B .local/studio-world-model-evidence/tools/route_diff.py \
  --left <official> --right <Studio extraction> \
  --left-name official --right-name studio \
  --out .local/studio-world-model-evidence/reports/routes-official-vs-studio.json
```

分析脚本本身放在 `.local/studio-world-model-evidence/tools/`（Git 忽略）。它们是一次性取证工具，不是产品运行时的一部分；需要重跑时按上表重建。`D:/oawm-evidence/v186` 是仓库外的可重建解包目录。
