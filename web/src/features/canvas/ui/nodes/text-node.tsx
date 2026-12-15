import { useState, type JSX } from 'react'
import { useT } from '@/i18n/react'
import { Textarea } from '@/shared/ui/textarea'
import { selectFieldValue, selectHasDraft, selectServerChangedWhileDirty } from '../../model/selectors'
import { useCanvasStore } from '../../model/store'
import type { CanvasNode, FieldValue } from '../../model/types'
import { MarkdownPreview } from './markdown-preview'

/**
 * text 节点内容体：`content` 存纯文本或 Markdown 源码（Markdown 不设独立节点类型）。
 *
 * 两种呈现，状态只有本地 `editing`：
 * - 非编辑态：受限渲染的 Markdown 预览（`MarkdownPreview`），空内容显示"双击输入内容"；
 * - 编辑态：双击进入，节点内只给源码（textarea）；"源码 | 预览"分栏是**面板**的职责
 *   （`node-panel-markdown-editor`），节点本体不重复实现同一套分栏，避免两处阈值与布局分叉。
 *
 * 输入期只写本地草稿（不逐键提交）；失焦 / Mod+Enter 提交并退出编辑，Esc 放弃草稿。
 * 不画外壳、不画标题栏。
 */
export function TextNode(props: {
  node: CanvasNode
  onCommitField: (nodeId: string, path: string, value: FieldValue) => void
}): JSX.Element {
  const t = useT()
  const { node, onCommitField } = props
  const content = useCanvasStore((state) => selectFieldValue(state, node.id, 'content'))
  const hasDraft = useCanvasStore((state) => selectHasDraft(state, node.id, 'content'))
  const serverChanged = useCanvasStore((state) =>
    selectServerChangedWhileDirty(state, node.id, 'content'),
  )
  const setDraft = useCanvasStore((state) => state.setDraft)
  const clearDraft = useCanvasStore((state) => state.clearDraft)

  const locked = node.fields['locked'] === true
  const value = typeof content === 'string' ? content : ''
  const [editing, setEditing] = useState(false)

  const commit = () => {
    const draft = useCanvasStore.getState().drafts[`${node.id}:content`]
    if (draft) onCommitField(node.id, 'content', draft.value)
  }

  const stopEditing = () => {
    commit()
    setEditing(false)
  }

  const discardAndStop = () => {
    clearDraft(node.id, 'content')
    setEditing(false)
  }

  const startEditing = () => {
    if (locked) return
    setEditing(true)
  }

  const badges = (
    <div className="pointer-events-none absolute right-1.5 top-1.5 flex items-center gap-1">
      {serverChanged ? (
        <span className="text-[length:var(--node-badge-fs)] text-warning" title={t('canvas.conflict.serverChanged')}>
          *
        </span>
      ) : null}
      {hasDraft ? (
        <span className="rounded bg-warning-soft px-1 py-0.5 text-[length:var(--node-badge-fs)] text-warning">
          {t('canvas.draft.badge')}
        </span>
      ) : null}
    </div>
  )

  if (!editing) {
    return (
      <div
        className="relative h-full overflow-y-auto px-4 py-3"
        onDoubleClick={(event) => {
          // 预览态的"双击编辑"是本节点的交互，不再冒泡去开设置面板。
          event.stopPropagation()
          startEditing()
        }}
      >
        {value.trim() === '' ? (
          <p className="text-body text-node-placeholder">{t('canvas.node.empty.text')}</p>
        ) : (
          <MarkdownPreview source={value} />
        )}
      </div>
    )
  }

  const textarea = (
    <Textarea
      autoFocus
      className="h-full w-full resize-none border-0 bg-transparent font-mono whitespace-pre-wrap text-node-text placeholder:text-node-placeholder"
      placeholder={t('canvas.node.placeholder')}
      value={value}
      readOnly={locked}
      onChange={(event) =>
        setDraft({
          nodeId: node.id,
          path: 'content',
          value: event.target.value,
          baseRevision: useCanvasStore.getState().document.revision,
        })
      }
      onBlur={stopEditing}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.preventDefault()
          discardAndStop()
          return
        }
        if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
          event.preventDefault()
          stopEditing()
        }
      }}
    />
  )

  return (
    <div className="relative flex h-full min-h-0 flex-col px-4 py-3">
      {hasDraft || serverChanged ? badges : null}
      {textarea}
    </div>
  )
}