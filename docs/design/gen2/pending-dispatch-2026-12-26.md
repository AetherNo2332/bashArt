# 待派发任务清单（2026-12-26 · 核对基线 HEAD `f59bed513`）

> **用途**：把当前未完成、可派发 / 待裁定 / 挂起 / 待用户的任务整理成可照单派发的单一入口，供另一会话直接开波。
> **基线（2026-12-26 只读核对刷新）**：`HEAD f59bed513`；原盘点基线 `e904b4b62`。路径相对仓库根 `F:\Trae projects\bashArt-greenfield\`；行号以核对时仓库状态为准。
> **核对结论标记**：✅ 已收口（代码/提交/测试/生成物实证）｜◐ 部分收口（注明残余）｜✗ 未动｜◐? 疑似已收口·待复核。逐条证据见 §8。

> **2026-12-27 总控指令 · 排除面（agent 相关一律不施工；立即生效，广播全部子 agent / 后续所有波次）**：顶层 `agent/`、`web/src/features/skills`、skills 族（`skill-edit` / `skill-curation` / `agent-lessons` 等）、memory 相关、`backend/capability/agentgateway`、agentworker（`assembly/agentworker_wiring.go` 等）、agent 模型选择（`agent/model/model-selection.ts` / B-06 `DEBT-PROTO-03`），以及一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办——**一律不改、不派、不补、不修、不排期，仅可只读参照**。已有状态调整：B-06 / `DEBT-PROTO-03` 由「挂起」改标「排除·不施工（agent 相关）」；B-03 的 agentworker 部分（`DEBT-R02B-01`）同属排除，[DEBT-EVENTBUS-01](admin-handoff-2026-12-24.md#debt-eventbus-01) 不属 agent 族；H-FOLLOW-20 的 agentgateway 部分封存不再推进（eventbus / generation 不切链豁免记录保留）。正式条目见 `admin-handoff-2026-12-24.md` H-EXCL-10。**波 4 暂不开工**：清单待总控向用户确认后再发派。

> **2026-12-27 波 3 原地勾销批注（账本 owner；本文件保持未跟踪、不提交）**：波 3 六槽已收口（`44d07a02c` → `495e11aa5`；正式状态以 `admin-handoff-2026-12-24.md` §H-FOLLOW / `Current.md` 为准）：已勾销 A1-05→✅ `44d07a02c`、A1-06→✅ `10ab79fe2`、A1-08→✅ `160353784`（不切生成链）、A1-09→✅ 裁决 C 不切生成链（零改动）、A2-03→✅ `859fdeeae`、A4-04→✅ `859fdeeae`（闭包联合残留接 H-FOLLOW-21）、A4-02→◐（可落项 billing `8924507ea`；其余撞 channel 专项接 H-FOLLOW-19）、G50→维持 advisory（H-FOLLOW-07）。波 3 新接账：H-FOLLOW-19 / 20 / 21。待办：波 4 预留 = H-FOLLOW-01 / 02 / 04 / 05 / 06 / 11、A1-10、A3-05、A4-06/07、H-FOLLOW-14/15/16/17/18；待用户 = U-01 / U-02；挂起 = B-01..B-06。

> **2026-12-27 波 4 原地勾销批注（账本 owner；本文件保持未跟踪、不提交；正式状态以 `admin-handoff-2026-12-24.md` §H-FOLLOW / `Current.md` 为准）**：波 4 五槽已按总控确认清单收口（提交 `3f301df63` → `062959e5b`，文档回填随其后）。已勾销：H-FOLLOW-01→✅（`93857e714`/`5cfa65c4c`/`e2d2f8e08`）、H-FOLLOW-02→✅（`89dac1e54`）、H-FOLLOW-04→◐ 部分（`5fd19dc0f`；`PartSizes` seam 留 tsdeclgen 扩口）、H-FOLLOW-05 / A1-10→✅ 三对（`101c5b3ab`/`9aad6455b`/`2b5688bcc` + `128ce0712`；`CommissionRequest` 字段不一致不并入）、H-FOLLOW-06→✅（`647a561c2`）、H-FOLLOW-14→✅（`b16f4a0ea`）、H-FOLLOW-17→✅（`3f301df63`；Veo/gemini-image 建模残余留后续）、H-FOLLOW-21→✅（`aa04d6aba`）、A3-05→◐ 第 1 批组 ③（`1e97933ef`；余 4 组与 G1/G2/G3 残余留后续）、A4-06→已登记 H-FOLLOW-22（只登记）、A4-07→已登记 H-FOLLOW-23（只登记）、A4-08→已登记 H-FOLLOW-24（只登记，不升硬判）。G2 放宽裁决 A 落账（`c558c2783`；`admin-rulings` §1 X11）。仍未动：A5-03（H-FOLLOW-11 退款状态机）、H-FOLLOW-15/16/18、R-04 ②③④⑥⑧ 字段集合裁决、R-05 D-5 债务、R-07 挂起、B-01..B-05、U-01 / U-02 待用户；agent 相关整族排除（H-EXCL-10）。

> **2026-12-27 波 5 原地勾销批注（账本 owner；本文件保持未跟踪、不提交；正式状态以 admin-handoff / Current.md 为准）**：波 5 五槽已收口（提交 `7566d5661` → `78f5ba0a4`）。已勾销：U-01→✅（PG 17 就绪 + DSN + pg_live 实测，`admin-handoff` H-USER-01 已回填）、A5-03→✅（`662970656`/`2248ede41` H-FOLLOW-11 两阶段退款状态机 + storage 回收 seam + 00097 迁移）、H-FOLLOW-17 建模缺口→✅（`311911822`；R1–R4 观察项待用户确认）、H-FOLLOW-01 尾巴→✅（`78f5ba0a4`；两口径建议待用户确认）、H-FOLLOW-19 非 channel 部分→✅（`436683f14`/`c5355227e`/`f4f41ce90`/`8d3725c91`/`4e528ab0c`；余 channel 专项 `logicalmodel/store` 8 处 + `channeladmin/store` 5 处）、H-FOLLOW-20 tsdeclgen 核心→✅（`25138a403` seam 引用 fail-closed）、A3-05 组③残余 G2（DRAWING_ENGINES）→✅（`4a4d0b41e`；G1/G3 只登记）、A4-02 残余非 channel→✅（同上时钟批）。3b 不施工待裁（`Order` 选项 A/B、`StorageGrantRequest` DurationDays int64+StartsAt、`PlatformStorage` 随 Stage 1/3）；`CommissionRequest` 裁决提案转主控；新登记 H-FOLLOW-25（billing top-up 冲正/负向入账端口缺口）；待用户：U-02；挂起/排除不变（B-01..B-05、B-06 排除·不施工、H-EXCL-02/03/10）；波 6 待裁见 `admin-handoff` 波 5 回填。

> **2026-12-27 波 6 原地勾销批注（账本 owner；本文件保持未跟踪、不提交；正式状态以 admin-handoff / admin-rulings / Current.md 为准）**：波 6 已收口（`6bc367980` → `0d7efb84b`；前置 X13 文档修订 `c9bb72e98`）。已落：X13（用户确认，文档修订）、X14（payment 镜像 DTO 消除 + assembly 跟随）、X15（口径① 选 B，channel_id 端口形参）、X16（口径②，wire 列表恒 `T[]` + payment 边界归一）、X17（storagequota `DurationDays` int64 + PG 实库证据，无需新迁移）、X18（protocol R1 按已落、R2–R4 尾注「待有消费方再补」）、X19（3b 其余定稿：`task.Order` 选项 A、PlatformStorage 三份收敛列下一批；`SettleRequest` 不并；Commission 不预建）。下一批：`task.Order` 选项 A、PlatformStorage 收敛、ReserveRequest seam、BonusCreditRequest、RegistrationPolicy、CallLogMediaRecoveryRequest（channel 专项只登记）、守卫固化。

> **2026-12-27 原地勾销批注（账本 owner；本文件保持未跟踪、不提交）**：2026-12-27 用户拍板 9 条裁定（`debt-rulings-2026-12-21.md` §7）+ 波 1 / 波 2 施工收口已落账（`c1bb96fbf` → `33137fd53`；正式状态以 `admin-handoff-2026-12-24.md` §H-FOLLOW / `open-decisions-2026-12-23.md` / `technical-debt-ledger.md` 为准，本文件只做内联勾销）。已勾销：A1-01/02/03/04/07、A2-02/04/05/06、A3-01/02/03/06、A4-01/03/05、A5-01/02/04、R-01..R-07（R-01 债务登记不立项；R-07 维持挂起）；待办：波 3 = A1-05 / A1-06 / A1-08 / A1-09 / A2-03 / A4-04 / A4-02 + G50 评估（H-FOLLOW-07）；后续 = H-FOLLOW-01/02/04/05/06/11/14/15/16/17/18、A1-10、A3-05、A4-06/07、A5-03；待用户 = U-01 / U-02；挂起 = B-01..B-06。
> **性质**：只读盘点产物；本文件为新建，不提交、不改其它文件。任务完成后由对应 owner 回填源台账，不在本文件追记进度。
> **状态词**：`可派` / `待裁定` / `挂起` / `待用户`；`并行` = 独立写域可同波起；`串行` = 共享文件必须在同一槽位排队。
> **粗略成本口径（估算，非承诺）**：单位为「施工 agent 起草轮次」（≈ 一个施工 agent 的一次完整施工会话：读上下文 + 改动 + 窄测；不含集成者提交与跨包收口），辅以「改动文件数 / 涉及包数」。区间为低–高；共享文件（`assembly/**`、`web/scripts/**`、`registry.ts`、`admin-capability-ports.ts`、i18n 生成物）改动不增加轮次但必须排队串行。

---

## 0. 先读：台账与 HEAD `e904b4b62` 的漂移（先回填，再派工）

> 以下文档状态落后于代码/提交；派工前由**账本 owner / 专项集成 agent** 一次性回填（成本 ≈ 0.3–0.5 轮，纯文档，单 agent 串行）。

| 编号 | 漂移内容 | 证据（现状） | 回填落点 |
| --- | --- | --- | --- |
| D-01 | `Current.md` 基线仍是 12-25 `b7c5ff5bf`，未反映 12-26 约 20 笔提交（payment 成为第 9 个生成物包、价格列改名、`*JSON string` 清零、H-INTEG-07 已销、R3 登录日志抽屉 `94b15392b`、metrics 去 `math/big` 等） | `docs/design/gen2/Current.md:4,16-23,50-61`；`git log --oneline b7c5ff5bf..HEAD` | `docs/design/gen2/Current.md`（账本 owner） |
| D-02 ◐ | **口径修正**：`declaration-ledger.md:51` 仍记 9 包；核对实测 **12 包**已切生成物链（9 旧包 + 波 1 新增 affiliate / assets / billing）。`declaration_stale.go:67-78` 已登记 12 条 DTO 陈旧检查 | `backend/scripts/arch/declaration_stale.go:76-78`（`TestAffiliate/Assets/BillingContractsArtifactCurrent`）；`web/src/capabilities/{affiliate,assets,billing}/generated/contracts.ts` | `docs/design/gen2/declaration-ledger.md:51`、`Current.md:50`（账本 owner 再补 3 包；f5ed8f89f 早于这三笔链提交） |
| D-03 | `adapter-contract-alignment-2026-12-25.md:583` 称 payment / billing / affiliate api 仍残留 `big.Int`；实测生产侧已清零（`983df4690`、`e904b4b62`），残余仅 billing `api/` 金额上限常量（`:103`） | `backend/capability/{billing,payment,affiliate,task}/**` 无 `math/big` import；`git show --stat 983df4690 e904b4b62` | `adapter-contract-alignment-2026-12-25.md` §11.2（`:560-596`） |
| D-04 | `declaration_stale.go:11-17` 注释仍称「无 `.github`」；实际 `.github/workflows/guards.yml` 已存在（`255ea65e4`），但远端未 push、Actions 未首跑（H-USER-02） | `.github/workflows/guards.yml`（`git log -1 -- .github/workflows/guards.yml` = `255ea65e4`）；`docs/design/gen2/Current.md:49` | `backend/scripts/arch/declaration_stale.go:11-17` 注释 + `declaration-ledger.md:136-147`（DEBT-DECL-01 待复核销项） |
| D-05 ✅ | **口径已过期·无需回填**：`DEBT-PROTO-01` 台账已自行销项（`model-protocol-alignment-2026-12-21.md:166` 标 ✅ 已实现·已销项 2026-12-26）；原"台账未销项"说法作废 | `capabilityguard.Covers` `capabilityguard.go:47`；提交 `c8b146c78`、`63ba19ad6` | 无需动作（台账已销项） |
| D-06 | `admin-handoff-2026-12-24.md` 状态列滞后：H-CHANNEL-03/04 与 05–11 后端已由 `6ceec1961` 等落地；H-ACCOUNT-02 已落；H-INTEG-07 已销（`75f23b2f8`/`aa3254f7d`）；H-20/21/22 已落 | `docs/design/gen2/admin-handoff-2026-12-24.md:16-36,53,108`；`Current.md:53,61` | `admin-handoff-2026-12-24.md`（逐条状态列） |
| D-07 | `Current.md:37` 的 800 行观测对照仍写 `web/scripts/guard.mjs`(2543)，实测 2730 行 | `web/scripts/guard.mjs`（`(Get-Content ... | Measure-Object -Line).Lines` = 2730） | `Current.md:37` |

---

## 1. 可直接派发（写域清晰、无前置阻塞）

### A1 · 契约对齐余包逐包切换（DEBT-DECL-HTTP-01 Step 2；每包同批：补 snake_case tag → 生成 → 删手写 wire → 陈旧检查登记）

> 写域：`backend/capability/<包>/**` + `web/src/capabilities/<包>/**` + `web/src/app/adapters/**`（按包）；共享登记点（`backend/scripts/arch/declaration_stale.go`）由**集成 agent** 统一加一行。后端各包可并行；前端生成物按包目录独立，但若触及 `admin-capability-ports.ts` 归前端串行槽。
> 共用验收：`cd backend && go build ./... && go test ./capability/<包>/... -count=1 && go run ./scripts/arch --decl`（新登记项绿）；`cd web && bun run typecheck && bun test --isolate src/capabilities/<包> && bun run verify`。
> 证据总入口：`docs/design/gen2/adapter-contract-alignment-2026-12-25.md` §9.9（`:481-492`）、§9.1（`:326-348`）；`docs/design/gen2/declaration-ledger.md:51`。

| 任务ID | 目标与范围（写域） | 依赖 / 前置 | 验收 / 关联守卫 | 证据位置 | 优先级 · 排程 | 粗略成本（轮次 · 文件/包） |
| --- | --- | --- | --- | --- | --- | --- |
| A1-01 ✅ | **assets** wire 化：`api` 434 字段仅 6 个 `json` tag → 全量补 snake_case tag；生成 `web/src/capabilities/assets/generated/contracts.ts`；删手写镜像；`*JSON string`（`api/location.go:59` `ValueJSON`）按 §7.3 收敛；顺带 §8.6 `QuotaStatus/ReserveRequest/Reservation`（与 storagequota）同形收敛的 assets 侧 | 无（最大包，先起） | 陈旧检查 `TestAssetsContractsArtifactCurrent` 登记后绿；`arch --decl` 绿 | 文档 `:71,78`（tag 计数）、`:105-115`（JSON 字符串）；代码 `backend/capability/assets/api/location.go:59` | P1 · 并行（波 1） | 2–3 轮 · 约 15–30 文件 / 1 包（前端 1 包） |
| A1-02 ✅ | **billing** wire 化：`api` 338 字段 19 tag → 补齐；生成 `web/src/capabilities/billing/generated/contracts.ts`；删手写 wire；含 A5-04「金额上限常量与校验」（同写域，合给一个 agent） | 无 | `TestBillingContractsArtifactCurrent` dp；`go test ./capability/billing/... -count=1` | 文档 `:78`、`:103`；`backend/capability/billing/api/contract.go:8-9` | P1 · 并行（波 1） | 2–3 轮 · 约 12–25 文件 / 1 包（含前端 1 包） |
| A1-03 ✅（波 2 `c134d6576`：14 接口；`declaration_stale.go:79`） | **identity** wire 化：294 字段 180 tag 已过半 → 补余量、生成 `identity/generated/contracts.ts`、删手写镜像 | 无 | `TestIdentityContractsArtifactCurrent` 绿；`go test ./capability/identity/... -count=1` | 文档 `:78`；§9.1 `:326-348` | P1 · 并行（波 2） | 1.5–2.5 轮 · 约 10–20 文件 / 1 包 |
| A1-04 ✅ | **affiliate** wire 化：118 字段 61 tag → 补齐；生成 `affiliate/generated/contracts.ts`；删手写 wire | 无 | `TestAffiliateContractsArtifactCurrent` 绿；`go test ./capability/affiliate/... -count=1` | 文档 `:78`；`:326-348` | P1 · 并行（波 1） | 1–1.5 轮 · 约 6–12 文件 / 1 包 |
| A1-05 ✅（波 3 `44d07a02c`：8 接口；`api/contract.go` 90 tag 与 handler 逐条一致、后端零改；前端 `contracts.ts`/`adapter.ts` 转发；`declaration_stale.go:81`） | **policysettings** wire 化：KV 契约小包（策略键目录 + 通用 KV），补 tag → 生成 → 陈旧登记 | 无 | `TestPolicysettingsContractsArtifactCurrent` 绿；`go test ./capability/policysettings/... -count=1` | 文档 `:488-492`；`declaration-ledger.md:51` | P2 · 并行（波 2） | 0.5–1 轮 · 约 4–8 文件 / 1 包 |
| A1-06 ✅（波 3 `10ab79fe2`：补 6 个 wire DTO 显式 snake_case tag，生成物 6 接口；与 assets 同形 DTO 收敛留 A1-10；`declaration_stale.go:82`） | **storagequota**（候补）：79 字段 12 tag → 补齐；生成 `storage-quota/generated/contracts.ts`；与 assets 同形 DTO 收敛的 storagequota 侧 | 与 A1-01 的 DTO 收敛口径对齐（可同波，接口面协调 1 次） | `TestStorageQuotaContractsArtifactCurrent` 绿；`go test ./capability/storagequota/... -count=1` | 文档 `:78`、`:285-293`、`:492` | P2 · 并行（波 2/3） | 0.5–1 轮 · 约 5–10 文件 / 1 包 |
| A1-07 ✅（波 2 `3b36a41af`：26 接口；`CapabilitiesJSON`→`capabilities []string`；余 6 处内部 seam 接 H-FOLLOW-14） | **task** wire 化：**口径修正**——`api` tag 已基本齐（实测 364 个 json tag，非"全量 tag 待补"）；残余 = 5 处 `*JSON string` 未收敛（`contract.go:276/277/475/476/487/529/869`，`InputJSON/PlanJSON/CapabilitiesJSON/ResultJSON`，领域层解析）+ 生成链未切；生成 `task/generated/contracts.ts` | 无 | `TestTaskContractsArtifactCurrent` 绿；`go test ./capability/task/... -count=1` | 实测 `backend/capability/task/api/contract.go:276,277,475,476,487,529,869`；无 `declgen_test.go` / `generated/contracts.ts` | P1 · 并行（波 2） | 1.5–2.5 轮 · 约 10–20 文件 / 1 包 |
| A1-08 ✅（波 3 `160353784`：`CachedProfile.SpecJSON` → 强类型 `Spec CapabilitySpec` + store 领域层编解码；**不切生成链**——无 `surface/http` / 无前端消费者，豁免入 `declaration-ledger.md` 行 51 / H-FOLLOW-20） | **generation** wire 化：`api` 补 tag + `SpecJSON` 收敛（`api/contract.go:122`）；生成 `generation/generated/contracts.ts` | 无 | `TestGenerationContractsArtifactCurrent` 绿；`go test ./capability/generation/... -count=1` | 文档 `:105-115`；`backend/capability/generation/api/contract.go:122` | P2 · 并行（波 3） | 1–2 轮 · 约 8–15 文件 / 1 包 |
| A1-09 ✅（波 3 裁决 C 零改动：agentgateway 非浏览器边 wire——Go↔Node 内部凭证/审批投影、`surface/http` 响应匿名 map/struct、前端零消费；eventbus 进程内总线 `Message{Topic, Payload []byte}`+`Bus`、无 surface/0 tag → 均不切生成链；豁免入 `declaration-ledger.md` 行 51；tsdeclgen 对「wire DTO 引用被排除 seam」未 fail-closed 接 H-FOLLOW-20） | **agentgateway / eventbus** 小包 wire 化（tag 补齐 + 生成 + 陈旧登记） | 无 | 各自 `Test*ContractsArtifactCurrent` 绿 + 窄测 | 文档 `:488-492`；`declaration-ledger.md:51` | P2 · 并行（波 3） | 0.5–1 轮/包 · 约 4–8 文件/包 |
| A1-10 ✗ | **跨能力同形 DTO 收敛（§8.6 残余）**：assets↔storagequota `QuotaStatus/ReserveRequest/Reservation`；`SettleRequest/Order`、`StorageGrantRequest`、`CommissionRequest`、`PlatformStorage` 逐项指向提供方 `api` / `foundation` 单源；`Principal`（task/project 副本）收敛到 `foundation/identity/identity.go:36`（workbench 副本除外，归 H-EXCL-09） | 建议在 A1-01/A1-06 之后（避免同文件冲突） | `go test ./capability/... -run Contract` 相关窄测；`arch --quiet` 0 findings | 文档 §8.6 `:281-293`、`:538`；`foundation/identity/identity.go:36` | P2 · 串行（波 3/4，单 agent） | 1–2 轮 · 约 6–12 文件 / 4–6 包 |

### A2 · 前端跟随小批（共享文件 → 必须同一前端串行槽）

> 写域：`web/src/features/admin/**`、`web/src/app/adapters/**`、`web/src/capabilities/**` 手写层、i18n 生成物。**同一时间只允许一个前端 agent**（`registry.ts` / `admin-capability-ports.ts` / i18n 是共享文件）。
> 共用验收：`cd web && bun run i18n:gen && bun run verify && node scripts/guard.mjs`（`verify` 含 `--isolate` 测试、typecheck、guard）。

| 任务ID | 目标与范围（写域） | 依赖 / 前置 | 验收 / 关联守卫 | 证据位置 | 优先级 · 排程 | 粗略成本（轮次 · 文件/包） |
| --- | --- | --- | --- | --- | --- | --- |
| A2-01 ◐ | billing 兑换码**停用**前端接线：`registry.ts` / `types.ts` 补 rowActions 与 disable intent（后端合同 + adapter 已落，`ff4e9c8d5`） | 无 | `bun run verify`；`node scripts/guard.mjs` | 文档 `:581`；`admin-handoff` 相关行 | P1 · 前端串行槽（波 1） | 0.3–0.5 轮 · 约 3–6 文件 / 1 域 |
| A2-02 ✅ | payment D-4：admin UI 对账 `kind` 选项改由生成物 `RESULT_KIND_OPERATIONS` 派生（删手写选项） | 生成物已出（`web/src/capabilities/payment/generated/contracts.ts:77`） | `bun run verify`；删手写清单后 `guard` 绿 | 文档 `:580`；`web/src/capabilities/payment/generated/contracts.ts:77` | P1 · 前端串行槽（波 1） | 0.3–0.5 轮 · 约 2–4 文件 / 1 域 |
| A2-03 ✅（波 3 `859fdeeae`：`user-detail-drawer` 加 `storage` 页签（tasks 与 audit 间）+ `UserStoragePanel` 固定 `userId` 模式 + `useUserStorage` initialUserId 自动取数；i18n `admin.users.detail.tab.storage`；复用既有 admin ports） | 用户详情**存储子页签**（账本/任务/审计已接，缺存储页签，待 assets 只读投影端口） | 需 assets 读投影端口（A1-01 之后更顺） | `bun run verify`；端口缺口在汇报中登记 | 文档 `:571` | P2 · 前端串行槽（波 3） | 0.5–1 轮 · 约 4–8 文件 / 1 域 |
| A2-04 ✅ | 分组**四事实列**（`channel_ids/is_default/override_count/user_count`）+ 列表筛选控件跟随；删 `groupToRow` 旧 currency 二选一推导 | `UserGroupWire` 生成物已带四字段（logicalmodel 已切换） | `bun run verify`；`src/features/admin/model` 窄测 | 文档 `:574-575`；`Current.md:61` | P2 · 前端串行槽（波 2） | 0.5–1 轮 · 约 4–8 文件 / 1 域 |
| A2-05 ✅（波 2 `b4d98dc57`；H-ACCOUNT-01 已销） | H-ACCOUNT-01：反馈**附件上传入口**接线（`feedbacks-pane.tsx` 上传按钮仍 disabled；用户侧 assets 上传链已存在） | 门禁部分（H-ACCOUNT-04）待裁定，本项只接入口、不碰门禁 | `bun run verify`；submit 行为窄测 | `admin-handoff-2026-12-24.md:52`；`web/src/features/account/ui/panes/feedbacks-pane.tsx` | P2 · 前端串行槽（波 2） | 0.3–0.6 轮 · 约 3–6 文件 / 1 域 |
| A2-06 ✅ | H-ACCOUNT-03 / H-CHANNEL-02 前端入口**收口复核**：用户侧签到/奖励/佣金入口（`referral-page.tsx` 已落）+ api-logs 恢复动作/抽屉复核 | 无（复核性质） | `bun run verify`；复核结论写回报 | `admin-handoff:55`；`web/src/features/affiliate/ui/referral-page.tsx`；`web/src/features/admin/ui/panes/call-log-recovery-dialog.tsx` | P2 · 前端串行槽（波 2） | 0.3–0.5 轮 · 约 0–4 文件 / 1–2 域 |

### A3 · 守卫与声明面（专项集成 agent：`backend/scripts/arch/**`、`web/scripts/guard.mjs`、`web/scripts/guard.test.ts`）

> **配比原则**：每波守卫投入 ≤ 1 个 agent 槽 ≈ 总槽位 1/4；每波新增**硬判 ≤ 1 条**，且必须带 red/green 夹具；其余候选降 advisory / 只登记债务（见 §5 附录）。

| 任务ID | 目标与范围（写域） | 依赖 / 前置 | 验收 / 关联守卫 | 证据位置 | 优先级 · 排程 | 粗略成本（轮次 · 文件/包） |
| --- | --- | --- | --- | --- | --- | --- |
| A3-01 ✅ | **`G5-PS-WIRED-PORT` 硬判**：已声明策略键/端口未被 assembly 注入即红（DEBT-ADMIN-WIRING-01）——补规则实现 + 夹具 + 登记进 `rule.go` | 先在现有代码上全量试跑确认零违规基线（可能已有少数既有违例需先修或登记） | `go test ./scripts/arch/... -count=1 && go run ./scripts/arch --quiet` 0 findings；双向夹具元测试绿 | `admin-handoff:103`；`admin-rulings-2026-12-24.md:342`；`backend/scripts/arch/rule.go:79-90`（现无此规则） | P1 · 集成槽（波 1，本波唯一硬判） | 0.5–1 轮 · 约 2–4 文件 / 1 包（含夹具） |
| A3-02 ✅ | **`G5-PROJECTION-WIRE` advisory**：`*ToRow` 投影往返/字段映射观测（不判红）；DEBT-ADMIN-PROJECTION-01 的守卫侧 | 无 | `go test ./scripts/arch/... -count=1`；`arch --quiet` 不产生 Finding | `admin-rulings:341`；`rule.go:79-90`（无此规则） | P2 · 集成槽（可并入 A3-01 同 agent） | 0.3–0.5 轮 · 约 1–2 文件 |
| A3-03 ✅ | 前端 **G45 / G46 收口评估 + G26b 处置**：G45/G46 仍 advisory（宽松观测）；G26b 全仓无登记 → **建议直接不立**（删除该待办口径，理由写进守卫注释或债务台账） | 无 | `bun test --isolate scripts/guard.test.ts`；`node scripts/guard.mjs` | `web/scripts/guard.mjs:245,250-251`；实测 `G26b` 命中 0 | P2 · 集成槽（与 A3-01 同 agent，只评估不升硬判） | 0.3–0.5 轮 · 约 1–2 文件 |
| A3-04 ◐ | **G50 夹具 + 契约形状 advisory 补 tag 段**：`adapter 本地重复错误分类 / 生成物缺 Code generated 标记 / 手写 contracts.ts 同名重复类型 / 未转发生成物` 三条双向夹具；`contract_shape_advisory.go` 缺 tag 段夹具；**待 A1 余包清完后**再评估 G50 升硬判 | 夹具现在可做；升硬判必须等 A1 至少主体包切完 | `bun test --isolate scripts/guard.test.ts`（红/绿双向）；`go test ./scripts/arch/... -count=1` | 文档 `:437,444-451,490`；`web/scripts/guard.mjs:254`；`backend/scripts/arch/contract_shape_advisory.go` | P1 · 集成槽（波 1/2） | 0.5–1 轮 · 约 3–5 文件 |
| A3-05 ✗ | **DEBT-ADMIN-DECL-01 五组三件套**（`audit 词表 / 公告枚举与长度 / 存储驱动枚举 / 策略三段 / 营销策略键`）：补生成物 + 陈旧检查 + 禁手写守卫 | 等前端消费方落齐（A1/A2 后）；中期债 **Owner：专项集成 agent** | 各组陈旧检查可执行；`arch --decl` 绿；`declaration-ledger.md:45-49` 销项 | `declaration-ledger.md:45-49`；`admin-handoff:90,104`；`admin-rulings:343`；`Current.md:19` | P2 · 集成槽（波 4+，按组拆 2–4 次） | 2–4 轮 · 约 10–20 文件 / 5 组 |
| A3-06 ✅ | **台账/文档回填**（§0 D-01..D-07）：Current.md 刷新、payment 第 9 包登记、§11.2 口径订正、guards.yml 注释、handoff 状态回填、DEBT-PROTO-01 / DEBT-DECL-01 销项 | 无 | 纯文档：`git diff --stat` 仅 docs + 注释；账本 owner 复核 | 见本文件 §0 | P1 · 单独 1 槽或并入集成槽（波 1） | 0.3–0.5 轮 · 约 4–6 文档 |

### A4 · 优化台账 P2 与债务施工（12-25 粗台账「部分成立」中可派项 + 债务）

> 来源：`docs/design/gen2/opt-ledger-2026-12-25/README.md:29-50` 与 `triage-*.md`。**建议：只派「有真实收口动作」的少量，守卫候选类降 advisory / 只登记债务（见附录）**。

| 任务ID | 目标与范围（写域） | 依赖 / 前置 | 验收 / 关联守卫或测试 | 证据位置 | 优先级 · 排程 | 粗略成本（轮次 · 文件/包） |
| --- | --- | --- | --- | --- | --- | --- |
| A4-01 ✅（波 2 `b189c5a31`；H-FOLLOW-08 已销） | **OPT-P-05** worker 生命周期收口：`graph.Worker.Run` / `RunAdditionalWorkers` detached goroutine → 持有句柄 + 有界 `Wait/Stop`；关停顺序 HTTP drain → maintenance → worker → DB/Redis defer | 改装配根（`cmd/server/main.go` + `assembly/platform.go`），归**集成专项** | `go test ./cmd/server/... ./assembly/... -run 'Worker|Shutdown' -count=1`；`arch --quiet` 0 findings | `triage-04-platform-quality.md:39-40`；`backend/cmd/server/main.go:276-277,322-325`；`backend/assembly/platform.go:255,286` | P1（稳态）· 集成槽（波 2） | 0.5–1 轮 · 约 2–4 文件 |
| A4-02 ◐（波 3：可落项 billing `CreditTopup` 走 `m.now()` `8924507ea`；logicalmodel store 8 处 + channeladmin store 5 处撞 `H-EXCL-02` channel 专项写域不改 → 登记 H-FOLLOW-19；同性质残余：canvas lifecycle `nowStamp` / mail handler / policysettings storage 限流 / assets fallback） | **OPT-I-02** store 时间戳改注入 clock 端口：13 处 `time.Now()` 归各包 store（logicalmodel / channeladmin 等） | 无；按包切分可并行 | 各包窄测；store 改动后 `arch --quiet` | `triage-02-implicit-invariants-structural.md:15-16`；`logicalmodel/store/store.go:250,264,450,456,546,556,692,701`；`channeladmin/store/store.go:116,314,317,486,489` | P2 · 按包并行（波 3） | 0.5–1 轮 · 约 4–8 文件 / 2–3 包 |
| A4-03 ✅（波 2 `a8c34bc73`：16 份 manifest；DEBT-PROTO-02 销项；建模裁剪接 H-FOLLOW-17） | **DEBT-PROTO-02** 余 8 份协议 manifest：`openai-response` / `gemini-generate-content` / `gemini-image` / `gemini-veo` / `volcengine-ark-video` / `minimax-text-native` / `minimax-image` / `minimax-video` | 无（schema DSL 已在） | 生成幂等；`go test ./capability/protocol/... -count=1`；`--decl` 中 protocol manifests 检查绿 | `debt-rulings-2026-12-21.md:41-46`；`model-protocol-alignment-2026-12-21.md:197-205` | P2 · 可并行（波 2/3） | 1–2 轮 · 约 8–12 文件 / 1 包 |
| A4-04 ✅（波 3 `859fdeeae`：删手写 `KNOWN_TYPES` Set / `KnownNodeType` 联合 / `http-transport.ts` 死副本，改 `model/node-type-vocabulary.ts` 从 `node-declarations.json` 派生；TS JSON import 字面量放宽致闭包联合丢穷尽检查 → H-FOLLOW-21） | **D-CANVAS-09**：前端 `KnownNodeType/KNOWN_TYPES` 从生成物 `types[].type` 派生（删手写 Set） | 生成物已有（canvas node 声明） | `bun run verify`；`guard` 的 `handwritten-limit-mirror` 绿 | `declaration-ledger.md:34,154`；`web/src/features/canvas/model/document.ts:13-14` | P2 · 前端串行槽（波 3） | 0.3–0.5 轮 · 约 2–4 文件 |
| A4-05 ✅ | **DEBT-ADMIN-SWEEP-01**：未挂引用临时资源回收 sweep 覆盖性测试复核（未挂引用被回收 / 被引用受保护） | 无（`ReclaimUnreferenced` 已在） | `go test ./capability/assets/... -run 'Reclaim|Sweep' -count=1` | `admin-rulings:345`；`backend/capability/assets/module.go:1504-1512` | P2 · 按包并行（波 3） | 0.3–0.5 轮 · 约 2–3 文件 |
| A4-06 ✗ | **OPT-D-04** 语义不变量清单 + 失败路径夹具（task/billing/generation/affiliate 链路：超时传播/退避/补偿重试） | 无 | 清单落测试注释；新增窄测 | `triage-03-data-and-contract.md:31-32`；`technical-debt-ledger.md:17-63` | P2 · 按链路拆（波 3/4，可降债务） | 1–2 轮 · 约 6–12 文件 |
| A4-07 ✗ | **OPT-P-01** 写面审计/事件覆盖清点（eventbus `Publish` 与 `Recorder` 消费面归属，未覆盖写面补审计或登记豁免） | 无 | 清点表 + 缺口补口窄测 | `triage-04:7-8`；`backend/capability/audit/module.go:40,47,58` | P2 · 可降债务 | 0.5–1 轮 · 约 4–8 文件 |
| A4-08 ✗ | **OPT-I-01 / I-03 / D-01 / D-02 / D-03 / P-02 / P-03**（守卫/观测候选 7 条） | 见附录建议：**只做 advisory 或只登记债务**，不升硬判、不设专用大工程 | 若做：advisory 进观测清单；若挂债务：登记 technical-debt-ledger | `triage-02:7-8,23-24`；`triage-03:7-8,15-16,23-24`；`triage-04:15-16,23-24` | P3 · 暂缓（见 §5） | 0–0.5 轮/条（只登记）或 0.5–1.5 轮/条（若真要做） |

### A5 · payment 残余小项（写域：`backend/capability/payment/**`、`backend/capability/billing/api`）

| 任务ID | 目标与范围（写域） | 依赖 / 前置 | 验收 / 关联守卫或测试 | 证据位置 | 优先级 · 排程 | 粗略成本（轮次 · 文件/包） |
| --- | --- | --- | --- | --- | --- | --- |
| A5-01 ✅（波 2 `a8c34bc73` 复核销项；H-FOLLOW-10 已销） | **payment D-1**：`Gateway.Query` 适配器合同测试钉住并销项 | 适配器已落 | `go test ./capability/payment/... -run 'Query' -count=1`；`assembly` 窄测 | `adapter-contract-alignment:577` | P1 · 可并行（波 2） | 0.3–0.5 轮 · 约 2–3 文件 / 1 包 |
| A5-02 ✅ | **payment D-2**：未支付分支先调上游 Close（`api/deps.go` Gateway 增 `Close` 能力后的调用面复核） | 无 | `go test ./capability/payment/... -count=1`；`assembly` 窄测 | `adapter-contract-alignment:577`；提交 `f47577b6f`、`c9256a2a5` | P2 · 可并行（波 2） | 0.3–0.5 轮 · 约 2–4 文件 / 1 包 |
| A5-03 ◐ | **退款状态机落地 + assets 退款回收 seam 接线** | seam 已接；需 payment 域内状态机设计+迁移（新迁移号按 owner 前缀取） | 窄测 + SQLite/PG 双目标 store 测（涉迁移必须 PG `pg_live`） | `adapter-contract-alignment:588`；`:588` S-01..S-08 | P2 · 串行（波 3/4，单 agent） | 1–2 轮 · 约 6–12 文件 / 2 包 |
| A5-04 ✅ | **billing `api/` 金额上限常量与校验**（§7.2 Stage 1 新增项，value 由 billing owner 给） | 与 A1-02 同写域 → 并入 A1-02 agent | `go test ./capability/billing/... -count=1` | `adapter-contract-alignment:103` | P1 · 并入 A1-02 | 已含在 A1-02（单列约 0.2–0.4 轮） |

---

## 2. 待裁定（不派施工，先拍板）

| 任务ID | 事项与范围 | 未决点 / 依赖 | 证据位置 | 建议排程 | 粗略成本（若获批） |
| --- | --- | --- | --- | --- | --- |
| R-01 ✅ 已裁定 A（2026-12-27）：不立项、只登记债务（OD-2026-12-23-21，维持不销项） | **OPT-I-06 声明式路由表 + assembly 薄包装** | 四项未决见 §4 专节；收益小、扩散大 → **建议只登记债务不派** | `opt-ledger-2026-12-25/02-implicit-invariants-structural.md:41-45`；`README.md:41` | 待裁定（非阻塞） | 5–10 轮（若立项） |
| R-02 ✅ 已裁定 B（2026-12-27）：带基线 `BaseVersion` CAS，波 2 `df9945bf7` 已销（DEBT-CANVAS-AX-01）；LWW 尾巴接 H-FOLLOW-15 待域负责人裁 | **DEBT-CANVAS-AX-01** outputs 写入非原子 LWW | 需 canvas 域负责人拍板（追加语义 / 带基线写入契约面 / 前端生成物口径） | `technical-debt-ledger.md:17,25-38,57-63`；`backend/modules/canvas/writeback/writeback.go:161-167` | 待裁定 | 2–4 轮 |
| R-03 ✅ 已裁定 B（2026-12-27）：现在做反馈附件门禁；波 2 `b4d98dc57` 已销（H-ACCOUNT-04 已销·已关闭） | **H-ACCOUNT-04 / F5** 反馈附件门禁（`AttachmentLookup.ByIDs` 挂 Deps + 存在性/归属/类型） | 设计裁决前 fail-closed，不注入、不进 DTO | `admin-handoff-2026-12-24.md:56`；`feedback/api/deps.go:40-46`；`adapter-contract-alignment:301,586` | 待裁定 | 1–2 轮 |
| R-04 ✅ 已裁定默认包（2026-12-27）：⑤ diagnostics 不立项、⑦ 公告图片投递维持 D-4 URL 模型不做、① 模型报价/公共目录归 channel 专项本批不碰；②③④⑥⑧ 先只做「归属 + 字段集合」裁决（本轮不预建字段） | **八项业务缺口裁决**（先字段集合/归属，不预建字段）：① 模型报价与公共目录投影归属（`POST /models/:id/quote`、`POST /model-catalog/quote`、`GET/POST /model-catalog`、`GET /channels/system`）② 商品营销字段集合 ③ 全局倍率策略归属 ④ mail 模板 HTML / 用途词表 / 消费日报 ⑤ diagnostics 是否立项（新只读 capability）⑥ 登录日志详情读面与 `source` metadata 键集 ⑦ 公告图片投递 ⑧ `GET /admin/references` 与 `DELETE /admin/users/:id` 口径 | 每项先裁决再定 DTO/端口 | `adapter-contract-alignment:567-601`（逐项见 §11.2 各行） | 待裁定 | 每项 0.5–2 轮 |
| R-05 ✅ 已裁定 A（2026-12-27）：D-7 维持幂等兜底；D-5 登记债务另立设计（不排期） | **payment D-5 / D-7**：同日 running 互斥 / 失败态 schema（另立设计）；paid 入账跨 billing 事务接缝 | D-5 需改 schema；D-7 维持现状幂等兜底 | `adapter-contract-alignment:580` | 待裁定 | D-5 2–4 轮；D-7 1–2 轮 |
| R-06 ✅ 已裁定 C（2026-12-27）· 已销·已关闭（OD-20 复核：identity 两键 / task `active_task_limit` / assets 运行时消费均有真实执行点） | **OD-13 残余清理**：policysettings 旧键常量 + legacy 台账；task `active_task_limit`、identity `email_code_per_hour` / `login_ip_per_ten_minutes` 未接执行点；assets 运行时消费未切换 | 需确认哪些保留为"只登记策略不执行" | `open-decisions-2026-12-23.md`（OD-13） | 待裁定 | 1–2 轮 |
| R-07 ✅ 已裁定 A（2026-12-27）：维持挂起，随 drama/workbench 重设计再裁 | **OD-04/05/06/07**：`web/src/stores/` 归属；前端 capabilities drama/project/workbench 无后端对应物；drama `contract.ts`/`contracts.ts` 双份 wire；drama 死端口 `DramaApiPort` | 随 drama/workbench 重设计批次再裁定 | `open-decisions-2026-12-23.md:190,229,278,353` | 挂起重设计 | — |

---

## 3. 挂起 / 延后 / 待用户

| 编号 | 事项 | 归属 / 状态 | 触发条件 / 证据 |
| --- | --- | --- | --- |
| B-01 ✗ | **H-CHANNEL-23**：`resources.provider/bucket/public_url` 三列删列（冻结中） | 挂起·延后冻结；需用户二次确认 | 前置：① 消费方切 location 派生 ② `storage_locations` 补可读 bucket 列 ③ 签发 URL 覆盖老站直链；`admin-handoff:37`；`adapter-contract-alignment:308-314,525` |
| B-02 ✗ | **H-EXCL-09** workbench `Principal` 副本收敛 | 挂起（workbench 暂缓） | 重设计批次再随 `foundation/identity` 真源；`admin-handoff:92`；`adapter-contract-alignment:286` |
| B-03 | **DEBT-EVENTBUS-01** 后端变化通知 · **DEBT-R02B-01** agentworker v1 manifest 三件套 | [移交账本](admin-handoff-2026-12-24.md#debt-eventbus-01) / H-EXCL-10 | [实时通知方案](eventbus-realtime-plan-2026-12-28.md) · agentworker 族不施工 |
| B-04 ✗ | **DEBT-ADMIN-LIMIT-01** / **ACTIVITY-01** / **REFCOUNT-01** | 后续批次 | `admin-rulings:344,346,347`；`Current.md`（deferred） |
| B-05 ✗ | **S-01..S-08** 环境联调项（真实 provider 联调 / multipart Join / 双源一致性 / 大对象流式 Put 等） | 后续·环境项 | `adapter-contract-alignment:588,601` |
| B-06 ⛔ | **DEBT-PROTO-03**（agent 模型选择从 protocol 派生）→ **排除·不施工（agent 相关）**：2026-12-27 总控指令，代理模型选择属 agent 相关整族，不派、不补、不修、不排期，仅可只读参照（原「挂起」口径作废） | 排除·不施工（agent 相关） | `admin-handoff-2026-12-24.md` H-EXCL-10；`model-protocol-alignment:208-220` |
| U-01 ✗ | **H-USER-01**：提供 `BASHART_TEST_PG_DSN`，跑 feedback / 迁移 PG live（00080 / 00081 / 00083 等） | 待用户（环境债，不阻塞） | `admin-handoff:74`；`Current.md:48` |
| U-02 ✗ | **H-USER-02**：push 远端 + GitHub Actions `guards.yml`（`255ea65e4`）首跑绿 | 待用户执行或授权 | `admin-handoff:75`；`Current.md:49`；`.github/workflows/guards.yml:43-49` |
| 排除 | **agent 相关整族不施工（2026-12-27 总控指令，H-EXCL-10）**：顶层 `agent/`、`web/src/features/skills`、skills 族、memory 相关、`backend/capability/agentgateway`、agentworker、agent 模型选择（`agent/model/model-selection.ts` / B-06 `DEBT-PROTO-03`）及一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办（仅可只读参照）；`workbench` / `drama` / `ecommerce`（暂缓重设计）、`ark-private-assets`（单独立项）、六个不迁项 | 排除不碰 / 排除·不施工 | `admin-handoff-2026-12-24.md` H-EXCL-10 / `:84-93`；`admin-rulings §0 / §3` |

---

## 4. OPT-I-06「声明式路由表 + assembly 薄包装」成本专节

**现状（实测于 HEAD `e904b4b62`）**
- 路由注册散在 4 个 assembly 文件、共 **78 处** `.Routes.Handle(` 调用：`backend/assembly/agentworker_wiring.go`、`platform.go`、`slice1.go`、`workbench.go`（合计 ≤ 87 个 `Handle*` 调用）。
- 每个路由的授权闭包散在 assembly（`authorize(` 11 处）；23 个 `capability/*|modules/*/surface/http/handler.go` 内有 `ServeHTTP` 分支分派。
- 现有守卫 `G5-ROUTE-AUTH` 已落地（`b7c5ff5bf`）：`rule.go:90` + `backend/scripts/arch/g5_route_auth.go`（**1412 行**）+ 公共路由白名单 16 条（`route-auth-public.txt`）。
- 回归面：`backend/assembly/*_test.go` **73 个测试文件**；`go test ./assembly/...` 约分钟级（集成者口径）。

**要改哪几处**
1. 声明表（新）：每条 route → method + path + 策略（user / admin / public）+ 理由 + handler 名，单一真源落 assembly 或独立声明包。
2. assembly 退出手写 `Routes.Handle` 逐条注册与逐条 authorize 闭包 → 从声明表派生薄包装（≈ 78 条迁移）。
3. 守卫 `G5-ROUTE-AUTH` 改为从声明表派生（核声明列与实际 handler 授权一致），替换现有 1412 行 AST 扫描中的路由发现部分。
4. 测试/装配：73 个 assembly 测试文件的夹具与断言跟随（至少收口冒烟 + 路由表 golden）。

**工作量估算（估算口径，非承诺）**：**5–10 个施工 agent 起草轮次**（≈ 3–6 人日当量），其中声明表 + 78 条迁移 2–3 轮、assembly 薄包装 2–4 轮、守卫改写 1–2 轮、测试回归 2–3 轮；必须串行（改共享 `assembly/**` + 守卫，写域不能并行切）。

**前置裁定未决点**：① 是否立项（G5-ROUTE-AUTH 已按现有结构落硬判，改造属第二层收敛）；② 声明表形态（策略三列 + 理由的字段集合/落点）；③ 是否接受 assembly 退出 `Routes.Handle` + 逐条 authorize；④ 守卫改为从声明表派生后，AST 扫描保留多少。

**收益与风险**
- 收益小的一部分：G5-ROUTE-AUTH 已经把「路由 → handler → 授权原语」的可达性变成硬判，**安全侧的新增覆盖很小**；主要收益只是「路由注册有单一声明面、改一处不必改三处」的结构优雅，后续每加一条路由少写一行闭包。
- 容易扩散的部分：一次改 78 条路由 × 4 个 assembly 文件 + 73 个 assembly 测试 + 1412 行守卫实现，回归面大；静态扫描器在「已 gate 的调用方传 actor 给 helper」上已做闭包处理（`g5_route_auth.go:563-568`），重写派生逻辑有重造轮子的风险；强行大爆炸迁移会把 1–2 波资源吃掉。
- **建议：只登记债务（`technical-debt-ledger` 或 `open-decisions`），不派发、不立项**；除非后续出现「新增路由授权写错」的真实缺陷或路由数量翻倍，再做边缘化小步收敛（如新路由强制声明表，旧路由不动）。

---

## 5. 附录：守卫投入配比与本轮建议

**实际数据（HEAD `e904b4b62`）**
- 后端 `backend/scripts/arch/rule.go` 硬判 **30 条**（G1…G5-ROUTE-AUTH，`rule.go:60-91`）；advisory 模块 8 个（`*_advisory.go`）；`arch` 目录 48 个 `.go`。
- 前端 `web/scripts/guard.mjs`（**2730 行**）硬判 **41 条**（`HARD_RULES`，`:193-235`）、advisory **16 条**（`ADVISORY_RULES`，`:238-255`）；单文件 2730 行已超 G48 的 800 行观测线（`Current.md:37`）。
- 近 80 笔提交中 **43 笔**触及 `rule.go` 或 `guard.mjs`、**26 笔**触及 arch 守卫实现文件（含 1 行登记/注释级提交）。
- 12-25 优化粗台账 20 条分诊：**真问题 0**、部分成立 14、不成立 5、需裁定 1（`opt-ledger-2026-12-25/README.md:7-13`）；14 条中约 7 条是「守卫/观测盲区」（I-01、I-03、D-01、D-02、D-03、P-02、P-03，均为 P2）。
- 本轮可直接派发项约 **35 条**，其中守卫/声明相关约 **11 条（≈31%）**；但「真缺陷/安全红线」类只有 2 条（A3-01 WIRED-PORT、A3-04 G50 升硬判），其余是观测补盲与声明登记。

**判断**：守卫投入已经在水位偏高区——71 条硬判 + 24 条观测的维护面、`guard.mjs` 单文件 2730 行、每条新硬判都要 red/green 夹具和零 baseline；而近期投入的边际收益已转为「清点盲区」而非「拦截真实缺陷」。**应收缩新硬判扩张，不收缩既有硬判维护。**

**配比建议**
- 每波平行槽（约 4–5 个 agent）：**守卫相关 ≤ 1 槽（≤ 25%）**；每波新增**硬判 ≤ 1 条**且必须带双向夹具；advisory 新增不设槽位，随集成槽顺手加。
- 值得做（高价值少量）：A3-01 `G5-PS-WIRED-PORT` 硬判（已声明的接线债，安全/owner 红线）；A3-04 G50 夹具 + 待 A1 清完升硬判（护住本轮最大投入的生成物链）；A3-05 五组三件套（随消费方落地分批，不做一次性大规模）。
- 降级为 advisory / 只登记债务、不设专用施工波：OPT-I-01、I-03、D-01、D-02、D-03、P-02、P-03（7 条盲区清点）；G45/G46 维持 advisory（行为态规则脆，无违规）；G26b 直接不立；OPT-I-06 只登记债务。
- 明确「只登记债务不派发」：OPT-I-06（5–10 轮、收益小扩散大）、G45/G46 升硬判、G26b 新规则、OPT-I-01/I-03/D-01/D-03/P-02/P-03 的专用守卫工程。

---

## 6. 粗略成本汇总（估算口径：施工 agent 起草轮次）

| 工作包 | 任务数 | 轮次区间 | 主要串行约束 | 备注 |
| --- | --- | --- | --- | --- |
| A1 契约对齐余包切换 | 10 | 12–18 轮 | 后端按包并行；A1-10 串行；前端生成物每包独立 | assets/billing/task 最重；tag 字段量：assets 6/434、billing 19/338、identity 180/294、affiliate 61/118、storagequota 12/79 |
| A2 前端跟随小批 | 6 | 2–4 轮 | **全部串行**（共享 `registry.ts` / `admin-capability-ports.ts` / i18n） | 1 个前端槽跑 3–4 波 |
| A3 守卫与声明面 | 6 | 4–7.5 轮 | 集成槽；硬判 ≤1/波 | 含台账回填 0.3–0.5；三件套 2–4 轮（债） |
| A4 P2 优化项 | 8 | 全做 8–15 轮；**建议只派 A4-01/02/03/04/05 ≈ 2.5–5 轮** | A4-01 归集成槽；A4-08 只登记债务 | 7 条守卫盲区降级 |
| A5 payment 残余 | 4 | 2–3.5 轮 | A5-03 串行（迁移） | A5-04 并入 A1-02 |
| **合计（按建议配比裁剪后）** | — | **约 23–37 轮** | 每波 4–5 槽，其中 1 前端串行槽 + ≤1 集成/守卫槽 | **约 5–8 个平行波次**（按每波 2–4 天计，约 3–4 周当量） |
| 若待裁定项全部获批 | — | 另加 10–20 轮 | R-01 占 5–10 轮 | 另加 2–4 波 |

> 未含：集成者逐包提交/跨包收口时间、`go test ./assembly/...` 分钟级回归、真实 PG live（待 H-USER-01）。成本均为**估算口径**，不是承诺值。

---

## 7. 首批建议开波（Wave 1，5 槽并行，写域互不重叠）

| 槽位 | 任务 | 写域 | 备注 |
| --- | --- | --- | --- |
| 槽 1 | A1-01 assets wire 化 | `backend/capability/assets/**` + `web/src/capabilities/assets/**` | 最大包，优先起 |
| 槽 2 | A1-02 billing wire 化 + A5-04 金额上限常量 | `backend/capability/billing/**` + `web/src/capabilities/billing/**` | 同写域合并，避免并行冲突 |
| 槽 3 | A1-04 affiliate wire 化 | `backend/capability/affiliate/**` + `web/src/capabilities/affiliate/**` | 小包快赢 |
| 槽 4 | A3-01 `G5-PS-WIRED-PORT` 硬判 + A3-04 G50 夹具 + A3-02 投影 advisory（并入同一集成 agent） | `backend/scripts/arch/**`、`web/scripts/guard.test.ts`、`declaration_stale.go` 一行登记 | 本波唯一硬判 = A3-01；若既有违例多，先登记债务再升 |
| 槽 5 | A2-01 billing 兑换码停用前端 + A2-02 payment D-4 选项派生（前端串行槽） | `web/src/features/admin/**`、`web/src/app/adapters/**` | 前端共享文件串行，逐项提交 |

> 波 1 之后：波 2 = A1-03 identity / A1-07 task / A5-01+D-2 payment / A4-01 worker 关停（集成槽） / 前端 A2-04+A2-05；波 3 = A1-05 policysettings / A1-06 storagequota / A4-02 clock 注入 / A4-03 manifest / 前端 A2-03+A4-04；波 4+ = A1-08/A1-09/A1-10 收敛、A3-05 三件套（按组）、A5-03 退款状态机、A4-05/A4-06。每波结束由账本 owner 更新 `Current.md` 与对应 handoff / 台账状态。
> **波 1 实际收口核对（2026-12-26）**：槽 1 A1-01 ✅、槽 2 A1-02+A5-04 ✅、槽 3 A1-04 ✅、槽 4 A3-01 ✅ / A3-02 ✅ / A3-04 ◐（夹具落、升硬判待后续）/ A3-03 ✅、槽 5 A2-02 ✅ / A2-01 ◐（写轴未注入）。详见 §8。

---

## 8. 只读核对结论（2026-12-26，基线 HEAD `f59bed513`）

> 口径：仅代码 / 提交 / 测试 / 生成物实证判 ✅；证据不足标 ◐?（疑似已收口·待复核）；清单与实测不符写"口径修正"。行号以核对时仓库为准。

### 8.1 已收口（✅，可勾销）

| 编号 | 证据（file:line / 提交 / 测试） | 结论 | 建议动作 |
| --- | --- | --- | --- |
| A1-01 | 提交 `3e6b07eb5`；`backend/capability/assets/api/declgen_test.go`；`web/src/capabilities/assets/generated/contracts.ts`；`declaration_stale.go:77` `TestAssetsContractsArtifactCurrent`；手写 `contracts.ts` 转发生成物；api 无 `math/big` | 已收口 | 勾销 |
| A1-02 | 提交 `f59bed513`；`billing/api/declgen_test.go`；`billing/generated/contracts.ts`；`declaration_stale.go:78` `TestBillingContractsArtifactCurrent`；无 `math/big` | 已收口 | 勾销 |
| A1-04 | 提交 `57304372d`；`affiliate/api/declgen_test.go`；`affiliate/generated/contracts.ts`；`declaration_stale.go:76` `TestAffiliateContractsArtifactCurrent`；转发生成物 | 已收口 | 勾销 |
| A2-02 | 提交 `f0bd74949`；`web/src/features/admin/model/reconciliation-kind.ts:48-53` 由生成物 `RESULT_KIND_OPERATIONS` 派生；`payment/generated/contracts.ts:77` | 已收口 | 勾销 |
| A2-04 | `model/configs/registry.ts:332` 列 `IS_DEFAULT/OVERRIDES/USERS/CHANNELS`；`admin-capability-ports.ts:1305-1308` `groupToRow` 带四事实；`registry.test.ts:523-533` 断言无 `currency` 旧派生列 | 已收口 | 勾销 |
| A2-06 | `affiliate/ui/referral-page.tsx` 挂载 `affiliate-route.tsx:10`；`call-log-recovery-dialog.tsx` 挂 `logs-pane.tsx:833`；两挂载窄测在仓（`referral-page.mount.test.tsx`、`logs-pane.mount.test.tsx`） | 已收口（复核通过） | 勾销 |
| A3-01 | 提交 `1d1b4dc3d`；`rule.go:83` `G5-PS-WIRED-PORT`；`g5_ps_wired_port.go` + `g5_ps_wired_port_test.go`；装配接线已随 `5f8a87513` 收口 | 已收口（硬判上线 + 零基线） | 勾销 |
| A3-02 | 提交 `1d1b4dc3d`；`g5_projection_wire_advisory.go:10`；`main.go:77` 接入；`g5_projection_wire_advisory_test.go` 双向夹具（未覆盖观测 / 已测静默） | 已收口（advisory） | 勾销 |
| A3-03 | `guard.mjs:250-251` G45/G46 维持 advisory；`:259` 注释 G26b 全仓命中 0、不立；`guard.test.ts:1634/1699` 夹具在仓 | 已收口（评估结论落注释：G45/G46 不升硬判、G26b 不立） | 勾销 |
| A3-06 | 提交 `f5ed8f89f`：`Current.md` / `adapter-contract-alignment` / `admin-handoff` / `declaration-ledger` / `model-protocol-alignment` 台账回填 | 已收口（注：该提交早于 affiliate/assets/billing 三笔链，D-02 包数仍需 owner 补 3 包） | 勾销 |
| A4-05 | `assets/admin_test.go:212-243` `TestReclaimUnreferencedSweep`：orphan 回收（`:238-240`）+ 被引用行受保护（`:241-243`），双分支钉住 | 已收口（覆盖性测试复核通过） | 勾销；DEBT-ADMIN-SWEEP-01 退出 |
| A5-02 | `payment/api/deps.go:189` `Gateway.Close`；`checkout/checkout_test.go:1393` 调用序 query→close→advance、`:1460` 传输失败 fail-closed、`:1468` `ErrUnsupportedOperation` 转本地关单 | 已收口（未支付分支先调上游 Close，三情形测试在仓） | 勾销 |
| A5-04 | `billing/api/money.go:18` `MaxMicrocredits = math.MaxInt64`；checked 加法 / 边界校验在 `pricing` 共享轴；api 无 `math/big` | 已收口（上限常量落 api；校验调用面建议集成复核一眼） | 勾销（校验面可留一条复核备注） |

### 8.2 部分收口（◐，注明残余；不勾销）

| 编号 | 已落证据 | 残余（剩什么） | 建议动作 |
| --- | --- | --- | --- |
| A2-01 | `types.ts:141-142` disable intent、`config-list.tsx` rowActions、`billing-admin-ports.ts:264/275` 域侧 adapter 实现 + 测试在仓 | `admin-capability-ports.ts:3129-3130` `axisBilling.disableRedemptionBatch/Code` 仍挂 fallback `UNAVAILABLE_WRITE`；写轴未注入。剩：把 `billingPorts` 的 disable 方法接进 `axisBilling`（`billingCreditWrite` 当前只带 `grantCredits`，`:2017/:3135`） | 保留派发（波 2 前端串行槽，收尾约 0.3 轮） |
| A3-04 | G50 双向夹具 `guard.test.ts:1848-1924`（本地 classify / 缺标记 / 同名重复 / 未转发，红→绿）；`contract_shape_advisory.go:74-141` 缺 tag 段观测已在 | 缺：G50 升硬判评估——必须等 A1 主体包切完；当前仍 advisory | 保留；夹具段已收口，升硬判挂 A1 清完后 |
| A4-01 ✅（波 2 `b189c5a31`） | `workbench_worker.go:123-145` `Worker.Run` 内部 `wg.Wait()`；`platform.go:255-287` `RunAdditionalWorkers` 内部 `wg.Wait()`，ctx 取消后会退出 | `cmd/server/main.go:276-277` 仍 `go graph.Worker.Run(...)` / `go graph.RunAdditionalWorkers(...)` detached；装配根未持有句柄、无有界 Wait/Stop；关停顺序未把 worker Wait 排在 maintenance 之后、DB/Redis defer 之前（`:306-323`） | 保留派发（波 2 集成槽） |
| A4-03 ✅（波 2 `a8c34bc73`：16 份 manifest 齐备） | `protocol/manifests/` 现 8 份 json：基线 4 + newapi 全 profile 4（`newapi-chat` / `newapi-video-channel-1` / `newapi-video-channel-2` / `newapi-video-sora`，按全 profile 建模裁决） | 缺 8 份：`openai-response` / `gemini-generate-content` / `gemini-image` / `gemini-veo` / `volcengine-ark-video` / `minimax-text-native` / `minimax-image` / `minimax-video` | 保留派发（波 2/3；newapi 腿已勾） |
| A5-01 ✅（波 2 `a8c34bc73` 复核销项：专用测试 `checkout/internal/logic_test.go:141,168` + 流程级 `checkout_test.go:1246,1296,1317,1344,1579`） | `deps.go:182` `Gateway.Query` 适配器在；流程级测试 `checkout_test.go:1246-1322`（paid 映射 / 串号拒绝 `ErrInvalidRequest` / 不可用 fail-closed） | 专用"适配器合同测试"是否独立钉住 Query 归一化，待集成复核销项 | ◐? 疑似已收口·待复核；复核后再勾销 |
| A5-03 | 退款状态机在：`orders.Refund`、`refunds.Scan/ApplyRefund`、状态 outcome；billing 账本唯一写者仍在 | assets 退款回收 seam 未接（billing 无跨包 assets 回收端口调用）；payment 域内状态机 + 迁移待设计 | 保留派发（波 3/4 串行，涉迁移须 PG live） |
| R-06 ✅ 已裁定 C · 已销·已关闭（OD-20 复核：identity `module.go:599,634,520,715`；task `intake/intake.go:147,299-313`；assets `assembly/slice1.go:846,878-913` + `maintenance.go:405-423`） | `runtime_policy` 聚合键与旧 task 键常量已删；`runtime-policy-allowlist.txt` 为空（`7ce653664`） | 残余待确认：`task.active_task_limit`、`identity.email_code_per_hour` / `login_ip_per_ten_minutes` 在执行点是否实际消费、assets 运行时消费是否切换；需先裁定哪些保留为"只登记策略不执行" | 保留待裁定（清理项） |

### 8.3 未动（✗，保留派发 / 挂起 / 待用户）

| 编号 | 证据（现状） | 结论 | 建议动作 |
| --- | --- | --- | --- |
| A1-03 ✅（波 2 `c134d6576`） | identity：180 json tag；无 `declgen_test.go`、无 `generated/contracts.ts`、registry 无 `TestIdentity…` | 已收口（波 2：14 接口 + `TestIdentityContractsArtifactCurrent` 登记 `declaration_stale.go:79`） | 勾销 |
| A1-05 ✅（波 3 `44d07a02c`） | policysettings：8 接口生成物；`api/contract.go` 90 tag 与 handler 逐条一致 | 已收口（波 3：`TestPolicysettingsContractsArtifactCurrent` 登记 `declaration_stale.go:81`） | 勾销 |
| A1-06 ✅（波 3 `10ab79fe2`） | storagequota：6 wire DTO 补显式 snake_case tag；6 接口生成物 | 已收口（波 3：`TestStorageQuotaContractsArtifactCurrent` 登记 `declaration_stale.go:82`；同形 DTO 收敛留 A1-10） | 勾销 |
| A1-07 ✅（波 2 `3b36a41af`：`CapabilitiesJSON`→`capabilities []string`；余 6 处内部 seam 接 H-FOLLOW-14） | task：364 tag（tag 基本齐）；`InputJSON/PlanJSON/CapabilitiesJSON/ResultJSON` 5 处 `*JSON string` 未收敛（`contract.go:276/277/475/476/487/529/869`）；无链 | 已收口（波 2：26 接口 + `TestTaskContractsArtifactCurrent` 登记 `declaration_stale.go:80`） | 勾销（余 6 处内部 seam 见 H-FOLLOW-14） |
| A1-08 ✅（波 3 `160353784`，不切生成链） | generation：`CachedProfile.SpecJSON` → `Spec CapabilitySpec`；无 `surface/http` / 无前端消费 | 已收口（不切链豁免入 `declaration-ledger.md` 行 51 / H-FOLLOW-20） | 勾销 |
| A1-09 ✅（波 3 裁决 C，零改动） | agentgateway：Go↔Node 内部凭证/审批投影，`surface/http` 响应匿名 map/struct，前端零消费；eventbus：进程内不透明唤醒，无 surface/0 tag | 已收口（均不切生成链；豁免入 `declaration-ledger.md` 行 51；tsdeclgen seam 悬空引用接 H-FOLLOW-20） | 勾销 |
| A1-10 | `Principal` 副本仍在 `task/api/contract.go:32`、`project/api/contract.go:67`；`workbench/api/contract.go:29` 副本归 B-02（H-EXCL-09） | 未动（task/project 未收敛到 `foundation/identity/identity.go:36`） | 波 3/4 串行，单 agent |
| A2-03 ✅（波 3 `859fdeeae`） | 抽屉加 `storage` 页签 + `UserStoragePanel` 固定 userId 模式 + `useUserStorage` 自动取数 + i18n 中英 | 已收口 | 勾销 |
| A2-05 ✅（波 2 `b4d98dc57`：文件选择器 + reserve→chunk→complete；H-ACCOUNT-01 已销） | `feedbacks-pane.tsx:193` 上传按钮仍 `disabled`；`:186-192` 附件 ID 仍手填文本；未接 assets 上传入口 | 已收口 | 勾销（门禁 R-03 一并落） |
| A3-05 | `declaration-ledger.md:45-49` 五组（审计词表 / 公告枚举长度 / 存储驱动枚举 / 策略三段 / 营销策略键）仍挂中期债；无生成物 / 陈旧检查 / 禁手写守卫 | 未动（中期债保留） | 波 4+ 按组拆 2–4 次，等前端消费方落齐 |
| A4-02 ◐（波 3 `8924507ea` billing 可落项） | billing `CreditTopup` 走 `m.now()`；logicalmodel store 8 处 / channeladmin store 5 处撞 `H-EXCL-02` channel 专项写域未改 | 部分收口（残余登记 H-FOLLOW-19，归 channel 专项） | 转 H-FOLLOW-19 跟踪 |
| A4-04 ✅（波 3 `859fdeeae`，闭包联合残留接 H-FOLLOW-21） | `node-type-vocabulary.ts` 从 `node-declarations.json` 派生；手写 `KNOWN_TYPES`/`KnownNodeType`/`http-transport.ts` 死副本已删 | 已收口（TS JSON import 放宽 → `KnownNodeType` 解析为 `string`，待 node 生成器 TS mirror） | 勾销（H-FOLLOW-21 跟踪） |
| A4-06 | OPT-D-04 语义不变量清单 + 失败路径夹具未见落测试注释 / 窄测 | 未动 | 可降债务；若派按 task/billing/generation/affiliate 链路拆 |
| A4-07 | OPT-P-01 写面审计 / 事件覆盖清点未见落表 | 未动 | 可降债务 |
| A4-08 | 7 条守卫盲区（I-01/I-03/D-01/D-02/D-03/P-02/P-03）无登记债务条目、无专用工程 | 未动（维持只登记 advisory / 债务，不升硬判） | 暂缓 |
| R-01 ✅ 已裁定 A（债务登记不立项，OD-21） | OPT-I-06 声明式路由表：`G5-ROUTE-AUTH` 已按现结构硬判；收益小扩散大，维持"只登记债务不派" | 已裁定（维持债务登记，不销项） | 不派（OD-21） |
| R-02 ✅ 已裁定 B · 已销·已关闭（波 2 `df9945bf7`：带基线 `BaseVersion` + superseded 通知；LWW 尾巴接 H-FOLLOW-15 待域负责人裁） | `canvas/writeback/writeback.go:161-166` outputs 写入仍无 `BaseVersion`；仅指针 `:178` 带 CAS；`write/runtime.go:13/55` 缺口注释仍在 | 已收口（`writeback.go:135-137,169`；`write/write.go:560`） | 勾销（尾巴 H-FOLLOW-15） |
| R-03 ✅ 已裁定 B · 已销·已关闭（波 2 `b4d98dc57`：`Deps.Attachments` 已挂、`resolveAttachments` 门禁、`assembly/feedback.go` `feedbackAttachments` 注入；H-ACCOUNT-04 已销） | `feedback/api/deps.go:45` `AttachmentLookup.ByIDs` 接口已声明；`Deps:50-59` 无该字段，缝未挂 | 已收口 | 勾销 |
| R-04 ✅ 已裁定默认包（2026-12-27） | 八项业务缺口（报价/公共目录、商品营销字段、全局倍率归属、mail 模板用途日报、diagnostics 立项、登录日志读面/source、公告图片投递、`references`/硬删除） | 已裁定：⑤ 不立项、⑦ 不做、① 归 channel 专项；②③④⑥⑧ 先只做「归属 + 字段集合」裁决（每项 0.5 轮，本轮不预建字段） | ②③④⑥⑧ 后续小批待字段裁决 |
| R-05 ✅ 已裁定 A（2026-12-27） | D-5 同日 running 互斥 / 失败态 schema、D-7 paid 入账跨 billing 事务接缝未做 | 已裁定：D-7 维持幂等兜底；D-5 债务登记另立设计（不排期） | 不派（D-5 另立设计） |
| R-07 ✅ 已裁定 A（2026-12-27）：维持挂起 | OD-04/05/06/07（`stores/` 归属、前端 drama/project/workbench 无后端对应物、drama 双份 wire、drama 死端口 `DramaApiPort`） | 已裁定：维持挂起，随 drama/workbench 重设计再裁 | 挂起 |
| B-01 | H-CHANNEL-23 三列冻结；前置①消费方切 location 派生 ②`storage_locations` 补 bucket 列 ③签发 URL 覆盖老站直链 未全绿 | 挂起冻结 | 前置全绿 + 用户二次确认后才删列 |
| B-02 | `workbench/api/contract.go:29` `Principal` 副本仍在 | 挂起（workbench 暂缓） | 重设计批次随 `foundation/identity` 真源 |
| B-03 | 盘点时 eventbus 仅进程内唤醒，agentworker 见 H-EXCL-10 | [DEBT-EVENTBUS-01](admin-handoff-2026-12-24.md#debt-eventbus-01) | 见 §3 B-03 |
| B-04 | DEBT-ADMIN-LIMIT-01（进程内 limiter）/ ACTIVITY-01（活动台账，维持默认不补）/ REFCOUNT-01（引用计数另批） | 保持待后续 | 后续基础设施 / 产品立项 |
| B-05 | S-01..S-08 环境联调项（真实 provider 联调 / multipart Join / 双源一致性 / PG 活库 / 大对象流式 Put / 故障注入等） | 环境债 | 另行排期，E2E 不做 |
| B-06 ⛔ 排除·不施工（agent 相关） | DEBT-PROTO-03：`agent/model/model-selection.ts:8-15` 仍 4 个 bool 需求过滤（text/toolCalling/streamOutput/vision），无 protocol/能力维度——agent 相关整族不施工（2026-12-27 总控指令，H-EXCL-10） | 排除·不施工（agent 相关） | 不派、不补、不修、不排期，仅可只读参照 |
| U-01 | H-USER-01：缺 `BASHART_TEST_PG_DSN`，feedback / 迁移 PG live 未跑 | 待用户（环境债，不阻塞） | 提供 DSN 后跑 pg_live |
| U-02 | H-USER-02：本地分支未 push 远端、Actions `guards.yml` 未首跑绿 | 待用户执行 / 授权 | push + 首跑绿后 DEBT-DECL-01 销项 |

### 8.4 债务台账条目核对汇总

| 债务 ID | 归属台账 | 核对结论 | 依据 |
| --- | --- | --- | --- |
| DEBT-ADMIN-WIRING-01 | admin-rulings §7 | ✅ 装配接线已收口（`5f8a87513`）；硬判 `G5-PS-WIRED-PORT` 已上线（A3-01） | `rule.go:83`、`g5_ps_wired_port.go` |
| DEBT-ADMIN-PROJECTION-01 | admin-rulings §7 | ✅ advisory 守卫 `G5-PROJECTION-WIRE` 已落（A3-02）；各包 `*ToRow` 投影随波 1 落 | `g5_projection_wire_advisory.go:10` |
| DEBT-ADMIN-DECL-01 | admin-rulings §7 / declaration-ledger §2 | ✗ 中期债保留（A3-05）；五组三件套未建 | `declaration-ledger.md:45-49` |
| DEBT-ADMIN-SWEEP-01 | admin-rulings §7 | ✅ 已退出（A4-05） | `admin_test.go:212-243` |
| DEBT-ADMIN-LIMIT-01 | admin-rulings §7 | ✗ 保持待后续（B-04） | 进程内 limiter 未换共享计数器 |
| DEBT-ADMIN-ACTIVITY-01 | admin-rulings §7 | ✗ 维持默认（B-04）；登录活跃台账已落，老仓业务事件活跃仍 deferred |  rulings §7 行 |
| DEBT-ADMIN-REFCOUNT-01 | admin-rulings §7 | ✗ 保持待后续（B-04） | 引用计数未走 assets 窄端口接线 |
| DEBT-ADMIN-REQID-01 | admin-rulings §7 | ✅ 已关闭·已销（台账自记，无需动作） | rulings §7 行 `:340` |
| DEBT-DECL-HTTP-01 | declaration-ledger §2 | ✅ 14 包已通（9 旧 + affiliate/assets/billing + 波 2 identity/task）；22 条陈旧检查 | `declaration_stale.go:67-80` |
| DEBT-DECL-01（CI 执行者） | declaration-ledger §8.2 | ✗ 软门禁仍靠人执行；待 U-02 push + Actions 首跑绿后销项 | `declaration_stale.go:11-19` 旧注释口径待订正 |
| DEBT-PROTO-01 | model-protocol-alignment §8 | ✅ 已销项（D-05 口径过期，无需回填） | `model-protocol-alignment:166` |
| DEBT-PROTO-02 | model-protocol-alignment §8 | ✅ 已销项（波 2 `a8c34bc73`：16 份 manifest；建模裁剪接 H-FOLLOW-17） | `protocol/manifests/` 16 json |
| DEBT-PROTO-03 | model-protocol-alignment §8 | ⛔ 排除·不施工（agent 相关；B-06，2026-12-27 总控指令 H-EXCL-10，原挂起口径作废） | `agent/model/model-selection.ts:8-15` |
| DEBT-CANVAS-AX-01 | technical-debt-ledger | ✅ 已销·已关闭（R-02 B，波 2 `df9945bf7`：outputs 带基线 + superseded 通知）；LWW 尾巴接 H-FOLLOW-15 待域负责人裁 | `writeback.go:135-137,169`；`write/write.go:560` |
| DEBT-EVENTBUS-01 | [移交账本](admin-handoff-2026-12-24.md#debt-eventbus-01) | 见 §3 B-03 | [实时通知方案](eventbus-realtime-plan-2026-12-28.md) |
| DEBT-R02B-01 | declaration-ledger §2 | ⛔ 排除·不施工（agent 相关，agentworker manifest，2026-12-27 总控指令 H-EXCL-10） | — |

### 8.5 口径修正清单（原描述错在哪 → 改成什么）

1. **基线 HEAD**：原 `e904b4b62` → 核对基线 `f59bed513`（见文件头）。
2. **D-02 生成物包数**：原"只记 8/9 包" → 实测 12 包已切（旧 9 + affiliate/assets/billing）；`declaration_stale.go:76-78` 三条新登记。
3. **D-05 PROTO-01**：原"台账未销项" → 台账 `:166` 已标 ✅ 已销项，该回填动作作废。
4. **A1-07 task 现状**：原"api 全量 tag 待补" → 实测 tag 已 364 基本齐；残余是 5 处 `*JSON string` 未收敛 + 生成链未切。
5. **A4-03 清单**：原"余 8 份"未区分 newapi → newapi 按全 profile 建模已落 4 份（chat + video-channel-1/2 + sora），真正缺的是 gemini/minimax/volcengine/openai-response 8 份。
6. **A2-04 状态**：原列"待派" → 四事实列 + 旧 currency 派生删除已收口（`registry.ts:332` + 测试锁定），不应再派。
7. **A5-04 状态**：原"常量待 billing owner 给" → `MaxMicrocredits` 常量已落 `money.go:18`。

### 8.6 真正还要派的剩余清单（按建议波次）

**波 2（已完成并勾销，2026-12-27：`c134d6576` / `3b36a41af` / `a8c34bc73` / `b189c5a31` / `b4d98dc57` / `df9945bf7`）**
- A1-03 identity 契约链（后端并行）— ✅ `c134d6576`
- A1-07 task 契约链 + 5 处 JSON string 收敛（后端并行）— ✅ `3b36a41af`（`CapabilitiesJSON`→`[]string`；余 6 处内部 seam → H-FOLLOW-14）
- A2-05 反馈附件上传入口（前端串行槽）— ✅ `b4d98dc57`（门禁 R-03 一并落）
- A4-01 worker 生命周期句柄 / 有界 Wait / 关停顺序（集成槽）— ✅ `b189c5a31`
- A4-03 protocol manifest 续补（gemini 系 / minimax 系 / volcengine / openai-response；后端并行）— ✅ `a8c34bc73`（建模裁剪 → H-FOLLOW-17）
- A5-01 D-1 Query 合同测试复核（销项确认）— ✅ `a8c34bc73`（H-FOLLOW-10 已销）
- 另：槽 5 反馈附件门禁 R-03 B（H-ACCOUNT-04 已销）、槽 6 canvas outputs 基线 R-02 B（`df9945bf7`，DEBT-CANVAS-AX-01 已销；尾巴 H-FOLLOW-15）
- 注：A2-01 billing 兑换码停用写轴已随 `804903ecc` 收口（波 1 收口回填）

**波 3**
- A1-05 policysettings、A1-06 storagequota 契约链（后端并行）
- A2-03 用户详情存储子页签（前端串行槽；端口已备）
- A4-02 store clock 注入（按包并行）
- A4-04 D-CANVAS-09 前端节点类型联合派生（前端串行槽）

**波 4+**
- A1-08 / A1-09 见 H-FOLLOW-20，后续评估见[五包浏览器契约调查与施工建议](frontend-five-contracts-plan-2026-12-28.md)。
- A1-10 跨能力同形 DTO 收敛（task/project Principal 等；串行单 agent）
- A3-05 五组三件套（按组拆，等前端消费方落齐）
- A5-03 退款状态机 + assets 退款回收 seam（串行，涉迁移 PG live）
- A4-06 / A4-07 清点类（可先降债务）；A4-08 七条盲区仅登记债务

**待裁定**：R-01..R-07 已于 2026-12-27 全部拍板（`debt-rulings-2026-12-21.md` §7）：R-01 债务登记（OD-21，维持不销项）；R-02 / R-03 / R-06 已销；R-04 默认包（②③④⑥⑧ 待字段集合裁决）；R-05 D-5 债务登记；R-07 维持挂起。
**挂起**：B-01 / B-02 / B-04 / B-05。B-03 见 [DEBT-EVENTBUS-01](admin-handoff-2026-12-24.md#debt-eventbus-01) 与 H-EXCL-10。**排除·不施工（agent 相关，2026-12-27 总控指令，H-EXCL-10）**：B-06 / DEBT-PROTO-03（原挂起口径作废）、DEBT-R02B-01（agentworker）、`agent/`、`web/src/features/skills`、skills 族、memory 相关、`backend/capability/agentgateway`、agentworker 与一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办（仅可只读参照）。**待用户**：U-01 / U-02。**波 4 暂不开工**，清单待总控向用户确认后再发派。

**波 7（2026-12-27）原地勾销**：分类槽（A 23 组同名不同形分诊 + B 40 文件 seam 候选清点）+ 施工槽 1–5（task Order 选项 A、PlatformStorage 三→一、ReserveRequest 计费 seam 三包拆分、非排除面 seam 注释清零、前端 Admin*View 派生）已收口（提交 `4c57256da` → `e1c246a3f`）；需用户拍板 9 项与待裁项见 `admin-rulings-2026-12-24.md` §1 X20–X23、`admin-handoff-2026-12-24.md` 波 7 收口回填。本文件未跟踪、不提交。
