import type { ReactNode } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { cn } from './cn'

/**
 * 受控 GFM Markdown 渲染器（纯展示，无 IO / 无端口）。
 *
 * 安全口径（对齐公告正文裁定 N2）：
 * - `skipHtml`：原始 HTML 不解析、不落 DOM，避免注入；
 * - 链接只允许 http/https 或站内根路径 `/`；其余协议（javascript: 等）降级为纯文本；
 * - 外链 `target=_blank` 并带 `rel="noopener noreferrer"`；
 * - 表格 / 删除线 / 任务列表等 GFM 语法经 `remark-gfm` 启用。
 *
 * 样式只复用既有 token 工具类，不在这里新增调色板或字号。
 */

/** 链接是否可渲染：http(s) 绝对地址，或站内根相对路径。 */
function isSafeHref(href: string | undefined): boolean {
  if (href === undefined || href === '') return false
  if (href.startsWith('/')) return true
  return /^https?:\/\//i.test(href)
}

export interface MarkdownProps {
  content: string
  className?: string
}

export function Markdown({ content, className }: MarkdownProps) {
  return (
    <div
      className={cn(
        'flex flex-col gap-1.5 text-caption leading-[var(--lh-body)] text-fg',
        className,
      )}
    >
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        skipHtml
        components={{
          a({ href, children }) {
            if (!isSafeHref(href)) return <>{children}</>
            return (
              <a href={href} target="_blank" rel="noopener noreferrer" className="text-accent underline">
                {children as ReactNode}
              </a>
            )
          },
          p({ children }) {
            return <p className="m-0">{children as ReactNode}</p>
          },
          ul({ children }) {
            return <ul className="m-0 flex flex-col gap-1 pl-4">{children as ReactNode}</ul>
          },
          ol({ children }) {
            return <ol className="m-0 flex list-decimal flex-col gap-1 pl-4">{children as ReactNode}</ol>
          },
          li({ children }) {
            return <li className="m-0">{children as ReactNode}</li>
          },
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
