import type { ReactNode } from 'react'
import { useMemo } from 'react'
import { RotateCcw } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { InputNumber } from '@/shared/ui/input-number'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import {
  capabilitySourceError,
  concreteOptionValues,
  isBooleanOptionConstraint,
  mergeCapabilitySpecs,
  normalizeCapabilitySpecForSources,
  normalizeSpecScalar,
  type CapabilitySourceError,
  type CapabilitySpec,
  type InputConstraint,
  type OptionConstraint,
  type ResolutionPreset,
} from '../../model/capability-specs'
import { emptyCapabilitySpec } from '../../model/logical-model-form'
import {
  labelKeyForInput,
  labelKeyForOperation,
  labelKeyForOption,
  scalarKey,
  scalarLabelKey,
  unitKeyForInput,
  unitKeyForOption,
} from './capability-labels'

/** OptionConstraint 的 min/max/step 可空；InputNumber 只接受 number | undefined。 */
function num(value: number | null | undefined): number | undefined {
  return value ?? undefined
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <div className="text-caption font-medium text-muted">{title}</div>
      {children}
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label className="flex flex-col gap-1 text-caption text-muted"><span>{label}</span>{children}</label>
}

function ToggleChip(props: { active: boolean; label: string; ariaLabel?: string; onClick: () => void }) {
  return (
    <Button type="button" variant="outline" size="sm" aria-pressed={props.active} aria-label={props.ariaLabel} onClick={props.onClick}>
      {props.label}
    </Button>
  )
}

/**
 * 能力范围编辑器：按渠道模型合并来源规格派生控件，编辑承诺给创作端的能力范围。
 *
 * 来源为空（无匹配渠道模型）时不伪造范围；来源声明的区间 / 值域作为可选上下限，
 * 当前值先经 `normalizeCapabilitySpecForSources` 归一，再与来源合并后比较覆盖错误。
 */
export function CapabilityScopeEditor(props: {
  capability: string
  sourceSpecs: readonly CapabilitySpec[]
  value: CapabilitySpec | undefined
  onChange: (next: CapabilitySpec) => void
}) {
  const t = useT()
  const { capability, sourceSpecs } = props

  const source = useMemo(() => mergeCapabilitySpecs(capability, sourceSpecs), [capability, sourceSpecs])
  const hasSource = useMemo(() => sourceSpecs.some((item) => item.capability === capability), [sourceSpecs, capability])

  const normalized = normalizeCapabilitySpecForSources(props.value, sourceSpecs)
  const current: CapabilitySpec =
    normalized ?? (props.value && props.value.capability === capability ? props.value : emptyCapabilitySpec(capability))
  const sourceError = hasSource ? capabilitySourceError(capability, sourceSpecs, current) : undefined

  const labelText = (key: MessageKey | undefined, fallback: string) => (key ? t(key) : fallback)
  const scalarText = (value: unknown) => {
    const key = scalarLabelKey(value)
    return key ? t(key) : String(normalizeSpecScalar(value))
  }

  const apply = (partial: Partial<CapabilitySpec>) => {
    props.onChange({ ...current, ...partial, version: 1, capability })
  }

  const updateInput = (name: string, constraint: InputConstraint | undefined) => {
    const inputs = { ...(current.inputs ?? {}) }
    if (constraint) inputs[name] = constraint
    else delete inputs[name]
    apply({ inputs })
  }

  const updateInputNumber = (name: string, limit: InputConstraint, patch: Partial<InputConstraint>) => {
    const selected = current.inputs?.[name]
    updateInput(name, { ...limit, ...(selected ?? {}), ...patch })
  }

  const updateOption = (name: string, constraint: OptionConstraint | undefined) => {
    const options = { ...(current.options ?? {}) }
    if (constraint) options[name] = constraint
    else delete options[name]
    apply({ options })
  }

  const updateOptionNumber = (name: string, limit: OptionConstraint, patch: Partial<OptionConstraint>) => {
    const selected = current.options?.[name]
    updateOption(name, { ...limit, ...(selected ?? {}), ...patch })
  }

  const toggleOperation = (operation: string) => {
    const operations = current.operations.includes(operation)
      ? current.operations.filter((item) => item !== operation)
      : [...current.operations, operation]
    apply({ operations })
  }

  const toggleOptionValue = (name: string, limit: OptionConstraint, item: unknown) => {
    const selected = current.options?.[name]
    const currentValues = Array.isArray(selected?.values) ? selected!.values! : []
    const active = currentValues.some((value) => scalarKey(value) === scalarKey(item))
    const nextValues = active
      ? currentValues.filter((value) => scalarKey(value) !== scalarKey(item))
      : [...currentValues, item]
    updateOption(name, { ...limit, values: nextValues })
  }

  const toggleResolution = (preset: ResolutionPreset) => {
    const resolutions = (current.resolutions ?? []).some((item) => item.name === preset.name)
      ? (current.resolutions ?? []).filter((item) => item.name !== preset.name)
      : [...(current.resolutions ?? []), preset]
    apply({ resolutions })
  }

  if (!hasSource) {
    return <Notice tone="info">{t('admin.logicalModel.scope.noSource')}</Notice>
  }

  const operationEntries = source.operations ?? []
  const inputEntries = Object.entries(source.inputs ?? {})
  const optionEntries = Object.entries(source.options ?? {})
  const resolutionEntries = source.resolutions ?? []
  const isEmpty =
    operationEntries.length === 0 && inputEntries.length === 0 && optionEntries.length === 0 && resolutionEntries.length === 0

  const describeError = (error: CapabilitySourceError): string => {
    switch (error.reason) {
      case 'no_source':
        return t('admin.logicalModel.scope.error.noSource')
      case 'operation_missing':
        return t('admin.logicalModel.scope.error.operationMissing')
      case 'operation_unsupported':
        return t('admin.logicalModel.scope.error.operationUnsupported', {
          operation: labelText(labelKeyForOperation(error.operation), error.operation),
        })
      case 'input_uncovered':
        return t('admin.logicalModel.scope.error.inputUncovered', {
          name: labelText(labelKeyForInput(error.name), error.name),
        })
      case 'option_uncovered':
        return t('admin.logicalModel.scope.error.optionUncovered', {
          name: labelText(labelKeyForOption(error.name), error.name),
        })
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-2">
        <span className="text-caption text-muted">{t('admin.logicalModel.scope.overview')}</span>
        <Button variant="outline" size="sm" onClick={() => props.onChange(source)}>
          <RotateCcw className="size-3.5" />
          {t('admin.logicalModel.scope.reset')}
        </Button>
      </div>
      {sourceError ? (
        <Notice tone="warning">
          {t('admin.logicalModel.scope.errorTitle')}: {describeError(sourceError)}
        </Notice>
      ) : null}
      {isEmpty ? <Notice tone="info">{t('admin.logicalModel.scope.empty')}</Notice> : null}

      {operationEntries.length > 0 ? (
        <Section title={t('admin.logicalModel.scope.operations')}>
          <div className="flex flex-wrap gap-1">
            {operationEntries.map((operation) => (
              <ToggleChip
                key={operation}
                active={current.operations.includes(operation)}
                label={labelText(labelKeyForOperation(operation), operation)}
                ariaLabel={operation}
                onClick={() => toggleOperation(operation)}
              />
            ))}
          </div>
        </Section>
      ) : null}

      {inputEntries.length > 0 ? (
        <Section title={t('admin.logicalModel.scope.inputs')}>
          <div className="flex flex-col gap-2">
            {inputEntries.map(([name, limit]) => {
              const selected = current.inputs?.[name]
              const unitKey = unitKeyForInput(name)
              const unit = unitKey ? t(unitKey) : ''
              return (
                <div key={name} className="grid gap-3 rounded-md border border-line bg-raised/40 p-3 sm:grid-cols-12 sm:items-center">
                  <div className="sm:col-span-4">
                    <div className="text-ui text-fg">{labelText(labelKeyForInput(name), name)}</div>
                    <div className="text-caption text-muted">
                      {t('admin.logicalModel.scope.sourceSupports', { range: `${limit.min}-${limit.max}${unit}` })}
                    </div>
                  </div>
                  <div className="sm:col-span-2">
                    <Switch
                      size="sm"
                      checked={Boolean(selected)}
                      onCheckedChange={(enabled) => updateInput(name, enabled ? limit : undefined)}
                      aria-label={labelText(labelKeyForInput(name), name)}
                    />
                  </div>
                  <div className="sm:col-span-3">
                    <Field label={t('admin.logicalModel.scope.min')}>
                      <InputNumber
                        min={limit.min}
                        max={selected?.max ?? limit.max}
                        value={selected?.min ?? null}
                        disabled={!selected}
                        onChange={(min) => updateInputNumber(name, limit, min === null ? {} : { min })}
                      />
                    </Field>
                  </div>
                  <div className="sm:col-span-3">
                    <Field label={t('admin.logicalModel.scope.max')}>
                      <InputNumber
                        min={selected?.min ?? limit.min}
                        max={limit.max}
                        value={selected?.max ?? null}
                        disabled={!selected}
                        onChange={(max) => updateInputNumber(name, limit, max === null ? {} : { max })}
                      />
                    </Field>
                  </div>
                </div>
              )
            })}
          </div>
        </Section>
      ) : null}

      {optionEntries.length > 0 ? (
        <Section title={t('admin.logicalModel.scope.options')}>
          <div className="flex flex-col gap-2">
            {optionEntries.map(([name, constraint]) => {
              const selected = current.options?.[name]
              const booleanOption = isBooleanOptionConstraint(constraint)
              const unitKey = unitKeyForOption(name)
              const unit = unitKey ? t(unitKey) : ''
              const sourceRange = Array.isArray(constraint.values)
                ? concreteOptionValues(constraint).map(scalarText).join('/')
                : `${constraint.min ?? '-'}${unit ? `-${constraint.max ?? '-'}` : ''}${unit}`
              const switchOption = (enabled: boolean) => {
                if (!enabled) {
                  updateOption(name, undefined)
                  return
                }
                if (booleanOption) {
                  const initial = concreteOptionValues(constraint)[0]
                  updateOption(name, { ...constraint, values: [initial] })
                } else {
                  updateOption(name, constraint)
                }
              }
              return (
                <div key={name} className="grid gap-3 rounded-md border border-line bg-raised/40 p-3 sm:grid-cols-12 sm:items-center">
                  <div className="sm:col-span-4">
                    <div className="text-ui text-fg">{labelText(labelKeyForOption(name), name)}</div>
                    <div className="text-caption text-muted">
                      {t('admin.logicalModel.scope.sourceSupports', { range: sourceRange })}
                    </div>
                  </div>
                  <div className="sm:col-span-2">
                    <Switch
                      size="sm"
                      checked={Boolean(selected)}
                      onCheckedChange={switchOption}
                      aria-label={labelText(labelKeyForOption(name), name)}
                    />
                  </div>
                  <div className="sm:col-span-6">
                    {booleanOption ? (
                      <Select
                        aria-label={labelText(labelKeyForOption(name), name)}
                        value={selected?.values?.[0] !== undefined ? scalarKey(selected.values[0]) : ''}
                        options={concreteOptionValues(constraint).map((item) => ({ value: scalarKey(item), label: scalarText(item) }))}
                        onValueChange={(key) => {
                          const found = concreteOptionValues(constraint).find((item) => scalarKey(item) === key)
                          if (found !== undefined) updateOption(name, { ...constraint, values: [found] })
                        }}
                      />
                    ) : Array.isArray(constraint.values) ? (
                      <div className="flex flex-wrap gap-1">
                        {constraint.values.map((item) => {
                          const active = (selected?.values ?? []).some((value) => scalarKey(value) === scalarKey(item))
                          return (
                            <ToggleChip
                              key={scalarKey(item)}
                              active={active}
                              label={scalarText(item)}
                              ariaLabel={scalarKey(item)}
                              onClick={() => toggleOptionValue(name, constraint, item)}
                            />
                          )
                        })}
                      </div>
                    ) : (
                      <div className="grid grid-cols-3 gap-2">
                        <Field label={t('admin.logicalModel.scope.min')}>
                          <InputNumber
                            min={num(constraint.min)}
                            max={num(constraint.max)}
                            value={selected?.min ?? null}
                            disabled={!selected}
                            onChange={(min) => updateOptionNumber(name, constraint, min === null ? {} : { min })}
                          />
                        </Field>
                        <Field label={t('admin.logicalModel.scope.max')}>
                          <InputNumber
                            min={num(constraint.min)}
                            max={num(constraint.max)}
                            value={selected?.max ?? null}
                            disabled={!selected}
                            onChange={(max) => updateOptionNumber(name, constraint, max === null ? {} : { max })}
                          />
                        </Field>
                        <Field label={t('admin.logicalModel.scope.step')}>
                          <InputNumber
                            min={num(constraint.step ?? 0)}
                            value={selected?.step ?? null}
                            disabled={!selected}
                            onChange={(step) => updateOptionNumber(name, constraint, step === null ? {} : { step })}
                          />
                        </Field>
                      </div>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </Section>
      ) : null}

      {resolutionEntries.length > 0 ? (
        <Section title={t('admin.logicalModel.scope.resolutions')}>
          <div className="flex flex-wrap gap-1">
            {resolutionEntries.map((preset) => {
              const active = (current.resolutions ?? []).some((item) => item.name === preset.name)
              return (
                <ToggleChip
                  key={preset.name}
                  active={active}
                  label={`${preset.name} ${preset.width}×${preset.height}`}
                  ariaLabel={preset.name}
                  onClick={() => toggleResolution(preset)}
                />
              )
            })}
          </div>
        </Section>
      ) : null}
    </div>
  )
}
