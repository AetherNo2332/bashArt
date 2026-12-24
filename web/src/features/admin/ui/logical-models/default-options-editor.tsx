import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { normalizeSpecScalar, type CapabilitySpec, type OptionConstraint } from '../../model/capability-specs'
import { labelKeyForOption, scalarKey, scalarLabelKey } from './capability-labels'

/** OptionConstraint 的 min/max/step 可空；InputNumber 只接受 number | undefined。 */
function num(value: number | null | undefined): number | undefined {
  return value ?? undefined
}

/**
 * 默认参数编辑器：按当前能力规格的 options 派生控件。
 *
 * 留空即清除该项；`*` 通配与非法值不在此直接放行，提交前由 `sanitizeDefaults`
 * 按规格清理不可发送项（见编辑器提交校验）。
 */
export function DefaultOptionsEditor(props: {
  spec: CapabilitySpec
  defaults: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
}) {
  const t = useT()
  const { spec, defaults } = props
  const entries = Object.entries(spec.options ?? {})

  const labelText = (key: MessageKey | undefined, fallback: string) => (key ? t(key) : fallback)
  const scalarText = (value: unknown) => {
    const key = scalarLabelKey(value)
    return key ? t(key) : String(normalizeSpecScalar(value))
  }

  const commit = (name: string, value: unknown | undefined) => {
    const next = { ...defaults }
    if (value === undefined) delete next[name]
    else next[name] = value
    props.onChange(next)
  }

  if (entries.length === 0) {
    return <Notice tone="info">{t('admin.logicalModel.defaultOptions.empty')}</Notice>
  }

  const renderControl = (name: string, constraint: OptionConstraint) => {
    const currentValue = defaults[name]
    if (Array.isArray(constraint.values)) {
      const currentKey = currentValue !== undefined ? scalarKey(currentValue) : ''
      return (
        <Select
          aria-label={labelText(labelKeyForOption(name), name)}
          value={currentKey}
          options={[
            { value: '', label: t('admin.logicalModel.defaultOptions.clear') },
            ...constraint.values.map((item) => ({ value: scalarKey(item), label: scalarText(item) })),
          ]}
          onValueChange={(key) => {
            if (key === '') return commit(name, undefined)
            const found = constraint.values!.find((item) => scalarKey(item) === key)
            commit(name, found)
          }}
        />
      )
    }
    if (typeof constraint.min === 'number' || typeof constraint.max === 'number') {
      return (
        <InputNumber
          min={num(constraint.min)}
          max={num(constraint.max)}
          step={num(constraint.step)}
          value={typeof currentValue === 'number' ? currentValue : null}
          onChange={(next) => commit(name, next === null ? undefined : next)}
        />
      )
    }
    return <span className="text-caption text-muted">{name}</span>
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="text-caption text-muted">{t('admin.logicalModel.defaultOptions.hint')}</p>
      {entries.map(([name, constraint]) => (
        <label key={name} className="flex flex-col gap-1.5">
          <span className="text-ui text-fg">{labelText(labelKeyForOption(name), name)}</span>
          {renderControl(name, constraint)}
        </label>
      ))}
    </div>
  )
}
