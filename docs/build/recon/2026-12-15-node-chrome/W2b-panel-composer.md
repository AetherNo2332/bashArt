# 节点设置面板（node-panel-overlay）对齐老 composer — 施工报告（2026-12-15）

> 范围：`web/src/features/canvas/ui/**` 面板三件套重构为老 composer 的 header / editor / references / params / footer 分区。
> 规格来源：`docs/build/recon/2026-12-15-node-chrome/B-node-chrome.md`、`docs/build/canvas-node-chrome-parity-2026-12-15.md` §4–7、`A-text-markdown.md` §3.1（方案 B：面板内源码/预览分栏）。
> 老仓库 `open-ai-canvas-pr3` 只读，未改、未迁移、未复制其目录结构与 CSS 类名。

## 1. 文件级改动

### 新建（`web/src/features/canvas/ui/`）

| 文件 | 职责（一条不变量） |
| --- | --- |
| `node-panel-sections.ts` | 字段 → 呈现分区的**唯一映射表**（纯函数，无 React）：`sectionFor` / `panelFieldsForSection` / `panelHasSection` / 分区顺序 / 分区标题 key |
| `node-panel-sections.test.ts` | 分区映射窄测试：每个分区字段的 domain/control 断言、无遗漏无重复、谓词一致、兜底分支 |
| `node-panel-header.tsx` | 面板头部：类型图标 + 类型标题 + 关闭按钮（老 composer header 左簇 + 关闭） |
| `node-panel-references.tsx` | 参考素材骨架（D-B03）：disabled 空态行，不画素材架交互 |
| `node-panel-footer.tsx` | 底部生成区（D-B01 disabled 生成按钮 + 缺口原因；D-B02 候选目录缺口文案） |
| `node-panel-markdown-editor.tsx` | text 正文 Markdown 源码/预览编辑：宽栏两栏、窄栏切换；草稿→失焦提交复用既有通道；导出 `isMarkdownSplitWide` 纯谓词 |
| `node-panel-markdown-editor.test.ts` | 分栏降级阈值谓词测试（520px） |

### 修改

| 文件 | 改动 |
| --- | --- |
| `node-panel-overlay.tsx` | 壳与定位不变（单点宽度常量 + `clampPanelPosition`）；正文改为按 `PANEL_SECTION_ORDER` 渲染 editor / params / structure 三段；头部拆给 `NodePanelHeader`；底部拆给 `NodePanelFooter`；面板实测宽度下传编辑区用于分栏降级 |
| `node-prompt-panel.tsx` | 收窄为 **editor 分区**：参考骨架 + editor 字段表单；不再夹带生成按钮与目录缺口（已归 footer） |
| `node-field-form.tsx` | 入参由"按 domain 取字段"改为调用方传入 `fields`（分区过滤结果）；`longtext` 命中注册表 `editableContent` 的类型时委派给 `NodePanelMarkdownEditor`；其余控件（text / number / select / switch）与草稿→提交路径不变 |

### 未改（按写域约束）

`messages/**`、`model/**`（含 `panel-fields.ts` / `panel-geometry.ts` / `registry.ts` / `generated/**`）、`lib/**`、`docs/**`、`web/scripts/**`、`ui/canvas-node.tsx`、`ui/canvas-viewport.tsx`、`ui/edge-layer.tsx`、`hooks/**`、后端 `modules/**`。

`ui/canvas-page.tsx` **未改动**：面板挂载点（`:304-312`）传参签名与旧版一致，无需极小改动。

## 2. 老 composer 块 → 新 section → 文件映射表

依据 `B-node-chrome.md` §2.2（老 `globals.css` `.canvas-node-composer*` 选择器逐块）。

| 老 composer 块 / CSS 选择器 | 新落点 | 文件 | 本轮是否画 |
| --- | --- | --- | --- |
| 外层容器 `.canvas-node-composer`（相对定位、圆角、表面、阴影、padding） | overlay 壳：`surface-float` + 单点宽度常量 + `clampPanelPosition` | `node-panel-overlay.tsx` | **画**（圆角/阴影/底色走现有 token，未搬老类名） |
| 头部 `.canvas-node-composer-header` | header 段：图标容器 + 标题 + 关闭 | `node-panel-header.tsx` | **画**骨架 |
| 模式簇 `.canvas-node-composer-mode` / `-mode-icon` / `-mode-title` | 并入 header 左簇：`nodeIcon(iconFor(type))` + 类型名 `labelKeyFor(type)` | `node-panel-header.tsx` | **画**图标+标题；"多种操作面切换"本轮不实现（见 D-B05 备注） |
| 头部动作链 `.canvas-node-composer-header-action`（字号 / 风格 / 九宫格 / 特效 / 运镜 / 预设 / 润色 / 放大） | 无落点，仅保留关闭按钮 | — | **不画**（D-B03 / D-B05） |
| 头部竖分隔符 `.canvas-node-composer-header-divider` | 无 | — | **不画**（动作链未接） |
| 参考计数胶囊 `.canvas-node-composer-reference-heading` | 无 | — | **不画**（D-B03） |
| 编辑区 `.canvas-node-composer-editor` | editor 段正文控件；text 类型为 Markdown 源码/预览 | `node-prompt-panel.tsx` → `node-field-form.tsx` / `node-panel-markdown-editor.tsx` | **画** |
| 相机工具面板 `.canvas-node-composer-camera-panel` | 无 | — | **不画**（D-B02 / D-B03） |
| 素材架 `.canvas-node-composer-references` / `-references-track` | references 骨架：disabled 空态行 | `node-panel-references.tsx` | **只画骨架 + 空态 + disabled**（D-B03） |
| 参数区 `.canvas-node-composer-parameters`（折叠手风琴） | params 段：模型 / 比例 / 尺寸 / 数量 / 种子 / 时长 | `node-field-form.tsx`（control switch 分派） | **画**声明内字段；老视频提示工具弹层不画（D-B02 / D-B03） |
| 底部 `.canvas-node-composer-footer` | footer 段：目录缺口 + 缺口原因 + disabled 生成按钮 | `node-panel-footer.tsx` | **画**骨架（D-B01 / D-B02） |
| 模型选择器 `.canvas-node-composer-model` / `-model-trigger` | 不画下拉；`model` 字段仍按声明控件渲染，候选缺口用 `gap.catalog` 文案 | `node-field-form.tsx` + `node-panel-footer.tsx` | **不画控件**（D-B02） |
| 设置触发 `.canvas-node-composer-settings-trigger` | 无 | — | **不画**（D-B02） |
| 参考工具触发 `.canvas-node-composer-reference-tools-trigger` | 无 | — | **不画**（D-B03） |
| 提交按钮 `.canvas-node-composer-submit` | disabled 生成按钮骨架 | `node-panel-footer.tsx` | **画** disabled 骨架；提交/计费不实现（D-B01） |
| 积分/预估 `.canvas-node-composer-submit-cost` | 无 | — | **不画**（D-B01，计费归 billing） |
| 提交内键 `.canvas-node-composer-submit-action` / `-canvas` | 无 | — | **骨架留待主按钮件**（W4 token） |
| 编辑区高度手柄 `.canvas-node-composer-resize-handle` | 无 | — | **不画**（D-B05） |
| 放大编辑 Modal | 无 | — | **不画**（D-B05） |
| 润色抽屉 `CanvasPromptOptimizerDrawer` | 无 | — | **不画**（D-B03） |

## 3. 字段 → 分区映射表（由 domain + control 派生，不按字段名）

唯一实现：`ui/node-panel-sections.ts` 的 `sectionFor(field)`。

| 声明 domain | control | 呈现分区 | 老 composer 对应 |
| --- | --- | --- | --- |
| content | `text` / `longtext` | `editor`（正文编辑区） | prompt editor 文本域 |
| content | `number` | `params`（生成参数簇） | 底部份数 / 参数控件 |
| setting | 任意可编辑 | `params` | 模型 / 比例 / 尺寸 / 种子 / 时长 |
| structural | 任意可编辑 | `structure`（位置与尺寸） | 结构尾巴（老 composer 无对应，保留现有段） |
| runtime / `control=none` | — | 不进面板（`panelFieldsFor` 滤除） | — |

### 各类型实算结果（来自生成物 v2，未手写第二份清单）

| 类型 | editor | params | structure | footer |
| --- | --- | --- | --- | --- |
| text | `content`（longtext，Markdown 编辑区） | — | x, y, width, height, locked | 不渲染（无 setting 域） |
| image | `prompt`（longtext） | `count`, `model`, `ratio`, `size`, `seed` | x, y, width, height, locked | 渲染（D-B01 / D-B02 缺口骨架） |
| video | `prompt`（longtext） | `count`, `model`, `ratio`, `seed`, `duration`, `size` | x, y, width, height, locked | 渲染 |
| audio | `prompt`（longtext） | `count`, `model`, `seed`, `duration` | x, y, width, height, locked | 渲染 |
| draw | —（`drawing` control=none，滤除） | — | x, y, width, height, locked | 不渲染 |
| frame | `title`（text） | — | x, y, width, height, locked | 不渲染 |
| submap | — | — | x, y, width, height, locked | 不渲染 |

- 字段标签一律 `fieldLabelKey(field)`（约定 `canvas.field.<key>`），未写 `canvas.nodePanel.field.*` 映射表。
- 数字下界走 `fieldMinimum(type, field)`（registry 几何两维）；面板未写 220/160 字面量。
- 比例锁提示：`descriptorFor(type)?.keepAspectRatio === 'always'`（video）。
- editor 段是否启用 Markdown 编辑区：注册表 `editableContent === true` 且 control=`longtext`（仅 text），派生自注册表 + control，不判断字段名。

## 4. text 面板 Markdown 编辑区（方案 B）

- `content` 存 Markdown 源码；宽面板（实测宽 ≥ 520px）左右两栏：源码 `Textarea` | `MarkdownPreview`（复用 `@/lib/markdown` + `ui/nodes/markdown-preview.tsx`）。
- 窄面板（< 520px）降级为源码 / 预览图标切换；切换状态是本地投影，不落库、不进导出。
- 预览跟随本地草稿；输入期 `setDraft`，失焦经 `onCommitField` 提交——未新增提交通道。
- 阈值常量 `MARKDOWN_SPLIT_MIN_WIDTH = 520`，宽栏谓词 `isMarkdownSplitWide`（未测到宽度按宽栏处理，首帧不闪窄栏）。

## 5. 需集成者补的 i18n key（messages 归集成者，本轮未改 `messages/**`）

代码未引用下列 key（切换按钮本轮图标-only）；补齐后在窄栏切换按钮上接 `aria-label` + `title`：

| key | zh-CN | en-US | 用途 |
| --- | --- | --- | --- |
| `canvas.nodePanel.editor.source` | 源码 | Source | 窄栏"切到源码"按钮 |
| `canvas.nodePanel.editor.preview` | 预览 | Preview | 窄栏"切到预览"按钮 |

补齐后运行 `bun run i18n:gen`（本轮未跑 `i18n:gen`；`i18n:check` 当前 217 keys × 2 locales 一致）。

## 6. 未做项与债务

| 债务 ID | 本轮状态 | 退出条件 / 归属 |
| --- | --- | --- |
| D-B01 | footer 生成按钮 disabled + `gap.generation` 可见原因；重试/下载/保存素材/抠图分层放大/字幕/时间线/短剧采用/版本历史均未接 | task / generation / assets 合同落地后开放可点；硬门禁：提交动作未接前不得可点 |
| D-B02 | 模型 / 比例 / 尺寸候选未接 logicalmodel；只给 `gap.catalog` 文案，不画假下拉；`model`/`size` 控件按声明 control 渲染 | 模型目录与能力枚举经后端合同下发；软门禁：候选未接不画假下拉 |
| D-B03 | references 仅 disabled 空态骨架；素材架 / @mention / 上传 / 预设 / 润色 / 风格 / 九宫格 / 特效 / 运镜未搬 | assets 引用归一与 mention 输入面、上传入口落地（G-05）；软门禁：不复制老 mention token 镜像 |
| D-B05 | 头部动作链、节点标题编辑态、尺寸标签、放大编辑 Dialog、编辑区高度手柄未做；draw 类型接受素材槽位但无 editor 段，素材骨架未挂 | 标题字段进后端声明表并重生成；写路径接入后补；refs 归一落地后再挂 draw 槽位 |
| 本轮新增小债 | 窄栏源码/预览切换按钮为图标-only，无可读名称（上表两个 key 补齐后接 aria-label/title） | 集成者补 messages 后收尾 |

## 7. 验收输出摘要（`web/` 下实跑）

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck` | 通过，0 错误 |
| `bun test` | **163 pass / 0 fail**，27 文件（基线 140 pass / 0 fail / 24 文件；增量为本波 8 条 + 连线波次在用例） |
| `bun run guard` | **通过（144 文件）**；仅 3 条既有常量表警告（`model/conflicts.ts`、`model/registry.ts`、`model/theme.ts`），无新增违规 |
| `bun run build` | ✓ 构建成功 |
| `bun run size` | total **267105 B** gzip（基线 262388 B），判定"与基线一致" |
| `bun run i18n:check` | 注册表一致（217 keys × 2 locales）；未跑 `i18n:gen` |
| 未跑 | `go test ./...`（后端不在本轮） |

### 并发波次备注

连线波次正在改 `model/connections.ts`、`model/projection.ts`、`hooks/use-connection-drag.ts`、`ui/edge-layer.tsx`、`ui/canvas-node.tsx`、`ui/canvas-viewport.tsx`；本轮未碰这些文件。施工期间曾观测到对方在途代码导致的 3 条 TS 错误（`use-connection-drag.ts` / `node-layer.tsx` / `canvas-page.tsx` 的 EdgeLayer 接线），对方收口后 typecheck 已复跑为 0 错误；本波面板文件自身无类型错误。
