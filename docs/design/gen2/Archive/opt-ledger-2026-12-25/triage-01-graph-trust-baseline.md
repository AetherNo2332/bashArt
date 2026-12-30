> **归档头**：原路径 `docs/design/gen2/opt-ledger-2026-12-25/triage-01-graph-trust-baseline.md`；归档日期 2026-12-28；历史分诊过程稿（只读参照）。
> **现行入口**：[`../README.md`](../README.md)（Archive 现行入口索引）；本台账现行结论入口见 [`../../opt-ledger-2026-12-25/README.md`](../../opt-ledger-2026-12-25/README.md)。
> **说明**：正文原样迁移，判断与证据保留当时口径，不作为现行判据。

# 分诊 01 · codegraph 图可信度基线（2026-12-25）

> 输入：01-graph-trust-baseline.md（OPT-G-01…05）。结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据为只读实读。

## OPT-G-01 · calls 调用解析率基线（按语言）
- 结论：部分成立
- 依据：解析率实测复现，与台账口径相符（无数字修正）：calls 已解析边 go 33640 / typescript 16836 / tsx 10331，未解析调用引用 go 70263 / typescript 26795 / tsx 14862，解析率 Go 32.4%、TS 38.6%、TSX 41.0%、TS+TSX 合计 39.5%（台账 ≈32% / ≈39% 成立）。限定条件：`.codegraph/` 是 gitignore 的本机研究/探索制品（`codegraph.db` 不入库），所有架构守卫由 Go AST 直读源码、不消费 codegraph calls 边，不存在被图缺口带偏的正确性路径；该条剩余价值仅是"用图反查调用关系时需回读源码/守卫结论"的使用须知，不构成业务域或守卫缺口。
- 证据：只读查询 `.codegraph/codegraph.db`：`SELECT n.language, COUNT(*) FROM edges e JOIN nodes n ON e.source=n.id WHERE e.kind='calls' GROUP BY n.language`（go 33640 / typescript 16836 / tsx 10331）；`SELECT n.language, COUNT(*) FROM unresolved_refs u LEFT JOIN nodes n ON u.from_node_id=n.id WHERE u.reference_kind='calls' GROUP BY n.language`（go 70263 / typescript 26795 / tsx 14862）；`.codegraph/.gitignore:1-3`；守卫注册表 `backend/scripts/arch/rule.go:60-90`；全仓无代码打开 codegraph.db（`backend/scripts/arch/idem_hash_advisory.go:10`、`object_key_advisory.go:9`、`path_traversal_advisory.go:10` 仅注释提及研究来源）。
- 影响面：仅本机 codegraph 图查询的可信度；后端守卫与生产代码不消费该图。
- 建议归属：平台观测（codegraph 本机工具链，非业务域/能力包）。
- 优先级：P2

## OPT-G-02 · unresolved 热点区域分布
- 结论：部分成立
- 依据：修正：原记 capability 43k / web/src 34k / assembly 12k / modules 8.3k → 实读 53,964 / 44,020 / 15,132 / 10,809，热点排序与集中度方向复现（含数字修正）。限定条件：热点 59.0%–70.3% 落在测试命名文件内；web/src 侧高频未解析符号为 expect(7160) / toBe(3312) / toEqual(1561) / toContain(881) 等测试框架全局量与 useState 等外部依赖，全部 unresolved 记录 candidates 为空；unresolved 同样不被任何守卫消费，不构成对应业务域的实现缺口，计数偏高主要反映解析器对测试框架全局量与外部依赖的覆盖盲区。
- 证据：只读查询 `.codegraph/codegraph.db`：`SELECT COUNT(*) FROM unresolved_refs WHERE file_path LIKE '<前缀>%'`（backend/capability/ 53964、web/src/ 44020、backend/assembly/ 15132、backend/modules/ 10809；全表 142,863）；测试命名文件占比 70.3% / 59.0% / 70.1% / 62.9%；`SELECT COUNT(*) FROM unresolved_refs WHERE candidates IS NOT NULL AND candidates != '[]'` = 0；`SELECT reference_name, COUNT(*) ... WHERE file_path LIKE 'web/src/%' AND reference_kind='calls' GROUP BY 1 ORDER BY 2 DESC LIMIT 10`。
- 影响面：仅本机 codegraph unresolved 表的分布解读；测试文件与外部依赖符号，不映射到生产代码缺陷。
- 建议归属：平台观测（codegraph 本机工具链，非业务域/能力包）。
- 优先级：P2

## OPT-G-03 · Go imports 边不可用，需独立解析包图
- 结论：不成立
- 依据：codegraph Go imports 边稀疏（670 条）与 1216 文件 / 347 包规模实读相符，但跨域导入判据已由既有 AST 守卫 G2 兜底，无需另建包图：G2 直接从 AST import 语句构建导入关系（`imports(sf)` 逐条扫描），不依赖 codegraph imports 边；实测 `go run ./scripts/arch` 注册表里 G2 报告 0 findings。codegraph 的 Go imports 边没有任何守卫或生产代码消费，"需独立解析包图"所指的硬判缺口已被 G2 覆盖。
- 证据：`backend/scripts/arch/g2_import_graph.go:27`（g2ImportGraph 遍历包文件）、`:36`（`imports(sf)` 直读 AST import 语句）；规则注册 `backend/scripts/arch/rule.go:62`（G2 import-graph）；只读查询 db：`SELECT n.language, COUNT(*) FROM edges e JOIN nodes n ON e.source=n.id WHERE e.kind='imports' GROUP BY n.language`（go 670）；磁盘实读 `Get-ChildItem -Recurse -Filter *.go backend` = 1216 文件 / 347 目录；`go run ./scripts/arch` 输出 `arch: G2 import-graph ... 0`、`arch: OK (0 findings...)`。
- 影响面：—
- 建议归属：—
- 优先级：—

## OPT-G-04 · 盲区登记：不得拿 codegraph 边当依据的区域与判据
- 结论：不成立
- 依据：仓库权威判据全部由 AST / 静态扫描守卫承担（注册表 `rule.go:60-90`），codegraph 边未被任何守卫脚本或生产代码读取：backend 侧仅 3 处注释把 codegraph 标为研究来源，web/scripts 无任何 codegraph 引用；不存在"误拿图边当判据"的现实代码路径，因而无需把盲区登记作为独立问题条目。若后续有人在本机用图做探索，使用须知已由"守卫结论以 AST 扫描为准"的现有架构承担。
- 证据：`backend/scripts/arch/rule.go:60-90`（rules() 注册表，全部为 AST/静态扫描规则）；`backend/scripts/arch/idem_hash_advisory.go:10`、`object_key_advisory.go:9`、`path_traversal_advisory.go:10`（注释级提及，无 db 读取）；`web/scripts/` 全目录 grep `codegraph` 命中 0；`.codegraph/.gitignore:1-3`（本机制品不入库、不参与构建）。
- 影响面：—
- 建议归属：—
- 优先级：—

## OPT-G-05 · advisory 形状与 fixture 纪律
- 结论：不成立
- 依据：advisory 形状与 fixture 纪律已是既有机制并被元测试强制，无缺口：G5-OBS-* 观察通道常量块为唯一 id 真源，通道硬约束为"永不产 Finding、永不改退出码"；新增硬规则必须配"写错→红、删掉→绿"fixture，由 `TestHardRules_EveryHardRuleHasFixture` 双向校验（含豁免集与未登记 fixture 反查）；豁免口径 `preSubpackageRuleIDs` / `outOfSweepRuleIDs` 与 G7、G5-DECL-STALE 的 SKIPPED 显示口径均已在注册表实现。后续若新增图侧观察信号，按现有 advisory 通道登记即可，本条不构成待办。
- 证据：`backend/scripts/arch/g5_observe_advisory.go:20-25`（不产 Finding / 不改退出码硬约束）、`:53-70`（G5-OBS-* 常量块）；`backend/scripts/arch/g5_subpackage_props_test.go:461-487`（TestHardRules_EveryHardRuleHasFixture：缺 fixture 报错、未登记 fixture 报错、out-of-sweep 必须已注册）；`backend/scripts/arch/rule.go:98-105`（preSubpackageRuleIDs）、`:115-117`（outOfSweepRuleIDs）、`:128-134`（G7 / G5-DECL-STALE SKIPPED 口径）。
- 影响面：—
- 建议归属：—
- 优先级：—
