# 优化粗台账总索引 · 2026-12-25

> 台账口径：每条 ≤5 行（编号 · 名称 / 现象 / 线索 / 候选扫描方式 / 状态）；分诊结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据均为只读实读。优先级：P0–P2（`—` = 不成立，不排期）。

## 全局汇总

| 结论 | 条数 |
| --- | --- |
| 真问题 | 0 |
| 部分成立 | 14 |
| 不成立 | 5 |
| 需裁定 | 1 |
| **合计** | **20** |

## 簇台账（4 份，共 20 条）

| 台账 | 簇 | 条目数 | 真问题 | 部分成立 | 不成立 | 需裁定 |
| --- | --- | --- | --- | --- | --- | --- |
| [01-graph-trust-baseline.md](01-graph-trust-baseline.md) | codegraph 图可信度基线 | 5 | 0 | 2 | 3 | 0 |
| [02-implicit-invariants-structural.md](02-implicit-invariants-structural.md) | 隐式不变量·结构类 | 6 | 0 | 4 | 1 | 1 |
| [03-data-and-contract.md](03-data-and-contract.md) | 数据与契约 | 4 | 0 | 4 | 0 | 0 |
| [04-platform-quality.md](04-platform-quality.md) | 平台质量 | 5 | 0 | 4 | 1 | 0 |
| **合计** | | **20** | **0** | **14** | **5** | **1** |

逐条分诊见 Archived triage（[`../Archive/opt-ledger-2026-12-25/`](../Archive/opt-ledger-2026-12-25/)：`triage-01…04` 与 `route-auth-triage-2026-12-25.md`）。

> 附（2026-12-28 裁定）：OPT-I-04 路由授权候选分诊记录见 [route-auth-triage-2026-12-25.md](../Archive/opt-ledger-2026-12-25/route-auth-triage-2026-12-25.md)（`G5-OBS-ROUTE-AUTH` 候选 17 条 → 公共路由 16 / 误报 1 / 真缺口 0）；`G5-ROUTE-AUTH` 已降回 advisory（仅保留 `G5-OBS-ROUTE-AUTH` 观测通道与 `guard-ledger.txt` 理由台账），原分诊记录见归档文件。同日另裁定后续不设硬性注释要求：`contract-shape-advisory` 已移除「未标注 seam 候选」注释门槛，代码形状自解释；口径详见 `admin-handoff-2026-12-24.md` 顶部「注释口径」。

## 波次回填

> **2026-12-27 波 4 登记（集成面；只登记债务，不升硬判、不设专用工程）**：OPT-D-04（A4-06）→ `admin-handoff-2026-12-24.md` **H-FOLLOW-22**（语义不变量清单 + 失败路径夹具，按 task / billing / generation / affiliate 链路拆，后续批次）；OPT-P-01（A4-07）→ **H-FOLLOW-23**（写面审计 / 事件覆盖清点，观测级缺口，后续批次）；OPT-I-01 / I-03 / D-01 / D-02 / D-03 / P-02 / P-03（A4-08）→ **H-FOLLOW-24**（7 条守卫/观测候选，维持只登记）。依据：`pending-dispatch-2026-12-26.md` §5 配比结论（守卫投入已在水位偏高区，7 条盲区降级为 advisory / 只登记债务）。

> **2026-12-27 波 5 收口（集成面）**：OPT-I-02（A4-02 store 时钟注入）非 channel 部分已收口——canvas / mail / policysettings storage / assets 四处 `Deps.Now` 注入（`436683f14` / `c5355227e` / `f4f41ce90` / `8d3725c91`）+ assembly 接线（`4e528ab0c`）；残余仅 `H-EXCL-02` channel 专项 `logicalmodel/store` 8 处 + `channeladmin/store` 5 处（见 `admin-handoff-2026-12-24.md` H-FOLLOW-19）。

> **2026-12-27 波 6 收口（账本 owner）**：X14–X19 定稿落账（payment 镜像 DTO 消除 / channel_id 端口形参 / 出参列表恒 `T[]` / storagequota int64 / protocol 尾巴 / 3b 其余定稿）；无新增 opt 债务变化，既有 20 条分诊结论与归属不变。
