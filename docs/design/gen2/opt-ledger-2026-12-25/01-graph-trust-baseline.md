# 粗台账 01 · codegraph 图可信度基线（2026-12-25）

> 范围：codegraph 图（calls / unresolved / imports 边）在 bashArt 仓库的可信度粗记账，不深入取证、不写修复方案。
> 口径：粗记账；每条 ≤5 行（1 行标题 + 4 行字段）；状态一律 `待分诊`；不含修复方案。

## OPT-G-01 · calls 调用解析率基线（按语言）
- 现象：codegraph calls 边解析率 Go ≈32%、TS/TSX ≈39%，跨语言均偏低，调用边不能当作完整调用依据。
- 线索：实测口径来自本次粗台账（2026-12-25）；图库 `.codegraph/codegraph.db`（只读未改）；既有台账：无 codegraph 图可信条目（DEBT-CANVAS-AX-* / D-TIGHT-* / DEBT-ADMIN-* 均不涉及）。
- 候选扫描方式：按语言分组统计 calls 边 / 候选调用点计数；抽查未解析调用点的来源形态。
- 状态：部分成立
- 分诊：部分成立 — 解析率实读复现（Go 32.4%、TS/TSX 39.5%），但图仅为本机研究制品、守卫不消费 calls 边，无正确性缺口（详见 [triage-01-graph-trust-baseline.md#OPT-G-01](../Archive/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md#OPT-G-01)）

## OPT-G-02 · unresolved 热点区域分布
- 现象：unresolved 计数集中在 capability 43k、web/src 34k、assembly 12k、modules 8.3k，其余区域占比相对小。
- 线索：实测计数来自本次粗台账（2026-12-25）；区域前缀 `backend/capability/`、`web/src/`、`backend/assembly/`、`backend/modules/`；既有台账：无对应图解析缺口条目。
- 候选扫描方式：按目录前缀聚合 unresolved 计数与类型分布；定位热点内的高频未解析符号类别。
- 状态：部分成立
- 分诊：部分成立 — 热点排序复现（含数字修正：capability 53.96k / web/src 44.02k / assembly 15.13k / modules 10.81k），计数主要来自测试框架全局量与外部依赖，不映射生产缺口（详见 [triage-01-graph-trust-baseline.md#OPT-G-02](../Archive/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md#OPT-G-02)）

## OPT-G-03 · Go imports 边不可用，需独立解析包图
- 现象：Go imports 边仅 670 条、不可用；需独立解析包图（1216 文件 / 347 包）；生产代码跨域非 api 导入实测 0，现有 G2 由 AST 扫描兜底。
- 线索：包图规模 1216 文件 / 347 包（实测口径 2026-12-25）；跨域导入守卫现为 G2（AST 扫描兜底，规则注册于 `backend/scripts/arch/rule.go`）；既有台账：无 imports 边缺口条目。
- 候选扫描方式：独立按 import 语句重建包级依赖图并与 codegraph imports 边对照；跨域非 api 导入继续以 AST 守卫为准。
- 状态：不成立
- 分诊：不成立 — 跨域导入判据已由 G2 AST 守卫兜底（实测 0 findings），codegraph imports 边无守卫消费，无需另建包图（详见 [triage-01-graph-trust-baseline.md#OPT-G-03](../Archive/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md#OPT-G-03)）

## OPT-G-04 · 盲区登记：不得拿 codegraph 边当依据的区域与判据
- 现象：在 calls 解析率偏低（01）、unresolved 热点集中（02）、Go imports 边不可用（03）的前提下，相关区域与判据不能把 codegraph 边作为唯一或权威依据。
- 线索：盲区覆盖低解析率语言内的调用边、热点目录内的 unresolved 符号、Go 包级依赖与跨域导入判据；权威守卫仍以现有 AST / 静态扫描为准（G2 等，`backend/scripts/arch/rule.go`）；既有台账：无重叠条目。
- 候选扫描方式：逐条标注哪些判据可暂用图查询辅助、哪些必须回到 AST 扫描或独立包图；形成盲区清单交后续分诊。
- 状态：不成立
- 分诊：不成立 — 权威判据全部由 AST/静态守卫承担，codegraph 边未被任何守卫或生产代码读取，无误拿图边当依据的路径（详见 [triage-01-graph-trust-baseline.md#OPT-G-04](../Archive/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md#OPT-G-04)）

## OPT-G-05 · advisory 形状与 fixture 纪律
- 现象：图侧候选信号沿用 G5-OBS「候选」口径：只观察、不判红、不改退出码；硬规则须配「写错→红、删掉→绿」fixture。
- 线索：advisory 真源为 `backend/scripts/arch/g5_observe_advisory.go` 常量块（G5-OBS-*）；fixture 由 `TestHardRules_EveryHardRuleHasFixture` 强制（`backend/scripts/arch/g5_subpackage_props_test.go:461`）；`backend/scripts/arch/rule.go` 的 `preSubpackageRuleIDs` / `outOfSweepRuleIDs` 说明豁免口径；非对应 flag 下 G7 / G5-DECL-STALE 显示 SKIPPED。
- 候选扫描方式：后续若从图侧新增观察信号，按 advisory 通道登记 id 与文本；硬规则新增时对照 fixture 映射核对，不进退出码。
- 状态：不成立
- 分诊：不成立 — advisory 只观察不判红与 fixture 纪律已由 G5-OBS 通道与 TestHardRules_EveryHardRuleHasFixture 元测试强制，无缺口（详见 [triage-01-graph-trust-baseline.md#OPT-G-05](../Archive/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md#OPT-G-05)）
