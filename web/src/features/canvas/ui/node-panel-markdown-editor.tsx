import { useState, type JSX, type ReactNode } from 'react'
import { Eye, PenLine } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Segmented } from '@/shared/ui/segmented'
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
 * 窄面板切换走 shared/ui `Segmented`（带可读标签 `canvas.nodePanel.editor.source` / `.preview`，
 * 不做图标-only）；切换态仍是本地投影，不落库。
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

  // 窄栏模式切换：Segmented 的 value/onValueChange 只驱动本地 view，不写草稿 / 不提交。
  const views: { value: EditorView; label: ReactNode }[] = [
    {
      value: 'source',
      label: (
        <span className="inline-flex items-center gap-1">
          <PenLine size={12} aria-hidden />
          {t('canvas.nodePanel.editor.source')}
        </span>
      ),
    },
    {
      value: 'preview',
      label: (
        <span className="inline-flex items-center gap-1">
          <Eye size={12} aria-hidden />
          {t('canvas.nodePanel.editor.preview')}
        </span>
      ),
    },
  ]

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
      <div className="flex items-center justify-end">
        <Segmented
          value={view}
          onValueChange={(next) => setView(next as EditorView)}
          options={views}
        />
      </div>
      {view === 'source' ? textarea : preview}
    </div>
  )
}
