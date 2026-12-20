import type { JSX } from 'react'
import { Settings2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Popover } from '@/shared/ui/popover'
import type { FieldDeclaration } from '../model/field-declarations'
import { PARAMS_LABEL_KEY } from '../model/panel-sections'
import type { FieldValue, NodeType } from '../model/types'
import { NodeFieldForm } from './node-field-form'

/**
 * 生成设置入口 = 摘要按钮 + 额外 Popover 浮层（老 `canvas-settings-popover` 的新架构落点）。
 *
 * 老项目在 footer 里放一个 `Settings2` + 摘要文本的 `Button`，点开 `placement=topLeft` 的
 * antd Popover 承载 `image-settings-panel`。这里保持同一交互形态，但内容走新架构：
 * 字段由调用方从声明派生（`panelFieldsForSection(type, 'params')`），控件与提交全交给
 * `NodeFieldForm`（`field.control` 分派 + 草稿 → `onCommitField`），本文件不判断字段名。
 *
 * 摘要文本用 `canvas.nodePanel.settings.summary` 静态占位：动态拼「比例 · 尺寸 · 数量」
 * 会需要按字段名取当前值，那等于写第二份字段清单，故不做（guard declaration-mirror）。
 *
 * `fields.length === 0` 时整个入口不出现（无设置可改就不画假按钮）。
 */
export function NodePanelSettingsPopover(props: {
  nodeId: string
  nodeType: NodeType
  fields: readonly FieldDeclaration[]
  panelWidth?: number
  onCommitField(nodeId: string, path: string, value: FieldValue): void
}): JSX.Element | null {
  const t = useT()
  if (props.fields.length === 0) return null

  const trigger = (
    <button
      type="button"
      data-settings-trigger
      title={t(PARAMS_LABEL_KEY)}
      className="inline-flex h-8 min-w-0 max-w-[220px] shrink items-center gap-1 rounded-[var(--r-md)] bg-line-subtle px-2 text-caption text-fg transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-control-surface-hover"
    >
      <Settings2 size={14} aria-hidden className="shrink-0" />
      <span className="min-w-0 truncate">{t('canvas.nodePanel.settings.summary')}</span>
    </button>
  )

  return (
    <Popover
      trigger={trigger}
      side="top"
      align="start"
      sideOffset={8}
      width={420}
      maxHeight={560}
      ariaLabel={t(PARAMS_LABEL_KEY)}
    >
      {/*
        portal 内容已被宿主面板 inside 放行：use-node-panel 的 inside 选择器含
        `[data-radix-popper-content-wrapper]`，所以在浮层里点 Select/Dropdown 这类嵌套
        Radix 浮层不会触发面板 outside dismiss；Popover 自己非模态、点外面/Escape 关。
      */}
      {/* 标题对齐老 image-settings-panel：`mb-3 text-base font-semibold`（文本不走字段名）。 */}
      <div className="mb-3 text-heading font-semibold">{t(PARAMS_LABEL_KEY)}</div>
      <NodeFieldForm
        nodeId={props.nodeId}
        nodeType={props.nodeType}
        fields={props.fields}
        panelWidth={props.panelWidth}
        onCommitField={props.onCommitField}
      />
    </Popover>
  )
}
