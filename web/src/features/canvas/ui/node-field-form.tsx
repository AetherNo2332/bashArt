import type { ReactElement } from 'react'
import { useT } from '@/i18n/react'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type { FieldDeclaration } from '../model/field-declarations'
import { clampGenerationCount, GENERATION_COUNT_MAX } from '../model/generation-count'
import { fieldLabelKey } from '../model/panel-fields'
import { descriptorFor } from '../model/registry'
import { selectFieldValue } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import type { FieldValue, NodeType } from '../model/types'
import { CountStepper } from './count-stepper'
import { NodePanelMarkdownEditor } from './node-panel-markdown-editor'
import { RatioPicker } from './ratio-picker'

/**
 * 按字段声明生成的表单。
 *
 * 三件事全部来自声明，本文件不做任何字段名判断：
 * - **渲染哪些字段**：调用方按分区从 `panelFieldsForSection` 取（可写 + `control !== 'none'`）；
 * - **用什么控件**：`field.control`（`text` / `longtext` / `number` / `select` / `ratio` / `stepper` / `switch`）；
 * - **标签文案**：约定 `canvas.field.<key>`（`i18n:gen` 对照声明校验，缺则红）。
 *
 * 控件一律取 `shared/ui` 通用件（number→InputNumber、select→Select、switch→Switch，
 * 其余→Input / Textarea）：只换外观实现，声明结构与事件流不变。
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
  /** 长文本呈现：`composer` = 老文本 composer 的无标签提示词输入区；默认沿用声明控件。 */
  longtextVariant?: 'default' | 'composer'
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
          longtextVariant={props.longtextVariant}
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
  longtextVariant?: 'default' | 'composer'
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
    case 'ratio':
      return <RatioField {...props} />
    case 'stepper':
      return <StepperField {...props} />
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
  if (props.longtextVariant === 'composer') return <ComposerLongTextField {...props} />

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

  return <PlainLongTextField {...props} />
}

function PlainLongTextField(props: FieldProps) {
  const { nodeId, field, onCommitField } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const text = typeof value === 'string' ? value : ''

  const commit = () => {
    const draft = readDraft(nodeId, field.key)
    if (draft !== undefined) onCommitField(nodeId, field.key, draft)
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

/**
 * 老文本 composer 的提示词输入区：无字段标签、透明底、大留白、占位「请输入你想要生成的文本内容」。
 * 仍是同一条声明字段 + 草稿 → `onCommitField` 通道，不新增字段 / 提交路径。
 */
function ComposerLongTextField(props: FieldProps) {
  const t = useT()
  const { nodeId, field, onCommitField } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const text = typeof value === 'string' ? value : ''

  const commit = () => {
    const draft = readDraft(nodeId, field.key)
    if (draft !== undefined) onCommitField(nodeId, field.key, draft)
  }

  return (
    <textarea
      className="min-h-[var(--composer-editor-min-h)] max-h-[var(--composer-editor-max-h)] w-full resize-none overflow-y-auto border-none bg-transparent p-1 text-body leading-[var(--lh-body)] text-fg outline-none placeholder:text-faint"
      placeholder={t('canvas.nodePanel.text.promptPlaceholder')}
      aria-label={t('canvas.nodePanel.text.promptLabel')}
      value={text}
      onChange={(event) => writeDraft(nodeId, field.key, event.target.value)}
      onBlur={commit}
    />
  )
}

function NumberField(props: FieldProps) {
  const { nodeId, field } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const clearDraft = useCanvasStore((state) => state.clearDraft)
  // 草稿 / 服务端值可能是字符串（历史草稿），统一成有限 number 交给 InputNumber。
  const parsed = typeof value === 'number' || typeof value === 'string' ? Number(value) : Number.NaN
  const numeric = value !== '' && Number.isFinite(parsed) ? parsed : undefined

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
      <InputNumber
        value={numeric}
        onChange={(next) => writeDraft(nodeId, field.key, next)}
        onBlur={commit}
        className="w-full"
      />
    </label>
  )
}

function SelectField(props: FieldProps) {
  const { nodeId, field } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  // 候选来自生成物 node-declarations.json 的 values（源头是后端 node 声明表），
  // 例如新增的 sizeSource 就按声明的 select + 枚举直接渲染，前端不写第二份值域。
  // D-B02 现状：protocol capabilities 已随 /admin/protocols 运行时下发，并在 admin
  // 能力编辑器消费；但 canvas 侧没有"当前节点 model → protocol"的可消费链路——
  // 公共模型目录不带 protocol，带 protocol 的 channeladmin 目录是 admin 端点。
  // 因此这里不硬造映射 / 不深 import，继续用声明候选；后续由后端在 node 读视图
  // 下发 capability 候选，或暴露非管理员查询端口后再切 capability 门面。
  const options = field.values ?? []
  const selected = typeof value === 'string' && value.length > 0 ? value : undefined

  return (
    <div className="block">
      <FieldLabel field={field} />
      <Select
        value={selected}
        onValueChange={(next: string) => props.onCommitField(nodeId, field.key, next)}
        options={options.map((option) => ({ value: option, label: option }))}
        placeholder={t(fieldLabelKey(field))}
        className="w-full"
      />
    </div>
  )
}

/**
 * 比例选择：候选与 select 同源，取生成物声明的 `field.values`（protocol capabilities
 * 的 canvas 消费链路尚未具备，见 SelectField 注释），外观换成等比矩形图标网格（老 ImageSizePicker）。
 * 选中即提交（与 select 同一条即时写路径，不走草稿）。
 */
function RatioField(props: FieldProps) {
  const { nodeId, field, onCommitField } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const selected = typeof value === 'string' && value.length > 0 ? value : undefined

  return (
    <div className="block">
      <FieldLabel field={field} />
      <RatioPicker
        value={selected}
        options={field.values ?? []}
        ariaLabel={t(fieldLabelKey(field))}
        onValueChange={(next) => onCommitField(nodeId, field.key, next)}
      />
    </div>
  )
}

/**
 * 计数字段：快捷胶囊 + 自定义步进输入（老生成张数选择器），点击即提交。
 * 原值可能是字符串（历史草稿）或空，统一收敛到 1..GENERATION_COUNT_MAX。
 */
function StepperField(props: FieldProps) {
  const { nodeId, field, onCommitField } = props
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const parsed = typeof value === 'number' || typeof value === 'string' ? Number(value) : Number.NaN
  const current = clampGenerationCount(parsed, GENERATION_COUNT_MAX)

  return (
    <div className="block">
      <FieldLabel field={field} />
      <CountStepper
        value={current}
        max={GENERATION_COUNT_MAX}
        onValueChange={(next) => onCommitField(nodeId, field.key, next)}
      />
    </div>
  )
}

function SwitchField(props: FieldProps) {
  const { nodeId, field } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))

  return (
    // Switch 是 button 而非 input：用 div 承载标签，避免 <label> 转发点击导致二次切换。
    <div className="flex items-center gap-2">
      <Switch
        checked={value === true}
        onCheckedChange={(checked: boolean) => props.onCommitField(nodeId, field.key, checked)}
        aria-label={t(fieldLabelKey(field))}
      />
      <span className="text-label text-muted">{t(fieldLabelKey(field))}</span>
    </div>
  )
}
