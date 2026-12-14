# 支柱 4 业务逻辑蒸馏：剧集、工作台、AI 评图、方舟、辅助域与退役域清单

> **旧仓坐标基线**：`D:/DevProjects/pr10-agent-sdk-v2`（HEAD `1b8377ae5`，只读查证）。  
> **新仓落点**：`modules/workbench`（Slice 2）、`modules/drama` & `modules/critique`（Slice 4）、外围 `ark`/`prompts`/`inspirations`（Slice 5）。

---

## 一、✅ 已验证的旧仓业务逻辑（继承核心规则与边界）

### 1. Drama & Production（`drama` 13,007 LOC / `production` 3,000 LOC → `modules/drama`）
- **生命周期与并发池**：`DramaProduction` 状态 `draft | running | paused | completed`，阶段 `bible -> produce -> done`；分集 `queued(0) -> script(1) -> prompts(2) -> review(3) -> video(4) -> render(5) -> done(6)`（修改只回退受影响最早阶段，成片置 `final_stale=true`）。`DramaJob` 分 `PoolText`/`PoolImage`/`PoolVideo`/`PoolRender` 四池，按 `Priority` 降序 + `CreatedAt` 升序派发。
- **边界条件**：章节 `1..3000`、单章 `<= 60,000` 字、整本 `<= 6,000,000` 字、名 `<= 80` 字；并发 `1..16`（默认 `4`）、每集最多 `12` 章、`40,000` 字、参考图上限 `20`；制作窗口 `6` 集；视频提示词从 `promptMaxChars` 减去参考图头后不足 `300` 字拒绝，超长自动精简最多 `2` 次；单镜上限 `60s`、段长 `[4, 60]s`、默认转场 `150ms`；画布登记上限 `64`、导出 ZIP 上限 `8GB` / 封面 `20MB`。
- **事务 CAS 与容错**：`drama/store/jobs.go:17-54` `CommitJobTask` 在同一事务内校验配额、提交任务并条件更新 `BindDramaJobTask`（`COALESCE(task_id,'')=?`），冲突回滚整事务。`syncRunningJob` 先 `recordDramaJobCost` 去重再应用业务结果；账单未结算或尾帧抽取中返回 `dramaSyncDeferred` 下轮重试；积分不足暂停作品；并发满不标记 job 失败。
- **权限与循环**：`OwnedDrama` + `FeatureShortDrama`；`dramaRuntime.Start` 每 `3s`（或唤醒）扫描最多 `20` 个运行项目，与 `dramaTaskResultApplier` 共用 Redis 分布式租约 `drama:<projectID>`（`2m` TTL）。

### 2. Workbench（`workbench` 1,738 LOC → `modules/workbench`）
- **核心业务规则**：工具目录 CRUD、推荐序、输入合同 `InputContract` 与参考槽位 `ReferenceSlot` 验证（参考图 `<= 20`、校验工具 `referenceKinds`、禁前端传 `apiKey/baseUrl/url/headers` 与 `UserChannelID`）。
- **批次与幂等台账**：`batch.id` `8..64` 位 `[A-Za-z0-9_-]`、`1 <= count <= 20`、`0 <= index < count`；`(user_id, batch_id, batch_index)` 唯一约束，保障同批同序同请求重投返回原任务、改请求体报冲突。前端工作台串行逐槽提交，遇错即 `break` 保留已成功槽位回执。

### 3. AI 评图（原 `creation_runs` 唯一消费方 → `modules/critique`）
- 旧仓仅 `ai-art-critique-modal.tsx:205-255` 活跃消费 `/creation-runs`，其余 `CreationRun` 代码在前端零引用。绿地以 `modules/critique` 承载评图报告指纹与归属，任务与计价走 `task` + `generation` + `billing` 门面，Agent 侧走 `Agent SDK 2.0`。

### 4. Ark / Tools / Prompts / Inspirations / SiteOps（Slice 5 按准入规则落包）
- **Ark**（3,734 LOC）：三类素材组 `real`（H5 活体认证，默认 `5` 组 / `365d`）、`virtual`（`AIGC` 组，默认 `10` 组）、`ip`（管理员建并授权最多 `500` 人），每组 `<= 200` 份；每小时认证 `<= 20` 次、会话 TTL `30m`、同步轮询 `3m`；H5 回调凭一次性 `state`（`16..64` 位）+ 加密 `BytedToken` + IP 限流；建组/认证先冻结积分再调方舟，失败退单；`MaintenanceLoop` 每 `30s` 清理过期会话与 `2h` 陈旧冻单、刷新 `processing` 素材（每次 `20` 条）。
- **Tools**（4,238 LOC）：4 类 `style|motion|nine_grid|effect`，禁用嵌套 `@[tool:]`，内置不可删；RunningHub 工作流固定用积分 `APIKey`。
- **Prompts**（1,688 LOC）：`inherit|append|rewrite`，`StyleProfile <= 200`/人。
- **Inspirations**（986 LOC）：仅同步 CC BY 4.0 中文条目，列表上限 `3000`、缓存 `5m`；每 `10m` 检查（正常 `6h`/出错 `1h`）持 Redis 锁 `inspiration-feed-sync`（`15m`）。
- **Appearance / Announcement / HostUpdate**：Logo `5MB`/Poster `10MB`/Video `256MB`、`BrandSlug <= 48`；公告图 `10MB`/草稿 `24h`；`host-updater` Unix Socket + `CANVAS_UPDATER_TOKEN >= 32` 常量时间比对 + `RequireAdmin`。

---

## 二、❓ 待确认的假设
1. 第三方中转渠道若伪装 `volcengine-ark-*` 模型名导致 `ReferencePreparation.Prepare` 自动预同步 `asset://`，Slice 5 接入 Ark 时需确认具体白名单判定规则。
2. `inspirations`、`ark`、`prompts`、`siteops` 在 Slice 5 开工前需逐项过 Gen2 "门面准入三选一" 与数据所有权核对（是否并包还是独立 `capability`/`modules`）。
3. `host-updater` 宿主机 daemon 在绿地生产部署方案中是否仍需保留。

---

## 三、🛠️ 明确改变、退役与绿地重写裁决

1. **`ecommerce*`（18,226 LOC）彻底退役**：
   - 前后端均**不建立** `ecommerce` 任何域、表、字段或适配器；
   - `workbench` 彻底清除 `BusinessRef{Application: "ecommerce"}`、`"ecommerceProjectId"` 与 `RequireOwnedEcommerceProject` 等硬编码历史包袱（归零）。
2. **`shortplay`（6,455 LOC）彻底退役**：
   - 前后端均**不建立** `shortplay` 域及 `6` 张表；
   - 用户明确裁定：**`shortplay` 独有的「自由画布资产收录（`AdoptShortplayAsset`）」与「角色音色样本（`QueueShortplayAssetAudio`）」不迁入 `modules/drama`**。
3. **`creationplatform`（5,597 LOC）与 `CreationRun` 彻底退役**：
   - **不建 `/platform/v1` 与 `/api/creation-runs`**；
   - `SubmitResolved`、幂等台账并入 `task`；报价归 `billing`；载荷/目录与能力校验归 `generation` + `logicalmodel`；批量与目录归 `modules/workbench`；AI 评图迁 `modules/critique`。
4. **领域包薄厚原则重申（Gen2 §3.7）**：
   - `modules/drama` 的计价映射只允许输出计费项集合调 `billing.Quoter`，**禁止域内自算 `Quote(seg)`**；
   - `modules/workbench` 的 `governance/` 只允许消费 `audit`/`assets`/`policysettings` 端口，**禁止自持 `AdminGate`/`ResourceAccessIssuer`/`FeatureGate` 实现**。
