# 跨端清单台账（declaration ledger）

## 0. 为什么有这份文件

canvas 节点字段表曾经有两份：后端 `modules/canvas/node` 的 `declarations`，前端
`web/src/features/canvas/model/field-declarations.ts`。两份清单之间没有编译器，漂移只表现为
"前端能存、后端拒写"，而且每加一个节点类型要改两处、没有任何守卫比对（`13-canvas-gap-vs-gen2.md` B3）。

这不是一次手误，而是**清单类事实没有准入规则**。本文件做两件事：给跨端清单定一条准入门槛，
并把当前所有跨端清单登记在一处，谁欠着、欠到什么时候，一眼能看到。

## 1. 三件套准入（缺一即债）

任何"要在两个语言 / 两个包里同时出现"的清单，必须同时具备：

1. **唯一真源**：一个代码位置，其余全是派生；真源之外不允许出现 `path:`、key 列表、枚举字面量。
2. **生成命令**：可重复、字节稳定（类型排序 + 字段声明序 + 忽略环境与时间）。
3. **陈旧检查 + 禁手写守卫**：生成物与真源不一致即红；再加一条机械判据，能识别"有人又手写了一份"。

缺任一条，就必须登记到 §2 的台账，写清退出条件；**"以后上 codegen"不是合法登记理由**
（`AGENTS.md §10`：以后会重构不是债务条目）。

## 2. 台账

| 清单 | 唯一真源 | 生成物 | 陈旧检查 | 禁手写守卫 | 状态 |
| --- | --- | --- | --- | --- | --- |
| 节点字段声明 + 容器归属 | `modules/canvas/node`（`declarations` / `containerTypes`） | `web/src/features/canvas/model/generated/node-declarations.json` | `node/declgen_test.go` 的 `TestDeclarationArtifactCurrent`（逐字节） | `guard.mjs` 的 `declaration-mirror`（禁 `path:` 字面量 + 必须 import 生成物） | **已收敛 2026-12-15** |
| 字段控件形状（`Control`） | 同上，`Field.Control` 与 `Kind` 并列 | 同生成物 v2（每条字段带 `control`） | 同上 | 同上 + 后端声明加载期相容性校验（`TestControlCompatibility`） | **已收敛 2026-12-15（v2）** |
| 字段标签文案 key | 约定 `canvas.field.<扁平 key>`，从声明派生 | `features/canvas/messages/*.ts` + `src/i18n/generated/**` | `bun run i18n:gen`：声明字段缺标签 key 即红 | `guard.mjs`：禁 `canvas.nodePanel.field.*` 这类 key→文案映射表 | **已收敛 2026-12-15** |
| 面板分区与可编辑性 | 声明 `Domain` × `Control` × `Writers` | 不生成（派生函数） | `model/panel-fields.test.ts` | `guard.mjs`：禁 `key === '<声明字段名>'` 这类按字段名分派 | **已收敛 2026-12-15**（`model/panel-fields.ts` 唯一口径） |
| `ratio` / 槽位 kind 等静态枚举 | 节点声明表的 `Values` | 随字段声明进入同一生成物 | 同上 | 同上 | **已收敛**（随字段表） |
| **参考/关联字段约束声明**（`Field.Ref *RefSpec` + 类型级 `offers`） | `modules/canvas/node`（`Field.Ref`：`references` 槽位约束 / `scopeId` 容器归属；`offers`：节点类型可提供的槽位 Kind） | 同生成物升 **v3**：字段带 `ref` 块（`kind/accept/sources/roles/max/containerTarget`）+ 类型带 `offers` | `node/declgen_test.go` 的 `TestDeclarationArtifactCurrent`（逐字节） | `guard.mjs` `declaration-mirror` 扩展：禁手写接受关系表 / 禁 `type === '<节点类型>'` 字面量分派 | **【已裁决】2026-12-17，随槽位字段同批施工**（见 `canvas-reference-constraint-module-2026-12-17.md`） |
| **节点类型是否承载生成提交**（生成能力名 image / video / audio） | `modules/canvas/node` 的**字段声明事实**：该类型是否声明了模型选择字段（`optionsFrom=modelCatalog`）——**不是** `offers`（`offers` 只答「本类型作为引用源能提供什么槽位 Kind」，见上条） | 不新增生成物：随既有字段声明进同一生成物（`optionsFrom` 已在其中）；前端 `model-capability.ts` 的 `nodeTypeUsesModel` 与后端 `node.CapabilityOf` 读**同一事实**，两端不各立一份 | 同上（`node/declgen_test.go` 的 `TestDeclarationArtifactCurrent` 逐字节；声明面未改 ⇒ 生成物字节一致） | 同 `guard.mjs` `declaration-mirror`（禁按节点类型字面量分派，`guard.mjs:1874`）；提交侧与前端均禁手写 kind 白名单 / 类型映射表 | **已收敛 2026-12-23**（提交 `6af9d0668`，DEBT-CANVAS-AX-04 结项） |
| 前端节点类型联合（`KnownNodeType` / `KNOWN_TYPES`） | 生成物 `types[].type`（`modules/canvas/node` 声明表） | 生成 `node-declarations.json` + TS mirror `web/src/features/canvas/model/generated/node-types.ts`（`DECLARED_NODE_TYPES` const 元组 + `DeclaredNodeType` 字面量联合；`modules/canvas/node/declgen_test.go` 同批产两生成物，`UPDATE_NODE_DECLARATIONS=1` 写回门控） | `node/declgen_test.go` 的 `TestDeclarationArtifactCurrent`（双生成物逐字节）+ `web/src/features/canvas/model/node-type-vocabulary.test.ts`（派生集合 == 生成物 `types[].type` 名称集合 + `@ts-expect-error 'hologram'`） | 无（const 元组在 `type` 位置非 `string`，穷尽检查由 `theme.ts` `Record<KnownNodeType, string>` 恢复） | **已收敛（2026-12-27 波 4 槽 3 WO-S3-B-01，`aa04d6aba`）**：TS mirror 落盘（SHA256 `08DF47823AEC420DB22B95F73AA0AF5E7B753DCCA438C3DE53665B1A9B54156A`，245 字节，7 字面量），`types.ts` `KnownNodeType = (typeof DECLARED_NODE_TYPES)[number]`，`theme.ts` 恢复穷尽映射（`FALLBACK_TONE` 保留理由：`NodeType` 含业务语义 `unknown`）；`.gitattributes` 扩 `/web/src/features/**/generated/** text eol=lf`；H-FOLLOW-21 已收口 |
| 节点 UI 描述（图标 / 默认尺寸 / `createFields` / `acceptsSlotKinds`） | 前端 `model/registry.ts` | 不生成 | `field-declarations.test.ts`：`createFields` ⊆ `user` 可写、creatable ⊆ 生成物 | 无 | **允许单份（仅纯 UI 策略）**：这是 UI 策略，不是领域合同；但必须被测试绑在生成物上。**2026-12-17 裁决：`acceptsSlotKinds` 中的槽位接受关系属领域合同，收回声明表 / 生成物 v3 的 `ref` 块，registry 只留图标/尺寸/比例锁/`createFields`/`editableContent`，随约束模块同批收敛**（见 `canvas-reference-constraint-module-2026-12-17.md` §6） |
| i18n key | `features/*/messages/<locale>.ts` | `src/i18n/generated/**` | `i18n:check` | 裸 key / 模块级 `translate()` 守卫 | 已收敛（既有机制） |
| Agent 工具目录 | `tools` / `skills` 能力包 | catalog 制品 | 契约测试 | 域内第二份工具清单 | 未建（能力包未到） |
| 订阅事件 / 帧格式 | `capability/eventbus` + `foundation/sseframe` | 无 | 未建 | 手搓 SSE 帧守卫 | **欠（DEBT-EVENTBUS-01，2026-12-18 PR #24）**：阶段 1 仅落地进程内唤醒总线（`Topic string` + `Payload []byte`，无 `OwnerScope`/`Sequence`/`Cursor`/持久化/`api/contracttest/`、无跨实例 Redis fanout）；多实例前需补齐背板与契约测试 |
| Agent Worker v1 跨端清单（R02b） | `contracts/agentworker/v1/`（Go/TS 各自已收口单源） | 仅 `cases.json` 向量 | 缺 manifest codegen 陈旧检查 | 无 | **欠（DEBT-R02B-01，见 `2026-12-18-r02b-consolidation-ruling.md` §6）**：升级 v2 或新增第 3 个业务域 scope 前补齐三件套 |
| **协议能力规格声明**（ratios/resolutions/voices/Control/Kind…） | `capability/protocol/manifests/*.json`（首批 4 协议；值域唯一真源） | `manifests/generated.go` 的 `Documents()` 函数内字面量（`gen` 确定性生成，无包级 var 过 G4） | `generated_test.go` 逐字节比对磁盘 json 与 `Documents()` | 前端不固化值域——运行时随 `/admin/protocols` 下发；前端 `protocol === '<字面量>'` / key→控件映射表由 `guard.mjs` 禁 | **已收敛 2026-12-21**（首批 4 协议）；待补 9 个见 DEBT-PROTO-02，L3 消费侧见 DEBT-PROTO-03（`model-protocol-alignment-2026-12-21.md` §8）；**2026-12-21 裁决**：newapi 全 profile 建模（扩 schema 支持 body DSL + 多候选响应 fallback），见 `debt-rulings-2026-12-21.md` §1 |
| **支付渠道清单**（channel id / label / icon / 能力与限额声明） | `backend/capability/payment/manifests/*.json` | `backend/capability/payment/manifests/generated.go`（`gen` 确定性生成，包内 `documents()` 由 `manifests.go:17` 的 `Documents()` 转出；无包级 var 过 G4） | `backend/capability/payment/manifests/generated_test.go:20` `TestGeneratedDocumentsMatchDiskDeclarations` 逐字节比对磁盘 json 与生成函数 | 生成物必须带 `// Code generated … DO NOT EDIT.` 标记（`backend/scripts/arch/g5_subpackage_props.go:218`）；前端不镜像该清单（渠道运行时经 `/admin` 下发） | **已收敛，但台账此前漏登记（2026-12-22 补）**；欠账见 §8.2（陈旧检查**已存在**，缺的是**在仓执行者**） |
| **drama 限额表**（各域限额常量：章节数 / 字数 / 并发 / 提示词上限 等 21 项） | `backend/modules/drama/api/contract.go` 里带 `Limits fixed by the Drama plan` 标记的 const 块（**由文档注释标记圈定，不按常量名硬选**） | `web/src/features/drama/model/generated/drama-limits.json` | `backend/modules/drama/api/declgen_test.go` 的 `TestDramaLimitsArtifactCurrent`（逐字节） | `web/scripts/guard.mjs` 的 `handwritten-limit-mirror`（键名运行时从生成物派生，守卫里不写死键名 / 数值） | **已收敛 2026-12-23**（生成器 `1bce84fc4` / 前端归位改读生成物 `6568f5444` / 禁手写守卫 `8086195f5`） |
| **Agent Loop Provider 语义契约（`agentloop/v1`）** | `contracts/agentloop/v1/loop.schema.json`（严格封闭字段；向量 `contracts/agentloop/v1/cases.json`） | `agent/src/loop/contract/generated.ts`（schema 常量 + 封闭枚举 + TS 类型） | `agent/scripts/gen-agentloop-contract.mjs --check` / `npm run contracts:check`（逐字节）；`agent/test/agentloop-contract.test.ts` | `agent/test/agentloop-boundary.test.ts`（禁 `src/loop/**` 外手写 DTO / 封闭枚举）；生成物带 `Code generated … DO NOT EDIT.` | **已收敛 2026-12-24（TS）；Rust 类型生成欠账 DEBT-AGENTLOOP-RUST-01**（Phase 2 前补齐，见 §8.4） |
| **Agent 管理面 / Session SSE 契约** | `agent/src/management/dto.ts`（TS/Node 侧真源，非 Go `backend/`） | 不经 Go `tsdeclgen` 生成；前端 `web/src/capabilities/agent/contracts.ts` 与 `agent/` 同语言边界对齐 | `agent/test/management-*.test.ts` + `web/src/capabilities/agent/adapter.test.ts` | 沿用现有 `guard.mjs` | **登记豁免（2026-12-29 裁决 1A）**：协议真源位于 TS 侧 `agent/` 而非 Go `backend/`，不纳入 Go `tsdeclgen` 链；后续若引入跨语言消费端再补 schema 生成 |
| **Skills 能力包跨端 HTTP 契约** | `backend/capability/skills/api/contract.go` | 未生成（当前前端 `web/src/capabilities/skills/contracts.ts` 手写镜像） | 未建（先靠 `web/src/capabilities/skills/adapter.test.ts` 与 `capability/skills/surface/http/handler_test.go` 双侧回归） | G50 advisory | **挂中期债（DEBT-SKILLS-DECL-01，2026-12-29 裁决 1A）**：不在 PR #67 扩大改动面；后续独立波次补齐 `tsdeclgen` 三件套（真源 → `web/src/capabilities/skills/generated/contracts.ts` → `declaration_stale.go` 陈旧检查） |
| **域内自有枚举标签表**（任务状态 / 素材类型 / 短剧阶段等的 key→文案映射） | 各域 `model/labels.ts`（**该域唯一 owner**） | 不生成（域内私有形状，非跨语言合同） | 域内单测 + 形状一致性评审 | 「同一份 key 不得在 `ui/` / `hooks/` / `api/` 各留一份」；`ui/` 不得成为第二个 `model/` | **允许单份**（域内策略表），但 owner 唯一；口径与「跨端声明镜像」的区分见 §8.1 |
| **管理员设置目录与能力包策略键**（`GET /admin/settings/catalog` 的 `key/kind/default/owner` + 各能力包策略 DTO/字段） | 后端各能力包 `capability/<pkg>/api/policy.go` 的 `Key*` 常量与 `capability/<pkg>/policy` 子包（默认值/归一化/范围校验唯一真源）；`policysettings` 只持构造期 `KeySpec{Key,Kind,Owner}` 目录、不持业务 DTO；前端字段元数据按 OD-13 裁定 4 放 `web/src/capabilities/<pkg>/**` | 不生成：前端不镜像 key 列表，运行时读 `GET /admin/settings/catalog`（`backend/capability/policysettings/surface/http/handler.go`）；策略页走各包 `PolicyAdminPort`，不生成 DTO/表单 | **未建**：无 `gen --check`，目录与策略键一致性只靠静态守卫（`G5-PS-KEY-SOURCE`，`backend/scripts/arch/g5_policysettings.go:243`） | `G5-PS-KEY-SOURCE`（`assembly/**` 的 `KeySpec` 键必须解析为唯一 `Key*` / `SettingKey*` 常量）；前端 `G43`（注册表完整性）/`G44`（策略入口冻结，禁 `mapperFor` 回填硬编码 key→形状） | **欠（DEBT-DECL-01 同因，2026-12-23 登记）**：无双端陈旧检查、无在仓执行者；现状靠静态守卫 + 人工窄跑（`go test ./assembly/...`、`bun run verify`）；退出条件同 DEBT-DECL-01（在仓流水线实际执行目录/策略键测试与前端守卫自测） |
| **审计词表**（target_type / action / result；result 仅 `success`/`failure`） | `backend/foundation/audit` 常量块（`capability/audit/api` 别名导出；写线一律引用常量，禁裸字面量） | 未生成 | 未建（先靠 `G5-AUDIT-VOCAB` hard 守卫 + 窄测固定集合） | `G5-AUDIT-VOCAB`（已落地，提交 `e5b435e7b`） | **挂中期债（DEBT-ADMIN-DECL-01；Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；后端词表常量已随波次 1 提交（`foundation/audit` + `audit/api` 别名）；前端镜像 + 生成命令 + 陈旧检查未建。**退出条件**：三件套（真源 → 字节稳定生成 → 陈旧检查 + 禁手写守卫）齐备；或按既有口径以 hard 守卫 + 集合绑定测试固定并在本表登记退出理由；退出条件同 DEBT-DECL-01 |
| **公告 / Banner 词表与长度上限**（level / notice_type / status 白名单；banner 字号 10–20、字重 {400,500,600,700}、字体 {sans,serif,mono}、颜色 hex、runs ≤60、链接 ≤500 runes；标题 ≤120 / 正文 ≤4000 / 配图 ID ≤64 runes） | `backend/capability/announcements/api/contract.go` 常量块 | 未生成（前端镜像常量） | 未建（先靠前端 contract 测试绑后端常量集合） | 未建 | **挂中期债（DEBT-ADMIN-DECL-01；Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；后端枚举 / 长度常量已随波次 1 提交（N2/N4）；前端镜像 + 生成命令 + 陈旧检查未建。**退出条件**：三件套齐备，或前端 contract 集合绑定测试 + 禁手写守卫固定后登记退出 |
| **存储驱动 / CDN 鉴权枚举**（driver、cdn_auth_mode、s3_preset） | `backend/capability/policysettings/api/contract.go` 三个带 `// tsdeclgen:vocab: <key>` 文档标记的 const 块（`Driver*` / `CDNAuth*` / `Preset*`；常量名/值/裸未类型化形态不变；`cmd/server/infra` builder 引用常量、禁字面量） | `web/src/capabilities/policysettings/generated/vocab.ts`（3 个 `as const` 常量元组 13 字面量：`platformStorageDrivers` 6=local/aliyun/tencent/qiniu/volcengine/s3、`cdnAuthModes` 2=public/qiniu、`s3Presets` 5=aws/r2/b2/rustfs/custom；SHA256 `9E645AF9C2477E965DE62F743B8576DF9C5E47BDD9A1B43BA4B630FCD409A519`；`UPDATE_POLICYSETTINGS_VOCAB=1` 写回门控，连跑两次幂等；方案 Option B 包内字节稳定生成物，先例 `modules/drama/api/declgen_test.go`；Option A 被 `G5-PS-API-FREEZE` 与 assembly 排除域站点阻塞） | `backend/capability/policysettings/api/declgen_test.go` 的 `TestPolicysettingsVocabArtifactCurrent`（逐字节；AST 解析标记块取字符串字面量，非字符串/空值/重复值 fail-closed）；`declaration_stale.go:82` 第 25 条登记（`policysettings storage vocab`）；`TestStorageEnumMirrorsInfraLiterals` 保留 | 未建（本波不新增硬判；guard advisory 建议登记后续） | **已收敛·第 1 批组 ③（2026-12-27 波 4 槽 3 WO-S3-C-01，`1e97933ef`）**：`web/src/capabilities/policysettings/contracts.ts` 的 `PLATFORM_STORAGE_DRIVERS` / `CDN_AUTH_MODES` / `S3_PRESETS` 改从 `./generated/vocab` 引用（导出名保留、无第二份字面量）。**组 ③ 残余缺口**：G1 排除域第二份清单未收口（`features/admin/model/storage-validation.ts:14,39`、`features/admin/ui/platform-storage-pane.tsx:17-34`、`features/account/ui/controls/oss-config-card.tsx:23-28`）；G2 `DRAWING_ENGINES` 真源在 `policysettings/policy/policy.go:20-21` 未纳入生成物（`contracts.ts:198` 存量手写）；G3 探针词表无消费未进生成物。**未覆盖组**：① audit（排除面）、② 公告枚举（前端镜像在 admin 排除域）、④ 策略三段（admin 排除域）、⑤ 营销键（别槽 WIP）留后续批次。**波 5 槽 5a（`4a4d0b41e`，A3-05 组③残余 G2 已落）**：`policy/policy.go` Engine const 块注释加 `// tsdeclgen:vocab: drawingEngines`；`api/declgen_test.go` `loadVocabSources` 增扫 `../policy`、`vocabGroups` 加 `{marker:"tsdeclgen:vocab: drawingEngines", key:"drawingEngines"}`；生成物 `web/src/capabilities/policysettings/generated/vocab.ts` 第 4 组 `drawingEngines = ['tldraw','excalidraw'] as const`（门控写回两次哈希一致，SHA256 `9E645AF9…A519` → `93D343B131518CF753815A8CCEEC1D0BD966525779ADE75266A2A97B3905F819`）；`contracts.ts` `DRAWING_ENGINES = drawingEngines`、`DrawingEngine = (typeof drawingEngines)[number]`；`declaration_stale.go` 无需新增行（复用第 25 条 `TestPolicysettingsVocabArtifactCurrent`，登记仍 25 条）。G1/G3 残余只登记不施工：G1 手写第二份清单（`features/admin/model/storage-validation.ts:14,39`、`features/admin/ui/platform-storage-pane.tsx:17-36`、`features/account/ui/controls/oss-config-card.tsx:15-29`，另 `features/admin/model/configs/registry.ts:108-109` 引擎选项手写清单；引擎同族残余 `features/canvas/model/ports.ts:95` `CanvasDrawingEngine = 'excalidraw' \| 'tldraw'`、`app/providers/canvas-session.tsx:101` 兜底字面量）；G3 探针三 token（`api/contract.go:225-229` StorageProbeOK/StorageProbeReadBackMismatch/StorageProbeSkipped）不进生成物、后端保留、与 `assets/api/adminresources.go:95-103` 词表重复，归属/收敛方向待裁决（跨域 import 受 R2/R3 约束） |
| **策略三段一致性**（Appearance / FeatureAvailability / InterceptionSetting 后端 DTO ↔ 前端 `capabilities/policysettings` policy ↔ registry 表单字段） | 后端 `capability/policysettings`（api DTO + policy 纯值 / 校验 / 默认值） | 未生成 | 未建（先靠后端契约测试 + 前端 `contracts.test`/`registry.test` 集合绑定） | 前端 `G46` 策略字段一致性（已登记 advisory，待波次 2 收口） | **挂中期债（DEBT-ADMIN-DECL-01；Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；后端 DTO / policy 纯值已随波次 1 提交（B1）；前端镜像 + 生成命令 + 陈旧检查留中期；`G46` 待收口。**退出条件**：三段集合绑定测试进仓执行，三件套齐备后退出 |
| **营销策略键 / 奖励配置**（`affiliate.signup_bonus` / `affiliate.checkin_bonus`；营销域 = `capability/affiliate` 含 `profile/` 与 `bonus/` 子包） | 后端 `capability/affiliate/api/policy.go` 常量 + `policy` 子包（默认值 / 校验唯一真源）；`policysettings` 只持 `KeySpec{Key,Kind,Owner}`；前端读 catalog | 不生成 | 未建（先靠 `G5-PS-KEY-SOURCE` + 窄测） | 同策略三段行 | **挂中期债（DEBT-ADMIN-DECL-01；Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；后端策略键 / 奖励配置契约已随波次 1 提交；前端读 catalog，前端镜像 + 生成命令 + 陈旧检查未建。**退出条件**：策略键三段（api 常量 / policy 子包 / assembly KeySpec）一致性测试进仓执行，三件套齐备后退出 |
| 跨域 DTO | 各域 `api/dto.go` | 不生成（Go 单语言） | 编译器 | R3 守卫 | 天然收敛 |
| **跨端 HTTP DTO 契约**（后端 `capability/*/api`、`modules/*/api` 的 wire struct ↔ 前端 `web/src/capabilities/*/contracts.ts`） | 后端 `api` struct（显式 snake_case `json` tag 为 wire 形状唯一真源；请求 body / query 形状同纳入真源，响应包装由后端补接口 DTO） | `web/src/capabilities/<pkg>/generated/contracts.ts`；已切换并提交：audit `902fc7716`、feedback `13f4d45bf` / `e17445238`、mail `d24dbb39e` / `902961113`、observability `41580951a`；announcements `31caabdcf` / `f1ae84c5b` / `7208a751c`；providercatalog `e06ed8f93`（前端跟随 `593a841a9`）；logicalmodel `812557308`（23 接口，SHA256 `D28618964AC3D78C6FAC965C7375BC3677764537EBC73C635904C19C3D47898D`）；channeladmin（2026-12-26 K2 D1–D5，47 接口 + `CallLogOperation` 联合 + `CALL_LOG_OPERATIONS` 常量数组，SHA256 `4A9E5D5E53CE9ED768424CC8DEEAF78182D4D8E9F5E1C359CC2EC096A08D974A`）；payment `4b292a0c5`（9 接口，含 `ResultKind` 联合 + `RESULT_KIND_OPERATIONS` 常量数组，SHA256 `BBBD475A18D424A86B8179E34ACCBA374168D98957C8734BEA2DF14DDF7AED26`）→ **波 4 更新（`93857e714`）24 接口（15 个新 wire DTO + 既有渠道/设置面全量显式 snake_case tag，handler 直解直出），SHA256 `A63A936A8DF1A3652AB23342A2A032C4F44D80375FCE1D6CD47120498A200194`**；affiliate `57304372d`（14 接口，SHA256 `3BBA2FD61A05F3D7A430880D3D2F56680656BF0A4FB5782F4D1B97CA90F9D380`）；assets `3e6b07eb5`（38 接口，SHA256 `51470C572322AC9DCCA7027F3A8E432747D2A58E1FAC82039C7A3AE549D3A465`）→ **波 4 更新（`101c5b3ab`）39 接口（+`QuotaStatus`，`Reservation` 别名提供方后带 7 个 snake_case tag 回归），SHA256 `60AE3520CFD8FB6C855E56ABDBBB37FC0F9531FBFA6984EAD42D6BF8796D7CE9`**；billing `f59bed513`（21 接口，SHA256 `5717895255CD817D90559C390DA792EEEDCE8DFD937445E7E19659B516041876`）；波 2：identity `c134d6576`（14 接口）、task `3b36a41af`（26 接口）→ **波 4 更新（`2b5688bcc`）：`Principal` 别名 `foundation/identity.Principal`，`role/status/capabilities` 去可选，SHA256 `82D756841FF681949BFF8D0C39674AA7AA5F54889A2764D57BBCCD5EE954097E`（H-FOLLOW-14 seam 改 `json.RawMessage` 后字节未变）**；波 3：policysettings `44d07a02c`（8 接口，SHA256 `AE8688565EAB0271F91CEB5938897E909E28F81320A95567750F96E8C9AC3706`）、storagequota `10ab79fe2`（6 接口，SHA256 `B78C470F528079F41821BB314B7CBAF585BAF8C5CCD5E1606716143579D06DC9`）；**不切链豁免（2026-12-27 波 3 槽 3/4 评估）**：generation（无 `surface/http`、无前端消费者；DTO 为引擎/持久化快照，`160353784` 已把 `SpecJSON` 收敛为强类型）、agentgateway（`api` 为 Go↔Node 内部凭证/审批投影，`surface/http` 响应全为匿名 map/struct、前端零消费者，且 `ApprovalExpiry` 为无 tag 自定义解码 seam）、eventbus（进程内不透明唤醒 `Message{Topic, Payload []byte}` + `Bus`，无 HTTP/JSON wire；跨端背板见 DEBT-EVENTBUS-01）——均不切 tsdeclgen、不进 `declaration_stale.go`，后续见 `admin-handoff-2026-12-24.md` H-FOLLOW-20。**波 5 更新**：payment 生成物 25 接口——`662970656` 加 `RefundOrderRequest` + `PaymentOrder` 三字段（SHA256 `3B1680DF0609729632A16BF1B1CD9572704F036F52F736867C6962C843D0D5BC`）；`78f5ba0a4` `ChannelConfigWrite.channel_id` 排除出写体 wire DTO（仅删 1 行，25 接口不变，SHA256 `E53EB1975090763A474F10373E8282A6E439EEF2BC0E638D61EBA38E19BFE4E2`）。**波 6 更新（`f9626720f`/`0d7efb84b`，HEAD `0d7efb84b`）**：payment 生成物门控 `UPDATE_PAYMENT_CONTRACTS=1` 重生成（25 interface + 1 type），SHA256 `E53EB197…FE4E2` → `AF6DD25D753F4CA52ABA82F2229E12C33221FDE7593D13CD3CEB9E3F28FC1F93`（size 均 4503，diff 7+/7-；接口/字段集合零变化，仅 `ReconciliationItemQuery` 声明块位置重排；删除 4 个未渲染 seam 镜像不改变渲染）；storagequota 生成物零 diff（`DurationDays` int32→int64 均映射 number，`git hash-object` 前/后 `3056596bbd9e6805db2a12de1d95466bf776243d`）。生成链 `tsdeclgen` 波 5（`25138a403`）：wire DTO 字段引用内部 seam struct fail-closed 报错（`mapIdent`/`mapNamed` declStruct 分支检查 `isSeamStruct`；新增 `rejectSeamAlias` 沿 alias 链解析到 seam 亦报错；错误消息含 "internal seam struct"），夹具 `TestSeamStructFieldReferenceFailsClosed`（同包 seam struct 字段）/ `TestSeamStructAliasFieldReferenceFailsClosed`（alias 链到 seam）；根引用 seam 仍静默排除（`TestSeamStructExcluded` 保留） | 已挂 `declarationStaleChecks`：audit `TestAuditContractsArtifactCurrent`、feedback `TestFeedbackContractsArtifactCurrent`、mail `TestMailContractsArtifactCurrent`、observability `TestObservabilityContractsArtifactCurrent`、announcements `TestAnnouncementsContractsArtifactCurrent`、providercatalog `TestProviderCatalogContractsArtifactCurrent`、logicalmodel `TestLogicalmodelContractsArtifactCurrent`、channeladmin `TestChannelAdminContractsArtifactCurrent`、payment `TestPaymentContractsArtifactCurrent`（`c9256a2a5`）、affiliate `TestAffiliateContractsArtifactCurrent`、assets `TestAssetsContractsArtifactCurrent`、billing `TestBillingContractsArtifactCurrent`（后三条波 1 登记，`declaration_stale.go:76-78`；波 2 登记 identity `TestIdentityContractsArtifactCurrent` / task `TestTaskContractsArtifactCurrent`（`declaration_stale.go:79-80`）；波 3 登记 policysettings `TestPolicysettingsContractsArtifactCurrent` / storagequota `TestStorageQuotaContractsArtifactCurrent`（`declaration_stale.go:81-82`）；波 4 登记 policysettings 存储词表 `TestPolicysettingsVocabArtifactCurrent`（`declaration_stale.go:82`，`policysettings storage vocab`）；注册表共 25 条） | G50 advisory（生成物缺标记 / 手写同名重复类型 / 未转发生成物观测；试点期不判红，存量清完升硬判）；H-CHANNEL-04 已收口（2026-12-26：前端 `logs-pane` 操作筛选由生成物 `CALL_LOG_OPERATIONS` 派生、删自由文本与手写 operation 清单；channeladmin / logicalmodel 前端手写 contracts 已切生成物转发） | **欠（DEBT-DECL-HTTP-01；Owner：专项集成 agent）**：生成链 16 包已通（audit / feedback / mail / observability / announcements / providercatalog / logicalmodel / channeladmin / payment / affiliate / assets / billing / identity / task / policysettings / storagequota）；不切链 3 包（generation / agentgateway / eventbus，豁免理由见本行上方）；余包（payment wire PascalCase 见 H-FOLLOW-01、同形 DTO 见 A1-10）按 `adapter-contract-alignment-2026-12-25.md` §9.9 逐包切换——**2026-12-27 波 4 两者均已收口**（payment 24 接口全量 snake_case `93857e714` + 前端能力层 `5cfa65c4c` + admin 适配器 `e2d2f8e08`；A1-10 三对别名 `101c5b3ab`/`9aad6455b`/`2b5688bcc`，G2 api→另一域 api 契约边放宽 `c558c2783` 与 §3.3/§5 对齐，见 `admin-rulings-2026-12-24.md` §1 X11）；仍不切链 3 包（generation / agentgateway / eventbus，豁免同上）。已收口：feedback 查询投影（`AdminFeedbackPageQuery` 已删除，端口直收生成物 `AdminFeedbackQuery`，共享调用面 `web/src/app/adapters/admin-capability-ports.ts` 把 admin `keyword` 映射为 wire `q`；提交 `aa5462189`）；mail `sendTest` 匿名请求 / 响应包装已补 `SendTestEmailInput` / `SendTestEmailResult` 进真源并由 handler 直解直出（wire 键 `recipient` / `sent` 不变；提交 `868697b06`）。生成器 `backend/scripts/tsdeclgen` 已补齐匿名嵌入展平（Go JSON 提升语义 / 冲突 fail-closed）、命名基础类型（含 `byte` / `rune`）映射、surface 引用接口的方法签名跟根、api 侧别名名保留（`OperationStatusResult` / `ActionStatusResult` 各一份，不泄漏 foundation 目标名）、内部 seam（导出字段但无 json tag）静默排除、命名 string + 完整字符串常量块 → 字面量联合 + 常量值数组（显式注释门 `// tsdeclgen:enum` 启用，保住存量 observability `Status` 产物字节；若改无条件自动识别需另立小项同批评估 observability 生成物与前端）。生成物行尾 `text eol=lf` 已由 `0b1620573` 纳入 `.gitattributes`（`/web/src/capabilities/**/generated/**`）。**口径② 已定稿（X16，2026-12-27，`f9626720f`；挂 H-FOLLOW-04 余项，债务转定稿）**：wire 列表恒非空数组 `T[]`、不建模 `T[] \| null`；payment surface 出参边界 7 处 nil→`[]` + 窄测 `TestHTTP_ListResponsesMarshalEmptySlicesAsArrays` 7 子例钉住；前端 `?? []` 仅机会式清理；不改 tsdeclgen。**退出条件**：三件套齐备 + 手写镜像清零 |

## 3. 新增一条清单时怎么走

1. 先问"能不能只写一处"：同语言 → 直接用，不建清单；跨语言 → 走三件套。
2. 确实不能生成（例如 UI 策略、运行时插件目录）：登记本表，写明**为什么不能生成**与**退出条件**。
3. PR 里贴台账行或债务 ID；没有登记的新清单，评审直接打回。

## 4. 判据（比流程更好记）

- 前端出现 `path:` 字面量 → 第二份清单。
- 同一串 key / 枚举在仓库里出现两次 → 第二份清单。
- "改一处没红" → 守卫没覆盖，补守卫，别补注释。

## 5. 本轮证据

- 收敛前：后端 `backend/modules/canvas/node/node.go` 的声明表只有 `text` 一个字段；前端 `web/src/features/canvas/model/field-declarations.ts` 自述"这里就是唯一清单"——两处均为**收敛前**的历史形态（该文件现已按一轴一文件拆分，声明面见 §2 台账首行；前端同一文件现为生成物适配器，`web/src/features/canvas/model/field-declarations.ts:5-9` 自述"字段声明**适配器**（不是声明源）"）。
- 收敛后：改 `node` 声明表不重生成 → `go test ./node` 红；前端手写 `path:` → `guard.mjs` 红。
- 施工规格：`docs/build/canvas-node-types-batch-2026-12-15.md` §9（方案）、§10（债务 D-CANVAS-01..09）。

## 6. 第二轮收敛（2026-12-15，控件形状）

第一批只收敛了"字段有哪些"，没收敛"怎么编辑"，于是面板长出了第二份清单：`FIELD_LABEL_KEYS`
十五条 key→文案、`multiline = key === 'prompt' || 'content'`、两份 `EDITABLE_STRUCTURAL_KEYS`、
两处重复的可写过滤、以及按常量 420 估算宽度的锚点夹取（真实宽度是 `clamp(320px,22vw,640px)`）。

收口方式与第一批同构：**把"怎么编辑"也变成声明的一部分**，而不是前端约定。

| 事实 | 收敛前 | 收敛后 |
| --- | --- | --- |
| 控件形状 | 只能挤进 `Kind`，`content` 与 `title` 都算 `string`，靠字段名判断 | `Field.Control`（`text/longtext/number/select/switch/none`），加载期校验与 `Kind` 相容 |
| 可编辑性 | 两份 `EDITABLE_STRUCTURAL_KEYS` 白名单 | `control !== 'none'` + `writers` 含 `user`，一处 `panelFieldsFor` |
| 字段标签 | `FIELD_LABEL_KEYS` 15 条 + `unknown` 兜底 | 约定 `canvas.field.<key>`，`i18n:gen` 对照声明硬校验 |
| 改一个字段文案 | 2 处（映射表 + messages） | 1 处（messages 单条） |
| 加一个字段 | 3 处（声明、标签表、可能的 `multiline` 判断） | 1 处（声明）+ 重生成；缺标签立即红 |

判据从"禁止 `path:` 字面量"扩成三条，全部可机械检查：**出现 `path:` 字面量**、**出现 key→文案映射表**、
**出现 `key === '<声明字段名>'` 分派**——命中任一即第二份清单。
证据：`guard.mjs` 的 `declaration-mirror` 与夹具 `features/beta/{model,ui}/bad-field-*`；
后端 `TestControlCompatibility` / `TestDeclaredControlShapes`；生成物升 v2（见 `canvas2/02-node-model.md` §5.1）。

## 7. 第三轮收敛（2026-12-17，参考/关联字段约束）

【已裁决】节点参考与关联关系字段的检测规则不再各写一份（老项目 `capability` 注册表 + `connection/builtin.json` 两份重叠表；前端 `canvas-connection-policy.ts` / `canvas-reference-fields.ts` 本地镜像）：

| 事实 | 唯一真源 | 生成物 / 消费方 | 陈旧检查 + 禁手写守卫 |
| --- | --- | --- | --- |
| 字段级参考/关联约束（`references` 槽位接受 Kind / Source / Role / 上限；`scopeId` 容器目标） | `modules/canvas/node` 的 `Field.Ref *RefSpec`（`canvas2/02` §5.1 声明表） | 生成物 v3 字段 `ref` 块 → 前端 `field-declarations.ts` 适配器 → `model/constraint-slots.ts` / `constraint-fields.ts` 纯预检 | `TestDeclarationArtifactCurrent` 逐字节；`declaration-mirror` 禁手写接受表 |
| 节点类型作为引用源可提供的槽位 Kind | `modules/canvas/node` 的类型级 `offers`（与 `containerTypes` 同形） | 生成物 v3 类型 `offers` → 适配器 `offeredKindOfType` | 同上 |
| 节点类型**是否承载生成提交**（另一条轴） | `modules/canvas/node` 的**字段声明事实**：该类型是否声明了模型选择字段（`optionsFrom=modelCatalog`）——**不从 `offers` 派生** | 不新增生成物（随既有字段声明进同一生成物）；后端 `node.CapabilityOf` 与前端 `model-capability.ts` 的 `nodeTypeUsesModel` 读同一事实 | 同上（声明面未改 ⇒ 生成物字节一致）；两端禁手写 kind 白名单 |
| 约束求值（写入期图不变量 + 声明合同） | `modules/canvas/constraint` 纯引擎（只按声明求值，无类型分支）；写入期权威 `write.plan` | 前端只镜像静态声明项做预检（失败打回不发命令），不替代服务端 | `archguard` 白名单 + 无类型字面量分支 + 零 IO |

完整设计（模块归属、DAG、声明形状、写核挂点、错误分类、前端读取与连线打回、施工顺序、开放项）见 `canvas-reference-constraint-module-2026-12-17.md`。判据同步追加：前端 `model/`、`ui/` 出现手写 `acceptKinds` / 接受关系映射表，或出现 `type === '<节点类型>'` 字面量分派 → 第二份清单。

**2026-12-17 二次裁决**：`Accept`/`Max` 词表已定稿（设计文档 §4.2 / §10-1，`canvas2/02` §4 已对齐；`registry.ts` 的 `acceptsSlotKinds` 已在批次 ③ 收回声明并删除；生成物已升 v3；`Command.slots[]`/`SlotWrite[]` 与 `visualEdges` 已删除）；槽位通路单一（`Command.slots[]` 删除）；`asset` 源本轮 fail-closed（`Sources` 先 `node`/`literal`，债务 W-07）；`@mention` 独立解析器；不存在纯视觉边。**2026-12-17 三次裁决**（设计文档 §11.5）：`RoleCaps` 本批不加；面板拖拽排序为前端投影+操作入口、顺序真源在后端；`literal` 源仅限文本（只用于 `text` 槽位，媒体走 `node`/`asset`）；本轮不为行作用域引用预留特殊形状；`scope` 类槽位开放范围（后于四次裁决定为禁止实现）。**2026-12-17 四次裁决**（设计文档 §4.2 / §11.5-5）：`scope` 类槽位禁止实现、明确不开放——`frame`/`submap` 只做结构化整理，禁止作为输入/输出；所有类型 `Accept` 不含 `scope`，`offers` 不列 `submap`/`frame`；`RefScope` 容器目标校验仍只服务 `scopeId` 归属字段。

## 8. 第四轮收敛（2026-12-22）：两类清单的区分口径与登记欠账

### 8.1 【已裁决】域内自有枚举表 vs 跨端声明镜像

本文件之前只把「清单」讲成「跨端清单」，导致两种东西被混谈。根 `AGENTS.md §6` 的表述「`ui/` 或 `model/` 出现 key→文案/控件映射表 → 失败」容易被读成「`model/` 里不许有映射表」，而 drama 的 `model/labels.ts` 恰恰是映射表。**本轮把口径写死**：

| 类别 | 判据 | 允许的形态 | 门禁 |
| --- | --- | --- | --- |
| **域内自有枚举标签表** | 这份清单的另一个产地**不是**跨语言 / 跨包的同一份形状——它是**该域自己的**枚举与文案对应关系 | 允许存在，但**单一 owner 在该域 `model/labels.ts`**；不得在 `ui/` / `hooks/` / `api/` 各留一份 | 「同一份 key 只能有一个产地」；`ui/` 不得成为第二个 `model/` |
| **跨端声明镜像** | 同一份形状**同时**出现在两个语言 / 两个包里 | **禁止手写**，必须走三件套（§1） | 生成链 + 陈旧检查 + 禁手写守卫 |

**判据一句话**：问「**这份清单的另一个产地，是不是跨语言 / 跨包的同一份形状**」——是 → 跨端声明镜像，走生成链；否 → 域内自有枚举表，单一 owner 即可。

**当前落地形态**：

- 域内自有枚举表：三个域已统一为**该域 `model/labels.ts` 单一 owner**——`web/src/features/drama/model/labels.ts:1-20`（`errorKeys` / `stageKeys` 等分区映射）、`web/src/features/tasks/model/labels.ts`、`web/src/features/assets/model/labels.ts`（tasks / assets 两域由 `b920c73f2` 从 `ui/` 迁入，各带一份 `model/labels.test.ts`）；`ui/` 里的 key→文案表已清零。口径见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` §4.4 / §4.5。
- 跨端声明镜像（两条）：① 节点字段声明链（真源 `backend/modules/canvas/node` → 生成物 `web/src/features/canvas/model/generated/node-declarations.json` → 陈旧检查 `backend/modules/canvas/node/declgen_test.go:137` `TestDeclarationArtifactCurrent` → 禁手写守卫 `web/scripts/guard.mjs` 的 `declaration-mirror`）；② **drama 限额链**（真源 `backend/modules/drama/api/contract.go` 里带 `Limits fixed by the Drama plan` 标记的 const 块 → 生成物 `web/src/features/drama/model/generated/drama-limits.json` → 陈旧检查 `backend/modules/drama/api/declgen_test.go:259` `TestDramaLimitsArtifactCurrent` → 禁手写守卫 `web/scripts/guard.mjs` 的 `handwritten-limit-mirror`，键名运行时从生成物派生）。

### 8.2 【已裁决】后端生成物清单：三件套现状与欠账

**三件套现状（2026-12-22 实测，非推断）**：

| 生成物 | ① 唯一真源 | ② 生成命令 | ③ 陈旧检查 | 禁手写守卫 |
| --- | --- | --- | --- | --- |
| `backend/capability/protocol/manifests/generated.go` | `backend/capability/protocol/manifests/*.json` | `go run ./capability/protocol/manifests/gen`（见生成物首行注释） | **有**：`backend/capability/protocol/manifests/generated_test.go:14` 逐字节比对磁盘 json 与生成函数 | 生成物标记守卫（`backend/scripts/arch/g5_subpackage_props.go:218`）+ 前端不固化值域 |
| `backend/capability/payment/manifests/generated.go` | `backend/capability/payment/manifests/*.json` | `go run ./capability/payment/manifests/gen` | **有**：`backend/capability/payment/manifests/generated_test.go:20` 逐字节比对磁盘 json 与生成函数（并断言 channel id 全局唯一） | 同上 |

> **口径修正**：本文件此前的登记口径把这两条写成「缺陈旧检查」。**实测两条陈旧检查都已存在**（逐字节比对 + 唯一的 id 断言），因此不得写成「缺陈旧检查」或「以后会重构」。

> **波 7 零 diff 记录（2026-12-27）**：波 7 未改任何 capability `api` 的 wire 字段集合或 tag（`ReserveRequest` 改名属 seam 无 tag；`taskapi.Order` 删除属端口类型直引），生成物均**未重生成、零 diff**：task `web/src/capabilities/task/generated/contracts.ts`（git blob `8db5319c188c0b311214e67169574d50af2dfe8e`，SHA256 `82D756841FF681949BFF8D0C39674AA7AA5F54889A2764D57BBCCD5EE954097E`，size 4849）、storage-quota `web/src/capabilities/storage-quota/generated/contracts.ts`（blob `3056596bbd9e6805db2a12de1d95466bf776243d`）、assets `web/src/capabilities/assets/generated/contracts.ts`（SHA256 `60AE3520CFD8FB6C855E56ABDBBB37FC0F9531FBFA6984EAD42D6BF8796D7CE9`）、policysettings `web/src/capabilities/policysettings/generated/contracts.ts`（SHA256 `AE8688565EAB0271F91CEB5938897E909E28F81320A95567750F96E8C9AC3706`，2354 字节；vocab `93D343B131518CF753815A8CCEEC1D0BD966525779ADE75266A2A97B3905F819`）；`declaration_stale.go` 登记 25 条未变，`arch --decl` 53 pass / 0 fail。各包 `Test*ContractsArtifactCurrent` 陈旧门控全绿。

> **波 8 生成物记录（2026-12-27，HEAD `1b4221710`）**：波 8 含域限定改名（wire 字段名 / tag 不变）、mapping 收窄（seam 标记识别）与 A1-04 新字段；以下生成物门控 `UPDATE_<PKG>_CONTRACTS=1` 重生成或随改跟随，SHA256 为 2026-12-27 实读 `Get-FileHash -Algorithm SHA256`；陈旧检查 `Test*ContractsArtifactCurrent` 全绿，`go run ./scripts/arch --decl` 0 stale。

| 生成物 | SHA256 | 变更原因 |
| --- | --- | --- |
| `web/src/capabilities/assets/generated/contracts.ts` | `28EBED6B23DB772AEB2BF64DE0495D99C58F0514437BA3B251B71D60C45521E9` | A1-04 新字段 `tested_at` / `tested_digest`（UserOSSConfig）+ `digest`（UserOSSTestResult）；旧 SHA `60AE3520CFD8FB6C855E56ABDBBB37FC0F9531FBFA6984EAD42D6BF8796D7CE9` |
| `web/src/capabilities/storage-quota/generated/contracts.ts` | `DA28DBDC54F542C399CCB58E4A8620C40CBA213899D392E3FA4E41D55A14B44A` | 域限定改名 `Grant→StorageGrant`（两行） |
| `web/src/capabilities/task/generated/contracts.ts` | `BE4CA29717BDE19AD117BE2B93F0148B7D715D8AA7A88C3DF3E851FDB0B4D451` | 域限定改名 `Resource→TaskResource` 进生成物；`TaskQuote` / `TaskControlGrant` / `TaskAdminOverviewReader` / `TaskPolicyAdmin` / `TaskSalvageRequest` 为端口名不进 wire；旧 SHA `82D756841FF681949BFF8D0C39674AA7AA5F54889A2764D57BBCCD5EE954097E` |
| `web/src/capabilities/billing/generated/contracts.ts` | `7E61F2C2998295D8F70065825EE9F90FD9B2A805652CCF31F2A33E194EE1E393` | 域限定改名 `BillingAdminOverviewReader` / `BillingAdminRead` / `BillingOrderPage` / `BillingOrderQuery` / `BillingQuote`；旧 SHA `5717895255CD817D90559C390DA792EEEDCE8DFD937445E7E19659B516041876` |
| `web/src/capabilities/payment/generated/contracts.ts` | `19CABA8236DBFB105FCE6736321F9CA9C45AFFFAD9BEB3493331D38C4C540D5C` | 域限定改名 `PaymentAdminRead` / `PaymentOrderPage` / `PaymentOrderQuery`；旧 SHA `AF6DD25D753F4CA52ABA82F2229E12C33221FDE7593D13CD3CEB9E3F28FC1F93` |
| `web/src/capabilities/observability/generated/contracts.ts` | `B3548FD4A3D746AF6F616DCF1B4F55B773F8C01386F8F6FC6A38D01705FECE41` | 域限定改名 `Snapshot→ObservabilitySnapshot`；对外 wire 名 `SnapshotWire` 不变 |
| `web/src/capabilities/policysettings/generated/contracts.ts` | `BA40397FAEB1A8BFA79871AC0FF5DB0E7D64F8B5BEF7EFF45C375666D2FFDF0B` | 域限定改名 `Snapshot→PolicysettingsSnapshot`；mapping 收窄：剔除 `PlatformStorageRuntime` / `ProviderCredentials`（前者原 present 断言改 forbidden）；旧 SHA `AE8688565EAB0271F91CEB5938897E909E28F81320A95567750F96E8C9AC3706` |
| `web/src/capabilities/affiliate/generated/contracts.ts` | `3BBA2FD61A05F3D7A430880D3D2F56680656BF0A4FB5782F4D1B97CA90F9D380` | 零 diff：`BonusCreditor` / `BonusCreditResult` / `BonusCreditRequest` 别名归 billing owner，wire 不变 |
| `web/src/capabilities/identity/generated/contracts.ts` | `D504FB80FAE050D1466B22991CE063ADD7B04EEE263F76317109F2B962B497A2` | 零 diff：`Provider→OAuthProvider` 为端口名，不进 wire |
| `web/src/i18n/generated/registry.ts` | `55B8D8218DC5D2C68078F88E709CEBE22A58C4848279E9A3A1F4B561627954A9` | `node scripts/gen-i18n.mjs` 重生，+40 key（4547 keys × 2 locales）；`i18n:check` 一致 |

> **一致性检查证据**：`go run ./scripts/arch --decl` 全绿（23 项 Go declen + mapping 0 stale；前端 i18n registry 一致、guard 自测 54 pass / 0 fail）；各包 `Test*ContractsArtifactCurrent` 陈旧门控窄测全 ok；`go test ./assembly -count=1` ok（99.480s）；前端 `bun run typecheck` 0 错、`node scripts/guard.mjs` 通过（1277 文件）、`bun test --isolate` 2328 pass / 0 fail。tsdeclgen 波 8 增量：识别 `// seam:` 声明标记（`isSeamDecl` / `hasSeamMarker` + 2 条夹具；声明驱动、无黑名单 / 豁免）；root 引用 seam 仍静默排除（既有口径不变）。

> **波 9 生成物记录（2026-12-28，收口提交 `36b1a0698`）**：4 个契约包门控 `UPDATE_<PKG>_CONTRACTS=1` 重生成，i18n registry 由 `node scripts/gen-i18n.mjs` 重生；SHA256 为 2026-12-28 实读 `Get-FileHash -Algorithm SHA256`；`Test*ContractsArtifactCurrent` 陈旧门控全绿，`arch --decl` 0 stale，`declaration_stale.go` 登记条数未变（25 条）。

| 生成物 | SHA256 | 变更原因 |
| --- | --- | --- |
| `web/src/capabilities/assets/generated/contracts.ts` | `077DE2BE4AE0D0A829BB1DAB61A277620240C222215BEF3083C6866CF5650ED2` | A1-04 后追加 `UserOSSSettingsView.allow_user_s3: boolean`；旧 SHA `28EBED6B23DB772AEB2BF64DE0495D99C58F0514437BA3B251B71D60C45521E9` |
| `web/src/capabilities/policysettings/generated/contracts.ts` | `FD3C698368B41AE04CA3D961A35F4FCE42D0BA7E0057D695930108051B866EB1` | `PublicAppearance.updates` + `AppearanceUpdateAnnouncement/Release/Block` 三 DTO；旧 SHA `BA40397FAEB1A8BFA79871AC0FF5DB0E7D64F8B5BEF7EFF45C375666D2FFDF0B` |
| `web/src/capabilities/identity/generated/contracts.ts` | `3BD93D335F2BC9D24D3661A28E7DC2726A33FF01042C55F6CCC4CFA6F6A29CAB` | `AvatarPreset` 字面量联合 + `AVATAR_PRESET_OPERATIONS` 常量数组；旧 SHA `D504FB80FAE050D1466B22991CE063ADD7B04EEE263F76317109F2B962B497A2` |
| `web/src/capabilities/task/generated/contracts.ts` | `9F48A0A5BD25AFCF011BB81DDB9C2FCEE31E0DA4769D6AB30EF2C423FD920D93` | `TaskListQuery.keyword?` + `TaskRescueResult`（task_id/status/replayed/resource?）；旧 SHA `BE4CA29717BDE19AD117BE2B93F0148B7D715D8AA7A88C3DF3E851FDB0B4D451` |
| `web/src/i18n/generated/registry.ts` | `2E9A54839CBF9710A24E8A1CF5C889BA70A331A9F8C11079AAE211AD716762F5` | `i18n:gen` 重生，4685 keys × 2 locales；`i18n:check` 一致；旧 SHA `55B8D8218DC5D2C68078F88E709CEBE22A58C4848279E9A3A1F4B561627954A9` |

> **波 9 一致性检查证据（2026-12-28 集成面终检）**：`go build ./...` 退出 0；`go run ./scripts/arch` / `--quiet` 0 findings；`go run ./scripts/arch --decl` 0 stale；`go test ./assembly -count=1` ok（106.142s）；`go test ./capability/task/... ./capability/policysettings/...` 全 ok；前端 `bun run i18n:check` 一致（4685 keys × 2）、`bun run typecheck` 0 错、`bun run guard` 通过（1291 文件）、`bun test scripts/guard.test.ts` 54 pass / 0 fail、`bun test --isolate` 2389 pass / 0 fail（323 文件）。billing/payment 等未重生包生成物字节稳定；project 包无 tsdeclgen 生成链（手写镜像，见 handoff §波 9 冻结池）。

**真正的欠账（DEBT-DECL-01）**：

| 字段 | 内容 |
| --- | --- |
| **ID** | DEBT-DECL-01 |
| **证据路径** | `.github/workflows/guards.yml` 已在仓（提交 `255ea65e4`，含 `arch --quiet` / `arch --decl` / `bun run verify` 三步），但本地分支未 push 远端（`ahead 487`）、Actions 未首跑（H-USER-02）；`backend/scripts/arch/declaration_stale.go` 登记 20 条陈旧检查并由 `go run ./scripts/arch --decl` 串联执行（本地可跑），未跑 CI 前仍只有**有人主动跑**才会执行（`declaration_stale.go:11-19` 旧注释仍称无 `.github/`，注释口径待集成面订正） |
| **根因** | greenfield 阶段的守卫以「本地窄跑」为主要执行方式（根 `AGENTS.md §10`「只跑窄测试」）；workflow 定义已落，缺的是远端 push 与 Actions 首跑（H-USER-02），CI 日志尚无可回溯记录 |
| **归属** | 集成者（仓库级流水线配置；不在任何子 agent 写域内） |
| **影响路径** | 全部跨端清单的陈旧检查（`declaration_stale.go` 登记 22 条）：节点声明链（`backend/modules/canvas/node/declgen_test.go:137`）、drama 限额表、14 个契约能力包 DTO（audit / feedback / mail / observability / announcements / logicalmodel / providercatalog / channeladmin / payment / affiliate / assets / billing / identity / task；identity、task 为波 2 新增，`declaration_stale.go:79-80`）、协议清单（`backend/capability/protocol/manifests/generated_test.go:14`）、支付渠道清单（`backend/capability/payment/manifests/generated_test.go:20`）、provider 契约镜像、agent tool schema、i18n 注册表（`web/scripts/gen-i18n.mjs --check`）、前端守卫自测（`web/scripts/guard.test.ts` 元测试）；管理员设置目录/策略键（§2 台账行，2026-12-23 补登：本身无生成物，仅有静态守卫） |
| **临时方案** | 各批收尾**手工**跑 `go run ./scripts/arch --decl`（或对应窄测）并把结果贴进 PR 说明；台账状态栏保留「陈旧检查已存在、执行者缺位」的标注，不假装已有闸门 |
| **门禁类型** | **软门禁**（当前靠人执行；不是安全 / 幂等 / 数据完整性类硬门禁） |
| **退出条件** | 仓库内落地至少一条流水线，且该流水线**实际执行**上述陈旧检查（含前端 `web/scripts/guard.test.ts` 与 `web/scripts/gen-i18n.mjs --check`），并在 CI 日志中留下可回溯记录（**待复核销项**：workflow `255ea65e4` 已落，等 H-USER-02 push + Actions 首跑绿后销项） |
| **负责人** | 集成者 |

### 8.3 【待裁定】前端 canvas 声明链的剩余欠账

| 欠账 | 现状 | 归属 | 退出条件 |
| --- | --- | --- | --- |
| **D-CANVAS-09**（前端节点类型联合未生成） | `KnownNodeType` / `KNOWN_TYPES` 仍手写；当前只有 `web/src/features/canvas/model/field-declarations.test.ts` 的**包含关系**断言（`CREATABLE ⊆ 生成物`、`生成物 ⊆ KNOWN_TYPES`），不是逐字节生成 | 前端 + 后端 canvas | 该联合改为从 `node-declarations.json` 的 `types[].type` 派生，并纳入同一条生成命令 |
| **节点 UI 描述**（`model/registry.ts`） | 图标 / 默认尺寸 / `createFields` / `editableContent` 属**纯 UI 策略**，允许单份且已被测试绑在生成物上；`acceptsSlotKinds` 的槽位接受关系已按 2026-12-17 裁决收回声明表与生成物 v3 的 `ref` 块 | 前端 canvas | 已收敛，无需动作；后续若再出现「按节点类型分派」的映射表，回到 §6 的三条判据处理 |

### 8.4 Agent Loop Provider 契约的 Rust 生成欠账（2026-12-24）

| 字段 | 内容 |
| --- | --- |
| **ID** | `DEBT-AGENTLOOP-RUST-01` |
| **证据路径** | `contracts/agentloop/v1/loop.schema.json` + `agent/src/loop/contract/generated.ts`；仓库尚无 Rust Agent Loop Provider / Rust 类型生成物 |
| **根因** | Phase 0 只有 TypeScript Pi provider；遵循 `AGENTS.md`「跨端清单三件套」，当前只生成并校验 TypeScript 侧，没有生成第二语言的派生类型 |
| **归属** | Agent Loop Provider 负责人（Agent/Node）；未来 Rust provider 施工方 |
| **影响路径** | 若 Phase 2 引入 Rust provider 而未补生成链，Rust 侧可能手写第二份 DTO / 枚举并与 schema 漂移 |
| **临时方案** | TS 侧由 `npm run contracts:gen` 生成 `generated.ts`、`npm run contracts:check` 逐字节陈旧检查、`agentloop-boundary.test.ts` 禁手写；Phase 0/1 不引入 Rust 实现 |
| **硬/软门禁** | 当前为**软门禁（登记欠账）**：TS 生成链与禁手写守卫硬判；Rust 侧无生成物 |
| **退出条件** | Phase 2 引入第二种语言 provider（如 `rpi-agent`）**之前**，从同一 `loop.schema.json` 生成 Rust 类型 / 枚举，接入 Rust 编译与逐字节陈旧检查（`--check` 等价物），并在同一 schema 变更 PR 中同步更新两侧生成物；随后把本债务标记为结项 |
| **负责人** | Agent Loop Provider 负责人（Agent/Node）与 Rust provider 实现方 |
