import { Fragment, useEffect, useMemo, useRef, type ReactNode } from 'react'
import { parseInline, parseMarkdown, type MarkdownBlock, type MarkdownInline } from '@/lib/markdown'

/**
 * 消息 Markdown 呈现：受限子集（标题/段落/列表/引用/代码/分隔线/链接/加粗/斜体/行内码）。
 * 表格与任务勾选在本层做最小行级预解析；公共 lib 未覆盖的语法按段落原文显示。
 * 外链补 `target=_blank rel=noreferrer`；流式追加的文本片段逐段淡入。
 */

interface AgentMarkdownProps {
  source: string
  streaming?: boolean
}

interface RevealChunk {
  id: number
  start: number
  end: number
  at: number
}

interface RevealState {
  prevLen: number
  nextId: number
  chunks: RevealChunk[]
}

interface RevealCursor {
  seen: number
  stableEnd: number
  chunks: readonly RevealChunk[]
  tailStart: number
  tailId: number
}

const REVEAL_KEEP_MS = 380
const INITIAL_REVEAL_THRESHOLD = 120

function renderRevealText(text: string, reveal: RevealCursor | null): ReactNode {
  if (reveal === null || text.length === 0) return text
  const start = reveal.seen
  const end = start + text.length
  reveal.seen = end
  if (end <= reveal.stableEnd) return text

  const parts: ReactNode[] = []
  let cursor = start
  const pushPlain = (to: number) => {
    if (to <= cursor) return
    parts.push(<Fragment key={`p-${cursor}`}>{text.slice(cursor - start, to - start)}</Fragment>)
    cursor = to
  }
  for (const chunk of reveal.chunks) {
    if (chunk.end <= cursor) continue
    if (chunk.start >= end) break
    pushPlain(Math.max(cursor, chunk.start))
    const segEnd = Math.min(end, chunk.end)
    if (segEnd > cursor) {
      parts.push(
        <span key={`d-${chunk.id}`} className="animate-agent-delta-in">
          {text.slice(cursor - start, segEnd - start)}
        </span>,
      )
      cursor = segEnd
    }
  }
  if (reveal.tailStart < end) {
    pushPlain(Math.max(cursor, reveal.tailStart))
    if (end > cursor) {
      parts.push(
        <span key={`d-${reveal.tailId}`} className="animate-agent-delta-in">
          {text.slice(cursor - start, end - start)}
        </span>,
      )
      cursor = end
    }
  }
  pushPlain(end)
  return parts
}

function renderInline(nodes: readonly MarkdownInline[], reveal: RevealCursor | null): ReactNode {
  return nodes.map((node, index) => {
    switch (node.kind) {
      case 'text':
        return <Fragment key={index}>{renderRevealText(node.text, reveal)}</Fragment>
      case 'code':
        return (
          <code
            key={index}
            className="rounded-xs bg-control-surface px-[0.34em] py-[0.12em] font-mono text-[0.88em]"
          >
            {renderRevealText(node.text, reveal)}
          </code>
        )
      case 'strong':
        return <strong key={index} className="font-semibold">{renderInline(node.children, reveal)}</strong>
      case 'em':
        return <em key={index}>{renderInline(node.children, reveal)}</em>
      case 'link':
        return (
          <a
            key={index}
            href={node.href}
            target="_blank"
            rel="noreferrer"
            className="text-info underline decoration-line-subtle underline-offset-2 hover:decoration-info"
          >
            {renderInline(node.children, reveal)}
          </a>
        )
      case 'break':
        return <br key={index} />
      default:
        return null
    }
  })
}

interface TableBlock {
  kind: 'table'
  header: readonly string[]
  rows: readonly (readonly string[])[]
}

interface TaskBlock {
  kind: 'task'
  checked: boolean
  children: readonly MarkdownInline[]
}

type ExtraBlock = TableBlock | TaskBlock

type MarkdownSegment = { kind: 'markdown'; text: string } | ExtraBlock

type ParsedSegment =
  | { kind: 'markdown'; blocks: readonly MarkdownBlock[] }
  | { kind: 'table'; header: readonly (readonly MarkdownInline[])[]; rows: readonly (readonly (readonly MarkdownInline[])[])[] }
  | { kind: 'task'; checked: boolean; children: readonly MarkdownInline[] }

function isTableRow(line: string): boolean {
  return /^\s*\|.+\|\s*$/.test(line)
}

function isTaskLine(line: string): boolean {
  return /^\s*[-*+]\s+\[[ xX]\]\s+/.test(line)
}

function fenceMarker(line: string): { char: '`' | '~'; length: number } | null {
  const match = /^\s*(`{3,}|~{3,})/.exec(line)
  const raw = match?.[1]
  if (!raw) return null
  const char = raw[0] === '~' ? '~' : '`'
  return { char, length: raw.length }
}

function splitCells(line: string): string[] {
  return line
    .replace(/^\s*\|/, '')
    .replace(/\|\s*$/, '')
    .split('|')
    .map((cell) => cell.trim())
}

function parseSegments(source: string): MarkdownSegment[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const segments: MarkdownSegment[] = []
  let buffer: string[] = []
  let activeFence: { char: '`' | '~'; length: number } | null = null
  let index = 0

  const flushMarkdown = () => {
    if (buffer.length === 0) return
    const text = buffer.join('\n')
    buffer = []
    if (text.trim() !== '') {
      segments.push({ kind: 'markdown', text })
    }
  }

  while (index < lines.length) {
    const line = lines[index] ?? ''
    const fence = fenceMarker(line)
    if (activeFence !== null) {
      buffer.push(line)
      if (
        fence !== null &&
        fence.char === activeFence.char &&
        fence.length >= activeFence.length &&
        line.trim() === fence.char.repeat(fence.length)
      ) {
        activeFence = null
      }
      index += 1
      continue
    }
    if (fence !== null) {
      activeFence = fence
      buffer.push(line)
      index += 1
      continue
    }

    if (isTableRow(line)) {
      flushMarkdown()
      const header = splitCells(line)
      const rows: string[][] = []
      index += 1
      const separator = lines[index] ?? ''
      if (/^\s*\|?[\s:|-]+\|?\s*$/.test(separator) && separator.includes('-')) {
        index += 1
      }
      while (index < lines.length && isTableRow(lines[index] ?? '')) {
        rows.push(splitCells(lines[index] ?? ''))
        index += 1
      }
      segments.push({ kind: 'table', header, rows })
      continue
    }

    if (isTaskLine(line)) {
      flushMarkdown()
      const checked = /^\s*[-*+]\s+\[[xX]\]\s+/.test(line)
      const text = line.replace(/^\s*[-*+]\s+\[[ xX]\]\s+/, '')
      segments.push({ kind: 'task', checked, children: parseInline(text) })
      index += 1
      continue
    }

    buffer.push(line)
    index += 1
  }

  flushMarkdown()
  return segments
}

function countInlineText(nodes: readonly MarkdownInline[]): number {
  let total = 0
  for (const node of nodes) {
    if (node.kind === 'text' || node.kind === 'code') {
      total += node.text.length
    } else if (node.kind === 'strong' || node.kind === 'em' || node.kind === 'link') {
      total += countInlineText(node.children)
    }
  }
  return total
}

function parseAllSegments(source: string): { parsed: ParsedSegment[]; totalLen: number } {
  const raw = parseSegments(source)
  const parsed: ParsedSegment[] = []
  let totalLen = 0
  for (const seg of raw) {
    if (seg.kind === 'markdown') {
      const blocks = parseMarkdown(seg.text)
      for (const block of blocks) {
        if (block.kind === 'code') {
          totalLen += block.text.length
        } else if (block.kind === 'list') {
          for (const item of block.items) totalLen += countInlineText(item)
        } else if (block.kind !== 'hr') {
          totalLen += countInlineText(block.children)
        }
      }
      parsed.push({ kind: 'markdown', blocks })
    } else if (seg.kind === 'table') {
      const header = seg.header.map((cell) => {
        const nodes = parseInline(cell)
        totalLen += countInlineText(nodes)
        return nodes
      })
      const rows = seg.rows.map((row) =>
        row.map((cell) => {
          const nodes = parseInline(cell)
          totalLen += countInlineText(nodes)
          return nodes
        }),
      )
      parsed.push({ kind: 'table', header, rows })
    } else {
      totalLen += countInlineText(seg.children)
      parsed.push(seg)
    }
  }
  return { parsed, totalLen }
}

function renderBlock(block: MarkdownBlock, key: string, reveal: RevealCursor | null): ReactNode {
  switch (block.kind) {
    case 'heading': {
      const level = block.level
      const size =
        level <= 1 ? 'text-heading' : level === 2 ? 'text-heading' : 'text-ui'
      return (
        <div key={key} className={`${size} my-0.5 font-semibold leading-[1.35] text-fg`}>
          {renderInline(block.children, reveal)}
        </div>
      )
    }
    case 'paragraph':
      return <p key={key} className="my-0.5">{renderInline(block.children, reveal)}</p>
    case 'list':
      return block.ordered ? (
        <ol key={key} className="my-0.5 list-decimal pl-[1.35em]">
          {block.items.map((item, index) => (
            <li key={index} className="pl-[0.15em]">{renderInline(item, reveal)}</li>
          ))}
        </ol>
      ) : (
        <ul key={key} className="my-0.5 list-disc pl-[1.35em]">
          {block.items.map((item, index) => (
            <li key={index} className="pl-[0.15em]">{renderInline(item, reveal)}</li>
          ))}
        </ul>
      )
    case 'quote':
      return (
        <blockquote key={key} className="my-3 border-l-2 border-line-subtle pl-[0.85em] text-muted">
          {renderInline(block.children, reveal)}
        </blockquote>
      )
    case 'code':
      return (
        <div key={key} className="my-2 overflow-x-auto rounded-md border border-line-subtle bg-sunken">
          <pre className="p-3 text-ui leading-[1.55] text-fg">{renderRevealText(block.text, reveal)}</pre>
        </div>
      )
    case 'hr':
      return <hr key={key} className="my-4 border-t border-line-subtle" />
    default:
      return null
  }
}

function renderExtra(
  segment: Exclude<ParsedSegment, { kind: 'markdown' }>,
  key: string,
  reveal: RevealCursor | null,
): ReactNode {
  if (segment.kind === 'table') {
    return (
      <div key={key} className="my-2 overflow-x-auto">
        <table className="w-full min-w-[320px] text-ui">
          <thead>
            <tr className="bg-control-surface">
              {segment.header.map((cell, index) => (
                <th key={index} className="border-b border-line-subtle px-[0.65em] py-[0.48em] text-left font-semibold text-fg">
                  {renderInline(cell, reveal)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {segment.rows.map((row, rowIndex) => (
              <tr key={rowIndex}>
                {row.map((cell, cellIndex) => (
                  <td key={cellIndex} className="border-b border-line-subtle px-[0.65em] py-[0.48em] text-muted">
                    {renderInline(cell, reveal)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }
  return (
    <label key={key} className="my-0.5 flex items-start gap-2 text-caption">
      <input type="checkbox" checked={segment.checked} readOnly className="mt-[3px] size-[0.9em] accent-accent" />
      <span>{renderInline(segment.children, reveal)}</span>
    </label>
  )
}

export function AgentMarkdown({ source, streaming = false }: AgentMarkdownProps) {
  const { parsed, totalLen } = useMemo(() => parseAllSegments(source), [source])
  const revealRef = useRef<RevealState | null>(null)

  let reveal: RevealCursor | null = null
  if (streaming) {
    const existing = revealRef.current
    const prevLen =
      existing === null
        ? totalLen > INITIAL_REVEAL_THRESHOLD
          ? totalLen
          : 0
        : existing.prevLen > totalLen
          ? 0
          : existing.prevLen
    const chunks =
      existing === null || existing.prevLen > totalLen ? [] : existing.chunks
    const nextId = existing === null ? 1 : existing.nextId
    const stableEnd = chunks.length > 0 ? chunks[0]!.start : prevLen
    reveal = {
      seen: 0,
      stableEnd,
      chunks,
      tailStart: prevLen,
      tailId: nextId,
    }
  }

  useEffect(() => {
    if (!streaming) {
      revealRef.current = null
      return
    }
    const now = Date.now()
    const existing = revealRef.current
    if (existing === null) {
      if (totalLen > INITIAL_REVEAL_THRESHOLD || totalLen === 0) {
        revealRef.current = { prevLen: totalLen, nextId: 1, chunks: [] }
      } else {
        revealRef.current = {
          prevLen: totalLen,
          nextId: 2,
          chunks: [{ id: 1, start: 0, end: totalLen, at: now }],
        }
      }
      return
    }
    if (totalLen < existing.prevLen) {
      revealRef.current = { prevLen: totalLen, nextId: existing.nextId + 1, chunks: [] }
      return
    }
    if (totalLen === existing.prevLen) return
    const kept = existing.chunks.filter((chunk) => now - chunk.at < REVEAL_KEEP_MS)
    kept.push({ id: existing.nextId, start: existing.prevLen, end: totalLen, at: now })
    revealRef.current = {
      prevLen: totalLen,
      nextId: existing.nextId + 1,
      chunks: kept,
    }
  }, [streaming, totalLen])

  return (
    <div className="flex flex-col text-body leading-[1.7] [overflow-wrap:anywhere]">
      {parsed.map((segment, segIndex) =>
        segment.kind === 'markdown'
          ? segment.blocks.map((block, blockIndex) =>
              renderBlock(block, `seg-${segIndex}-block-${blockIndex}`, reveal),
            )
          : renderExtra(segment, `seg-${segIndex}-${segment.kind}`, reveal),
      )}
    </div>
  )
}
