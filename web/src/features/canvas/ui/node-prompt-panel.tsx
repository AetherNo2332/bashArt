import type { ReactElement } from 'react'
import { slotDeclarationFor } from '../model/field-declarations'
import { panelFieldsForSection } from '../model/panel-sections'
import type { CanvasNode, FieldValue } from '../model/types'
import { NodeFieldForm } from './node-field-form'
import { NodePanelReferences } from './node-panel-references'

/**
 * 编辑区（老 composer 的 prompt editor：参考素材架 + 正文输入）。
 *
 * - 字段只取 editor 分区（`domain=content` 的正文控件）；数量等生成参数归 params 分区；
 * - 参考素材骨架见 `NodePanelReferences`（D-B03，本轮 disabled 空态）；
 * - 草稿 → 失焦提交复用 `NodeFieldForm` 的同一条通道，不另写 draft 逻辑；
 * - 版式照 `.canvas-node-composer-editor`：`margin-top: --space-1`、`border-radius: --r-md`、
 *   `overflow: hidden`（编辑器内部的滚动由 `NodeFieldForm` 的 textarea 自己承担）。
 */
export function NodePromptPanel(props: {
  node: CanvasNode
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): ReactElement {
  const { node, panelWidth, onCommitField } = props
  const fields = panelFieldsForSection(node.type, 'editor')
  const acceptedKindCount = slotDeclarationFor(node.type)?.accept?.length ?? 0

  return (
    <div className="mt-1 flex flex-col gap-3 overflow-hidden rounded-[var(--r-md)]">
      <NodePanelReferences acceptedKindCount={acceptedKindCount} />
      <NodeFieldForm
        nodeId={node.id}
        nodeType={node.type}
        fields={fields}
        panelWidth={panelWidth}
        onCommitField={onCommitField}
      />
    </div>
  )
}
