import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type {
  AdminPaymentChannelCatalog,
  AdminPaymentChannelConfig,
  AdminPaymentChannelField,
  AdminPaymentChannelWrite,
  AdminPaymentProbeResult,
} from '../../model/types'

/**
 * 支付渠道配置弹窗：字段清单、控件类型、选项、支付方式与过期策略全部来自
 * 后端 manifest 派生的 catalog / config，前端不手写渠道 key→控件或文案映射表。
 *
 * secret 字段读回时 Value 为空、Configured 标记是否已存密封值；留空提交即保留旧值。
 * 保存会生成新的不可变配置版本（由后端裁决），探测结果在弹窗内如实展示。
 */

function splitTags(value: string): string[] {
  return value
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0)
}

function initialValues(
  catalog: AdminPaymentChannelCatalog,
  config: AdminPaymentChannelConfig | null,
): Record<string, string> {
  const configured = new Map((config?.fields ?? []).map((field) => [field.name, field]))
  const values: Record<string, string> = {}
  for (const field of catalog.fields) {
    // secret 字段永远不回显，留空即保留旧值。
    values[field.name] = field.secret ? '' : (configured.get(field.name)?.value ?? field.default ?? '')
  }
  return values
}

function DynamicFieldControl(props: {
  field: AdminPaymentChannelField
  value: string
  disabled: boolean
  onChange: (next: string) => void
}) {
  const t = useT()
  const { field, value, disabled, onChange } = props
  const controlId = `payment-channel-field-${field.name}`

  if (field.type === 'textarea') {
    return (
      <Textarea
        id={controlId}
        rows={3}
        value={value}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
      />
    )
  }
  if (field.type === 'select') {
    return (
      <Select
        value={value}
        disabled={disabled}
        options={(field.options ?? []).map((option) => ({ value: option, label: option }))}
        onValueChange={onChange}
        aria-label={field.name}
      />
    )
  }
  if (field.type === 'tags-multiselect') {
    const options = field.options ?? []
    if (options.length === 0) {
      return (
        <Input
          id={controlId}
          value={value}
          disabled={disabled}
          placeholder={t('admin.dialog.paymentChannel.tagsPlaceholder')}
          onChange={(event) => onChange(event.target.value)}
        />
      )
    }
    const selected = splitTags(value)
    return (
      <div className="flex flex-wrap gap-1.5">
        {options.map((option) => {
          const active = selected.includes(option)
          return (
            <Button
              key={option}
              type="button"
              size="sm"
              variant={active ? 'default' : 'outline'}
              disabled={disabled}
              onClick={() =>
                onChange(
                  (active ? selected.filter((item) => item !== option) : [...selected, option]).join(','),
                )
              }
            >
              {option}
            </Button>
          )
        })}
      </div>
    )
  }
  return (
    <Input
      id={controlId}
      type={field.type === 'password' ? 'password' : 'text'}
      value={value}
      disabled={disabled}
      autoComplete={field.secret ? 'new-password' : undefined}
      onChange={(event) => onChange(event.target.value)}
    />
  )
}

export function PaymentChannelDialog(props: {
  open: boolean
  catalog: AdminPaymentChannelCatalog
  config: AdminPaymentChannelConfig | null
  submitting: boolean
  probing: boolean
  probeResult: AdminPaymentProbeResult | null
  error: string | null
  onSubmit: (write: AdminPaymentChannelWrite) => void
  onProbe: () => void
  onCancel: () => void
}) {
  const t = useT()
  const [values, setValues] = useState<Record<string, string>>(() =>
    initialValues(props.catalog, props.config),
  )
  const [enabled, setEnabled] = useState(() => props.config?.enabled ?? false)
  const [closeAfterMinutes, setCloseAfterMinutes] = useState(() =>
    String(props.config?.closeAfterMinutes ?? props.catalog.expiryPolicy.defaultMinutes),
  )
  const [localError, setLocalError] = useState<string | null>(null)

  if (!props.open) return null

  const { catalog, config } = props
  const configuredByName = new Map((config?.fields ?? []).map((field) => [field.name, field]))
  const locked = props.submitting || props.probing
  const methods = Object.entries(catalog.paymentMethods)

  const handleConfirm = () => {
    const missing = catalog.fields.find(
      (field) =>
        field.required &&
        !field.secret &&
        (values[field.name] ?? '').trim() === '' &&
        !(configuredByName.get(field.name)?.configured ?? false),
    )
    if (missing !== undefined) {
      setLocalError(t('admin.dialog.paymentChannel.emptyRequired'))
      return
    }
    setLocalError(null)
    const parsedMinutes = Number(closeAfterMinutes.trim())
    props.onSubmit({
      enabled,
      closeAfterMinutes: Number.isFinite(parsedMinutes) ? Math.trunc(parsedMinutes) : 0,
      values: Object.fromEntries(
        catalog.fields.map((field) => [field.name, (values[field.name] ?? '').trim()]),
      ),
    })
  }

  return (
    <ConfirmDialog
      open
      title={t('admin.dialog.paymentChannel.title', { name: catalog.label })}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex max-h-[65vh] flex-col gap-3 overflow-y-auto px-4 pb-2">
        <div className="flex flex-wrap items-center gap-2 text-caption text-muted">
          <span>{t('admin.dialog.paymentChannel.version', { version: config?.version ?? 0 })}</span>
          <span>
            {t('admin.dialog.paymentChannel.checkoutMode', { mode: catalog.checkoutMode })}
          </span>
          <span>
            {t('admin.dialog.paymentChannel.expiryPolicy')}: {catalog.expiryPolicy.minMinutes}–
            {catalog.expiryPolicy.maxMinutes}
          </span>
          {config?.updatedAt ? (
            <span>
              {t('admin.dialog.paymentChannel.updatedAt', { time: config.updatedAt })}
              {config.updatedBy
                ? ` · ${t('admin.dialog.paymentChannel.updatedBy', { user: config.updatedBy })}`
                : ''}
            </span>
          ) : null}
        </div>

        {methods.length > 0 ? (
          <div className="text-caption text-muted">
            {t('admin.dialog.paymentChannel.paymentMethods')}:{' '}
            {methods.map(([key, label]) => `${label} (${key})`).join(' · ')}
          </div>
        ) : null}

        <FieldRow label={t('admin.field.enabled')} htmlFor="payment-channel-enabled">
          <div className="flex h-9 items-center">
            <Switch
              id="payment-channel-enabled"
              checked={enabled}
              disabled={locked}
              onCheckedChange={setEnabled}
            />
          </div>
        </FieldRow>

        <FieldRow
          label={t('admin.dialog.paymentChannel.closeAfterMinutes')}
          hint={t('admin.dialog.paymentChannel.closeAfterMinutesHint', {
            min: catalog.expiryPolicy.minMinutes,
            max: catalog.expiryPolicy.maxMinutes,
            defaultMinutes: catalog.expiryPolicy.defaultMinutes,
          })}
          htmlFor="payment-channel-close-after"
        >
          <Input
            id="payment-channel-close-after"
            type="number"
            min={catalog.expiryPolicy.minMinutes}
            max={catalog.expiryPolicy.maxMinutes}
            value={closeAfterMinutes}
            disabled={locked}
            onChange={(event) => setCloseAfterMinutes(event.target.value)}
          />
        </FieldRow>

        {catalog.fields.map((field) => {
          const configured = configuredByName.get(field.name)?.configured ?? false
          const label = field.required
            ? `${field.name} · ${t('admin.dialog.paymentChannel.required')}`
            : field.name
          const hint = field.secret
            ? configured
              ? `${t('admin.dialog.paymentChannel.secretConfigured')} · ${t('admin.dialog.paymentChannel.secretKeepHint')}`
              : t('admin.dialog.paymentChannel.secretKeepHint')
            : undefined
          return (
            <FieldRow
              key={field.name}
              label={label}
              hint={hint}
              htmlFor={`payment-channel-field-${field.name}`}
            >
              <DynamicFieldControl
                field={field}
                value={values[field.name] ?? ''}
                disabled={locked}
                onChange={(next) =>
                  setValues((current) => ({ ...current, [field.name]: next }))
                }
              />
            </FieldRow>
          )
        })}

        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={locked}
            onClick={props.onProbe}
          >
            {t('admin.dialog.paymentChannel.probe')}
          </Button>
          {props.probing ? (
            <span className="text-caption text-muted">{t('admin.dialog.submitting')}</span>
          ) : null}
        </div>

        {props.probeResult !== null ? (
          <p
            className={`text-caption ${props.probeResult.ok ? 'text-fg' : 'text-danger'}`}
          >
            {t(
              (props.probeResult.ok
                ? 'admin.dialog.paymentChannel.probeOk'
                : 'admin.dialog.paymentChannel.probeFailed') as MessageKey,
              { detail: props.probeResult.message },
            )}
          </p>
        ) : null}
        {localError !== null ? <p className="text-caption text-danger">{localError}</p> : null}
        {props.error !== null ? <p className="text-caption text-danger">{props.error}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
