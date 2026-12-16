import { useState, type JSX } from 'react'
import { Eye, PenLine } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Textarea } from '@/shared/ui/textarea'
import type { FieldDeclaration } from '../model/field-declarations'
import { selectFieldValue } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { FieldValue } from '../model/types'
import { MarkdownPreview } from './nodes/markdown-preview'

/**
 * 面板内 Markdown 正文编辑（`text.content` 存 Markdown 源码）。
 *
 * - 宽面板：源码 | 实时预览两栏，预览跟随本地草稿（草稿与提交仍走既有
 *   `setDraft` / `onCommitField` 通道，不新增提交通道）；
 * - 窄面板（宽度低于阈值）：降级为源码 / 预览切换，切换状态只是本地投影，不落库。
 *
 * 受限渲染复用 `MarkdownPreview`（React 元素输出，无 HTML 注入面）。
 * 窄面板切换按钮带可读标签（`canvas.nodePanel.editor.source` / `.preview`），不做图标-only。
 *
 * // D-B05：老 composer 的编辑区可拖高度手柄、放大编辑 Modal、尺寸标签交互不做；
 * 编辑区高度走 `--composer-editor-min-h` / `--composer-editor-max-h`（160 → 276，超出滚动）。
 */

/** 窄面板降级阈值：面板实测宽度低于此值不收两栏（规格约 520）。 */
export const MARKDOWN_SPLIT_MIN_WIDTH = 520

/** 宽栏谓词：未测到宽度时按宽栏处理（首次布局前不闪窄栏）。 */
export function isMarkdownSplitWide(panelWidth: number | undefined): boolean {
  return panelWidth === undefined || panelWidth >= MARKDOWN_SPLIT_MIN_WIDTH
}

type EditorView = 'source' | 'preview'

export function NodePanelMarkdownEditor(props: {
  nodeId: string
  field: FieldDeclaration
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): JSX.Element {
  const t = useT()
  const { nodeId, field, panelWidth, onCommitField } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const setDraft = useCanvasStore((state) => state.setDraft)
  const text = typeof value === 'string' ? value : ''
  const [view, setView] = useState<EditorView>('source')

  const wide = isMarkdownSplitWide(panelWidth)

  const commit = () => {
    const draft = useCanvasStore.getState().drafts[`${nodeId}:${field.key}`]
    if (draft !== undefined) onCommitField(nodeId, field.key, draft.value)
  }

  const textarea = (
    <Textarea
      className="min-h-[var(--composer-editor-min-h)] max-h-[var(--composer-editor-max-h)] w-full overflow-y-auto font-mono"
      placeholder={t('canvas.node.placeholder')}
      value={text}
      onChange={(event) =>
        setDraft({
          nodeId,
          path: field.key,
          value: event.target.value,
          baseRevision: useCanvasStore.getState().document.revision,
        })
      }
      onBlur={commit}
    />
  )

  const preview = (
    <div className="min-h-[var(--composer-editor-min-h)] overflow-y-auto rounded-md border border-line-subtle p-2">
      <MarkdownPreview source={text} />
    </div>
  )

  if (wide) {
    return (
      <div className="grid grid-cols-2 gap-3">
        <div className="min-w-0">{textarea}</div>
        <div className="min-w-0">{preview}</div>
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-end gap-1">
        <button
          type="button"
          aria-pressed={view === 'source'}
          aria-label={t('canvas.nodePanel.editor.source')}
          title={t('canvas.nodePanel.editor.source')}
          onClick={() => setView('source')}
          className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-line-subtle hover:text-fg"
        >
          <PenLine size={13} aria-hidden />
        </button>
        <button
          type="button"
          aria-pressed={view === 'preview'}
          aria-label={t('canvas.nodePanel.editor.preview')}
          title={t('canvas.nodePanel.editor.preview')}
          onClick={() => setView('preview')}
          className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-line-subtle hover:text-fg"
        >
          <Eye size={13} aria-hidden />
        </button>
      </div>
      {view === 'source' ? textarea : preview}
    </div>
  )
}
