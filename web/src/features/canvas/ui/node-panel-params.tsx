import { useState, type JSX } from 'react'
import { ChevronDown } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { FieldDeclaration } from '../model/field-declarations'
import { PARAMS_LABEL_KEY } from '../model/panel-sections'
import type { FieldValue, NodeType } from '../model/types'
import { NodeFieldForm } from './node-field-form'

/**
 * 参数区（老 composer `.canvas-node-composer-parameters`）：可折叠手风琴 + 声明派生的控件。
 *
 * 版式照老值：`margin-top: 0`、`padding-top: --space-1`；折叠箭头 `ChevronDown` 展开时旋转 180°、
 * 过渡 `--motion-dur-base`（老 `duration-200`）。
 * 字段来自调用方按分区取好的 `fields`（`panelFieldsForSection(type, 'params')`），本文件不判断字段名。
 */
export function NodePanelParams(props: {
  nodeId: string
  nodeType: NodeType
  fields: readonly FieldDeclaration[]
  panelWidth: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): JSX.Element | null {
  const t = useT()
  const [open, setOpen] = useState(true)
  if (props.fields.length === 0) return null

  return (
    <section className="pt-1">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((previous) => !previous)}
        className="flex w-full items-center justify-between gap-1 text-left text-label text-muted hover:text-fg"
      >
        <span className="truncate">{t(PARAMS_LABEL_KEY)}</span>
        <ChevronDown
          size={14}
          aria-hidden
          className={`shrink-0 transition-transform duration-[var(--motion-dur-base)] ${
            open ? 'rotate-180' : ''
          }`}
        />
      </button>
      {open ? (
        <div className="mt-2">
          <NodeFieldForm
            nodeId={props.nodeId}
            nodeType={props.nodeType}
            fields={props.fields}
            panelWidth={props.panelWidth}
            onCommitField={props.onCommitField}
          />
        </div>
      ) : null}
    </section>
  )
}