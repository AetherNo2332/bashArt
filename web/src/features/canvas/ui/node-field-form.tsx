import { useState, type ReactElement } from 'react'
import { useT } from '@/i18n/react'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type { FieldDeclaration } from '../model/field-declarations'
import { clampGenerationCount, GENERATION_COUNT_MAX } from '../model/generation-count'
import {
  capabilityIncompatibilities,
  fieldDisplayDefault,
  fieldOptionsFor,
  modelRefOfNode,
  type CanvasModelCapability,
  type CanvasModelChoice,
} from '../model/model-capability'
import { fieldLabelKey, resolveFieldLabel, resolveFieldOptionLabel } from '../model/panel-fields'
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
  // 当前节点所选模型的能力（外部 logicalmodel 数据经 store 投影；无模型 / 未加载 = undefined）。
  const capability = useCanvasStore((state) => {
    const node = state.document.nodes[props.nodeId]
    const ref = node ? modelRefOfNode(node) : undefined
    return ref ? state.modelCapabilities[ref]?.capability : undefined
  })
  const modelChoices = useCanvasStore((state) => state.modelCatalogChoices)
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
          capability={capability}
          modelChoices={modelChoices}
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
  capability?: CanvasModelCapability
  modelChoices: readonly CanvasModelChoice[]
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
      if (props.field.optionsFrom === 'modelCatalog') return <ModelCatalogField {...props} />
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

/**
 * 模型选择：候选来自 logicalmodel 公共目录（`modelChoices`，经端口投影进 store），
 * 按节点类型声明的模型能力轴过滤；目录未接通 / 无候选时退回文本输入，不写死模型清单。
 */
function ModelCatalogField(props: FieldProps) {
  const { nodeId, nodeType, field, modelChoices, onCommitField } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const node = useCanvasStore((state) => state.document.nodes[nodeId])
  const modelCapabilities = useCanvasStore((state) => state.modelCapabilities)
  const [error, setError] = useState<string | undefined>(undefined)
  const axis = descriptorFor(nodeType)?.modelCapability
  const choices = modelChoices.filter(
    (choice) => choice.enabled && (axis === undefined || choice.capability === axis),
  )
  if (choices.length === 0) return <TextField {...props} />
  const selected = typeof value === 'string' && value.length > 0 ? value : undefined

  const handleSelect = (next: string) => {
    if (next === selected) return
    const entry = modelCapabilities[next]
    if (!entry || entry.status === 'loading') {
      setError(t('canvas.modelSwitch.capabilityLoading'))
      return
    }
    if (entry.status !== 'ready' || !entry.capability) {
      setError(t('canvas.modelSwitch.capabilityFailed'))
      return
    }
    // 以后端发布的模型能力做切模型预检：支持的值保持原样；不支持的直接报错、不提交。
    const conflicts = node ? capabilityIncompatibilities(node, entry.capability) : []
    if (conflicts.length > 0) {
      const values = conflicts.map((item) => `${resolveFieldLabel(item.key, t)}=${item.value}`).join(', ')
      const choice = choices.find((item) => item.ref === next)
      setError(t('canvas.modelSwitch.unsupported', { model: choice?.name || choice?.code || next, values }))
      return
    }
    setError(undefined)
    onCommitField(nodeId, field.key, next)
  }

  return (
    <div className="block">
      <FieldLabel field={field} />
      <Select
        value={selected}
        onValueChange={handleSelect}
        options={choices.map((choice) => ({ value: choice.ref, label: choice.name || choice.code }))}
        placeholder={t(fieldLabelKey(field))}
        className="w-full"
      />
      {error ? (
        <p role="alert" data-model-switch-error className="mt-1 text-caption text-danger">
          {error}
        </p>
      ) : null}
    </div>
  )
}

function SelectField(props: FieldProps) {
  const { nodeId, field, capability } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const options = fieldOptionsFor(field, capability)
  // 能力候选字段：模型未选 / 能力尚未加载 / 该模型不支持此维度时不渲染控件。
  if (field.optionsFrom === 'capability' && options.length === 0) return null
  const selected =
    typeof value === 'string' && value.length > 0 ? value : fieldDisplayDefault(field, capability)

  return (
    <div className="block">
      <FieldLabel field={field} />
      <Select
        value={selected}
        onValueChange={(next: string) => props.onCommitField(nodeId, field.key, next)}
        options={options.map((option) => ({
          value: option,
          label: resolveFieldOptionLabel(field, option, t),
        }))}
        placeholder={t(fieldLabelKey(field))}
        className="w-full"
      />
    </div>
  )
}

/**
 * 比例选择：候选取字段声明 `values` 或当前模型能力 `capability.options[field.key]`
 * （模型支持哪些比例归 logicalmodel，canvas 不维护清单）；外观是等比矩形图标网格。
 * 选中即提交（与 select 同一条即时写路径，不走草稿）。
 */
function RatioField(props: FieldProps) {
  const { nodeId, field, capability, onCommitField } = props
  const t = useT()
  const value = useCanvasStore((state) => selectFieldValue(state, nodeId, field.key))
  const options = fieldOptionsFor(field, capability)
  if (field.optionsFrom === 'capability' && options.length === 0) return null
  const selected =
    typeof value === 'string' && value.length > 0 ? value : fieldDisplayDefault(field, capability)

  return (
    <div className="block">
      <FieldLabel field={field} />
      <RatioPicker
        value={selected}
        options={options}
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
