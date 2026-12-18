# 前端页面样式对齐共享简报（2026-12-17）

> 本文件是所有"页面样式对齐"子 agent 的唯一共享前提：先读完本文件，再读自己的派发说明。
> 目标：把新项目（`F:\Trae projects\bashArt-greenfield\web`）**已经存在的非-canvas 页面**的视觉样式，
> 尽可能向老项目（`F:\Trae projects\open-ai-canvas-pr3\web`）对齐——重点是**字号、字重、行高、颜色、间距、
> 圆角、边框、阴影、控件状态（hover/active/disabled/focus）与页面布局比例**。
> 不改功能、不改数据流、不改后端接线、不改目录结构。

---

## 0. 已经对齐过的范例

- `features/canvas/**` 已按同一目标对齐完毕，**不要碰**；想参考"怎么对齐"可读
  `web/src/styles.css` 里带 `老项目 …` 注释的 token，以及 `features/canvas/ui/` 的写法。
- `web/src/styles.css` 已把老项目 `--fs-*` / 圆角 / 阴影 / 控件语义色（switch/segmented/input/tag）移植成
  `--bc-*` 与工具类；`shared/ui/*` 的按钮/输入/弹窗/下拉/分段等已按老 antd 控件外观复刻过一次。

## 1. 老项目在哪里、读什么（只读）

老仓库 `F:\Trae projects\open-ai-canvas-pr3` **只读**：不写、不 install、不 build、不跑测试、不 git 操作。

按优先级读：

1. **页面 JSX 与同目录 CSS**：`web/src/pages/<域>/**`、`web/src/components/<域>/**`（co-located `.css` 就是该页视觉规格）。
2. **全站样式 token 与控件**：`web/src/styles/globals.css`（26000+ 行，含 `--user-*` / `--fs-*` / `--space-*` / `--r-*`）、
   `unified-inputs.css`、`unified-buttons.css`、`primary-buttons.css`、`button-tokens.css`、`workspace-product.css`、
   `studio-theme.css`、`studio-primitives.css`、`admin-ui.css`、`overlays.css`、`scrollbars.css`。
3. **主题值**：`web/src/lib/app-theme.ts`（antd light/dark 控件色）、`web/src/lib/skin-themes.ts`（多皮肤；**只对齐 classic 默认皮肤**）。
4. **侦察报告**：`docs/build/recon/2026-12-16-page-recon/<你的域>.md`（第 4 节「外观与交互规格」），
   以及 canvas 的 `docs/build/recon/2026-12-15-node-chrome/` 作为写法范例。

> 老项目是多皮肤 + AntD；新项目**只有一套 `--bc-*` 语义 token + light/dark 双主题**。
> 对齐 = 把老项目 classic 皮肤的**视觉值**翻译成新项目的 token 工具类，**不是**把老 CSS 搬过来。

## 2. 新项目皮肤系统（必须遵守）

唯一真源：`web/src/styles.css`（`:root` light / `.dark` dark / `@theme inline` 派生工具类）。

可直接用的语义工具类（示例，完整见 styles.css）：

| 维度 | 可用写法 |
| --- | --- |
| 字号 | `text-label`(11) `text-caption`(12) `text-ui`(13) `text-body`(14) `text-heading`(16) `text-title`(22) `text-display`(32)，`text-[length:var(--fs-*)]` 仅当需要非层级字号 |
| 文字色 | `text-fg` `text-muted` `text-faint` `text-inverse` `text-accent-fg` `text-success` `text-warning` `text-danger` `text-info` |
| 背景 | `bg-app` `bg-surface` `bg-raised` `bg-sunken` `bg-glass` `bg-glass-strong` `bg-overlay` `bg-accent` `bg-accent-soft` `bg-control-surface(-hover/-active/-disabled)` `bg-control-selected-bg` `bg-control-track` `bg-tag-bg` `bg-elevated` `bg-success-soft` `bg-warning-soft` `bg-danger-soft` `bg-info-soft` |
| 边框 | `border-line` `border-line-subtle` `border-line-strong` `border-tag-border` `border-accent` `border-danger` … 配 `rounded-xs/md/lg/2xl/full` |
| 阴影/玻璃 | `shadow-xs/sm/md/lg/xl`、`surface-float`、`surface-glass` |
| 控件尺寸 | `h-control`(light36/dark34) `h-control-sm` `h-control-lg` `h-menu-item` `gap-icon` `h-toolbar` |
| 按钮禁用 | `disabled:opacity-[var(--btn-disabled-opacity)]`（0.42） |

`shared/ui/*`：`button`（变体/尺寸）、`input`、`textarea`、`input-number`、`dialog`、`dropdown`、`tooltip`、`popover`、
`switch`、`segmented`、`select`、`tag` 已内置控件样式。**页面通过它们的外观，不要自造第二套按钮/输入。**

### 2.1 硬纪律（守卫会拦，违反即红）

- **禁色值字面量**（G12）：`#hex` / `rgb()` / `hsl()` / `oklch()` 一律不许出现在源码；只能 `var(--bc-*)` / `var(--canvas-*)` 或语义工具类。
- **禁 Tailwind 调色板类**（G13）：`zinc-500` `bg-white` `text-black` `bg-amber-500/15` `text-slate-400` 等一律不许。
- **禁引用未声明 token**（G15）：`var(--xxx)` 必须已在 styles.css 声明。
- **禁 feature 自建主题/第二套 CSS**：不新建 `.css` 文件、不写 `<style>`、不读 `classList` / `matchMedia`。
- **主题靠语义 token 自动翻转**；确需只在深色区分的用 `dark:` 变体，但优先找现成语义 token。
- **不动共享文件**：`web/src/styles.css`、`web/src/shared/**`、`web/src/app/**`（除派发说明明确划给你的 `app/auth-scene/**`）、
  `web/src/services/**`、`web/src/i18n/**`、`web/scripts/**`、`docs/**`、`backend/**` 一律不写。
  → 需要新增/调整全局 token 或 `shared/ui` 组件时，**不要自己改**：在最终汇报里写「token 需求」清单
  （语义名 + light/dark 值 + 老项目证据 file:line + 用在哪），由主 agent（集成者）统一落 styles.css。
- **不动功能**：不改 hooks/model/api/ports/消息文案/key 名/测试断言逻辑；只改 `ui/**` 的 className 与纯展示 JSX 结构
  （调整嵌套以还原间距/层级可以，但不得改变事件、条件渲染语义、可访问性属性、data-* 与 aria-*）。
  - 极少数需要改同域 `ui` 内私有展示子组件是允许的；动到其他域即越界。
  - 若某域现有测试断言了 className 字符串且你的改动必须改它，可在同域测试里同步更新断言，并在汇报里写明。
- **不加依赖、不引 AntD、不引第二套图标/动效库**。
- **不改 i18n key 与文案**（文案属于内容，不属于本次样式对齐）。

## 3. 对齐方法（逐页做）

1. 先读本域侦察报告第 4 节 + 老项目本域页面 JSX 与其 CSS。
2. 抽出老项目的视觉规格清单：页面底色/卡片材质、字号层级（标题/正文/说明/标签各多少 px）、字重、行高、
   主/次/弱文字色、边框与圆角、内边距与外间距、控件高度、hover/active/selected/disabled 态、空态与加载态样式、响应式断点。
3. 与新项目当前 `ui/*.tsx` 逐项比对，**只改有差异的地方**；已经一致的不动。
4. 把老项目视觉值映射到新 token：
   - 老 `--user-page-bg` → `bg-app`；`--user-surface` → `bg-surface`；`--user-surface-muted` → `bg-sunken` 或 `bg-control-track`；
     `--user-border` → `border-line`；`--user-ink` → `text-fg`；`--user-ink-muted` → `text-muted`；`--user-ink-soft` → `text-faint`。
   - 老 `--product-accent-*` / 选中态 → `bg-accent-soft` / `text-accent-fg` / `bg-control-selected-bg`。
   - 老字号 `--fs-caption/ui/body/heading/title/display` → `text-caption/ui/body/heading/title/display`（两边数值已一致）。
   - 老 `--r-md/lg/xl` → `rounded-md/lg/2xl`；老 box-shadow → `shadow-xs/sm/md/lg/xl`。
   - 老 4px 栅格间距 → Tailwind `gap-1..` / `p-*` / `m-*`。
5. 接近但缺精确 token 时，选最接近的语义 token 并在汇报里列为「近似」；不要退回色值字面量或调色板类。
6. 深浅两套都要成立：改完自查 `.dark` 下语义 token 的翻转是否合理（值来自 styles.css 的 `.dark` 段）。

## 4. 验证（每人必跑，写进汇报）

在 `F:\Trae projects\bashArt-greenfield\web` 下：

```powershell
node scripts/guard.mjs            # 必须通过（基线是通过的；新增告警/报错要处理）
bun run typecheck                 # 必须 0 error
bun test src/features/<你的域>     # 本域窄测试必须通过（只跑本域，不跑全量）
```

- **不要跑** `bun run build` / `bun run verify`（多人并行会抢 `dist/`）；主 agent 最后统一 build。
- **不要跑** `bun test`（全量）或任何跨目录全量脚本。
- 不跑 E2E / 不启动 dev server / 不截图当验收。

## 5. 最终汇报格式（主 agent 会汇总）

```
## 负责域：<x>（写域：web/src/features/<x>/ui/**）
### 改了什么（按文件）
- path: 旧 → 新（对应老项目证据 file:line）
### 对齐但用近似 token 的点
### token / shared-ui 需求（若有）
- 名称 / light / dark / 老项目证据 file:line / 使用处
### 验证结果
- guard：通过/失败（附输出）
- typecheck：0 error
- 窄测试：N pass
### 未覆盖 / 遗留
```