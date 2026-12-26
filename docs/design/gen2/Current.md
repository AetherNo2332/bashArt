# Current.md · 当前状态热档（2026-12-25）

> **性质**：本文件是仓库「现在在哪、下一步做什么」的唯一热档（<10KB）。稳定判据在根 `AGENTS.md`；历史 / 已落地 / 口径出入 / 提交哈希在 `docs/design/gen2/Archive/` 与既有台账。**更新纪律**：每次收口由账本 owner 更新本文件一次（不写进 AGENTS.md）；只写活跃里程碑与在办项，完成的里程碑压成一行并指向台账。
> **读取基线**：2026-12-25 14:31，HEAD `b7c5ff5bf`。行号与提交以实读为准；提交哈希只作证据指针。
> **状态词**（沿用 `admin-rulings-2026-12-24.md` 词表）：`已裁定` / `已落盘·已提交` / `施工中（面控）` / `移交 channel 专项` / `待用户` / `待裁定` / `排除不碰`。

---

## 里程碑 1（活跃）· 管理员面 · 阶段一 波次 2 收口

**目标**：管理员面后端波次 1 已落盘，前端波次 2（七面控）与 account 面收口，channel 侧移交项由 channel 专项并行落地；总体裁定与移交明细见两张账本，本文件不复制表格。

| 项 | 状态 | 证据 / 指针 |
| --- | --- | --- |
| 后端波次 1（13 包 + 迁移 `00082`–`00088` + assembly 接线 + `G5-AUDIT-VOCAB`） | 已落盘·已提交 | `admin-handoff-2026-12-24.md` H-INTEG-01/04/05/06；提交 `5f8a87513`、`04b9fd019`、`e5b435e7b` |
| 前端波次 2（七面控：框架 / 用户与分组 / 交易 / 营销 / 日志与反馈 / 站点设置 / 公告与资源） | 施工中（面控）→ 首批与主体已提交 | 首批 `10f404738`；主体 `00c4c8132`（12-24 23:25，`feat(admin): wave2 frontend`） |
| account 面（H-ACCOUNT-01 前端入口 / 02 `feedbacks-pane` 清理 / 03 营销用户侧入口） | 施工中（account 面控） | handoff §H-ACCOUNT |
| 守卫与声明面（H-INTEG-02：`G5-PS-WIRED-PORT` / `G5-PROJECTION-WIRE`(advisory) / 前端 G45 / G46 / G26b；`G5-PS-KEY-SOURCE` 已扩至 `cmd/**` 与 policysettings 自身） | 进行中（专项集成 agent） | 提交 `2c088cce4`、`10f404738`；handoff H-INTEG-02 |
| 声明三件套 `DEBT-ADMIN-DECL-01`（五组：audit 词表 / 公告枚举长度 / 存储驱动枚举 / 策略三段 / 营销策略键） | 挂中期债（前端消费方落地后统一补生成链） | handoff H-INTEG-03、H-EXCL-07；`declaration-ledger.md` §2 |
| channel 专项（H-CHANNEL-01..19：api-logs 恢复 / 读投影 / 概览 O1–O9 / 三件套常量 / 迁移 `00086`） | 已部分落地（按提交）：logicalmodel U9–U13、P8、A7 与 `00086` 已提交；其余仍归 channel 专项 | 提交 `6ceec1961`、`8d77ec66f`、`5f803733c`、`cf01f8218`、`d2f1439f7`、`63efe5032`；**handoff 对应状态行待账本 owner 销项回填**（状态漂移，以提交与代码为准） |
| gateway / feedback 收口（`DEBT-ADMIN-REQID-01` 已销；用户轴挂 `/feedback`；pg_live 断言更新） | 已关闭 | 提交 `8cf09baa3`、`2c5a8e00c`、`d2b23bac4`、`61809cc90`；handoff H-GATEWAY-01、H-ACCOUNT-01 路由家族 |

**下一步触发点**：account 面控与守卫声明面收口 → 账本 owner 一次回填 `admin-handoff-2026-12-24.md` / `docs/build/2026-12-24-admin-remaining-todo.md`；`H-INTEG-03` 等前端消费方齐备后再排生成链。

---

## 里程碑 2（活跃）· 守卫与质量观察（2026-12-25 优化台账 + 文档/测试纪律）

**目标**：把 12-25 优化粗台账的分诊结论落成可执行项，并给「大文件 / 文档体积 / 历史标记」加只报不拦的观察线；修正最脆弱的结构型断言。

| 项 | 状态 | 证据 / 指针 |
| --- | --- | --- |
| 优化粗台账分诊（20 条：真问题 0 / 部分成立 14 / 不成立 5 / 需裁定 1） | 已完成分诊，按 P1–P2 排期 | `opt-ledger-2026-12-25/README.md` 与四份 `triage-*.md` |
| OPT-I-04 路由授权（`G5-OBS-ROUTE-AUTH` 候选 → 硬判 `G5-ROUTE-AUTH` + 公共路由白名单） | 已落地 | 提交 `b7c5ff5bf`；`backend/scripts/arch/route-auth-public.txt`；`route-auth-triage-2026-12-25.md` |
| OPT-I-06 声明式路由表 + assembly 薄包装 | 需裁定（记账、未排施工） | `opt-ledger-2026-12-25/02-implicit-invariants-structural.md` |
| 文档体积 / 历史标记观察（AGENTS.md >20KB，或出现 40 位提交哈希 /「旧·病灶」→ observe） | 本轮落地（只报不拦，不改退出码；提交 `37223441c`） | 规则 id 见 `web/scripts/guard.mjs` 的 `ADVISORY_RULES` 与 arch 侧 `bigfile_advisory.go`（不在此抄清单） |
| 生产文件行数观察线（手写生产文件 >800 行 → observe，含路径与行数；生成物排除：`web/src/i18n/generated/**`、`*_gen.go`、`zz_generated*`、`generated/**`） | 本轮落地（只报不拦；提交 `37223441c`） | 已知超线对照：`web/src/app/adapters/admin-capability-ports.ts`(3568)、`backend/capability/assets/store/store.go`(2562)、`web/scripts/guard.mjs`(2543)、`assets/surface/http/handler.go`(1605)、`identity/module.go`(1589)、`drama/module.go`(1488)；生成物 `web/src/i18n/generated/registry.ts`(4548) 必须被排除 |
| AGENTS.md 压缩（133KB → 10–15KB）+ 历史迁 Archive + 新增本热档 + 验证纪律（外部 `_test` 包 / 私有状态注不变量 / 结构计数断言注「锁数据事实而非行为」） | 本轮落地（提交 `75cf6ad0e`） | `AGENTS.md` §10；`Archive/AGENTS-full-snapshot-2026-12-25.md`；`Archive/README.md` |
| `TestMaintenance_JobTableIsTheTwelveScheduledSweeps` 去数量化（按 job 名称集合与调度/幂等不变量）+ 漂移注释修正 + 同类结构断言清单 | 本轮落地（提交 `1f612078f`；清单见回报） | `backend/assembly/maintenance_jobs_test.go`、`maintenance_test.go`、`cmd/server/maintenance_wiring_test.go`、`billing/wallet/internal/logic_test.go` |
| 大文件问题定性 | 结论：大文件**本身不违规**（行数不是结构判据，只 observe）；判违规看是否一文件多轴 / 多职能（§2.1 / §7.10）。上述超线文件多属承担集成 / 声明 / 注册表职能，按「承担几条不变量、为什么不拆」在评审解释 | `AGENTS.md` §2.1、§7.10 |

---

## 在办 / 阻塞 / 待用户（跨里程碑）

| 编号 | 事项 | 归属 / 状态 | 指针 |
| --- | --- | --- | --- |
| H-USER-01 | PostgreSQL live 验证（feedback / 迁移 `00080`/`00081`/`00083`；`BASHART_TEST_PG_DSN` 未设置） | 待用户提供 DSN | handoff §H-USER；remaining-todo T2 |
| H-USER-02 | push 远端 + GitHub Actions `guards.yml` 首跑（`arch --decl` 取 node / bun） | 待用户执行或授权 | handoff §H-USER；remaining-todo T3 |
| OP-ADAPTER-01 | 适配器减薄 / 契约对齐批次（7.1–7.6 全 A + §8 预留判别完成；`resources.provider/bucket/public_url` 三列按建议延后冻结不删；§9 声明三件套七项已拍板（2026-12-25 用户确认，§9.10）；§10 延后项已转 handoff：H-CHANNEL-20~23 / H-EXCL-09 / H-ACCOUNT-04 / H-INTEG-07；已切换生成物链七包：audit（`902fc7716`/`c0ccad4a1`）、feedback（`13f4d45bf`/`e17445238`；查询投影收口 `aa5462189`）、mail（`d24dbb39e`/`902961113`；`sendTest` DTO 进真源 `868697b06`）、observability（`d8ae54115` 生成器补齐嵌入展平/命名基础类型/接口签名跟根；`41580951a` 生成物 7 接口 + 陈旧注册；`ea5b2c7a1` 前端转发 + status 窄投影；`b34ab778c` 文档回填）；第五包 announcements 已提交（`31caabdcf`/`f1ae84c5b`/`7208a751c`）：B1（`api/contract.go` 补 Query/Input tag + 新增 `MarkReadInput`/`MarkReadResult`/`CloseAnnouncementInput`/`ActiveBannerList`/`DeleteBannerResult` 进真源；handler 8 处直解直出、删 `parseOptionalWindow`；新增 `api/declgen_test.go`；生成物 18 接口；`declaration_stale.go` +1 条 `TestAnnouncementsContractsArtifactCurrent`；口径备注：横幅非法时间戳/空串改由 decode 返 400 `announcements.body`、`expected_revision: 0` 文案改为 required，状态码与 code 不变）、B2（`announcements/contracts.ts` 切生成物 `*Wire` 转发 + DTO 投影派生，保留 18 出口名与前端可空/必填口径；adapter/ports/index/test 零改动）；验收：`go test ./capability/announcements/... -count=1`、生成幂等、`bun test --isolate src/capabilities/announcements`、`bun run typecheck`、`node scripts/guard.mjs`、`go run ./scripts/arch --quiet` 全绿；第六包 providercatalog 契约冻结（A 裁决：`foundation/pricing.PriceTierSelector` 共享纯值 + `channeladmin/api` 别名 + `providercatalog/api` 强类型；parser 归一 selector、assembly 删 map 搬运；生成物 12 接口；`declaration_stale.go` +1 条；前端手写层未动，成本腿缺失/selector opaque/`source` 窄投影留待下一批前端重构）；第七包 logicalmodel 契约冻结（D1–D7 裁决落地，23 接口 + `api/declgen_test.go` + 陈旧注册；前端手写层未动，漂移登记下一批前端重构，见下注）；channel 归属三包只读盘点完成（建议顺序 providercatalog → logicalmodel → channeladmin；阻塞点：三处 `map[string]any` 强类型化执行、logicalmodel `ModelDefault`/channeladmin `CallLogFilter` 无 tag 归属、handler 匿名包装补 DTO、前端成本腿/UserGroup 四事实/成功率 null 口径漂移），待用户统一排期；billing/payment/affiliate 按 §7.2 A `int64` microcredits 纵向切片（billing 外域改动提交后再派）；storagequota 候补；identity/assets/task 暂缓） | 施工中（Step 2 逐包切换：五包已切换并提交（announcements `31caabdcf`/`f1ae84c5b`/`7208a751c`）；第六包 providercatalog 契约冻结已按 A 裁决落地（见下注）；第七包 logicalmodel 契约冻结已按 D1–D7 裁决落地（见下注）；channel 三包盘点完成待排期） | `adapter-contract-alignment-2026-12-25.md` §7–§10（§9.10 已拍板 / §9.1/§9.6/§9.8/§9.9 进度注；2026-12-26 补充：允许按性能/查询需要及数据结构化/模块解耦演进新增必要数据库列/索引——唯一 owner、域前缀迁移、SQLite/PG 双验证、含回填/回滚与契约/生成物同步；不恢复老表结构、不复活冻结/排除字段；领域模型明确时可前瞻设计结构化列，详见 §11.3）；`declaration-ledger.md` DEBT-DECL-HTTP-01；`admin-handoff-2026-12-24.md` |
| 工作区 | 存在外域在途未提交改动（`billing`、`channeladmin`、`providercatalog`、`task` 等，属其他在办施工面） | 无关任务**不得**提交 / 回退 / checkout 这些文件；提交只按显式路径带自己写域 | `git status --short` |

> **OP-ADAPTER-01 2026-12-26 状态刷新**：H-CHANNEL-20/21/22 已落地并提交（`ab848e55c` logicalmodel + `00092`、`963063b41` channeladmin、`3453fc265` providercatalog、`e154d5554` 前端契约、`d3b32ad89` assembly、`aec1a4ae4` web-admin）；契约声明试点状态：audit/feedback/mail/observability 已切换生成物链，announcements 第五包已提交（`31caabdcf`/`f1ae84c5b`/`7208a751c`）。channel 三包只读盘点与 H-CHANNEL-01..19 状态核对完成：已落地可销项 16 条（H-15 待集成复核）、部分落地 3 条（H-04 三件套/前端派生、H-12 前端四事实列、H-18 跨 owner 只读扩口）、状态不明 0。本轮实测验收：`go test ./capability/announcements/... -count=1`、`go test ./scripts/arch -count=1 -run 'TestDeclStale'`、`go run ./scripts/arch --quiet`（0 findings）、`bun test --isolate src/capabilities/announcements`（15 pass）、`bun run typecheck`（0 错）、`node scripts/guard.mjs`（通过）全绿。

> **OP-ADAPTER-01 providercatalog 契约冻结（2026-12-26，A 裁决已落地）**：用户裁定选 A（单一真源）且真源下沉 `foundation/pricing`，不让 providercatalog 反向 import channeladmin。A-1：新增 `backend/foundation/pricing/pricing.go`（`PriceTierSelector` 7 字段，6 个标量 `omitempty` + `Attributes map[string]json.RawMessage` → TS `Record<string, unknown>`；纯值词汇无 IO），`channeladmin/api.PriceTierSelector` 改为对 `pricing.PriceTierSelector` 的别名，`channeladmin/pricingtier` 的 `Normalize` 对 RawMessage attributes 做键排序 canonical JSON / 空值 nil 校验（select 子集比较仍按解析后的 JSON 值 deep-equal），`channeladmin/module.go` 拒绝空 key 与 nil/null attribute；store 编码兼容。A-2：`providercatalog/api` 的 `PriceTier.Selector` 与 `ChannelPriceTier.Selector` 改用共享类型；parser 在 `source/internal/selector.go` 归一外部目录扁平 selector（`resolution`/`video_seconds`/`provider_model_key`/`billing_mode`/`reference_video`/`reference_seconds` 大小写/别名、`attributes` 合并、未知顶层键收进 `attributes` 保持 JSON 值原样、`selector: null`→零值 wire 恒为 `{}`，宽容转换单一实现移入 parser）；`assembly/providercatalog_adapters.go` 删除 `priceTierSelectorFromMap` 别名/未知键搬运，两边同类型直接赋值；新增 `api/declgen_test.go`（`TestProviderCatalogContractsArtifactCurrent` + 映射形状测试）与生成物 `web/src/capabilities/providercatalog/generated/contracts.ts`（12 接口：`Tag`/`KeyGuide`/`PriceTierSelector`/`PriceTier`/`Model`/`Provider`/`CatalogView`/`VerifyRequest`/`VerifyResult`/`InstallModel`/`InstallRequest`/`InstallResult`；`InstallModel.markup_percent` 生成 `number | null`）；`declaration_stale.go` +1 条 `TestProviderCatalogContractsArtifactCurrent`。前端 `web/src/capabilities/providercatalog/**`、`admin-capability-ports.ts`、`adapters.test.ts`、`features/admin/**` 本批未动（`cost_cache_write_microcredits` 成本腿缺失、selector opaque/可空口径、`providercatalog/api.CatalogView.Source` 生成 `source: string` 窄投影登记下一批前端重构）。验收：`go test ./foundation/pricing/... ./capability/channeladmin/... -count=1`、`go test ./capability/providercatalog/... -count=1`、`go test ./assembly -run 'BillingCost|ProviderCatalog' -count=1`、生成幂等、`go test ./scripts/arch -run TestDeclStale -count=1`、`go run ./scripts/arch --quiet`（0 findings）全绿。

> **OP-ADAPTER-01 providercatalog 前端 B2 跟随（2026-12-26）**：能力包 `contracts.ts` 切生成物 `*Wire` 转发并导出 `PriceTierSelectorWire` / `ProviderCatalogVerifyRequestDTO` 等；admin 投影跟随：`selector` 改非空 typed `PriceTierSelectorWire`（不再 `?? null` / 宽化 `Record<string, unknown> | null`），补齐 `cost_cache_write_microcredits` 成本腿，`source` 沿用既有窄联合；`tierSpecLabel` 改 typed selector 展示（6 已知键固定序 + `attributes` 泛化序列化，跳过空串 / `*` / null / undefined）。验收：`bun run typecheck`（0 错）、`bun test --isolate src/capabilities/providercatalog`、`bun test --isolate src/app/adapters/adapters.test.ts`、`bun test --isolate src/features/admin/model/provider-catalog-pricing.test.ts`、`node scripts/guard.mjs` 全绿；本批提交哈希回填于本注或由后续补充。

> **OP-ADAPTER-01 logicalmodel 契约冻结（2026-12-26，D1–D7 裁决已落地）**：D1 `SimulationIntent.Input` → `map[string]int`（TS `Record<string, number>`）；D2/D3 `ModelDefault` 8 字段留内部 seam、不进生成物，`Defaults` 接口改返回 `ModelDefaultRow` / `ModelDefaultResolve`；D4 `ActionStatusResult{status}` 共享 DTO；D5 `UserModelDefaultInput` 删 `scope`（admin 侧 `AdminModelDefaultInput` 保留）；D6 `GroupPolicy` / `GroupRules` 留内部 seam、不进生成物；D7 `FrontendModelDetail{model, revision?, routes?}`（`price_skus` 不进 wire）。handler 4 个匿名请求 + 3 个响应包装直解直出；生成物 `web/src/capabilities/logicalmodel/generated/contracts.ts` 23 接口 + 新建 `api/declgen_test.go`（`TestLogicalmodelContractsArtifactCurrent` + 映射形状测试）+ `declaration_stale.go` +1 条注册。前端手写层未动；前端漂移登记下一批前端重构：`UserGroupWire` 4 事实、`model_overrides` 可选性、routes/revision 归一化、`price_skus` 预留注释。验收：`go test ./capability/logicalmodel/... -count=1`、`go test ./assembly -run 'TestSlice2A_ContractSuites|TestModelDefaultsHTTPRoundTrip|TestLogicalModelChannelAccess_WiringPreservesRouting|TestSlice2A_EndToEndWiringWithSlice1' -count=1`、`go test ./scripts/arch -run TestDeclStale -count=1`、生成物幂等（`UPDATE_LOGICALMODEL_CONTRACTS=1` 回写后 SHA256 不变 `D28618964AC3D78C6FAC965C7375BC3677764537EBC73C635904C19C3D47898D`，不带 env 复跑通过）、`go run ./scripts/arch --quiet`（0 findings）全绿；本批提交哈希回填于本注或由后续补充。

> **OP-ADAPTER-01 K2 D1–D5 裁决与后台缺口矩阵（2026-12-26）**：用户已裁定 channeladmin 契约冻结五条——D1 `CallLogFilter` 改名 `CallLogQuery`（11 字段 snake_case 全 `omitempty`，handler 解析结果类型 `api.CallLogQuery`）；D2 媒体为二进制流、`CallLogMedia`/`Data []byte` 退出生成器闭包、metadata seam 不补 tag 不生成 TS、handler nil 走 `ErrOutboundUnavailable`；D3 新增 `foundation/httpx.StatusResult{status}` 唯一真源，channeladmin 5 处改 `OperationStatusResult` 别名、logicalmodel `ActionStatusResult` 改别名且生成名不变；D4 `ChannelModelRow` 补 5 字段（版本/币种/catalog/ref），新增 `ChannelModelWrite` 仅可编辑字段，版本由服务端只读并按新建初始化 / 相关字段实际变化才自增，`price_currency` 空值默认 `credits`；D5 `CallLogOperation` 命名 string + 常量块（`create/poll/agent/text`），`tsdeclgen` 补命名 string 完整常量块 → 字面量联合 + 常量值数组规则，前端日志筛选派生、删自由文本，完成 H-CHANNEL-04 三件套。**L-CHANNEL-BACKEND 后端已完成**：channeladmin 12 包测试绿、logicalmodel / tsdeclgen 19 测试 / `TestDeclStale` / `arch --quiet`（0 findings）/ `arch --decl`（53 pass）/ `go build ./...` / `assembly` 全绿；生成物 `web/src/capabilities/channeladmin/generated/contracts.ts` 47 接口 + `CallLogOperation` 联合 + `CALL_LOG_OPERATIONS`，SHA256 `4A9E5D5E53CE9ED768424CC8DEEAF78182D4D8E9F5E1C359CC2EC096A08D974A`；logicalmodel 生成物字节不变（SHA256 `D28618964AC3D78C6FAC965C7375BC3677764537EBC73C635904C19C3D47898D`）；`declaration_stale.go` +1 条 `TestChannelAdminContractsArtifactCurrent`。枚举规则按显式注释门 `// tsdeclgen:enum` 启用（保住存量 observability `Status` 产物字节不变；无条件自动识别需另立小项并同批评估 observability）。前端跟随待集成提交后串行。7 个窄口径只读核对已完成，矩阵与已裁定/待后续清单落 `adapter-contract-alignment-2026-12-25.md` §11（不新建 md）：渠道模型目录（报价/公共目录待裁决、H-CHANNEL-18 跨 owner 概览只读端口后续）、支付计费返佣（D-1 复核、D-2/D-3/D-4/D-5/D-7、商品营销字段、全局倍率、int64 切片）、用户分组登录（存储子页签、登录详情、references/DELETE、筛选控件、UserGroup 四事实/`model_overrides` 前端漂移）、邮件反馈公告外观（模板 HTML/用途词表/消费日报、H-ACCOUNT-04、公告图片投递）、存储资产 OSS（H-CHANNEL-23 冻结 + S-01..S-08 环境项）、运维日志诊断（R1/R2 关闭、diagnostics 待立项、跨 owner 概览后续）、排除面确认；已裁定项不再重开，移交状态只在 handoff 更新。H-INTEG-07 同步完成：13 个 policy 相关文件遗留 `runtime_policy` 注释清零并销项（守卫侧未动），相关 policy 包测试与 `arch --quiet`（0 findings）绿。**L-FRONTEND-FOLLOW 已完成**（20 文件）：channeladmin 手写 contracts 切生成物 `*Wire` 转发（`CallLogOperation`/`CALL_LOG_OPERATIONS` 导出；成本 5 腿 + `cost_configured` 投影；`success_rate` 改 `number | null`；`ChannelModelWrite` 去版本写；`logs-pane` 操作筛选改 `Select` 并由 `CALL_LOG_OPERATIONS` 派生、删自由文本与手写清单）；logicalmodel 手写层对齐生成物（`UserGroupWire` 四事实 + `model_overrides?` 可选；`groupToRow` 带出四事实并删旧 currency 二选一推导；`price_skus` 公共投影预留 `[]` 并注「老站定价展示缺口若立项再升 wire 并标 owner/里程碑」）；验收：`bun run typecheck` 0 错、`bun run i18n:check` 通过、`bun test --isolate src/capabilities/channeladmin` 26 pass、`src/capabilities/logicalmodel` 38 pass、`adapters.test.ts` 40 pass、`admin-capability-ports.test.ts` 79 pass、`src/features/admin/model` 359 pass、`src/features/admin/ui` 180 pass、`node scripts/guard.mjs` 通过（1251 文件，无新增硬判）、`bun test --isolate scripts/guard.test.ts` 53 pass。

**排除面（不碰）**：`agent` / `skills` 族（外部协作者）；`workbench` / `drama` / `ecommerce`（暂缓，待产品形态重设计）；`ark-private-assets`（单独立项）；六个不迁项（plugins / pose-library / prompt-templates / system-update / LibTV / inspirations）；`model` / `logicalmodel` / `channel` / `provider-catalog` / `model-defaults` 整块（channel 专项，除已移交我方前端切片）。见 `admin-rulings-2026-12-24.md` §0 / §3、`admin-handoff-2026-12-24.md` §H-EXCL。

---

## 账本与热档指针（状态只在单一总账更新）

| 载体 | 管什么 |
| --- | --- |
| `AGENTS.md` | 稳定判据摘要 + 指针（10–20KB，不写现状、不写规则 id 清单） |
| `docs/design/gen2/Current.md`（本文件） | 当前活跃里程碑、在办项、待用户项 |
| `docs/design/gen2/Archive/` | 历史存档（压缩前 AGENTS.md 全文、退役平台两篇）；只读参照 |
| `docs/design/gen2/admin-rulings-2026-12-24.md` | 管理员面阶段一总裁定表 + `DEBT-ADMIN-*` 债务表（§7） |
| `docs/design/gen2/admin-handoff-2026-12-24.md` | 管理员面移交专项唯一清单（H-CHANNEL / H-ACCOUNT / H-GATEWAY / H-USER / H-EXCL / H-INTEG） |
| `docs/build/2026-12-24-admin-remaining-todo.md` | 管理员面剩余待办 / 裁定项 / 排除面 |
| `docs/design/gen2/open-decisions-2026-12-23.md` | 跨域未决项唯一清单 |
| `docs/design/gen2/technical-debt-ledger.md` / `declaration-ledger.md` | canvas 域内债务 / 跨端清单三件套台账 |
| `docs/design/gen2/opt-ledger-2026-12-25/README.md` | 优化粗台账与分诊结论 |