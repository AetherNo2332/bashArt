import { type ReactNode } from 'react'
import { Textarea } from '@/shared/ui/textarea'
import type { IdeViewMode } from '../model/types'

export interface IdeEditorProps {
  view: IdeViewMode
  content: string
  readonly: boolean
  activePath: string | null
  onChange: (path: string, content: string) => void
}

function EditorTextarea(props: IdeEditorProps) {
  return (
    <Textarea
      rows={12}
      disabled={props.readonly}
      className="h-full resize-none rounded-none border-0 bg-transparent font-mono text-caption leading-[var(--lh-body)] text-fg"
      value={props.content}
      onChange={(event) => {
        if (props.activePath !== null) props.onChange(props.activePath, event.target.value)
      }}
    />
  )
}

/** 轻量安全的纯 React Markdown 块渲染（无 dangerouslySetInnerHTML）。 */
function renderMarkdownBlocks(content: string): ReactNode[] {
  const lines = content.split('\n')
  const blocks: ReactNode[] = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i] ?? ''
    if (line.trim().startsWith('```')) {
      const codeLines: string[] = []
      i += 1
      while (i < lines.length && !(lines[i] ?? '').trim().startsWith('```')) {
        codeLines.push(lines[i] ?? '')
        i += 1
      }
      i += 1
      blocks.push(
        <pre key={`code-${i}`} className="my-2 overflow-x-auto rounded-md bg-sunken p-3 font-mono text-caption text-fg">
          {codeLines.join('\n')}
        </pre>,
      )
      continue
    }
    if (line.startsWith('### ')) {
      blocks.push(<h3 key={`h3-${i}`} className="mt-3 text-ui font-semibold text-fg">{line.slice(4)}</h3>)
      i += 1
      continue
    }
    if (line.startsWith('## ')) {
      blocks.push(<h2 key={`h2-${i}`} className="mt-4 text-heading font-semibold text-fg">{line.slice(3)}</h2>)
      i += 1
      continue
    }
    if (line.startsWith('# ')) {
      blocks.push(<h1 key={`h1-${i}`} className="mt-2 text-title font-semibold text-fg">{line.slice(2)}</h1>)
      i += 1
      continue
    }
    if (line.trim().startsWith('- ') || line.trim().startsWith('* ')) {
      const items: string[] = []
      while (i < lines.length) {
        const trimmed = (lines[i] ?? '').trim()
        if (!trimmed.startsWith('- ') && !trimmed.startsWith('* ')) break
        items.push(trimmed.slice(2))
        i += 1
      }
      blocks.push(
        <ul key={`ul-${i}`} className="my-2 list-disc space-y-1 pl-5 text-body text-fg">
          {items.map((item, idx) => (
            <li key={idx}>{item}</li>
          ))}
        </ul>,
      )
      continue
    }
    if (line.trim() === '') {
      i += 1
      continue
    }
    blocks.push(<p key={`p-${i}`} className="my-1.5 whitespace-pre-wrap break-words text-body leading-[var(--lh-body)] text-fg">{line}</p>)
    i += 1
  }
  return blocks
}

function PreviewPane(props: { content: string; activePath: string | null }) {
  const isMarkdown = !props.activePath || /\.(md|markdown)$/i.test(props.activePath)
  if (!isMarkdown) {
    return (
      <pre className="h-full overflow-y-auto whitespace-pre-wrap break-words px-4 py-3 font-mono text-caption leading-[var(--lh-body)] text-fg">
        {props.content}
      </pre>
    )
  }
  return (
    <div className="h-full overflow-y-auto px-5 py-4">
      {renderMarkdownBlocks(props.content)}
    </div>
  )
}

/** 编辑区：纯编辑 / 分栏（编辑 + 预览）/ 预览三态；只读模式下输入框禁用。 */
export function IdeEditor(props: IdeEditorProps) {
  if (props.view === 'preview') {
    return (
      <section className="min-h-0 flex-1 overflow-hidden bg-surface">
        <PreviewPane content={props.content} activePath={props.activePath} />
      </section>
    )
  }

  if (props.view === 'split') {
    return (
      <section className="grid min-h-0 flex-1 grid-cols-2 divide-x divide-line bg-surface">
        <EditorTextarea {...props} />
        <PreviewPane content={props.content} activePath={props.activePath} />
      </section>
    )
  }

  return (
    <section className="min-h-0 flex-1 overflow-hidden bg-surface">
      <EditorTextarea {...props} />
    </section>
  )
}
