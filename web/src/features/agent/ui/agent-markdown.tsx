import { Fragment, type ReactNode } from 'react'
import {
  isSafeHref,
  parseMarkdown,
  type MarkdownBlock,
  type MarkdownInline,
} from '@/lib/markdown'

/**
 * 助手 Markdown 受限渲染：复用 `@/lib/markdown` 纯解析，输出 React 元素，
 * 不生成 HTML 字符串；语义子集与 canvas 文本节点一致。
 */

function renderInline(children: readonly MarkdownInline[]): ReactNode {
  return children.map((inline, index) => {
    switch (inline.kind) {
      case 'text':
        return <Fragment key={index}>{inline.text}</Fragment>
      case 'code':
        return (
          <code
            key={index}
            className="rounded-xs bg-sunken px-1 py-0.5 font-mono text-ui text-fg"
          >
            {inline.text}
          </code>
        )
      case 'strong':
        return <strong key={index}>{renderInline(inline.children)}</strong>
      case 'em':
        return <em key={index}>{renderInline(inline.children)}</em>
      case 'link':
        return isSafeHref(inline.href) ? (
          <a key={index} href={inline.href} className="text-info underline">
            {renderInline(inline.children)}
          </a>
        ) : (
          <Fragment key={index}>{renderInline(inline.children)}</Fragment>
        )
      case 'break':
        return <br key={index} />
      default:
        return null
    }
  })
}

function renderBlock(block: MarkdownBlock): ReactNode {
  switch (block.kind) {
    case 'heading': {
      const size =
        block.level <= 2 ? 'text-heading' : block.level === 3 ? 'text-body font-semibold' : 'text-ui font-semibold'
      return <div className={`${size} text-fg`}>{renderInline(block.children)}</div>
    }
    case 'paragraph':
      return (
        <p className="text-body text-fg [overflow-wrap:anywhere]">{renderInline(block.children)}</p>
      )
    case 'list':
      return block.ordered ? (
        <ol className="ml-4 list-decimal text-body text-fg">
          {block.items.map((item, index) => (
            <li key={index}>{renderInline(item)}</li>
          ))}
        </ol>
      ) : (
        <ul className="ml-4 list-disc text-body text-fg">
          {block.items.map((item, index) => (
            <li key={index}>{renderInline(item)}</li>
          ))}
        </ul>
      )
    case 'quote':
      return (
        <blockquote className="border-l-2 border-line-subtle pl-3 text-body text-muted">
          {renderInline(block.children)}
        </blockquote>
      )
    case 'code':
      return (
        <pre className="overflow-x-auto rounded-md bg-sunken p-3 font-mono text-ui text-fg">
          <code>{block.text}</code>
        </pre>
      )
    case 'hr':
      return <hr className="border-line-subtle" />
    default:
      return null
  }
}

export function AgentMarkdown({ source }: { source: string }) {
  const blocks = parseMarkdown(source)
  if (blocks.length === 0) return null
  return (
    <div className="flex min-h-0 w-full flex-col gap-2">
      {blocks.map((block, index) => (
        <Fragment key={index}>{renderBlock(block)}</Fragment>
      ))}
    </div>
  )
}
