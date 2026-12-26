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

export interface CapabilityFieldDeclaration {
  path: string[]
  spec: ProtocolFieldSpecDTO
}

function isFieldSpec(value: unknown): value is ProtocolFieldSpecDTO {
  return typeof value === 'object' && value !== null && 'control' in value && 'kind' in value
}

/**
 * 从协议能力声明派生可编辑字段（根级标量 + references / parameters 命名映射）。
 * 编辑器与修订弹窗校验共用这一份派生，不另写字段清单。
 */
export function declaredCapabilityFields(
  spec: ProtocolCapabilitySpecDTO | undefined,
): CapabilityFieldDeclaration[] {
  if (!spec) return []
  const rows: CapabilityFieldDeclaration[] = []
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

export function readCapabilityValue(
  value: Record<string, unknown>,
  path: readonly string[],
): unknown {
  let current: unknown = value
  for (const part of path) {
    if (typeof current !== 'object' || current === null) return undefined
    current = (current as Record<string, unknown>)[part]
  }
  return current
}

/** 数字控件清空：从对象副本删除该声明路径的键，不写 null。路径缺失时原样返回。 */
export function withoutCapabilityValue(
  value: Record<string, unknown>,
  path: readonly string[],
): Record<string, unknown> {
  const head = path[0]
  if (head === undefined || !(head in value)) return value
  if (path.length === 1) {
    const next = { ...value }
    delete next[head]
    return next
  }
  const current = value[head]
  if (typeof current !== 'object' || current === null || Array.isArray(current)) return value
  const child = withoutCapabilityValue(current as Record<string, unknown>, path.slice(1))
  if (child === current) return value
  return { ...value, [head]: child }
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

function setOptionalAttribute(
  input: HTMLInputElement,
  name: 'min' | 'max',
  value: number | undefined,
) {
  if (value === undefined) input.removeAttribute(name)
  else input.setAttribute(name, String(value))
}

/**
 * 数字控件。integer 声明的非法值（0 / 负数 / 小数 / 越界）必须留给提交前的声明校验拒绝；
 * InputNumber 会把键入值先 clamp 到 min/max，因此 integer 字段不把 min/max 作为 clamp 输入，
 * 但仍通过 ref 保留为 <input> 的 min/max 属性。非 integer 字段继续沿用既有 clamp 行为。
 */
function NumberField(props: {
  decl: CapabilityFieldDeclaration
  raw: unknown
  value: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
  disabled: boolean
}) {
  const spec = props.decl.spec
  const integer = spec.integer === true
  return (
    <InputNumber
      ref={(input) => {
        if (input === null) return
        setOptionalAttribute(input, 'min', spec.min)
        setOptionalAttribute(input, 'max', spec.max)
      }}
      aria-label={props.decl.path.join('.')}
      value={asNumber(props.raw, asNumber(spec.default, undefined)) ?? null}
      min={integer ? undefined : spec.min}
      max={integer ? undefined : spec.max}
      step={spec.step}
      disabled={props.disabled}
      onChange={(next) => {
        if (next === null) {
          props.onChange(withoutCapabilityValue(props.value, props.decl.path))
          return
        }
        // 非有限数（如 1e999 解析成 Infinity）不进 JSON，避免被 stringify 成 null 后误当空值。
        if (!Number.isFinite(next)) return
        props.onChange(writePath(props.value, props.decl.path, next))
      }}
    />
  )
}

function FieldControl(props: {
  decl: CapabilityFieldDeclaration
  value: Record<string, unknown>
  onChange: (next: Record<string, unknown>) => void
  disabled: boolean
}) {
  const spec = props.decl.spec
  const raw = readCapabilityValue(props.value, props.decl.path)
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
        <NumberField
          decl={props.decl}
          raw={raw}
          value={props.value}
          onChange={props.onChange}
          disabled={props.disabled}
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
  const declarations = declaredCapabilityFields(props.spec)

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
