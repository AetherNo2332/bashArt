# 前端架构守卫首版（2026-12-08）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：首版「冻结 132 条存量」是 `version=1` 行号条目口径；现行基线为 `version=2`、128 条 allowances（其中 4 条 `max=2`，与旧 132 条等价），身份=文件+module specifier，行号不进身份。另有 `browser-boundary-baseline.json`。
> 仍有效：三条依赖方向规则（`lib/**`/`services/**` 禁 `components|pages|stores`，`components/**` 禁 `pages/**`）与 `architecture-guard.test.mjs` 自测。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

## 1. 目标与范围

后端已有 `backend/internal/architecture/` 的 AST 守卫；前端首版只做一件事：**把 B1+B6 已经清零的反向依赖水位固化，防止回潮**。用户裁决明确首版只锁三条依赖方向，不做行数基线、函数长度、圈复杂度，也不禁 `lib → 业务 store`。

最高杠杆点在于“已经干净”：B1+B6 之后，依赖方向整改成本已经付过一次；此时把方向规则变成 CI 硬门禁，边际成本只有一条脚本，却能阻止后续所有批次的增量回潮。规模与复杂度指标在存量未收敛前会产生大量噪音，先上会逼出一张大豁免表，反而稀释方向规则的约束力。

## 2. 三条规则

| #   | 源目录                  | 禁止目标目录                |
| --- | ----------------------- | --------------------------- |
| 1   | `web/src/lib/**`        | `components/**`、`pages/**` |
| 2   | `web/src/services/**`   | `components/**`、`pages/**` |
| 3   | `web/src/components/**` | `pages/**`                  |

判定基于**目录段精确相等**，不是字符串前缀：`@/components-foo` 不会误判为 `components`。

`import type` 仍然算违规：方向违规与运行时无关，类型层面的反向依赖同样会把底层拖向表现层，且后续很容易被改成值引用。首版不做“type-only 例外”——这是下一版单独评估的题目。

## 3. 实现

- 入口：`web/scripts/architecture-guard.mjs`，纯 Node ESM、零新增依赖。
- 扫描范围：`web/src` 递归下所有 `.ts` / `.tsx`。
- 解析方式：先做等长注释剥离（保留行号），再用正则识别四类形态——`import x from`、`import type`、`import()` 动态导入、`export { } from`（含 `export * from`）。同一语句被多条 pattern 命中时按下标去重。
- 路径归一化：`@/x` 按 `tsconfig.json` 的 `paths` 映射到 `web/src/x`；`./` / `../` 相对路径以导入文件所在目录用 `node:path.resolve` 求真实落点，再 `path.relative(web/src, ...)` 取顶层目录段。裸包名、落点在 `src` 之外的路径不参与规则。因此相对路径无法绕过守卫。
- 输出：`<file>:<line>: <源目录> 不得 import <目标目录> — <imported path>`；有违规时逐条打印到 stderr 并 `process.exitCode = 1`，零违规时打印扫描文件数并 exit 0。

## 4. 豁免

- `node_modules`、`dist`（以及 `.git`、`.local`、`build`、`coverage`）目录不递归。
- `web/src/i18n/` 是纯语言数据，不参与 import 规则。
- 测试文件（`*.test.ts`、`*.test.tsx`、`.spec.*`）豁免，对齐后端 `check.go:73-81` 对 tests/testdata 的处理。`web/test/` 不在 `web/src` 下，天然不扫。
- `web/src/router.tsx` import `pages/*` 是路由入口，合法；它不在 `components/` 下，规则 3 不覆盖，无需登记例外。
- **首版没有任何文件或目录的违规豁免名单。** 发现真实违规只报告，不通过加入豁免来放行。

## 5. 接线点

- `web/package.json`：`"architecture:check": "node scripts/architecture-guard.mjs"`。脚本用 `import.meta.url` 定位 `web/` 根目录，从 `web/` 目录执行即可，不依赖调用方 cwd。
- `scripts/verification-plan.mjs`：`web(why)` 内在 `typecheck/lint/test` 之后追加 `web:architecture`（cwd `web`，`bun run architecture:check`）。因此任意命中 `web/` 的变更都会触发该检查。
- 自测：`web/scripts/architecture-guard.test.mjs`，用 `node --test` 单独运行；覆盖三条规则各违规样本、相对路径绕过、`import type`、四类 import 形态、合法方向、`router → pages`、i18n / 测试文件 / node_modules / dist 豁免、输出格式。

## 6. 首版不做的事

1. **行数 / 函数长度 / 圈复杂度**：后端有成熟实现，但前端存量尚未收敛，先上会产生大量基线条目；等 B3（project.tsx 拆解）、B4（previs 拆分）完成再冻结更干净的水位。
2. **禁 `lib → 业务 store`**：涉及 store 门面化与大量调用点迁移（B10），属于能力分包议题，不是方向守卫首版范围。
3. **type-only 例外 / 文件级豁免名单**：任何例外都需要可审计的理由和有效期，首版宁可零豁免。
4. **基线棘轮**：见下节，先预留接口不启用。

## 7. 如何新增规则与基线

**新增方向规则**：在 `RULES` 追加 `{ from, forbidden }`，并在 `architecture-guard.test.mjs` 补一条违规样本和一条合法样本。规则只按 `src` 顶层目录段匹配；若需要子目录粒度，先扩展 `resolveImportTarget` 返回完整 `relative`，再在规则里匹配路径段数组，避免退回字符串前缀判断。

**基线机制**：`web/scripts/architecture-baseline.json` 是唯一允许的例外载体，结构与后端 `backend/internal/architecture` 的 `Baseline` 对齐：

```json
{
  "version": 2,
  "allowances": [{ "id": "<相对 web/ 的文件路径>:<module specifier>", "max": 1, "reason": "..." }]
}
```

**身份 = 文件 + module specifier，额度 = `max`（该文件允许对该目标目录 import 几次）。行号不进身份**，只出现在违规输出里供人读。这是 2026-12-11 的修正：首版把行号写进 ID（`file:line:specifier`），而 `max` 语义丢失，结果在任一冻结 import 上方插一行就会让下方全部条目同时变成“陈旧条目”与“新违规”，而棘轮又不允许新增——行号平移在旧格式下**不可修复**（改行号 = 删一条 + 加一条，加一条永远失败）。

现行规则：

- 同一身份的实际次数超过 `max` → 超出部分逐条报违规；
- 实际次数低于 `max` → 判为“额度未用满”，要求把 `max` 下调到实际值（改善后必须收紧，额度不被永久占位）；
- 跨版本比较（`--base`）按身份比较额度：新增键、上调 `max` 都失败；
- `version=1`（行号 ID）只允许从 Git 基准读入，按 `file:specifier` 计数还原额度，使格式迁移本身不产生棘轮缺口；工作区基线文件必须是 `version=2`。

**身份选型理由**：行号会因任何上方编辑而漂移，而 import 的“方向”与“行号”无关。用行号区分同文件内同一 specifier 的多次 import 是真实需求（如 `audio-generation.ts` 分别 import value 与 type），但用次数上限表达比用行号表达更稳定：行号平移不再触发任何失败，新增第三次同源 import 仍会被拦住。

## 8. 2026-12-11 修正记录

`HEAD`（fec9dc30e）上守卫已红 14 条，与当次迁移无关：`bb4891be8`（`user-data-sync.ts` 头部净增 3 行 import）与 `7bd3288cf`（`canvas-sync-rebase.ts` 头部净增 1 行 import）都在守卫引入后改动了冻结 import 上方的行，导致 7 个条目整体下移，每条同时产生“陈旧 + 新违规”两个错误。两个提交都没有同步前端基线（`7bd3288cf` 只改了后端 `baseline.json`）。

同一时期 `canvas-event-consumer.ts` 的 50/51 → 66/67 是**被正确维护**的那一处（基线随迁移同步改了行号），恰好证明旧格式下只有“改 ID 的人”能通过，而跨版本棘轮又拒绝这类修改：`--base HEAD` 对那次正确维护报 2 条“基线新增条目”，对“按当前行号刷新 9 条陈旧条目”报 9 条。

修正内容：

1. `violationId` 改为 `file:specifier`，行号退出身份；
2. 基线升为 `version=2`，`max` 表示额度（128 条，其中 4 条 `max=2`，与旧格式 132 条行号条目等价）；
3. `version=1` 只在读 Git 基准时接受，按 `file:specifier` 计数还原额度；
4. 新增“额度未用满”判定，取代原先“条目消失才报陈旧”的口径。

验证：`node scripts/architecture-guard.mjs` 与 `--base HEAD` 均通过（扫描 1552 文件，冻结 132 条存量）；在 `user-data-sync.ts` 顶部插入 2 行后仍通过（旧格式报 14 条失败）；把任一 `max` 由 1 放宽到 2 时同时被“基线放宽”与“额度未用满”拦住；`node --test scripts/architecture-guard.test.mjs` 19 条通过。

## 9. 首版实测状态

守卫上线扫描时，`web/src/lib/workspace-route-modules.ts` 存在 20 处 `@/pages/*` 动态 import（第 6–25 行，页面预取注册表），属于规则 1 的真实违规。B1+B6 的验收命令只审计了 `lib → components` 与 `components → pages`，漏掉了 `lib → pages`。该问题已上报主 agent 裁决；守卫未为其添加任何豁免，因此当前 `bun run architecture:check` 会失败并逐条打印这 20 行。裁决方向建议二选一：把页面注册表迁出 `lib/`（如 `router/` 或 `hooks/`），或由用户明确登记为路由入口例外后再扩规则。
