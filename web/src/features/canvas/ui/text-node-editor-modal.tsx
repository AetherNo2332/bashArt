import { useCallback, useEffect, useRef, useState, type JSX } from 'react'
import { X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Segmented } from '@/shared/ui/segmented'
import { panelFieldsForSection } from '../model/panel-sections'
import { labelKeyFor } from '../model/registry'
import { selectFieldValue } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { FieldValue } from '../model/types'
import { MarkdownPreview } from './nodes/markdown-preview'

/**
 * 可编辑文本节点（注册表 `editableContent` 派生）的居中编辑弹窗——独立于 `data-node-panel`。
 *
 * 触发：画布中**双击**文本节点（`CanvasNode` 按注册表 `editableContent` 分派进来）。
 * 单击文本节点仍走老 composer 浮动面板（`NodePanelOverlay` / `data-node-panel`），两者互不混用。
 *
 * 自身挂 `data-text-node-editor`（不是 `data-node-panel`），开合由页面状态管理，不入库、不进导出。
 *
 * 布局照老文本节点编辑弹窗：屏幕中间一张大卡片（遮罩 + 居中面板），
 * 头部左侧类型标题、中间字数统计 + 「文本 | Markdown」分段标签、右侧「画布内容」+ 关闭；
 * 正文随标签切换：
 * - 「文本」：纯文本源码编辑区（等宽、大留白，输入期写本地草稿，失焦提交）；
 * - 「Markdown」：当前内容（含未提交草稿）的受限 Markdown 渲染预览。
 *
 * 表单字段只从声明派生（`panelFieldsForSection(type, 'editor')`），本文件不判断字段名；
 * 写路径与节点内嵌编辑一致：输入期 `setDraft`，失焦 / 关闭 / 卸载时经 `onCommitField` 提交。
 */
type EditorTab = 'text' | 'markdown'

/** 字数统计：拉丁词按空白/标点切分，CJK 按字计（与老弹窗口径一致）。 */
function countWords(content: string): number {
  const latinWords = content.match(/[A-Za-z0-9]+(?:['’-][A-Za-z0-9]+)*/g)?.length ?? 0
  const cjkCharacters = content.match(/[\u3400-\u9fff\uf900-\ufaff]/g)?.length ?? 0
  return latinWords + cjkCharacters
}

export function TextNodeEditorModal(props: {
  nodeId: string
  onClose(): void
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): JSX.Element | null {
  const t = useT()
  const { nodeId } = props
  const node = useCanvasStore((state) => state.document.nodes[nodeId])
  const field = node ? panelFieldsForSection(node.type, 'editor')[0] : undefined
  const fieldKey = field?.key ?? ''
  const value = useCanvasStore((state) =>
    fieldKey ? selectFieldValue(state, nodeId, fieldKey) : undefined,
  )
  const setDraft = useCanvasStore((state) => state.setDraft)
  const [tab, setTab] = useState<EditorTab>('text')
  const text = typeof value === 'string' ? value : ''
  const locked = node?.fields['locked'] === true

  const draftKey = `${nodeId}:${fieldKey}`
  const commitDraft = useCallback(() => {
    if (!fieldKey) return
    const draft = useCanvasStore.getState().drafts[draftKey]
    // 已经提交过（committedOpId 存在）的草稿不重复发命令。
    if (draft === undefined || draft.committedOpId !== undefined) return
    props.onCommitField(nodeId, fieldKey, draft.value)
  }, [draftKey, fieldKey, nodeId, props.onCommitField])

  // 关闭 / Escape / 遮挡层收起都会卸载本弹窗：卸载前把未提交草稿刷出去。
  const commitRef = useRef(commitDraft)
  commitRef.current = commitDraft
  useEffect(() => () => commitRef.current(), [])

  if (!node || !fieldKey) return null

  const handleClose = () => {
    commitDraft()
    props.onClose()
  }

  const characters = text.length
  const words = countWords(text)

  const tabOptions: { value: EditorTab; label: string }[] = [
    { value: 'text', label: t('canvas.nodePanel.text.tab.text') },
    { value: 'markdown', label: t('canvas.nodePanel.text.tab.markdown') },
  ]

  return (
    <div className="fixed inset-0 z-modal flex items-center justify-center p-4">
      <div
        data-text-node-editor-backdrop
        aria-hidden="true"
        className="absolute inset-0 bg-overlay"
        onClick={handleClose}
      />
      <div
        data-text-node-editor
        role="dialog"
        aria-modal="true"
        aria-label={t('canvas.a11y.nodePanel')}
        className="relative flex h-[min(88dvh,840px)] w-[min(1180px,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-line bg-elevated shadow-xl"
      >
        <header className="grid h-14 shrink-0 grid-cols-[1fr_auto_1fr] items-center gap-3 border-b border-line px-4">
          <span className="truncate text-ui font-semibold text-fg">{t(labelKeyFor(node.type))}</span>
          <div className="flex items-center gap-3 justify-self-center">
            <span className="text-label tabular-nums text-muted">
              {t('canvas.nodePanel.text.stats', {
                chars: characters.toLocaleString(),
                words: words.toLocaleString(),
              })}
            </span>
            <Segmented
              value={tab}
              onValueChange={(next) => setTab(next as EditorTab)}
              options={tabOptions}
              aria-label={t('canvas.nodePanel.text.tabs')}
            />
          </div>
          <div className="flex items-center gap-2 justify-self-end">
            <span className="hidden text-label text-muted sm:inline">
              {t('canvas.nodePanel.text.source')}
            </span>
            <button
              type="button"
              aria-label={t('canvas.nodePanel.close')}
              title={t('canvas.nodePanel.close')}
              onClick={handleClose}
              className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-[var(--r-md)] text-muted hover:bg-line-subtle hover:text-fg"
            >
              <X size={16} aria-hidden />
            </button>
          </div>
        </header>

        {tab === 'text' ? (
          <textarea
            autoFocus
            className="min-h-0 flex-1 resize-none bg-transparent px-12 py-7 font-mono text-body leading-[var(--lh-body)] text-fg outline-none placeholder:text-faint"
            placeholder={t('canvas.nodePanel.text.placeholder')}
            aria-label={t('canvas.nodePanel.text.editorLabel')}
            value={text}
            readOnly={locked}
            onChange={(event) =>
              setDraft({
                nodeId,
                path: fieldKey,
                value: event.target.value,
                baseRevision: useCanvasStore.getState().document.revision,
              })
            }
            onBlur={commitDraft}
          />
        ) : (
          <div className="min-h-0 flex-1 overflow-y-auto px-12 py-7">
            {text.trim() === '' ? (
              <p className="text-body text-faint">{t('canvas.nodePanel.text.emptyPreview')}</p>
            ) : (
              <div className="mx-auto w-full max-w-[720px]">
                <MarkdownPreview source={text} />
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}