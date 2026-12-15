import type { ReactElement } from 'react'
import { Check } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import type { FieldDeclaration } from '../model/field-declarations'
import { fieldLabelKey } from '../model/panel-fields'
import { descriptorFor } from '../model/registry'
import { selectFieldValue } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { FieldValue, NodeType } from '../model/types'
import { NodePanelMarkdownEditor } from './node-panel-markdown-editor'

/**
 * 按字段声明生成的表单。
 *
 * 三件事全部来自声明，本文件不做任何字段名判断：
 * - **渲染哪些字段**：调用方按分区从 `panelFieldsForSection` 取（可写 + `control !== 'none'`）；
 * - **用什么控件**：`field.control`（`text` / `longtext` / `number` / `select` / `switch`）；
 * - **标签文案**：约定 `canvas.field.<key>`（`i18n:gen` 对照声明校验，缺则红）。
 *
 * 写路径与节点内嵌编辑一致：输入期只写本地草稿（带 baseRevision），
 * 失焦 / 选择项时经 `onCommitField` 提交一条字段写入。
 */
export function NodeFieldForm(props: {
  nodeId: string
  nodeType: NodeType
  fields: readonly FieldDeclaration[]
  /** 面板实测宽度：仅用于 Markdown 编辑区分栏降级；未测量时按宽栏处理。 */
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): ReactElement | null {
  if (props.fields.length === 0) return null

  return (
    <div className="flex flex-col gap-3">
      {props.fields.map((field) => (
        <FieldControl
          key={field.key}
          nodeId={props.nodeId}
          nodeType={props.nodeType}
          field={field}
          panelWidth={props.panelWidth}
          onCommitField={props.onCommitField}
        />
      ))}
    </div>
  )
}

interface FieldProps {
  nodeId: string
  nodeType: NodeType
  field: FieldDeclaration
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}

function FieldControl(props: FieldProps) {
  switch (props.field.control) {
    case 'longtext':
      return <LongTextField {...props} />
    case 'text':
      return <TextField {...props} />
    case 'number':
      return <NumberField {...props} />
    case 'select':
      return <SelectField {...props} />
    case 'switch':
      return <SwitchField {...props} />
    case 'none':
      // `panelFieldsFor` 已滤掉 none；这里只是穷尽 switch 的兜底。
      return null
  }
}

function readDraft(nodeId: string, key: string): FieldValue | undefined {
  const draft = useCanvasStore.getState().drafts[`${nodeId}:${key}`]
  return draft?.value
}

function writeDraft(nodeId: string, key: string, value: FieldValue): void {
  useCanvasStore.getState().setDraft({
    nodeId,
    path: key,
    value,
    baseRevision: useCanvasStore.getState().document.revision,
  })
}

function FieldLabel(props: { field: FieldDeclaration }) {
  const t = useT()
  return <span className="mb-1 block text-label text-muted">{t(fieldLabelKey(props.field))}</span>
}

function TextField(props: FieldProps) {
  const { nodeId, field } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const text = typeof value === 'string' ? value : typeof value === 'number' ? String(value) : ''

  const commit = () => {
    const draft = readDraft(nodeId, field.key)
    if (draft !== undefined) props.onCommitField(nodeId, field.key, draft)
  }

  return (
    <label className="block">
      <FieldLabel field={field} />
      <Input
        value={text}
        onChange={(event) => writeDraft(nodeId, field.key, event.target.value)}
        onBlur={commit}
      />
    </label>
  )
}

function LongTextField(props: FieldProps) {
  // 可编辑内容类型（注册表 `editableContent`）的长文本走 Markdown 源码/预览编辑区；
  // 其余长文本仍是普通多行输入。派生自注册表 + control，不看字段名。
  const markdown = descriptorFor(props.nodeType)?.editableContent === true
  if (markdown) {
    return (
      <NodePanelMarkdownEditor
        nodeId={props.nodeId}
        field={props.field}
        panelWidth={props.panelWidth}
        onCommitField={props.onCommitField}
      />
    )
  }

  const { nodeId, field } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const text = typeof value === 'string' ? value : ''

  const commit = () => {
    const draft = readDraft(nodeId, field.key)
    if (draft !== undefined) props.onCommitField(nodeId, field.key, draft)
  }

  return (
    <label className="block">
      <FieldLabel field={field} />
      <Textarea
        className="min-h-[var(--composer-editor-min-h)] max-h-[var(--composer-editor-max-h)] overflow-y-auto"
        value={text}
        onChange={(event) => writeDraft(nodeId, field.key, event.target.value)}
        onBlur={commit}
      />
    </label>
  )
}

function NumberField(props: FieldProps) {
  const { nodeId, field } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const clearDraft = useCanvasStore((state) => state.clearDraft)
  const text = typeof value === 'number' || typeof value === 'string' ? String(value) : ''

  const commit = () => {
    const draft = readDraft(nodeId, field.key)
    if (draft === undefined) return
    const number = Number(draft)
    if (!Number.isFinite(number)) {
      clearDraft(nodeId, field.key)
      return
    }
    // 面板的 number 控件只服务非几何字段（count / seed / duration）：取整后提交。
    // 几何下界（宽高）归画布拖拽与 resize，不在面板夹。
    props.onCommitField(nodeId, field.key, Math.round(number))
  }

  return (
    <label className="block">
      <FieldLabel field={field} />
      <Input
        type="number"
        value={text}
        onChange={(event) => writeDraft(nodeId, field.key, event.target.value)}
        onBlur={commit}
      />
    </label>
  )
}

function SelectField(props: FieldProps) {
  const { nodeId, field } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  // D-B02：候选目前是声明里的静态枚举；真实候选目录（模型 / 比例 / 尺寸）归 logicalmodel，未接。
  const options = field.values ?? []
  const display = typeof value === 'string' && value.length > 0 ? value : t(fieldLabelKey(field))

  return (
    <div className="block">
      <FieldLabel field={field} />
      <Dropdown
        align="start"
        trigger={
          <Button variant="outline" size="sm" className="w-full justify-between">
            <span className="truncate">{display}</span>
          </Button>
        }
      >
        {options.map((option) => (
          <DropdownItem key={option} onSelect={() => props.onCommitField(nodeId, field.key, option)}>
            {value === option ? (
              <Check size={14} aria-hidden className="text-accent" />
            ) : (
              <span className="w-3.5" aria-hidden />
            )}
            <span>{option}</span>
          </DropdownItem>
        ))}
      </Dropdown>
    </div>
  )
}

function SwitchField(props: FieldProps) {
  const { nodeId, field } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))

  return (
    <label className="flex items-center gap-2">
      <input
        type="checkbox"
        checked={value === true}
        onChange={(event) => props.onCommitField(nodeId, field.key, event.target.checked)}
      />
      <span className="text-label text-muted">{t(fieldLabelKey(field))}</span>
    </label>
  )
}
