# 优化粗台账总索引 · 2026-12-25

> 台账口径：每条 ≤5 行（编号 · 名称 / 现象 / 线索 / 候选扫描方式 / 状态）；分诊结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据均为只读实读，详见各簇 `triage-*.md`。优先级：P0–P2（`—` = 不成立，不排期）。

## 全局汇总

| 结论 | 条数 |
| --- | --- |
| 真问题 | 0 |
| 部分成立 | 14 |
| 不成立 | 5 |
| 需裁定 | 1 |
| **合计** | **20** |

## 台账文件与分诊产物

| 台账 | 分诊 | 簇 | 条目数 | 真问题 | 部分成立 | 不成立 | 需裁定 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| [01-graph-trust-baseline.md](01-graph-trust-baseline.md) | [triage-01-graph-trust-baseline.md](triage-01-graph-trust-baseline.md) | codegraph 图可信度基线 | 5 | 0 | 2 | 3 | 0 |
| [02-implicit-invariants-structural.md](02-implicit-invariants-structural.md) | [triage-02-implicit-invariants-structural.md](triage-02-implicit-invariants-structural.md) | 隐式不变量·结构类 | 6 | 0 | 4 | 1 | 1 |
| [03-data-and-contract.md](03-data-and-contract.md) | [triage-03-data-and-contract.md](triage-03-data-and-contract.md) | 数据与契约 | 4 | 0 | 4 | 0 | 0 |
| [04-platform-quality.md](04-platform-quality.md) | [triage-04-platform-quality.md](triage-04-platform-quality.md) | 平台质量 | 5 | 0 | 4 | 1 | 0 |
| **合计** | | | **20** | **0** | **14** | **5** | **1** |

> 附：OPT-I-04 路由授权候选分诊记录见 [route-auth-triage-2026-12-25.md](route-auth-triage-2026-12-25.md)（`G5-OBS-ROUTE-AUTH` 候选 17 条 → 公共路由 16 / 误报 1 / 真缺口 0；已升硬判 `G5-ROUTE-AUTH` + 白名单 `backend/scripts/arch/route-auth-public.txt`）。

## 逐条分诊总表

| 编号 | 结论 | 优先级 | 归属 | 分诊详情 |
| --- | --- | --- | --- | --- |
| OPT-G-01 | 部分成立 | P2 | 平台观测（codegraph 本机工具链） | [triage-01-graph-trust-baseline.md#OPT-G-01](triage-01-graph-trust-baseline.md#OPT-G-01) |
| OPT-G-02 | 部分成立 | P2 | 平台观测（codegraph 本机工具链） | [triage-01-graph-trust-baseline.md#OPT-G-02](triage-01-graph-trust-baseline.md#OPT-G-02) |
| OPT-G-03 | 不成立 | — | — | [triage-01-graph-trust-baseline.md#OPT-G-03](triage-01-graph-trust-baseline.md#OPT-G-03) |
| OPT-G-04 | 不成立 | — | — | [triage-01-graph-trust-baseline.md#OPT-G-04](triage-01-graph-trust-baseline.md#OPT-G-04) |
| OPT-G-05 | 不成立 | — | — | [triage-01-graph-trust-baseline.md#OPT-G-05](triage-01-graph-trust-baseline.md#OPT-G-05) |
| OPT-I-01 | 部分成立 | P2 | 守卫脚本（arch 观测枚举）+ 各注册表所属能力包 | [triage-02-implicit-invariants-structural.md#OPT-I-01](triage-02-implicit-invariants-structural.md#OPT-I-01) |
| OPT-I-02 | 部分成立 | P2 | 各 store 所属能力包 + foundation/clock | [triage-02-implicit-invariants-structural.md#OPT-I-02](triage-02-implicit-invariants-structural.md#OPT-I-02) |
| OPT-I-03 | 部分成立 | P2 | 守卫脚本（观测枚举）+ 对应能力包 | [triage-02-implicit-invariants-structural.md#OPT-I-03](triage-02-implicit-invariants-structural.md#OPT-I-03) |
| OPT-I-04 | 部分成立 | P1 | 守卫脚本（route→authz 边核验）+ identity/assembly | [triage-02-implicit-invariants-structural.md#OPT-I-04](triage-02-implicit-invariants-structural.md#OPT-I-04) |
| OPT-I-05 | 不成立 | — | — | [triage-02-implicit-invariants-structural.md#OPT-I-05](triage-02-implicit-invariants-structural.md#OPT-I-05) |
| OPT-I-06 | 需裁定 | — | assembly 装配根 + 守卫脚本（结构改造记账，未排施工） | [02-implicit-invariants-structural.md#OPT-I-06](02-implicit-invariants-structural.md#OPT-I-06) |
| OPT-D-01 | 部分成立 | P2 | arch 守卫脚本 + 域 store 测试 | [triage-03-data-and-contract.md#OPT-D-01](triage-03-data-and-contract.md#OPT-D-01) |
| OPT-D-02 | 部分成立 | P2 | 守卫与声明面（集成者）/ admin 枚举专项 | [triage-03-data-and-contract.md#OPT-D-02](triage-03-data-and-contract.md#OPT-D-02) |
| OPT-D-03 | 部分成立 | P2 | arch 守卫候选 + 能力包自测 | [triage-03-data-and-contract.md#OPT-D-03](triage-03-data-and-contract.md#OPT-D-03) |
| OPT-D-04 | 部分成立 | P2 | 能力包窄测 + 域评审 | [triage-03-data-and-contract.md#OPT-D-04](triage-03-data-and-contract.md#OPT-D-04) |
| OPT-P-01 | 部分成立 | P2 | audit/observability 能力包 + 守卫观察面 | [triage-04-platform-quality.md#OPT-P-01](triage-04-platform-quality.md#OPT-P-01) |
| OPT-P-02 | 部分成立 | P2 | store 层 + 守卫观察面 | [triage-04-platform-quality.md#OPT-P-02](triage-04-platform-quality.md#OPT-P-02) |
| OPT-P-03 | 部分成立 | P2 | 各域测试面 + G7 隔离构建 | [triage-04-platform-quality.md#OPT-P-03](triage-04-platform-quality.md#OPT-P-03) |
| OPT-P-04 | 不成立 | — | — | [triage-04-platform-quality.md#OPT-P-04](triage-04-platform-quality.md#OPT-P-04) |
| OPT-P-05 | 部分成立 | P2 | cmd/server 装配根 + assembly | [triage-04-platform-quality.md#OPT-P-05](triage-04-platform-quality.md#OPT-P-05) |

> **2026-12-27 波 4 登记（集成面；只登记债务，不升硬判、不设专用工程）**：OPT-D-04（A4-06）→ `admin-handoff-2026-12-24.md` **H-FOLLOW-22**（语义不变量清单 + 失败路径夹具，按 task / billing / generation / affiliate 链路拆，后续批次）；OPT-P-01（A4-07）→ **H-FOLLOW-23**（写面审计 / 事件覆盖清点，观测级缺口，后续批次）；OPT-I-01 / I-03 / D-01 / D-02 / D-03 / P-02 / P-03（A4-08）→ **H-FOLLOW-24**（7 条守卫/观测候选，维持只登记）。依据：`pending-dispatch-2026-12-26.md` §5 配比结论（守卫投入已在水位偏高区，7 条盲区降级为 advisory / 只登记债务）。

> **2026-12-27 波 5 收口（集成面）**：OPT-I-02（A4-02 store 时钟注入）非 channel 部分已收口——canvas / mail / policysettings storage / assets 四处 `Deps.Now` 注入（`436683f14` / `c5355227e` / `f4f41ce90` / `8d3725c91`）+ assembly 接线（`4e528ab0c`）；残余仅 `H-EXCL-02` channel 专项 `logicalmodel/store` 8 处 + `channeladmin/store` 5 处（见 `admin-handoff-2026-12-24.md` H-FOLLOW-19）。

> **2026-12-27 波 6 收口（账本 owner）**：X14–X19 定稿落账（payment 镜像 DTO 消除 / channel_id 端口形参 / 出参列表恒 `T[]` / storagequota int64 / protocol 尾巴 / 3b 其余定稿）；无新增 opt 债务变化，既有 20 条分诊结论与归属不变。