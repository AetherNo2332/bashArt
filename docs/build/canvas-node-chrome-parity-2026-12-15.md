# 节点 chrome 与老项目对齐（2026-12-15 第二阶段）

本文件是"把画布节点的显示与交互做到和老项目一致、但在新项目框架下实现"的施工 brief。
决策来自用户 2026-12-15 会话原文；施工代理**不得代用户改判**，遇到口径冲突停下来问，不要写进设计文档。

## 1. 本轮裁决与硬边界

| 项 | 裁决 |
| --- | --- |
| `markdown` 节点类型 | **撤销**。Markdown 并入 `text`：`text.content` 可以存 Markdown 源码，文本节点的编辑框自带预览。不新增类型、不新增字段 |
| `svg` / `html` / `panorama` | **明确不做**（此前文档里"改判保留"是误写，已回滚） |
| `previs` / 行表 / `batchtable` | 不做 |
| 连线 | 只做**前端视觉投影**：端口、曲线、标签、拖拽草稿、选中高亮；`edges` 仍不落库、不进 Command |
| 节点 toolbar / composer | 做显示与交互，**不接生成提交**（G-01）：生成按钮保持 disabled + 缺口文案 |
| composer 的对应物 | **新项目的节点设置面板（`node-panel-overlay`）就是老项目的 composer**（用户 2026-12-15 明确）。对齐方式是把这个面板做成老 composer 的结构与视觉，**不另建第二个提示词输入面** |
| 面板宽度（2026-12-15 追加裁决） | 按老 composer 口径：`clamp(节点宽度 × 视口缩放 k × 1.5, 680, 920)`，随节点与缩放联动。**取代** parity plan §6 与旧实现的 320–640；窄视口下退化为"贴边 + 不超视口" |
| 面板内容与样式（同上） | 与老 composer 尽量一致：`header（类型/模式/关闭）→ editor（正文/提示词，含源码/预览分栏）→ references（参考素材架骨架）→ params（生成参数）→ footer（生成动作）`，逐块对应关系见 `recon/2026-12-15-node-chrome/B-node-chrome.md`。新架构没有的能力（生成提交、候选目录、素材架数据、模型目录）不画假控件 |
| 面板不显示几何（同上） | `x` / `y` / `width` / `height` / `locked` **不进面板**：几何在画布上直接操作、锁定与尺寸在节点 toolbar 上。声明里的 `Control` 保留（`none` 即不由面板编辑），面板过滤只看 `control`，不看字段名 |
| 解耦与门面化（同上） | 面板、toolbar、连线一律按 §7.2 六层与门面纪律落地：分区/控件由 `domain × control` 派生（`model/panel-fields.ts` 一处映射），几何是 `model/` 纯函数，交互在 `hooks/`，UI 只渲染；跨层不反向 import、不新建第二份清单 |
| 设计系统 | 全画布统一字体/字号/行高/颜色/圆角/间距；**禁止硬编码**，只用 token |
| 技术栈 | React 19 + TS strict + Tailwind 4 token；**不搬** tiptap / streamdown / excalidraw / 老主题对象 / 老 CSS 文件 |

## 2. 现状差距（已核实）

| 能力 | 老项目 | 新项目现状 |
| --- | --- | --- |
| 文本节点编辑 | 双击进弹窗，tiptap 富文本 + 字号随节点尺寸自适应（`canvas-node-content.tsx` `TextContent`、`canvas-text-editor-modal.tsx`） | 节点内 textarea，无预览、无字号自适应 |
| Markdown | 独立节点 + `AIMessageMarkdown`（底层 `streamdown`） | 独立类型刚加上，本阶段要撤销；无渲染器 |
| 节点 toolbar | `canvas-node-toolbar.tsx`（41KB，选中浮出、分组菜单、信息弹窗） | 无 |
| composer（提示词输入区） | `canvas-node-prompt-panel.tsx`（49KB）+ `globals.css` 的 `.canvas-node-composer*` 一整套 | 对应物是 `node-panel-overlay.tsx`（4.8KB）：只有"标题 + 三个表单分组"，没有老 composer 的模式头、参数区、底部生成区与展开动效 |
| 连线 | `canvas-connections.tsx` + `canvas-connection-drafts.tsx` + 端口命中/tilt | `edge-layer.tsx` 只画中心点直线，无端口/曲线/标签/拖拽 |
| 节点 chrome | 外部标题栏、状态徽章、尺寸标签、选中环、双击行为齐全 | 有标题/状态，但细节与老项目不一致 |

## 3. W0 调研（3 个只读子任务，先调研后动手）

产出统一放 `docs/build/recon/2026-12-15-node-chrome/`，每份必须给"老项目事实（文件:行）+ 新项目落法 + 差距清单 + 风险"。
线上站点 `https://yingce.tv/canvas/p9sHQ8rmDlC2fk1BAuV9A` 只作视觉复核；**以老仓库代码为准**。
调研期间不写业务代码、不改 `docs/gen2/**`。

### 3.0 起点：先读已有 codemap，别从零踩点

已有侦察文档已经把老项目拆过一遍，调研先复用、再补差异：

| 主题 | 先读 | 能直接拿到什么 |
| --- | --- | --- |
| 节点渲染 / 内容分派 | `docs/build/recon/2026-12-15-feature-map/12-canvas-frontend-codemap.md` §3.2.2、§3.3.3 | 老节点渲染链路、内容分派、LOD 与状态 |
| 连线 | 同上 §3.2.3 | 连线渲染与控制器、草稿层、与视口的关系 |
| 注册表 / 尺寸 / 工具 | 同上 §3.3.2、§3.3.4 | 默认尺寸、最小尺寸、锁比例、工具分组顺序 |
| 面板与浮层 | 同上 §3.5 | 老项目所有浮层的清单与职责 |
| 老文件 → 新落点 | 同上 §5.1、§5.2 | 六层归属与能力对照，直接可用 |
| 反模式（别照抄） | 同上 §7 | 会出事的做法 + 正确形态 |
| 设计系统 token | `docs/build/canvas-frontend-parity-plan-2026-12-14.md` §2 | 字体 / 字号 / 行高 / 间距 / 圆角 / 阴影 / z 序 / 节点变量全表 |
| 外壳与面板口径 | 同上 §3、§4、§5、§6 | 外壳 1:1、视口手势连线规则、节点外观、面板弹窗（节点设置=浮动 overlay 320–640；提示词面板=文本域+数量+生成按钮） |
| 节点尺寸与交互规格 | `docs/build/recon/2026-12-15-feature-map/10b-canvas-node-and-interaction-spec.md` | 各类型尺寸、双击/选中/拖拽规格 |

纪律：

1. codemap 是**快照**，引用前用 `文件:行` 复核一遍；对不上就以代码为准，并在调研文档里标"codemap 已过期"。
2. 调研文档分两栏：`复用自 codemap 的结论` / `本次新增或纠正`，避免重复劳动，也方便评审看增量。
3. codemap 里标了"反模式"的做法**不能**当实现方案；它只用于回答"为什么不能这么写"。

### A. 文本与 Markdown → `A-text-markdown.md`

要回答：

1. 老文本节点：双击后进入什么模式（弹窗 / 就地）、编辑器是什么、字号如何随节点尺寸变化（`canvas-text-scale.ts` 的公式）、行高、内边距、空态、只读条件、草稿与提交时机。
2. 老 Markdown：渲染组件、支持的语法子集、代码块/表格/链接的处理、流式与非流式的差异、样式来源（prose 类）。
3. 撤销 markdown 类型后，`text` 的 Markdown 预览放在哪：节点内切换？编辑框分栏？给出 2–3 个方案 + 取舍。
4. 渲染器选型：自研受限渲染（输出 React 元素、不用 `dangerouslySetInnerHTML`）vs 引入依赖（`streamdown` / `react-markdown`），按 AGENTS 依赖准入四问评估体积与维护，给出结论与理由。

### B. 节点 chrome → `B-node-chrome.md`

要回答（每个节点类型都要覆盖，给差异表）：

1. toolbar：出现时机（选中/悬停/多选）、定位与翻转规则、按钮清单（图标 + 文案 + 可用条件）、分组与"更多"菜单、与节点尺寸的关系。
2. composer：**结构对齐到新节点设置面板**（`node-panel-overlay.tsx` / `node-prompt-panel.tsx` / `node-field-form.tsx`），
   不新写 composer 组件、不出现第二处提示词输入。要提取：头部（模式图标 / 标题 / 关闭）、编辑区、参数区、底部
   （模型 / 比例 / 生成）、折叠展开动画、不同节点上的字段差异、宽度与锚点规则、键盘与焦点行为。新面板保留
   "字段按声明分组"这条现有不变量，只把呈现与交互对齐老 composer。
3. 外部标题栏：位置、字号、颜色、编辑态；状态徽章（loading/error/done）与尺寸标签的样式与出现条件。
4. 选中态：描边/阴影/ring 的具体值与层级；与容器的层级关系。

### C. 连线 → `C-connections.md`

要回答：

1. 端口：位置（四边还是左右）、尺寸、hover 命中区、是否随缩放变化、样式。
2. 曲线：贝塞尔控制点公式、箭头、虚线/实线语义、服务端边与本地草稿的样式差异。
3. 标签：内容（模型/类型名）、位置、避让、hover 行为。
4. 交互：从端口拖出的草稿、吸附与无效投递反馈、松手建边、断开、选中高亮、与节点拖拽的冲突处理。
5. 性能：视口裁剪、批量渲染、与 `revision` 更新频率的关系。
6. 新项目落法：纯前端投影（`DisplayEdge` 不变），几何放 `model/connections.ts`，交互放 `hooks/use-connection-drag.ts`。

## 4. 施工波次与写域

| 波次 | 内容 | 写域 | 前置 |
| --- | --- | --- | --- |
| **W1** | 撤销 `markdown`：后端删表 → 重新生成 `node-declarations.json`（8→7）→ 前端删注册表/内容体/文案/`ui/nodes/markdown-node.tsx`；`text` 加 Markdown 预览 | `modules/canvas/node/**`、`web/src/features/canvas/{model,ui,messages}/**`（`markdown` 相关） | A |
| **W2** | 节点 chrome：`ui/node-toolbar.tsx`、外部标题栏/状态/尺寸标签、选中态对齐；**节点设置面板按老 composer 重构**（`node-panel-overlay` / `node-prompt-panel` / `node-field-form`，不新建 composer）。面板宽度改老 composer 口径（随节点与缩放联动），几何字段不进面板 | `web/src/features/canvas/ui/**`、`model/theme.ts`、`model/panel-*.ts` | B |
| **W3** | 连线：端口、曲线、标签、草稿、高亮；`edge-layer` 重写 | `web/src/features/canvas/{model/connections.ts,ui,hooks}` | C |
| **W4** | 设计系统收口：字体/字号/行高全走 token；guard `no-hardcoded-type` + 夹具；审计所有 node 文件 | `web/src/**`（限 canvas 与守卫） | 无 |
| **W5** | 集成验收 + 未完成项登记债务 | 集成者 | 全部 |

- W2 与 W3 可并行（文件不重叠），但都要等各自的调研结论。
- 每个波次收尾：`bun run typecheck`、`bun test`、`bun run guard`、`bun run build`；W1 另加
  `UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent` 与后端窄测试。
- 任一"老项目有、本轮不做"的项，必须进债务表（ID / 证据 / 退出条件），不许静默缺。

## 5. 设计系统规则（W4 的判据，其余波次提前遵守）

1. 字号只允许 `--fs-nano/label/caption/ui/body/heading/title/display` 或 `text-label|caption|ui|body|heading|title|display`；
   禁止 `text-[13px]`、`fontSize: 12`、`style={{ fontSize }}` 这类字面量（`edge-layer.tsx:53` 的 `fontSize={11}` 要改）。
2. 字体只允许 `--font-ui-stack` / `--font-mono-stack`（Tailwind `font-sans` / `font-mono`）；
   禁止在组件里写 `fontFamily`。
3. 行高走 `--text-*--line-height` 或 `leading-*` scale；禁止无理由的 `leading-[1.65]`（正文等宽区除外，需注释理由）。
4. 颜色、圆角、间距沿用既有 token 守卫；节点相关变量统一 `--canvas-*` / `--node-*` 前缀。
5. 新增 token 必须同时进 `:root`、`.dark`（如适用）与 `@theme`，否则不可用。
6. 守卫：`guard.mjs` 新增 `no-hardcoded-type`（上述 1–3 的机械判据），必须有"写错就红、删掉即绿"的夹具。
7. W4 开工前待补的两个 token 缺口（老项目有值、新 token 表没有；**不得在组件里编字面量过渡**）：
   - 非选中标题透明度 `0.78`（老项目直接写死；现用 `opacity-75` 过渡）；
   - 工具条高度 `44px`（老项目值；现复用 32px dock 档）。
   处理方式：要么补 `--node-title-opacity-dim` / `--toolbar-h` 进 `:root` + `.dark` + `@theme`，要么在设计定稿里明确"取最近的既有 token"并写进本节——两条都行，但不许留在组件里。

## 6. 验收口径

- 视觉：与老项目逐项对表（toolbar 按钮、composer 结构、端口位置、曲线形状、字体字号），差异写进交付说明。
- 交互：选中浮出 toolbar、双击编辑/预览、端口拖出连线、容器拖拽不误触。
- 纪律：无硬编码字体字号颜色；无新依赖（若新增，必须附四问结论与体积对比）；`edges` 仍不落库。
- 测试：几何/渲染函数用纯函数测试；交互用组件测试（happy-dom 可用），不追 E2E。

## 7. 不做 / 债

- 生成提交、模型目录、资产 URL、媒体播放仍不做（G-01/G-02/G-05）。
- 老项目的协作/presence、分享、previs、行表、SVG/HTML/全景不做。
- toolbar 里依赖未接能力的按钮：显示但 disabled + 缺口文案（不画假可用），逐项登记在 §8。
- 台账口径：本文件持有第二代 ID（`D-B*` / `DEBT-C-*` / `D-DS-*`）；第一代的 `D-CANVAS-*` 仍在
  `docs/build/canvas-node-types-batch-2026-12-15.md` §10，两表不重复登记同一件事。

## 8. 债务台账（2026-12-15 登记）

每条按 `AGENTS.md §10`：ID / 证据 / 根因 / 归属 / 影响 / 临时方案 / 门禁 / 退出条件。
本轮全部**软门禁**（不阻断 CI），但实现处必须留注释指向本表。

### 8.1 面板与 toolbar（`D-B*`）

| ID | 债务 | 证据 | 根因 / 归属 | 影响 | 临时方案 | 门禁 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **D-B01** | 生成提交链路未接：footer 生成按钮、重试、下载、存素材、抠图分层放大、字幕、时间线、短剧采用、版本历史全部不可点 | `ui/node-panel-footer.tsx`；`ui/node-toolbar.tsx` 的 disabled 项 | task / generation / assets 合同未落地；canvas 前端 | 面板能配参数但不能出片 | disabled + `gap.generation` 可见原因，不画假可用 | 软（提交动作未接前**不得**变可点，属硬约束） | `POST /tasks` 接通、`SubmissionView` 回读 status 后开放并补交互测试 |
| **D-B02** | 模型 / 比例 / 尺寸候选未接 `logicalmodel`：只给 `gap.catalog` 文案，不画假下拉 | `ui/node-field-form.tsx`（`control=select` 只有静态枚举）、`node-panel-footer.tsx` | 模型目录与能力枚举属 `logicalmodel`，未接入；canvas 前端 | 用户无法选真实模型 | 静态枚举 + 缺口文案；`model`/`size` 按声明控件渲染 | 软 | 模型目录经后端合同下发，候选从声明派生而非前端常量 |
| **D-B03** | references 只有 disabled 空态骨架：素材架、@mention、上传、预设、润色、风格、九宫格、特效、运镜未搬 | `ui/node-panel-references.tsx` | assets 引用归一与 mention 输入面未落地（G-05）；canvas 前端 | 面板比老 composer 薄，无法挂参考素材 | 空态行 + 说明，不复制老 mention token 镜像 | 软 | refs 槽位 + assets 签发接通后按 B 调研映射表逐块补 |
| **D-B04** | toolbar 工具表仍是 UI 内的声明式常量表，没有独立"工具注册体系"：跨类型复用（I/V/A/T/D/F 适用矩阵）靠每项写 `appliesTo` | `ui/node-toolbar.tsx` | 老项目的工具注册表未迁移；本轮只做单文件声明表 | 加一类工具要改工具栏文件；类型增多后矩阵膨胀 | 单表 + 适用矩阵，测试锁住"禁用项必须带原因" | 软 | 工具项抽到 `model/` 的能力清单（仍单份），或等 Agent 工具目录同源 |
| **D-B05** | 头部动作链、节点标题编辑态、尺寸标签交互、放大编辑 Dialog、编辑区高度手柄未做；`draw` 有槽位声明但无 editor 段 | `ui/node-panel-header.tsx`（只有图标+标题+关闭）；`ui/nodes/drawing-node.tsx` | 依赖写路径与 refs 归一；canvas 前端 | 面板头比老 composer 简；draw 无法在面板配参考 | 保留关闭按钮与类型名，不画空壳按钮 | 软 | 标题字段进后端声明并重生成；refs 归一落地后挂 draw 槽位 |

### 8.2 连线（`DEBT-C-*`）

| ID | 债务 | 证据 | 根因 / 归属 | 影响 | 临时方案 | 门禁 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| **DEBT-C-01** | 空白投递 / 短按"沿连线新建节点"菜单未做：拖出草稿松手只能取消 | `hooks/use-connection-drag.ts`；老 `controller.ts:705-710, 848-857` | 新建节点链路（G-01）未通；canvas 前端 | 连线只连已有节点 | 松手未命中即取消，不弹空菜单 | 软 | 新建节点链路接通后按老菜单结构补回 |
| **DEBT-C-02** | 派生边策略校验缺失：类型不收、`maxInputCount`、模型参考容量、权限判读；只做自连排除与命中 | `model/connections.ts`；老 `canvas-connection-policy.ts:17-57` | refs 槽位后端声明未落地；端口属 refs/authz | 用户能连出"类型不对"的边，提交期才发现 | 前端只做几何命中，不判类型与权限 | 软（前端**不得**自己判权限，属硬约束） | refs 槽位声明落地后补分类化提示 |
| **DEBT-C-03** | 无空间索引、无视口 retain、无渲染上限；只有端点矩形相交裁剪 | `model/connections.ts`；老 `render-model.ts:293-302`、`render-budget.ts:2` | 边数未压测；canvas 前端 | 大画布边多时逐条判定 | `memo` 浅比较路径串，先保正确性 | 软 | 边数压测超基线后上索引与预算 |
| **DEBT-C-04** | 目标节点 tilt / 高光 / comet 流光未做：hover/选中只换色 | `ui/edge-layer.tsx`；老 `canvas-connection-tilt.ts:12-18` | 动效非本轮范围；canvas 前端 | 视觉比老项目静止 | 保留色变反馈 | 软 | 视觉对齐评审决定保留或降级；保留需补 reduced-motion |
| **DEBT-C-05** | 协作 presence / 多人光标 / 多人连线不做 | 本文件 §7 | 用户裁决不做；eventbus 未建 | 无多人感 | 无 | — | 不排期（如要做，随协作批次整体设计） |
| **DEBT-C-06** | 连线标签避让 / 拥挤折叠 / 边上去重标注未做；v1 持久边不渲染文字标签 | `model/connections.ts`（标签锚点纯函数已备） | 标签可读性问题未出现；canvas 前端 | 边多时若开标签会重叠 | 不渲染文字 | 软 | 标签可读性进压测后补避让 |
| **DEBT-C-07** | **松手只写本地视觉投影，没有物化成槽位的落库路径**：`edges` 不落库，连线重启即丢 | `hooks/use-connection-drag.ts`（松手只改 UI 切片）；`canvas2/04` 要求"写入时物化成槽位" | refs 归一未接通；canvas 前端 + 后端 refs | 用户画的连线刷新后消失 | 明确提示"连线为本地投影"，不假装已保存 | **硬**（不得伪装成持久化） | refs 槽位写入接通，`Write.Apply` 把边物化成 slot 后再落库 |

### 8.3 设计系统 token 缺口（`D-DS-*`）

| ID | 债务 | 证据 | 根因 / 归属 | 临时方案 | 门禁 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- |
| **D-DS-01** | 非选中节点标题透明度 `0.78` 无对应 token，现用 `opacity-75` 过渡 | 老 `globals.css`；`ui/node-header.tsx` | token 表未覆盖该档；设计系统 | `opacity-75`，差 3% | 软 | 补 `--node-title-opacity-dim` 进 `:root`/`.dark`/`@theme`，或定稿"取最近 token" |
| **D-DS-02** | 工具条高度 44px 无 token，现复用 32px dock 档 | 老 `canvas-node-toolbar.tsx`；`ui/node-toolbar.tsx` | token 表只有 dock 档；设计系统 | 复用 32px，高度比老项目矮 | 软 | 补 `--toolbar-h` 或定稿复用 dock 档并写明理由 |

### 8.4 登记纪律

1. 新差异先登记 ID 再改动实现；实现处留一行注释指向本表（`D-B03` 这样）。
2. 硬门禁四条不得放松：生成动作未接前不可点（D-B01）、前端不判权限（DEBT-C-02）、
   本地投影不得伪装持久化（DEBT-C-07）、token 只在 `styles.css` 定义（D-DS-01/02）。
3. 关闭债务时同批删注释、补测试，并在本表写"关闭 2026-xx-xx + 证据"。

## 9. 决策记录：面板唤出手势与面板落位（2026-12-15）

【已裁决】用户反馈"节点要双击才唤出面板，与老项目交互不同"，按老项目口径改为**单击唤出**。

| 项 | 旧（本轮之前） | 新（已裁决） | 证据 |
| --- | --- | --- | --- |
| 唤出手势 | 节点 `onDoubleClick` | **单击（未越过 3px 拖动阈值）或拖动松手**都把面板绑到该节点；点击与拖动共用 `use-node-drag` 的同一阈值 | 老 `use-canvas-selection-controller.ts:194-287`、`pages/canvas/project.tsx:1342-1400`；新 `hooks/use-node-drag.ts`、`hooks/use-node-panel.ts` |
| 再次单击同一节点 | — | 保持打开（老项目不 toggle） | `project.tsx:1342` |
| 多选 / 减选修饰键 | 面板不受影响 | 关面板且不重新打开；alt 减拖不进入拖动 | `use-canvas-selection-controller.ts:194-197`、`project.tsx:1290-1296` |
| 空白单击 / ESC / 右键节点 / 关闭按钮 | 仅关闭按钮与 ESC | 空白单击、ESC、右键节点、关闭按钮、删除节点都收起 | `project.tsx:1402-1407`；老 `setDialogNodeId(null)` 同路径 |
| 锁定节点 | 只能双击 | 按下即绑面板（不可拖） | `use-canvas-selection-controller.ts:200-204` |
| 容器（frame / submap） | 双击开面板 | 单击**不**唤面板，保留双击 | 老背板单击只切选中 |
| 无面板内容的类型（draw / submap） | 双击弹空面板 | 判据改为声明派生 `panelHasEditableFields`，不开空面板 | 老 `project.tsx:1347-1364` 的 Drawing / Script / Panorama 分支 |
| 新建 / 复制节点 | 只选中 | 选中 + 绑面板 | `use-canvas-node-operations.ts:208-219` |
| 面板落位 | 节点右上角对齐 | **节点下方居中 +10px**，下方放不下翻上方，视口内夹取（16px 内缩） | 老 `canvas-overlay-layout.ts:110-124` |
| 面板跟随 | 只在落库后跳位 | 用渲染几何（含拖拽偏移 / 缩放预览）算锚点，拖动 / 缩放过程实时跟随 | 老 `CanvasNodePanelOverlay` 跟随订阅 |
| 面板材质 | `surface-float`（半透明 + 模糊 + 描边 + 重阴影） | 与节点同底 `bg-node` + `--canvas-node-shadow`，无描边、无模糊、`--r-lg`、`--space-3`、无入场动画 | 老 `.canvas-node-composer` = `--workspace-surface-strong` + `--elevation-card`、`border: 0` |
| 面板头部 | 静态标题 | 头部是节点拖动句柄（`cursor-grab`），按钮区不触发拖动 | 老 `.canvas-node-composer-header` + `onNodeMouseDown` |
| 节点外壳 | 1px 常显描边 | 1px 透明描边占位，**不画环**，hover / 选中只切阴影档位 | 老 `.canvas-node-shell`：`border: 1px solid transparent` |
| 标题字号 | 11px / 400 | 12px / 500（`--node-title-fs`） | 老 `text-xs` + `font-medium` |
| 工具条 dock | 圆角 8px、`px-1.5` | 圆角 16px（`--r-2xl`）、`px-2`（8px） | 老 `--dock-radius-tight = 16px`、`px-2` |
| 缩放手柄 | 仅选中时显示 | 选中**或 hover** 都显示 | 老 `selected || hovered` |

验收证据（本批）：`bun run typecheck` / `bun test src/features/canvas`（136 用例，含新增 4 条手势用例 + 4 条面板几何用例）/ `node scripts/guard.mjs` / `bun run build` 全绿。

仍未做：老 composer 头部动作链、编辑区高度手柄、`placement-blur` 入场（老项目该规则处于休眠态，本轮不做）。