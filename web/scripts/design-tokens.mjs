/**
 * 设计系统 token 审计（守卫 G11 / G15 / G15b 的实现，单测直接 import 本模块）。
 *
 * 真相源：`src/styles.css`。
 * - `:root` = light + 与主题无关的常数；`.dark` = dark。
 * - 颜色型 token（`--bc-*` / `--canvas-*`）必须在两套里**同名同义齐备**，缺一组即红。
 * - 常数（尺寸/字号/圆角/z 序/动效）只放 `:root`，不进 `.dark`，避免同一数值两份真源。
 * - 运行时变量（`--canvas-vp-*` / `--canvas-inv-*` 等，帧内由 JS 写入）不是设计 token：走 RUNTIME_STYLE_VARS 登记表校验（G15b）。
 */

const COLOR_VALUE = /#|rgb|hsl|oklch|oklab|lab\(|lch\(|color\(|color-mix|transparent|currentcolor/i
const THEME_TOKEN = /^--(bc|canvas)-/

/** 提取一个选择器块（支持嵌套大括号）内的声明文本。 */
function blockOf(source, selector) {
  const start = source.indexOf(selector + ' {')
  if (start === -1) return null
  let index = source.indexOf('{', start)
  let depth = 0
  const from = index + 1
  for (; index < source.length; index += 1) {
    if (source[index] === '{') depth += 1
    else if (source[index] === '}') {
      depth -= 1
      if (depth === 0) return source.slice(from, index)
    }
  }
  return null
}

/** 从声明文本里抽 `--name: value`，跳过注释。 */
function declarationsOf(text) {
  const clean = text.replace(/\/\*[\s\S]*?\*\//g, '')
  const map = new Map()
  const re = /(--[a-z0-9-]+)\s*:\s*([^;]+);/gi
  for (const match of clean.matchAll(re)) {
    const name = match[1]
    const value = match[2].trim()
    if (name.startsWith('--') === false) continue
    // @theme / 变量名本身带内联注释的情况已由注释剥离处理
    if (!map.has(name)) map.set(name, value)
  }
  return map
}

export function auditStyles(source) {
  const problems = []
  const lightBlock = blockOf(source, ':root')
  const darkBlock = blockOf(source, '.dark')

  if (lightBlock === null) problems.push('G11 styles.css 缺少 `:root`（light 档）块')
  if (darkBlock === null) problems.push('G11 styles.css 缺少 `.dark`（dark 档）块')

  const light = lightBlock === null ? new Map() : declarationsOf(lightBlock)
  const dark = darkBlock === null ? new Map() : declarationsOf(darkBlock)

  const lightColors = new Map([...light].filter(([name]) => THEME_TOKEN.test(name)))
  const darkColors = new Map([...dark].filter(([name]) => THEME_TOKEN.test(name)))

  for (const [name, value] of lightColors) {
    if (!COLOR_VALUE.test(value)) continue
    const twin = darkColors.get(name)
    if (twin === undefined) problems.push(`G11 ${name} 只有 light 值，dark 档缺失`)
    else if (!COLOR_VALUE.test(twin)) problems.push(`G11 ${name} 的 dark 值不是颜色：${twin}`)
  }
  for (const [name, value] of darkColors) {
    if (!COLOR_VALUE.test(value)) continue
    if (!lightColors.has(name)) problems.push(`G11 ${name} 只有 dark 值，light 档缺失`)
  }

  const declared = new Set([...light.keys(), ...dark.keys()])
  return { problems, declared, light, dark }
}

/** G15：`var(--bc-*)` / `var(--canvas-*)` 必须已声明，拼错即红。 */
export function undeclaredTokenRefs(source, declared) {
  const problems = []
  for (const match of source.matchAll(/var\(\s*(--(?:bc|canvas)-[a-z0-9-]+)/gi)) {
    const name = match[1]
    if (!declared.has(name)) problems.push(`undeclared token ${name}`)
  }
  return [...new Set(problems)]
}

/**
 * 运行时 CSS 自定义属性登记表（G15b）。
 * 这些不是设计 token（不在 styles.css 声明、不随主题切换），而是由 TS 在帧内写入宿主元素的
 * 会话态变量（见 docs/design/gen2/canvas-interaction-frame-and-scene-window-2026-12-16.md §4.3）。
 * 新增运行时变量必须在此登记；引用或 setProperty 写入未登记即红。
 */
export const RUNTIME_STYLE_VARS = new Set([
  '--canvas-vp-scale',
  '--canvas-inv-scale',
  // 加载会话时钟（docs §10.1）：loader-clock 在 role=status 宿主上写 --loader-clock / --loader-elapsed；
  // index.html 内联脚本写 --boot-signal-clock（同一条正则也会校验源码里的 var()/setProperty）。
  '--loader-clock',
  '--loader-elapsed',
  '--boot-signal-clock',
])

/** G15b：`var(--vp-*)` 与 `setProperty('--vp-*')` 必须已在 RUNTIME_STYLE_VARS 登记。 */
export function undeclaredRuntimeVars(source) {
  const problems = []
  const patterns = [
    /var\(\s*(--(?:canvas-vp|canvas-inv|vp)-[a-z0-9-]+|--(?:loader-clock|loader-elapsed|boot-signal-clock)[a-z0-9-]*)/gi,
    /setProperty\(\s*['"](--(?:canvas-vp|canvas-inv|vp)-[a-z0-9-]+|--(?:loader-clock|loader-elapsed|boot-signal-clock)[a-z0-9-]*)['"]/g,
  ]
  for (const pattern of patterns) {
    for (const match of source.matchAll(pattern)) {
      const name = match[1]
      if (!RUNTIME_STYLE_VARS.has(name)) problems.push(`undeclared runtime css var ${name}`)
    }
  }
  return [...new Set(problems)]
}