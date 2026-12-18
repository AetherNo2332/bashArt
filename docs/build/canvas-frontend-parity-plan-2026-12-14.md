# Canvas 前端对齐方案（老项目效果 → 新基座）

> **性质**
>
> ：施工方案，不是设计重述，也不是迁移清单。目标是把老项目画布
>
> **看得见的效果与交互**
>
> 在新基座上复刻到 "用户认得出是同一个产品"，
>
> **不搬**
>
> 它的组件目录、状态模型、Host 与 AntD 体系。
> **证据**
>
> ：
>
> `docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`
>
> （255 行，文件路径 + 行号级测绘，只读侦察，未改老仓库）。本文所有 "老项目怎么做" 都能回溯到那份笔记。
> **前置事实**
>
> ：老项目 
>
> `web/`
>
>  是
>
>  Vite 8 + React 19
>
>  \+ 
>
> **AntD 6**
>
>  \+ 
>
> `@ant-design/x`
>
>  \+ excalidraw + tldraw + leafer + three/fiber + pixi/live2d + mediapipe + ffmpeg + tiptap + vidstack；新基座是 Radix + shadcn + Tailwind 4，
>
> **已裁决不引入 AntD**
>
> 。所以能搬的是 token、布局、尺寸、交互规则与文案，不能搬组件实现。



***

## 1. 结论：能到什么程度



| 档位              | 内容                                                                                                                                                                                                    | 说明                                        |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| **可以 1:1**      | 设计 token（字体 / 间距 / 字号 / 圆角 / 阴影 /z 序 / 动效）、深色主题、外壳布局（顶栏三列、左侧 56px 轨 + 320px 展开、底部长条 dock、右下小地图、右上任务面板位）、视口手势与缩放范围、三种网格、缩放控件、小地图、连线绘制规则、节点外壳（12px 圆角、24px 外置标题栏、四角手柄、选中描边）、空态 / 加载 / 失败三种节点内容、右键菜单、快捷键 | 全是 "视觉 + 规则"，不依赖老状态模型                     |
| **只能近似**        | 媒体播放（老项目 Vidstack → 先用原生 `video/audio`）、富文本编辑（tiptap → 先 textarea）、动效（老项目 `motion/react` 43 处 → 先用 CSS transition，是否引库见 §8 D1）                                                                        | 形似而非逐帧一致，需要你点头接受                          |
| **要等后端 / 本批不做** | 生成链路（模型选择、数量、生成、积分）、任务面板真实数据、历史与版本、资产库与素材架、上传、分享、协作层与 agent HUD、短剧侧栏数据、鉴权壳                                                                                                                            | 见 §7 缺口登记                                 |
| **明确不做**        | 脚本节点、批量表、角色卡、全景、markdown/svg/html 节点、previs/3D、leafer 图形层、excalidraw/tldraw 绘图内核、世界引擎                                                                                                                 | 老项目这些能力本身超出 canvas2 首批节点；复刻它们等于复刻一个 3D 引擎 |

**一句话**：**壳、视口、节点外观、面板骨架、快捷键可以做到 "一眼是同款"；生成与协作类功能只能做 "骨架 + 缺口提示"，真正跑通要等外协后端。**



***

## 2. 设计系统：先落 token，一切按 token 走

老项目的视觉不是 "随手写的 className"，是 `globals.css` 里一套变量 + `lib/canvas-theme.ts` 一套画布色板。**我们原样移植这两份变量**（值可照抄，机制换成我们的 `styles.css` + CSS 变量），组件全部按变量取值，禁止散落 `#181818` 这类字面量。



| 组       | 关键值（老项目）                                                                                                                                                                                                             | 落点                               |
| ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------- |
| 字体      | `--font-sans`: Inter Variable → PingFang SC → Microsoft YaHei；`--font-mono`: JetBrains Mono                                                                                                                          | `styles.css` `@theme`            |
| 间距      | 4px 栅格：`--space-0/1/2/3/4/5/6/7/8/10/12/16/20/24` = 0/4/8/12/16/20/24/28/32/40/48/64/80/96                                                                                                                           | 同上                               |
| 字号      | `--fs-nano 7`、`--fs-label 11`、`--fs-caption 12`、`--fs-ui 13`、`--fs-body 14`、`--fs-heading 16`、`--fs-title 22`、`--fs-display 32`；`--lh-body 1.65`、`--lh-heading 1.3`；字重只用 400/500/600                                 | 同上                               |
| 圆角      | `--r-xs 4`、`--r-md 8`、`--r-lg 12`、`--r-2xl 16`、`--r-full 9999`                                                                                                                                                       | 同上                               |
| 阴影      | `--shadow-xs/sm/md/lg/xl/2xl` + `--elevation-*`（hairline/card/overlay/panel）                                                                                                                                         | 同上                               |
| z 序     | node 10 / node-active 20 / toolbar 30 / node-toolbar 50 / panel 60 / panel-floating 80                                                                                                                               | 同上                               |
| 浮层安全区   | `--canvas-inset-x/y 16`、`--canvas-topbar-h 64`、`--canvas-topbar-offset`、`--canvas-dock-popover-offset 50`                                                                                                            | 同上                               |
| 节点      | `--node-radius 12`、`--node-header-height 24`、`--node-title-fs 11`、`--node-badge-fs 10`、`--node-type-strip-width 3`                                                                                                   | 同上                               |
| 面板 / 弹窗 | `--panel-radius 16`、`--canvas-panel-width min(332px, 100vw-24px)`、`--canvas-sidebar-width 232`、`--modal-radius 12`、`--modal-width-compact/standard/wide 480/640/920`、`--modal-overlay-opacity 0.5`                   | 同上                               |
| Dock    | 图标 32px / 带标签 36px、`--dock-blur 24px`、item 圆角 8（带标签 12）                                                                                                                                                              | 同上                               |
| 动效      | `--motion-dur-instant/fast 150`、`base/enter 200`、`slow 250`；`--motion-ease-out cubic-bezier(.22,1,.36,1)` 等 5 条                                                                                                      | 同上                               |
| 画布色板（暗） | 线 `#737373`、beam `#e5e5e5`、底 `#000`、点线 `rgba(255,255,255,.32)`、选中填充 `rgba(255,255,255,.12)`、节点填充 `#181818`、面板 `#141414`、描边 `rgba(255,255,255,.12)`、active 描边 `#f1f1f1`、文字 `#ededed`、muted `#a3a3a3`、danger `#fb7185` | `features/canvas/model/theme.ts` |
| 画布色板（亮） | 线 `#a3a3a3`、底 `#f0f0f0`、节点填充 `#fff`、描边 `#e2e4e8`、active 描边 `#111827`、文字 `#111827`                                                                                                                                    | 同上                               |
| 节点类型色   | image 琥珀 `oklch(.75 .15 75)`、video 品红 `.65 .22 350`、text `.45 .02 250`、audio `.7 .13 220`、script 紫 `.6 .18 300`、drawing 赭石 `.65 .12 55`、frame 翠绿 `.7 .15 155`                                                        | 同上                               |
| 背板 tint | 7 套 `[data-frame-color]`：blue/green/violet/amber/rose/teal/slate，1.5px tint 60% 边框 + 8% 底                                                                                                                            | P3 再落                            |

**深色与浅色都要，且全应用一套**：老项目把 dark 写死在 `index.html`（两个 theme store 的 `setTheme` 都是空操作）。**我们不照抄这一点**——2026-12-14 裁决：新项目从第一天就是**统一设计系统 + 深浅双主题**（`light` / `dark` / `system`），canvas 与项目其他前端共用同一套 token 与 `shared/ui`，canvas 只额外拥有 `--canvas-*` 前缀的画布语义变量（线色、节点填充、点阵色），不得自建第二套变量或局部主题。

双主题落点：



| 项        | 规则                                                                                                                                                                                                 |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| token 归属 | `web/src/styles.css` 单文件：`:root`（light）、`.dark`（dark）、`@theme` 导出；canvas 语义变量同文件 `--canvas-*` 段                                                                                                    |
| 主题状态     | `app/providers/theme-provider.tsx` 唯一实现：`light/dark/system` 三档，`system` 走 `matchMedia('(prefers-color-scheme: dark)')` 监听，持久化 `bashcanvas:theme`，非 React 读取器（首屏、画布层）只读 `documentElement.classList` |
| 防闪       | `index.html` 内联 paint 前脚本：读持久化值 → 设 `class="dark"` → 再挂 React；不允许 "先白后黑"                                                                                                                           |
| 禁止       | 组件里出现 `dark:` 以外的手写主题分支、`data-theme` 与 `.dark` 两套并存、画布自建 `use-canvas-theme-store`（老项目那套是单主题遗留，不要带过来）                                                                                               |
| 验收       | 切换主题不 reload、不丢画布状态（未提交草稿、视口缩放、选中集合保留）；`prefers-color-scheme` 变更时 `system` 档跟随；两套 token 同名同义，缺一组即守卫红                                                                                               |



***

## 3. 外壳布局（1:1 复刻）



```
┌──────────────────────────────────────────────────────────────┐
│ CanvasTopBar   3 列 grid [1fr_auto_1fr]，高 64px，px-16/20    │
├────────┬─────────────────────────────────────────────────────┤
│ 轨 56  │  视口（世界层 translate3d + scale，0.05–2）           │
│ +展开  │    ├ 节点层（z-10/20）                               │
│ 320    │    ├ 连线层                                          │
│        │    ├ 框选/对齐线层                                   │
│        │    └ 右下：小地图 240×160                            │
│        │  底部居中：FloatingDock（图标 32 / 带标签 36）        │
└────────┴─────────────────────────────────────────────────────┘
右上：活跃任务面板（宽 min(332px,100vw-24)，圆角 16，blur-2xl）
```

逐块口径：



| 块         | 老项目事实                                                                                                                                                                                                                                            | 新基座落点                                                                |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------- |
| 顶栏        | 绝对定位 `inset-x-0 top-0`，高 `--canvas-topbar-h`，3 列 grid；左簇 = 菜单（视图切换 / 主页 / 画布 / 新建 / 删除 / 保存 / 版本 / 导入 / 搜索 / 撤销 / 重做）+ 标题（可改名，`max-w-[min(280px,42vw)]`）+ 项目上下文 + 同步图标；中 = "画布 / 资产" 胶囊轨道（`hidden xl:flex`）；右 = 搜索 / 第三方导入 / 积分 / 专注 / 短剧进度 / 分享 | `app/layout/app-shell.tsx` + `features/canvas/ui/canvas-top-bar.tsx` |
| 左面板       | 轨道 56px（`--space-16 - --space-2`），4 个 tab（节点 / 素材库 / 任务 / 历史）+ 底部折叠；展开 320px，材质 `blur(22px) saturate(140%)`、72% 填充、`r-2xl`、外边距 8                                                                                                                 | 同上，`canvas-workspace-panel.tsx`                                      |
| 短剧侧栏      | 折叠 44px / 展开 232px，`h-12` header                                                                                                                                                                                                                 | 缺口 G-11，先不建                                                          |
| 底部 dock   | 居中，`bottom-[--canvas-inset-y]`，材质 `canvasDockStyle(theme)`；条目见 §4                                                                                                                                                                                | `canvas-toolbar.tsx`                                                 |
| 任务面板      | 右上浮动，`z-panel-floating`，`blur-2xl`，header 32px 圆角瓷砖内 `ListTodo`，可折叠，列表 `max-h min(70vh,520px)`                                                                                                                                                   | 骨架可做，数据见 G-03                                                        |
| 缩放条 / 小地图 | 左下缩放条（小地图 / 适配 / 整理 / 连线开关 / 减 / 百分比 / 加 / 快捷键），右下小地图 240×160                                                                                                                                                                                    | `canvas-zoom-controls.tsx`、`canvas-mini-map.tsx`                     |



***

## 4. 视口、手势、连线（规则照抄，实现重写）



| 项    | 老项目规则                                                                                               | 新基座要求                                                    |
| ---- | --------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| 缩放   | 滚轮 `Math.pow(1.1, -deltaY/72)`；触控板 pinch `delta 24`；`ctrl/meta` 视为 pinch；夹取 **0.05–2**              | `use-canvas-viewport.ts` 重写，公式照抄，常量进 `model/viewport.ts` |
| 平移   | 空格按住或中键拖拽；输入框 / 可编辑区跳过                                                                              | 同上                                                       |
| 框选   | 拖动阈值 `4/k`；`alt` 减选、`shift/meta/ctrl` 多选                                                            | P4                                                       |
| 对齐线  | 吸附阈值 **7px 世界坐标**（`7/k` 屏距），三档 X 左 / 中 / 右、Y 上 / 中 / 下                                              | P4                                                       |
| 网格   | 三模式 dots (24px)/lines (32px)/blank；间距按 `[2/3,4/3)` 翻倍折叠；CSS 渐变绘制，出血 64px；opacity dots .62 /lines .4 | P2，**不要 canvas 绘制**                                      |
| 缩放档  | 1:1、适配内容（padding 88，max 1）、适配选中（max 1.25）、步进 0.1、提交防抖 120ms                                         | P2                                                       |
| 小地图  | 240×160 canvas 绘制，视口框可拖                                                                             | P2                                                       |
| 连线   | 三次贝塞尔（源右中 → 目标左中，曲率 \`max (                                                                         | dx                                                       |
| 快捷键  | `Mod ±/0/1/2/3`、`Mod+S/F`、`Shift+Mod+F`、`Alt+L`、`?`、`Mod+Z/Y`、`Mod+A/C/V`、`Delete/Backspace`、`Esc`  | P4，一处 `use-canvas-keyboard.ts`                           |
| 右键菜单 | 224px 宽；复制 / 创建副本 / 删除 / 复制文本 / 复制媒体地址；无层级上移、无 Alt 拖拽复制                                             | P4                                                       |



***

## 5. 节点外观（先 `text`，再媒体）



| 项       | 老项目事实                                                                                                          | 新基座要求                         |
| ------- | -------------------------------------------------------------------------------------------------------------- | ----------------------------- |
| 外壳      | `rounded-[--node-radius]`(12)，固定 1px 透明边框防抖动；媒体节点背景透明、其余 `node.fill`；选中 1px `activeStroke`；hover 抬阴影           | 全部按 token                     |
| 外置标题栏   | 节点**上方** 24px（`h-6`），图标 12px + `--node-title-fs`；`scale < 0.35` 隐藏；逆缩放保持屏显尺寸                                   | 同                             |
| 手柄      | 仅 **4 角**，命中区 28px、外偏 14px，光标 `nwse/nesw`；无边缘、无旋转                                                              | 同                             |
| 默认尺寸    | text 340×240、image/video 720×405、audio 340×120、drawing 440×300、frame 760×520、submap 920×360                    | 进 `model/registry.ts`，与字段声明分离 |
| 最小尺寸    | 默认 220×160；媒体 420×236；submap 640×260；video 始终锁比例；image 锁比例可关                                                   | 同                             |
| 图标与空态   | image `ImageIcon` / video `Film` / audio `AudioLines` / text `Type`；空态文案老项目硬编码中文（我们走 `t()`）                    | 同                             |
| 状态内容    | Loading（阶段 + 耗时 + 三步进度）、Error（重试 / 重新保存 / 重新生成）、moderation `ShieldAlert`、断网 `CloudOff`、`UnknownNodeContent` 兜底 | P3，文案进 `messages/`            |
| 背板 tint | 7 色 `[data-frame-color]`，`:before` 1.5px 60% 边框 + 8% 底                                                         | P3，`frame` 节点                 |

**不做**：script /batch-table/character /panorama/markdown /svg/html 的专用渲染，previs 与 3D。



***

## 6. 面板与弹窗（骨架先做，功能留缺口）



| 块            | 老项目事实                                                                      | 本轮口径                                                            |
| ------------ | -------------------------------------------------------------------------- | --------------------------------------------------------------- |
| 节点设置         | **没有右侧属性抽屉**，走浮动 overlay /popover/ Modal                                   | 浮动 `CanvasNodePanelOverlay` 形态；宽度按老 composer `clamp(节点宽×k×1.5, 680, 920)`（2026-12-15 改判，取代本节原 320–640；见 `canvas-node-chrome-parity-2026-12-15.md` §1）。几何字段不进面板 |
| 提示词面板        | 正文 mention 文本域 + 参考素材架 + 数量 + 生成按钮；头部 mention（风格 / 九宫格 / 特效 / 运镜）+ 预设 + 润色 | 只做文本域 + 数量 + 生成按钮（**disabled + 缺口说明**），素材架 / 预设 / 润色为 G-05/G-01 |
| 类型设置 popover | image/video/audio/camera/portrait 五个                                       | 按字段声明生成表单，字段没定的不画                                               |
| 放大编辑         | antd Modal，最小 560×320，最大视口 −24                                             | 用我们的 `Dialog`，尺寸照抄                                              |
| 历史抽屉         | 右抽屉 **460px**，搜索 / 过滤 / 清空                                                 | 壳可做，数据 G-04                                                     |
| 快捷键面板        | 宽 `min(860px, 100vw-24px)`                                                 | P4                                                              |
| 弹窗壳          | `studio-modal` / `studio-drawer`，`destroyOnHidden`，去重复内边距                  | `shared/ui/dialog.tsx` + 一个 `AppModal` 等价物                      |
| toast        | antd `App.useApp().message`                                                | 已有 toast 位，按 token 重画                                           |



***

## 7. 缺口登记（只记录，不实现）



| ID   | 缺什么                                                             | 现状                            | 临时降级                     | 解除条件                               |
| ---- | --------------------------------------------------------------- | ----------------------------- | ------------------------ | ---------------------------------- |
| G-01 | 生成提交（`POST /tasks`）与冻结、fingerprint                              | 后端外协未定                        | 生成按钮 disabled + 文案 "待接入" | 外协交付 task 提交合同                     |
| G-02 | 模型目录与能力（比例 / 时长 / 数量候选）                                         | 无 `ModelCatalog`              | 只显示已声明字段，不给候选            | 外协给 `logicalmodel`/`generation` 接口 |
| G-03 | 任务进度 / 额度 / 取消                                                  | 无                             | 任务面板不显示条目                | 外协 task 查询接口                       |
| G-04 | 历史与版本                                                           | 我们的 `read.History` 有域内实现，外协未接 | 抽屉显示 "暂无历史"              | 外协接 history 端点                     |
| G-05 | 资产库、素材架、上传、取 Blob                                               | 无 `assets`                    | 不显示素材入口                  | 外协 assets 合同                       |
| G-06 | 鉴权与路由壳（`RequireAuth`）                                           | 无登录                           | 本地直进画布路由                 | 外协 auth                            |
| G-07 | 分享、协作层（presence）                                                | 不做协同                          | 无入口                      | 不在本项目范围                            |
| G-08 | agent 面、HUD、助手面板                                                | agent 面形状先定未接                 | 无入口                      | agent 批次                           |
| G-09 | 媒体播放 / 抽帧 / 转码（Vidstack /ffmpeg）                                | 未引依赖                          | 原生 `video`/`audio` 播放    | 依赖准入通过                             |
| G-10 | 富文本（tiptap）                                                     | 未引依赖                          | `textarea`               | 依赖准入通过                             |
| G-11 | 短剧侧栏（设定 / 分集 / 成片）                                              | 无 drama 域                     | 不建                       | drama 批次                           |
| G-12 | 未做节点类型（script/batch-table/character/panorama/markdown/svg/html） | canvas2 首批不含                  | 添加菜单里不出现                 | 后续批次                               |
| G-13 | 6 语言、切语言 reload                                                 | 我们 2 语言 + 无 reload（已裁决）       | 保持无 reload               | 不回退；按需扩语言                          |
| G-14 | 动效库 `motion/react`（老项目 43 处）                                    | **已裁决引入（2026-12-14）**         | P1 接入，进依赖台账与体积基线         | 已解除                                |



***

## 8. 开工前决定（2026-12-14 已裁决）



| #  | 问题                                       | 裁决           | 落地要求                                                                                                                   |
| -- | ---------------------------------------- | ------------ | ---------------------------------------------------------------------------------------------------------------------- |
| D1 | 是否引入 `motion`（`motion/react`）做面板进出与手势动效？ | **引**（用户拍板）  | 依赖准入四问照走：进依赖台账与体积基线；动画只用 `motion` + CSS，不引第二套（framer-motion /react-spring/dnd-kit 一律不引）；`prefers-reduced-motion` 下全部降级 |
| D2 | 节点设置从 "右侧 inspector" 改成 "浮动 overlay"？    | **改**（按建议）   | `ui/node-inspector.tsx` 拆成 `node-panel-overlay.tsx`（浮动，320–640 宽，`--panel-radius`），P5 一次改完，不留两套面板                      |
| D3 | 媒体节点先只做图片，视频 / 音频等 G-09？                 | **先图片**（按建议） | 视频 / 音频节点给静态封面 + 播放占位，按钮 disabled 并标缺口；`<video>/<audio>` 原生只在 G-09 解除后接                                                |



***

## 9. 施工批次（可直接排进派发单）



| 批              | 内容                                                                                                                                                                             | 写域（文件级）                                                                                                                                                                                                                                                    | 验收信号                                                                                                                    | 依赖   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | ---- |
| **P1 设计系统与外壳** | 统一 token（light/dark 两套 + `--canvas-*`）、主题 provider 与防闪、`shared/ui` 基础件（button/dialog/input/textarea/tooltip/dropdown 按 token 重画）、`motion` 依赖接入、顶栏三列、左面板轨 + 展开、底 dock 位、右上任务面板位 | `web/src/styles.css`、`web/index.html`（paint 前脚本）、`app/providers/{theme-provider,app-providers}.tsx`、`app/layout/app-shell.tsx`、`shared/ui/*`、`features/canvas/ui/{canvas-page,canvas-top-bar,canvas-workspace-panel}.tsx`、`features/canvas/model/theme.ts` | 切换 light/dark/system 不 reload、不丢画布状态；首屏无主题闪烁；两套 token 同名同义；结构与老项目一致（64px 顶栏、56px 轨）；无硬编码色值（guard 拦）；`motion` 进依赖台账与体积基线 | 无    |
| **P2 视口**      | 手势、缩放 0.05–2、三网格、缩放控件、小地图                                                                                                                                                      | `hooks/use-canvas-viewport.ts`、`ui/{canvas-viewport,canvas-zoom-controls,canvas-mini-map,grid}.tsx`、`model/viewport.ts`                                                                                                                                    | 滚轮 / 空格 / 框选可用；网格三模式切换；小地图比例正确；缩放在 0.05–2 夹取                                                                            | P1   |
| **P3 节点壳**     | 外壳、外置标题栏、四角手柄、选中 / 悬停、状态内容、`text` 内容                                                                                                                                           | `ui/{canvas-node,node-shell,node-header,resize-handles,node-status-content,text-node}.tsx`、`model/registry.ts`                                                                                                                                             | text 节点可拖拽缩放（锁比例规则正确）；`scale<0.35` 标题隐藏；空 / 加载 / 失败三态可见                                                                 | P2   |
| **P4 交互**      | 选择、对齐线、拖拽、右键菜单、快捷键、删除                                                                                                                                                          | `hooks/{use-canvas-selection,use-canvas-keyboard,use-canvas-node-drag,use-canvas-alignment}.ts`、`ui/{context-menu,selection-layer}.tsx`                                                                                                                    | 7px 吸附；`Mod+0/1/2/3` 与 `Delete` 生效；右键菜单 224px                                                                           | P3   |
| **P5 面板**      | 浮动节点面板、属性表单（按字段声明生成）、提示词面板壳、历史抽屉壳、快捷键面板                                                                                                                                        | `ui/{node-panel-overlay,node-prompt-panel,node-settings-popover,history-drawer,shortcuts-modal}.tsx`、`messages/*`                                                                                                                                          | 面板尺寸 / 圆角 / 材质对齐；生成按钮 disabled 且有缺口文案；无字段声明外的输入                                                                         | P4   |
| **P6 等后端**     | 任务面板数据、同步状态、历史、资产、分享                                                                                                                                                           | 由后端合同决定                                                                                                                                                                                                                                                    | 每接一个缺口，删掉一条 G-xx                                                                                                        | 外协合同 |

**每批纪律**：`bun run verify` 六项全绿 + 守卫零豁免；改一个子模块不牵动其他（`git diff` 前缀）；未验证项写 "未验证"。

**结构性硬门（每批都查，2026-12-14 加，同日改判）**：

- **单一职责，不是限行数**：老项目 `project.tsx`（3971 行）的病根是**一个文件混了几种职能**——页面装配 + Provider 编排 + 左面板/短剧侧栏条件 + 编辑器外壳 + 视口 + 节点渲染 + 手势快捷键 + 取数同步。所以本项目只拦"职能混用"，不设行数闸门（行数是体温计，不是病）：一个文件只属于六层中的一层；JSX 不与自己不配对的职能共现（IO、全局事件监听、状态仓创建、`z.object` 校验、文案表）；页面文件只做装配。完整判据与守卫落点见 `AGENTS.md` §7.10。
- **拆分按不变量**：判据是"这里有哪几条互不相干的能力/失败语义"，不是"切到多少行"。禁止拆成 `components/`、`helpers/`、`part2` 碎片群。老项目 `project.tsx` 里的顶栏 / 左面板 / 视口 / 节点 / 面板在本项目各自独立成文件，各自守一条不变量，而不是谁的子片段。
- **文件规模只做体检**：守卫打印 top-10 规模报告，> 400 行的文件在评审中被点名解释"承担了几条不变量"；数字不使 CI 失败。
- **版本**：依赖锁精确版本，升级走 `docs/build/frontend-stack-versions-2026-12-14.md` 的三档流程，禁"顺手升"。



***

## 10. 明确不做



* 不复刻 AntD 组件、不复刻 `project.tsx` 那 233KB 单文件结构、不搬 `lib/canvas` 的工具注册表实现（只抄它的**分组与顺序**）。

* 不做 script /batch-table/character /panorama/markdown /svg/html 节点，不做 previs / 3D /leafer/excalidraw /tldraw。

* 不做协作（presence / 光标）、分享、离线合并。

* 不为了让页面 "看起来完整" 造假数据、假接口、假积分。

* **不复制老项目 "dark 控件比 light 各矮 2px"（2026-12-16 裁决）**：老项目的 `controlHeight`（`app-theme.ts:199-201`，根档 36/30/42）与 CSS `--button-*`（`button-tokens.css:8-10`，工作台档 34/28/40）两套值并存，dark 档的 2px 高差是硬编码 / 工作台密度遗留的**错误**，不是有效的视觉语义。新项目控件一律用固定高度（button `h-9`、input `h-8`、input-number/select/segmented 同理），**明暗同高**。`styles.css` 里的 `--control-h/-sm/-lg` 双档值仅是对照登记的中间态，**不作为 "必须各矮 2px" 的契约**，后续可收敛为单档。这是明确的 "不复刻老项目毛病" 决定，**不是待修缺口、不进债务台账**。

> 通用判据（2026-12-16）：对齐老项目时遇到的怪异/不一致行为，默认判定为老项目的历史错误而非待复刻特性；只有在能指出它属于哪条有效不变量时才对齐。老项目存在大量这类遗留，属正常，不逐个搬运。



***

## 11. 证据索引



* 测绘全文：`docs/build/recon/old-canvas-frontend-recon-2026-12-14.md`

* 老项目关键文件：`web/src/pages/canvas/project.tsx`、`canvas-project-top-bar.tsx`、`components/canvas/{canvas-viewport,canvas-node,canvas-toolbar,canvas-mini-map,canvas-zoom-controls,canvas-active-task-panel}.tsx`、`lib/canvas-theme.ts`、`styles/globals.css`、`lib/canvas/tool-registry/definitions/*`

* 新基座对应：`web/src/features/canvas/**`、`web/src/app/layout/app-shell.tsx`、`web/src/styles.css`、`web/src/services/api/canvas.ts`