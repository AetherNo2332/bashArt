import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { FieldRow } from '@/shared/ui/field-row'
import { cn } from '@/shared/ui/cn'
import type { ProtocolCapabilitySpecDTO, ProtocolFieldSpecDTO } from '@/capabilities/protocol'

/**
 * 能力编辑器：控件完全从 spec 声明派生（按 control 选控件、按 kind 派生文案 key），
 * 不按字段名硬编码分派。纯展示 + 回调；不 fetch、不碰 hooks 之外的状态。
 *
 * `i18nKey` 只把 key 字符串提升为 MessageKey（新 key 由集成者 i18n:gen 补齐），
 * 不做任何翻译求值；译文一律在渲染期经 t() 取。
 */
const i18nKey = (value: string): MessageKey => value as MessageKey

const labelFor = (t: ReturnType<typeof useT>, kind: string): string => {
  const derived = i18nKey(`admin.field.${kind}`)
  const generic = i18nKey('admin.capabilityEditor.field')
  return t(derived) === derived ? t(generic, { kind }) : t(derived)
}

interface Declaration {
  path: string[]
  spec: ProtocolFieldSpecDTO
}

function isFieldSpec(value: unknown): value is ProtocolFieldSpecDTO {
  return typeof value === 'object' && value !== null && 'control' in value && 'kind' in value
}

function declarationsOf(spec: ProtocolCapabilitySpecDTO | undefined): Declaration[] {
  if (!spec) return []
  const rows: Declaration[] = []
  for (const [key, value] of Object.entries(spec)) {
    if (isFieldSpec(value)) {
      rows.push({ path: [key], spec: value })
      continue
    }
    if (typeof value === 'object' && value !== null) {
      for (const [nestedKey, nested] of Object.entries(value)) {
        if (isFieldSpec(nested)) rows.push({ path: [key, nestedKey], spec: nested })
      }
    }
  }
  return rows
}

function readPath(value: Record<string, unknown>, path: readonly string[]): unknown {
  let current: unknown = value
  for (const part of path) {
    if (typeof current !== 'object' || current === null) return undefined
    current = (current as Record<string, unknown>)[part]
  }
  return current
}

function writePath(
  value: Record<string, unknown>,
  path: readonly string[],
  next: unknown,
): Record<string, unknown> {
  const head = path[0]
  if (head === undefined) return value
  if (path.length === 1) return { ...value, [head]: next }
  const current = value[head]
  const child: Record<string, unknown> =
    typeof current === 'object' && current !== null && !Array.isArray(current)
      ? (current as Record<string, unknown>)
      : {}
  return { ...value, [head]: writePath(child, path.slice(1), next) }
}

function asString(value: unknown, fallback: string): string {
  return typeof value === 'string' ? value : fallback
}

function asStringArray(value: unknown, fallback: string[]): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : fallback
}

function asNumber(value: unknown, fallback: number | undefined): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

function asBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === 'boolean' ? value : fallback
}

function FieldControl(props: {
  decl: Declaration
  value: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
  disabled: boolean
}) {
  const spec = props.decl.spec
  const raw = readPath(props.value, props.decl.path)
  const commit = (next: unknown) =>
    props.onChange(writePath(props.value, props.decl.path, next))

  switch (spec.control) {
    case 'select':
      return (
        <Select
          value={asString(raw, asString(spec.default, ''))}
          options={(spec.values ?? []).map((option) => ({ value: option, label: option }))}
          disabled={props.disabled}
          onValueChange={commit}
        />
      )
    case 'multiselect': {
      const selected = asStringArray(raw, asStringArray(spec.default, []))
      return (
        <div className="flex flex-wrap gap-1.5">
          {(spec.values ?? []).map((option) => {
            const active = selected.includes(option)
            return (
              <button
                key={option}
                type="button"
                aria-pressed={active}
                disabled={props.disabled}
                onClick={() =>
                  commit(active ? selected.filter((item) => item !== option) : [...selected, option])
                }
                className={cn(
                  'inline-flex h-8 select-none items-center rounded-md border px-3 text-ui',
                  active
                    ? 'bg-control-selected-bg text-control-selected-fg'
                    : 'bg-control-surface text-muted hover:text-fg',
                  'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled',
                )}
              >
                {option}
              </button>
            )
          })}
        </div>
      )
    }
    case 'switch':
      return (
        <div className="flex h-9 items-center">
          <Switch
            checked={asBoolean(raw, asBoolean(spec.default, false))}
            disabled={props.disabled}
            onCheckedChange={commit}
          />
        </div>
      )
    case 'number':
      return (
        <InputNumber
          value={asNumber(raw, asNumber(spec.default, undefined))}
          min={spec.min}
          max={spec.max}
          step={spec.step}
          disabled={props.disabled}
          onChange={commit}
        />
      )
    case 'text':
      return (
        <Input
          value={asString(raw, asString(spec.default, ''))}
          disabled={props.disabled}
          onChange={(event) => commit(event.target.value)}
        />
      )
    default:
      return null
  }
}

export function CapabilityEditor(props: {
  spec: ProtocolCapabilitySpecDTO | undefined
  value: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
  disabled?: boolean
}) {
  const t = useT()
  const declarations = declarationsOf(props.spec)

  if (declarations.length === 0) {
    return <p className="text-caption text-muted">{t(i18nKey('admin.capabilityEditor.noSpec'))}</p>
  }

  return (
    <div className="flex flex-col gap-3">
      {declarations.map((decl) => {
        const nested = decl.path.length > 1 ? decl.path[decl.path.length - 1] : undefined
        return (
          <FieldRow
            key={decl.path.join('.')}
            label={labelFor(t, decl.spec.kind)}
            hint={nested}
          >
            <FieldControl
              decl={decl}
              value={props.value}
              onChange={props.onChange}
              disabled={props.disabled ?? false}
            />
          </FieldRow>
        )
      })}
    </div>
  )
}
