# Bashart V2 创作首页裁定

## 1. 裁定范围

本文锁定 Bashart 全新架构上的 V2 创作首页、公共顶栏、管理后台外壳和前端依赖清债方向。

基线为 `2300b0cec`。旧项目只用于功能侦察，不能复制旧目录结构、旧状态管理或旧组件实现。当前首页入口是 `web/src/features/creation/ui/home-page.tsx`，页面能力必须继续通过 `CreationPorts` 注入。

## 2. 首页 V2 目标结构

首页采用单页纵向创作入口，首屏结构固定为以下顺序

1. 公共 `AppTopNav`
2. 单一主标题和轻量问候文案
3. 一个主提示词输入框
4. 四个建议按钮和换一批入口
5. 最近访问的画布项目标题和入口
6. 三列画布项目卡片
7. 页尾合规信息

`AgentEntry` 暂不作为首页常驻区块。Agent 的全局入口已经裁定为 `Ctrl/⌘+J`，只有 `handoffToCanvas` 和 Agent 会话端口真正接通后，才允许在首页增加有明确动作结果的 Agent 入口。页面不保留始终 disabled 的功能卡片。

首页首屏不等待模板、模型、公告、资产、技能或容量数据。Hero 在端口恢复期间可以先渲染，目录区独立显示 loading、空态或错误态。未接入能力返回 `available=false`，页面展示可理解的功能说明，不伪造成功、模型、价格、媒体或用户数据。

## 3. Hero 与输入框

`LandingHero` 继续只负责布局和端口结果投影，提交、报价、会话和模型规则留在 hooks 与 capability adapter。

- 标题保持一个主标题，不叠加第二个业务副标题
- 输入框宽度控制在 `640px–720px`，移动端使用内容区宽度
- 输入框保留模式选择、模型选择、附件、语音和发送位置
- 未接入的控件不显示为可点击假功能。需要保留视觉位置时使用非交互说明或由端口状态统一控制
- 模式和模型候选全部来自 `CreationPorts.listModels`
- 提示词建议只来自 i18n 候选池，按日期稳定轮换
- 动效使用 `motion` 的 `m.*` 和公共 CSS transition，遵守 `MotionConfig reducedMotion="user"`

## 4. 最近访问的画布项目合同

首页下方的模板画廊改为最近访问的画布项目。数据使用现有 `CanvasLibraryPorts.read.list`，按 `updatedAt` 降序取最近项目。首页只消费画布摘要，不复制画布列表页的 CRUD 逻辑。

现有 `CanvasSummary` 已经提供首页首版所需的真实事实

```ts
type CanvasSummary = {
  id: string
  title: string
  nodeCount: number
  createdAt: string
  updatedAt: string
  projectId?: string | null
}
```

V2 卡片的 16:9 区域先复用现有 `CanvasLibraryCard` 的中性画布预览。后续如果画布能力包提供真实缩略图，可以增加 `thumbnailUrl` 到 `CanvasSummary`，但首页不自建截图、缩略图缓存或媒体 URL 拼接规则。

没有接线时使用真实的加载骨架和未接入空态占位。占位只表现卡片结构，不写假的项目名称、节点数、作者、更新时间或封面。这样可以先完成 V2 的排版审查，接线完成后直接消费 `CanvasSummary`。

画廊交互裁定如下

- 桌面端三列 16:9 卡片，窄屏单列
- 卡片点击通过路由导航打开对应画布
- 首页只展示最近项目，不增加第二套收藏、搜索、分页或删除状态
- `Browse all` 导航到 `/canvas`
- 画布端口不可用时展示“最近画布暂不可用”的可理解文案
- 最近项目列表失败时保留首页 Hero，项目区显示可重试空态

## 5. V2 视觉相似性与动效

不引入新的动画库。Bashart 已有的 `motion@15`、`TextureButton`、`TextureCard`、`SpotlightSurface`、`HoverBorderGradient`、公共 token 和 `tw-animate-css` 足以复现上一版 V2 的视觉结构。

视觉相似性按以下合同保证

- 几何保持一致。Hero 输入框使用 `640px–720px` 最大宽度，项目区使用 `1264px` 内容宽度，项目卡片固定 `aspect-video`
- 材质保持一致。卡片、输入框和建议按钮继续消费 `--bc-*` 语义色、`TextureCard` 和 `TextureButton`，页面不写新的颜色字面量
- 排版保持一致。标题、正文、说明和等宽元信息继续使用 `styles.css` 注册的字号 token 与自托管字体
- 进入动画使用 `m.*` 配合公共 `motionTokens`，列表项目采用稳定的短延迟渐入
- hover、focus、pressed 和 loading 使用 CSS transition 与 `tw-animate-css`，不把简单状态变成 JavaScript 动画
- 退出、切换和列表增删才使用 `AnimatePresence`，并由 `MotionConfig reducedMotion="user"` 统一降级
- 画布项目占位使用静态骨架动画。用户启用减少动态效果时，骨架改为静态灰阶块，卡片仍保留相同尺寸
- 相似性验收以 token、尺寸、组件来源和窄测试为依据，不创建脱离真实页面的 HTML 仿制稿

## 6. 公共顶栏入口

当前四组分类保留，并补齐已经存在真实路由的插件入口

| 分类 | 入口 |
| --- | --- |
| 创作 | 自由画布、短剧项目 |
| 工具 | 电商、图片工具、视频工具 |
| 资源 | 技能、插件、资产 |
| 历史 | 创作任务 |

已退役的 `shortplay` 不重新加入。`/plugins` 已有路由和页面模块，因此应加入资源分类。入口是否显示继续受对应 feature 和路由门禁控制。

顶栏右侧只挂载已经具备真实能力端口的控件

- 主题切换
- 语言切换
- 账户菜单
- 个人容量菜单，接通 assets/storage 读取后再显示
- 系统公告、常驻通知、帮助反馈，分别在对应 capability 端口完成后挂载

缺少端口时不显示带有假数据的图标，也不在顶栏提前占位。账户菜单继续使用 `shared/ui/avatar.tsx` 和真实 identity profile。默认头像显示 `display_name` 或 `username` 的首字。

## 7. 管理后台外壳

管理后台退役固定左侧栏、侧栏分类折叠、侧栏底部账户区和表格密度切换。

后台改为半透明顶栏外壳

- 顶栏保留品牌、当前后台区域、全局搜索、更新日志、账户和返回工作台
- 业务分类通过顶栏下拉菜单组织
- 页面正文使用 `PageFrame`，标题和说明位于内容区外层
- 表格继续固定 44px 行距
- `.dark` 全局 token 保持现行纯黑工作台层级：`--bc-bg #000000`、`--bc-surface #0a0a0a`、`--bc-raised #111113`、`--bc-sunken #18181b`（不改为 `#171717/#232323/#2b2b2b/#333333` 灰阶；如要调整需另行产品拍板）
- 不新增 `[data-admin-root]` 主题系统
- 后台权限、危险确认、保存状态和失败语义保持原合同

## 8. 依赖裁定

本轮首页不新增第三方依赖。继续使用现有的 Radix 原语、`cva`、`clsx`、`tailwind-merge`、`lucide-react`、`motion` 和本地 Fontsource 字体。

立即保留的依赖

- `@radix-ui/react-dialog`
- `@radix-ui/react-dropdown-menu`
- `@radix-ui/react-popover`
- `@radix-ui/react-switch`
- `@radix-ui/react-tooltip`
- `radix-ui`，当前 `shared/ui/select.tsx`（`Select`）与 `shared/ui/avatar.tsx`（`Avatar`，由 `app/layout/top-nav-account.tsx` 消费）仍在消费；`Badge` 已随零生产引用清理删除
- `motion`
- `lucide-react`
- Geist、Noto Sans SC、Noto Serif SC、JetBrains Mono 本地字体

清债裁定

- `@fontsource-variable/inter` 从首屏字体栈移除。只有在代码扫描确认无独立视觉用途后，才从依赖和 `styles.css` 一并删除
- `prompt-suggestion`、`thinking-loader-clean`、`credit-star`、`comet-card`、`floating-dock` 先做生产引用扫描。只有生产引用为零且测试可迁移时才删除
- `badge`、`card` 经生产引用扫描确认为 0 后删除（`badge.tsx` 曾消费 `radix-ui` 的 `Slot`）；`avatar` 由 `app/layout/top-nav-account.tsx` 的账户菜单真实消费（`Avatar` + `AvatarFallback`），保留
- `legacy-visual.css` 归入 `@layer components`，不改变现有 token 语义
- 不引入 Ant Design、React Aria、DiceBear、LobeHub Icons、第二套动画库或第二套主题系统

依赖清理必须单独记录 `package.json`、`bun.lock`、体积基线和 guard 结果，不和首页结构改造混在一个无依据的大批次里。

## 9. 施工顺序

1. 先调整公共顶栏入口和管理后台顶栏外壳
2. 复用 `CanvasLibraryPorts`，增加首页最近项目投影 hook
3. 重做 `LandingHero` 和最近画布项目区的 V2 视觉结构
4. 接通画布目录、模型、身份和资产端口
5. 单独执行前端依赖和 legacy 视觉清债
6. 更新依赖台账、设计文档和体积基线

每一步都保持 `HomePage` 只做组合，页面组件不直接 fetch、不访问 localStorage、不复制能力包规则。

## 10. 验收边界

- 首页首屏能够在模板和模型接口未返回时稳定渲染
- 无可用端口时不出现假提交、假价格、假项目、假封面或假容量
- 桌面三列和窄屏单列的项目布局真实消费 `CanvasSummary`
- 顶栏入口与路由表一致，退役 shortplay 不再出现
- 管理后台没有固定左侧栏和表格密度开关
- 主题、语言、焦点、Escape、键盘导航和减少动态效果保持有效
- 先执行 `bun run i18n:check`、`bun run typecheck`、`bun run test`、`bun run build`、`bun run guard` 和 `bun run size`
- P2 的浏览器页面可以用于视觉确认，但不能替代 capability、合同和失败语义测试。Bashart 项目按本项目自身规则验证，不能把其它仓库的 VM3 规则套到这里
