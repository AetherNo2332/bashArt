# web 依赖台账

**口径**：`package.json` 一律写**精确版本**（无 `^` / `~`），`bun.lock` 记录解析结果，构建可复现。
新增依赖必须过"准入四问"并在此登记；不登记即视为未裁决。

## 准入四问

1. **谁消费**：真实复用，且不携带某个业务域的私有语义（或属于全应用基础设施）。
2. **为什么不能手写**：手写会增加风险或维护面，而不是"少写几十行"。
3. **谁维护**：活跃维护的库；CLI 工具不进 `dependencies`。
4. **静态成本**：不进首屏 `modulepreload` 图；gzip 数值**只进报告、不作闸门**（当前口径见上文「体积口径（2026-12-22 校正）」）。

## 体积口径（2026-12-22 校正）

本文档此前多处按「体积基线 = 一条会红的闸门」表述，与当前工作树不符。此节把口径改成与现实一致，**不改任何代码**。

| 事实 | 证据 |
| --- | --- |
| **体积检查脚本是 `scripts/bundle-guard.mjs`**，`bun run size` 指向它 | `web/package.json:15`：`"size": "node scripts/bundle-guard.mjs"` |
| **它查结构、不查体积数字**：B1 业务模块归属、B2 vendor 纯净、B3 入口轻壳；脚本自述「查结构（模块归属是否符合分层意图），不查体积数字」 | `web/scripts/bundle-guard.mjs:3`；规则实现 `:58` / `:77` / `:87`；输出标题「结构体检报告（数字仅体检，不判红）」见 `:120` |
| **`scripts/size-baseline.mjs` 不存在** | 全仓检索：`web/scripts/` 下只有 `bundle-guard.mjs` / `design-tokens.mjs` / `first-screen-policy.mjs` / `gen-i18n.mjs` / `guard.mjs` / `i18n-drift.mjs` / `visibility-guard.mjs` |
| **`size-baseline.json` 当前没有任何消费方** | 全仓检索只命中 markdown 文档引用，无脚本读取；`package.json` 无 `size:update` 脚本 |
| **结论** | 体积**数值只进报告、不作闸门**；体积相关的结构约束由 `bundle-guard.mjs` 承担 |

**处置**：`size-baseline.json` **保留在原地**（删除属代码面改动，不在本文档面），但本台账中所有「基线」「`size:update`」的表述一律按本节上表口径理解——它是**记录**与**报告依据**，不是闸门。若后续要恢复体积数字闸门，须先补回消费脚本并把口径写进 `docs/design/gen2/declaration-ledger.md`，不得靠改基线数值过闸。

## 本轮新增（2026-12-14 · P1 设计系统与外壳）

| 包       | 版本   | 消费方                                                              | 为什么不能手写                                                                                                                                                  | 维护                                       | 静态成本                                                                                                                                                                                                                                                                           |
| -------- | ------ | ------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `motion` | 15.0.2 | `app/providers/app-providers.tsx`、`shared/ui/spotlight-surface.tsx`、`features/creation/**`、`features/agent/**`、`features/canvas/ui/**` | `AnimatePresence` 的退出动画、`reducedMotion="user"` 的降级分支需要正确的挂载/卸载时序；手写 CSS 无法表达"删除前先播完"，手写 JS 会自己造一套易泄漏的动画状态机 | 活跃（framer-motion 的官方后继包），非 CLI | 统一 `LazyMotion(domAnimation, strict)` + `MotionConfig reducedMotion="user"`；不并存 framer-motion / react-spring / dnd-kit。 |

**motion 纪律**：动画只用 `motion` + CSS transition，不并存 `framer-motion` / `react-spring` / `dnd-kit`；整页外层 `LazyMotion(domAnimation, strict)` + `MotionConfig reducedMotion="user"`，子组件一律用 `m.*`（`strict` 会在直接 `import { motion }` 时抛错），系统偏好减弱动效时全部降级。

| 包                              | 版本  | 消费方                                              | 为什么不能手写                                                     | 维护                                         | 静态成本                                                                                                           |
| ------------------------------- | ----- | --------------------------------------------------- | ------------------------------------------------------------------ | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `@radix-ui/react-tooltip`       | 1.4.4 | `shared/ui/tooltip.tsx`，全应用提示                 | 无障碍（`aria-describedby`、Esc 关闭、延时聚合）与浮层定位碰撞检测 | 活跃，与既有 `@radix-ui/react-dialog` 同体系 | 随使用方 chunk 加载，不进首屏图                                                                                    |
| `@radix-ui/react-dropdown-menu` | 2.2.4 | `shared/ui/dropdown.tsx`（顶栏菜单、主题/语言切换） | 焦点陷阱、方向键漫游、typeahead、`asChild` 触发器语义              | 同上                                         | 与 tooltip 合计把 `mount.[hash].js` 从 17,736 推到 49,342 B gzip（**+31.6KB**，含 popper/floating 定位与产品控件） |

**为什么走 Radix 而不是 AntD（2026-12-19 最终裁定）**：明确**不引入 `antd` / `@ant-design/*`**，全站统一使用 `shared/ui` 的 Radix 原语（含真 `Select`、`Slider`、`Tabs`、`Table` 等）+ `cva` 复刻 legacy 视觉值，不引入双 reset / 双主题体系。

## 已裁决不引入 / 2026-12-19 最终裁定

| 包                                         | 原因                                                                                                                                                     |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `antd` / `@ant-design/icons` / `@ant-design/x` | **最终裁定不引入**：统一用 Radix 原语 + `cva` 补齐缺失控件，杜绝双 reset / 双主题体系                                                                   |
| `@lobehub/icons` / `@dicebear/*`           | **最终裁定不开放例外**：图标统一只用 `lucide-react` + 可配置的品牌 logo 资源（`--bc-brand-logo`）                                                       |
| TipTap / CodeMirror / Streamdown+Shiki / Recharts / Vidstack / Three+R3F / Pixi-Live2D / Excalidraw / tldraw | **暂不预装**：待对应真实业务端口落地时按需动态 `import()`，不进首屏入口 |
| webfont                                    | **已放开本地自托管**：Geist / Inter / JetBrains Mono / Noto Sans SC / Noto Serif SC 全部本地自托管，走 Vite 静态资产，不请求外部字体服务 |
| `framer-motion`、`react-spring`、`dnd-kit` | 与 `motion` 功能重叠，禁止并存                                                                                                                           |

**1:1 视觉验收基准**：定为 `legacy dark` vs `target dark`（同时保留 target 的 `light` / `dark` / `system` 三档切换）。**悬浮 Agent 球**：已裁定移除，面板通过 `Ctrl/⌘+J` 快捷键打开。

## 2026-12-19 · legacy 前端视觉框架 1:1 移植（用户指令覆盖旧技术栈裁决）

用户要求把 legacy 的字体、视觉原语、暗亮主题切换动画与第三方工具包整套对齐。新增依赖均为精确版本，`bun.lock` 同批更新：

| 包                                    | 版本  | 消费方                                                                     | 为什么不能手写 / 维护                                                            | 静态成本                                                      |
| ------------------------------------- | ----- | -------------------------------------------------------------------------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| `@fontsource-variable/geist`          | 5.3.1 | `styles.css` 全局 UI 字体栈（legacy studio sans 首选）                     | 自托管可变字体 + `font-display: swap`，不在首屏外链字体服务；Fontsource 活跃维护 | 本地 woff2 按 unicode-range 懒加载，首屏只载命中子集          |
| `@fontsource-variable/noto-sans-sc`   | 5.3.2 | 中文 UI 回退                                                               | 中文可变字体，跨平台 1:1 必要；同上                                              | 按 unicode-range 分片                                         |
| `@fontsource-variable/noto-serif-sc`  | 5.3.2 | `--font-serif-stack`（Drama / 内容标题原语）                               | 同上                                                                             | 按需命中                                                      |
| `@fontsource-variable/jetbrains-mono` | 5.3.1 | mono / 数值与任务元信息                                                    | 等宽可变字体；不能靠系统等宽保证 1:1                                             | 按需命中                                                      |
| `class-variance-authority`            | 0.7.1 | `texture-button` 变体组合                                                   | 类型安全变体矩阵，避免多张手写字符串类表                                         | 仅依赖 clsx，体积极小                                         |
| `clsx`                                | 2.1.1 | `shared/ui/cn.ts`                                                          | 条件类合并的标准小工具                                                           | 体积极小                                                      |
| `tailwind-merge`                      | 3.7.3 | `shared/ui/cn.ts`（已扩展 `text-ui/body/...` 自定义字号分组）              | 调用方 className 覆盖与冲突合并；手写易误删语义 token                            | 只在 shell/shared 包内，约十余 KB min                         |
| `tw-animate-css`                      | 1.5.0 | `styles.css` @import；Dropdown/Select 的 `animate-in/fade-in-0/zoom-in-95` | legacy Radix 浮层的进出场动画；纯 CSS keyframes，不引入第二套 JS 动画引擎        | 仅 CSS 工具类，不增加 JS runtime                              |
| `radix-ui`                            | 1.9.1 | `select.tsx` (`Select`)、`avatar.tsx` (`Avatar`，由 `app/layout/top-nav-account.tsx` 消费) | shadcn/legacy 同源原语，保留无障碍 focus/dismiss 行为                            | 单包聚合仍可 tree-shake；仅共享 UI 使用，不进 canvas 静态入口 |

`motion` 保持 15.0.2；`tw-animate-css` 只提供 CSS 动效，不并存 framer-motion。自托管字体与 tw-animate 包均为本地 @import，不触碰 `first-screen-policy` 的远程字体 / 远程 CSS 禁令。未调整 `guard.mjs`、`bundle-guard.mjs` 或任何已登记规则（规则清单的唯一真源是 `scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`，本表不复制规则 id 清单）；新增架构代码全部通过原有守卫。体积数值见 `size-baseline.json`（**该文件当前无消费方**，见上文「体积口径（2026-12-22 校正）」；本工作树原有文档提到该文件但基线工具不在本分支，本轮按真实 `vite build` gzip 结果建档并登记）。

**实测静态成本（2026-12-19 最终构建）**：`dist/assets/*.{js,css}` gzip-9 合计 **616,661 B**（JS 511,984 B / CSS 104,677 B）；自托管字体 215 个 woff2、10,899,344 B。主要增量来自 5 个 Fontsource 可变字体的 unicode-range `@font-face` 清单（本地资产，按字符分片按需下载），以及 `drama`（12,177 B gzip）和 `styles.css` 的 legacy 视觉原语；首屏 HTML 仍无远程字体、无 modulepreload 图、无新增静态入口 feature 模块。完整记录见 `size-baseline.json`（**该文件当前无消费方**；数值只作历史记录与报告口径，不构成闸门，见上文）。本文档下文是历史批次（P1/P2–P5）当时记录，不代表本轮当前总量。

## 版本策略

- 全部依赖精确版本（本轮从 `^x.y.z` / `"19"` 收紧）；升级必须单独一批提交并重跑 `bun run verify`。
- 新增依赖同批提交：本表一行 + 体积**数值**记录（当前记在 `size-baseline.json`；该文件无消费方，见下节）+ 结构体检对比（`bun run size` → `scripts/bundle-guard.mjs`）。

## 体积基线变更（2026-12-14 · P1）

基线 `totalGzip` **181,394 → 243,979 B gzip（+62,585 B / +34.5%）**，同批已 `bun run size:update`。逐项归属：

| 产物               | 前 → 后（gzip）                              | 增量来源                                                                                                          |
| ------------------ | -------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `mount.[hash].js`  | 17,736 → 49,342（+31,606）                   | Radix dropdown-menu + tooltip（含 popper/floating 定位、focus 管理）+ 顶栏产品控件（主题/语言）+ `ThemeProvider`  |
| `canvas.[hash].js` | 52,121 → 80,105（+27,984）                   | motion core + `domAnimation` 特性包 + 三列顶栏 / 工作区面板 / 任务面板三个新组件 + 视觉迁到 token                 |
| `index.[hash].css` | 5,604 → 7,280（+1,676）                      | 设计系统三层（`:root` 常数 / `--bc-*` light+dark / `--canvas-*` light+dark）+ `@theme inline` 工具类 + `@utility` |
| `zh-CN` / `en-US`  | 1,421 → 2,152 / 1,184 → 1,798（+731 / +614） | `app.*` 12 个 key + `canvas.*` 30 个 key（顶栏、左面板、dock、任务面板）                                          |
| `vendor-react`     | 100,573 → 100,525（-48）                     | 无变化                                                                                                            |

扩容的正当性：这是 P1 第一次把"设计系统 + 双主题 + 全幅外壳 + 动效"装进产物，不是逐批漂移；motion 已按最小特性包接入（全量用法会多 20.7KB），Radix 只进了两个原子。后续若需要压回，优先手段是 P2 把视口/网格/hook 拆成按需加载，而不是退掉 token 体系。

## 体积基线变更（2026-12-14 · P2–P5 画布交互批次）

基线 `totalGzip` **243,979 → 256,317 B gzip（+12,338 B / +5.1%）**，同批已 `node scripts/size-baseline.mjs --update`（**历史记录：该脚本不在当前工作树**；当前工作树没有 `size-baseline.mjs`，体积检查由 `scripts/bundle-guard.mjs` 承担，见上文「体积口径（2026-12-22 校正）」）。**本轮没有新增任何依赖**，增量全部是业务代码：

| 产物               | 前 → 后（gzip）                              | 增量来源                                                                                                                                                                                                                                            |
| ------------------ | -------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `canvas.[hash].js` | 80,105 → 90,434（+10,329）                   | 视口手势（滚轮/空格/中键平移、rAF 合帧）、框选、小地图（canvas 2d）、缩放控件、底部 dock、右键菜单、对齐吸附（`model/alignment`）、节点壳 + 外置标题栏 + 四角手柄 + 三态内容、图片节点壳、浮动节点面板 + 按声明生成的字段表单、创建菜单、空画布提示 |
| `zh-CN` / `en-US`  | 2,152 → 3,079 / 1,798 → 2,567（+927 / +769） | `canvas.dock.*` / `canvas.create.*` / `canvas.zoom.*` / `canvas.grid.*` / `canvas.minimap.*` / `canvas.menu.*` / `canvas.node.*` / `canvas.nodePanel.*` / `canvas.a11y.*` / `canvas.empty.*` 共 102 个新 key（186 keys × 2 locales）                |
| `index.[hash].css` | 7,280 → 7,506（+226）                        | 浮动面板与 dock 实际引用到的 `surface-float` / `z-*` 工具类落盘                                                                                                                                                                                     |

扩容的正当性：本批把"画布真正可用"所需的交互面一次性补齐（此前只有空视口 + 单一文本节点），增量是组件与几何算法，不是依赖；后续压缩手段是把小地图/面板按需加载，而不是砍交互。

## 2026-12-20 · V2 首页依赖清债（独立批次，无新增依赖）

依据：`docs/design/gen2/home-v2-adjudication-2026-12-20.md` §8。先扫描生产引用，再只删除生产引用为零的项目；`radix-ui`、独立 Radix 包、`motion`、`lucide-react`、Geist / Noto Sans SC / Noto Serif SC / JetBrains Mono 本地字体、`tw-animate-css` 全部保留，未引入 AntD / React Aria / DiceBear / 第二套主题或动画库。

### 删除项与生产引用证据

| 项目 | 删除前生产引用 | 处理 |
| --- | --- | --- |
| `@fontsource-variable/inter` | `styles.css` 的 `@import` 与 UI / mono 字体回退；`index.html` 启动字体栈 | 从 `package.json`、`bun.lock`、`styles.css`、`index.html` 一并删除；字体资产 215 → 208 files / 10,899,344 → 10,680,504 bytes |
| `shared/ui/prompt-suggestion.tsx` | 0（仅 `legacy-visual.test.tsx` 使用） | 删除组件与测试中对应断言 |
| `shared/ui/thinking-loader-clean.tsx` | 0（仅 `legacy-visual.test.tsx` 使用） | 删除组件、该测试夹具与 `legacy-visual.css` 的 `.ui-tlc*` / `@keyframes ui-tlc-*` |
| `shared/ui/credit-star.tsx` | 0（仅 `legacy-visual.test.tsx` 使用） | 删除组件与测试中对应断言 |
| `shared/ui/comet-card.tsx` | 0（仅 `aceternity-primitives.test.tsx` 使用） | 删除组件、测试中对应断言、`.bc-comet-*` 与 `.aceternity-comet-card` 选择器项 |
| `shared/ui/floating-dock.tsx` | 0（仅 `aceternity-primitives.test.tsx` 使用） | 删除组件与测试中对应断言 |

### 样式与验证

- `src/styles/legacy-visual.css` 归入 `@layer components`，不改 token 语义。
- `package.json` / `bun.lock` 精确移除 `@fontsource-variable/inter`；无新增依赖。
- `web/size-baseline.json` 更新为 2026-12-20 实测：JS+CSS gzip `697,157 B`（JS `592,285 B` / CSS `104,872 B`），字体 `208 files / 10,680,504 B`。旧台账 `616,661 B` 是 `feat/uiux-legacy-1to1-dsh` 在多次 main 合并前的旧分支值，不能当作同基线 delta；本次字体资产净减少 `218,840 B` / 7 个文件。
- 本批 `bun run typecheck`、`bun run guard`（911 files pass）、`bun run build`、`bun run size`（B1/B2/B3 通过）均有通过记录；测试切口为 `legacy-visual.test.tsx` 与 `aceternity-primitives.test.tsx`（清理后 3 pass / 0 fail）。
- 随后独立验证首页 V2 / 顶栏 / 后台顶栏改动（不含在本清债批次内）：最终 `web/size-baseline.json` 为 JS+CSS gzip `698,347 B`（JS `593,280 B` / CSS `105,067 B`），相对清理批次 `+1,190 B` gzip；字体保持 `208 files / 10,680,504 B`；最终 `bun run guard` 918 files 通过。

## 2026-12-20 · P2-0 收口门禁（无新增依赖）

依据：Codex 确认 `m-4dce732a8c3d` 与 P2-0 任务书；基线 `2681dd23a`（`feat/p1-home-v2`），工作分支 `feat/p2-0-p1-gate`。

- **移除退役残留**：后端 `policysettings` 删除 `ShortplayEnabled` / `KeyLibTV` / `LibTVSetting` / `DefaultLibTV` / `ValidateLibTV` 及对应种子默认与测试断言；前端删除 `shortplayEnabled` 契约/默认投影、`/plugins/eagle` 路由与 `EagleSourcePage`、`libtv` 管理配置和 i18n 文案，并重新生成 `src/i18n/generated/registry.ts`（2667 keys × 2 locales）。未新增或移除第三方依赖，`package.json` / `bun.lock` 未变。
- **删除零生产引用共享原语**：`shared/ui/{hover-border-gradient,badge,card}.tsx`、`features/creation/ui/landing/{agent-entry,template-gallery}.tsx`、`features/creation/hooks/use-template-gallery.ts` 均先经生产引用扫描为 0 后删除（测试断言同步收敛）；`shared/ui/avatar.tsx` 保留并由 `app/layout/top-nav-account.tsx` 的账户菜单真实消费（`Avatar` + `AvatarFallback`）。`radix-ui` 当前生产消费方为 `shared/ui/select.tsx` 与 `shared/ui/avatar.tsx`；`class-variance-authority` 仅 `shared/ui/texture-button.tsx`；`motion` 消费方不含已删除的 `hover-border-gradient`。
- **构建基线（2026-12-20 实测）**：`bun run build` 后 `dist/assets/*.{js,css}` 按 gzip level 9 统计，JS+CSS 合计 `699,246 B`（JS `594,377 B` / CSS `104,869 B`），字体 `208 files / 10,680,504 B`。相对上一版首页 V2 基线 `698,347 B` 为 `+899 B`（JS `+1,097 B` / CSS `-198 B`），主要来自游客认证绑定、切号重置与顶栏 Avatar 消费；没有新增依赖，也没有放宽体积或守卫门禁。`web/size-baseline.json` 已同步为按真实构建结果记录的当前值。
- **测试台账**：`bun run i18n:check`、`bun run typecheck`、`bun run guard`（913 files pass）、`bun run build`、`bun run size`（B1/B2/B3 通过）均通过；Go `go test ./capability/policysettings/... ./modules/canvas/... ./assembly/...` 全过。Web 新增窄测覆盖游客不发 `GET /api/canvases`、已登录真实 `accountScope`、切换账号重置重拉、401/403 分类。全量 `bun run test` 的隔离失败与修复合账见交付报告（本地 Bun 1.3.9 不识别 `--isolate`，跨文件 happy-dom/mock.module 泄漏会在全量并发下互相污染；各真实缺陷已按单文件隔离复核）。

## 2026-12-21 · 登录侧栏 ASCII 点阵动画轮换（用户直接指令：使用开源字符艺术库）

- 用户直接要求在登录侧栏放整块好看的字符/点阵动画并轮换不同动画，明确可使用 ascii.rest 仓库里的最佳实践；本条覆盖此前"UI 动效只用 motion + CSS"的一般口径仅限该装饰动画。它是字符画**内容**渲染，不引入第二套 UI 动画/状态库，也不接管页面转场、浮层或手势动效。
- 消费方只有 `app/auth-scene/`：`hooks/use-ascii-stage.ts` 并行懒加载 5 个作品帧函数并绘制到侧栏 canvas（64 列等宽，作品按各自 meta 网格居中 + 本页慢闪星点铺四周；24 fps 节流、卸载清理 rAF/ResizeObserver）；`ui/ascii-brand-stage.tsx` 负责整块侧栏铺底、reduced-motion/失败退回静态点阵；`features` 业务域零引用。
- 轮换顺序与时长：`galaxy → aurora → jellyfish → fireworks → starfield`，每 **10 秒**切换一次，**760ms 交叉淡入淡出**（旧作继续走完过渡后由新作完全覆盖），50 秒一轮回；首帧从 25% alpha 淡入。五个作品均来自 ascii.rest 包（MIT）。
- 选型过程：先试过 `whale`（浮出、喷气、拱背、尾鳍潜入，静态停留较久），浏览器实看"变化不够明显"后改 `galaxy` 并应要求扩展为五作轮换。另试过把虎鲸视频帧用 `ascii.rest/kit` 的 `drawing()` 转逐帧字符（88 帧、71×28）；噪点重且增大产物，用户澄清只需好看的点阵动画后全部删除，无残余数据/脚本/依赖。

| 包 | 版本 | 消费方 | 为什么不能手写 | 维护 | 静态成本 |
| --- | --- | --- | --- | --- | --- |
| `ascii.rest`（仅 `pieces/{galaxy,aurora,jellyfish,fireworks,starfield}` 五个子路径） | 0.4.0 | `app/auth-scene/hooks/use-ascii-stage.ts` | 五个作品都是已编排好的字符动画（旋转星系、极光、脉动水母、烟花、星流），手写同质量需要另造整套字符艺术与运动节奏；页面只做居中落位、星点背景与轮换 | 活跃开源项目（ascii.rest，245 pieces，TypeScript strict，MIT，作者 bas3line，npm 0.4.0） | 无运行时依赖（peer `react >=18` 已满足）；五个懒加载 chunk 合计 **11,428 B raw / 6,276 B gzip**（galaxy 1003 / aurora 1155 / jellyfish 1560 / fireworks 1757 / starfield 801 B gzip），不进首屏入口/预载图；不新增 UI 动画库 |

- `package.json` 精确版本 `ascii.rest: 0.4.0`；`bun.lock` 已登记（resolved + integrity）；`THIRD_PARTY_NOTICES.md` 收录 MIT 全文并逐项列出五个作品与作者。
- 接入遵守既有限制：只在无登录视频/海报且非 reduced-motion 时启用；`useReducedMotion` 为真或任一路加载失败时渲染静态点阵占位，不阻断登录表单；`aria-hidden=true`（装饰动画）；rAF/ResizeObserver 在卸载时清理；无 setInterval/自递归 setTimeout（G37 不触发）。
- 体积基线（`bun run build` 后 gzip level 9，2026-12-21，branch `preview/pr44-pr45`）：JS+CSS 合计 **745,101 B**（JS **639,215 B** / CSS **105,886 B**），字体 208 files / 10,680,504 B 不变。相对 `size-baseline.json` 上一版记录的 699,246 B 为 **+45,855 B**（JS +44,838 / CSS +1,017）；覆盖 PR #44 首页/登录弹窗视觉、PR #45 admin 接线与本次五段字符动画，并非单一依赖增量；轮换相对单 galaxy 版（739,530 B）增 **+5,571 B**（五个作品 chunk 共 6,276 B 减去被合并/共享的 galaxy 等与 auth-scene 代码变化，整体以实测为准）。

## 2026-12-23 · 管理员设置面 B3 / 前端守卫 · 本轮无新增依赖

依据：`docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-13；`docs/design/gen2/admin-settings-capability-policy-2026-12-23.md`。本轮**没有新增任何依赖**（`package.json` / `bun.lock` 未变）。

- **前端守卫验证（2026-12-23 实测）**：`node scripts/guard.mjs` 通过（1077 文件）；`bun test scripts/guard.test.ts` 44 pass / 0 fail。新增硬判规则 G43 / G44（管理员配置注册表完整性、管理员策略入口冻结）已登记并带夹具（提交 `bc5a02517`；该提交同时混入 10 个 `backend/capability/identity/**` 文件，见 OD-2026-12-23-13 关联提交）。
- **关联**：OD-2026-12-23-13 / B4。B4（提交 `a0bc94c7a`）删除 `runtime_policy` 页/键与 `mapperFor` 的 `runtime_policy` 分支后，`web/scripts/guard.mjs` 的 `ADMIN_POLICY_ENTRY_LEGACY` 已为 `new Set()`；`ADMIN_POLICY_MAPPER_LEGACY` 曾余 5 个 key（`storage.system`、`allow_user_s3`、`auto_refund_enabled`、`response_interception`、`site_appearance`），这些 key 的形状元数据已下沉到能力包（`src/capabilities/policysettings/policy.ts` 四个键、`src/capabilities/billing/policy.ts` 的 `auto_refund_enabled`），`mapperFor` 与其 5 个 mapper 常量随之删除，`ADMIN_POLICY_MAPPER_LEGACY` 现为 `new Set()`——`mapperFor` 里出现任何 key→形状分支即红。
