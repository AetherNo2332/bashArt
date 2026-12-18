# web 依赖台账

**口径**：`package.json` 一律写**精确版本**（无 `^` / `~`），`bun.lock` 记录解析结果，构建可复现。
新增依赖必须过"准入四问"并在此登记；不登记即视为未裁决。

## 准入四问

1. **谁消费**：真实复用，且不携带某个业务域的私有语义（或属于全应用基础设施）。
2. **为什么不能手写**：手写会增加风险或维护面，而不是"少写几十行"。
3. **谁维护**：活跃维护的库；CLI 工具不进 `dependencies`。
4. **静态成本**：不进首屏 `modulepreload` 图；gzip 增量进 `size-baseline.json`。

## 本轮新增（2026-12-14 · P1 设计系统与外壳）

| 包 | 版本 | 消费方 | 为什么不能手写 | 维护 | 静态成本 |
| --- | --- | --- | --- | --- | --- |
| `motion` | 15.0.2 | `features/canvas/ui/**`（工作区面板、任务面板、dock、冲突条进出场） | `AnimatePresence` 的退出动画、`reducedMotion="user"` 的降级分支需要正确的挂载/卸载时序；手写 CSS 无法表达"删除前先播完"，手写 JS 会自己造一套易泄漏的动画状态机 | 活跃（framer-motion 的官方后继包），非 CLI | 只被 canvas 路由 chunk 引用，不进首屏图。**实测 +27.9KB gzip**（`canvas.[hash].js` 52,121 → 80,105）；已用 `LazyMotion features={domAnimation} strict` 替代全量 `motion.*`，比全量用法少 20.7KB（全量时另生成 `drag-measure` / `layout-fetched` / `measure` 三个 chunk 共 18.0KB） |

**motion 纪律**：动画只用 `motion` + CSS transition，不并存 `framer-motion` / `react-spring` / `dnd-kit`；整页外层 `LazyMotion(domAnimation, strict)` + `MotionConfig reducedMotion="user"`，子组件一律用 `m.*`（`strict` 会在直接 `import { motion }` 时抛错），系统偏好减弱动效时全部降级。

| 包 | 版本 | 消费方 | 为什么不能手写 | 维护 | 静态成本 |
| --- | --- | --- | --- | --- | --- |
| `@radix-ui/react-tooltip` | 1.4.4 | `shared/ui/tooltip.tsx`，全应用提示 | 无障碍（`aria-describedby`、Esc 关闭、延时聚合）与浮层定位碰撞检测 | 活跃，与既有 `@radix-ui/react-dialog` 同体系 | 随使用方 chunk 加载，不进首屏图 |
| `@radix-ui/react-dropdown-menu` | 2.2.4 | `shared/ui/dropdown.tsx`（顶栏菜单、主题/语言切换） | 焦点陷阱、方向键漫游、typeahead、`asChild` 触发器语义 | 同上 | 与 tooltip 合计把 `mount.[hash].js` 从 17,736 推到 49,342 B gzip（**+31.6KB**，含 popper/floating 定位与产品控件） |

**为什么走 Radix 而不是 AntD**：`AGENTS.md` §7.5 已裁决不引入 Ant Design；Radix 是 shadcn 体系的底层原语，与 Tailwind 4 token 一致，不引入第二套主题系统。

## 已裁决不引入

| 包 | 原因 |
| --- | --- |
| `antd` / `@ant-design/x` | §7.5 已裁决；老项目视觉靠 token 复刻，不搬组件实现 |
| webfont（Inter Variable / JetBrains Mono 字体文件） | 首屏多一次网络请求；字体栈退回系统字体（PingFang SC / Microsoft YaHei / ui-monospace） |
| `framer-motion`、`react-spring`、`dnd-kit` | 与 `motion` 功能重叠，禁止并存 |

## 版本策略

- 全部依赖精确版本（本轮从 `^x.y.z` / `"19"` 收紧）；升级必须单独一批提交并重跑 `bun run verify`。
- 新增依赖同批提交：本表一行 + `size-baseline.json` 更新 + 体积对比。

## 体积基线变更（2026-12-14 · P1）

基线 `totalGzip` **181,394 → 243,979 B gzip（+62,585 B / +34.5%）**，同批已 `bun run size:update`。逐项归属：

| 产物 | 前 → 后（gzip） | 增量来源 |
| --- | --- | --- |
| `mount.[hash].js` | 17,736 → 49,342（+31,606） | Radix dropdown-menu + tooltip（含 popper/floating 定位、focus 管理）+ 顶栏产品控件（主题/语言）+ `ThemeProvider` |
| `canvas.[hash].js` | 52,121 → 80,105（+27,984） | motion core + `domAnimation` 特性包 + 三列顶栏 / 工作区面板 / 任务面板三个新组件 + 视觉迁到 token |
| `index.[hash].css` | 5,604 → 7,280（+1,676） | 设计系统三层（`:root` 常数 / `--bc-*` light+dark / `--canvas-*` light+dark）+ `@theme inline` 工具类 + `@utility` |
| `zh-CN` / `en-US` | 1,421 → 2,152 / 1,184 → 1,798（+731 / +614） | `app.*` 12 个 key + `canvas.*` 30 个 key（顶栏、左面板、dock、任务面板） |
| `vendor-react` | 100,573 → 100,525（-48） | 无变化 |

扩容的正当性：这是 P1 第一次把"设计系统 + 双主题 + 全幅外壳 + 动效"装进产物，不是逐批漂移；motion 已按最小特性包接入（全量用法会多 20.7KB），Radix 只进了两个原子。后续若需要压回，优先手段是 P2 把视口/网格/hook 拆成按需加载，而不是退掉 token 体系。

## 体积基线变更（2026-12-14 · P2–P5 画布交互批次）

基线 `totalGzip` **243,979 → 256,317 B gzip（+12,338 B / +5.1%）**，同批已 `node scripts/size-baseline.mjs --update`。**本轮没有新增任何依赖**，增量全部是业务代码：

| 产物 | 前 → 后（gzip） | 增量来源 |
| --- | --- | --- |
| `canvas.[hash].js` | 80,105 → 90,434（+10,329） | 视口手势（滚轮/空格/中键平移、rAF 合帧）、框选、小地图（canvas 2d）、缩放控件、底部 dock、右键菜单、对齐吸附（`model/alignment`）、节点壳 + 外置标题栏 + 四角手柄 + 三态内容、图片节点壳、浮动节点面板 + 按声明生成的字段表单、创建菜单、空画布提示 |
| `zh-CN` / `en-US` | 2,152 → 3,079 / 1,798 → 2,567（+927 / +769） | `canvas.dock.*` / `canvas.create.*` / `canvas.zoom.*` / `canvas.grid.*` / `canvas.minimap.*` / `canvas.menu.*` / `canvas.node.*` / `canvas.nodePanel.*` / `canvas.a11y.*` / `canvas.empty.*` 共 102 个新 key（186 keys × 2 locales） |
| `index.[hash].css` | 7,280 → 7,506（+226） | 浮动面板与 dock 实际引用到的 `surface-float` / `z-*` 工具类落盘 |

扩容的正当性：本批把"画布真正可用"所需的交互面一次性补齐（此前只有空视口 + 单一文本节点），增量是组件与几何算法，不是依赖；后续压缩手段是把小地图/面板按需加载，而不是砍交互。