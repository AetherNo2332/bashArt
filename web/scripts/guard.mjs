#!/usr/bin/env node
/**
 * 前端架构守卫（零 baseline、零豁免）。
 *
 * 规则：
 *  G1 深层 import：只允许 `@/features/<x>`（门面），禁止 `@/features/<x>/<内部目录>`。
 *  G2 features 不得 import `@/app`（业务模块永不认识装配层）。
 *  G3 子模块依赖方向：`model/` 不碰 React / services / 兄弟层；`ui/` 不碰 services。
 *  G4 IO 名册：`features/**` 内出现 fetch / EventSource / localStorage / localforage / crypto.randomUUID 等即失败。
 *  G5 模块级 `t()` / `translate()`：模块顶层求值译文即失败（语言切换依赖渲染期求值）。
 *  G6 硬编码中文：`features/**`（messages 除外）出现中文字面量 / JSX 文本即失败。
 *  G7 门面只再导出：`features/<x>/index.ts` 只允许 export ... from。
 *  G8 目录名黑名单：域根 / 包根禁技术分层目录名（domain/application/adapters/ports/shared/
 *      common/pkg/utils 八个名字一视同仁），且该判定递归到锚点内**任意深度**——depth≥2
 *      不再是免检通道：「把违规目录拆进子目录」不得成为免检通道
 *      （同 §10.2「拆分不得降低检查覆盖」）。
 *      锚点 = 全部真实域根 / 包根：`features/<x>/` 与 `capabilities/<x>/` 扫描派生 +
 *      显式登记的 `app/auth-scene/`（§7.12 与 13 个域同等看待）。架构自身登记的分层位置
 *      （`shared/` `services/` `lib/` `foundation/` `i18n/` `styles/` `app/` `capabilities/`）
 *      不按目录名判红——理由是「架构认这个位置」，不是「它碰巧叫 shared」。
 *      `app/adapters/` 是**登记**的装配位置（AGENTS.md §7.12：app/ 是适配器唯一落点）：
 *      登记 ≠ 豁免（登记 = 架构认这个位置，豁免 = 明知违规仍放过），真源见 SRC_LAYERS。
 *  G41 顶层分层清单：`web/src/` 下一级目录必须属于已登记的分层清单，清单外即红——
 *      新增顶层目录不得绕过全部 G8 检查。登记 ≠ 豁免：登记是「架构认这个位置」，
 *      待裁定层是「归属未裁决，故显式登记 + 每轮 observe 一次」。
 *  G9 i18n key：`t('literal')` 必须是注册表 key；禁止模板字符串 key。
 *  G10 方向：`services/**`、`shared/**` 不得 import features；`lib/**` 不得 import features。
 *  G11 双主题 token 齐备：`styles.css` 的 `--bc-*` / `--canvas-*` 颜色型变量必须 light / dark 两套同名齐备。
 *  G12 硬编码色值：源码里出现 `#hex` / `rgb()` / `hsl()` / `oklch()` 等字面量即失败（一律走 token）。
 *  G13 Tailwind 调色板：`zinc-500`、`bg-white` 这类旁路色板即失败（否则等于第二套配色）。
 *  G14 主题单一实现：`bashcanvas:theme` / `data-theme` / `prefers-color-scheme` / `matchMedia`
 *      只允许出现在 `app/providers/theme-provider.tsx`（外加 index.html 的 paint 前脚本）。
 *  G15 token 引用必须已声明：`var(--bc-*)` / `var(--canvas-*)` 拼错即失败。
 *  G15b 运行时样式变量：`var(--vp-*)` / `setProperty('--vp-*')` 必须在 RUNTIME_STYLE_VARS 登记。
 *  G16 单一职责（AGENTS.md §2.1 按性质判、§7.10）：一个文件只属于一层；JSX 不得与 IO /
 *      全局事件监听 / 状态仓创建 / 契约校验 / 文案表共现；`ui/` 不得直接 import 兄弟 model 写函数；
 *      “写函数”按导出函数体是否写状态判（成员赋值 / 集合变异 / set），解析不到再退回写动词前缀。
 *      `api/` 只做线格式适配，值 import 业务 model/规则即红（type-only 放行）；页面装配文件不得
 *      import features 内部路径（非门面）或夹带校验 / 取数；多个取数 hook 来源降级为观测警告。
 *      行数/字节只做体检报告（top-10 + >400 行点名），**不作闸门**。
 *  declaration-mirror：字段清单的唯一真源是后端声明生成物（`node-declarations.json`）。
 *      ① 手写字段清单（无 generated import / `path: '<字面量>'`）即失败；
 *      ② 面板标签走 `canvas.nodePanel.field.*` 这类 key→文案映射表即失败（约定是 `canvas.field.<key>`）；
 *      ③ `field.key === '<声明字段名>'` 这类按字段名分派即失败（控件/分区必须从 `control` / `domain` 派生）。
 *  handwritten-limit-mirror：跨端数值清单（限额表）的唯一真源是后端生成物。
 *      形态判据：源文件里出现「生成物派生键名 → 字面量数值」的对象属性赋值即失败——
 *      那是手写的第二份清单。属性读取（`limits.maxConcurrency` / `DRAMA_LIMITS.maxConcurrency`）、
 *      解构 / 函数调用 / 模板串里的键名、字符串里出现的键名都不算。
 *      键名集合从生成物现场读出（登记见 CROSS_END_LIMIT_ARTIFACTS），守卫里不写死任何键名。
 *  G17 帧调度单点（canvas）：`requestAnimationFrame/cancelAnimationFrame` 只允许出现在
 *      `features/canvas/hooks/use-frame-scheduler.ts`（每画布唯一 rAF 循环）。
 *  G18 双通道依赖方向（canvas）：`features/canvas/model/viewport-controller.ts` 只允许依赖
 *      `./viewport` 与 `./geometry`（视口/交互通道不碰 store/selectors/commands/节点类型）。
 *
 * 以下为 §7.12「前端域包与能力包同等解耦」补口（2026-12-17）。级别分硬判 / advisory：
 * 硬判失败即非零退出；advisory 只进观测清单（`[guard:observe]`），不判红、不阻塞退出。
 * 所有新规则只按性质 / 依赖方向 / 签名语义判，不设端口数、接口数、文件数、行数、方法数硬门。
 *
 * 硬判：
 *  G19 跨域门面纯度：feature 生产文件值导入其它 feature 门面（`@/features/<other>` 或跨域相对路径）。
 *      `import type` 一律放行；值导入只有落在对方 `model/` 的纯值引用（函数/常量）可放行；
 *      落在 `ui/ hooks/ api/ messages/`、解析不到、默认导入或命名空间导入即红。
 *  G21 端口类型纯洁：各域端口声明文件（单文件形态 `model/ports.ts`、`api/ports.ts`，以及
 *      一轴一文件的目录形态——目录名见 `PORT_AREA_NAMES` 登记，admin 域现为 `model/axes/`）的
 *      import 必须是本域相对路径（`./` / `../` 且不出本域）；出现 `@/` 别域/服务/后端或
 *      第三方包即红。
 *  G25 适配器落点：`hooks/ ui/ model/ messages/` 不得 import services 包；`api/` 只允许
 *      `@/services/api/` 线合同，其它 services 包（如 storage）即红。
 *
 * 以下为 §7.13「前端基础包 / 能力包与后端对齐」补口（2026-12-17 收紧）。同口径：只按性质 /
 * 依赖方向 / 路径白名单 / 职责边界判，不设端口数、接口数、文件数、行数、方法数硬门。
 * 硬判：
 *  G28 foundation 不反向依赖：`foundation/**` 不得值/类型导入 `@/features/*`、`@/capabilities/*`、
 *      `@/app/*`、`@/shared/*`、`@/services/*`；foundation 内部相对 / `@/foundation/*` 与第三方纯包放行。
 *  G29 capabilities 方向 + 包间禁互引实现：`capabilities/**` 不得 import `@/features/*`、`@/app/*`、
 *      `@/services/*`、`@/shared/*`；跨能力包实现引用（`@/capabilities/<other>/**` 值导入）即红；
 *      本包内相对路径 / 同包 alias / `@/foundation/*` 放行；跨包 `import type` 放行（合同形状复用，
 *      实现协作经 `app/` 装配注入），若后续出现第二套合同规则再评审收紧。
 *  G30 capabilities 禁 JSX：`capabilities/**` 不得含 `.tsx`、不得 import `react` / `react-*`、
 *      不得出现 JSX 语法或状态仓创建；能力包只做合同 / 端口 / HTTP 翻译，无视图职责。
 *  G31 feature 不直连能力包实现：`features/**` 生产文件不得值导入 `@/capabilities/*`；仅允许
 *      `import type ... from '@/capabilities/...'`（协议 / 合同类型边界）；深层相对路径解析到
 *      capabilities 同样判。实现经 `app/` 装配注入。
 *  G32 浏览器 / 设备 API 落点：`features/ shared/ capabilities/ foundation/` 生产代码中，
 *      clipboard / 对象 URL / createElement / 可见性 / 视口尺寸 / dpr / getComputedStyle /
 *      MutationObserver / 主题 class 直读只允许落在显式 roster（唯一通用设备适配器 + 已登记的
 *      单域私有观测债务文件）；其余未登记落点命中即红。roster 条目删除后守卫自动更严。
 *  G33 适配器落点复核：真实 HTTP / IO 适配器只允许落在 `app/`、`capabilities/<name>/adapter.ts`、
 *      `services/api/*` 线合同；沿用 G25 / G29 白名单，不另设数量闸门（能力包 adapter 对
 *      `@/foundation/http` 的导入是合法底座依赖，不误伤）。
 *  G34 禁用态整钮压暗：`disabled:opacity-*` / `data-[disabled]:opacity-*` 且值 ≤ 0.55 即红
 *      （整元素透明度同时压灰底色与文字，灰底灰字看不清；禁用配色落显式 disabled:bg-* 与 disabled:text-*）。
 *  G35 低对比配色：同一 className 显式出现的「底 + 字」（含 hover/active/disabled/selected 态继承）
 *      按 styles.css token 实值算 WCAG 对比度，任一主题 < 4.5:1 即红（只查同框显式组合，不猜继承背景）。
 *  G36 文字叠透明度：同框出现字号类 + 文字色 + 基础 opacity（0.25–0.75）即红（整层压淡可读文字）。
 *  G37 禁轮询：生产代码禁 `setInterval` / `refetchInterval` / 自递归 `setTimeout`——任务与进度变化
 *      消费 eventbus / SSE 订阅，不靠定时拉取；纯本地 UI 时钟走显式 roster（写明"为什么不是轮询"）。
 *  G38 色彩级联：`styles.css` 中未分层的元素基础规则（`button` / `input` / `*` 等）声明
 *      color / background / font / outline / border / opacity / box-shadow 即红——它们会压过
 *      `@layer utilities` 的 `text-*` / `bg-*` 工具类，按钮前景色退化成继承色与底色撞色；
 *      基础重置统一放 `@layer base`。
 *
 *  G39 深路径引用（§7.3 / §7.12「禁止深层路径」）：feature 内部路径只经 feature 门面出口。
 *      §7.3 是无条件口径——深路径 import 本身就是问题，与是否跨 feature 无关；故相对形态的
 *      判定放宽到「任何层深进 feature 内部」（app/ shared/ services/ lib/ i18n/ foundation/
 *      capabilities/ 里的相对深引用同样命中）。
 *      三种形态同一口径判定：① 静态别名深路径 `@/features/<x>/<sub>`（沿用既有 G1 报告，
 *      不改既有编号与语义）；② 动态别名深路径 `import('@/features/<x>/<sub>')`；
 *      ③ 相对深路径（解析后落在 `features/<y>/<sub>/`）。
 *      放行：`features/<y>` 与 `features/<y>/index`（门面出口）；同 feature 内部引用
 *      （域内相对引用是既有惯例，不改成新报错）；导入方在 `i18n/generated/**`（声明生成链的
 *      既定出口，与别名形态同一白名单，未扩大）。
 *  G40 `shared/` 不得声明端口轴（§7.1 / §7.13）：端口轴真源在 `foundation/<axis>/ports.ts`，
 *      `shared/` 只许 React 注入接线与注册表。端口形态 = 成员全是函数型成员的 interface，
 *      或成员全是「同文件端口 interface」引用的端口轴聚合类型；命名 / 文件语义为 `*Port(s)`
 *      结尾或落在 `ports.ts`。React 上下文（`extends` 外部类型 / `createContext<X>` 实参 /
 *      `*Context*` 命名）不算端口轴。
 *  G43 管理员配置注册表完整性：扫 `features/admin/model/configs/` 目录下全部 `*.ts`（排除测试 /
 *      声明文件）的顶层导出对象字面量数组，条目跨文件聚合成一张注册表；每条条目的 `id` 与
 *      `route` 模板必须全局唯一（可靠静态判定）。registry.ts 仍导出 `ADMIN_CONFIGS` 但目录
 *      聚合 0 条（如 `[...A, ...B]` 静态不可识别）即 fail-closed 判红，避免规则空转。
 *      疑似重复对（logs/overview、login-logs/email-logs、access/email、storage/storage-access、
 *      workbench-tools/pose-library）实读均为不同路径，不是别名 / 重定向；注册表不维护老地址
 *      重定向，因此按 route 模板字面值判唯一、不同路径一律允许。
 *  G44 管理员策略入口冻结（OD-2026-12-23-13，B4 已退场 runtime_policy）：扫 configs 目录聚合条目——
 *      出现 `policyKey === 'runtime_policy'`（该聚合键已退场，出现即红），或 `fields` 仅含单个
 *      `kind: 'json'` 文本域承载复合策略 → 判红；存量条目 legacy 清单已清空，任何条目均按新增判。
 *      同时对 `app/adapters/admin-capability-ports.ts` 的 `mapperFor` 按策略 key 分支的
 *      硬编码形状映射做冻结：存量 legacy 清单已清空（5 个存量 key 的形状元数据已下沉到
 *      `capabilities/<pkg>/policy.ts`），出现任何 key→形状映射即判红。静态判定的边界：只认
 *      `mapperFor` 函数体里的 `case '<key>':` 与 `scope === '<key>'` 两种显式分支。
 *  G47 公告 / 富文本禁 HTML 裸渲染：生产文件（测试 / 生成物除外）不得直接写 `.innerHTML =`
 *      赋值或裸用 `dangerouslySetInnerHTML`；公告 / 反馈 / 协议正文的 Markdown 渲染统一走
 *      `shared/ui/Markdown`。「纯文本长正文未走 Markdown」属语义判定，不在本规则静态覆盖面。
 *  G52 管理员工作区声明引用完整性（单一声明 = `features/admin/model/configs/workspaces.ts` 的
 *      `WORKSPACES` 对象字面量数组）：hostConfigId 必须存在于 ADMIN_CONFIGS 且带 route；成员 configId
 *      必须可解析；声明 sections 时成员 sectionKey 必须落在本工作区 sections 内、未声明时成员不得带
 *      sectionKey；paneKey 非空且同一工作区内不重复；工作区 id 与 hostConfigId 各自唯一。
 *  G53 管理员工作区唯一挂载 + 无孤儿：同一 configId 在所有工作区中最多出现一次；每条无 route 的配置
 *      （EMBEDDED_CONFIGS 全部条目）必须恰好归属一个工作区——这是「删掉一行声明导致配置静默不可达」
 *      的唯一拦截点。fail-closed：workspaces.ts 缺失或静态解析 0 条工作区，而仓库确实存在无 route
 *      配置条目时判红（声明缺失或形状不可静态识别）。
 *  G55 配置 id 字面量引用可解析：`features/admin/ui/**` 出现与聚合配置 id 集合完全相等的字符串
 *      字面量时，无 route 的 id 必须已在 WORKSPACES 声明为成员；有 route 的顶层配置（如 overview）
 *      被 configById 引用属合法。不做任意字符串模糊匹配。
 *
 *  G54 管理员视图清单只能来自声明：`features/admin/ui/**` 出现「成员全部是已知配置 id」的联合类型、
 *      字符串字面量数组，或「键全是已知配置 id 且值不是函数 / 组件」的对象常量 / Record 键集 → 判红
 *      （该视图清单应来自 configs/workspaces.ts）。值类型是函数 / 组件的对象表是渲染分派表，不是
 *      视图清单，放行：视图清单用数组 / 联合类型表达，渲染分派用函数值对象表达。
 *
 *  端口类规则的扫描范围（G20 / G21 / G22a / G22b / G24 / G24b）：= feature 域的端口声明区——
 *      位置形态由 `PORT_AREA_NAMES` 一处登记派生（单文件形态 `model/ports.ts`、`api/ports.ts`，
 *      一轴一文件的目录形态 `model/<登记目录名>/<轴>.ts`）。判定按性质：
 *      位置事实（文件是否落在端口声明区）× 内容事实（是否声明了带方法的 interface 或端口轴聚合体）；
 *      非端口性质的辅助文件（纯值类型聚合体）不按端口声明处理。子目录拆分是合法形态，但拆分不得成为
 *      免检通道——扫描范围必须跟着端口声明走。
 *
 * advisory（观测，不判红；存量清零后逐项升硬判）：
 *  G20  端口文件落点：端口声明出现在 `model/ports.ts` 之外（如 `api/ports.ts`）→ 列出文件/行。
 *  G22a 整域 `available` 布尔：端口接口顶层字段 `available: boolean` → 列出文件/接口/行。
 *  G22b 端口轴混合：跨轴动作词（open 前缀 / navigate 前缀 / handoff 前缀 / ensureEpisodeCanvas /
 *      useAsReference / makeVideo / download 前缀 / pickRefs 等）出现在端口接口方法上 → 提示评审轴归属。
 *  G23  feature 路由耦合：`react-router(-dom)` import、`window.location/history`、
 *      `useNavigate/useLocation/useSearchParams/useParams`、`history.push/replace` → 清单。
 *  G24  写操作含蓄返回：写动词方法返回 `Promise<boolean>` 或 `Promise<X | null>` → 清单；
 *  G24b 非写动词读方法返回 `Promise<X | null>` → 单独清单（区分实体缺失与失败）。
 *  G26  IO 名册补全观测：clipboard / 对象 URL / createElement / 视口尺寸 / dpr /
 *      getComputedStyle / MutationObserver / visibilityState → 清单（只观测不判红；待非 canvas
 *      同源原语改走 foundation/device、canvas owner 清理（FE712-11）后随 G32 升硬判）。
 *  G27  主题态直读观测：`classList.contains('dark'|'light')` 等直读主题态信号 → 清单
 *      （待 canvas owner 清理（FE712-11）后升硬判）。
 *  G42  生成镜像 eol 覆盖：核对 web/src 下实际存在的 generated 目录是否都被根
 *      `.gitattributes` 的 eol 规则覆盖（漏配 → Windows 上逐字节陈旧检查误红）。只报告，不改
 *      `.gitattributes`（那是集成者的写域）。
 *  G45  管理员列表注册表：条目声明的 `filters` 与 `defaultPageSize`（档位 20/50/100）必须由
 *      config-list 消费渲染。框架面落地中：registry 条目尚未声明这两个字段时规则跳过（不算红）；
 *      声明一旦出现即按性质观测（档位越界 / 声明未被消费）。声明驱动、不绑定具体实现形状。
 *  G46  管理员配置表单：clean 时保存按钮禁用、凭证 / password 字段不计入 dirty、dirty 离开拦截。
 *      行为态：未出现 dirty 声明时规则跳过；出现声明后做宽松文本级观测。离开拦截（路由装配层）
 *      不可纯静态判定，由 config-form / use-admin-data 单测覆盖，本规则只要求表单导出 dirty 判定
 *      或提供离开拦截 hook 调用证据。
 *
 * 用法：
 *   node scripts/guard.mjs                 # 扫 src
 *   node scripts/guard.mjs --root <dir>    # 扫指定根（守卫自测用）
 *   node scripts/guard.mjs --styles <file> # 换一份 styles.css（守卫自测用；默认唯一真源 src/styles.css）
 *   node scripts/guard.mjs --list-rules    # 打印硬判 / advisory 规则注册表（JSON；守卫自测由此派生规则清单）
 */
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, extname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { auditStyles, undeclaredTokenRefs, undeclaredRuntimeVars, RUNTIME_STYLE_VARS } from './design-tokens.mjs'
import { buildVisibilityPalette, checkBaseCascade, checkVisibility } from './visibility-guard.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const webRoot = resolve(here, '..')
const argRootIndex = process.argv.indexOf('--root')
const scanRoot = argRootIndex === -1 ? join(webRoot, 'src') : resolve(webRoot, process.argv[argRootIndex + 1])
const argStylesIndex = process.argv.indexOf('--styles')
const stylesFile =
  argStylesIndex === -1 ? join(webRoot, 'src', 'styles.css') : resolve(webRoot, process.argv[argStylesIndex + 1])
const registryFile = join(webRoot, 'src', 'i18n', 'generated', 'registry.ts')

/**
 * 硬判规则注册表（唯一真源）：`--list-rules` 输出它，守卫自测的元测试由此派生规则清单，
 * 测试里不再手写一份会漂移的 id 列表；`report()` 遇到未登记的 id 会在收尾时报出来。
 *
 * 说明：G33「适配器落点复核」是 G25 / G29 的复核口径，本身不单独产出违规，故不在表内。
 */
const HARD_RULES = new Map([
  ['G1', '深层 feature import：只允许 @/features/<x> 门面'],
  ['G2', 'feature 不得 import 装配层 @/app'],
  ['G3', '子模块依赖方向：model / ui / hooks 各层边界'],
  ['G4', 'IO 名册：features 内不得直连 IO'],
  ['G5', '模块级 t() / translate()'],
  ['G6', '硬编码中文（messages 除外）'],
  ['G7', '门面只再导出'],
  ['G8', '目录名黑名单：八个技术分层 / 共享桶名，锚点内任意深度'],
  ['G9', 'i18n key 必须在注册表内'],
  ['G10', 'shared / services / lib 不得 import features'],
  ['G11', '双主题 token 齐备'],
  ['G12', '硬编码色值'],
  ['G13', 'Tailwind 调色板旁路'],
  ['G14', '主题单一实现'],
  ['G15', 'token 引用必须已声明'],
  ['G15b', '运行时样式变量必须登记'],
  ['G16', '单一职责：禁共现对 + 层归属 + 主导出唯一'],
  ['G17', '帧调度单点（canvas）'],
  ['G18', '双通道依赖方向（canvas）'],
  ['G19', '跨域门面纯度'],
  ['G21', '端口类型纯洁'],
  ['G25', '适配器落点'],
  ['G28', 'foundation 不反向依赖'],
  ['G29', 'capabilities 方向 + 包间禁互引实现'],
  ['G30', 'capabilities 禁 JSX'],
  ['G31', 'feature 不直连能力包实现'],
  ['G32', '浏览器 / 设备 API 落点'],
  ['G34', '禁用态整钮压暗'],
  ['G35', '低对比配色'],
  ['G36', '文字叠透明度'],
  ['G37', '禁轮询'],
  ['G38', '色彩级联'],
  ['G39', '深路径引用：feature 内部路径只经 feature 门面出口'],
  ['G40', 'shared/ 不得声明端口轴'],
  ['G41', '顶层目录必须属于已登记的分层清单'],
  ['G43', '管理员配置注册表完整性：registry.ts 的 id 与 route 模板唯一'],
  ['G44', '管理员策略入口冻结：runtime_policy（已退场）/ 单 json 文本域 / mapperFor 任意 key 形状分支'],
  ['G47', '公告 / 富文本禁 HTML 裸渲染：禁 innerHTML 赋值 / dangerouslySetInnerHTML，正文走 shared/ui/Markdown'],
  ['G51', '单一 URL 链路：能力包只写后端相对路径，装配层单一 VITE_API_BASE 运行时'],
  ['G52', '管理员工作区声明引用完整性：hostConfigId / configId / sectionKey / paneKey 必须可解析且唯一'],
  ['G53', '管理员工作区唯一挂载：无 route 配置必须恰好归属一个工作区（缺失即静默不可达）'],
  ['G55', '配置 id 字面量引用必须可解析：无 route 的 id 必须已在工作区声明为成员'],
  ['G54', '管理员视图清单只能来自声明：ui 层禁全为已知配置 id 的联合类型 / 字面量数组 / 非函数值对象键集'],
  ['declaration-mirror', '字段清单唯一真源（后端声明生成物）'],
  ['handwritten-limit-mirror', '手写跨端数值清单（真源在后端生成物）'],
  ['no-hardcoded-type', '硬编码排版（字号 / 行高）'],
])

/** advisory 观测规则注册表：只进观测清单，不判红、不阻塞退出。 */
const ADVISORY_RULES = new Map([
  ['G20', '端口文件落点（约定 model/ports.ts）'],
  ['G22a', '整域 available 布尔'],
  ['G22b', '端口轴混合'],
  ['G23', 'feature 路由耦合'],
  ['G24', '写操作含蓄返回'],
  ['G24b', '非写动词读方法返回 null 联合'],
  ['G26', 'IO 名册补全观测'],
  ['G27', '主题态直读观测'],
  ['G40a', 'shared 内疑似端口轴 interface（命名未按端口约定）'],
  ['G41a', '待裁定分层：显式登记的待裁定层（归属未裁决）'],
  ['G42', '生成镜像 eol 覆盖：根 .gitattributes 是否漏配生成镜像'],
  ['G45', '管理员列表注册表：filters / defaultPageSize(20/50/100) 声明须由 config-list 消费（框架面落地中，声明驱动、不绑定实现）'],
  ['G46', '管理员配置表单：clean 时保存禁用、凭证字段不计 dirty、dirty 离开拦截（行为态；gated 宽松观测，单测覆盖）'],
  ['G48', '生产文件超 800 行观测：web/src 手写生产文件 + 仓库脚本（生成物 / 测试 / spec 文件除外），只报告不判红'],
  ['G49', 'AGENTS.md 体积 / 历史标记观测：超 20KB 字节、40 位提交哈希、「旧·病灶」残留只报告不判红'],
  ['G50', '契约形状观测：adapter 本地重复错误分类（classify/readErrorBody）；wire 契约须来自生成物 generated/contracts.ts（生成物缺 Code generated 标记、手写 contracts.ts 同名重复类型 / 未转发生成物）；装配层手写 Admin*View 字段清单（应从端口签名/生成物派生，X13 暂 observe），只观测不判红'],
])
// A3-03 裁定（2026-12-26，见 docs/design/gen2/pending-dispatch-2026-12-26.md §5 A3-03）：
// - G45 / G46 维持 advisory，不升硬判：二者的行为态纪律由 config-list / config-form 窄测覆盖，
//   文本级静态判定只适合宽松观测（误报代价高，守卫水位已偏高）。
// - G26b「未消费能力包字段」不立：全仓实测命中 0，字段消费由各能力包窄测与 G50 /
//   contract-shape-advisory 覆盖；不新增规则 id，删除该待办口径。

if (process.argv.includes('--list-rules')) {
  console.log(
    JSON.stringify({
      hard: [...HARD_RULES].map(([id, title]) => ({ id, title })),
      advisory: [...ADVISORY_RULES].map(([id, title]) => ({ id, title })),
    }),
  )
  process.exit(0)
}

const violations = []
const warnings = []
/** advisory 观测项：不进 violations、不导致非零退出，只打印 `[guard:observe]` 清单。 */
const observations = []
/** G16 规模统计（纯报告项：始终打印 top-10，>400 行点名解释）。 */
const fileSizes = []

/** G48 行数观测线：手写生产文件超过即观测（advisory，不判红）；生成物 / 测试文件除外。阈值只在这一处声明。 */
const SIZE_OBSERVE_LINES = 800
/** G49 AGENTS.md 体积观测线：20KB（20*1024 字节）。阈值只在这一处声明。 */
const AGENTS_MD_SIZE_LIMIT = 20 * 1024
/** 40 位十六进制提交哈希（G49 历史标记观测）。 */
const AGENTS_MD_HASH_RE = /[0-9a-fA-F]{40}/
/** AGENTS.md 里禁止残留的历史病灶标记字样（G49）。 */
const AGENTS_MD_LEGACY_MARK = '旧·病灶'
/** 仓库脚本扩展名（G48 脚本桶）。 */
const SCRIPT_EXTENSIONS = new Set(['.mjs', '.js', '.ts', '.sh', '.py'])

/** G48 体积扫描排除：测试 / spec 夹具与生成物镜像（generated/**）。 */
const sizeScanExcluded = (rel) =>
  /\.(test|spec)\.(ts|tsx|mjs|js)$/.test(rel) || /(?:^|\/)generated\//.test(rel)
/** 未在规则注册表登记的规则 id：收尾时报出来，避免规则清单与实现漂移。 */
const unregisteredRuleIds = new Set()
const report = (file, line, rule, message) => {
  if (!HARD_RULES.has(rule)) unregisteredRuleIds.add(rule)
  violations.push({ file: relative(webRoot, file).split(sep).join('/'), line, rule, message })
}
const observe = (file, line, rule, message) => {
  if (!ADVISORY_RULES.has(rule)) unregisteredRuleIds.add(rule)
  observations.push({ file: relative(webRoot, file).split(sep).join('/'), line, rule, message })
}

/**
 * G16 单一职责的机械判据（AGENTS.md §7.10）。
 *
 * 老项目的病根不是"写得长"：`pages/canvas/project.tsx`（3971 行 / 228KB）同时住着
 * 页面装配、Provider 编排、左面板/短剧侧栏条件、编辑器外壳、视口、节点渲染、手势快捷键、取数同步。
 * 所以这里拦"职能混用"这种看得见的对，行数只当体温计（只报告，不判红）。
 */

/**
 * 声明里的全部扁平字段 key（唯一真源：后端生成物，与 i18n 校验、面板派生共用）。
 * 从 `webRoot` 读而非 `scanRoot`——夹具扫描也要用同一份真源。
 */
const DECLARED_FIELD_KEYS = (() => {
  const artifact = join(webRoot, 'src', 'features', 'canvas', 'model', 'generated', 'node-declarations.json')
  if (!existsSync(artifact)) return new Set()
  const doc = JSON.parse(readFileSync(artifact, 'utf8'))
  const keys = new Set()
  for (const type of doc.types ?? []) {
    for (const field of type.fields ?? []) keys.add(field.key)
  }
  return keys
})()

/** 声明里的全部节点类型（唯一真源：后端生成物）。 */
const DECLARED_NODE_TYPES = (() => {
  const artifact = join(webRoot, 'src', 'features', 'canvas', 'model', 'generated', 'node-declarations.json')
  if (!existsSync(artifact)) return new Set()
  const doc = JSON.parse(readFileSync(artifact, 'utf8'))
  return new Set((doc.types ?? []).map((type) => type.type).filter((type) => typeof type === 'string'))
})()

/**
 * 跨端数值清单生成物登记（唯一真源；**位置事实登记**，不是键值清单）。
 *
 * 这里只登记「哪些后端生成物是跨端数值清单」——**不登记任何键名 / 数值**：
 * 键名在运行时从生成物现场读出（见 CROSS_END_LIMIT_KEYS），守卫里不留第二份清单。
 * 新增生成镜像只改这一处。
 *
 * 形态：生成物是「键名 → 数值」的扁平 JSON 对象（顶层键即键名，值为数值）。
 */
const CROSS_END_LIMIT_ARTIFACTS = [
  { path: 'src/features/drama/model/generated/drama-limits.json', label: 'drama 限额表' },
]

/**
 * 生成物派生出的「键名 → 生成物登记项」（从 webRoot 读，不用 scanRoot：
 * 夹具扫描也要用同一份真源）。
 */
const CROSS_END_LIMIT_KEYS = (() => {
  const keys = new Map()
  for (const entry of CROSS_END_LIMIT_ARTIFACTS) {
    const artifact = join(webRoot, entry.path)
    if (!existsSync(artifact)) continue
    const doc = JSON.parse(readFileSync(artifact, 'utf8'))
    for (const [key, value] of Object.entries(doc)) {
      if (typeof value !== 'number') continue
      if (!keys.has(key)) keys.set(key, entry)
    }
  }
  return keys
})()

/**
 * 对象属性赋值形态：`<属性名> : <数字字面量>`。
 * 属性名必须是标识符（不加引号），且紧跟 `{` 或 `,`（即对象字面量里的属性位）：
 *  - 属性读取 `limits.maxConcurrency` 没有冒号 → 不匹配；
 *  - 解构 `const { maxConcurrency } = limits` 没有冒号 → 不匹配；
 *  - 字符串里出现的键名 → 字符串内容已在 codeView 里抹平 → 不匹配。
 * 结尾负向断言：数字后面不能再跟标识符字符（`16n` / `16px` 不算数字字面量赋值）。
 */
const LIMIT_ASSIGN_RE =
  /(?<=[{,])\s*([A-Za-z_$][\w$]*)\s*:\s*(-?(?:0[xX][0-9a-fA-F][0-9a-fA-F_]*|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d[\d_]*)?))(?![A-Za-z0-9_$])/g

/**
 * 代码视图：把注释与字符串**内容**抹成等长空格（保留引号与偏移）。
 * 用途：区分「代码里的属性赋值」与「字符串里出现的键名」。
 * 未闭合的引号（JSX 文本里的撇号等）不当字符串处理，避免误吞整段代码。
 */
function codeView(source) {
  const out = new Array(source.length)
  let i = 0
  while (i < source.length) {
    const ch = source[i]
    if (ch === '/' && source[i + 1] === '/') {
      while (i < source.length && source[i] !== '\n') {
        out[i] = ' '
        i += 1
      }
      continue
    }
    if (ch === '/' && source[i + 1] === '*') {
      const end = source.indexOf('*/', i + 2)
      const stop = end === -1 ? source.length : end + 2
      while (i < stop) {
        out[i] = source[i] === '\n' ? '\n' : ' '
        i += 1
      }
      continue
    }
    if (ch === "'" || ch === '"' || ch === '`') {
      const quote = ch
      let j = i + 1
      let closed = false
      while (j < source.length) {
        const c = source[j]
        if (c === '\\') {
          j += 2
          continue
        }
        if (c === quote) {
          closed = true
          j += 1
          break
        }
        j += 1
      }
      if (!closed) {
        out[i] = ch
        i += 1
        continue
      }
      out[i] = quote
      for (let k = i + 1; k < j - 1; k += 1) out[k] = source[k] === '\n' ? '\n' : ' '
      if (j - 1 > i) out[j - 1] = quote
      i = j
      continue
    }
    out[i] = ch
    i += 1
  }
  return out.join('')
}

/**
 * 跨端数值清单：找「生成物派生键名 → 字面量数值」的对象属性赋值（= 手写了第二份清单）。
 *
 * 性质判据（不是数量判据）：**属性名 → 字面量数值**这一种赋值形态。
 * 不算违规：属性读取（`limits.maxConcurrency`）、解构 / 函数调用 / 模板串里的键名、
 * 字符串里出现的键名。
 *
 * 键名集合来自生成物（现场读出），守卫里不写死任何键名 / 数值。
 */
function findHandwrittenLimitAssignments(source, keys) {
  if (keys.size === 0) return null
  const view = codeView(source)
  for (const match of view.matchAll(LIMIT_ASSIGN_RE)) {
    const key = match[1]
    if (!keys.has(key)) continue
    return { key, index: match.index + match[0].indexOf(key) }
  }
  return null
}

/**
 * 找"按节点类型字面量分派"的行：`node.type === 'video'` / `'text' !== type` 等。
 * 与字段名分派同族判据：类型行为必须从生成物/注册表派生，不许前端二次判断类型。
 */
function findDeclaredTypeComparison(code, types) {
  if (types.size === 0) return -1
  const lines = code.split(/\r?\n/)
  const forward = /(?:^|[^\w.])(?:[A-Za-z_$][\w$]*\.)*type\s*(?:===|!==|==|!=)\s*(['"])([A-Za-z_$][\w$]*)\1/
  const backward = /(['"])([A-Za-z_$][\w$]*)\1\s*(?:===|!==|==|!=)\s*(?:[A-Za-z_$][\w$]*\.)*type\b/
  for (let index = 0; index < lines.length; index += 1) {
    const hit = forward.exec(lines[index]) ?? backward.exec(lines[index])
    if (!hit) continue
    if (types.has(hit[2])) return index
  }
  return -1
}

/**
 * 手写槽位接受关系表（第二份清单）：
 * 命名为 acceptKinds / acceptsSlotKinds 等表，或 model/ui 里出现字面量槽位 Kind 的数组/映射表。
 * 接受关系只能从声明生成物派生（slotDeclarationFor / acceptsSlotKind）。
 */
function findHandwrittenSlotAccept(code) {
  const lines = code.split(/\r?\n/)
  const named = /\b(?:acceptKinds|acceptsSlotKinds|ACCEPT_KINDS|ACCEPTED_SLOT_KINDS|acceptedSlotKinds|SLOT_ACCEPT_TABLE)\b/
  const kindList = /\[\s*['"](?:media\.image|media\.video|media\.audio|character|text)['"]\s*,\s*['"](?:media\.image|media\.video|media\.audio|character|text)['"]/
  const kindMap = /\{\s*['"]?(?:text|draw|image|video|audio|frame|submap)['"]?\s*:\s*\[/
  for (let index = 0; index < lines.length; index += 1) {
    if (named.test(lines[index]) || kindList.test(lines[index]) || kindMap.test(lines[index])) return index
  }
  return -1
}

/**
 * 找"按声明字段名分派"的行：`key === 'prompt'` / `field.key !== 'x'` / 反向写法。
 *
 * 只认左侧以 `key` 结尾的标识符：`domain === 'content'` 这类**域**判断不算
 * （域是声明的组，不是字段名）；且字面量必须真的是声明里的字段 key，避免误报普通字符串比较。
 * 命中的是行号（0 基），返回 -1 表示干净。
 */
function findDeclaredKeyComparison(code, keys) {
  if (keys.size === 0) return -1
  const lines = code.split(/\r?\n/)
  const forward = /(?:^|[^\w.])(?:[A-Za-z_$][\w$]*\.)*key\s*(?:===|!==|==|!=)\s*(['"])([A-Za-z_$][\w$]*)\1/
  const backward = /(['"])([A-Za-z_$][\w$]*)\1\s*(?:===|!==|==|!=)\s*(?:[A-Za-z_$][\w$]*\.)*key\b/
  for (let index = 0; index < lines.length; index += 1) {
    const hit = forward.exec(lines[index]) ?? backward.exec(lines[index])
    if (!hit) continue
    if (keys.has(hit[2])) return index
  }
  return -1
}

/**
 * 该文件是否渲染 JSX。
 * 只有 `.tsx` + 真实元素语法才算——泛型 `<T>(` 与比较 `a < b` 不是 JSX，
 * 否则 `services/**` 会被类型参数误判成视图。
 */
const JSX_RE = /<\/[A-Za-z][\w.:-]*>|<[A-Za-z][\w.:-]*\s[^<>]*\/?>|<>|<\/>|\bcreateElement\s*\(/
const rendersJsx = (rel, code) => rel.endsWith('.tsx') && JSX_RE.test(code)
/** JSX 不该自己干的四类职能：IO / 全局监听 / 状态仓创建 / 契约校验 / 文案表。 */
const JSX_FORBIDDEN = [
  {
    label: 'JSX + IO',
    patterns: [
      [/\bfetch\s*\(/, 'fetch('],
      [/\blocalforage\s*[.(]/, 'localforage'],
      [/\b(?:window\.)?localStorage\b/, 'localStorage'],
      [/\b(?:window\.)?sessionStorage\b/, 'sessionStorage'],
      [/\bnew\s+(?:Image|Audio|MediaRecorder|WebSocket|EventSource)\b/, '媒体/网络对象'],
      [/\bURL\.createObjectURL\b/, 'URL.createObjectURL'],
    ],
    hint: '取数/持久化搬到 hooks 或 services，视图只收结果',
  },
  {
    label: 'JSX + 全局事件监听',
    patterns: [
      [
        /\baddEventListener\s*\(\s*(['"`])(?:keydown|keyup|keypress|pointerdown|pointermove|pointerup|pointercancel|mousedown|mousemove|mouseup|wheel|scroll|resize|touchstart|touchmove|touchend)\1/,
        'window/document 级监听',
      ],
      [/\bResizeObserver\b/, 'ResizeObserver'],
      [/\bIntersectionObserver\b/, 'IntersectionObserver'],
    ],
    hint: '交互规则搬到 hooks/，视图不自己装卸载监听',
  },
  {
    label: 'JSX + 状态仓创建',
    patterns: [
      [/\bcreate(?:Store)?\s*(?:<[^>]*>)?\s*\(/, 'zustand create('],
      [/\bcreateStore\s*\(/, 'createStore('],
    ],
    hint: '真源搬到 model/，视图只 subscribe',
  },
  {
    label: 'JSX + 契约校验',
    patterns: [
      [/\bz\.(?:object|string|number|boolean|array|enum|union|record|tuple|literal)\s*\(/, 'zod schema'],
    ],
    hint: '校验归 services/api 或 model，视图不解释线格式',
  },
  {
    label: 'JSX + 文案表',
    patterns: [[/(['"])zh-CN\1\s*:/, '成组 locale 字面量']],
    require: [/(['"])en-US\1\s*:/],
    hint: '文案搬进 messages/<locale>.ts，视图只调 t()',
  },
]
/** `ui/` 不得 import 兄弟 model 的写函数（读投影 selector 可以）。 */
const MODEL_WRITE_FN = /^(?:set|add|remove|delete|clear|reset|push|update|apply|commit|discard|hydrate|save|toggle|dismiss|move|create|insert|undo|redo|patch)[A-Z]\w*$/
/** G16 层归属：一个文件只属于一层。 */
const LAYER_OF = [
  [/^features\/[^/]+\/(ui|hooks|model|api|messages)\//, 1],
  [/^features\/[^/]+\/index\.ts$/, () => 'index'],
  [/^app\/messages\//, () => 'messages'],
  [/^app\/auth-scene\/messages\//, () => 'messages'],
]
const layerOf = (rel) => {
  for (const [pattern, layer] of LAYER_OF) {
    const match = rel.match(pattern)
    if (match) return typeof layer === 'function' ? layer() : match[layer]
  }
  return null
}
/** 页面装配文件：只做路由 / Provider / 布局槽位，不夹带业务规则。 */
const isPageAssembly = (rel) =>
  /^app\/pages\//.test(rel) || /\/ui\/[^/]*page[^/]*\.tsx$/.test(rel)
const countOf = (text, pattern) => (text.match(pattern) ?? []).length

function walk(dir) {
  const out = []
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    const stat = statSync(full)
    if (stat.isDirectory()) {
      if (name === 'node_modules' || name === 'dist') continue
      out.push(...walk(full))
    } else if (/\.(ts|tsx)$/.test(name)) {
      out.push(full)
    }
  }
  return out
}

/** 去掉注释但保留行号。 */
function stripComments(source) {
  let result = ''
  let i = 0
  let state = 'code'
  while (i < source.length) {
    const ch = source[i]
    const next = source[i + 1]
    if (state === 'code') {
      if (ch === '/' && next === '/') {
        state = 'line'
        result += '  '
        i += 2
        continue
      }
      if (ch === '/' && next === '*') {
        state = 'block'
        result += '  '
        i += 2
        continue
      }
      result += ch
      i += 1
      continue
    }
    if (state === 'line') {
      if (ch === '\n') {
        state = 'code'
        result += ch
      } else result += ' '
      i += 1
      continue
    }
    // block
    if (ch === '*' && next === '/') {
      state = 'code'
      result += '  '
      i += 2
      continue
    }
    result += ch === '\n' ? '\n' : ' '
    i += 1
  }
  return result
}

/** 去掉字符串/模板字面量内容（保留占位引号），避免把字面量里的 `.x =` 当写操作。 */
function stripLiterals(source) {
  return source
    .replace(/'(?:\\.|[^'\\])*'/g, "''")
    .replace(/"(?:\\.|[^"\\])*"/g, '""')
    .replace(/`(?:\\.|[^`\\])*`/g, '``')
}

/** 从 `openIndex` 处的开括号起按配对找闭合位置；找不到返回 -1。 */
function matchPair(code, openIndex, open = '{', close = '}') {
  let depth = 0
  for (let i = openIndex; i < code.length; i += 1) {
    if (code[i] === open) depth += 1
    else if (code[i] === close) {
      depth -= 1
      if (depth === 0) return i
    }
  }
  return -1
}

/** 取 model 文件里导出符号 `name` 的函数体文本（function 声明 / const 箭头）；找不到返回 null。 */
function extractExportBody(code, name) {
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const fn = new RegExp(`export\\s+(?:async\\s+)?function\\s+${escaped}\\b`)
  const fnMatch = fn.exec(code)
  if (fnMatch) {
    // 跳过参数列表（其中可能有 `{ x: number }` 这样的类型字面量），再取函数体大括号。
    const openParen = code.indexOf('(', fnMatch.index)
    if (openParen === -1) return null
    const closeParen = matchPair(code, openParen, '(', ')')
    if (closeParen === -1) return null
    const open = code.indexOf('{', closeParen)
    if (open === -1) return null
    const end = matchPair(code, open)
    return end === -1 ? null : code.slice(open, end + 1)
  }
  const arrow = new RegExp(`export\\s+const\\s+${escaped}\\s*(?::[^=]+)?=`).exec(code)
  if (arrow) {
    const rest = code.slice(arrow.index + arrow[0].length)
    const nextExport = rest.search(/\nexport\s/)
    return nextExport === -1 ? rest : rest.slice(0, nextExport)
  }
  return null
}

/**
 * G16 模型写函数判定（按行为，不按函数名前缀）：
 * 在兄弟 model 文件里找到导出符号的函数体，看它是否写状态——成员赋值（`tracker.consecutive = 0`）
 * 或调用 `set(` / `setState(`。纯 `create*` 工厂、`select*` 读投影与构造新数组的 `.push(` 不判写。
 * 返回 true（写）/ false（纯函数/读投影）/ null（文件或符号解析不到，退回写动词前缀兜底）。
 */
function modelExportMutates(scanRoot, fromFile, spec, name) {
  let target
  if (spec.startsWith('@/')) target = join(scanRoot, spec.slice(2))
  else if (spec.startsWith('.')) target = resolve(dirname(fromFile), spec)
  else return null
  let source = null
  for (const candidate of [target + '.ts', target + '.tsx', join(target, 'index.ts'), join(target, 'index.tsx')]) {
    if (existsSync(candidate) && statSync(candidate).isFile()) {
      source = readFileSync(candidate, 'utf8')
      break
    }
  }
  if (source === null) return null
  const body = extractExportBody(stripLiterals(stripComments(source)), name)
  if (body === null) return null
  return (
    /\.\w+\s*=[^=]/.test(body) ||
    /(?:^|[^\w.])(?:set|setState)\s*\(/.test(body)
  )
}

function loadMessageKeys() {
  if (!existsSync(registryFile)) return null
  const source = readFileSync(registryFile, 'utf8')
  const block = source.split('export const MESSAGE_KEYS = [')[1]
  if (!block) return null
  const end = block.indexOf('] as const')
  const body = end === -1 ? block : block.slice(0, end)
  return new Set([...body.matchAll(/'([^']+)'/g)].map((match) => match[1]))
}

const messageKeys = loadMessageKeys()
const files = existsSync(scanRoot) ? walk(scanRoot) : []

/** 设计系统：token 声明表（G11 审计后的并集）+ G15 引用校验 + G34–G36 可见性调色板。 */
let declaredTokens = new Set()
let visibilityPalette = null
if (existsSync(stylesFile)) {
  const stylesSource = readFileSync(stylesFile, 'utf8')
  const audit = auditStyles(stylesSource)
  for (const problem of audit.problems) report(stylesFile, 0, 'G11', problem.replace(/^G11\s+/, ''))
  declaredTokens = audit.declared
  for (const name of RUNTIME_STYLE_VARS) declaredTokens.add(name)
  visibilityPalette = buildVisibilityPalette(stylesSource)
  // G38 色彩级联：未分层的基础元素 color/background 规则会压过 Tailwind 工具类，导致按钮前景色变继承色。
  for (const problem of checkBaseCascade(stylesSource)) {
    report(stylesFile, problem.line, problem.rule, problem.message)
  }
} else {
  report(stylesFile, 0, 'G11', 'styles.css 不存在：设计系统 token 唯一真源缺失')
}

/* ---------- G39 / G40：跨 feature 深引用与 shared 端口轴 ---------- */

/** G39：feature 深路径别名形态（静态 import 与动态 import 同口径）。 */
const FEATURE_DEEP_ALIAS_RE = /^@\/features\/([^/]+)\/(.+)$/
/** G39：动态 import 形态（静态 import 由 IMPORT_RE 覆盖；动态形态 IMPORT_RE 解析不到）。 */
const DYNAMIC_IMPORT_RE = /\bimport\s*\(\s*(['"`])([^'"`]+)\1\s*\)/g

/**
 * G39：相对 spec 解析后是否落到 feature 内部的深路径。
 *
 * §7.3「禁止深层路径」是无条件口径：深路径 import 本身就是问题，与是否跨 feature 无关。
 * 因此相对形态的判定放宽到「任何层深进 feature 内部」：`app/`、`shared/`、`services/`、
 * `lib/`、`i18n/`、`foundation/`、`capabilities/` 里深进 `features/<y>/<sub>/` 同样命中。
 *
 * 放行：
 * - `features/<y>` 与 `features/<y>/index`（门面出口）；
 * - 同 feature 内部引用（`features/<x>/...` → `features/<x>/...`）：域内相对引用是既有惯例，不改成新报错；
 * - 导入方在 `i18n/generated/**`（声明生成链的既定出口，与别名形态同一白名单，未扩大）。
 */
function deepFeatureTarget(file, spec, ownFeature) {
  if (!spec.startsWith('.')) return null
  const resolved = resolve(dirname(file), spec)
  const relRes = relative(scanRoot, resolved).split(sep).join('/').replace(/\/index(\.[a-z]+)?$/, '')
  const hit = relRes.match(/^features\/([^/]+)(?:\/(.+))?$/)
  if (!hit) return null
  const feature = hit[1]
  const sub = hit[2]
  if (!sub) return null
  if (ownFeature && feature === ownFeature) return null
  return { feature, sub }
}

/** G40：interface 成员起始形态（用于在顶层换行处切分成员）。 */
const MEMBER_START_RE = /^\s*(?:readonly\s+)?(?:[A-Za-z_$][\w$]*\s*\??\s*[:(]|\[)/
/** G40：方法型成员（`name(...)` 或匿名调用签名）。 */
const METHOD_MEMBER_RE = /^(?:readonly\s+)?(?:[A-Za-z_$][\w$]*\s*\??\s*)?(?:<[^<>]*>\s*)?\(/
/** G40：数据型成员（`name: Type` / `name?: Type`）。 */
const PROPERTY_MEMBER_RE = /^(?:readonly\s+)?[A-Za-z_$][\w$]*\s*\??\s*:/

/**
 * G40：把 interface 体切成成员块。
 * 顶层 `;` 或「顶层换行且下一行以成员声明开头」都是成员边界；括号 / 方括号 / 花括号内的换行不算。
 */
function splitInterfaceMembers(body) {
  const members = []
  let depth = 0
  let current = ''
  const lines = body.split(/\r?\n/)
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    if (index > 0) {
      if (depth === 0 && current.trim() !== '' && MEMBER_START_RE.test(line)) {
        members.push(current)
        current = ''
      }
      current += '\n'
    }
    for (const ch of line) {
      if (ch === '(' || ch === '[' || ch === '{') depth += 1
      else if (ch === ')' || ch === ']' || ch === '}') depth -= 1
      if (ch === ';' && depth === 0) {
        members.push(current)
        current = ''
        continue
      }
      current += ch
    }
  }
  if (current.trim() !== '') members.push(current)
  return members.map((member) => member.trim()).filter((member) => member !== '')
}

/** G40：成员是否全是函数型成员（零数据属性）。 */
function isMethodOnlyInterface(body) {
  const members = splitInterfaceMembers(body)
  if (members.length === 0) return false
  return members.every((member) => METHOD_MEMBER_RE.test(member) && !/^new\s/.test(member))
}

/** G40：成员是否全是「同文件端口 interface」的引用（端口轴聚合）。 */
function isPortAxisAggregation(body, portNames) {
  const members = splitInterfaceMembers(body)
  if (members.length === 0) return false
  return members.every((member) => {
    const hit = member.match(/^(?:readonly\s+)?([A-Za-z_$][\w$]*)\s*\??\s*:\s*([A-Za-z_$][\w$]*)\s*$/)
    return hit !== null && portNames.has(hit[2])
  })
}

/** G40：解析 interface 声明（含 extends 子句）。 */
function parseInterfaceDecls(code) {
  const out = []
  const re = /(?:export\s+)?interface\s+([A-Za-z_$][\w$]*)\s*(?:<[^<>]*>\s*)?(extends\s+[^{]+)?\{/g
  let match
  while ((match = re.exec(code))) {
    const open = code.indexOf('{', match.index)
    const close = matchPair(code, open)
    if (close === -1) continue
    out.push({
      name: match[1],
      extendsClause: (match[2] ?? '').trim() || null,
      body: code.slice(open + 1, close),
      startLine: lineOf(code, match.index),
    })
  }
  return out
}

/** G40：解析 `export type X = { ... }` 对象字面量别名。 */
function parseTypeAliasObjects(code) {
  const out = []
  const re = /export\s+type\s+([A-Za-z_$][\w$]*)\s*=\s*\{/g
  let match
  while ((match = re.exec(code))) {
    const open = code.indexOf('{', match.index)
    const close = matchPair(code, open)
    if (close === -1) continue
    out.push({ name: match[1], body: code.slice(open + 1, close), startLine: lineOf(code, match.index) })
  }
  return out
}

/** G40：React 上下文类型不算端口轴。 */
function isReactContextType(code, name) {
  if (/Context(Value)?$/.test(name)) return true
  return new RegExp(`createContext\\s*<\\s*${name}\\b`).test(code)
}

/**
 * G40：找出 `shared/**` 里的端口轴声明。
 *
 * 端口形态（按性质判，不按数量）：成员全是函数型成员的 interface，或成员全是「同文件端口
 * interface」引用的端口轴聚合类型；命名 / 文件语义为 `*Port(s)` 结尾或落在 `ports.ts`；
 * `extends` 外部类型与 React 上下文不算端口轴。命名未按约定但形态是端口的，只作观测。
 */
function findPortAxisDeclarations(code, rel) {
  const decls = []
  const interfaces = parseInterfaceDecls(code)
  const portNames = new Set()
  for (const iface of interfaces) {
    if (iface.extendsClause) continue
    if (isMethodOnlyInterface(iface.body)) portNames.add(iface.name)
  }
  const inPortsFile = PORT_ANCHOR_PATH_RE.test(rel)
  const candidates = [
    ...interfaces.map((iface) => ({
      name: iface.name,
      body: iface.body,
      startLine: iface.startLine,
      extendsClause: iface.extendsClause,
    })),
    ...parseTypeAliasObjects(code).map((alias) => ({ ...alias, extendsClause: null })),
  ]
  for (const candidate of candidates) {
    if (candidate.extendsClause) continue
    if (isReactContextType(code, candidate.name)) continue
    const methodOnly = isMethodOnlyInterface(candidate.body)
    const aggregation = isPortAxisAggregation(candidate.body, portNames)
    if (!methodOnly && !aggregation) continue
    const namedPort = /Ports?$/.test(candidate.name)
    if (namedPort || inPortsFile) {
      decls.push({
        name: candidate.name,
        line: candidate.startLine,
        level: 'hard',
        kind: methodOnly ? '端口 interface' : '端口轴聚合类型',
      })
    } else {
      decls.push({
        name: candidate.name,
        line: candidate.startLine,
        level: 'advisory',
        kind: '疑似端口 interface（命名未按 *Port(s) 约定）',
      })
    }
  }
  return decls
}

const IMPORT_RE = /(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"]([^'"]+)['"]/g
const IO_PATTERNS = [
  [/\bfetch\s*\(/, 'fetch('],
  [/\bnew\s+EventSource\b/, 'EventSource'],
  [/\blocalStorage\b/, 'localStorage'],
  [/\bsessionStorage\b/, 'sessionStorage'],
  [/\blocalforage\b/, 'localforage'],
  [/\bcrypto\.randomUUID\b/, 'crypto.randomUUID'],
  [/\bindexedDB\b/, 'indexedDB'],
]

/**
 * G37 禁轮询：进度 / 状态变化一律消费 eventbus / SSE 订阅，不做定时拉取。
 * - `setInterval`（含 window. / globalThis.）全域生产代码禁止；
 * - `refetchInterval`（TanStack Query 轮询选项）禁止；
 * - 自递归 `setTimeout`（回调内再次调用所在函数）即 setTimeout 轮询变体，禁止。
 * 测试文件跳过；roster 只收纯本地 UI 时钟，必须写明"为什么不是轮询"。
 */
const POLLING_TIMER_ROSTER = new Map([
  ['app/auth-scene/hooks/use-verification-countdown.ts', '验证码倒计时：纯本地 UI 时钟，无任何 IO 与状态拉取'],
])
const SET_INTERVAL_RE = /\b(?:window\.|globalThis\.)?setInterval\s*\(/
const REFETCH_INTERVAL_RE = /\brefetchInterval(?:InBackground)?\s*:/
const POLLING_MESSAGE =
  '轮询定时器：任务/进度变化消费 eventbus / SSE 订阅，不要定时拉取（纯本地 UI 时钟须登记 POLLING_TIMER_ROSTER 并注明理由）'

/**
 * G37：找自递归 `setTimeout`（function 声明 / 具名函数表达式 / const 箭头函数体内，
 * setTimeout 回调参数区间再次调用所在函数）。返回命中行号（1 基），-1 干净。
 */
function findRecursiveSetTimeout(code) {
  const decls = []
  const pushDecl = (name, bodyStart) => {
    const brace = code.indexOf('{', bodyStart)
    if (brace === -1) return
    const end = matchPair(code, brace)
    if (end === -1) return
    decls.push({ name, start: brace, end })
  }
  const fnRe = /\bfunction\s+([A-Za-z_$][\w$]*)\s*\(/g
  let match
  while ((match = fnRe.exec(code))) {
    const openParen = match.index + match[0].length - 1
    const closeParen = matchPair(code, openParen, '(', ')')
    if (closeParen !== -1) pushDecl(match[1], closeParen)
  }
  const arrowRe =
    /\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\([^)]*\)\s*=>|[A-Za-z_$][\w$]*\s*=>)\s*\{/g
  while ((match = arrowRe.exec(code))) {
    pushDecl(match[1], match.index + match[0].length - 1)
  }
  for (const decl of decls) {
    const body = code.slice(decl.start, decl.end)
    const escaped = decl.name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    const selfRef = new RegExp(`\\b${escaped}\\b`)
    const timerRe = /\bsetTimeout\s*\(/g
    let timer
    while ((timer = timerRe.exec(body))) {
      const closeParen = matchPair(body, timer.index + timer[0].length - 1, '(', ')')
      if (closeParen === -1) continue
      const args = body.slice(timer.index + timer[0].length, closeParen)
      if (selfRef.test(args)) return code.slice(0, decl.start + timer.index).split('\n').length
    }
  }
  return -1
}

/** G12：色值字面量（`var(--token)` 不算，因为不含字面量）。 */
const COLOR_LITERAL = [
  [/#[0-9a-fA-F]{3,8}\b/, 'hex color'],
  [/\b(?:rgba?|hsla?|oklch|oklab|lch|lab)\s*\(/, 'color function'],
]
/** G13：Tailwind 调色板族（旁路配色）。 */
const PALETTE_CLASS =
  /\b(?:bg|text|border|ring|from|to|via|divide|outline|fill|stroke|shadow|decoration|accent|caret|placeholder)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-(?:50|[1-9]00|950)\b/
const PALETTE_MONO = /\b(?:bg|text|border|ring|fill|stroke)-(?:white|black)\b/
/**
 * W4 `no-hardcoded-type`：字号 / 行高只走 token。
 * - `text-[13px]` / `leading-[18px]`：任意值绕开 `--fs-*` / `--lh-*`；
 * - `style={{ fontSize: 14 }}`：绕开工具类直接写内联字号；
 * - `text-sm` / `text-lg` 等 Tailwind 默认字号：不是本项目 token 体系，会与 `--fs-*` 分叉。
 * 允许：`text-[length:var(--fs-label)]`、`text-body`、`text-label`、`text-caption` 等语义类。
 */
const HARDCODED_TYPE = [
  [/text-\[[^\]]*\d+(?:\.\d+)?px/, '任意值字号 text-[…px]'],
  [/leading-\[[^\]]*\d+(?:\.\d+)?px/, '任意值行高 leading-[…px]'],
  [/\bfontSize\s*:/, '内联 fontSize'],
  [/\btext-(?:xs|sm|base|lg|xl|2xl|3xl|4xl|5xl|6xl)\b/, 'Tailwind 默认字号类'],
]
/** G14：主题状态唯一实现（键归 storage，matchMedia 归 runtime，`data-theme` 谁都不许）。 */
const THEME_OWNERSHIP = [
  [/bashcanvas:theme/, 'theme storage key', 'app/providers/theme-storage.ts'],
  [/data-theme/, 'data-theme attribute', ''],
  [/prefers-color-scheme/, 'prefers-color-scheme', 'app/providers/theme-runtime.ts'],
  [/\bmatchMedia\b/, 'matchMedia', 'app/providers/theme-runtime.ts'],
]
/** G16：`ui/` 里出现兄弟 model 写函数的直接 import 即红。 */
const NAMED_IMPORT_RE = /import\s+(?:type\s+)?\{([^}]*)\}\s+from\s+['"]([^'"]+)['"]/g
const MODEL_LAYER_SPEC = /^(?:\.\.?\/model\/|@\/features\/[^/]+\/model\/)/
/**
 * G16 职能混用判据（AGENTS.md §2.1：按性质判，不按数字判）。
 * - `api/` 与页面装配层只经 alias 深路径认识业务 model；门面 `@/features/<x>` 与本 feature
 *   内部相对 `../model/` 适配（http-transport 的 wire↔model 翻译）是线格式适配，不算业务规则。
 * - 整体 `import type` / 全 type 具名列表放行；只有"值"绑定才算依赖了业务规则。
 */
const FEATURE_DEEP_SPEC = /^@\/features\/[^/]+\//
const MODEL_ALIAS_SPEC = /^@\/features\/[^/]+\/model\//
/** 值 import 语句：整体 `import type` 不匹配；组 1 = 子句，组 2 = 来源 spec。 */
const VALUE_IMPORT_RE = /import\s+(?!type\b)([\s\S]*?)\s+from\s+['"]([^'"]+)['"]/g
/** 子句剥掉 `type X` 后是否仍有值绑定（全 type 具名列表视为 type-only）。 */
const hasValueBinding = (clause) => /[A-Za-z_$][\w$]*/.test(clause.replace(/\btype\s+[A-Za-z_$][\w$]*/g, ''))
/** 取数 hook 名：只用于"多来源模块"观测警告，不作硬门。 */
const DATA_HOOK_RE = /\buse(?:Query|Mutation|InfiniteQuery|SuspenseQuery)\b/

/* ---------- §7.12 补口：G19–G27 ---------- */

/**
 * 端口声明位置（性质事实，不枚举固定文件清单）：
 * 该文件是否落在「某 feature 域的端口声明区」——
 *   · 单文件形态：`features/<x>/<层>/<单文件形态名>.ts`（约定落点；api/ports.ts 由 G20 观测、
 *     G21 同样纯洁）；
 *   · 一轴一文件形态：`features/<x>/<层>/<目录形态名>/<轴>.ts`（子目录拆分是合法形态，扫描范围
 *     必须覆盖它，否则「把端口声明挪进子目录」就成了一条绕过端口类规则的免检通道）。
 * 只有 feature 域成立：capability / foundation 的端口是另一族合同，不在本组规则覆盖面内。
 *
 * 两种形态的名字在下面**一处登记**（`PORT_AREA_NAMES`）：扫描范围、锚点语义、G20 文案全部从它
 * 派生。某个域把端口声明拆成一轴一文件时只改这一处登记——不按域的具体路径硬编码，也不在代码里
 * 散落第二份正则。
 */
const PORT_AREA_NAMES = {
  /** 单文件形态的文件名（约定落点；聚合文件 `model/ports.ts` 的文件名沿用，不在本批改动范围）。 */
  singleFile: ['ports'],
  /** 一轴一文件目录形态的目录名（目录 = 能力轴声明面：一个文件一条能力轴）。 */
  dir: ['axes'],
}

/** 登记名进正则前的转义（登记名按普通标识符登记，这层只兜底特殊字符）。 */
const escapeRegExp = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** 单文件形态的路径片段（`features/<域>/<层>/<名>.ts`）。 */
const PORT_AREA_FILE_ALT = PORT_AREA_NAMES.singleFile
  .map((name) => escapeRegExp(name) + '\\.(?:ts|tsx)')
  .join('|')
/** 目录形态的路径片段（`features/<域>/<层>/<名>/<轴>.ts`）。 */
const PORT_AREA_DIR_ALT = PORT_AREA_NAMES.dir
  .map((name) => escapeRegExp(name) + '/.*\\.(?:ts|tsx)')
  .join('|')
/** 端口声明区位置事实：域根下的端口声明区（捕获层名供 G20 用）。 */
const PORT_AREA_RE = new RegExp(
  '^features/[^/]+/([^/]+)/(?:' + PORT_AREA_FILE_ALT + '|' + PORT_AREA_DIR_ALT + ')$',
)
/** 端口约定锚点：文件名本身就是登记的单文件形态名（约定落点自证「这里放端口声明」）。 */
const PORT_ANCHOR_FILE_RE = new RegExp(
  '(?:^|/)(?:' + PORT_AREA_NAMES.singleFile.map(escapeRegExp).join('|') + ')\\.(?:ts|tsx)$',
)
/**
 * 端口声明区的锚点语义（命名 / 文件语义）：文件名是登记的单文件形态名，或落在登记的目录形态名下。
 * G40 判定「端口轴是否声明在端口文件」用这一口径：单文件形态与目录形态同义。
 */
const PORT_ANCHOR_PATH_RE = new RegExp(
  '(?:^|/)(?:' +
    PORT_AREA_NAMES.dir.map((name) => escapeRegExp(name) + '/').join('|') +
    '|' +
    PORT_AREA_NAMES.singleFile.map((name) => escapeRegExp(name) + '\\.[tj]sx?$').join('|') +
    ')',
)
/** G20 文案用的约定落点（从登记派生，避免文案与登记漂移）。 */
const PORT_AREA_HOME_HINT = [
  ...PORT_AREA_NAMES.singleFile.map((name) => `model/${name}.ts`),
  ...PORT_AREA_NAMES.dir.map((name) => `model/${name}/<轴>.ts`),
].join(' 或 ')

/**
 * 端口声明形态（内容事实）：文件是否声明了端口契约——
 *   · 方法型 interface（成员里带方法 = 一条端口轴）；
 *   · 端口轴聚合体（成员引用形态或 extends 形态，基类型全是端口契约）。
 * 纯值类型 / DTO 聚合等非端口性质的辅助文件两者都不满足 → 不按端口声明处理，
 * 端口类规则（G21 / G22a / G22b / G24 / G24b）不对它们下判定。
 */
function declaresPortContract(code) {
  const interfaces = parseInterfaceDecls(code)
  const declaredPortNames = new Set()
  for (const iface of interfaces) {
    if (hasMethodMember(iface.body)) declaredPortNames.add(iface.name)
  }
  const importedPortNames = importedPortContractNames(code)
  if (declaredPortNames.size > 0) return true
  const portNames = new Set([...declaredPortNames, ...importedPortNames])
  for (const iface of interfaces) {
    if (isPortAxisAggregation(iface.body, portNames)) return true
    if (iface.extendsClause && extendsOnlyPortContracts(iface.extendsClause, portNames)) return true
  }
  return false
}

/** interface 成员里是否含方法（端口轴的形态事实：带方法的契约）。 */
function hasMethodMember(body) {
  return splitInterfaceMembers(body).some((member) => METHOD_MEMBER_RE.test(member) && !/^new\s/.test(member))
}

/** import 进来的 `*Port(s)` 契约类型名（端口轴聚合体的成员引用口径）。 */
function importedPortContractNames(code) {
  const names = new Set()
  for (const match of code.matchAll(NAMED_IMPORT_RE)) {
    for (const raw of match[1].split(',')) {
      const local = raw.replace(/^\s*type\s+/, '').split(/\s+as\s+/).pop()?.trim() ?? ''
      if (/Ports?$/.test(local)) names.add(local)
    }
  }
  return names
}

/** extends 子句里的基类型是否全是端口契约（端口轴聚合体的 extends 形态）。 */
function extendsOnlyPortContracts(extendsClause, portNames) {
  const names = extendsClause
    .split(',')
    .map((part) => part.replace(/<[^<>]*>/g, '').trim())
    .filter(Boolean)
  if (names.length === 0) return false
  return names.every((name) => portNames.has(name))
}

/**
 * 端口声明文件判定：位置事实 ∧（内容事实 ∨ 锚点事实）。
 * - 位置事实：落在某 feature 域的端口声明区（PORT_AREA_RE，位置形态由 PORT_AREA_NAMES 登记派生）；
 * - 内容事实：声明了端口契约（带方法的 interface 或端口轴聚合体）；
 * - 锚点事实：文件名就是登记的单文件形态名（`ports.ts`）——约定落点自证「这里放端口声明」，
 *   扫描范围不得因为文件被拆分 / 改写而收缩（否则端口类规则就留了免检通道）。
 */
function isPortDeclarationFile(rel, code) {
  if (!PORT_AREA_RE.test(rel)) return false
  if (PORT_ANCHOR_FILE_RE.test(rel)) return true
  return declaresPortContract(code)
}

/** G19：已知子层（落在 model 才放行）。 */
const KNOWN_LAYERS = ['model', 'hooks', 'ui', 'api', 'messages']

/** 解析门面 index.ts 的再导出表：symbol → 源文件相对 spec（G19 跨域值导入落点判定）。 */
function facadeExportMap(scanRoot, featureName) {
  const index = join(scanRoot, 'features', featureName, 'index.ts')
  const map = new Map()
  if (!existsSync(index)) return map
  const code = stripComments(readFileSync(index, 'utf8'))
  const re = /export\s+(?:type\s+)?\{([^}]*)\}\s+from\s+['"]([^'"]+)['"]/g
  for (const match of code.matchAll(re)) {
    for (const raw of match[1].split(',')) {
      const sym = raw.replace(/^\s*type\s+/, '').split(/\s+as\s+/)[0].trim()
      if (sym) map.set(sym, match[2])
    }
  }
  return map
}

/** 源 spec 落在哪个子层；不在已知层返回 null。 */
function layerOfSpec(spec) {
  const seg = spec.replace(/^\.\//, '').split('/')[0]
  return KNOWN_LAYERS.includes(seg) ? seg : null
}

/** G24 写动词前缀（按方法名语义，不按方法总数判；动词后接大写或结束才命中）。 */
const WRITE_VERB_RE =
  /^(submit|create|save|delete|update|rename|add|remove|toggle|install|set|retry|cancel|handoff|download|import|export|upload|patch|move|copy|apply|enable|disable|start|stop|open|select|pick)(?=[A-Z]|$)/i
/** G22b 跨轴动作词：导航 / 交接 / 他域生成 / 素材选择 / 下载，出现在端口方法上即提示评审轴归属。 */
const CROSS_AXIS_RE = /^(open[A-Z]|navigate|handoff|ensureEpisodeCanvas|useAsReference|makeVideo|download|pickRefs)/

/** G23 feature 路由耦合符号（import 规范另判 react-router(-dom)）。 */
const ROUTE_SYMBOL_PATTERNS = [
  [/\buseNavigate\b/, 'useNavigate'],
  [/\buseLocation\b/, 'useLocation'],
  [/\buseSearchParams\b/, 'useSearchParams'],
  [/\buseParams\b/, 'useParams'],
  [/\bwindow\.location\b/, 'window.location'],
  [/\bwindow\.history\b/, 'window.history'],
  [/\bhistory\.(?:push|replace)\b/, 'history.push/replace'],
]
/** G26 IO 名册补全观测（只观测，不判红；是否端口化待裁定）。 */
const IO_OBSERVE_PATTERNS = [
  [/\bnavigator\.clipboard\b/, 'navigator.clipboard'],
  [/\bURL\.createObjectURL\b/, 'URL.createObjectURL'],
  [/\bURL\.revokeObjectURL\b/, 'URL.revokeObjectURL'],
  [/\bdocument\.createElement\b/, 'document.createElement'],
  [/\bwindow\.innerWidth\b/, 'window.innerWidth'],
  [/\bwindow\.innerHeight\b/, 'window.innerHeight'],
  [/\bdevicePixelRatio\b/, 'devicePixelRatio'],
  [/\bgetComputedStyle\b/, 'getComputedStyle'],
  [/\bMutationObserver\b/, 'MutationObserver'],
  [/\bdocument\.visibilityState\b/, 'document.visibilityState'],
]
/** G27 主题态直读信号。 */
const THEME_READ_PATTERN = /\bclassList\.contains\(\s*['"](?:dark|light)['"]\s*\)/

/* ---------- §7.13 补口：G28–G33 ---------- */

/** G28：foundation 禁反向依赖的业务 / 装配 / 服务 / 共享前缀。 */
const FOUNDATION_FORBIDDEN_PREFIX = [
  /^@\/features\//,
  /^@\/capabilities\//,
  /^@\/app\//,
  /^@\/shared\//,
  /^@\/services\//,
]
/** G29：capabilities 禁引入的业务 / 装配 / 服务 / 共享前缀。 */
const CAPABILITY_FORBIDDEN_PREFIX = [
  /^@\/features\//,
  /^@\/app\//,
  /^@\/services\//,
  /^@\/shared\//,
]
/**
 * G32 浏览器 / 设备 API 落点显式 roster（相对 scanRoot）。
 * 前两条是通用底座适配器；后三条是 canvas 单域私有观测 / 既有直连债务例外（FE712-11 / FE713-05），
 * 由 canvas owner 批次清理后从名册删除，守卫即自动更严。条目之外的生产文件命中设备 API 即红。
 */
const DEVICE_API_ROSTER = new Set([
  'foundation/device/browser-device.ts',
  'foundation/storage/browser-storage.ts',
  'features/canvas/hooks/use-theme-signature.ts',
  'features/canvas/ui/canvas-mini-map.tsx',
  'features/canvas/hooks/use-canvas-clipboard.ts',
])
/** G32：浏览器 / 设备原语符号（端口声明 / 纯类型 / 合同文件不得出现；未登记落点即红）。 */
const DEVICE_API_PATTERNS = [
  [/\bnavigator\.clipboard\b/, 'navigator.clipboard'],
  [/\bURL\.createObjectURL\b/, 'URL.createObjectURL'],
  [/\bURL\.revokeObjectURL\b/, 'URL.revokeObjectURL'],
  [/\bdocument\.createElement\b/, 'document.createElement'],
  [/\bdocument\.visibilityState\b/, 'document.visibilityState'],
  [/\bvisibilitychange\b/, 'visibilitychange 监听'],
  [/\bwindow\.innerWidth\b/, 'window.innerWidth'],
  [/\bwindow\.innerHeight\b/, 'window.innerHeight'],
  [/\bwindow\.devicePixelRatio\b/, 'window.devicePixelRatio'],
  [/\bgetComputedStyle\b/, 'getComputedStyle'],
  [/\bMutationObserver\b/, 'MutationObserver'],
  [/\bclassList\.contains\(\s*['"](?:dark|light)['"]\s*\)/, "classList.contains('dark'|'light')"],
]

/** 解析代码里的 interface 声明：返回 [{ name, body, startLine }]。 */
function parseInterfaces(code) {
  const out = []
  const re = /(?:export\s+)?interface\s+([A-Za-z_$][\w$]*)\s*\{/g
  let match
  while ((match = re.exec(code))) {
    const open = code.indexOf('{', match.index)
    const close = matchPair(code, open)
    if (close === -1) continue
    out.push({ name: match[1], body: code.slice(open + 1, close), startLine: lineOf(code, match.index) })
  }
  return out
}

/**
 * 从 interface 体内抽取方法声明（支持多行参数签名与泛型返回）。
 * 返回 [{ name, returnType, line }]；返回类型取签名最后一个冒号之后的文本。
 */
function extractMethods(body) {
  const lines = body.split(/\r?\n/)
  const methods = []
  let acc = []
  let accLine = 0
  const flush = () => {
    if (acc.length === 0) return
    const sig = acc.join(' ')
    const nameMatch = sig.match(/^\s*([A-Za-z_$][\w$]*)\s*\(/)
    if (nameMatch) {
      methods.push({ name: nameMatch[1], returnType: returnTypeOf(sig), line: accLine })
    }
    acc = []
  }
  lines.forEach((line, index) => {
    const trimmed = line.trim()
    if (acc.length === 0 && /^[A-Za-z_$][\w$]*\s*\(/.test(trimmed)) {
      acc = [line]
      accLine = index + 1
    } else if (acc.length > 0) {
      acc.push(line)
    }
    if (acc.length > 0) {
      const joined = acc.join(' ')
      const open = (joined.match(/\(/g) ?? []).length
      const closeP = (joined.match(/\)/g) ?? []).length
      if (open === closeP && /\)\s*:/.test(joined)) flush()
    }
  })
  flush()
  return methods
}

/** 从方法签名取返回类型：定位参数列表闭合 `):`，避免把泛型 / 对象字面量里的冒号当成返回类型。 */
function returnTypeOf(sig) {
  const match = sig.match(/\)\s*:\s*([^;]+)/)
  return match ? match[1].trim() : ''
}

/** 返回类型是否为 `Promise<boolean>` / `Promise<X | null>`。 */
const isPromiseBoolean = (ret) => /^Promise<\s*boolean\s*>$/.test(ret)
const isPromiseNullUnion = (ret) => /^Promise<[\s\S]*\|\s*null\s*>$/.test(ret) || /^Promise<null>$/.test(ret)

/* ---------- G43 / G44：管理员配置注册表完整性 + 策略入口冻结（OD-2026-12-23-13） ---------- */

/** G43：管理员配置注册表位置（声明单一真源）。 */
const ADMIN_REGISTRY_REL = 'features/admin/model/configs/registry.ts'
/** G45：列表分页档位白名单（声明驱动；config-list 从 registry 条目声明消费）。 */
const ADMIN_LIST_PAGE_SIZES = new Set([20, 50, 100])
/** G45：列表渲染消费方位置。 */
const ADMIN_CONFIG_LIST_REL = 'features/admin/ui/config-list.tsx'
/** G44：策略 key→形状硬编码适配器位置。 */
const ADMIN_PORTS_REL = 'app/adapters/admin-capability-ports.ts'

/**
 * G43 疑似重复对判据（2026-12-23 实读确认）：
 * logs/overview、login-logs/email-logs、access/email、storage/storage-access、
 * workbench-tools/pose-library 五对的 route 均不同（如 /admin vs /admin/logs、
 * /admin/settings/storage vs /admin/settings/storage-access），不是别名 / 重定向；
 * 注册表不维护老地址重定向，故规则只按 route 模板字面值判唯一，不同路径一律允许。
 */

/**
 * G44 存量 legacy：runtime_policy 聚合键已退场（B4），入口清单清空——任何条目命中
 * runtime_policy / 单 json 复合域即判红。
 */
const ADMIN_POLICY_ENTRY_LEGACY = new Set()
/**
 * G44 存量 legacy：mapperFor 里既有的 key→形状分支。runtime_policy 已随 B4 退场删除，
 * 其余 5 个存量 key（storage.system / allow_user_s3 / auto_refund_enabled /
 * response_interception / site_appearance）已把形状元数据下沉到能力包
 * （`capabilities/policysettings/policy.ts`、`capabilities/billing/policy.ts`），
 * 适配器不再有 key→形状分支，清单随之清空：mapperFor 里出现任何 key 分支即判红。
 */
const ADMIN_POLICY_MAPPER_LEGACY = new Set()

/** 跳过字符串字面量，返回闭合引号后的下标（未闭合返回源码末尾）。 */
function skipQuoted(code, index) {
  const quote = code[index]
  let i = index + 1
  while (i < code.length) {
    if (code[i] === '\\') {
      i += 2
      continue
    }
    if (code[i] === quote) return i + 1
    i += 1
  }
  return code.length
}

/** 从 openIndex 处的开括号起按配对找闭合位置（跳过字符串）；找不到返回 -1。 */
function findBalancedEnd(code, openIndex, open, close) {
  let depth = 0
  for (let i = openIndex; i < code.length; i += 1) {
    const ch = code[i]
    if (ch === "'" || ch === '"' || ch === '`') {
      i = skipQuoted(code, i) - 1
      continue
    }
    if (ch === open) depth += 1
    else if (ch === close) {
      depth -= 1
      if (depth === 0) return i
    }
  }
  return -1
}

/** 按顶层分隔符切分（跳过字符串与嵌套括号），返回 [{ text, start }]。 */
function splitTopLevel(code, start, end, delimiter = ',') {
  const parts = []
  let depth = 0
  let partStart = start
  for (let i = start; i < end; i += 1) {
    const ch = code[i]
    if (ch === "'" || ch === '"' || ch === '`') {
      i = skipQuoted(code, i) - 1
      continue
    }
    if (ch === '(' || ch === '[' || ch === '{') depth += 1
    else if (ch === ')' || ch === ']' || ch === '}') depth -= 1
    else if (ch === delimiter && depth === 0) {
      parts.push({ text: code.slice(partStart, i), start: partStart })
      partStart = i + 1
    }
  }
  if (code.slice(partStart, end).trim() !== '') parts.push({ text: code.slice(partStart, end), start: partStart })
  return parts
}

/** 解析对象字面量的顶层属性：name → { text, start }（start 为属性值在 code 里的下标）。 */
function parseObjectProps(code, openIndex) {
  const end = findBalancedEnd(code, openIndex, '{', '}')
  if (end === -1) return null
  const props = new Map()
  for (const part of splitTopLevel(code, openIndex + 1, end)) {
    const match = /^\s*([A-Za-z_$][\w$]*)\s*:/.exec(part.text)
    if (!match) continue
    const colon = part.text.indexOf(':')
    let valueStart = colon + 1
    while (valueStart < part.text.length && /\s/.test(part.text[valueStart])) valueStart += 1
    const valueText = part.text.slice(valueStart).trimEnd()
    if (valueText === '') continue
    props.set(match[1], { text: valueText, start: part.start + valueStart })
  }
  return { end, props }
}

/** 只接受完整字符串字面量（可靠静态判定；解析不到返回 null）。 */
function literalStringValue(text) {
  const trimmed = text.trim()
  if (trimmed.length < 2) return null
  const quote = trimmed[0]
  if (quote !== "'" && quote !== '"') return null
  const end = skipQuoted(trimmed, 0)
  if (end !== trimmed.length) return null
  return trimmed.slice(1, -1)
}

/** 收集文件里的顶层数组常量（用于解析 fields: FOO_FIELDS 这类引用）。 */
function collectArrayConstants(code) {
  const arrays = new Map()
  const re = /\bconst\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*\[/g
  let match
  while ((match = re.exec(code))) {
    const open = code.indexOf('[', match.index + match[0].length - 1)
    const end = findBalancedEnd(code, open, '[', ']')
    if (end === -1) continue
    arrays.set(match[1], { open, end })
  }
  return arrays
}

/** 解析字段数组字面量里的每个字段对象（取 kind 字面量）。 */
function parseFieldEntries(code, open) {
  const end = findBalancedEnd(code, open, '[', ']')
  if (end === -1) return null
  const fields = []
  for (const part of splitTopLevel(code, open + 1, end)) {
    const brace = part.text.indexOf('{')
    if (brace === -1) continue
    const braceIndex = part.start + brace
    const parsed = parseObjectProps(code, braceIndex)
    if (parsed === null) continue
    const kindProp = parsed.props.get('kind')
    fields.push({
      kind: kindProp ? literalStringValue(kindProp.text) : null,
      line: lineOf(code, braceIndex),
    })
  }
  return fields
}

/** 解析条目的 fields 属性：内联数组或同文件 const 数组引用。 */
function resolveFieldsProp(code, fieldsProp, arrayConsts) {
  if (fieldsProp.text.startsWith('[')) {
    const open = fieldsProp.start + fieldsProp.text.indexOf('[')
    return parseFieldEntries(code, open)
  }
  const ident = fieldsProp.text.match(/^([A-Za-z_$][\w$]*)$/)
  if (ident && arrayConsts.has(ident[1])) {
    const entry = arrayConsts.get(ident[1])
    return parseFieldEntries(code, entry.open)
  }
  return null
}

/** 只接受整数字面量（可靠静态判定；解析不到返回 null）。 */
function literalNumberValue(text) {
  const trimmed = text.trim()
  const match = /^-?\d+$/.exec(trimmed)
  return match ? Number.parseInt(match[0], 10) : null
}

/** G50：抽生成物顶层导出的 `interface` / `type` 名（`export type { A as B }` 转发不算声明）。 */
function exportedDeclaredTypeNames(source) {
  const names = new Set()
  const reInterface = /\bexport\s+interface\s+([A-Za-z_$][A-Za-z0-9_$]*)\b/g
  const reType = /\bexport\s+type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=/g
  for (const re of [reInterface, reType]) {
    let m
    while ((m = re.exec(source))) names.add(m[1])
  }
  return names
}

/** G50：抽手写 contracts.ts 本地声明的 `interface` / `type` 名（兼容 `type X = ...`，排除 `import type` / 转发别名）。 */
function localDeclaredTypeNames(source) {
  const names = new Set()
  const reInterface = /\b(?:export\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)\b/g
  const reType = /\b(?:export\s+)?type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=/g
  for (const re of [reInterface, reType]) {
    let m
    while ((m = re.exec(source))) names.add(m[1])
  }
  return names
}

/* ---------- G43 / G44 / G45（registry 侧）：configs 目录跨文件聚合 ---------- */

/**
 * G43：注册表条目来源目录。registry 按域拆成多个文件后，registry.ts 只保留 import + 数组展开，
 * 条目分散在目录下各文件里，故扫描面从单文件改为目录聚合（目录由 registry 路径派生，不写第二份）。
 */
const ADMIN_CONFIGS_DIR_REL = ADMIN_REGISTRY_REL.slice(0, ADMIN_REGISTRY_REL.lastIndexOf('/'))

/**
 * 解析单个文件里所有顶层导出对象字面量数组中的配置条目。入条目判定按形状而非文件名：元素必须同时含
 * 定位键（`id` / `route` 字符串字面量）与配置语义键（`kind` / `titleKey` 字符串字面量）——分组元数据
 * （GROUPS：id + labelKey）与列定义因此天然排除。解析不到的一律跳过，由 fail-closed 兜底。
 */
function parseAdminConfigEntriesInFile(code) {
  const arrayConsts = collectArrayConstants(code)
  const entries = []
  const exportRe = /\bexport\s+const\s+[A-Za-z_$][\w$]*\b[^=]*=\s*\[/g
  let match
  while ((match = exportRe.exec(code)) !== null) {
    const open = code.indexOf('[', match.index + match[0].length - 1)
    const end = findBalancedEnd(code, open, '[', ']')
    if (end === -1) continue
    for (const part of splitTopLevel(code, open + 1, end)) {
      const brace = part.text.indexOf('{')
      if (brace === -1) continue
      const braceIndex = part.start + brace
      const parsed = parseObjectProps(code, braceIndex)
      if (parsed === null) continue
      const idProp = parsed.props.get('id')
      const routeProp = parsed.props.get('route')
      const id = idProp ? literalStringValue(idProp.text) : null
      const route = routeProp ? literalStringValue(routeProp.text) : null
      if (id === null && route === null) continue
      // 形状判据（不用文件名黑名单）：配置条目必须同时有定位键（id / route）与配置语义键
      // （kind / titleKey）。分组元数据表（GROUPS 只有 id + labelKey）与列定义因此不计入条目，
      // 否则 fail-closed 会被这些非配置对象填满、永不触发（守卫全绿但全盲）。
      const kindProp = parsed.props.get('kind')
      const titleKeyProp = parsed.props.get('titleKey')
      const kindValue = kindProp ? literalStringValue(kindProp.text) : null
      const titleKeyValue = titleKeyProp ? literalStringValue(titleKeyProp.text) : null
      if (kindValue === null && titleKeyValue === null) continue
      const policyKeyProp = parsed.props.get('policyKey')
      const fieldsProp = parsed.props.get('fields')
      const filtersProp = parsed.props.get('filters')
      const pageSizeProp = parsed.props.get('defaultPageSize')
      entries.push({
        line: lineOf(code, braceIndex),
        id,
        idLine: idProp ? lineOf(code, idProp.start) : lineOf(code, braceIndex),
        route,
        routeLine: routeProp ? lineOf(code, routeProp.start) : lineOf(code, braceIndex),
        policyKey: policyKeyProp ? literalStringValue(policyKeyProp.text) : null,
        policyKeyLine: policyKeyProp ? lineOf(code, policyKeyProp.start) : lineOf(code, braceIndex),
        fields: fieldsProp ? resolveFieldsProp(code, fieldsProp, arrayConsts) : null,
        fieldsLine: fieldsProp ? lineOf(code, fieldsProp.start) : lineOf(code, braceIndex),
        filters: filtersProp !== undefined,
        filtersLine: filtersProp ? lineOf(code, filtersProp.start) : lineOf(code, braceIndex),
        defaultPageSize: pageSizeProp ? literalNumberValue(pageSizeProp.text) : null,
        defaultPageSizeLine: pageSizeProp ? lineOf(code, pageSizeProp.start) : lineOf(code, braceIndex),
      })
    }
    exportRe.lastIndex = end + 1
  }
  return entries
}

/** 遍历 configs 目录聚合注册表条目（排除 `*.test.ts` / `*.d.ts`），每条记录来源文件。 */
function collectAdminConfigEntries(root) {
  const dir = join(root, ADMIN_CONFIGS_DIR_REL)
  if (!existsSync(dir)) return []
  const entries = []
  for (const name of readdirSync(dir).sort()) {
    if (!name.endsWith('.ts') || name.endsWith('.test.ts') || name.endsWith('.d.ts')) continue
    const full = join(dir, name)
    if (!statSync(full).isFile()) continue
    const code = stripComments(readFileSync(full, 'utf8'))
    for (const entry of parseAdminConfigEntriesInFile(code)) entries.push({ ...entry, file: full })
  }
  return entries
}

/** registry.ts 是否声明 `export const ADMIN_CONFIGS`（用于「声明了却聚合不到条目」的 fail-closed）。 */
function adminRegistryDeclaresConfigs(root) {
  const path = join(root, ADMIN_REGISTRY_REL)
  if (!existsSync(path)) return false
  return /\bexport\s+const\s+ADMIN_CONFIGS\b/.test(stripComments(readFileSync(path, 'utf8')))
}

const adminConfigEntries = collectAdminConfigEntries(scanRoot)

// G43 / G44 / G45（registry 侧）：判据语义不变，数据来源改为目录聚合（G43 跨文件判重）。
{
  const seenIds = new Map()
  const seenRoutes = new Map()
  for (const entry of adminConfigEntries) {
    if (entry.id !== null) {
      const first = seenIds.get(entry.id)
      if (first) {
        report(
          entry.file,
          entry.idLine,
          'G43',
          `管理员配置对象 id 重复：${entry.id}（首次声明在 ${relative(webRoot, first.file).split(sep).join('/')}:${first.line} 行；id 必须全局唯一）`,
        )
      } else seenIds.set(entry.id, { file: entry.file, line: entry.idLine })
    }
    if (entry.route !== null) {
      const first = seenRoutes.get(entry.route)
      if (first) {
        report(
          entry.file,
          entry.routeLine,
          'G43',
          `管理员配置对象 route 模板重复：${entry.route}（首次声明在 ${relative(webRoot, first.file).split(sep).join('/')}:${first.line} 行；route 模板必须全局唯一）`,
        )
      } else seenRoutes.set(entry.route, { file: entry.file, line: entry.routeLine })
    }
  }
  // fail-closed：registry.ts 声明了 ADMIN_CONFIGS，但目录聚合 0 条（如 `[...A, ...B]` 静态不可识别）
  // 时判红——否则按域拆分后三条规则会全部空转（守卫全绿但全盲）。
  if (adminConfigEntries.length === 0 && adminRegistryDeclaresConfigs(scanRoot)) {
    report(
      join(scanRoot, ADMIN_REGISTRY_REL),
      1,
      'G43',
      '注册表形状不可静态识别：ADMIN_CONFIGS 必须由对象字面量数组装配（按域拆分时每个文件导出对象字面量数组，registry.ts 只做 import + 数组展开）',
    )
  }
  // G44 registry 侧：条目使用已退场的 runtime_policy 聚合键，或 fields 仅含单个 kind: 'json' 文本域即红。
  for (const entry of adminConfigEntries) {
    const legacy = entry.id !== null && ADMIN_POLICY_ENTRY_LEGACY.has(entry.id)
    if (legacy) continue
    const label = entry.id ?? '<未识别 id>'
    if (entry.policyKey === 'runtime_policy') {
      report(
        entry.file,
        entry.policyKeyLine,
        'G44',
        `新增管理员配置条目使用 runtime_policy 聚合键：${label}（该聚合键已退场，不得出现入口）`,
      )
    }
    if (entry.fields !== null && entry.fields.length === 1 && entry.fields[0].kind === 'json') {
      report(
        entry.file,
        entry.fieldsLine,
        'G44',
        `新增管理员配置条目用单个 kind: 'json' 文本域承载复合策略：${label}（字段按能力包声明组织，不得新增整包 JSON 入口）`,
      )
    }
  }
  // G45 registry 侧：defaultPageSize 档位必须 ∈ {20,50,100}（声明一旦出现才观测；框架面落地中）。
  for (const entry of adminConfigEntries) {
    if (entry.defaultPageSize !== null && !ADMIN_LIST_PAGE_SIZES.has(entry.defaultPageSize)) {
      observe(
        entry.file,
        entry.defaultPageSizeLine,
        'G45',
        `列表分页档位 defaultPageSize=${entry.defaultPageSize} 不在允许档位 ${[...ADMIN_LIST_PAGE_SIZES].join('/')}（档位由 config-list 从声明消费）`,
      )
    }
  }
}

/* ---------- G52 / G53 / G54 / G55：管理员工作区声明（单入口工作区的挂载关系） ---------- */

/** G52 / G53：工作区声明位置（声明单一真源：挂载顺序与分节只写在这里）。 */
const ADMIN_WORKSPACES_REL = 'features/admin/model/configs/workspaces.ts'
/** G54 / G55：工作区视图消费面（ui 层的配置 id 字面量与手写视图清单）。 */
const ADMIN_WORKSPACE_UI_REL = 'features/admin/ui/'

/** 解析数组属性：内联数组字面量，或同文件顶层 const 数组引用；解析不到返回 null。 */
function resolveArrayPropRange(code, prop, arrayConsts) {
  if (prop.text.startsWith('[')) {
    const open = prop.start + prop.text.indexOf('[')
    const end = findBalancedEnd(code, open, '[', ']')
    return end === -1 ? null : { open, end }
  }
  const ident = prop.text.match(/^([A-Za-z_$][\w$]*)$/)
  if (ident !== null && arrayConsts.has(ident[1])) return arrayConsts.get(ident[1])
  return null
}

/**
 * 解析联合类型里的字符串字面量成员（`type X = 'a' | 'b'` 与多行 `| 'a'` 两种形态都容忍）。
 * 从 `=` 之后起只收集 `| '<字面量>'` 片段，遇到非字面量成员即停止；解析不到返回 []。
 */
function parseUnionLiteralIds(code, start) {
  const items = []
  let i = start
  for (;;) {
    while (i < code.length && /[\s|]/.test(code[i])) i += 1
    const quote = code[i]
    if (quote !== "'" && quote !== '"') return items
    const end = skipQuoted(code, i)
    items.push(code.slice(i + 1, end - 1))
    i = end
    while (i < code.length && /\s/.test(code[i])) i += 1
    if (code[i] !== '|') return items
    i += 1
  }
}

/**
 * 解析 configs/workspaces.ts 的 `export const WORKSPACES` 对象字面量数组。
 * 工作区元素与 members 元素都必须是对象字面量（容忍 `as const` / 类型注解差异）；静态不可识别的
 * 一律跳过，由 G53 fail-closed 兜底（解析 0 条且仓库存在无 route 配置即红）。
 */
function parseAdminWorkspaces(code) {
  const arrayConsts = collectArrayConstants(code)
  const match = /\bexport\s+const\s+WORKSPACES\b[^=]*=\s*\[/.exec(code)
  if (match === null) return []
  const open = code.indexOf('[', match.index + match[0].length - 1)
  const end = findBalancedEnd(code, open, '[', ']')
  if (end === -1) return []
  const workspaces = []
  for (const part of splitTopLevel(code, open + 1, end)) {
    const brace = part.text.indexOf('{')
    if (brace === -1) continue
    const braceIndex = part.start + brace
    const parsed = parseObjectProps(code, braceIndex)
    if (parsed === null) continue
    const idProp = parsed.props.get('id')
    const hostProp = parsed.props.get('hostConfigId')
    const membersProp = parsed.props.get('members')
    const sectionsProp = parsed.props.get('sections')
    const members = []
    const memberRange = membersProp === undefined ? null : resolveArrayPropRange(code, membersProp, arrayConsts)
    if (memberRange !== null) {
      for (const item of splitTopLevel(code, memberRange.open + 1, memberRange.end)) {
        const itemBrace = item.text.indexOf('{')
        if (itemBrace === -1) continue
        const itemIndex = item.start + itemBrace
        const itemParsed = parseObjectProps(code, itemIndex)
        if (itemParsed === null) continue
        const configIdProp = itemParsed.props.get('configId')
        const paneKeyProp = itemParsed.props.get('paneKey')
        const sectionKeyProp = itemParsed.props.get('sectionKey')
        members.push({
          line: lineOf(code, itemIndex),
          configId: configIdProp === undefined ? null : literalStringValue(configIdProp.text),
          paneKey: paneKeyProp === undefined ? null : literalStringValue(paneKeyProp.text),
          sectionKey: sectionKeyProp === undefined ? null : literalStringValue(sectionKeyProp.text),
          hasSectionKey: sectionKeyProp !== undefined,
        })
      }
    }
    const sections = []
    const sectionRange = sectionsProp === undefined ? null : resolveArrayPropRange(code, sectionsProp, arrayConsts)
    if (sectionRange !== null) {
      for (const item of splitTopLevel(code, sectionRange.open + 1, sectionRange.end)) {
        const itemBrace = item.text.indexOf('{')
        if (itemBrace === -1) continue
        const itemIndex = item.start + itemBrace
        const itemParsed = parseObjectProps(code, itemIndex)
        if (itemParsed === null) continue
        const keyProp = itemParsed.props.get('key')
        const titleKeyProp = itemParsed.props.get('titleKey')
        sections.push({
          line: lineOf(code, itemIndex),
          key: keyProp === undefined ? null : literalStringValue(keyProp.text),
          titleKey: titleKeyProp === undefined ? null : literalStringValue(titleKeyProp.text),
        })
      }
    }
    workspaces.push({
      line: lineOf(code, braceIndex),
      id: idProp === undefined ? null : literalStringValue(idProp.text),
      hostConfigId: hostProp === undefined ? null : literalStringValue(hostProp.text),
      members,
      sections,
      sectionsDeclared: sectionsProp !== undefined,
    })
  }
  return workspaces
}

const adminWorkspacesPath = join(scanRoot, ADMIN_WORKSPACES_REL)
const adminWorkspaces = existsSync(adminWorkspacesPath)
  ? parseAdminWorkspaces(stripComments(readFileSync(adminWorkspacesPath, 'utf8')))
  : []

/** 聚合条目按 id 建索引（首条为准；重复 id 由 G43 报）。 */
const adminConfigsById = new Map()
for (const entry of adminConfigEntries) {
  if (entry.id !== null && !adminConfigsById.has(entry.id)) adminConfigsById.set(entry.id, entry)
}

/** 已声明为工作区成员的配置 id → 首个挂载点（G53 孤儿判定与 G55 引用判定共用）。 */
const adminWorkspaceMounts = new Map()
for (const workspace of adminWorkspaces) {
  for (const member of workspace.members) {
    if (member.configId === null) continue
    if (!adminWorkspaceMounts.has(member.configId)) {
      adminWorkspaceMounts.set(member.configId, { workspaceId: workspace.id, line: member.line })
    }
  }
}

// G52 工作区声明引用完整性（hard）：hostConfigId 必须在 ADMIN_CONFIGS 且带 route；成员 configId 必须
// 可解析；声明 sections 时成员 sectionKey 必须落在本节内、未声明时不得带 sectionKey；paneKey 非空且
// 工作区内唯一；工作区 id 与 hostConfigId 各自唯一。
{
  const seenWorkspaceIds = new Map()
  const seenHosts = new Map()
  for (const workspace of adminWorkspaces) {
    if (workspace.id === null) {
      report(adminWorkspacesPath, workspace.line, 'G52', '工作区声明缺少字符串字面量 id（元素必须是对象字面量）')
    } else if (seenWorkspaceIds.has(workspace.id)) {
      report(adminWorkspacesPath, workspace.line, 'G52', `工作区 id 重复：${workspace.id}（工作区 id 必须唯一）`)
    } else seenWorkspaceIds.set(workspace.id, workspace.line)

    const label = workspace.id ?? '<未识别 id>'
    if (workspace.hostConfigId === null) {
      report(adminWorkspacesPath, workspace.line, 'G52', `工作区 ${label} 缺少字符串字面量 hostConfigId`)
    } else {
      const host = adminConfigsById.get(workspace.hostConfigId)
      if (host === undefined) {
        report(
          adminWorkspacesPath,
          workspace.line,
          'G52',
          `工作区 ${label} 的 hostConfigId 不在 ADMIN_CONFIGS ∪ EMBEDDED_CONFIGS：${workspace.hostConfigId}`,
        )
      } else if (host.route === null) {
        report(
          adminWorkspacesPath,
          workspace.line,
          'G52',
          `工作区 ${label} 的 hostConfigId 无 route（宿主必须是带路由的导航配置）：${workspace.hostConfigId}`,
        )
      }
      const firstHost = seenHosts.get(workspace.hostConfigId)
      if (firstHost !== undefined) {
        report(
          adminWorkspacesPath,
          workspace.line,
          'G52',
          `hostConfigId 重复挂载多个工作区：${workspace.hostConfigId}（首次声明在 ${firstHost} 行）`,
        )
      } else seenHosts.set(workspace.hostConfigId, workspace.line)
    }

    const sectionKeys = new Set(workspace.sections.map((section) => section.key).filter((key) => key !== null))
    const paneKeys = new Set()
    for (const member of workspace.members) {
      if (member.configId === null && member.paneKey === null) {
        report(adminWorkspacesPath, member.line, 'G52', `工作区 ${label} 的成员必须有 configId 或 paneKey 字符串字面量`)
      }
      if (member.configId !== null && !adminConfigsById.has(member.configId)) {
        report(
          adminWorkspacesPath,
          member.line,
          'G52',
          `工作区 ${label} 引用不存在的配置 id：${member.configId}（必须存在于 ADMIN_CONFIGS ∪ EMBEDDED_CONFIGS）`,
        )
      }
      if (member.paneKey !== null) {
        if (member.paneKey.trim() === '') {
          report(adminWorkspacesPath, member.line, 'G52', `工作区 ${label} 出现空 paneKey`)
        } else if (paneKeys.has(member.paneKey)) {
          report(adminWorkspacesPath, member.line, 'G52', `工作区 ${label} 的 paneKey 重复：${member.paneKey}`)
        } else paneKeys.add(member.paneKey)
      }
      if (workspace.sectionsDeclared) {
        if (member.sectionKey === null) {
          report(
            adminWorkspacesPath,
            member.line,
            'G52',
            `工作区 ${label} 声明了 sections，成员缺少 sectionKey（必须落在本节 key 内）`,
          )
        } else if (!sectionKeys.has(member.sectionKey)) {
          report(
            adminWorkspacesPath,
            member.line,
            'G52',
            `工作区 ${label} 的 sectionKey 未在 sections 声明：${member.sectionKey}`,
          )
        }
      } else if (member.hasSectionKey) {
        report(
          adminWorkspacesPath,
          member.line,
          'G52',
          `工作区 ${label} 未声明 sections，成员不得带 sectionKey：${member.sectionKey ?? '<非字面量>'}`,
        )
      }
    }
  }
}

// G53 唯一挂载 + 无孤儿（hard）：同一 configId 在所有工作区最多出现一次；每条无 route 配置
// （EMBEDDED_CONFIGS 全部条目）必须恰好归属一个工作区。fail-closed：声明缺失或静态解析 0 条，
// 而仓库确实存在无 route 配置时判红——否则删掉一行声明会让配置静默不可达且守卫全绿。
{
  const mounted = new Map()
  for (const workspace of adminWorkspaces) {
    for (const member of workspace.members) {
      if (member.configId === null) continue
      const first = mounted.get(member.configId)
      if (first !== undefined) {
        report(
          adminWorkspacesPath,
          member.line,
          'G53',
          `配置 ${member.configId} 重复挂载：已在工作区 ${first.workspaceId ?? '<未识别 id>'} 声明`,
        )
      } else mounted.set(member.configId, { workspaceId: workspace.id, line: member.line })
    }
  }
  const embeddedEntries = [...adminConfigsById.values()].filter((entry) => entry.route === null)
  if (adminWorkspaces.length === 0 && embeddedEntries.length > 0) {
    report(
      adminWorkspacesPath,
      1,
      'G53',
      '工作区声明缺失或形状不可静态识别：仓库存在无 route 的配置条目，但 configs/workspaces.ts 未静态解析出任何工作区（须 export const WORKSPACES 对象字面量数组）',
    )
  } else {
    for (const entry of embeddedEntries) {
      if (mounted.has(entry.id)) continue
      report(
        entry.file,
        entry.idLine,
        'G53',
        `无 route 配置未归属任何工作区：${entry.id}（删掉工作区声明会让该配置静默不可达）`,
      )
    }
  }
}

// G55 配置 id 字面量引用可解析（hard）：ui 层出现与聚合配置 id 集合**完全相等**的字符串字面量时，
// 无 route 的 id 必须已在 WORKSPACES 声明为成员；有 route 的顶层配置（如 overview）被 configById
// 引用属合法。不做任意字符串模糊匹配。
{
  for (const file of files) {
    const rel = relative(scanRoot, file).split(sep).join('/')
    if (!rel.startsWith(ADMIN_WORKSPACE_UI_REL)) continue
    if (/\.(test|spec)\.(ts|tsx)$/.test(rel)) continue
    const code = stripComments(readFileSync(file, 'utf8'))
    const reportedIds = new Set()
    for (const match of code.matchAll(/(['"])([^'"\n\\]*)\1/g)) {
      const value = match[2]
      const entry = adminConfigsById.get(value)
      if (entry === undefined || entry.route !== null) continue
      if (adminWorkspaceMounts.has(value) || reportedIds.has(value)) continue
      reportedIds.add(value)
      report(
        file,
        lineOf(code, match.index),
        'G55',
        `配置 id 字面量无工作区归属：${value}（无 route 配置必须先在 configs/workspaces.ts 声明为某工作区成员）`,
      )
    }
  }
}

// G54 视图清单只能来自声明（hard）：ui 层出现「成员全部是已知配置 id」的联合类型、字符串字面量数组，
// 或「键全是已知配置 id 且值不是函数 / 组件」的对象常量 / Record 键集 → 手写平行清单判红，该视图清单
// 应来自 configs/workspaces.ts。
// 放行区分：值类型是函数 / 组件的对象表是渲染分派表（视图键 → 面板组件），不是视图清单——视图清单用
// 数组 / 联合类型表达，渲染分派用函数值对象表达。
{
  /** 值是否按函数 / 组件放行：箭头函数、JSX、function / async，或组件引用标识符。 */
  const isFunctionLikeValue = (text) => {
    const value = text.trim()
    if (value === '') return false
    if (value.startsWith('(') || value.startsWith('<') || value.startsWith('function') || value.startsWith('async')) {
      return true
    }
    return /^[A-Za-z_$][\w$]*(?:\s*<[^<>]*>)?$/.test(value)
  }
  for (const file of files) {
    const rel = relative(scanRoot, file).split(sep).join('/')
    if (!rel.startsWith(ADMIN_WORKSPACE_UI_REL)) continue
    if (/\.(test|spec)\.(ts|tsx)$/.test(rel)) continue
    const code = stripComments(readFileSync(file, 'utf8'))
    const mirrorMessage = (name, ids) =>
      `视图清单手写平行清单：${name} 全是已知配置 id（${ids.join(' / ')}），该视图清单应来自 configs/workspaces.ts`
    // 1) 联合类型别名：成员全部是已知配置 id。
    for (const match of code.matchAll(/\btype\s+([A-Za-z_$][\w$]*)\s*=\s*/g)) {
      const items = parseUnionLiteralIds(code, match.index + match[0].length)
      if (items.length < 2) continue
      if (!items.every((value) => adminConfigsById.has(value))) continue
      report(file, lineOf(code, match.index), 'G54', mirrorMessage(`type ${match[1]}`, items))
    }
    // 2) 字符串字面量数组：元素全部是已知配置 id。
    for (const match of code.matchAll(/\b(?:const|let)\s+([A-Za-z_$][\w$]*)\s*(?::[^=\n]*)?=\s*\[/g)) {
      const open = code.indexOf('[', match.index + match[0].length - 1)
      const end = findBalancedEnd(code, open, '[', ']')
      if (end === -1) continue
      const values = []
      let allLiteral = true
      for (const part of splitTopLevel(code, open + 1, end)) {
        const value = literalStringValue(part.text)
        if (value === null) {
          allLiteral = false
          break
        }
        values.push(value)
      }
      if (!allLiteral || values.length < 2) continue
      if (!values.every((value) => adminConfigsById.has(value))) continue
      report(file, lineOf(code, match.index), 'G54', mirrorMessage(match[1], values))
    }
    // 3) 对象常量 / Record 键集：键全部是已知配置 id，且值不是函数 / 组件（key→文案表这类平行清单）。
    for (const match of code.matchAll(/\b(?:const|let)\s+([A-Za-z_$][\w$]*)\b/g)) {
      const start = match.index + match[0].length
      let braceIndex = -1
      for (let i = start; i < Math.min(start + 400, code.length); i += 1) {
        const ch = code[i]
        if (ch === ';') break
        if (ch !== '=' || code[i + 1] === '>') continue
        let j = i + 1
        while (j < code.length && /\s/.test(code[j])) j += 1
        if (code[j] === '{') braceIndex = j
        break
      }
      if (braceIndex === -1) continue
      const end = findBalancedEnd(code, braceIndex, '{', '}')
      if (end === -1) continue
      const keys = []
      const values = []
      let allKeyed = true
      for (const part of splitTopLevel(code, braceIndex + 1, end)) {
        const keyed = /^\s*(?:'([^']*)'|"([^"]*)"|([A-Za-z_$][\w$]*))\s*:/.exec(part.text)
        if (keyed === null) {
          allKeyed = false
          break
        }
        keys.push(keyed[1] ?? keyed[2] ?? keyed[3])
        values.push(part.text.slice(keyed[0].length))
      }
      if (!allKeyed || keys.length < 2) continue
      if (!keys.every((key) => adminConfigsById.has(key))) continue
      if (values.every((value) => isFunctionLikeValue(value))) continue
      report(file, lineOf(code, match.index), 'G54', mirrorMessage(match[1], keys))
    }
  }
}

for (const file of files) {
  const rel = relative(scanRoot, file).split(sep).join('/')
  const source = readFileSync(file, 'utf8')
  const code = stripComments(source)
  const lines = code.split(/\r?\n/)
  const rawLines = source.split(/\r?\n/)

  const featureMatch = rel.match(/^features\/([^/]+)\//)
  const inFeature = featureMatch !== null
  const featureName = featureMatch?.[1]
  const isMessages = /^(?:features\/[^/]+\/messages|app\/messages|app\/auth-scene\/messages)\//.test(rel)
  const isFacade = /^features\/[^/]+\/index\.ts$/.test(rel)
  const submodule = rel.match(/^features\/[^/]+\/([^/]+)\//)?.[1]

  // G44 adapter 侧：mapperFor 的 key 分支冻结——legacy 清单已清空，出现任何 key→形状分支即红。
  if (rel === ADMIN_PORTS_REL) {
    const fnMatch = /\bfunction\s+mapperFor\s*\(/.exec(code)
    if (fnMatch) {
      const openParen = code.indexOf('(', fnMatch.index + fnMatch[0].length - 1)
      const braceIndex = openParen === -1 ? -1 : code.indexOf('{', openParen)
      const fnEnd = braceIndex === -1 ? -1 : findBalancedEnd(code, braceIndex, '{', '}')
      if (fnEnd !== -1) {
        const body = code.slice(braceIndex, fnEnd + 1)
        const caseRe = /\bcase\s+(['"])([^'"]+)\1\s*:/g
        let matched
        while ((matched = caseRe.exec(body))) {
          const key = matched[2]
          if (ADMIN_POLICY_MAPPER_LEGACY.has(key)) continue
          report(
            file,
            lineOf(code, braceIndex + matched.index),
            'G44',
            `mapperFor 新增策略 key→形状分支：${key}（legacy 清单已清空；策略形状归能力包 policy.ts，不得在适配器写硬编码映射）`,
          )
        }
      }
    }
  }

  // G50（X13 裁定，advisory，只 observe）：装配层不得手抄 Admin*View 字段清单——视图形状
  // 应从端口签名 / 生成物类型派生（Parameters<...> / ReturnType<...> / Pick<...> / Omit<...>）。
  if (rel === ADMIN_PORTS_REL) {
    const viewRe = /\b(?:export\s+)?interface\s+(Admin[A-Za-z0-9_$]*View)\b/g
    const viewNames = []
    let firstLine = 0
    let viewMatch
    while ((viewMatch = viewRe.exec(code))) {
      if (viewNames.length === 0) firstLine = lineOf(code, viewMatch.index)
      viewNames.push(viewMatch[1])
    }
    if (viewNames.length > 0) {
      observe(
        file,
        firstLine,
        'G50',
        `装配层手写 Admin*View 字段清单：${viewNames.join(', ')}（应从端口签名/生成物派生，X13 暂 observe）`,
      )
    }
  }

  // G47 公告 / 富文本禁 HTML 裸渲染（hard）：生产文件（测试 / 生成物除外）不得直接写
  // innerHTML 赋值或裸用 dangerouslySetInnerHTML；正文 Markdown 渲染走 shared/ui/Markdown。
  const g47Excluded = /\.(test|spec)\.(ts|tsx)$/.test(rel) || /(?:^|\/)generated\//.test(rel)
  if (!g47Excluded) {
    for (const m of code.matchAll(/\.innerHTML\s*=/g)) {
      report(file, lineOf(code, m.index), 'G47', '公告/富文本不得直接写 innerHTML，必须经 shared/ui/Markdown 渲染')
    }
    for (const m of code.matchAll(/dangerouslySetInnerHTML/g)) {
      report(file, lineOf(code, m.index), 'G47', '公告/富文本不得裸用 dangerouslySetInnerHTML，必须经 shared/ui/Markdown 渲染')
    }
  }

  // G50 契约形状观测（advisory，不判红）：能力包 adapter 不得各自重复错误分类实现；
  // 跨端 wire 契约必须来自生成物 `generated/contracts.ts`，手写 contracts.ts 只转发生成物
  // 并保留前端投影 / 错误分类（手写镜像即第二份清单，见 AGENTS §2.1 / §3.4）。
  const capAdapterMatch = /^capabilities\/([^/]+)\/adapter\.ts$/.exec(rel)
  if (capAdapterMatch) {
    const localErrorHelper = /\bfunction\s+(?:classify|readErrorBody)\b|\bconst\s+(?:classify|readErrorBody)\s*=/.test(code)
    if (localErrorHelper) {
      observe(
        file,
        0,
        'G50',
        `能力包 ${capAdapterMatch[1]} 的 adapter.ts 本地定义了 classify/readErrorBody：错误分类应收敛到共享层，adapter 只做能力语义与错误映射`,
      )
    }
  }

  // G50a：生成物 `capabilities/<pkg>/generated/contracts.ts` 必须带 Code generated / @generated 标记。
  const capGeneratedMatch = /^capabilities\/([^/]+)\/generated\/contracts\.ts$/.exec(rel)
  if (capGeneratedMatch) {
    if (!/Code generated|@generated/.test(source.slice(0, 400))) {
      observe(
        file,
        0,
        'G50',
        `能力包 ${capGeneratedMatch[1]} 的 generated/contracts.ts 缺 Code generated 标记：生成物须由后端声明生成，不得手改`,
      )
    }
  }

  const capContractsMatch = /^capabilities\/([^/]+)\/contracts\.ts$/.exec(rel)
  if (capContractsMatch) {
    const pkg = capContractsMatch[1]
    const generatedPath = join(dirname(file), 'generated', 'contracts.ts')
    const hasGeneratedMark = /Code generated|@generated/.test(source.slice(0, 400))
    const reexportsGenerated = /from\s+['"]\.\/generated\/contracts['"]/.test(code)
    if (!hasGeneratedMark && !reexportsGenerated) {
      if (!existsSync(generatedPath)) {
        // 既有口径：同级无生成物目录，手写 contracts.ts 缺 Code generated 标记 → 观测。
        observe(
          file,
          0,
          'G50',
          `能力包 ${pkg} 的 contracts.ts 不是生成物（缺 Code generated 标记）：跨端 wire 契约须由后端声明生成，禁手写镜像`,
        )
      } else {
        // 同级存在生成物：wire 类型须转发 ./generated/contracts；重名声明 = 手写镜像。
        const generatedSource = readFileSync(generatedPath, 'utf8')
        const generatedNames = exportedDeclaredTypeNames(stripComments(generatedSource))
        const localNames = localDeclaredTypeNames(code)
        const duplicates = [...localNames].filter((name) => generatedNames.has(name))
        if (duplicates.length > 0) {
          observe(
            file,
            0,
            'G50',
            `能力包 ${pkg} 的 contracts.ts 手写了与生成物同名的类型：${duplicates.join(', ')}（wire 类型须转发 ./generated/contracts，不得手写镜像）`,
          )
        } else {
          observe(
            file,
            0,
            'G50',
            `能力包 ${pkg} 的 contracts.ts 未从生成物 ./generated/contracts 转发 wire 类型：跨端契约须由后端声明生成（Code generated 标记），禁手写镜像`,
          )
        }
      }
    }
  }

  // G46 管理员配置表单 dirty 纪律（advisory，行为态；框架面落地中）：
  // 仅当 config-form.tsx 出现 dirty 声明（isDirty/hasUnsavedChanges/dirty/离开拦截 hook）后做
  // 宽松文本级观测；未出现声明即跳过（行为由 config-form / use-admin-data 单测覆盖）。
  if (rel === 'features/admin/ui/config-form.tsx') {
    const dirtyDeclared =
      /\b(?:isDirty|hasUnsavedChanges|dirty)\b/.test(code) ||
      /\b(?:useBlocker|useLeaveGuard)\b/.test(code)
    if (dirtyDeclared) {
      // 离开拦截：表单须导出 dirty 判定（isDirty / hasUnsavedChanges）或提供离开拦截 hook
      // 调用证据（useBlocker / useLeaveGuard；hook 名由框架面决定，规则不绑定具体实现）。
      const exposesDirty = /export\s+(?:function|const)\s+(?:isDirty|hasUnsavedChanges)\b/.test(code) ||
        /\b(?:useBlocker|useLeaveGuard)\s*\(/.test(code)
      if (!exposesDirty) {
        observe(
          file,
          1,
          'G46',
          'dirty 离开拦截须由表单导出 isDirty/hasUnsavedChanges 或提供离开拦截 hook 调用证据（路由装配层不可纯静态判定）',
        )
      }
      // 凭证 / password 字段不计入 dirty：比较草稿与基线的纯比较函数须排除 password 字段。
      const excludesPassword = /['"]password['"]/.test(code)
      if (!excludesPassword) {
        observe(
          file,
          1,
          'G46',
          'dirty 比较须排除凭证 / password 字段（纯比较函数引用 kind 为 password 的字段）',
        )
      }
      // clean 时保存禁用：保存按钮 disabled 须绑定 dirty 判定（!dirty / !isDirty / !hasUnsavedChanges）。
      const saveGatedOnClean = /!\s*(?:dirty|isDirty|hasUnsavedChanges)\b/.test(code)
      if (!saveGatedOnClean) {
        observe(
          file,
          1,
          'G46',
          'clean 时保存按钮须禁用：保存动作的 disabled 须绑定 dirty 判定（如 !dirty）',
        )
      }
    }
  }

  // G1 深层 import
  const isGeneratedRegistry = rel.startsWith('i18n/generated/')
  for (const match of code.matchAll(IMPORT_RE)) {
    const spec = match[1]
    const deep = spec.match(/^@\/features\/([^/]+)\/(.+)$/)
    if (deep && !isGeneratedRegistry) {
      report(file, lineOf(code, match.index), 'G1', `deep feature import: ${spec}`)
    }
    if (spec.startsWith('@/app') && inFeature) {
      report(file, lineOf(code, match.index), 'G2', `feature imports app: ${spec}`)
    }
    if (spec.startsWith('@/features') && /^(services|shared|lib)\//.test(rel)) {
      report(file, lineOf(code, match.index), 'G10', `foundation imports feature: ${spec}`)
    }
    if (submodule === 'model' && spec.startsWith('@/services')) {
      report(file, lineOf(code, match.index), 'G3', `model imports services: ${spec}`)
    }
    if (submodule === 'model' && /^@\/features\/[^/]+\/(ui|hooks|api)(\/|$)/.test(spec)) {
      report(file, lineOf(code, match.index), 'G3', `model imports sibling layer: ${spec}`)
    }
    if (submodule === 'ui' && spec.startsWith('@/services')) {
      report(file, lineOf(code, match.index), 'G3', `ui imports services directly: ${spec}`)
    }
    if (submodule === 'model' && (spec === 'react' || spec.startsWith('react-'))) {
      report(file, lineOf(code, match.index), 'G3', 'model imports React')
    }
  }

  // G39 跨 feature 深引用（§7.3 / §7.12「禁止深层路径」）：跨域依赖必须经 feature 门面出口。
  // 三种形态同一口径：静态别名深路径由既有 G1 报告（不重复报），此处补动态别名与相对跨 feature 两种形态。
  if (!isGeneratedRegistry) {
    for (const match of code.matchAll(DYNAMIC_IMPORT_RE)) {
      const spec = match[2]
      if (FEATURE_DEEP_ALIAS_RE.test(spec)) {
        report(file, lineOf(code, match.index), 'G39', `跨 feature 深引用（动态 import）：${spec}（跨域只经门面 @/features/<x>）`)
        continue
      }
      const deep = deepFeatureTarget(file, spec, featureName)
      if (deep) {
        report(file, lineOf(code, match.index), 'G39', `深路径引用（动态 import 相对路径）：${spec} → features/${deep.feature}/${deep.sub}（feature 内部路径只经门面 @/features/<x>）`)
      }
    }
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      const deep = deepFeatureTarget(file, spec, featureName)
      if (deep) {
        report(file, lineOf(code, match.index), 'G39', `深路径引用（相对路径）：${spec} → features/${deep.feature}/${deep.sub}（feature 内部路径只经门面 @/features/<x>）`)
      }
    }
  }

  // G40 `shared/` 不得声明端口轴（§7.1 / §7.13）：端口轴真源在 `foundation/<axis>/ports.ts`。
  if (rel.startsWith('shared/')) {
    for (const decl of findPortAxisDeclarations(code, rel)) {
      const message = `shared/ 不得声明端口轴：${decl.name}（${decl.kind}）；端口轴真源在 foundation/<axis>/ports.ts，shared/ 只许 React 注入接线与注册表`
      if (decl.level === 'hard') report(file, decl.line, 'G40', message)
      else observe(file, decl.line, 'G40a', message)
    }
  }

  // G4 IO 名册（features 全域）
  if (inFeature) {
    for (const [pattern, label] of IO_PATTERNS) {
      const line = findLine(code, pattern)
      if (line !== -1) report(file, line, 'G4', `IO in features: ${label}`)
    }
  }

  // G5 模块级 t() / translate()
  const translateLine = findLine(code, /\btranslate\s*\(\s*['"`]/)
  if (translateLine !== -1) report(file, translateLine, 'G5', 'use t() from @/i18n, not translate()')
  lines.forEach((line, index) => {
    if (/^(?:export\s+)?(?:const|let|var)\s+[\w{[\]}:,\s]+\s*=\s*(?:t|translate)\s*\(/.test(line.trim())) {
      report(file, index + 1, 'G5', 'module-level translation call')
    }
    if (/^(?:t|translate)\s*\(/.test(line.trim())) {
      report(file, index + 1, 'G5', 'top-level translation call')
    }
  })

  // G6 硬编码中文（测试文件不渲染 UI，中文用例名放行；装配层 app/ 与业务域同规则）
  const isTest = /\.test\.(ts|tsx)$/.test(rel)
  if ((inFeature || rel.startsWith('app/')) && !isMessages && !isTest) {
    const cjk = /[\u4e00-\u9fff]/
    lines.forEach((line, index) => {
      if (cjk.test(line)) report(file, index + 1, 'G6', 'hardcoded CJK outside messages/')
    })
  }

  // G37 禁轮询：进度 / 状态变化消费 eventbus / SSE 订阅，不做定时拉取（测试文件跳过）。
  if (!isTest) {
    if (!POLLING_TIMER_ROSTER.has(rel)) {
      const intervalLine = findLine(code, SET_INTERVAL_RE)
      if (intervalLine !== -1) report(file, intervalLine, 'G37', `setInterval ${POLLING_MESSAGE}`)
    }
    const refetchLine = findLine(code, REFETCH_INTERVAL_RE)
    if (refetchLine !== -1) report(file, refetchLine, 'G37', `refetchInterval ${POLLING_MESSAGE}`)
    const recursiveLine = findRecursiveSetTimeout(code)
    if (recursiveLine !== -1) report(file, recursiveLine, 'G37', `自递归 setTimeout ${POLLING_MESSAGE}`)
  }

  // G7 门面只再导出
  if (isFacade) {
    const remainder = code
      .replace(/export\s+(?:type\s+)?(?:\*|\{[\s\S]*?\})\s+from\s+['"][^'"]+['"]\s*;?/g, '')
      .trim()
    if (remainder.length > 0) {
      report(file, 1, 'G7', `facade has non-export code: ${remainder.slice(0, 80)}`)
    }
  }

  // G9 i18n key 字面量
  if (messageKeys) {
    for (const match of code.matchAll(/\bt\(\s*(['"`])([^'"`]*)\1/g)) {
      const key = match[2]
      const quote = match[1]
      const line = lineOf(code, match.index)
      if (quote === '`') report(file, line, 'G9', `template literal i18n key: ${key}`)
      else if (!messageKeys.has(key)) report(file, line, 'G9', `unknown i18n key: ${key}`)
    }
  }

  // G12–G15 设计系统纪律（测试文件不渲染 UI，允许断言里出现色值）
  if (!isTest) {
    for (const [pattern, label] of COLOR_LITERAL) {
      const line = findLine(code, pattern)
      if (line !== -1) report(file, line, 'G12', `hardcoded color (${label}); use --bc-* / --canvas-* token`)
    }
    const paletteLine = findLine(code, PALETTE_CLASS)
    if (paletteLine !== -1) report(file, paletteLine, 'G13', 'Tailwind palette class; use semantic token utilities')
    const monoLine = findLine(code, PALETTE_MONO)
    if (monoLine !== -1) report(file, monoLine, 'G13', 'Tailwind palette class; use semantic token utilities')
    for (const [pattern, label, owner] of THEME_OWNERSHIP) {
        if (rel === owner) continue
        const line = findLine(code, pattern)
        if (line !== -1) {
          report(file, line, 'G14', `${label} outside ${owner || '任何文件（禁止）'}`)
        }
      }
    for (const problem of undeclaredTokenRefs(code, declaredTokens)) {
      report(file, 0, 'G15', problem)
    }
    for (const problem of undeclaredRuntimeVars(code)) {
      report(file, 0, 'G15b', problem)
    }
    // W4 no-hardcoded-type：字号/行高必须走 token（--fs-* / --lh-*）或语义类。
    for (const [pattern, label] of HARDCODED_TYPE) {
      const line = findLine(code, pattern)
      if (line !== -1) {
        report(file, line, 'no-hardcoded-type', `硬编码排版（${label}）：改用 --fs-* / --lh-* token 或语义类 text-body/text-label`)
      }
    }
    // G34–G36 可见性：禁用整钮压暗 / 显式底+字对比度 / 整层 opacity 压字（只看 .tsx className 字符串）。
    if (visibilityPalette !== null && rel.endsWith('.tsx')) {
      for (const problem of checkVisibility(code, visibilityPalette)) {
        report(file, problem.line, problem.rule, problem.message)
      }
    }
  }

  // G17 帧调度单点（canvas）：rAF 只允许出现在 hooks/use-frame-scheduler.ts（设计 D2）。
  if (!isTest && rel.startsWith('features/canvas/') && rel !== 'features/canvas/hooks/use-frame-scheduler.ts') {
    const rafLine = findLine(code, /\b(?:requestAnimationFrame|cancelAnimationFrame)\b/)
    if (rafLine !== -1) {
      report(
        file,
        rafLine,
        'G17',
        'rAF outside features/canvas/hooks/use-frame-scheduler.ts：帧任务统一走 use-frame-scheduler',
      )
    }
  }

  // G18 双通道依赖方向（canvas）：viewport-controller 只依赖 ./viewport 与 ./geometry（设计 §3.1 / D8）。
  if (rel === 'features/canvas/model/viewport-controller.ts') {
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (!/^\.\/(?:viewport|geometry)$/.test(spec)) {
        report(
          file,
          lineOf(code, match.index),
          'G18',
          `viewport-controller 越界依赖 ${spec}：只允许 ./viewport、./geometry（视口/交互通道不得碰数据通道）`,
        )
      }
    }
  }

  // G19 跨域门面纯度（§7.12 ①）：生产文件值导入其它 feature 门面（`@/features/<other>` 或跨域相对路径）。
  // 深路径 `@/features/<other>/<sub>` 归 G1 管，这里只判门面级导入与跨域相对路径。
  if (inFeature && !isTest) {
    for (const match of code.matchAll(VALUE_IMPORT_RE)) {
      const clause = match[1]
      const spec = match[2]
      let targetFeature = null
      if (spec.startsWith('@/features/')) {
        const facade = spec.match(/^@\/features\/([^/]+)$/)
        if (!facade) continue // 深路径由 G1 报告
        const other = facade[1]
        if (other === featureName) continue
        targetFeature = other
      } else if (spec.startsWith('.')) {
        const resolved = resolve(dirname(file), spec)
        const targetRel = relative(scanRoot, resolved).split(sep).join('/')
        const cross = targetRel.match(/^features\/([^/]+)\//)
        if (!cross || cross[1] === featureName) continue
        targetFeature = cross[1]
      } else {
        continue
      }

      // 默认导入 / 命名空间导入不解析落点 → 硬判。
      const defaultBinding = /^\s*[A-Za-z_$][\w$]*\s*(,|$)/.test(clause)
      const namespaceBinding = /^\s*\*\s+as\s+/.test(clause)
      if (defaultBinding || namespaceBinding) {
        report(file, lineOf(code, match.index), 'G19', `跨域默认/命名空间导入 ${spec}：门面边只放行对方 model 的纯值/纯类型引用`)
        continue
      }
      const names = clause
        .replace(/[{}]/g, '')
        .split(',')
        .map((raw) => raw.replace(/^\s*type\s+/, '').split(/\s+as\s+/)[0].trim())
        .filter(Boolean)
      const map = facadeExportMap(scanRoot, targetFeature)
      for (const name of names) {
        const sourceSpec = map.get(name)
        if (!sourceSpec) {
          report(file, lineOf(code, match.index), 'G19', `跨域值导入 ${name}：解析不到对方门面再导出（${spec}）`)
          continue
        }
        const layer = layerOfSpec(sourceSpec)
        if (layer !== 'model') {
          report(file, lineOf(code, match.index), 'G19', `跨域值导入 ${name} 落在对方 ${layer ?? '门面'} 层（${sourceSpec}）；门面边只放行 model 纯值/纯类型`)
        }
      }
    }
  }

  // G21 端口类型纯洁：端口声明文件的 import 必须是本域相对路径（`./` / `../` 且不出本域）。
  if (isPortDeclarationFile(rel, code)) {
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (spec.startsWith('@/')) {
        report(file, lineOf(code, match.index), 'G21', `端口文件引入别域/服务/后端类型：${spec}（端口只收本域自有类型）`)
        continue
      }
      if (!spec.startsWith('.')) {
        report(file, lineOf(code, match.index), 'G21', `端口文件引入第三方包：${spec}（端口只收本域自有类型）`)
        continue
      }
      const resolved = resolve(dirname(file), spec)
      const relRes = relative(scanRoot, resolved).split(sep).join('/')
      if (!relRes.startsWith(`features/${featureName}/`)) {
        report(file, lineOf(code, match.index), 'G21', `端口类型逃逸本域：${spec}`)
      }
    }
  }

  // G25 适配器落点：hooks/ui/model/messages 禁直连 services；api 仅 services/api 线合同。
  if (inFeature && !isTest && submodule) {
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (!spec.startsWith('@/services')) continue
      if (submodule === 'api') {
        if (!spec.startsWith('@/services/api/')) {
          report(file, lineOf(code, match.index), 'G25', `api 层引入非线合同 services：${spec}（api 只允许 @/services/api/* 适配器）`)
        }
      } else {
        report(file, lineOf(code, match.index), 'G25', `${submodule} 层直连 services：${spec}（适配器只落 app/ 与 services/api 线合同）`)
      }
    }
  }

  // G28 foundation 不反向依赖（§7.13）：基础包不得引用 features/capabilities/app/shared/services。
  if (rel.startsWith('foundation/') && !isTest) {
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (FOUNDATION_FORBIDDEN_PREFIX.some((re) => re.test(spec))) {
        report(file, lineOf(code, match.index), 'G28', `foundation 反向依赖 ${spec}：基础包只允许内部相对 / @/foundation/* 与第三方纯包`)
      }
    }
  }

  // G29 capabilities 方向 + 包间禁互引实现（§7.13）。
  if (rel.startsWith('capabilities/') && !isTest) {
    const ownCap = rel.match(/^capabilities\/([^/]+)/)?.[1]
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (CAPABILITY_FORBIDDEN_PREFIX.some((re) => re.test(spec))) {
        report(file, lineOf(code, match.index), 'G29', `capability 包引入业务/装配/服务/共享包：${spec}（能力包不夹带业务域语义）`)
        continue
      }
      const cross = spec.match(/^@\/capabilities\/([^/]+)/)
      if (cross && ownCap && cross[1] !== ownCap) {
        // 跨包 import type 放行（合同形状复用）；值导入实现即红，协作经 app/ 装配注入。
        if (!/^import\s+type\b/.test(match[0])) {
          report(file, lineOf(code, match.index), 'G29', `跨能力包实现引用 ${spec}：能力包间不互引实现，协作经 app/ 装配注入`)
        }
      }
    }
  }

  // G30 capabilities 禁 JSX / 组件 / 状态仓（§7.13）。
  if (rel.startsWith('capabilities/') && !isTest) {
    if (rel.endsWith('.tsx')) {
      report(file, 0, 'G30', 'capability 包不得含 .tsx 文件：能力包无视图职责，组件归 features/ui 与 app/')
    }
    for (const match of code.matchAll(IMPORT_RE)) {
      const spec = match[1]
      if (spec === 'react' || spec.startsWith('react-')) {
        report(file, lineOf(code, match.index), 'G30', `capability 包引入 React：${spec}（能力包无组件 / 状态仓职责）`)
      }
    }
    if (rendersJsx(rel, code)) {
      report(file, 0, 'G30', 'capability 包出现 JSX 语法；视图归 features/ui 与 app/')
    }
    const storeLine = findLine(code, /\b(?:createStore|create)\s*(?:<[^>]*>)?\s*\(/)
    if (storeLine !== -1) {
      report(file, storeLine, 'G30', 'capability 包出现状态仓创建；真源归 features/model，能力包只做合同与翻译')
    }
  }

  // G51 单一 URL 链路：能力包只写后端相对路径，/api 前缀由装配层 baseUrl 统一注入；
  // 装配层只用 createCapabilityRuntime()（VITE_API_BASE），不再有第二套 origin runtime。
  if (!isTest) {
    if (/^capabilities\/[^/]+\/adapter\.ts$/.test(rel)) {
      const apiPrefixLine = findLine(code, /['"`]\/api(?:['"`]|\/)/)
      if (apiPrefixLine !== -1) {
        report(
          file,
          apiPrefixLine,
          'G51',
          '能力包 adapter 硬编码 /api 前缀：路径应写后端相对路径，/api 由装配层 baseUrl 统一拼出',
        )
      }
    }
    if (rel.startsWith('app/adapters/')) {
      const originLine = findLine(code, /\bcreateOriginCapabilityRuntime\b|\bbaseUrl\s*:\s*['"`]['"`]/)
      if (originLine !== -1) {
        report(
          file,
          originLine,
          'G51',
          '装配层出现第二套 origin runtime / 空 baseUrl：统一 createCapabilityRuntime() 注入 VITE_API_BASE',
        )
      }
    }
    const originEnvLine = findLine(code, /\bVITE_API_ORIGIN\b/)
    if (originEnvLine !== -1) {
      report(file, originEnvLine, 'G51', 'VITE_API_ORIGIN 已退场：URL 前缀唯一真源是 VITE_API_BASE')
    }
  }

  // G31 feature 不直连能力包实现（§7.13）：仅 import type 引用合同/端口类型放行。
  if (inFeature && !isTest) {
    for (const match of code.matchAll(VALUE_IMPORT_RE)) {
      const spec = match[2]
      let capSpec = null
      if (spec.startsWith('@/capabilities/')) {
        capSpec = spec
      } else if (spec.startsWith('.')) {
        const resolved = resolve(dirname(file), spec)
        const relRes = relative(scanRoot, resolved).split(sep).join('/')
        if (relRes.startsWith('capabilities/')) capSpec = relRes
      }
      if (capSpec) {
        report(file, lineOf(code, match.index), 'G31', `feature 直连能力包实现 ${capSpec}：只允许 import type 引用合同/端口类型，实现经 app/ 装配注入`)
      }
    }
  }

  // G32 浏览器 / 设备 API 落点：未登记 roster 的生产文件命中即红（测试文件跳过）。
  if (!isTest && /^(features|shared|capabilities|foundation)\//.test(rel) && !DEVICE_API_ROSTER.has(rel)) {
    for (const [pattern, label] of DEVICE_API_PATTERNS) {
      const line = findLine(code, pattern)
      if (line !== -1) {
        report(file, line, 'G32', `浏览器/设备 API 落点越界：${label}；只允许落 foundation/device 唯一适配器或已登记的单域私有观测名册`)
      }
    }
  }

  // G20 端口文件落点（advisory）：端口声明出现在 model/ports.ts 之外。
  if (inFeature && !isTest) {
    const portLayer = rel.match(PORT_AREA_RE)?.[1]
    if (portLayer && portLayer !== 'model') {
      observe(file, 1, 'G20', `端口声明落在 ${rel}，约定落点是 ${PORT_AREA_HOME_HINT}（评审归位）`)
    }
  }

  // G22a / G22b / G24 / G24b 端口签名观测（advisory，不判红；扫描范围 = 端口声明区，见 PORT_AREA_RE）。
  if (isPortDeclarationFile(rel, code)) {
    for (const iface of parseInterfaces(code)) {
      const ifaceMethods = extractMethods(iface.body)
      const hasRegularMethods = ifaceMethods.some((m) => !CROSS_AXIS_RE.test(m.name))
      for (const method of ifaceMethods) {
        const line = iface.startLine + method.line
        if (CROSS_AXIS_RE.test(method.name) && hasRegularMethods) {
          observe(
            file,
            line,
            'G22b',
            `端口 ${iface.name}.${method.name} 与其它轴方法同接口（命中跨轴动作词），评审是否应拆到独立导航/引用端口或 app 注入回调`,
          )
        }
        const writeVerb = WRITE_VERB_RE.test(method.name)
        if (isPromiseBoolean(method.returnType) || (isPromiseNullUnion(method.returnType) && writeVerb)) {
          observe(
            file,
            line,
            'G24',
            `写操作 ${iface.name}.${method.name} 返回含糊类型 ${method.returnType}；应返回判别联合 / 分类错误类型`,
          )
        } else if (isPromiseNullUnion(method.returnType) && !writeVerb) {
          observe(
            file,
            line,
            'G24b',
            `读方法 ${iface.name}.${method.name} 返回 ${method.returnType}；评审区分实体缺失与请求失败`,
          )
        }
      }
      const availIndex = iface.body.split(/\r?\n/).findIndex((l) => /^\s*available\s*:\s*boolean\b/.test(l))
      if (availIndex !== -1) {
        observe(file, iface.startLine + 1 + availIndex, 'G22a', `端口 ${iface.name} 整域 available: boolean；可用性应按能力轴表达`)
      }
    }
  }

  // G23 / G26 / G27 feature 内路由耦合与名册外 IO 观测（跳过测试文件）。
  if (inFeature && !isTest) {
    for (const match of code.matchAll(IMPORT_RE)) {
      if (match[1] === 'react-router-dom' || match[1] === 'react-router') {
        observe(file, lineOf(code, match.index), 'G23', `feature 引入路由库 ${match[1]}；导航归 app/ 装配层，经注入回调消费`)
      }
    }
    for (const [pattern, label] of ROUTE_SYMBOL_PATTERNS) {
      const line = findLine(code, pattern)
      if (line !== -1) observe(file, line, 'G23', `feature 直读路由耦合 ${label}`)
    }
    for (const [pattern, label] of IO_OBSERVE_PATTERNS) {
      const line = findLine(code, pattern)
      if (line !== -1) {
        observe(file, line, 'G26', `名册外 IO：${label}（待非 canvas 同源原语改走 foundation/device、canvas owner 清理（FE712-11）后随 G32 升硬判）`)
      }
    }
    const themeLine = findLine(code, THEME_READ_PATTERN)
    if (themeLine !== -1) observe(file, themeLine, 'G27', '直读主题态 class；应经 theme-provider 订阅（待 canvas owner 清理（FE712-11）后升硬判）')
  }

  // G16 单一职责：按"对"判职能混用，不按行数判（AGENTS.md §7.10）
  if (!isTest && !isMessages) {
    const layer = layerOf(rel)
    const hasJsx = rendersJsx(rel, code)

    if (hasJsx) {
      for (const group of JSX_FORBIDDEN) {
        if (group.require && !group.require.every((pattern) => pattern.test(code))) continue
        for (const [pattern, label] of group.patterns) {
          const line = findLine(code, pattern)
          if (line !== -1) {
            report(file, line, 'G16', `${group.label}（${label}）：${group.hint}`)
            break
          }
        }
      }
    }

    // 一层一文件：messages 只放文案；hooks 不得反向 import ui；ui 不得直取 model 写函数。
    if (layer === 'messages') {
      for (const match of code.matchAll(IMPORT_RE)) {
        const spec = match[1]
        if (!/(?:^|\/)messages(?:\/|$)/.test(spec)) {
          report(file, lineOf(code, match.index), 'G16', `messages 层引入非文案模块：${spec}`)
        }
      }
    }
    if (layer === 'hooks') {
      for (const match of code.matchAll(IMPORT_RE)) {
        const spec = match[1]
        if (/(?:^|\/)ui(?:\/|$)/.test(spec)) {
          report(file, lineOf(code, match.index), 'G16', `hooks 反向 import ui：${spec}`)
        }
      }
    }
    if (layer === 'ui') {
      for (const match of code.matchAll(NAMED_IMPORT_RE)) {
        if (!MODEL_LAYER_SPEC.test(match[2])) continue
        for (const raw of match[1].split(',')) {
          const name = raw.replace(/^\s*type\s+/, '').split(/\s+as\s+/)[0].trim()
          if (!name) continue
          // 读投影 selector 是约定放行项；其余按“导出函数体是否写状态”判，解析不到再退回写动词前缀兜底。
          if (/^select[A-Z]/.test(name)) continue
          const mutates = modelExportMutates(scanRoot, file, match[2], name)
          const isWrite = mutates === null ? MODEL_WRITE_FN.test(name) : mutates
          if (isWrite) {
            report(
              file,
              lineOf(code, match.index),
              'G16',
              `ui 直接取 model 写函数 ${name}（读投影 selector 可以，写要走 hook）`,
            )
          }
        }
      }
    }

    // api/ 只做线格式适配：值 import 业务 model/规则即红（type-only 放行，§2.1 按依赖方向判）。
    // 相对 `../model/` 是本 feature 的 wire↔model 适配契约（http-transport.ts），不算业务规则。
    if (layer === 'api') {
      for (const match of code.matchAll(VALUE_IMPORT_RE)) {
        if (!MODEL_ALIAS_SPEC.test(match[2]) || !hasValueBinding(match[1])) continue
        report(
          file,
          lineOf(code, match.index),
          'G16',
          `api 层夹带业务规则：值 import ${match[2]}（api 只做线格式适配，业务规则归 model/规则层）`,
        )
        break
      }
    }

    // 页面装配只做装配：路由 / Provider / 布局槽位。删掉 reason 计数（§2.1 不按数字判），
    // 保留"校验/取数"结构项，补"import features 内部路径"职能混用判据（门面放行）。
    if (isPageAssembly(rel)) {
      const schemaLine = findLine(code, /\bz\.(?:object|array|union)\s*\(/)
      const persistLine = findLine(code, /\b(?:fetch|localforage|localStorage)\b/)
      let line = schemaLine !== -1 ? schemaLine : persistLine
      let cause = schemaLine !== -1 ? 'zod 校验' : persistLine !== -1 ? '取数/持久化' : ''
      if (line === -1) {
        for (const match of code.matchAll(IMPORT_RE)) {
          if (!FEATURE_DEEP_SPEC.test(match[1])) continue
          line = lineOf(code, match.index)
          cause = `import features 内部路径 ${match[1]}`
          break
        }
      }
      if (line !== -1) {
        report(file, line, 'G16', `页面装配文件夹带业务规则（${cause}）：只经门面 @/features/<x> 装配，校验/取数归 services 与 hooks`)
      }
    }

    // 多个取数入口：§2.1 的"第二个同类项"只作信号，不作硬门 —— 降级为观测警告。
    // 结构判据：同文件出现两个不同来源模块的取数 hook import（= 两条取数职责混写）。
    const hookSources = new Set()
    for (const match of code.matchAll(VALUE_IMPORT_RE)) {
      if (DATA_HOOK_RE.test(match[1])) hookSources.add(match[2])
    }
    if (hookSources.size >= 2) {
      warnings.push(
        `${rel}:0 ${hookSources.size} 个来源模块导入取数 hook，通常意味着两条取数职责混写（${[...hookSources].join('、')}），评审确认是否拆成独立文件/hook；仅观测不判红`,
      )
    }

    // declaration-mirror：字段声明清单唯一来源是后端生成物，本文件只许适配。
    // 判据两条：必须 import ./generated/node-declarations.json；文件内不得出现 `path: '<字面量>'`
    // （出现即说明又手写了一份 key↔path 清单）。夹具见 scripts/fixtures/violations/src/features/alpha/model/field-declarations.ts。
    if (/(?:^|\/)features\/[^/]+\/model\/field-declarations\.ts$/.test(rel)) {
      if (!/from\s+['"]\.\/generated\/node-declarations\.json['"]/.test(code)) {
        report(
          file,
          0,
          'declaration-mirror',
          '字段声明必须 import ./generated/node-declarations.json（清单来自 modules/canvas/node，禁止手写第二份）',
        )
      }
      const literalPath = findLine(code, /path:\s*['"]/)
      if (literalPath !== -1) {
        report(
          file,
          literalPath,
          'declaration-mirror',
          "出现 path: '<字面量>' 说明又手写了字段清单；改成后端声明 + 重生成生成物",
        )
      }
    }

    // declaration-mirror（控件/标签侧）：面板"用什么控件、显示什么"也必须来自声明。
    // 判据一：出现 `canvas.nodePanel.field.*` 这类 key→文案映射表（= 第二份字段清单）；
    // 判据二：出现 `field.key === '<声明字段名>'` 这类按字段名分派（控件/分区应由 control / domain 决定）。
    // 夹具见 scripts/fixtures/violations/src/features/beta/{model,ui}/。
    if (/(?:^|\/)features\/[^/]+\/(?:model|ui)\//.test(rel)) {
      const mirroredLabel = findLine(code, /canvas\.nodePanel\.field\./)
      if (mirroredLabel !== -1) {
        report(
          file,
          mirroredLabel,
          'declaration-mirror',
          '字段标签必须走约定 canvas.field.<key>（i18n:gen 对照声明校验）；禁 key→文案映射表',
        )
      }
      const dispatched = findDeclaredKeyComparison(code, DECLARED_FIELD_KEYS)
      if (dispatched !== -1) {
        report(
          file,
          dispatched,
          'declaration-mirror',
          '按声明字段名字面量分派（控件/分区必须从声明的 control / domain 派生，不许前端二次判断字段名）',
        )
      }
      const acceptTable = findHandwrittenSlotAccept(code)
      if (acceptTable !== -1) {
        report(
          file,
          acceptTable,
          'declaration-mirror',
          '手写槽位接受关系表（第二份清单）：Accept / offers 只能从生成物派生（slotDeclarationFor / acceptsSlotKind / offeredKindOfType）',
        )
      }
      const typeDispatched = findDeclaredTypeComparison(code, DECLARED_NODE_TYPES)
      if (typeDispatched !== -1) {
        report(
          file,
          typeDispatched,
          'declaration-mirror',
          '按节点类型字面量分派（类型行为必须从生成物/注册表描述派生，不许前端 node.type === ... 二次判断类型）',
        )
      }
    }
    // handwritten-limit-mirror：跨端数值清单（限额表）的唯一真源是后端生成物。
    // 形态判据：源文件里出现「生成物派生键名 → 字面量数值」的对象属性赋值 = 手写了第二份清单。
    // 生成物本体（*.json）与 generated/** 下的任何文件不算（那里就是真源，不是副本）。
    if (!/(?:^|\/)generated\//.test(rel) && CROSS_END_LIMIT_KEYS.size > 0) {
      const mirror = findHandwrittenLimitAssignments(source, CROSS_END_LIMIT_KEYS)
      if (mirror !== null) {
        const artifact = CROSS_END_LIMIT_KEYS.get(mirror.key)
        report(
          file,
          lineOf(source, mirror.index),
          'handwritten-limit-mirror',
          `手写跨端数值清单（第二份清单）：键名 ${mirror.key} 被赋成字面量数值；` +
            `真源在后端生成物 ${artifact.path}，改用该生成物（import 后适配），禁止前端硬写数值`,
        )
      }
    }

    // 疑似第二套规则表：只警告不判红（§2.1 显式举例 + 性质解释）。
    // `>= 3` 是触发评审的观测阈值，不是判红线：出现第二张常量表通常意味着第二套规则，
    // 评审确认是否为同一张表的分区（有可能只是几条几何常数）。
    const tableExports = countOf(code, /export\s+const\s+[A-Z][A-Z0-9_]*\s*(?::[^=]+)?=\s*[[{]/g)
    if (tableExports >= 3) {
      warnings.push(
        `${rel}:0 观测到 ${tableExports} 张常量表（评审阈值 3，非判红线）：出现第二张常量表通常意味着第二套规则（工具/快捷键/默认值），评审确认是否为同一张表的分区`,
      )
    }
  }

  // G16 规模：只记账，循环结束后统一出报告（不判红）
  fileSizes.push({ file, rel, lines: rawLines.length, bytes: Buffer.byteLength(source, 'utf8') })

  // G48 生产文件行数观测（advisory，不判红）：生成物 / 测试 / spec 夹具除外。
  if (!sizeScanExcluded(rel) && rawLines.length > SIZE_OBSERVE_LINES) {
    observe(
      file,
      0,
      'G48',
      `手写生产文件 ${rawLines.length} 行，超过 ${SIZE_OBSERVE_LINES} 行观测线（advisory，不判红）：评审解释承担了几条不变量 / 能力轴，必要时按轴拆分`,
    )
  }
}

/**
 * G8 目录名黑名单（唯一真源：一份声明、同一批目录名）。
 *
 * 每条带作用域，判的是目录名的语义（技术分层桶 / 共享桶），不是放置位置：
 *   - `root`：只在域根 / 包根（锚点目录的直接子目录）禁——技术分层桶；
 *   - `any`：域根 / 包根与子包内任意深度都禁——共享桶。
 *
 * 锚点集合（真实域根 / 包根）不是硬编码的域名清单：它从「前端分层位置登记」`SRC_LAYERS`
 * 派生——`features/` 与 `capabilities/` 的每个一级子目录各算一个域根 / 包根（扫描派生），
 * 另加**显式登记**的 `app/auth-scene/`（AGENTS.md §7.12 把它与 13 个域同等看待）。
 *
 * 架构自身登记的分层位置（`shared/` `services/` `lib/` `foundation/` `i18n/` `styles/`
 * `app/` `capabilities/`）**不按目录名判红**——理由是「架构认这个位置」，
 * 不是「它碰巧叫 shared」。这与「豁免」性质不同：豁免是明知违规仍放过，
 * 登记是「这个位置在架构里有名字、有职责」，因此它根本不是违规候选。
 *
 * 口径来源（与后端 G5 同形）：根 `AGENTS.md §6`「目录黑名单（后端）= 域根无技术分层目录；
 * 子包内无 shared / common / pkg / utils；递归任意深度扫描」，
 * `docs/design/gen2/domain-package-discipline-2026-12-14.md`「域根无 domain/application/adapters/ports/
 * shared/common/pkg/utils；子包内无 shared/common/pkg/utils」。
 *
 * 前端不照抄后端的目录名清单：前端域内合法存在 `model/axes/`（一轴一文件的端口声明目录形态，
 * 见 G21 注释与 `PORT_AREA_NAMES` 登记）与 `model/run-request/`（不变量目录：运行请求轴，取自
 * 本域自有声明类型；原 `model/adapters/` 形态目录已消名，见提交 3240c816b）——这两个目录名都
 * 不在八个黑名单名里，故任意深度都不判红。
 * 判据只依赖「黑名单名集合 + 作用域 + 锚点集合」三层声明，不依赖任何域内具体目录名——
 * 别的域再消名（换不变量目录名）不需要改守卫。
 *
 * 递归的意义：把共享桶目录拆进子目录不得成为免检通道（同 §10.2「拆分不得降低检查覆盖」）。
 */
const FORBIDDEN_DIRS = [
  { name: 'domain', scope: 'any', kind: 'layer-bucket' },
  { name: 'application', scope: 'any', kind: 'layer-bucket' },
  { name: 'adapters', scope: 'any', kind: 'layer-bucket' },
  { name: 'ports', scope: 'any', kind: 'layer-bucket' },
  { name: 'shared', scope: 'any', kind: 'shared-bucket' },
  { name: 'common', scope: 'any', kind: 'shared-bucket' },
  { name: 'pkg', scope: 'any', kind: 'shared-bucket' },
  { name: 'utils', scope: 'any', kind: 'shared-bucket' },
]

/**
 * 前端分层位置登记（唯一真源：`web/src/` 下一级目录清单）。
 *
 * 这一份声明同时派生两件事，**不手抄两份**：
 *  - G41 顶层分层清单：`web/src/` 下一级目录必须命中本清单，清单外即红
 *    （新增顶层目录不得绕过全部 G8 检查）；
 *  - G8 锚点集合（真实域根 / 包根）：`role: 'domain-root-parent'` 的层，其每个一级子目录
 *    各算一个域根 / 包根（扫描派生，不硬编码域名个数）；`explicitAnchors` 是**显式登记**的
 *    域根（AGENTS.md §7.12 把 `app/auth-scene/` 与 13 个域同等看待）。
 *  - `registeredAssemblyDirs`：该层**登记**的装配位置目录名（`app/adapters/`——AGENTS.md §7.12
 *    定 app/ 是适配器唯一落点）。登记 ≠ 豁免：登记是「架构认这个位置」，豁免是「明知违规仍放过」。
 *
 * `status: 'pending-decision'` = **显式登记为待裁定层**。这**不是 baseline 豁免**：豁免是
 * 「明知违规仍放过」，这里是「归属尚未裁决，故登记进清单（不判红），并每轮 observe 一次让待裁定
 * 状态保持可见」。机制保留：将来别的层进入待裁定状态时，在本清单登记即可。
 * 当前清单里没有待裁定层——`contracts/` 已裁定归并 drama 域并随该层一起移除；
 * 谁再新建 `contracts/`，会被 G41 当成「清单外顶层目录」判红（无豁免）。
 */
const SRC_LAYERS = [
  {
    name: 'app',
    status: 'registered',
    note: '装配层（唯一认识全世界）',
    explicitAnchors: ['auth-scene'],
    // 登记（不是豁免）：AGENTS.md §7.12 定 app/ 是适配器唯一落点，故 app/adapters/ 是架构认的
    // 装配位置。登记 = 架构认这个位置（判定依据是位置合法性，不是目录名碰巧叫 adapters）；
    // 豁免 = 明知违规仍放过。app/ 不是 G8 的锚点根，该位置本就不在目录名黑名单的判定面内。
    registeredAssemblyDirs: ['adapters'],
  },
  {
    name: 'capabilities',
    status: 'registered',
    note: '能力包层（与后端 capability/* 同名同边界）',
    role: 'domain-root-parent',
  },
  { name: 'features', status: 'registered', note: '业务域层', role: 'domain-root-parent' },
  { name: 'foundation', status: 'registered', note: '基础包层（无业务语义）' },
  { name: 'i18n', status: 'registered', note: '运行时内核层' },
  { name: 'lib', status: 'registered', note: '纯函数 / 协议转换 / 设计 token' },
  { name: 'services', status: 'registered', note: 'wire 合同 + IO 能力名册' },
  { name: 'shared', status: 'registered', note: '无业务语义内核（端口 / 纯函数 / 注册表 / DTO）' },
  { name: 'styles', status: 'registered', note: '样式层' },
]

/** G41 顶层分层清单 + G8 锚点集合：均从 `SRC_LAYERS` 派生，各只声明一次。 */
const SRC_LAYER_NAMES = SRC_LAYERS.map((layer) => layer.name)
const SRC_LAYER_NAME_SET = new Set(SRC_LAYER_NAMES)

// G41：下一级目录必须属于已登记的分层清单（清单外即红：新增顶层不得绕过全部检查）。
if (existsSync(scanRoot)) {
  for (const entry of readdirSync(scanRoot)) {
    const child = join(scanRoot, entry)
    if (!statSync(child).isDirectory()) continue
    if (SRC_LAYER_NAME_SET.has(entry)) continue
    report(
      child,
      0,
      'G41',
      `顶层目录不在已登记分层清单：${entry}（下一级目录必须属于：${SRC_LAYER_NAMES.join(' / ')}）`,
    )
  }
}

// 待裁定层：显式登记的待裁定分层每轮 observe 一次（显式登记 ≠ baseline 豁免）。
for (const layer of SRC_LAYERS) {
  if (layer.status !== 'pending-decision') continue
  const dir = join(scanRoot, layer.name)
  if (!existsSync(dir) || !statSync(dir).isDirectory()) continue
  observe(
    dir,
    0,
    'G41a',
    `${layer.name}/ 是已显式登记的待裁定分层（${layer.note}）：显式登记 ≠ baseline 豁免`,
  )
}

// G8 锚点集合：全部真实域根 / 包根（扫描派生 + 显式登记）。
const g8AnchorRoots = []
for (const layer of SRC_LAYERS) {
  if (layer.role === 'domain-root-parent') {
    const parent = join(scanRoot, layer.name)
    if (!existsSync(parent)) continue
    for (const entry of readdirSync(parent)) {
      const dir = join(parent, entry)
      if (!statSync(dir).isDirectory()) continue
      g8AnchorRoots.push(dir)
    }
  }
  for (const explicit of layer.explicitAnchors ?? []) {
    const dir = join(scanRoot, layer.name, explicit)
    if (existsSync(dir) && statSync(dir).isDirectory()) g8AnchorRoots.push(dir)
  }
}

// G8 目录名黑名单：锚点根一层 + 子包内递归任意深度。
if (g8AnchorRoots.length > 0) {
  const forbiddenDirs = new Map(FORBIDDEN_DIRS.map((entry) => [entry.name, entry]))
  const walkForbiddenDirs = (dir, depth, anchorRel) => {
    for (const entry of readdirSync(dir)) {
      const child = join(dir, entry)
      if (!statSync(child).isDirectory()) continue
      const rule = forbiddenDirs.get(entry)
      if (rule && (depth === 0 || rule.scope === 'any')) {
        // 域根一层 = 域根技术分层目录；域内任意深度 = 技术分层桶名或共享桶名（depth≥2 不再免检）。
        let label = 'forbidden technical-layer directory'
        if (depth === 0) label = 'forbidden domain-root directory'
        else if (rule.kind === 'shared-bucket') label = 'forbidden shared-bucket directory'
        report(child, 0, 'G8', `${label}: ${entry}（锚点 ${anchorRel}）`)
        continue // 命中即不再深入（与后端 fs.SkipDir 同口径）
      }
      walkForbiddenDirs(child, depth + 1, anchorRel)
    }
  }
  for (const anchor of g8AnchorRoots) {
    const anchorRel = relative(scanRoot, anchor).split(sep).join('/')
    walkForbiddenDirs(anchor, 0, anchorRel)
  }
}

/* ---------- G42 生成镜像 eol 覆盖（advisory）：根 .gitattributes 是否漏配生成镜像 ---------- */

/**
 * 向上找含 `.gitattributes` 的祖先目录（仓库根）。
 * 从 webRoot 往上找，不写死层级数。
 */
function findRepoRoot(start) {
  let dir = start
  for (let depth = 0; depth < 6; depth += 1) {
    if (existsSync(join(dir, '.gitattributes'))) return dir
    const parent = dirname(dir)
    if (parent === dir) break
    dir = parent
  }
  return null
}

/** .gitattributes 模式 → 正则（`**` 跨目录、`*` 单段、`?` 单字符；前导 `/` 锚定到仓库根）。 */
function gitAttrPatternToRegExp(pattern) {
  let body = pattern
  let prefix = '^'
  if (body.startsWith('/')) body = body.slice(1)
  else if (!body.includes('/')) prefix = '(?:^|.*/)'
  let out = ''
  let i = 0
  while (i < body.length) {
    const ch = body[i]
    if (ch === '*' && body[i + 1] === '*') {
      if (body[i + 2] === '/') {
        out += '(?:.*/)?'
        i += 3
        continue
      }
      out += '.*'
      i += 2
      continue
    }
    if (ch === '*') {
      out += '[^/]*'
      i += 1
      continue
    }
    if (ch === '?') {
      out += '[^/]'
      i += 1
      continue
    }
    out += ch.replace(/[.+^${}()|[\]\\]/g, '\\$&')
    i += 1
  }
  return new RegExp(prefix + out + '$')
}

/** 根 .gitattributes 里「固定 LF」的规则（eol=lf 且按文本处理）。 */
function loadLfRules(repoRoot) {
  const file = join(repoRoot, '.gitattributes')
  if (!existsSync(file)) return null
  const rules = []
  for (const raw of readFileSync(file, 'utf8').split(/\r?\n/)) {
    const line = raw.trim()
    if (line === '' || line.startsWith('#')) continue
    const parts = line.split(/\s+/)
    const pattern = parts.shift()
    if (!pattern) continue
    if (!parts.includes('eol=lf')) continue
    if (parts.includes('-text')) continue
    const isText = parts.includes('text') || parts.some((attr) => attr.startsWith('text='))
    if (!isText) continue
    rules.push(gitAttrPatternToRegExp(pattern))
  }
  return rules
}

/** web/src 下真实存在的所有 `generated/` 目录（生成镜像落点）。 */
function collectGeneratedDirs(srcRoot) {
  const dirs = []
  const walkDirs = (dir) => {
    for (const entry of readdirSync(dir)) {
      const full = join(dir, entry)
      if (!statSync(full).isDirectory()) continue
      if (entry === 'generated') dirs.push(full)
      else walkDirs(full)
    }
  }
  if (existsSync(srcRoot)) walkDirs(srcRoot)
  return dirs
}

{
  const repoRoot = findRepoRoot(webRoot)
  if (repoRoot === null) {
    observe(webRoot, 0, 'G42', '仓库根 .gitattributes 未找到：无法核对生成镜像的行尾口径')
  } else {
    const rules = loadLfRules(repoRoot)
    const srcRoot = join(webRoot, 'src')
    for (const dir of collectGeneratedDirs(srcRoot)) {
      const uncovered = []
      const walkFiles = (current) => {
        for (const entry of readdirSync(current)) {
          const full = join(current, entry)
          if (statSync(full).isDirectory()) {
            walkFiles(full)
            continue
          }
          const relPath = relative(repoRoot, full).split(sep).join('/')
          if (!rules.some((rule) => rule.test(relPath))) uncovered.push(relPath)
        }
      }
      walkFiles(dir)
      if (uncovered.length > 0) {
        observe(
          dir,
          0,
          'G42',
          `生成镜像未被根 .gitattributes 的 eol=lf 规则覆盖：${uncovered.join('、')}` +
            '（Windows 上逐字节陈旧检查会误红；请在根 .gitattributes 补一条对应规则）',
        )
      }
    }
  }
}

/** 收集一个脚本目录下的仓库脚本（递归）；测试 / spec 夹具与生成物除外。 */
function collectScriptFiles(dir) {
  const out = []
  if (!existsSync(dir)) return out
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    const stat = statSync(full)
    if (stat.isDirectory()) {
      out.push(...collectScriptFiles(full))
      continue
    }
    if (sizeScanExcluded(name) || !SCRIPT_EXTENSIONS.has(extname(name))) continue
    out.push(full)
  }
  return out
}

{
  // G48 仓库脚本行数观测（advisory，不判红）：web/scripts/ 与仓库根 scripts/ 下的脚本，
  // 生成物 / 测试 / spec 夹具除外。Go 脚本由后端 arch 守卫的同一观测线覆盖。
  const scriptDirs = [join(webRoot, 'scripts')]
  const sizeRepoRoot = findRepoRoot(webRoot)
  if (sizeRepoRoot) scriptDirs.push(join(sizeRepoRoot, 'scripts'))
  for (const dir of scriptDirs) {
    for (const full of collectScriptFiles(dir)) {
      const body = readFileSync(full, 'utf8')
      const lines = body.split(/\r?\n/).length
      if (lines > SIZE_OBSERVE_LINES) {
        observe(
          full,
          0,
          'G48',
          `仓库脚本 ${lines} 行，超过 ${SIZE_OBSERVE_LINES} 行观测线（advisory，不判红）：评审解释承担了几条职责，必要时按轴拆分`,
        )
      }
    }
  }
}

{
  // G49 AGENTS.md 体积 / 历史标记观测（advisory，不判红）。路径默认取仓库根 AGENTS.md；
  // GUARD_AGENTS_MD 仅守卫自测注入夹具路径用。
  const docRepoRoot = findRepoRoot(webRoot)
  const agentsMdPath = process.env.GUARD_AGENTS_MD ?? (docRepoRoot ? join(docRepoRoot, 'AGENTS.md') : null)
  if (agentsMdPath && existsSync(agentsMdPath)) {
    const body = readFileSync(agentsMdPath, 'utf8')
    const bytes = Buffer.byteLength(body, 'utf8')
    if (bytes > AGENTS_MD_SIZE_LIMIT) {
      observe(
        agentsMdPath,
        0,
        'G49',
        `AGENTS.md 体积 ${bytes} 字节，超过 ${AGENTS_MD_SIZE_LIMIT} 字节（20KB）观测线（advisory，不判红）：施工摘要应收敛到设计定稿，历史快照留在归档`,
      )
    }
    body.split(/\r?\n/).forEach((line, index) => {
      const hash = AGENTS_MD_HASH_RE.exec(line)
      if (hash) {
        observe(
          agentsMdPath,
          index + 1,
          'G49',
          `第 ${index + 1} 行残留 40 位提交哈希 ${hash[0]}：施工摘要只留设计定稿，不带历史病灶快照`,
        )
      }
      if (line.includes(AGENTS_MD_LEGACY_MARK)) {
        observe(
          agentsMdPath,
          index + 1,
          'G49',
          `第 ${index + 1} 行残留「旧·病灶」历史标记：历史病灶事实应留在归档，不写进施工摘要`,
        )
      }
    })
  }
}

{
  // G45 跨文件消费核对（advisory，框架面落地中）：目录聚合的 registry 条目声明 filters 后，
  // config-list 必须消费该声明渲染；未声明 filters 时本块跳过（不算红）。
  const registryPath = join(scanRoot, ADMIN_REGISTRY_REL)
  const listPath = join(scanRoot, ADMIN_CONFIG_LIST_REL)
  const declaresFilters = adminConfigEntries.some((entry) => entry.filters)
  if (declaresFilters) {
    // 条目可能来自多个文件：报在首个声明 filters 的文件上（registry.ts 优先，保持既有报文落点）。
    const reportPath = existsSync(registryPath)
      ? registryPath
      : adminConfigEntries.find((entry) => entry.filters)?.file ?? registryPath
    if (!existsSync(listPath)) {
      observe(reportPath, 1, 'G45', 'registry 声明了 filters，但 config-list 渲染消费方不存在（筛选声明须由 config-list 消费）')
    } else {
      const listCode = stripComments(readFileSync(listPath, 'utf8'))
      if (!/\b\w*filters?\w*\b/i.test(listCode)) {
        observe(
          reportPath,
          1,
          'G45',
          'registry 声明了 filters，但 config-list 未消费该声明（筛选词表 / 列须从注册表派生渲染）',
        )
      }
    }
  }
}

function lineOf(text, index) {
  if (index === undefined) return 0
  return text.slice(0, index).split('\n').length
}

function findLine(text, pattern) {
  const lines = text.split(/\r?\n/)
  for (let index = 0; index < lines.length; index += 1) {
    if (pattern.test(lines[index])) return index + 1
  }
  return -1
}

/* ---------- G16 规模体检（纯报告：不设闸门，>400 行点名解释） ---------- */

// styles.css 不在 .ts/.tsx 遍历里，单独记账，保证报告能看见设计系统的体积走势。
if (existsSync(stylesFile)) {
  const source = readFileSync(stylesFile, 'utf8')
  fileSizes.push({
    file: stylesFile,
    rel: relative(webRoot, stylesFile).split(sep).join('/'),
    lines: source.split(/\r?\n/).length,
    bytes: Buffer.byteLength(source, 'utf8'),
  })
}

/** 行数只是体温计：超过 400 行的地方在评审里被点名"它承担了几条不变量"。 */
const SIZE_REVIEW_LINES = 400
const oversized = fileSizes.filter((entry) => entry.lines > SIZE_REVIEW_LINES)

function printSizeLeaderboard() {
  const top = [...fileSizes].sort((a, b) => b.bytes - a.bytes).slice(0, 10)
  console.log('[guard] top-10 最大文件（体检报告，不设闸）：')
  for (const entry of top) {
    const kb = (entry.bytes / 1024).toFixed(1)
    console.log(`  ${String(entry.lines).padStart(5)} 行  ${String(kb).padStart(6)}KB  ${entry.rel}`)
  }
  if (oversized.length > 0) {
    console.log(`[guard] ${oversized.length} 个文件超过 ${SIZE_REVIEW_LINES} 行，评审需解释它承担了几条不变量：`)
    for (const entry of oversized) {
      console.log(`  - ${entry.rel}（${entry.lines} 行）`)
    }
  }
}

printSizeLeaderboard()

if (warnings.length > 0) {
  console.log(`[guard] ${warnings.length} 条警告（不失败，但 PR 需解释）：`)
  for (const item of warnings) console.log(`  - ${item}`)
}

if (observations.length > 0) {
  console.log(`[guard:observe] ${observations.length} 条观测（advisory，不判红、不阻塞退出）：`)
  for (const item of observations) {
    console.log(`  - [${item.rule}] ${item.file}:${item.line} ${item.message}`)
  }
}

if (unregisteredRuleIds.size > 0) {
  console.error(
    `[guard] 规则 id 未在注册表登记（请登记到 HARD_RULES / ADVISORY_RULES）：${[...unregisteredRuleIds].join(', ')}`,
  )
}

if (violations.length === 0) {
  console.log(`[guard] 通过（${files.length} 文件）。`)
  process.exit(0)
}

console.error(`[guard] ${violations.length} 处违规：`)
for (const item of violations) {
  console.error(` - ${item.rule} ${item.file}:${item.line} ${item.message}`)
}
process.exit(1)