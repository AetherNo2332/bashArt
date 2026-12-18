import { Fragment, type JSX } from 'react'
import {
  parseMarkdown,
  type MarkdownBlock,
  type MarkdownInline,
} from '@/lib/markdown'

/**
 * `text` 节点的 Markdown 预览（受限渲染）。
 *
 * - 渲染成 React 元素，**不生成 HTML 字符串**，因此没有 `dangerouslySetInnerHTML` 的注入面；
 * - 语义子集见 `@/lib/markdown`（标题/段落/列表/引用/围栏代码/分隔线 + 行内 code/strong/em/link）；
 * - 字号/字体/行高一律走 token（`--fs-*` / `--font-*-stack` / `--lh-*` 的 utility），不写 px 字面量；
 * - 表格、任务框、内联 HTML 不解析（原文按段落显示），登记为 D-CANVAS-TEXT-06。
 */
export function MarkdownPreview(props: { source: string }): JSX.Element | null {
  const blocks = parseMarkdown(props.source)
  if (blocks.length === 0) return null

  return (
    <div className="flex min-h-0 w-full flex-col gap-2">
      {blocks.map((block, index) => (
        <Fragment key={index}>{renderBlock(block)}</Fragment>
      ))}
    </div>
  )
}

function renderBlock(block: MarkdownBlock): JSX.Element {
  switch (block.kind) {
    case 'heading': {
      const size =
        block.level === 1
          ? 'text-title'
          : block.level === 2
            ? 'text-heading'
            : block.level === 3
              ? 'text-body font-semibold'
              : 'text-ui font-semibold'
      return <div className={`${size} text-node-text`}>{renderInline(block.children)}</div>
    }
    case 'paragraph':
      return (
        <p className="text-body text-node-text [overflow-wrap:anywhere]">{renderInline(block.children)}</p>
      )
    case 'list':
      return block.ordered ? (
        <ol className="ml-4 list-decimal text-body text-node-text">
          {block.items.map((item, index) => (
            <li key={index}>{renderInline(item)}</li>
          ))}
        </ol>
      ) : (
        <ul className="ml-4 list-disc text-body text-node-text">
          {block.items.map((item, index) => (
            <li key={index}>{renderInline(item)}</li>
          ))}
        </ul>
      )
    case 'quote':
      return (
        <blockquote className="border-l-2 border-node-stroke pl-3 text-body text-node-muted">
          {renderInline(block.children)}
        </blockquote>
      )
    case 'code':
      return (
        <pre className="overflow-x-auto rounded-[var(--r-md)] border border-node-stroke bg-node p-2 font-mono text-caption whitespace-pre text-node-text">
          <code>{block.text}</code>
        </pre>
      )
    case 'hr':
      return <hr className="border-0 border-t border-node-stroke" />
  }
}

function renderInline(nodes: readonly MarkdownInline[]): JSX.Element[] {
  return nodes.map((node, index) => {
    switch (node.kind) {
      case 'text':
        return <Fragment key={index}>{node.text}</Fragment>
      case 'code':
        return (
          <code key={index} className="rounded bg-node px-1 font-mono text-node-text">
            {node.text}
          </code>
        )
      case 'strong':
        return (
          <strong key={index} className="font-semibold">
            {renderInline(node.children)}
          </strong>
        )
      case 'em':
        return (
          <em key={index} className="italic">
            {renderInline(node.children)}
          </em>
        )
      case 'link':
        return (
          <a
            key={index}
            className="text-accent underline underline-offset-2"
            href={node.href}
            rel="noreferrer noopener"
            target="_blank"
          >
            {renderInline(node.children)}
          </a>
        )
      case 'break':
        return <br key={index} />
    }
  })
}