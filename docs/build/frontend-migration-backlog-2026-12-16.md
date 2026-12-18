# 老项目前端功能迁移：现状对账 + 后端待办登记（2026-12-16）

> 定位：**只登记、不施工**。回答"老项目前端侦察是否已存在""新项目前端做到哪""要逐步迁功能还缺哪些后端包"。
> 范围：只读老项目 `F:\Trae projects\open-ai-canvas-pr3`，不改任何老项目文件；本文件登记在 `docs/build/`，不动 `docs/design/gen2/` 设计定稿与 `AGENTS.md`。
> 证据以当前磁盘代码与设计定稿为准；行号仅供追溯，符号名优先。

---

## 0. 一页结论

| 问 | 答 | 证据 |
| --- | --- | --- |
| 老项目前端技术栈/架构侦察是否已存在？ | **已存在，且已成体系，无需重做**——三类共 5+ 份只读侦察档案 | `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §2/§6.8/§6.9/§10；`docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`；`docs/build/recon/2026-12-15-feature-map/` 6 份；`docs/build/canvas-frontend-parity-plan-2026-12-14.md` |
| 新项目前端做到哪？ | **只落地 canvas 一个域的骨架**（P1–P5 大部），其余 12 域未建 | `web/src/features/` 仅 `canvas/`；`web/src/app/router.tsx` 只有 `/`、`canvas/:canvasId`、`*` |
| 新项目后端做到哪？ | **5 个 capability + canvas 域内核**；generation/task/eventbus/logicalmodel/provider/skills/tools 全缺；canvas 三端口无实现、无 HTTP 面、无落库 | `backend/capability/` 仅 assets/audit/billing/identity/policysettings；`backend/modules/` 仅 canvas；`backend/assembly/slice1.go` 未接 canvas |
| 下一步怎么走？ | canvas 走 `parity-plan` P6「等后端」；其余域按 §2 迁移清单逐域起，每域先补后端契约再建前端 | 见 §2、§3 |

---

## 1. 老项目前端侦察资产清单（回答"是否存在"）

侦察不是空白，而是**三批、按时间收敛**的完整档案，直接可当迁移输入：

| 批次 | 文件 | 覆盖了什么 | 可否作为迁移依据 |
| --- | --- | --- | --- |
| ① 技术栈/架构总侦察（12-14） | `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §2（技术栈多实现并存、资源串行加载、i18n 未收敛、分层缺 features 边）、§6.8（13 域功能覆盖对账，带 `pages/`/`services/` 路径证据）、§6.9（保留的栈无关原则 + 已废弃判断）、§10（素材索引） | 全局技术栈裁决 + 功能地图 + 反面案例 | ✅ 设计定稿，直接依据 |
| ② 画布编辑器逐文件测绘（12-14） | `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` | 路由、外壳、工具条/浮层、视口、节点外观、选择手势、面板/弹窗、设计系统 token、i18n、图标、动效、关键依赖 | ✅ 功能/外观对照基准 |
| ③ canvas 域深度侦察（12-15，并行子任务） | `docs/build/recon/2026-12-15-feature-map/`：`00-shared-brief.md`（硬边界）、`10-canvas-prd.md`（功能地图）、`10b-canvas-node-and-interaction-spec.md`（可测断言）、`11-canvas-backend-codemap.md`、`12-canvas-frontend-codemap.md`、`13-canvas-gap-vs-gen2.md`（缺口） | canvas 前后端代码地图 + 节点/交互规则 + 对照 gen2 的缺口 | ✅ 窄而深，canvas 迁移首选 |
| ④ 效果对齐方案（12-14） | `docs/build/canvas-frontend-parity-plan-2026-12-14.md` | G-01~G-14 缺口登记、D1–D3 裁决、P1–P6 施工批次、写域文件级清单 | ✅ 前端施工排期表 |
| 补充 | `docs/build/recon/2026-12-15-node-chrome/`（text/markdown、node chrome、connections、panel composer）、`docs/build/canvas-node-types-batch-2026-12-15.md`、`canvas-node-chrome-parity-2026-12-15.md` | 节点外观/连线的逐项对齐 | ✅ 节点细化依据 |

**结论**：不需要再对老项目做前端侦察。缺的是把侦察结论**逐域施工**，以及补上被侦察识别为缺口的后端能力。

---

## 2. 前端功能迁移清单（13 域，按 §6.8.1 域划分）

状态口径：`前端已建` = 有 `web/src/features/<域>/`；`后端已建` = 有 `backend/modules/<域>/` 或对应 capability。

| 域 | 老项目功能基准（侦察证据） | 前端现状 | 后端现状 | 迁移阶段 | 后端依赖 |
| --- | --- | --- | --- | --- | --- |
| **canvas** | 画布/14 类节点/连线/槽位/预设/分镜/预演/批处理/图层/历史/性能/Agent（`recon/old-canvas-frontend-recon` §1–13） | ✅ 骨架已建（api/hooks/model/ui/messages 齐） | ⚠️ 域内核已建，**三端口无实现** | P6 收口（等后端） | B-01/B-02/B-03 |
| creation | 创作首页/灵感流/Agent 创作/会话历史/图文生成（`frontend-standard §6.8.1`） | ❌ 未建 | ❌ 无 module | M2 | B-03/B-04/B-06 |
| drama | 短剧制作台 项目→剧集→分镜→选角→配音→成片 | ❌ 未建 | ❌ 无 module | M3 | B-03/B-04/B-05 |
| shortplay | 短剧工作台 列表/新建/详情 | ❌ 未建 | ❌ 无 module | M3 | B-04/B-05 |
| ecommerce | 电商 Agent 创作流/营销素材/品类知识库/导出 | ❌ 未建 | ❌ 无 module | M4 | B-03/B-04/B-05 |
| workbench | 图片/视频工作台/批量/预设/场景库 | ❌ 未建 | ❌ 无 module | M2 | B-03/B-04 |
| agent（横切） | 公共 AI 面板 + canvas/drama/platform 适配器/会话/能力/模型选择/上下文预算/审批 | ❌ 未建 | ❌ 无 module（仅 `foundation/toolapi`） | M1（其他域前置） | B-03/B-06/B-07 |
| assets（横切） | 素材库/批量上传/ARK 认证/存储用量/外部源 Eagle | ❌ 未建 | ✅ capability 已建 | M1 | B-08 |
| tasks（横切） | 任务中心/详情/状态筛选/媒体同步 | ❌ 未建（canvas 有 task-panel 壳） | ❌ 无 module/capability | M1 | B-04 |
| skills（横切） | 技能库/插件中心 | ❌ 未建 | ❌ 无 capability | M4 | B-06 |
| account（横切） | 偏好/模型默认/渠道/ARK 资产/诊断/反馈/推广/钱包 | ❌ 未建 | ✅ identity/billing/policysettings 已建 | M1 | B-08 |
| admin（横切） | 40+ 后台子页 | ❌ 未建 | ⚠️ identity/billing 有 admin 面 | M4 | B-08 |
| foundation | i18n/services/shared/lib | ✅ 已建（i18n/shared/ui 14 件/services wire/lib） | ✅ foundation 10 包 | 随各域 | — |

**迁移顺序建议**：M1 横切底座（agent/assets/tasks/account 契约与门面）→ M2 creation/workbench → M3 drama/shortplay → M4 ecommerce/skills/admin。canvas 独立按 P6 收口，不阻塞其他域。

---

## 3. 后端待办台账（本次登记）

> 归属口径：**canvas 内**＝可在 `backend/modules/canvas` 推进；**外部**＝需新增 capability/module；**合同**＝接口形状需先裁决。
> 本节只登记与跟踪，不替代实现。与已有台账关系：`docs/build/canvas-external-capability-wiring-debt-2026-12-15.md`（W-01~W-06）、`parity-plan` §7（G-01~G-14）、`docs/superpowers/plans/2026-12-16-w4-debt-register.md`（W4 财务债）。**不重复登记**，本表聚焦"前端迁移新增暴露的后端缺口"。

| ID | 后端缺口 | 归属 | 证据（现状） | 挡住哪些前端功能 | 解除条件 |
| --- | --- | --- | --- | --- | --- |
| **B-01** | canvas 三端口（`Store`/`Authorizer`/`ChangeSink`）无真实实现，无 `store/`、`cmd/server`、装配接线，`canvas.New` 非测试零调用 | 外部（store/authz/eventbus 适配）+ 装配 | `modules/canvas/api/deps.go` 三端口；`find modules/canvas` 无 store 文件；`grep canvas.New` 非测试无命中；`assembly/slice1.go` 未 import canvas | canvas 保存/重开/历史/订阅全断；P6 无法收口 | 提供 SQLite+PG 双库 `Store`、`Authorizer`（直接用 `identity.Module`，端口 = identity 授权合同；kind `canvas` 注册进 identity scopes）、`ChangeSink`；`assembly/` 注入；契约测试通过。**注：复合主键契约是本条前置；身份投影 / Grant 翻译 / TTL 缓存适配器已按新方向归零，不再是前置** |
| **B-02** | `eventbus` 能力包不存在，`ChangeSource` 订阅端口未声明，`Subscribe.Changes` 无实现 | 外部 + 合同 + canvas 内 | `backend/capability/` 无 eventbus；`api/contract.go` 订阅形状冻结无实现；前端 `services/api/canvas.ts` 已写 SSE `changes()` 消费形状 | 实时唤醒、断线续读、变更权威；对应 W-04 | 外部给定帧/游标合同 → canvas 补 `ChangeSource` 端口 + fake → 实现订阅门面 → 前端取消 disabled |
| **B-03** | `generation` + `logicalmodel`/`provider` 能力包不存在，模型目录与能力探测缺位 | 外部 + 合同 | `backend/capability/` 无 generation/logicalmodel/provider | 模型选择、比例/时长/数量候选、提交前能力约束；对应 G-01/G-02、W-02 | 外部给 `Capabilities(ctx, modelID)` 与模型目录合同 → canvas 补端口 → 前端放开候选 |
| **B-04** | `task` 能力包不存在，`POST /tasks` 提交/冻结/fingerprint/进度/取消/查询缺位 | 外部 + 合同 | `backend/capability/` 无 task；`parity-plan` G-01/G-03 挂起 | 生成按钮 disabled、任务面板无条目、结果无法经 `Surface=program` 回填；对应 W-05/W-06 | 外部给 task 提交/查询合同 + `foundation/submission.Submission` → 前端接提交、删 G-01/G-03 |
| **B-05** | `skills` + `tools` 能力包不存在（仅 `foundation/toolapi` 基础件），技能库/插件中心/agent 工具调用无后端 | 外部 | `backend/capability/` 无 skills/tools；`foundation/toolapi` 仅协议基础 | skills 域、agent 工具调用、plugin center | 立 `capability/skills`、`capability/tools`，提供 skill 目录 + 工具契约与执行；前端 skills 域据此建 |
| **B-06** | 其余业务域 module 缺失：creation/drama/shortplay/ecommerce/workbench/agent/tasks/account/admin 均无后端域包 | 外部 | `backend/modules/` 仅 canvas；`assembly/slice1.go` 只接 assets/billing/identity/policysettings | §2 中除 canvas 外 12 个前端域全部无法起真数据 | 按 §2 迁移顺序逐域立 `modules/<域>`（api/deps.go + 门面 + store）+ assembly 注入；一域一契约测试 |
| **B-07** | canvas 提交视图 `submission` 子包未实现，generation 读出口未定义 | canvas 内 + 合同 | `modules/canvas/` 无 `submission/`；`13-canvas-gap-vs-gen2.md` A5 | 生成链路从画布端断开；对应 W-05 | 实现 `submission` 视图（依赖 refs），generation 冻结函数只读该视图，两端契约测试通过 |
| **B-08** | `Surface=program` 回写缺实际调用方，`outputs[]`/`currentOutputId` 形状未裁决 | 合同 + 外部 | `modules/canvas/node` 已声明 runtime 字段与 `SurfaceProgram`，无 task 侧调用；对应 W-06/R1 | 生成完成后节点停在"生成中" | 裁决形状 → task 实现 `Surface=program` 回写 → 端到端回填通过 |

### 本次已完成、不再列待办（避免误登记）

canvas 账号归属与授权接入那一批工件已进入代码/文档，是 B-01 的**前置**而非待办（措辞按 2026-12-16 裁决的新方向：canvas 直接消费 identity 契约，投影 / Grant 翻译 / TTL 缓存适配器归零）：
- `api/deps.go`/`dto.go`：Store 四方法首参改 `ownerScope`，`(owner_scope, canvas_id)` 复合主键、空 scope fail-closed；
- `view`/`read`/`write`：全链路透传 owner scope（取 identity Principal 的 `UserID`），域内不自比 owner；
- `api/contracttest/{fake,run}.go`：MemoryStore 复合键 + 跨账号同 canvasID 互不可见冻结合例；
- 身份侧：canvas 直接消费 identity 契约 Principal（含 `UserID` 等字段），owner scope = `UserID`，fail-closed 校验由 identity 铸造 Principal 时完成；Authorizer 端口 = identity 的 `Authorize(ctx, Principal, AccessRequest) error`，`identity.Module` 天然满足并直接注入，kind `canvas` 注册进 identity scopes；**不再有 canvas 侧的 `Project` 投影 / `StatusActive` 镜像 / `Cached` TTL 缓存 / `VersionSource`**；
- `docs/design/gen2/canvas-identity-integration-2026-12-16.md`：改为新方向（唯一真源仍是代码，指南是消费说明）。

---

## 4. 边界与纪律（本次严格遵守）

1. 老项目只读：未写、未安装、未构建、未复制任何老项目文件；`open-ai-canvas-pr3` 仅作功能清单与反面案例。
2. 未碰 `docs/design/gen2/**` 设计定稿、`AGENTS.md`、`backend/ARCHITECTURE.md` 等共享文件；本文件新增在 `docs/build/`，与已有债务台账同目录。
3. 未碰 `web/**`、`backend/**` 任何代码；未起 dev、未跑 build/test。
4. 本表是跟踪清单，每条区分归属（canvas 内 / 外部 / 合同），不把外部能力包缺口算到 canvas 域施工头上。
5. 迁移执行时仍按 `parity-plan` §9 与 `frontend-standard` §8 的批次纪律：类型检查 + 窄测试 + build + 守卫 + 体积对比；不跑 E2E；一文件一 owner。
