# 债务拍板裁决（2026-12-21）

> 状态：**已裁决，含施工授权**。本文是 `docs/design/gen2/` 设计定稿，是本次用户对 5 项待拍板债务/口径的裁决真相源。
> 每项先记用户口径，再记只读取证结论（带 `文件:行号`），最后给裁决——**取证推翻用户断言时以证据为准，不盲从**。
> 关联：`model-protocol-alignment-2026-12-21.md` §8 债务登记、`declaration-ledger.md`、`capability-fact-vs-product-promise-2026-12-21.md`、`model-channel-coordination-2026-12-21.md`。

## 0. 结论先行

| # | 债务/口径 | 用户口径 | 取证结论 | 裁决 |
|---|---|---|---|---|
| 1 | newapi 协议形态 | "老项目与新项目对接网关形态完全一致" | ❌ 部分推翻：网关**本体**一致（开源 new-api），但老项目为它写了 **4 种不同构 wire profile**，新 manifest schema 无法 1:1 承载多候选响应/body DSL | **全 profile 建模**：扩 schema 支持 body 变换 + 多候选响应 fallback，一次对齐 4 种 |
| 2 | 前端能力编辑器接线 | 要接 | ✅ 语义已由定调裁决消解 | **接**：`AdminModelView` 携带渠道能力声明，替换降级 Textarea |
| 3 | canvas2 设定字段 | 按建议 + 区分 A/B 类 | ✅ A 类=能力维度、B 类=画布/消费域业务数据，分类表已建 | **D1/D2/D3 采纳推荐**，且只作用于 A 类；B 类不进 capability spec |
| 4 | 授权凭证形态 | 复用 | ✅ 复用 session + scope 投影；不在 `tokens.go` 外再造 HS256 | **复用**：外部 access token / device code / control grant 均走 identity |
| 5 | shortplay 退役 | 已退役 | ✅ 代码层面确认彻底退役，仅文档残留过期 | **退役确认**：关闭"drama/shortplay 共享 episodes"债务，清理文档中目标域残留 |

---

## 1. newapi 全 profile 建模（推翻"完全一致"断言）

### 1.1 取证结论

用户说"newapi 是外部开源项目，老项目网关形态与新项目对接形态完全一致"——**前半句对、后半句需限定**：

- **网关本体一致**：`F:/Trae projects/newapi/new-api-new` 确为开源 new-api（QuantumNous/new-api，Go），同时暴露 `/v1/videos`、`/v1/video/generations`、`/v1/chat/completions`（`new-api-new/router/video-router.go:12-32`）。
- **但老项目为它写了 4 种不同构 wire profile**，彼此不能 1:1 照搬，也不与新项目现有 manifest 同构：

| profile | 端点 | wire 特征 | 现有 schema 承载 |
|---|---|---|---|
| channel-1 | `/v1/videos` | 嵌套 `input.media` + `parameters`（Sora/OpenAI Videos 媒体任务变体） | ❌ body 变换 DSL 无承载 |
| channel-2 | `/v1/video/generations` | 扁平 JSON `{model,prompt,seconds,aspect_ratio,image_urls,...}`，NewAPI 专有 | ❌ 路径/字段与 seedance 都不同 |
| newapi-chat | `/v1/chat/completions` | 带 toolCalls/agentResponse | ❌ 路径前缀、字段无承载 |
| builtin | `/v1/videos` | multipart/Sora | ❌ 无 multipart 能力 |

证据：`open-ai-canvas-pr3/plugin-packages/newapi-video-generations-v1/manifest.json:38,40-43,127-200,206-351`；`plugin-packages/newapi-*/docs/interface.md:10-11,56`；`backend/internal/.../builtin.go:193-209,227-247,250-273`；`docs/newapi.md:1-3,59,63-64`；`docs/newapi-channel-2.md:1-3`。

**根因**：现有 manifest 只支持单路径响应 + `{{}}` 字符串模板（`manifest.go:71-80,130,201-227,334-401`），承载不了老插件的**多候选响应 fallback**（`$coalesce` / 数组 map / 19 个 videos 候选路径）与 **body 变换 DSL**（`$coalesce/$map/$omitEmpty/$toString/$concatArrays/$if`）。

### 1.2 裁决

**全部 profile 建模**（用户拍板）：一次性扩 `protocol/manifest` schema，新增
1. **body 变换 DSL**：支持 `$coalesce/$map/$omitEmpty/$toString/$concatArrays/$if` 等老插件用到的表达式（见 `model-protocol-alignment-2026-12-21.md` §4 对 DSL 的识别）；
2. **多候选响应 fallback**：`taskIdPath`/`statusPath`/`videosPath` 从单路径扩为候选路径列表 + 取值顺序，支持数组 map 与 `resultEphemeral`/`errorPaths`/`messagePath`；
3. 落 4 种 newapi profile 声明数据，走字节稳定生成 + 逐字节陈旧检查（现有机制，见 `declaration-ledger.md` 协议能力规格行）。

**DEBT-PROTO-02 状态更新**：从"等网关定型"改为"网关已定型，本轮施工 4 profile + schema 扩展"。退出条件：4 份 manifest 落 `manifests/`，schema 扩展有窄测，生成物陈旧检查通过，`go test ./capability/protocol/...` 全绿。

---

## 2. 前端能力编辑器接线（DEBT-PROTO-01 后半段）

### 2.1 取证与语义

`capability-fact-vs-product-promise-2026-12-21.md` 已裁决"能力事实归渠道、承诺归模型"，消解了编辑器接线的语义障碍：

- `Revision.CapabilitySpecJSON` 是**冻结的 value**（能做什么），不是 spec（能选什么）——不能当编辑器 schema；
- 一个 revision 有 N 条 route、每条 route 的 channel model protocol 可能不同，**"当前 revision 的 protocol"无唯一解**；
- 正确做法：编辑器从**渠道模型的 `capabilities` 声明**（运行时随 `/admin/protocols` 下发）派生控件与文案，revision 侧只展示冻结值。

### 2.2 裁决

**接**（用户拍板）：
1. `AdminModelView` 携带所选渠道的能力声明（`protocolId` + capabilities），使 `use-admin-action.ts` 的 `protocolId` 不再恒 undefined；
2. `logical-revision-dialog` 的 `capabilitySpec` 非 undefined，能力编辑器实测生效，替换降级 Textarea；
3. 前端零硬编码：控件/文案从 capabilities 声明的 `Control`/`Kind` 派生（守 G6/G31/declaration-mirror）。

写域：`capabilities/logicalmodel` + `features/admin/model` + `app/adapters`（共享文件集成者统一改，子 agent 只在独占写域动）。

---

## 3. canvas2 设定字段裁决（D1/D2/D3 + A/B 类区分）

### 3.1 字段分类（用户要求"区分清楚"）

`settings.*` 字段分两类，**只有 A 类才是渠道模型能力**，B 类是画布/消费域业务数据：

| 类 | 字段 | 值域来源 | 能否进 capability spec |
|---|---|---|---|
| **A 能力维度** | `ratio` / `resolution` / `duration` / `quality` / `voice` / `size` | `caps.ratios/resolutions/durations/quality/voices/parameters.size` | ✅ 进 revision 承诺、capabilityguard 校验 |
| A 能力侧约束 | `maxOutputs` / `references`（min/max/bytes/roles，注意绑定 slots 是 B 类） | `caps.maxOutputs/references` | ✅ 约束进 spec，画布绑定不进 |
| **B 画布/消费域业务** | `sizeSource` / `count` / `seed` / `sizePreset` / `prompt/content/title` / `x/y/width/height/locked/scopeId` / `Control` / `status/progress/error/outputs` / `references 绑定(slots)` | 画布枚举 / 系统行为 / 任意整数 / 内容域 / task 回写 | ❌ 不进 spec，reconcile 不处理 |

证据：`canvas2/08-settings-fields-and-defaults.md:50,52,65,118-119,222-224`；`canvas2/02-node-model.md:9,15,28-30,42,58-63,137`；`backend/modules/canvas/node/node.go:692-709,722-740,745-812`（唯一真源，实际仅落 `model/ratio/size/seed/duration`）；`generation/api/contract.go:50-58`；`protocol/manifest/internal/capabilities.go:22-31,47-56`（词表无 seed、无 sizeSource）；`manifests/openai-image.json:13-54`、`seedance-videos-compatible.json:13-45`。

**关键**：`model` 是触发键（选哪个 capability，值域来自 ModelCatalog），非被校验维度；`sizeSource` 是 B 类画布标记（参考图驱动尺寸的来源），只是 A 类 `size` reconcile 的旁路开关，**不得当模型能力写进 spec**。

### 3.2 裁决（D1/D2/D3 采纳推荐，只作用 A 类）

| 项 | 裁决 | 作用范围 |
|---|---|---|
| **D1 规则放哪** | 放服务端写核（服务端权威，Agent/批量/短剧自动同口径），代价是前端切模型只发 `model`、不再预填新模型默认值 | 只 A 类 supported/default 归一；B 类不参与 reconcile（`count` 永不参与、`sizeSource` 跳过） |
| **D2 能力不可用时** | fail-closed（整条命令失败 `capability_unavailable`），沿用 canvas1 既有口径 | 只 A 类——能力不可解析则 A 类无法判定值域；B 类不受影响 |
| **D3 参考图驱动尺寸** | 升为显式字段 `settings.sizeSource ∈ {default,manual,reference}` 并持久化，reconcile 在 `reference` 时跳过尺寸 | `sizeSource` 是 B 类，是 A 类 `size` 的旁路开关，本身不是能力 |

`08-settings-fields-and-defaults.md` 状态从"提案，待用户裁定"改为"已裁决（2026-12-21）"，§8 三条写入裁决结果。

---

## 4. 授权凭证形态复用

### 4.1 取证

`unified-operation-surface-and-auth-design-2026-12-20.md` §3.5/§3.8 列的三种待定凭证：

| 凭证 | 设计建议 | 事实源 |
|---|---|---|
| 外部 access token（MCP/CLI） | 复用 session 或在其上加 scope 投影；绝不在 `tokens.go` 之外再造 HS256 token 格式 | identity（`contract.go:29-36`） |
| device code grant | 待设计/未落盘 | identity |
| `IssueControlGrant`/`VerifyControlGrant` 形态 | 可作持有证明，形态未裁决 | identity（`contract.go:38-80`） |

### 4.2 裁决

**复用**（用户拍板）：
1. 外部 access token = 复用 session + scope 投影，**不在 `tokens.go`（`capability/agentgateway/tokens.go:15-24,42-77,157-227`）之外再造 HS256 格式**；
2. device code grant 走 identity 既有 OAuth/PKCE 机制，不另起凭证体系；
3. control grant 作外部对 target 的持有证明（绑定 Kind+TargetID+owner+ownership epoch+read/write 子集，24h 可撤销不消耗 nonce）；
4. 沿用"域解析 owner、identity 决策"分工，高权限 `manage/admin` 不通过 task 绑定传播（`task/authorization/authorization.go:18-24,161-171`）。

---

## 5. shortplay 退役（文档清理）

### 5.1 取证

用户断言属实（代码层面确认）：`backend/modules/` 仅 canvas/drama/project/workbench，`backend/**/*.go` 搜 shortplay 零命中；`web/src/features/` 无 shortplay、路由无 `/shortplays`；仅 2 处注释声明"不恢复 shortplay"（`top-nav-groups.ts:41`、`top-nav-groups.test.ts:34,40`）；产品裁决 2026-12-20 已确认退役、由 drama 统一承担（`docs/build/recon/legacy-ui-inventory...:137-139,320`）。**drama 仍在**（`backend/modules/drama/`、`web/src/features/drama/`）。

### 5.2 裁决

**退役确认**：关闭 `domain-package-discipline-2026-12-14.md` §9.4 的"drama 与 shortplay 是否共享 episodes 域"债务（作废，不适用）。清理仍把 shortplay 当**目标域/待建/待拍板**的过期文档条目（已正确标注"退役"的记录保留不动）：

- `AGENTS.md` §2 目标仓库形状、§7.1 前端目录（§2 目标形状删 shortplay、13 域改 12）；
- `domain-package-discipline-2026-12-14.md:1087`（债务关闭）；
- `frontend-migration-backlog-2026-12-16.md:45,56,72`（shortplay 行/迁移顺序/B-06）；
- `higgsfield-mcp-agent-capability-recon-2026-12-20.md:218,222-226,259`（B3.3 目标域/待拍板问题 3 关闭）。

---

## 6. 施工批次与写域

| 批次 | 写域 | 内容 | 依赖 |
|---|---|---|---|
| A | `capability/protocol/manifest/**` + `manifests/**` | schema 扩 body DSL + 多候选响应 fallback；4 newapi profile 声明 + 生成物 + 陈旧检查 + 窄测 | 无（本文裁决即授权） |
| B | `web/src/capabilities/logicalmodel/**` + `features/admin/model/**` | 前端编辑器接线：`AdminModelView` 带能力声明、dialog `capabilitySpec` 非 undefined | 无（语义已裁决） |
| C | `docs/**` + `AGENTS.md` | 本文 + 债务台账更新 + shortplay 文档清理（集成者独占） | 本文落档 |

canvas2 D1/D2/D3（第 3 节）本轮**只裁决落档，不施工**——它涉及 canvas 写核与前端字段落地，单独一批按 `08` 文档施工规格推进。授权凭证复用（第 4 节）同为设计裁决，施工按 unified-operation-surface 路线图另批。

写域隔离：A/B 由子 agent 在独占写域并行施工，C 由集成者统一改；共享文件（`docs/**`、`AGENTS.md`、`assembly/**`、i18n 生成物）只由集成者改。每批验证 + 精确 `--only` commit，不 push。

---

## 7. 2026-12-27 拍板段（波 1 施工回报待裁定项 9 条，用户拍板）

> 来源：`docs/design/gen2/open-decisions-2026-12-23.md` OD-2026-12-23-19 / -20；`admin-handoff-2026-12-24.md` §H-FOLLOW（H-FOLLOW-03 / 12 / 13）；`pending-dispatch-2026-12-26.md` §2 / §3 的 R-01..R-07。用户已对全部待裁定项拍板：**9 条全部按 organizer 建议口径通过**。本段为该批裁定的拍板正文；移交状态回写 `admin-handoff-2026-12-24.md` 与 `Current.md`。U-01（`BASHART_TEST_PG_DSN`）/ U-02（push + Actions 首跑）仍待用户，不在本轮施工面。

| 编号 | 事项 | 裁定（用户 2026-12-27 拍板） | 落地 / 移交 | 状态 |
| --- | --- | --- | --- | --- |
| OD-2026-12-23-19（H-FOLLOW-13） | billing 金额边界校验 helper 归属与去重 | **C**：登记 `billing wallet → pricing` 的 DAG 边（`backend/scripts/arch/dag.txt`），wallet 复用 `pricing` 已导出的 `CheckNonNegativeMicrocredits` / `CheckSignedMicrocredits`，删本包重复实现；不在 `api/` 导出函数、不新建 `foundation` 包 | 波 2：槽 3（`billing/wallet/**` 去重）+ 槽 4（`dag.txt` 边 + arch 守卫） | 已销·已关闭（波 2 槽 3 `a8c34bc73` + 槽 4 `b189c5a31`；`dag.txt:30` 边、`wallet/internal/logic.go:282-283,297` 改调 pricing） |
| OD-2026-12-23-20（R-06 / H-FOLLOW-12） | `runtime_policy` 退场后策略键「只登记不执行」残余口径 | **C 逐键裁**：identity `email_code_per_hour` / `login_ip_per_ten_minutes` 按已有执行点测试（`identity/rate_policy_test.go:117,189`）转已收口；task `active_task_limit`、assets 运行时消费先复核执行点后分别定；只登记不执行者在目录 / 注释显式标注「只登记不执行」 | 波 2：槽 1（identity 证据）、槽 2（task `active_task_limit` 复核）、集成面（assets 运行时消费复核） | 已销·已关闭（波 2 复核三键均有真实执行点：identity `module.go:599,634,520,715`；task `intake/intake.go:147,299-313`；assets `assembly/slice1.go:846,878-913` + `maintenance.go:405-423`；无「只登记不执行」项） |
| H-FOLLOW-03 | 资产删除 outbox 摘要是否补 `pending_bytes` | **B**：暂不补 `pending_bytes`，等有管理面展示需求时一次性做字段集合裁决（不预建 wire 字段，硬边界 4） | 维持现状；`admin-handoff` H-FOLLOW-03 状态改「已裁定·维持不补」 | 已销·已关闭（维持不补） |
| R-01（OPT-I-06） | 声明式路由表 + assembly 薄包装 | **A**：不立项，只登记债务；`G5-ROUTE-AUTH` 维持现状硬判（2026-12-28 更新：用户裁定降回 advisory，仅保留 `G5-OBS-ROUTE-AUTH` 观测通道与 `backend/scripts/arch/route-auth-public.txt` 公共路由理由台账；守卫自维护成本偏高，1471 行 AST 扫描需跟随路由写法演进；「不立项，只登记债务」裁决不变），route 注册继续在 `backend/assembly/*.go` | 债务登记行：`open-decisions-2026-12-23.md` OD-2026-12-23-21 | 已裁定·维持债务登记（OD-21，不销项） |
| R-02（DEBT-CANVAS-AX-01） | canvas outputs 写入非原子（缺基线 LWW 整体覆盖） | **B**：outputs 带基线写入 `BaseVersion` CAS，对齐指针 `:178` 口径 | 波 2 槽 6：`backend/modules/canvas/writeback/**` + 同域调用方 / 测试；`write/runtime.go:13,55` 缺口注释消项；补窄测 | 已销·已关闭（波 2 槽 6 `df9945bf7`：outputs 带基线 `BaseVersion` + 通用 superseded 事后通知；LWW 追加语义不变，硬拒绝 / 提交时冻结另接 H-FOLLOW-15 待域负责人裁，见 `technical-debt-ledger.md` DEBT-CANVAS-AX-01 状态） |
| R-03（H-ACCOUNT-04 / F5） | feedback 附件门禁 | **B**：现在做反馈附件门禁——`AttachmentLookup.ByIDs` 挂 `Deps` + 存在性 / 归属 / 类型校验 + 测试 | 波 2 槽 5：`backend/capability/feedback/**` + `web/src/features/account/**`（A2-05 上传入口）；`assembly/**` 注入点由槽 5 回报、集成面接线 | 已销·已关闭（波 2 槽 5 `b4d98dc57`：门禁 + 装配注入 `assembly/feedback.go` `feedbackAttachments` + 前端上传入口，见 handoff H-ACCOUNT-04） |
| R-04 | 八项业务缺口（① 模型报价 / 公共目录 ② 商品营销字段 ③ 全局倍率 ④ mail 模板 / 用途词表 / 消费日报 ⑤ diagnostics ⑥ 登录日志详情与 `source` ⑦ 公告图片投递 ⑧ `references` / 硬删除） | **默认包**：⑤ diagnostics **不立项**；⑦ 公告图片投递维持 D-4 URL 模型**不做**；① 模型报价 / 公共目录**归 channel 专项本批不碰**；②③④⑥⑧ 先只做「归属 + 字段集合」裁决（每项 0.5 轮）再定 DTO / 端口，本轮不预建字段 | ②③④⑥⑧ 待字段集合裁决（后续小批）；①⑤⑦ 关闭对应 §11.2 行 / 维持原状，不新开 | 已裁定（三项关闭 / ① 归专项 / 五项待字段裁决） |
| R-05 | payment D-5 同日 running 互斥 / 失败态；D-7 paid 入账跨 billing 事务 | **A**：D-7 维持现状幂等兜底（不接跨能力同事务）；D-5 登记债务另立设计（本条即债务登记行，不排期） | D-7 维持；D-5 债务登记；`adapter-contract-alignment` §11.2 对账行状态跟随 | 已裁定（D-7 维持 / D-5 债务登记） |
| R-07 | OD-04/05/06/07（`stores/` 归属、前端 drama/project/workbench 无后端对应物、drama 双份 wire、死端口 `DramaApiPort`） | **A**：维持挂起，随 drama / workbench 重设计再裁 | 维持挂起（B-02 / H-EXCL 口径不变） | 已裁定·维持挂起 |

**与既有裁定的边界**：本段不重开已裁定项（§7.2 A `int64`、§8 排除面、`H-CHANNEL-23` 三列冻结、六不迁项、R1/R2/R3/R4）；R-04 ②③④⑥⑧ 只授权「归属 + 字段集合裁决」，不授权建表 / 建端点 / 预建字段；R-07 与 R-02 均不改变 drama / workbench 排除面。
