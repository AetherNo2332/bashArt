# 前端技术栈与版本策略（2026-12-14 定稿）

配套文档：`docs/gen2/frontend-greenfield-construction-standard-2026-12-14.md` §3.3（技术栈裁决，管"用什么"）、`AGENTS.md` §7.5 与 §7.10（施工纪律）。本文档管"用哪个版本、怎么升级"，是这两份的补充，不重复它们的内容。

真相源优先级：技术栈选型冲突时以 `docs/gen2` 为准；版本与升级流程冲突时以本文档为准；两者都改，同批更新 `AGENTS.md`。

---

## 0. 一页结论

- **技术栈早就定了**，不是待定项：React 19 + TypeScript strict + Vite + Tailwind 4 + Radix/shadcn + TanStack Query + Zustand + localforage + lucide + motion + zod/react-hook-form + bun。
- **版本以前没定，现在定了**：全部依赖锁**精确版本**（不带 `^` / `~` / 主版本区间），`bun.lock` 入库，CI 用 `--frozen-lockfile` 安装。
- **Vite 8 与 React 19 都能用，而且已经在用**：`web/` 当前跑的正是 Vite 8.4.3 + React 19.3.1，`bun run verify` 六项全绿。
- **"更新的 React" 不是禁区，是流程**：出现新的 major 时按 §4 走一次显式裁决，不许任何人手改 `package.json` 顺手升。
- 唯一必须提前承认的现状风险：`typescript 7.0.2` 与 `tailwindcss 4.x`、`vite 8.x`（rolldown 内核）都属于新大版本早期，回归面比老版本大，所以更需要锁版本和窄测试纪律。

---

## 1. 运行时矩阵（本机实测，2026-12-14）

| 项 | 版本 | 角色 | 约束 |
| --- | --- | --- | --- |
| bun | **1.4.2** | 唯一包管理器 + 脚本运行器 + 测试运行器 | 团队统一；`bun install` / `bun run verify` / `bun test` 是唯一入口，禁 npm/pnpm/yarn 混用产生第二份 lock |
| Node | **22.23.2** | 仅作为工具链兜底（部分 CLI 依赖 node 可执行） | 不作为运行时；CI 与本地至少 22.x |
| TypeScript | **7.0.2** | 类型检查（`tsc --noEmit`） | strict 全开；`build` 前必须先过 typecheck |
| Vite | **8.4.3** | 构建与 dev server | rolldown 内核（产物含 `rolldown-runtime`），dev 端口 5273 |
| React / React DOM | **19.3.1** | UI 运行时 | 不用 React 18 兼容层，不装 `react-18-shim` 类东西 |

`.nvmrc` / `package.json#engines` 暂不强制，但二者出现时必须与上表一致。

---

## 2. 依赖台账（精确版本）

主运行时依赖：

| 包 | 版本 | 用途 | 备注 |
| --- | --- | --- | --- |
| react / react-dom | 19.3.1 | UI | 精确锁 |
| react-router-dom | 7.x（按 lock 实测） | 路由，集中在 `app/router*` | 页面不自建守卫 |
| @tanstack/react-query | 5.x（按 lock 实测） | 服务端态 | key 必须带 user scope |
| zustand | 5.1.0 | 跨 feature UI 态 | 最小原子真源 |
| localforage | 1.10.0 | 大对象 / 草稿 / 视觉边 | 与服务端态严格分区 |
| zod | 4.6.7 | 表单与契约校验 | 与 react-hook-form 配套 |
| @radix-ui/react-* | 按 lock 实测 | 无样式原语 | 组件实现走 shadcn 范式 |
| lucide-react | 按 lock 实测 | 唯一图标源 | 禁第二套图标库 |
| motion | 15.0.2 | 唯一动效库 | 依赖准入已过：有真实消费方（P1 外壳 + 节点动效），且需 reduced-motion 降级 |

构建与开发依赖：

| 包 | 版本 |
| --- | --- |
| vite | 8.4.3 |
| @vitejs/plugin-react | 6.3.1 |
| typescript | 7.0.2 |
| tailwindcss / @tailwindcss/vite | 4.3.5 |
| happy-dom | 按 lock 实测（真挂载测试用） |
| @types/node、@types/react、@types/react-dom、@types/bun | 按 lock 实测 |

`按 lock 实测` 的项，以 `bun pm ls` 输出为准回填到 `web/package.json`，本文档不复制第二份版本表——**版本号唯一真源是 `web/package.json` + `bun.lock`**，本文档只记策略与边界，避免两处数字互相漂移。

### 2.1 新增依赖准入记录

按 §3.4，每次新增依赖同批登记四问 + 体积对比 + 消费方。版本号真源仍在 `package.json` / `bun.lock`，本节只记裁决理由。

| 依赖 | 引入批次 | 消费方 | 四问结论 | 体积影响 |
| --- | --- | --- | --- | --- |
| `@radix-ui/react-popover` | 2026-12-16 节点面板 footer 对齐老项目 | `shared/ui/popover.tsx` → 节点面板「生成设置」浮层（唯一消费方，通用外壳不带业务语义） | ①消费方真实且无业务私有语义（浮层外壳可被任何 popover 复用）；②不能手写——portal + DismissableLayer（点外面/Escape）+ Popper 定位（placement/flip/shift）手写易错且与既有 4 个 Radix 原语生态一致；③Radix 官方维护、CLI 不进 dependencies；④按需渲染不进首屏 modulepreload，落 canvas 懒加载 chunk | 主包 gzip ≈ 3.4 KB（`dist/index.mjs` 3,447 B 未压缩上界量级），落 canvas chunk；见下方体积基线欠账说明 |

**体积基线欠账说明（2026-12-16）**：`web/size-baseline.json` 停在 PR15 迁入提交 `186e139` 的旧值（canvas 95,380 B / total 262,388 B），而本文档 §6 记录的原基线更低（canvas 52,121 B / total 181,394 B）——迁入后各批（交互/外观/控件批）均未同步基线，`bun run size` 早已红。本批 popover 只是增量中的一小部分，不单独 `size:update` 把基线改大（§6 明令禁止"为过闸改基线"）。基线统一刷新留作一次显式裁决批次，届时逐项列出各批增量再更新。

---

## 3. 锁版本规则

1. `dependencies` / `devDependencies` 一律写**精确版本**（`"react": "19.3.1"`），禁 `^`、`~`、`latest`、`*`、`>=`、主版本单写（`"19"`）。
2. `bun.lock` 入库；CI 与本地一律 `bun install --frozen-lockfile`。lock 与 `package.json` 不一致即失败，不允许"就地重装"糊过去。
3. 禁 `bun update`、禁"顺手升一下"。任何版本变化必须是一次单独可见的 diff。
4. 新增依赖走 `AGENTS.md` §7.5 的"依赖准入四问"，同批提交：台账（本文档对应行）+ 体积对比 + 消费方说明。
5. 删依赖也要同批删台账行；台账与 `package.json` 出现不一致按守卫缺项处理。

为什么锁精确版本：老项目式的"能跑就行"在依赖层最先崩——同一个 lock 之外的范围写法会让两台机器装出不同 React 次版本，画布这类高交互页面出现"只在我机器上复现"的渲染问题，排查成本极高。锁版本换来的是可复现的失败。

---

## 4. 升级流程（按变更幅度分三档）

| 档位 | 例子 | 要求 |
| --- | --- | --- |
| **patch** | 19.3.1 → 19.3.2 | 可以直接提 PR，但必须同批跑 `bun run verify` 六项 + 体积对比；body 里写清"为什么这次要升" |
| **minor** | 5.1.0 → 5.2.0 | PR + 影响面说明（受影响模块、是否触碰 API）；必须过守卫与体积基线；触碰 wire 合同/序列化行为的，按"契约变更"标注并同步测试 |
| **major** | React 20、Vite 9、Tailwind 5、TS 8 | **单独一批**，不与业务改动混提交。必须产出：迁移清单（逐项 breaking change → 本项目受影响位置）、灰度结论（build + 全量窄测试 + 手工验收清单）、体积前后对比、回滚方案（回到哪个版本、哪些文件要一起回退）、本文档与 `AGENTS.md` 台账更新。用户或集成者点头才动手 |

三条硬规矩：

- **升级不是重构的掩护**。major 升级 PR 里不允许夹带目录调整、命名清理、顺手改架构——出了问题无法二分。
- **降级同样走流程**。回退到更低大版本（如 TS 7 → 5.x）要写明触发原因与已排除项，不许静默降。
- **不许"半升级"**。React 升了但 `@types/react`、`@vitejs/plugin-react`、测试库没跟，视为未完成。

---

## 5. 浏览器与语言基线

由 Tailwind 4 与 Vite 8 的公共下限决定，取交集后本项目基线：

| 浏览器 | 最低版本 |
| --- | --- |
| Chrome / Edge | 111 |
| Safari（含 iOS） | 16.4 |
| Firefox | 128 |

由此带来的自由度（不需要 polyfill、不需要 postcss 降级）：原生 CSS 嵌套、`:has()`、container queries、`color-mix()`、`oklch()`、`@property`、`Array.prototype.at` / `structuredClone` 等。

明确不支持：IE、旧版 WebView、Chrome < 111。**不写 UA 分支**，只按特性写，走 `@supports` 而不是浏览器嗅探。

移动端不在当前交付范围（画布是桌面交互形态），但 CSS 不主动依赖 hover-only，避免以后接平板时整体返工。

---

## 6. 体积预算

现状基线（`web/size-baseline.json`，2026-12-14，P0 交付时）：总量 **181,394 B gzip**。

| 产物 | 现状 | 预算上限 | 说明 |
| --- | --- | --- | --- |
| vendor-react | 100,573 B | **110 KB** | React + React DOM + 路由 + Query，已接近上限；再往里塞东西必须替换或拆 chunk |
| canvas（feature chunk） | 52,121 B | **60 KB** | 画布内核；超了优先看是否有整包引入（图标、dayjs 类） |
| mount | 17,736 B | **25 KB** | 启动与挂载 |
| index（entry） | 2,107 B | **5 KB** | 入口只做装配 |
| index css | 5,604 B | **8 KB** | token + 全局规则；组件样式走 utility |
| i18n 每语言 chunk | ~1.2–1.4 KB | **2 KB** | 按域切分，禁止全语言聚合 |
| 单个懒加载 chunk | — | **80 KB** | 超过即说明该 chunk 混入了不属于它的域 |

规则：预算是**上限**，不是目标；基线数字只允许在"确实新增了已批准能力"时上调，且上调必须写进 PR 说明并同步更新 `size-baseline.json`。**不许为了过闸把 baseline 改大**——那是把门拆了当门。

---

## 7. 校验入口（唯一，别自己拼命令）

```bash
cd web
bun install --frozen-lockfile   # 依赖可复现
bun run verify                  # i18n:check → typecheck → test → build → guard → size
```

`verify` 六项任何一项红都不算交付完成；手工验收（主题切换不 reload 不丢状态、首屏无闪烁）另算，不能用 `verify` 绿代替。

---

## 8. 已知风险与退出条件

| 风险 | 现象 | 处置 |
| --- | --- | --- |
| TypeScript 7 早期版本 | 个别类型推导/声明文件行为与 5.x 不同，可能误报 | 先在窄测试里定位；确属 TS7 缺陷则按 §4 降级流程回 5.x，并记录证据 |
| Vite 8（rolldown 内核） | 分包结果与 rollup 版本不同（已出现 `rolldown-runtime` chunk） | 以 `size-baseline.json` 实测为准，不照抄旧 rollup 时代的配置结论 |
| Tailwind 4 默认扫描 | 会把非 src 目录（浏览器 profile、临时目录）也算进去，CSS 曾从 24.58kB 涨到 29.40kB | 已修：`@import 'tailwindcss' source('../src')`，改动此处必须复测体积 |
| motion 15 体积 | 默认引入面偏大 | 只 import 实际用到的 API；体积进预算表，超线先查是否整包引入 |

---

## 9. 变更记录

- 2026-12-14：定稿。原因：P0 脚手架已跑通但 `package.json` 用的是范围写法（`"react": "19"`、多个 `^`），构建不可复现；用户追问"技术栈是否已定、Vite 8 与更高 React 能不能用"，据此把"版本策略"从空白补成可执行规则，并明确 major 升级是流程而非禁令。