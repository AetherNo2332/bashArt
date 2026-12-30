# 粗台账 03 · 数据与契约（2026-12-25）

> 范围：列级数据约束、契约漂移与生成物、契约测试覆盖率、运行时语义不变量四条粗记账线索。
> 口径：粗记账；每条 ≤5 行（1 行标题 + 4 行字段）；状态一律 `待分诊`；不含修复方案。

## OPT-D-01 · 列级数据约束与 store 写语句一致性
- 现象：迁移 DDL 的 UNIQUE / NOT NULL / CHECK / version 乐观锁列 / 软删除标记，与各 `store/` 写语句（INSERT/UPDATE/删除条件）是否一致，当前无守卫核对；G6 只守表归属与跨域 FK，不守列级约束与写语句一致性。
- 线索：`backend/migrations/`（DDL）与 `backend/**/store/`（写语句）；规则 `G6` / `G6-sql-owner`（`backend/scripts/arch/rule.go:85-86`）、`G5-SQL-SINK`（`rule.go:77`）；既有台账：DEBT-CANVAS-AX-01（revision CAS 基线冲突，outputs 写入非原子）。
- 候选扫描方式：按表解析 DDL 列约束与 store SQL 语句字面量做列名 / 约束对照，统计未覆盖项（待测）。
- 状态：部分成立
- 分诊：部分成立 — 表级归属 / 外键有 G6 守，列级约束与写语句一致性无静态核对，但 store 窄测经全量迁移建表在运行时部分兜底，未坐实列级不一致（详见 [triage-03-data-and-contract.md#OPT-D-01](../Archive/opt-ledger-2026-12-25/triage-03-data-and-contract.md#OPT-D-01)）

## OPT-D-02 · 契约漂移与生成物（跨端清单登记与手写枚举）
- 现象：G5-DECL-STALE 只覆盖已登记的跨端清单（node 字段声明链、drama 限额表）；新跨端清单是否走三件套、前端手写枚举 / 常量枚举是否镜像后端事实，缺系统性核对。
- 线索：`docs/design/gen2/declaration-ledger.md` §2 / §8.1（两条已收敛跨端镜像）、§8.2（DEBT-DECL-01：陈旧检查执行者缺位、无在仓 CI）；规则 `G5-DECL-STALE`（`rule.go:84`）；前端 `web/scripts/guard.mjs` 的 `declaration-mirror` / `handwritten-limit-mirror`；既有台账：D-CANVAS-09、DEBT-EVENTBUS-01、DEBT-R02B-01、DEBT-ADMIN-DECL-01 系列。
- 候选扫描方式：后端 api/const 块与前端 model/ 枚举 / 常量做目录比对，叠加守卫命中面统计，核对未登记的跨端形状（待测）。
- 状态：部分成立
- 分诊：部分成立 — 登记在册的跨端链有陈旧检查与禁手写守卫，已知欠账已入台账；残留为未登记新镜像的机械探测与执行者缺位（DEBT-DECL-01）（详见 [triage-03-data-and-contract.md#OPT-D-02](../Archive/opt-ledger-2026-12-25/triage-03-data-and-contract.md#OPT-D-02)）

## OPT-D-03 · 契约测试覆盖率（api 接口方法 vs contracttest 断言）
- 现象：各 capability `api/` 导出接口方法集合与 `api/contracttest/` 实际断言的方法集是否对齐、是否存在未被契约测试覆盖的方法，当前无覆盖率统计；R5 要求契约测试固定放 `api/contracttest/`、导出 `Run(t, New)` 由消费方调用。
- 线索：`backend/capability/*/api/contracttest/`；规则 `R5`（AGENTS.md §3）、`G3`（`rule.go:65`，deps 端口可被 contracttest 引用）；未见覆盖率守卫，既有台账未登记该项。
- 候选扫描方式：AST 提取 `api/` 接口方法签名与 contracttest 调用点做集合差集，统计未断言方法数（待测）。
- 状态：部分成立
- 分诊：部分成立 — 无方法级契约断言覆盖率统计，但 R5 不要求 contracttest 覆盖全部方法；实测导出契约方法均有单测 / 窄测绑定，仅缺“无测试绑定”的机械核对（详见 [triage-03-data-and-contract.md#OPT-D-03](../Archive/opt-ledger-2026-12-25/triage-03-data-and-contract.md#OPT-D-03)）

## OPT-D-04 · 运行时语义不变量（并发 / 幂等 / 重试 / 取消 / 超时 / 补偿顺序）
- 现象：并发安全、幂等键、重试与退避、取消传播、超时边界、失败补偿顺序等语义不变量静态不可判，现有守卫均为静态结构检查；窄测试 / 契约测试对这些失败路径的绑定覆盖面待分诊。
- 线索：能力包 `task`（幂等 / 租约 / 状态机 / 重试 / 取消）、`generation`、`billing`（扣减 / 退款补偿）；既有台账：DEBT-CANVAS-AX-01（outputs 写入非原子、read-modify-write 冲突未补偿）；`docs/design/gen2/technical-debt-ledger.md`。
- 候选扫描方式：按用例梳理语义不变量清单，以单测 / 契约测试覆盖度与失败路径夹具做人工分诊，不以静态扫描判定语义正确性（待测）。
- 状态：部分成立
- 分诊：部分成立 — 语义不变量静态不可判属固有边界，主流幂等 / 租约 / 取消 / 退避 / 补偿 / 超时路径已有窄测绑定，已坐实缺陷 DEBT-CANVAS-AX-01 已入台账；残留为缺按用例梳理的不变量清单（详见 [triage-03-data-and-contract.md#OPT-D-04](../Archive/opt-ledger-2026-12-25/triage-03-data-and-contract.md#OPT-D-04)）
