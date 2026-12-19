/**
 * 可见性守卫（G34 / G35）的实现，单测直接 import 本模块。
 *
 * 真相源仍是 `src/styles.css`：从 `@theme inline` 取「工具类名 → `--bc-*` / `--canvas-*` token」
 * 的映射，再从 `:root`（light）与 `.dark`（dark）解析出具体色值，按 WCAG 相对亮度算对比度。
 *
 * 判据（按性质判，不按数量）：
 *  G34 禁用态整钮压暗：`disabled:opacity-*` / `data-[disabled]:opacity-*` 且值 ≤ 0.55 → 红。
 *      整元素透明度会同时压灰底色与文字（灰底灰字看不清）；禁用配色必须落显式 token
 *      （`disabled:bg-*` + `disabled:text-*`，对齐老项目 control-disabled-bg/fg）。
 *  G35 低对比配色：同一 className 里显式出现的「底 + 字」组合（含 hover/active/disabled/selected 态
 *      继承），任一主题下 WCAG 对比度 < 4.5:1 → 红；`text-*`（字号）与 `bg-*`（背景）按语义 token
 *      解析，解析不了的（渐变 / transparent / 运行时变量）跳过不误伤。
 *  G36 文字叠透明度：同类名里同时出现字号类（text-ui/caption/…）+ 文字色 + 基础 `opacity-*`
 *      （0.25–0.75）→ 红（整层压淡可读文字，改换更淡的语义文字色 token）。
 *
 * 这是**性质**守卫：只认「显式同框的底+字」与「整元素/整层压暗」两类确定性信号，
 * 不对跨元素继承或未知背景做猜测。
 */
import { auditStyles } from './design-tokens.mjs'

export const MIN_CONTRAST = 4.5
/** 禁用态 opacity 达到这个值以内即视为「整钮压暗」。 */
export const DISABLED_OPACITY_LIMIT = 0.55

const FONT_SIZE_CLASSES = new Set([
  'text-nano',
  'text-label',
  'text-caption',
  'text-ui',
  'text-body',
  'text-heading',
  'text-title',
  'text-display',
])
const TRACKED_STATES = new Set(['', 'hover', 'active', 'disabled', 'data-[disabled]', 'data-[selected=true]'])

function parseColor(raw) {
  if (typeof raw !== 'string') return null
  const value = raw.trim().toLowerCase()
  if (value.startsWith('#')) {
    const hex = value.slice(1)
    if (hex.length === 3 || hex.length === 4) {
      const [r, g, b, a] = hex.split('').map((c) => parseInt(c + c, 16))
      return [r, g, b, hex.length === 4 ? a / 255 : 1]
    }
    if (hex.length === 6 || hex.length === 8) {
      const r = parseInt(hex.slice(0, 2), 16)
      const g = parseInt(hex.slice(2, 4), 16)
      const b = parseInt(hex.slice(4, 6), 16)
      const a = hex.length === 8 ? parseInt(hex.slice(6, 8), 16) / 255 : 1
      return [r, g, b, a]
    }
    return null
  }
  const fn = value.match(/^rgba?\(([^)]+)\)$/)
  if (!fn) return null
  const parts = fn[1].replace(/,/g, ' ').split('/')
  const channels = parts[0].trim().split(/\s+/).map((n) => Number(n))
  if (channels.length < 3 || channels.some((n) => Number.isNaN(n))) return null
  let alpha = parts[1] !== undefined ? parts[1].trim() : '1'
  const a = alpha.endsWith('%') ? Number(alpha.slice(0, -1)) / 100 : Number(alpha)
  if (Number.isNaN(a)) return null
  return [channels[0], channels[1], channels[2], a]
}

function toLinear(channel) {
  const c = channel / 255
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

function luminance([r, g, b]) {
  return 0.2126 * toLinear(r) + 0.7152 * toLinear(g) + 0.0722 * toLinear(b)
}

function composite(fg, bg) {
  const a = fg[3]
  return [fg[0] * a + bg[0] * (1 - a), fg[1] * a + bg[1] * (1 - a), fg[2] * a + bg[2] * (1 - a), 1]
}

/** 计算 fg（可带 alpha）在 bg（可带 alpha，半透明时叠在 page 上）之上的 WCAG 对比度；解析不了返回 null。 */
export function contrastRatio(fg, bg, page) {
  if (!fg || !bg) return null
  let base = bg
  if (base[3] < 1) {
    if (!page) return null
    base = composite(base, page)
  }
  const text = fg[3] < 1 ? composite(fg, base) : fg
  const l1 = luminance(text)
  const l2 = luminance(base)
  const hi = Math.max(l1, l2)
  const lo = Math.min(l1, l2)
  return (hi + 0.05) / (lo + 0.05)
}

/**
 * 从 `styles.css` 构造可见性调色板：
 * `colors: Map<工具类色名, { light: RGBA, dark: RGBA }>`（如 `fg` / `muted` / `control-surface-disabled`）。
 */
export function buildVisibilityPalette(stylesSource) {
  const audit = auditStyles(stylesSource)
  const classToVar = new Map()
  for (const match of stylesSource.matchAll(
    /--color-([a-z0-9-]+)\s*:\s*var\(\s*(--(?:bc|canvas)-[a-z0-9-]+)\s*\)/g,
  )) {
    if (!classToVar.has(match[1])) classToVar.set(match[1], match[2])
  }
  const resolve = (map, name) => parseColor(map.get(name))
  const colors = new Map()
  for (const [className, cssVar] of classToVar) {
    const light = resolve(audit.light, cssVar)
    const dark = resolve(audit.dark, cssVar)
    if (light && dark) colors.set(className, { light, dark })
  }
  return {
    colors,
    page: {
      light: parseColor(audit.light.get('--bc-bg')),
      dark: parseColor(audit.dark.get('--bc-bg')),
    },
  }
}

function parseOpacityValue(core) {
  const match = core.match(/^opacity-(?:(\d+)|\[([\d.]+)\])$/)
  if (!match) return null
  if (match[1] !== undefined) return Number(match[1]) / 100
  return Number(match[2])
}

/** 解析单个工具类；不是颜色/透明度/字号类返回 null。 */
function parseClassToken(token, colors) {
  if (!token || token.includes('${') || token.includes('(') || token.includes(')')) return null
  let raw = token
  if (raw.endsWith('!')) raw = raw.slice(0, -1)
  const segments = raw.split(':')
  const core = segments.pop()
  if (!core) return null
  const state = segments.join(':')
  if (!TRACKED_STATES.has(state)) return null

  if (FONT_SIZE_CLASSES.has(core)) return { kind: 'font', state, value: core }
  const opacity = parseOpacityValue(core)
  if (opacity !== null) return { kind: 'opacity', state, value: opacity }

  const bg = core.match(/^bg-([a-z0-9-]+)(?:\/(\d+))?$/)
  if (bg && colors.has(bg[1])) {
    return { kind: 'bg', state, value: bg[1], alpha: bg[2] ? Number(bg[2]) / 100 : 1 }
  }
  const text = core.match(/^text-([a-z0-9-]+)(?:\/(\d+))?$/)
  if (text && colors.has(text[1])) {
    return { kind: 'text', state, value: text[1], alpha: text[2] ? Number(text[2]) / 100 : 1 }
  }
  return null
}

function withAlpha(color, alpha) {
  if (!color || alpha === 1) return color
  return [color[0], color[1], color[2], color[3] * alpha]
}

const STATE_LABEL = {
  '': '默认',
  hover: 'hover',
  active: 'active',
  disabled: 'disabled',
  'data-[disabled]': 'data-disabled',
  'data-[selected=true]': 'data-selected',
}

/**
 * 扫描一份源码里的 className 字符串字面量，报告可见性问题。
 * 返回 `Array<{ line: number, message: string }>`（line 为 1 起始）。
 */
export function checkVisibility(source, palette) {
  const problems = []
  const lineOfIndex = (index) => source.slice(0, index).split(/\r?\n/).length
  const seen = new Set()
  const push = (index, rule, key, message) => {
    const line = lineOfIndex(index)
    const dedupe = `${line}:${key}`
    if (seen.has(dedupe)) return
    seen.add(dedupe)
    problems.push({ line, rule, message })
  }

  const stringRe = /'([^'\n]*)'|"([^"\n]*)"|`([^`\n]*)`/g
  for (const match of source.matchAll(stringRe)) {
    const body = match[1] ?? match[2] ?? match[3] ?? ''
    if (!/[\w-]/.test(body)) continue
    const tokens = body.split(/\s+/).filter(Boolean)
    /** state -> { bg?: {name, alpha}, text?: {name, alpha}, opacities: number[] } */
    const byState = new Map()
    const entryOf = (state) => {
      if (!byState.has(state)) byState.set(state, { opacities: [] })
      return byState.get(state)
    }
    let hasFont = false
    let sawClass = false
    for (const token of tokens) {
      const parsed = parseClassToken(token, palette.colors)
      if (!parsed) continue
      sawClass = true
      if (parsed.kind === 'font') {
        hasFont = true
        continue
      }
      const entry = entryOf(parsed.state)
      if (parsed.kind === 'opacity') {
        entry.opacities.push(parsed.value)
      } else if (parsed.kind === 'bg') {
        entry.bg = { name: parsed.value, alpha: parsed.alpha }
      } else if (parsed.kind === 'text') {
        entry.text = { name: parsed.value, alpha: parsed.alpha }
      }
    }
    if (!sawClass) continue

    const base = byState.get('') ?? { opacities: [] }

    // G34：禁用态整钮 opacity 压暗。
    for (const [state, entry] of byState) {
      if (state !== 'disabled' && state !== 'data-[disabled]') continue
      for (const value of entry.opacities) {
        if (value > 0 && value <= DISABLED_OPACITY_LIMIT) {
          push(
            match.index,
            'G34',
            `disabled-opacity-${value}`,
            `禁用态整元素 opacity ${value} 会同时压灰底色与文字；改用显式禁用配色（如 disabled:bg-control-surface-disabled + disabled:text-muted）`,
          )
        }
      }
    }

    // G36：基础 opacity 压可读文字（同框有字号 + 文字色 + 0.25–0.75 的 opacity）。
    for (const value of base.opacities) {
      if (value >= 0.25 && value <= 0.75 && hasFont && (base.text || byState.get('hover')?.text)) {
        push(
          match.index,
          'G36',
          `text-opacity-${value}`,
          `可读文字叠 opacity-${Math.round(value * 100)} 会压淡前景色；去掉整层 opacity，改用更淡的语义文字色 token（如 text-muted / text-faint）`,
        )
      }
    }

    // G35：显式底+字对比度（base + 各交互态继承）。
    const states = ['', 'hover', 'active', 'disabled', 'data-[disabled]', 'data-[selected=true]']
    for (const state of states) {
      const entry = byState.get(state)
      if (state !== '' && entry === undefined) continue
      const bg = entry?.bg ?? base.bg
      const text = entry?.text ?? base.text
      if (!bg || !text) continue
      if (state !== '' && bg.name === base.bg?.name && text.name === base.text?.name) continue

      const bgEntry = palette.colors.get(bg.name)
      const textEntry = palette.colors.get(text.name)
      if (!bgEntry || !textEntry) continue
      const ratios = []
      for (const theme of ['light', 'dark']) {
        const fg = withAlpha(textEntry[theme], text.alpha)
        const back = withAlpha(bgEntry[theme], bg.alpha)
        ratios.push(contrastRatio(fg, back, palette.page[theme]))
      }
      if (ratios.some((r) => r === null)) continue
      const min = Math.min(...ratios)
      if (min < MIN_CONTRAST) {
        const label = STATE_LABEL[state] ?? state
        push(
          match.index,
          'G35',
          `contrast-${state}-${bg.name}-${text.name}`,
          `低对比配色（${label}）bg-${bg.name} + text-${text.name}：light ${ratios[0].toFixed(2)}:1 / dark ${ratios[1].toFixed(2)}:1（< ${MIN_CONTRAST}:1）；换用更高对比的语义 token 组合`,
        )
      }
    }
  }
  return problems.sort((a, b) => a.line - b.line)
}

const BARE_UTILITY_TARGETS = new Set(['button', 'input', 'textarea', 'select', 'a', '*'])
const CASCADE_SENSITIVE_DECL = /(?:^|;)\s*(color|background(?:-color)?|font(?:-size|-family)?|outline(?:-color)?|border(?:-color)?|opacity|box-shadow)\s*:/i

/** 找到与 `openIndex` 处 `{` 匹配的 `}` 下标（忽略字符串/注释内的花括号）。 */
function matchBrace(source, openIndex) {
  let depth = 0
  let quote = ''
  for (let i = openIndex; i < source.length; i += 1) {
    const ch = source[i]
    if (quote) {
      if (ch === '\\') i += 1
      else if (ch === quote) quote = ''
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      continue
    }
    if (ch === '{') depth += 1
    else if (ch === '}') {
      depth -= 1
      if (depth === 0) return i
    }
  }
  return source.length - 1
}

function isBareUtilityTarget(selector) {
  return selector
    .split(',')
    .some((part) => {
      const last = part
        .trim()
        .split(/[\s>+~]+/)
        .pop()
        ?.replace(/::?[\w-]+(?:\([^)]*\))?/g, '')
        .trim()
      return last !== undefined && BARE_UTILITY_TARGETS.has(last)
    })
}

/**
 * G38 色彩级联守卫：styles.css 中未分层的元素基础规则（`button` / `input` / `*` 等）
 * 若声明 color / background / font / outline / border / opacity / box-shadow，会压过
 * `@layer utilities` 里的 `text-*` / `bg-*` 工具类——按钮前景色会退化成继承色，
 * 与按钮底色撞在一起。基础重置必须放进 `@layer base`；`@utility` / `@keyframes` /
 * `@theme` 与嵌套在 `@media` 里的元素规则同样检查。
 * 返回 `Array<{ line: number, rule: 'G38', message: string }>`。
 */
export function checkBaseCascade(source) {
  const problems = []
  const lineOf = (index) => source.slice(0, index).split(/\r?\n/).length
  const cleaned = source.replace(/\/\*[\s\S]*?\*\//g, (comment) => comment.replace(/[^\n]/g, ' '))

  const scan = (start, end) => {
    let i = start
    while (i < end) {
      // 跳过空白与非规则字符
      while (i < end && /[\s;]/.test(cleaned[i])) i += 1
      if (i >= end) break
      // 读取 selector / at-rule 头
      const headerStart = i
      let quote = ''
      while (i < end) {
        const ch = cleaned[i]
        if (quote) {
          if (ch === '\\') i += 1
          else if (ch === quote) quote = ''
          i += 1
          continue
        }
        if (ch === '"' || ch === "'") {
          quote = ch
          i += 1
          continue
        }
        if (ch === '{' || ch === ';' || ch === '}') break
        i += 1
      }
      const header = cleaned.slice(headerStart, i).trim()
      if (i >= end || cleaned[i] !== '{') {
        i += 1
        continue
      }
      const close = Math.min(matchBrace(cleaned, i), end)
      if (header.startsWith('@layer')) {
        // @layer base { ... } 是正确落点：整块放行。
        i = close + 1
        continue
      }
      if (header.startsWith('@')) {
        // @media / @supports / @container 等继续向内扫描；@utility / @keyframes / @theme 是声明型块，跳过。
        if (/^@(?:media|supports|container|document)\b/i.test(header)) scan(i + 1, close)
        i = close + 1
        continue
      }
      const body = cleaned.slice(i + 1, close)
      if (isBareUtilityTarget(header)) {
        const decl = body.match(CASCADE_SENSITIVE_DECL)
        if (decl) {
          problems.push({
            line: lineOf(headerStart),
            rule: 'G38',
            message: `未分层的元素基础规则 \`${header}\` 声明了 ${decl[1]}，会压过 @layer utilities 的 text-*/bg-* 工具类（按钮前景色退化成继承色）；请移入 @layer base`,
          })
        }
      }
      i = close + 1
    }
  }

  scan(0, cleaned.length)
  return problems.sort((a, b) => a.line - b.line)
}