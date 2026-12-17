/**
 * 首屏静态策略审计（设计 §9.2 / §9.4 / §9.5）：纯函数、无副作用，供测试与后续守卫复用。
 *
 * 覆盖三类静态可验证口径：
 * - `index.html`：无第三方字体域、无批量 modulepreload、无 preload=auto，关键 CSS / 引导壳 / 入口脚本齐备；
 * - `styles.css`：无远程 @import / url()，@font-face 必带 swap 且本地自托管；
 * - 脚本注入：`createElement('script')` / `appendChild(script)` 只允许落在 `app/` 装配层。
 */

/** 审计入口 HTML；返回问题描述列表，空数组即通过。 */
export function auditIndexHtml(html) {
  const problems = []

  if (/fonts\.(googleapis|gstatic)\.com/.test(html)) {
    problems.push('禁止第三方字体源（Google Fonts / gstatic 的 preconnect / dns-prefetch / 样式表）')
  }
  if (/<link[^>]*rel=["']modulepreload["']/.test(html)) {
    problems.push('入口不得批量 modulepreload')
  }
  if (/preload=["']auto["']/.test(html)) {
    problems.push('禁止 preload=auto')
  }
  if (!/<style[\s>]/.test(html)) {
    problems.push('缺少内联 <style>（关键 CSS）')
  }
  if (!/\.boot-shell|class=["'][^"']*\bboot-shell\b/.test(html)) {
    problems.push('缺少 .boot-shell 引导壳')
  }
  if (!/\.boot-hairline/.test(html)) {
    problems.push('缺少 .boot-hairline 发丝进度')
  }
  const moduleScriptOrder = /<script[^>]*type=["']module["'][^>]*src=["']\/src\/main\.tsx["']/
  const moduleScriptReverse = /<script[^>]*src=["']\/src\/main\.tsx["'][^>]*type=["']module["']/
  if (!moduleScriptOrder.test(html) && !moduleScriptReverse.test(html)) {
    problems.push('缺少 <script type="module" src="/src/main.tsx">')
  }

  // 启动壳 / 失败恢复契约（docs §10.1 / §4）：
  for (const [token, label] of BOOT_RECOVERY_CONTRACT) {
    if (!html.includes(token)) problems.push(`启动壳契约缺失：${label}`)
  }
  if (!/var\s+SLOW_MS\s*=\s*20000\b/.test(html)) {
    problems.push('启动壳契约缺失：20s 慢提示阈值（SLOW_MS = 20000）')
  }
  // 启动壳文案必须来自 i18n 生成物（Vite 注入 __BOOT_I18N__），index.html 不手写任何语言文案。
  if (/<[a-z][^>]*\bdata-boot-message\b[^>]*>[^<\s]/.test(html)) {
    problems.push('启动壳文案不得硬编码在 index.html（须走 i18n 注入）')
  }

  return problems
}

/**
 * 启动恢复契约（index.html 必须包含的标记 / 事件 / 时钟变量）：
 * - `#boot-recovery` 覆盖层与文案、重试按钮；
 * - 入口模块脚本 404/410 版本比对（HEAD + 当前 HTML 比对入口 src）与一次性重载参数；
 * - 与 app 内 loader 共用的 `performance.now()` 时钟变量；
 * - main.tsx 启动失败时派发的事件名。
 */
export const BOOT_RECOVERY_CONTRACT = [
  ['data-boot-recovery', '#boot-recovery 覆盖层标记'],
  ['data-boot-message', '启动文案节点'],
  ['data-boot-retry', '启动失败重试按钮'],
  ['/*__BOOT_I18N__*/ null', '启动壳文案 i18n 注入占位'],
  ['--boot-signal-clock', '启动信号时钟变量'],
  ['performance.now()', 'performance.now() 时钟来源'],
  ['bashcanvas:boot-failed', '启动失败事件名'],
  ['bashcanvas.chunk-recovery', '防循环恢复记录键'],
  ["RECOVERY_PARAM = 'recovered'", '一次性重载参数'],
  ['HEAD', '入口版本探测方法'],
  ['DOMParser', '入口版本比对解析器'],
]

/** 提取每个 `@font-face { ... }` 块的声明文本（供审计与测试复用）。 */
export function listFontFaceBlocks(css) {
  const blocks = []
  const re = /@font-face\s*\{/g
  let match
  while ((match = re.exec(css)) !== null) {
    const open = css.indexOf('{', match.index)
    let depth = 0
    let close = open
    for (; close < css.length; close += 1) {
      const ch = css[close]
      if (ch === '{') depth += 1
      else if (ch === '}') {
        depth -= 1
        if (depth === 0) break
      }
    }
    blocks.push(css.slice(open + 1, close))
  }
  return blocks
}

/** 审计样式表；返回问题描述列表，空数组即通过。 */
export function auditStylesCss(css) {
  const problems = []

  if (/@import\s+['"]?(?:https?:)?\/\//.test(css)) {
    problems.push('@import 禁止远程地址')
  }
  if (/url\(\s*['"]?(?:https?:)?\/\//.test(css)) {
    problems.push('CSS 禁止远程资源 url()')
  }

  for (const block of listFontFaceBlocks(css)) {
    if (!/font-display\s*:\s*swap\b/.test(block)) {
      problems.push('@font-face 缺少 font-display: swap')
    }
    const srcMatch = /src\s*:\s*([^;]+)/.exec(block)
    if (srcMatch) {
      const src = srcMatch[1]
      if (/https?:|url\(\s*['"]?\/\//.test(src)) {
        problems.push('@font-face src 禁止远程 URL')
      }
      if (!/url\(/.test(src)) {
        problems.push('@font-face src 必须为本地自托管 url()')
      }
    }
  }

  return problems
}

const CREATE_SCRIPT_RE = /createElement\(\s*['"]script['"]\s*\)/
const APPEND_SCRIPT_RE = /appendChild\(\s*script/

/**
 * 审计源码文件清单：直接建 script 注入的代码只允许落在 `app/` 装配层。
 * `files` 项为 `{ path, code }`，path 用相对 `src/` 的 posix 路径。
 */
export function auditScriptInjection(files) {
  const problems = []
  for (const file of files) {
    if (file.path.startsWith('app/')) continue
    if (CREATE_SCRIPT_RE.test(file.code) || APPEND_SCRIPT_RE.test(file.code)) {
      problems.push(`第三方脚本注入只允许在 app/ 装配层：${file.path}`)
    }
  }
  return problems
}
