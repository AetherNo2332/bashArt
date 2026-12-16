/**
 * 受限 Markdown 解析（纯函数，无 React、无 DOM）。
 *
 * 用途：`text` 节点的预览（用户 2026-12-15 裁决：Markdown 并入 `text.content`，不设独立节点类型）。
 * 设计约束（见 `docs/build/recon/2026-12-15-node-chrome/A-text-markdown.md` §4）：
 * - 自研受限解析，输出自有 AST，由 UI 渲染成 React 元素——**不生成 HTML 字符串**，因此没有
 *   `dangerouslySetInnerHTML` 的注入面；
 * - 链接只放行 `http` / `https` / `mailto` 与站内相对路径，其余协议按纯文本渲染；
 * - 子集刻意小于 GFM：标题、段落、有序/无序列表、引用、围栏代码、分隔线、行内 code/strong/em/link。
 *   表格、任务框、HTML 内联、脚注一律不解析（原文按段落显示），见债务 D-CANVAS-TEXT-06。
 */

export type MarkdownInline =
  | { kind: 'text'; text: string }
  | { kind: 'code'; text: string }
  | { kind: 'strong'; children: readonly MarkdownInline[] }
  | { kind: 'em'; children: readonly MarkdownInline[] }
  | { kind: 'link'; href: string; children: readonly MarkdownInline[] }
  | { kind: 'break' }

export type MarkdownBlock =
  | { kind: 'heading'; level: 1 | 2 | 3 | 4 | 5 | 6; children: readonly MarkdownInline[] }
  | { kind: 'paragraph'; children: readonly MarkdownInline[] }
  | { kind: 'list'; ordered: boolean; items: readonly (readonly MarkdownInline[])[] }
  | { kind: 'quote'; children: readonly MarkdownInline[] }
  | { kind: 'code'; language: string; text: string }
  | { kind: 'hr' }

/** 行内嵌套上限：防止 `**a** **b**` 之类病态输入把递归打穿。 */
const MAX_INLINE_DEPTH = 4

const HEADING_RE = /^\s{0,3}(#{1,6})\s+(.*)$/
const FENCE_RE = /^\s{0,3}(`{3,}|~{3,})\s*([A-Za-z0-9+#._-]*)\s*$/
const HR_RE = /^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/
const UL_RE = /^\s{0,3}[-*+]\s+(.*)$/
const OL_RE = /^\s{0,3}(\d{1,9})[.)]\s+(.*)$/
const QUOTE_RE = /^\s{0,3}>\s?(.*)$/

/** 只放行这三类协议与站内相对路径；`javascript:` / `data:` / `vbscript:` 一律拒绝。 */
export function isSafeHref(href: string): boolean {
  const value = href.trim()
  if (value === '') return false
  // 相对路径：站内锚点与以 / 开头的路径（不含 // 协议相对地址）。
  if (value.startsWith('#') || (value.startsWith('/') && !value.startsWith('//'))) return true
  const match = /^([A-Za-z][A-Za-z0-9+.-]*):/.exec(value)
  if (!match) return false
  const scheme = (match[1] ?? '').toLowerCase()
  return scheme === 'http' || scheme === 'https' || scheme === 'mailto'
}

function isBlank(line: string): boolean {
  return line.trim() === ''
}

function startsBlock(line: string): boolean {
  return (
    HEADING_RE.test(line) ||
    FENCE_RE.test(line) ||
    HR_RE.test(line) ||
    UL_RE.test(line) ||
    OL_RE.test(line) ||
    QUOTE_RE.test(line)
  )
}

/** 解析整篇 Markdown 源码为块序列。非法/空输入返回空数组。 */
export function parseMarkdown(source: string | null | undefined): MarkdownBlock[] {
  if (typeof source !== 'string' || source.trim() === '') return []
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const blocks: MarkdownBlock[] = []
  let index = 0

  while (index < lines.length) {
    const line = lines[index] ?? ''

    if (isBlank(line)) {
      index += 1
      continue
    }

    const fence = FENCE_RE.exec(line)
    if (fence) {
      const marker = fence[1] ?? '```'
      const language = (fence[2] ?? '').trim()
      const body: string[] = []
      index += 1
      while (index < lines.length) {
        const current = lines[index] ?? ''
        if (current.trim().startsWith(marker)) {
          index += 1
          break
        }
        body.push(current)
        index += 1
      }
      blocks.push({ kind: 'code', language, text: body.join('\n') })
      continue
    }

    if (HR_RE.test(line)) {
      blocks.push({ kind: 'hr' })
      index += 1
      continue
    }

    const heading = HEADING_RE.exec(line)
    if (heading) {
      const hashes = heading[1] ?? '#'
      const level = Math.min(6, hashes.length) as 1 | 2 | 3 | 4 | 5 | 6
      blocks.push({ kind: 'heading', level, children: parseInline((heading[2] ?? '').trim()) })
      index += 1
      continue
    }

    if (QUOTE_RE.test(line)) {
      const quoted: string[] = []
      while (index < lines.length && QUOTE_RE.test(lines[index] ?? '')) {
        quoted.push(QUOTE_RE.exec(lines[index] ?? '')?.[1] ?? '')
        index += 1
      }
      blocks.push({ kind: 'quote', children: parseInline(quoted.join('\n')) })
      continue
    }

    const ordered = OL_RE.test(line)
    if (ordered || UL_RE.test(line)) {
      const items: MarkdownInline[][] = []
      while (index < lines.length) {
        const current = lines[index] ?? ''
        if (isBlank(current)) break
        const match = ordered ? OL_RE.exec(current) : UL_RE.exec(current)
        if (!match) break
        // 缩进续行并进当前条目（单层列表；不做嵌套层级）。
        let text = ordered ? (match[2] ?? '') : (match[1] ?? '')
        index += 1
        while (index < lines.length) {
          const next = lines[index] ?? ''
          if (isBlank(next) || startsBlock(next)) break
          text += `\n${next.trim()}`
          index += 1
        }
        items.push(parseInline(text))
      }
      blocks.push({ kind: 'list', ordered, items })
      continue
    }

    // 段落：吃到空行或下一个块起始。
    const paragraph: string[] = [line.trim()]
    index += 1
    while (index < lines.length) {
      const next = lines[index] ?? ''
      if (isBlank(next) || startsBlock(next)) break
      paragraph.push(next.trim())
      index += 1
    }
    blocks.push({ kind: 'paragraph', children: parseInline(paragraph.join('\n')) })
  }

  return blocks
}

/** 解析行内标记。`\n` 变成硬换行（`break`）。 */
export function parseInline(source: string, depth = 0): MarkdownInline[] {
  const out: MarkdownInline[] = []
  const pushText = (text: string) => {
    if (text === '') return
    const last = out[out.length - 1]
    if (last && last.kind === 'text') {
      out[out.length - 1] = { kind: 'text', text: last.text + text }
      return
    }
    out.push({ kind: 'text', text })
  }

  let buffer = ''
  let index = 0

  while (index < source.length) {
    const char = source[index] ?? ''

    if (char === '\\' && index + 1 < source.length) {
      buffer += source[index + 1] ?? ''
      index += 2
      continue
    }

    if (char === '\n') {
      pushText(buffer)
      buffer = ''
      out.push({ kind: 'break' })
      index += 1
      continue
    }

    if (char === '`') {
      const end = source.indexOf('`', index + 1)
      if (end > index + 1) {
        pushText(buffer)
        buffer = ''
        out.push({ kind: 'code', text: source.slice(index + 1, end) })
        index = end + 1
        continue
      }
    }

    if (char === '*' && depth < MAX_INLINE_DEPTH) {
      const strong = source.startsWith('**', index)
      const marker = strong ? '**' : '*'
      const end = source.indexOf(marker, index + marker.length)
      if (end > index + marker.length) {
        pushText(buffer)
        buffer = ''
        const children = parseInline(source.slice(index + marker.length, end), depth + 1)
        out.push(strong ? { kind: 'strong', children } : { kind: 'em', children })
        index = end + marker.length
        continue
      }
    }

    if (char === '[') {
      const linkMatch = /^\[([^\]]*)\]\(([^)\s]*)\)/.exec(source.slice(index))
      if (linkMatch) {
        pushText(buffer)
        buffer = ''
        const label = linkMatch[1] ?? ''
        const href = (linkMatch[2] ?? '').trim()
        const children = parseInline(label, depth + 1)
        // 不安全协议不吞掉原文：只渲染标签文字，链接意图可见但不可点。
        if (isSafeHref(href)) out.push({ kind: 'link', href, children })
        else for (const node of children) out.push(node)
        index += linkMatch[0].length
        continue
      }
    }

    buffer += char
    index += 1
  }

  pushText(buffer)
  return out
}