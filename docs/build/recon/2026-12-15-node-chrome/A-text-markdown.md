# A. 文本节点与 Markdown → `text.content`（2026-12-15 调研）

> 范围：只读调研，不改源码、不改 `docs/gen2/**`、不跑 build/test。老仓库根：`F:\Trae projects\open-ai-canvas-pr3`；新仓库根：`F:\Trae projects\bashcanvas-tmp`。
> 对照 brief：`docs/build/canvas-node-chrome-parity-2026-12-15.md` §1（裁决）、§2（差距）、§3.A（本文件 4 个问题）、§5（设计系统规则）。
> codemap 起点：`docs/build/recon/2026-12-15-feature-map/12-canvas-frontend-codemap.md`、`10b-canvas-node-and-interaction-spec.md`、`docs/build/canvas-frontend-parity-plan-2026-12-14.md` §2/§5。引用前已回老仓库代码复核；对不上的条目在 §2 标注"codemap 已过期"。

## 1. 复用自 codemap

> 下列结论来自已有 codemap / parity plan，已经 `文件:行` 回老仓库复核一致，可直接作为施工依据。

### 1.1 老文本节点交互与渲染（复核自 12-codemap §3.2.2 / §3.3.3，10b §2.2 row 2、§6.1）

| 事实 | 复核证据（老仓库） | codemap 出处 |
| --- | --- | --- |
| 节点内容总分派入口是 `CanvasNodeContent`：自定义渲染 → 插件渲染 → 类型 renderer 表 → 未知兜底 | `web/src/components/canvas/canvas-node-content.tsx:86-107`；类型 renderer 表 `:184-196` | 12-codemap §3.2.2（`canvas-node-content.tsx:86-107`） |
| 文本节点内容体 `TextContent` 挂在 renderer 表 `[CanvasNodeType.Text]` | `canvas-node-content.tsx:185, 256-300` | 10b §2.2 row 2 |
| 文本空态占位文案：无 `content` 时显示"双击编辑文字"，用 placeholder 色 | `canvas-node-content.tsx:260, 264, 295` | 10b §6.1（`canvas-node-content.tsx:260,264,295`） |
| 老 text 节点默认尺寸 340×240、最小 220×160、不锁比例；新仓库注册表已落同一组值 | 老：`web/src/constant/canvas.ts:29-33, 51-54`；新：`web/src/features/canvas/model/registry.ts:43-55` | 10b §2.2 row 2；parity plan §5（`registry.ts` 落点） |
| 状态内容（loading/error/未知）由独立状态体渲染，文本体不重复叠徽章 | `canvas-node-content.tsx:100-101, 106`；豁免规则 `:75-84` | 12-codemap §3.3.3；10b §6.1 |

### 1.2 老 Markdown 渲染链路（复核自 12-codemap §3.2.2 / §5.1）

| 事实 | 复核证据（老仓库） | codemap 出处 |
| --- | --- | --- |
| 画布 Markdown 节点壳 `MarkdownNodeContent`，内容取自身 `metadata.content`；为空时回落上游文本素材节点的 content/prompt | `web/src/components/canvas/nodes/markdown-node.tsx:21-25` | 12-codemap §3.2.2（特殊类型分派） |
| 渲染组件 `AIMessageMarkdown`，底层 `Streamdown`（`streamdown` 包），自带 `streamdown/styles.css` | `web/src/components/ai/ai-message-markdown.tsx:1, 5, 42-59` | 12-codemap §5.1（`ai-message-markdown` 归 ui） |
| 节点内调用**未传** `isStreaming`，即按非流式渲染 | `nodes/markdown-node.tsx:43` | 本次复核补充 |
| 纯文本提取（压成一行，供历史预览/标题）：`markdownPlainText` | `web/src/lib/markdown-plain-text.ts:3-22` | 本次复核补充 |

### 1.3 设计系统 token 口径（复核自 parity plan §2、§5）

- 字号档位：`--fs-nano 7 / label 11 / caption 12 / ui 13 / body 14 / heading 16 / title 22 / display 32`；行高 `--lh-body 1.65`、`--lh-heading 1.3`；字重只用 400/500/600（parity plan §2 字号行，`docs/build/canvas-frontend-parity-plan-2026-12-14.md:76`）。
- 新仓库 token 已存在：`--fs-body 14px`、`--lh-body 1.65`、`--node-badge-fs 10px`（`web/src/styles.css:48, 52, 104`）；正文 `--text-body` 映射 body/1.65（`styles.css:323-324, 420-421`）。
- 节点外观基线：圆角 `--node-radius 12`、外置标题栏 24px、选中 1px activeStroke（parity plan §5 `:170-171`）。W4 守卫 `no-hardcoded-type` 禁止 `text-[13px]`、`fontSize: 12`、`style={{ fontSize }}` 这类字面量（brief §5.1–5.3）。

## 2. 本次新增或纠正

> codemap 没有展开、或与代码口径不一致的条目；冲突时以代码为准。

### 2.1 老文本节点：双击实际进什么模式（纠正 brief §2 的一句话概括）

**代码事实**：普通 `text` 节点双击是**就地编辑**（节点内 textarea），不是弹窗；弹窗 tiptap 编辑器是另一条入口。

- 双击分派（`web/src/components/canvas/canvas-node.tsx:312-346`）：
  - 批量根 / 图片有内容 / previs / 绘图 → 各自弹窗或视图（`:313-332`）；
  - 角色卡文本、`markdown` 类型 → 打开 `CanvasTextEditorModal`（`:333-342`）；
  - 其余普通文本：`readOnly || locked || type !== Text || !inlineContentEditable` 任一成立则不进编辑；否则 `setIsEditingContent(true)` 就地编辑（`:343-345`）。
- `inlineContentEditable` 来自字段声明 `metadata.content` 是否 `editable === true`（`canvas-node.tsx:182`）。
- 就地编辑体：`CanvasResourceMentionTextarea`，`px-4 pb-4 pt-0`、`font-mono`、`whitespace-pre-wrap`，失焦 / Escape 停止编辑，`pointerdown/pointerdown/wheel` 全部 `stopPropagation` 防拖节点（`canvas-node-content.tsx:267-285, 294`）。
- 弹窗编辑器 `CanvasTextEditorModal` 入口：`openTextNodeEditor`（`web/src/pages/canvas/project.tsx:1744-1756`），由角色/Markdown 双击、节点工具栏"放大编辑"按钮（`canvas-node.tsx:396-409`）、右键菜单"放大编辑"（`web/src/components/canvas/canvas-context-menu.tsx:333`）、`onEditText` 回调（`project.tsx:3536, 3654`）触发。
- **纠正标记**：brief §2"双击进弹窗，tiptap 富文本"是概括口径；代码里双击普通文本走就地 textarea，tiptap 弹窗只服务角色卡文本与 markdown 节点（`canvas-text-editor-modal.tsx:54, 91-130, 216-260`）。

### 2.2 老文本节点编辑器与字号公式（codemap 未展开，本次新查）

**编辑器形态**（`canvas-text-editor-modal.tsx`）：

- `text` → tiptap `EditorContent`，扩展：StarterKit（heading 1–3、link autolink）、TextAlign、TextStyle、Color、Highlight（多色）、CharacterCount、Placeholder（`web/src/lib/canvas/canvas-rich-text.ts:11-21`；modal 接线 `:91-130`）。
- `markdown` → antd `Input.TextArea` 纯源码编辑，弹窗内**没有预览**（`canvas-text-editor-modal.tsx:216-219, 228-258`）。
- 工具栏能力：撤销/重做、段落（正文/H1/H2/H3）、粗斜线下划线删除线、四向对齐、有序/无序列表、引用、链接（协议校验）、文字色、高亮、行内代码/代码块/分隔线/清除格式（`canvas-text-editor-modal.tsx:279-393`）。

**字号随节点尺寸公式**（`web/src/lib/canvas/canvas-text-scale.ts:1-19`）：

- 常量：`DEFAULT_TEXT_NODE_WIDTH = 340`、`DEFAULT_TEXT_NODE_HEIGHT = 240`、`DEFAULT_TEXT_FONT_SIZE = 14`、`MIN_TEXT_FONT_SIZE = 8`、`MAX_TEXT_FONT_SIZE = 72`（`:1-5`）。
- 公式：`scale = sqrt((width / 340) * (height / 240))`；`fontSize = clamp(baseFontSize * scale, 8, 72)`；`baseFontSize` 取节点 `metadata.fontSize`（`canvas-node-content.tsx:257`），缺省 14。注释明确：几何均值是为了对宽而矮的节点不至于按宽度单维度过度放大（`canvas-text-scale.ts:7-12`）。

**行高 / 内边距 / 空态 / 只读 / 草稿时机**：

| 项 | 代码事实（老仓库） | 证据 |
| --- | --- | --- |
| 行高（节点内联体） | `Math.round(fontSize * 1.65)` px，随字号走 | `canvas-node-content.tsx:258` |
| 行高（弹窗 tiptap / markdown textarea） | `leading-7`（28px）；编辑区 `px-8 py-7`，sm/xl 递增到 `px-12/16` | `canvas-text-editor-modal.tsx:97, 256` |
| 节点内联体内边距 | 容器 `pt-10`（预留外置标题栏）；内容 `px-4 pb-4 pt-0` | `canvas-node-content.tsx:267, 271, 294` |
| 空态（纯文本） | 空串 → placeholder 色"双击编辑文字"；`richText` 存在时优先渲染 sanitized HTML；旧同步写成资源 URL 的 content 用 prompt 回落展示 | `canvas-node-content.tsx:259-265, 286-296` |
| 空态（Markdown 节点） | 无自身 content 且无上游文本 → "连接文本节点，或双击编辑 Markdown" | `nodes/markdown-node.tsx:27-33` |
| 只读条件 | 外层 `readOnly` 与 `metadata.locked` 叠加；节点体 `contentReadOnly = readOnly || locked`；弹窗 `readOnly = Boolean(metadata.locked)`；写前再过编辑租约 `canvasEditLeases.input(canvasId, nodeId)` | `canvas-node.tsx:343, 373`；`canvas-text-editor-modal.tsx:134`；`use-canvas-node-editor.ts:181`；`canvas-text-editor-modal.tsx:77` |
| 就地编辑提交时机 | `onChange` 直接回写节点 content（同时清掉 `richText`）；`onBlur` / Escape 停止编辑 | `use-canvas-node-editor.ts:178-185`；`canvas-node-content.tsx:278-281` |
| 弹窗草稿时机 | 普通键入：400ms 防抖聚合（`CANVAS_TEXT_DRAFT_DEBOUNCE_MS = 400`）；IME `compositionend` 立即提交（绕过防抖，走三路合并）；`onBlur`、关闭弹窗、切换节点、卸载时 `flush`；租约未确认 / 合成中 / 有待写草稿时远端内容不覆盖本地草稿 | `canvas-text-draft-queue.ts:4, 26-90, 95-97`；`canvas-text-editor-modal.tsx:106-129, 144, 157-167, 172-175` |
| 标题草稿 | 弹窗内独立标题 Input，失焦 flush；readOnly 下不可改 | `canvas-text-editor-modal.tsx:192-208` |
| 链接协议收口 | tiptap JSON 生成 HTML 后，链接只允许 `http/https/mailto/tel`，其余移除 href | `canvas-rich-text.ts:23-47` |

### 2.3 老 Markdown 语法子集、代码块 / 表格 / 链接、流式与非流式差异（codemap 未展开，本次新查）

**渲染配置**（`ai-message-markdown.tsx:16-35, 39-59`）：

- 底层 Streamdown 开启 `parseIncompleteMarkdown`（解析半截 Markdown）、`skipHtml`（原始 HTML 不进渲染）、`lineNumbers={false}`（`:51-53`）。
- 自定义组件覆盖：`h1→h2`、`h2→h3`、`h3→h4`、`h4→h5` 层级下移；段落 / ul / ol / li / blockquote / pre / code / a / hr / table / th / td / 任务框 `input`（`:18-34`）。
- 支持的语法子集（按组件覆盖与 globals.css 样式反推）：标题 1–4、段落、有序/无序列表（含嵌套）、引用、链接、行内代码、代码块、分隔线、表格（表头/单元格）、任务列表复选框；**不支持**原生 HTML 标签透传、图片无自定义组件（默认 `<img>` 行为，未做尺寸/失败兜底）。

**代码块**（`web/src/components/ai/ai-message-code-block.tsx:110-171`）：

- 语言标签从 `language-xxx` className 提取，别名表归一（`sh/shell/zsh→shellscript`、`js→javascript` 等，`:46-68`）；未知语言回退纯文本，外壳不变。
- 复制按钮：写剪贴板，1.6s 恢复图标（`:145-151`）。
- 高亮：shiki 懒加载单例，`github-light/github-dark` 双主题 CSS 变量 `--shiki-light/--shiki-dark`（`:70-80, 129-134`；样式 `globals.css:22216-22234`）。
- **流式期间不高亮**：`isStreaming` 或代码空时清空高亮 HTML，保持单色避免逐帧闪烁；延迟 120ms 后再加载高亮（`ai-message-code-block.tsx:117-121, 123-138`）。

**链接**：`target="_blank" rel="noreferrer"`（`ai-message-markdown.tsx:29`）。

**表格**：外层 `div.ai-message-markdown-table-wrap` 可横向滚动；表 `min-width: 320px`、`font-size: 0.92em`；单元格 `padding 0.48em 0.65em`、底边线；表头加粗 + 浅底（`globals.css:22249-22270`）。

**流式 vs 非流式差异**（`ai-message-markdown.tsx:39-50`；`globals.css:22052-22076`）：

| 差异点 | 流式 `isStreaming` | 非流式 |
| --- | --- | --- |
| 光标闪烁 | 渲染器尾部 `::after` 光标动画（steps 循环，reduced-motion 下降为静态 0.45 透明度） | 无光标 |
| 组件集 | 流式组件集 `streamingComponents` | 静态组件集 `staticComponents` |
| shiki 高亮 | 跳过（单色） | 延迟 120ms 后高亮 |
| 动画 | `fadeIn`，词节奏 140ms / 字符 120ms，stagger 8/16ms | 无动画 |

**样式来源**：`globals.css` `.ai-message-markdown*` 一族（`globals.css:22045-22277`）+ `streamdown/styles.css`；**没有** Tailwind `prose` 类。

### 2.4 新仓库现状核对（本次新查）

- 新仓库前端**零处** markdown / tiptap / streamdown / react-markdown / remark 引用（`web/src` 全量 grep 0 命中）；`web/package.json` 依赖段无上述包。
- 生成物 `model/generated/node-declarations.json` 当前 **7 类型**：`audio / draw / frame / image / submap / text / video`，已无 `markdown` 条目；`text` 字段集 `content, x, y, width, height, locked, scopeId`（生成物；后端声明 `modules/canvas/node/node.go:365-369`）。
- 后端注释已记录裁决："markdown 不是独立节点类型（用户 2026-12-15 裁决）：Markdown 源码存 `text.content`"（`node.go:375-376`）。
- 新文本节点：节点体 `TextNode` 只有 textarea，本地草稿带 `baseRevision`，失焦 / Mod+Enter 提交，Esc 放弃草稿；`locked` 只读（`web/src/features/canvas/ui/nodes/text-node.tsx:26-32, 53-78`）。
- 面板内 content 字段：`NodeFieldForm` 的 StringField 多行分支（`node-field-form.tsx:105, 115-128`）；面板按声明分组挂载（`node-panel-overlay.tsx:96-117`）。
- 新仓库占位文案：`canvas.node.placeholder` = "输入内容…" / "Type something…"（`messages/zh-CN.ts:9`、`messages/en-US.ts:9`）。
- 后端内容字段读写面：`contentField` Readers=`readAll`、Writers=`writeAll`（`node.go:269-280`）；结构字段默认 `[user, program]`，agent 不显式加则不可写（`node.go:256-267`）。

## 3. 新项目落法

### 3.1 撤销 `markdown` 类型后，`text` 的 Markdown 预览放哪（问题 3）

**现状缺口**：节点体与面板内都是纯 textarea，无预览、无源码/预览切换（`text-node.tsx:53-78`；`node-field-form.tsx:115-128`）。

**候选方案与取舍**：

#### 方案 A：节点内"源码 / 预览"切换，双击进编辑

- 形态：节点非编辑态按 Markdown 渲染；双击或节点工具栏按钮在源码 textarea 与预览之间切换。
- 兼容既有交互：老 Markdown 节点外观直接对齐；但新仓库双击现状是打开节点设置面板（`canvas-node.tsx:113`），节点内切换会与面板打开手势分叉，必须二选一或明确手势层级。
- 取舍：✅ 节点本体可见排版；❌ 小节点内切换控件可发现性弱；❌ 与"节点设置面板 = 老 composer"裁决（brief §1）存在第二处输入面风险；❌ 窄节点上源码与预览不能共存。

#### 方案 B：面板编辑框分栏（源码左 / 预览右）

- 形态：编辑发生在 `node-panel-overlay` 的 content 分组，textarea 与受限渲染预览同栏并排，预览随草稿实时刷新。
- 兼容既有交互：维持新仓库双击 → 开面板现状；不新建第二处提示词输入面；面板宽 `clamp(320px, 22vw, 640px)`（`node-panel-overlay.tsx:72`），分栏宽度可行。
- 取舍：✅ 编辑区宽、预览与草稿同源；✅ 节点本体保持单一形态；❌ 不打开面板时节点本体看不到排版效果；❌ 分栏在 320px 下限宽度会拥挤，需收缩为上下叠放或预览可折叠。

#### 方案 C：编辑态就地分栏，只读态渲染

- 形态：双击就地进入编辑，textarea 占左半、预览右半；失焦回到节点渲染态；`locked`/只读态只渲染、不进编辑。
- 兼容既有交互：最接近老项目就地编辑路径；但新仓库双击口径已是开面板，就地分栏需要改回就地手势。
- 取舍：✅ 所见即所得；❌ 窄节点分栏拥挤；❌ 手势口径回退成本；❌ 编辑/预览两套状态要本地投影，不落库（AGENTS §7.4 本地投影纪律）。

**建议（供 W1 裁决，不代用户改判）**：**以方案 B 为主**（面板内源码/预览分栏），节点本体非编辑态落受限 Markdown 渲染（吸收方案 C 的只读态部分）。理由：①对齐 brief §1"节点设置面板就是老 composer、不另建第二个提示词输入面"；②预览与本地草稿同源，避免双真相；③双击行为维持现状，手势不分叉；④渲染器只服务只读/预览两个场景，能力面收窄。方案 A 仅在 W2 节点工具栏确认需要"节点内快速切换"时再评估。

### 3.2 渲染器选型（问题 4）：自研受限渲染 vs `streamdown` / `react-markdown`

按 AGENTS §7.5「依赖准入四问」逐项评估。

#### 四问评估

| 准入问 | 评估 |
| --- | --- |
| **谁消费** | 单一消费方：canvas `text` 节点（非编辑态渲染 + 面板预览）。Agent 消息流 / 创作页消息不在本 feature；无跨域复用、无第二个同构协议消费方。 |
| **为什么不能手写** | 本场景需要的只是老节点实际用到的窄子集（见 §2.3）；不需要流式动画、不需要 mermaid 图、不需要 HTML 透传、不需要代码块高亮（首轮可单色）。手写解析的主要风险在嵌套列表、表格对齐、转义链接与代码块内反引号，可用窄测试守住。 |
| **谁维护** | `react-markdown` / unified 生态版本稳定、长期维护；`streamdown` 迭代快、能力超配（marked 解析、rehype-raw、可选 mermaid、整套动画体系）；自研无上游维护成本，但语法与 XSS 面自己守。 |
| **静态成本** | 见下方体积量级；老仓库已装 `react-markdown@10.1.0` + `remark-gfm@4.0.1`，但画布 Markdown 节点实际走 `streamdown@2.5.0`（老 `web/package.json` 依赖段；安装实测 raw 体积见下）。 |

#### 体积量级（数据来源：npm registry `dist.unpackedSize`，2026-12-15 查询；raw 源码 + 类型，**非浏览器 bundle / gzip**；bundle 与 gzip 未量测，待 build 体积对比补账）

| 包 | 版本 | unpackedSize（npm registry） | 备注 |
| --- | --- | --- | --- |
| `react-markdown` | 10.1.0 | 51.4 KB | 传递依赖 unified / remark-parse / remark-rehype / mdast-util-to-hast / micromark 系；raw 合计数百 KB；gzip 量级估计 ~15–25 KB（**未量测**） |
| `remark-gfm` | 4.0.1 | 21.5 KB | GFM 表格 / 删除线 / 任务框 / 自动链接；与 react-markdown 搭配 |
| `streamdown` | 2.8.3（老仓库安装 2.5.0：94.1 KB raw） | 147.8 KB unpacked | 传递依赖 `marked@18.4.2`（699.6 KB unpacked）、remend、rehype-raw/sanitize 等；旧仓库 raw 实测：marked 434.7 KB、remend 23.4 KB |
| `mermaid`（streamdown 可选图） | 12.4.1 | 127.8 MB unpacked | 老仓库安装 raw 82.2 MB；本轮不做图，但若引 streamdown 需确认图能力是否被裁剪 |
| `shiki`（老代码块高亮） | 老仓库安装 raw 679.0 KB | — | 本轮不默认引入；如后续要高亮需单独走准入四问 |

> 老仓库 `web/node_modules` 实测 raw：`react-markdown 51.4 KB`、`remark-gfm 21.5 KB`、`rehype-raw 12.2 KB`、`streamdown 94.1 KB`、`@streamdown/code 4.7 KB`、`shiki 679.0 KB`、`marked 434.7 KB`、`mermaid 82.2 MB`、`remend 23.4 KB`、`unified 148.6 KB`、`remark-rehype 47.2 KB`、`hast-util-to-jsx-runtime 61.4 KB`（本次读取 `web/node_modules` 目录清单）。

#### 结论

**优先自研受限渲染：解析到自有 AST / 纯数据形状，输出 React 元素；禁止 `dangerouslySetInnerHTML`。**

理由：

1. **消费方单一、能力需求窄**：渲染只服务 text 节点只读态与面板预览，不需要 streamdown 的流式动画、mermaid 图、HTML 透传与代码块高亮体系。
2. **静态成本**：不引 streamdown（marked + 可选 mermaid 重依赖，能力超配）；react-markdown + remark-gfm 虽维护成熟，但在单一消费方场景下仍带入 unified/micromark 整条解析链，首轮可由自研窄子集替代。
3. **安全面**：React 元素输出天然规避 HTML 注入；链接协议白名单复用老口径（`http/https/mailto/tel`，`canvas-rich-text.ts:38-47`），禁止脚本上下文 URL。
4. **硬约束核对**：不搬 `streamdown` / `tiptap` / `excalidraw` / 老主题对象 / 老 CSS（brief §1）；新仓库当前 0 处相关引用，无历史包袱。

**回退条件**：若 W1 施工发现实际需要的语法超出窄子集（嵌套表格对齐、复杂嵌套列表、代码块高亮、脚注/数学公式等），再回头评估 **`react-markdown + remark-gfm`**（不选 streamdown），届时按准入四问补 bundle/gzip 体积对比与台账。

### 3.3 新项目必须改 / 核对的文件清单

| 文件（相对 `web/`） | 改什么 |
| --- | --- |
| `src/features/canvas/ui/nodes/text-node.tsx` | 非编辑态受限 Markdown 渲染；编辑态维持 textarea；空态文案；只读/locked 态只渲染不进编辑；与草稿/冲突徽标并存（现有 `hasDraft/serverChanged` 角标保留） |
| `src/features/canvas/ui/node-field-form.tsx` | 面板 content 多行字段接预览分栏（方案 B）；StringField 分支区分源码/预览 |
| `src/features/canvas/ui/node-panel-overlay.tsx` | 预览分区挂载位置与折叠/叠放口径（320px 下限宽度的降级） |
| `src/features/canvas/model/`（纯规则 + 类型） | 新增受限渲染所需的纯解析/归一函数与值类型；按六层归属，解析规则不进 ui |
| `src/features/canvas/messages/zh-CN.ts`、`en-US.ts` | 预览/切换/空态/只读态文案；走 `t()`，不写裸中文字面量 |
| `src/features/canvas/model/generated/node-declarations.json` | 生成物核对：当前已 7 类型无 markdown；W1 若后端无字段变更，不应重生成出第二份清单 |
| 后端 `modules/canvas/node/node.go` | 核对 markdown 注释与字段集；确认 `text.content` 存纯文本/Markdown 源码口径；不新增类型、不新增字段（brief §1） |
| 窄测试（`model/` 下） | 受限解析/渲染纯函数测试：标题、段落、ul/ol、引用、链接白名单、行内/块级代码、hr、表格、任务框、转义与非法协议 |

## 4. 差距清单

| 能力 | 老项目事实（证据） | 新项目现状（证据） | 差距 / 待办 |
| --- | --- | --- | --- |
| 节点文本编辑 | 就地 textarea + 弹窗 tiptap 两条路径（`canvas-node-content.tsx:267-285`；`canvas-text-editor-modal.tsx:91-130`） | 节点内 textarea + 面板内 textarea（`text-node.tsx:53-78`；`node-field-form.tsx:115-128`） | 无富文本结构；无弹窗编辑器；本轮按裁决不补 tiptap |
| 字号自适应 | 几何均值公式，8–72 钳制，base 取 `metadata.fontSize`（`canvas-text-scale.ts:1-19`；`canvas-node-content.tsx:257`） | 固定正文字号（`text-node.tsx:54` 继承 `--fs-body/--lh-body`，`styles.css:48,52,420-421`） | 不随节点尺寸变化；W4 前按 token 档位方案定，禁字面量 fontSize（brief §5） |
| 行高 | 节点体 `round(fs*1.65)`；弹窗 `leading-7`（`canvas-node-content.tsx:258`；`modal:97,256`） | `--lh-body 1.65`（`styles.css:52,324,421`） | 口径基本一致；自适应字号若落档位，行高同步走 token |
| 内边距 | 节点体 `pt-10` + `px-4 pb-4`；弹窗 `px-8 py-7`（`canvas-node-content.tsx:267,271,294`；`modal:97,256`） | 节点体 `px-4 py-3`（`text-node.tsx:35`） | 内边距口径需 W2 chrome 对齐，走 token |
| Markdown 渲染 | Streamdown + GFM + shiki 代码块高亮（`ai-message-markdown.tsx:42-59`；`ai-message-code-block.tsx:110-171`） | 无渲染器（grep 0 命中） | W1 落自研受限渲染；代码块首轮单色，高亮登记债务 |
| 空态 | "双击编辑文字"（`canvas-node-content.tsx:295`）；Markdown 节点回落提示（`markdown-node.tsx:27-33`） | "输入内容…"（`messages/zh-CN.ts:9`） | 文案口径对齐；空态不引导双击（新双击=开面板） |
| 草稿与提交 | 就地直写；弹窗 400ms 防抖 / IME 立即 / blur·close·switch flush；租约门；远端不覆盖待写草稿（`canvas-text-draft-queue.ts:1-97`；`use-canvas-node-editor.ts:178-185`） | 本地草稿带 baseRevision，失焦 / Mod+Enter 提交，Esc 放弃（`text-node.tsx:29-32, 66-77`） | 无 IME 三路合并、无租约门；并发语义按 gen2 LWW + conflicts 口径在 write/flight 层落地，不在文本层复制老机制 |
| 只读条件 | readOnly / locked / 租约三重（`canvas-node.tsx:343,373`；`modal:134`；`use-canvas-node-editor.ts:181`） | `locked` 只读（`text-node.tsx:26,57`） | 租约与远端只读口径待接入层补齐 |
| 上游文本回落 | Markdown 节点自身空 → 上游文本节点 content/prompt（`markdown-node.tsx:22-25`） | 无（refs 槽位归一未到本轮） | 登记债务；refs 落地后再评估 |
| 链接处理 | 弹窗富文本协议白名单；Markdown 链接 `target=_blank rel=noreferrer`（`canvas-rich-text.ts:38-47`；`ai-message-markdown.tsx:29`） | 无链接渲染 | 自研渲染复用白名单；外链新标签打开口径待 W2 定 |

## 5. 风险

1. **双真相风险**：节点本体渲染与面板预览若各写一套解析/样式，会出现两处排版不一致。缓解：同一套受限渲染组件与纯函数，预览只是只读挂载。
2. **自研解析漏语法**：嵌套列表、表格对齐、转义链接、代码块内反引号、特殊字符转义都可能漏；必须以窄测试锁定老节点实际用到的子集，负例覆盖非法协议链接与未闭合标记。
3. **注入面回退**：自研过程中不得退回 `dangerouslySetInnerHTML`；链接必须协议白名单收口，禁止 `javascript:` / `data:` 上下文 URL。
4. **字号自适应与 token 纪律冲突**：老公式产出任意 px；新仓库 brief §5 禁 `text-[13px]`、`fontSize: 12`、`style={{ fontSize }}`。自适应若做，必须落到档位/比例映射，由 W4 `no-hardcoded-type` 守卫过夹具。
5. **双击手势分叉**：老双击 → 就地/弹窗；新双击 → 开面板（`canvas-node.tsx:113`）。方案 A/C 都会改手势口径，需 W1/W2 明确裁决，避免节点内切换与面板打开互相拦截。
6. **老富文本结构无字段对应**：撤销 markdown 类型后，老 `richText`（bold/italic/color/highlight/align/list 结构）在新模型无对应字段；greenfield 无存量，不做兼容层（AGENTS §1.2），但 W1 需确认 `text.content` 存纯文本/Markdown 源码口径，不留第二份等价清单。
7. **重依赖诱惑**：代码块高亮（shiki，老仓库 raw 679KB）、流式动画（streamdown）、图表（mermaid）都是老项目有但本轮不做的项；任何引入必须先过准入四问 + 体积对比台账，不能"顺手装上"。
8. **codemap 过期风险**：codemap 是快照；本文件已复核引用行号，但后续施工若老仓库再变，以代码与 `docs/gen2/` 定稿为准；发现 codemap 与代码冲突要回写 codemap，不在业务代码里兼容两套口径。

---

### 附：本轮不做 → 债务登记建议

| 建议 ID | 缺口 | 证据（老仓库） | 归属 | 退出条件 | 门禁 |
| --- | --- | --- | --- | --- | --- |
| D-CANVAS-TEXT-01 | 富文本格式（bold/italic/color/highlight/align/list 结构）在新模型无字段；老 tiptap 扩展未迁移 | `canvas-text-editor-modal.tsx:279-393`；`canvas-rich-text.ts:11-21` | canvas / write | 确认 `text.content` 只存纯文本/Markdown 源码，老富文本节点不迁移；如需格式，另立字段声明 | 软 |
| D-CANVAS-TEXT-02 | Markdown 代码块语法高亮（shiki）未做，首轮单色代码块 | `ai-message-code-block.tsx:70-80, 117-143`；`globals.css:22216-22234` | canvas / 后续依赖准入 | 产品要求高亮时，按准入四问评估 shiki 或轻量高亮方案，补 bundle/gzip 体积对比 | 软 |
| D-CANVAS-TEXT-03 | 字号随节点尺寸自适应未做；老几何均值公式未移植 | `canvas-text-scale.ts:1-19`；`canvas-node-content.tsx:257-258` | canvas / W4 设计系统 | W4 收口时定档位/比例方案并过 `no-hardcoded-type` 守卫夹具；自适应不得引入字面量 fontSize | 软 |
| D-CANVAS-TEXT-04 | 节点上游文本回落（连线继承 content/prompt）未做 | `nodes/markdown-node.tsx:22-25` | canvas / refs | refs 槽位归一落地后再评估是否回落 | 软 |
| D-CANVAS-TEXT-05 | IME 三路合并 / 编辑租约门 / 草稿 flush 语义未复制 | `canvas-text-draft-queue.ts:1-97`；`use-canvas-text-lease.tsx:7-16` | canvas / write、task | 并发语义按 gen2 LWW + `conflicts[]`（superseded / 结构冲突）在 write/flight 层重新落地；文本草稿只作本地投影。幂等、租约、LWW 属硬门禁，归对应能力包，不在文本层复制 | 硬（幂等 / LWW 归属层） |
