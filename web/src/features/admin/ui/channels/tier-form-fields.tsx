import { useT } from '@/i18n/react'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { BILLING_MODES, billingModeLabelKey } from '../../model/channel-pricing'
import {
  priceTierDraftPriceFields,
  priceTierErrorKey,
  type PriceTierDraft,
  type PriceTierDraftField,
  type PriceTierFormError,
} from '../../model/price-tier-form'

/**
 * 定价档表单字段（受控、纯呈现、无 IO）：可被定价档对话框与后续模型富编辑器内嵌复用。
 * 所有校验与派生由 `model/price-tier-form` 承担，组件只渲染字段与分类化错误。
 */
export function TierFormFields(props: {
  draft: PriceTierDraft
  capability: string
  errors?: PriceTierFormError[]
  disabled?: boolean
  onChange: (next: PriceTierDraft) => void
}) {
  const t = useT()
  const draft = props.draft
  const patch = <K extends keyof PriceTierDraft>(key: K, value: PriceTierDraft[K]) => {
    props.onChange({ ...draft, [key]: value })
  }
  const errorOf = (field: PriceTierDraftField): PriceTierFormError | undefined =>
    props.errors?.find((item) => item.field === field)
  const priceFields = priceTierDraftPriceFields(draft.billingMode, props.capability)
  const billingOptions: Array<{ value: string; label: string }> = BILLING_MODES.map((mode) => ({
    value: mode,
    label: t(billingModeLabelKey(mode)),
  }))
  const currentMode = draft.billingMode.trim()
  if (currentMode && !(BILLING_MODES as readonly string[]).includes(currentMode)) {
    billingOptions.push({ value: currentMode, label: currentMode })
  }

  return (
    <div className="flex flex-col gap-4">
      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
        <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.tier.section.match')}</h4>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.resolution')}</span>
            <Input
              disabled={props.disabled}
              value={draft.resolution}
              placeholder="720p / 1080p"
              onChange={(event) => patch('resolution', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.videoSeconds')}</span>
            <Input
              disabled={props.disabled}
              inputMode="numeric"
              value={draft.videoSeconds}
              onChange={(event) => patch('videoSeconds', event.target.value)}
            />
            <FieldError error={errorOf('videoSeconds')} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.providerModelKey')}</span>
            <Input
              disabled={props.disabled}
              value={draft.providerModelKey}
              onChange={(event) => patch('providerModelKey', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.billingMode')}</span>
            <Select
              disabled={props.disabled}
              aria-label={t('admin.channelWorkspace.tier.billingMode')}
              value={currentMode || undefined}
              options={billingOptions}
              onValueChange={(value) => patch('billingMode', value)}
            />
            <FieldError error={errorOf('billingMode')} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.referenceSeconds')}</span>
            <Input
              disabled={props.disabled}
              inputMode="numeric"
              value={draft.referenceSeconds}
              onChange={(event) => patch('referenceSeconds', event.target.value)}
            />
            <FieldError error={errorOf('referenceSeconds')} />
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.attributes')}</span>
          <Textarea
            disabled={props.disabled}
            rows={2}
            value={draft.attributesJson}
            placeholder={t('admin.channelWorkspace.tier.attributesPlaceholder')}
            onChange={(event) => patch('attributesJson', event.target.value)}
          />
          <FieldError error={errorOf('attributesJson')} />
        </label>
      </section>

      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
        <div className="flex flex-col gap-1">
          <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.tier.section.price')}</h4>
          <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.hint.credits')}</p>
        </div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {priceFields.map((spec) => (
            <label key={spec.field} className="flex flex-col gap-1">
              <span className="text-caption text-muted">{t(spec.labelKey)}</span>
              <Input
                disabled={props.disabled}
                inputMode="decimal"
                value={draft[spec.field]}
                onChange={(event) => patch(spec.field, event.target.value)}
              />
              <FieldError error={errorOf(spec.field)} />
            </label>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.tier.section.rules')}</h4>
          <label className="flex items-center gap-2">
            <Switch
              size="sm"
              disabled={props.disabled}
              checked={draft.tokenPriceRulesEnabled}
              aria-label={t('admin.channelWorkspace.tier.tokenRulesEnabled')}
              onCheckedChange={(checked) => patch('tokenPriceRulesEnabled', checked)}
            />
            <span className="text-ui text-fg">{t('admin.channelWorkspace.tier.tokenRulesEnabled')}</span>
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.tier.tokenRules')}</span>
          <Textarea
            disabled={props.disabled}
            rows={3}
            value={draft.tokenPriceRulesJson}
            placeholder={t('admin.channelWorkspace.tier.tokenRulesPlaceholder')}
            onChange={(event) => patch('tokenPriceRulesJson', event.target.value)}
          />
          <FieldError error={errorOf('tokenPriceRulesJson')} />
        </label>
      </section>

      <section className="flex flex-col gap-3 rounded-md border border-line bg-surface p-3">
        <h4 className="text-ui font-medium text-fg">{t('admin.channelWorkspace.tier.section.flags')}</h4>
        <div className="flex flex-wrap gap-4">
          <label className="flex items-center gap-2">
            <Switch
              size="sm"
              disabled={props.disabled}
              checked={draft.enabled}
              aria-label={t('admin.channelWorkspace.form.enabled')}
              onCheckedChange={(checked) => patch('enabled', checked)}
            />
            <span className="text-ui text-fg">{t('admin.channelWorkspace.form.enabled')}</span>
          </label>
          <label className="flex items-center gap-2">
            <Switch
              size="sm"
              disabled={props.disabled}
              checked={draft.priceConfigured}
              aria-label={t('admin.channelWorkspace.tier.priceConfigured')}
              onCheckedChange={(checked) => patch('priceConfigured', checked)}
            />
            <span className="text-ui text-fg">{t('admin.channelWorkspace.tier.priceConfigured')}</span>
          </label>
        </div>
      </section>
    </div>
  )
}

function FieldError(props: { error?: PriceTierFormError }) {
  const t = useT()
  if (!props.error) return null
  return (
    <p role="alert" className="text-caption text-danger">
      {t(priceTierErrorKey(props.error.reason))}
    </p>
  )
}
