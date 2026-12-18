import { Fragment, type ReactNode } from 'react'
import { parseInline, parseMarkdown, type MarkdownBlock, type MarkdownInline } from '@/lib/markdown'

/**
 * 消息 Markdown 呈现：受限子集（标题/段落/列表/引用/代码/分隔线/链接/加粗/斜体/行内码）。
 * 表格与任务勾选在本层做最小行级预解析；公共 lib 未覆盖的语法按段落原文显示。
 * 外链补 `target=_blank rel=noreferrer`；流式段落可选淡入。
 */

interface AgentMarkdownProps {
  source: string
  streaming?: boolean
}

function renderInline(nodes: readonly MarkdownInline[]): ReactNode {
  return nodes.map((node, index) => {
    switch (node.kind) {
      case 'text':
        return <Fragment key={index}>{node.text}</Fragment>
      case 'code':
        return (
          <code
            key={index}
            className="rounded-xs bg-control-surface px-[0.34em] py-[0.12em] font-mono text-[0.88em]"
          >
            {node.text}
          </code>
        )
      case 'strong':
        return <strong key={index} className="font-semibold">{renderInline(node.children)}</strong>
      case 'em':
        return <em key={index}>{renderInline(node.children)}</em>
      case 'link':
        return (
          <a
            key={index}
            href={node.href}
            target="_blank"
            rel="noreferrer"
            className="text-info underline decoration-line-subtle underline-offset-2 hover:decoration-info"
          >
            {renderInline(node.children)}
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

function isTableRow(line: string): boolean {
  return /^\s*\|.+\|\s*$/.test(line)
}

function isTaskLine(line: string): boolean {
  return /^\s*[-*+]\s+\[[ xX]\]\s+/.test(line)
}

function splitCells(line: string): string[] {
  return line
    .replace(/^\s*\|/, '')
    .replace(/\|\s*$/, '')
    .split('|')
    .map((cell) => cell.trim())
}

function parseExtraBlocks(source: string): { extra: ExtraBlock[]; rest: string } {
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const extra: ExtraBlock[] = []
  const rest: string[] = []
  let index = 0

  while (index < lines.length) {
    const line = lines[index] ?? ''

    if (isTableRow(line)) {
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
      extra.push({ kind: 'table', header, rows })
      continue
    }

    if (isTaskLine(line)) {
      const checked = /^\s*[-*+]\s+\[xX\]\s+/.test(line)
      const text = line.replace(/^\s*[-*+]\s+\[[ xX]\]\s+/, '')
      extra.push({ kind: 'task', checked, children: parseInline(text) })
      index += 1
      continue
    }

    rest.push(line)
    index += 1
  }

  return { extra, rest: rest.join('\n') }
}

function renderBlock(block: MarkdownBlock, key: string): ReactNode {
  switch (block.kind) {
    case 'heading': {
      const level = block.level
      const size =
        level <= 1 ? 'text-heading' : level === 2 ? 'text-heading' : 'text-ui'
      return (
        <div key={key} className={`${size} my-0.5 font-semibold leading-[1.35] text-fg`}>
          {renderInline(block.children)}
        </div>
      )
    }
    case 'paragraph':
      return <p key={key} className="my-0.5">{renderInline(block.children)}</p>
    case 'list':
      return block.ordered ? (
        <ol key={key} className="my-0.5 list-decimal pl-[1.35em]">
          {block.items.map((item, index) => (
            <li key={index} className="pl-[0.15em]">{renderInline(item)}</li>
          ))}
        </ol>
      ) : (
        <ul key={key} className="my-0.5 list-disc pl-[1.35em]">
          {block.items.map((item, index) => (
            <li key={index} className="pl-[0.15em]">{renderInline(item)}</li>
          ))}
        </ul>
      )
    case 'quote':
      return (
        <blockquote key={key} className="my-3 border-l-2 border-line-subtle pl-[0.85em] text-muted">
          {renderInline(block.children)}
        </blockquote>
      )
    case 'code':
      return (
        <div key={key} className="my-2 overflow-x-auto rounded-md border border-line-subtle bg-sunken">
          <pre className="p-3 text-ui leading-[1.55] text-fg">{block.text}</pre>
        </div>
      )
    case 'hr':
      return <hr key={key} className="my-4 border-t border-line-subtle" />
    default:
      return null
  }
}

function renderExtra(block: ExtraBlock, key: string): ReactNode {
  if (block.kind === 'table') {
    return (
      <div key={key} className="my-2 overflow-x-auto">
        <table className="w-full min-w-[320px] text-ui">
          <thead>
            <tr className="bg-control-surface">
              {block.header.map((cell, index) => (
                <th key={index} className="border-b border-line-subtle px-[0.65em] py-[0.48em] text-left font-semibold text-fg">
                  {cell}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {block.rows.map((row, rowIndex) => (
              <tr key={rowIndex}>
                {row.map((cell, cellIndex) => (
                  <td key={cellIndex} className="border-b border-line-subtle px-[0.65em] py-[0.48em] text-muted">
                    {cell}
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
      <input type="checkbox" checked={block.checked} readOnly className="mt-[3px] size-[0.9em] accent-accent" />
      <span>{renderInline(block.children)}</span>
    </label>
  )
}

export function AgentMarkdown({ source, streaming = false }: AgentMarkdownProps) {
  const { extra, rest } = parseExtraBlocks(source)
  const blocks = parseMarkdown(rest)

  return (
    <div
      className={`flex flex-col text-body leading-[1.7] [overflow-wrap:anywhere] ${
        streaming ? 'animate-agent-rise' : ''
      }`}
    >
      {extra.map((block, index) => renderExtra(block, `extra-${index}`))}
      {blocks.map((block, index) => renderBlock(block, `block-${index}`))}
    </div>
  )
}
