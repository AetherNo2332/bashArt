# Archive · 历史存档（只读参照）

> **性质**：本目录存放**已退场 / 已被取代 / 压缩迁移**的历史文档与时态记录，只读参照，不再作为现行纪律或现状来源。
> **现行入口**：稳定判据 → 根 `AGENTS.md`；当前状态 → `docs/design/gen2/Current.md`；设计定稿原文 → `docs/design/gen2/`（上级目录）。
> **归档纪律**：新历史条目（已落地 / 已结项 / 已被取代的判据 / 口径出入 / 提交哈希 / 退役平台决策）由账本 owner 追加到本目录并在下表登记一行；不修改原文判断，只前置存档头。现行文档（含 `open-decisions` / `technical-debt-ledger` / `admin-rulings` 等台账）仍留在 `docs/design/gen2/`，**不因文中出现「退役 / superseded / 已废弃」字样就归档**——那是条目级时态，不是文档级退场。

## 已归档清单

| 文件 | 原路径 | 归档原因（2026-12-25） |
| --- | --- | --- |
| `AGENTS-full-snapshot-2026-12-25.md` | 根 `AGENTS.md`（全文快照） | AGENTS.md 压缩至 10–15KB：所有「已落地 / 已结项 / 【旧·病灶】 / 口径出入 / 提交哈希 / 2026-12-2x 日期 / 当时行号指针」原样迁入本快照；判据口径以现行 `AGENTS.md` 与 `docs/design/gen2/` 原文为准，快照中的行号为当时快照、漂移即重核 |
| `creationplatform-decommission-decision-2026-12-12.md` | `docs/design/gen2/` | 退役平台（creationplatform）拆除裁决，属历史决策；消费方清单 / 能力包补口 / 不投入清单只作回溯参考 |
| `creationplatform-external-facade-decision-2026-12-12.md` | `docs/design/gen2/` | 同上：退役平台的外部门面薄层决策，属历史决策 |

## 引用约定

- 其他文档引用本目录文件时写全相对路径（如 `Archive/creationplatform-decommission-decision-2026-12-12.md`）。
- 快照内出现的提交哈希与 `文件:行` 均为**当时快照**，不是现行证据；现行证据以实读代码为准。
- 规则 id 清单不在此维护：唯一真源是 `backend/scripts/arch/rule.go` 的 `rules()` 与 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`。