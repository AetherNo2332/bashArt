# 前端架构守卫首版（2026-12-08）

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

**基线机制预留（下一版）**：新增 `web/scripts/architecture-baseline.json`，结构与后端 `backend/internal/architecture` 的 `Baseline` 对齐：

```json
{
  "version": 1,
  "allowances": [{ "id": "architecture:...", "max": 0, "reason": "..." }]
}
```

守卫读取该文件，按 `id` 匹配 finding：当前值超过 `max` 失败；`max` 只能下调或删除条目，新增/上调基线条目本身要在 CI 中失败（棘轮）。方向规则首版 `max` 全为 0，不加载基线文件；下一版引入规模指标时，基线文件才成为唯一允许的例外载体，不再新建第二套豁免机制。

## 8. 首版实测状态

守卫上线扫描时，`web/src/lib/workspace-route-modules.ts` 存在 20 处 `@/pages/*` 动态 import（第 6–25 行，页面预取注册表），属于规则 1 的真实违规。B1+B6 的验收命令只审计了 `lib → components` 与 `components → pages`，漏掉了 `lib → pages`。该问题已上报主 agent 裁决；守卫未为其添加任何豁免，因此当前 `bun run architecture:check` 会失败并逐条打印这 20 行。裁决方向建议二选一：把页面注册表迁出 `lib/`（如 `router/` 或 `hooks/`），或由用户明确登记为路由入口例外后再扩规则。
