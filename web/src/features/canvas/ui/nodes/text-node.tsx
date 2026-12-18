import type { JSX } from 'react'
import { useT } from '@/i18n/react'
import { selectFieldValue, selectHasDraft, selectServerChangedWhileDirty } from '../../model/selectors'
import { useCanvasStore } from '../../model/store'
import type { CanvasNode, FieldValue } from '../../model/types'
import { MarkdownPreview } from './markdown-preview'

/**
 * text 节点内容体：`content` 存纯文本或 Markdown 源码（Markdown 不设独立节点类型）。
 *
 * 节点本体只做展示：受限渲染的 `MarkdownPreview`，空内容显示"双击输入内容"。
 * **不再承担编辑**：双击文本节点由 `CanvasNode` 壳按注册表分派打开独立的居中编辑弹窗
 * （`TextNodeEditorModal`，挂 `data-text-node-editor`），节点内不再插入光标 / 起 textarea。
 * 单击仍由节点壳唤醒老 composer 浮动面板（`data-node-panel`）。
 */
export function TextNode(props: {
  node: CanvasNode
  onCommitField: (nodeId: string, path: string, value: FieldValue) => void
}): JSX.Element {
  const t = useT()
  const { node } = props
  const content = useCanvasStore((state) => selectFieldValue(state, node.id, 'content'))
  const hasDraft = useCanvasStore((state) => selectHasDraft(state, node.id, 'content'))
  const serverChanged = useCanvasStore((state) =>
    selectServerChangedWhileDirty(state, node.id, 'content'),
  )

  const value = typeof content === 'string' ? content : ''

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

  return (
    <div className="relative h-full overflow-y-auto px-4 py-3">
      {hasDraft || serverChanged ? badges : null}
      {value.trim() === '' ? (
        <p className="text-body text-node-placeholder">{t('canvas.node.empty.text')}</p>
      ) : (
        <MarkdownPreview source={value} />
      )}
    </div>
  )
}