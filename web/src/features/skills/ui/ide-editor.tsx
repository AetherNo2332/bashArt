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

function PreviewPane(props: { content: string }) {
  return (
    <pre className="h-full overflow-y-auto whitespace-pre-wrap break-words px-4 py-3 font-mono text-caption leading-[var(--lh-body)] text-fg">
      {props.content}
    </pre>
  )
}

/** 编辑区：纯编辑 / 分栏（编辑 + 预览）/ 预览三态；只读模式下输入框禁用。 */
export function IdeEditor(props: IdeEditorProps) {
  if (props.view === 'preview') {
    return (
      <section className="min-h-0 flex-1 overflow-hidden bg-surface">
        <PreviewPane content={props.content} />
      </section>
    )
  }

  if (props.view === 'split') {
    return (
      <section className="grid min-h-0 flex-1 grid-cols-2 divide-x divide-line bg-surface">
        <EditorTextarea {...props} />
        <PreviewPane content={props.content} />
      </section>
    )
  }

  return (
    <section className="min-h-0 flex-1 overflow-hidden bg-surface">
      <EditorTextarea {...props} />
    </section>
  )
}
