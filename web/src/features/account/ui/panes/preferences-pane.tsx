import { useState } from 'react'
import { LOCALE_LABELS, SUPPORTED_LOCALES } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { clampInt } from '../../model/validation'
import { FieldRow } from '@/shared/ui/field-row'
import { Notice } from '@/shared/ui/notice'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

const TONE_OPTIONS = [
  { value: 'formal', labelKey: 'account.preferences.tone.formal' },
  { value: 'neutral', labelKey: 'account.preferences.tone.neutral' },
  { value: 'friendly', labelKey: 'account.preferences.tone.friendly' },
] as const

const DETAIL_OPTIONS = [
  { value: 'concise', labelKey: 'account.preferences.detail.concise' },
  { value: 'standard', labelKey: 'account.preferences.detail.standard' },
  { value: 'detailed', labelKey: 'account.preferences.detail.detailed' },
] as const

const FORMAT_OPTIONS = [
  { value: 'plain', labelKey: 'account.preferences.format.plain' },
  { value: 'markdown', labelKey: 'account.preferences.format.markdown' },
  { value: 'structured', labelKey: 'account.preferences.format.structured' },
] as const

/**
 * 偏好：语言（i18n 内核，实时切换不 reload）、主题只读说明、通知开关、
 * 默认生成张数、Agent 输出偏好。除语言外的写链路合同未对齐，控件 disabled。
 */
export function PreferencesPane({ data }: PaneProps) {
  const t = useT()
  const { locale, changeLocale } = useLocale()
  const prefs = data.preferences

  const [agentLanguage, setAgentLanguage] = useState(prefs?.agentOutputLanguage ?? '')
  const [agentTone, setAgentTone] = useState(prefs?.agentOutputTone ?? '')
  const [agentDetail, setAgentDetail] = useState(prefs?.agentOutputDetail ?? '')
  const [agentFormat, setAgentFormat] = useState(prefs?.agentOutputFormat ?? '')
  const [defaultCount, setDefaultCount] = useState(prefs?.defaultGenerateCount ?? 1)

  const localeOptions = SUPPORTED_LOCALES.map((item) => ({ value: item, label: LOCALE_LABELS[item] }))

  return (
    <div className="flex flex-col gap-4">
      <SettingsCard title={t('account.preferences.title')} description={t('account.preferences.description')}>
        <FieldRow label={t('account.preferences.language')} hint={t('account.preferences.languageHint')}>
          <Select
            value={locale}
            options={localeOptions}
            onValueChange={(next) => void changeLocale(next as typeof locale)}
            aria-label={t('account.preferences.language')}
          />
        </FieldRow>
        <Notice radius="lg" tone="info">{t('account.preferences.themeHint')}</Notice>
      </SettingsCard>

      <SettingsCard title={t('account.preferences.notifications')}>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.preferences.notifyDone')}</span>
            <span className="text-caption text-muted">{t('account.preferences.notifyDoneHint')}</span>
          </div>
          <Switch checked={prefs?.notifyOnGenerationDone ?? false} disabled />
        </div>
        <div className="flex items-center justify-between gap-4">
          <div className="flex flex-col gap-1">
            <span className="text-ui text-fg">{t('account.preferences.notifySound')}</span>
            <span className="text-caption text-muted">{t('account.preferences.notifySoundHint')}</span>
          </div>
          <Switch checked={prefs?.playNotificationSound ?? false} disabled />
        </div>
      </SettingsCard>

      <SettingsCard title={t('account.preferences.generation')}>
        <FieldRow
          label={t('account.preferences.defaultCount')}
          hint={t('account.preferences.defaultCountHint')}
          htmlFor="account-default-count"
        >
          <InputNumber
            id="account-default-count"
            value={defaultCount}
            min={1}
            max={9}
            disabled
            onChange={(next) => setDefaultCount(clampInt(next ?? 1, 1, 9))}
          />
        </FieldRow>
      </SettingsCard>

      <SettingsCard title={t('account.preferences.agentOutput')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('account.preferences.agentLanguage')}>
            <Select
              value={agentLanguage}
              disabled
              options={localeOptions}
              onValueChange={setAgentLanguage}
              aria-label={t('account.preferences.agentLanguage')}
            />
          </FieldRow>
          <FieldRow label={t('account.preferences.agentTone')}>
            <Select
              value={agentTone}
              disabled
              options={TONE_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
              onValueChange={setAgentTone}
              aria-label={t('account.preferences.agentTone')}
            />
          </FieldRow>
          <FieldRow label={t('account.preferences.agentDetail')}>
            <Select
              value={agentDetail}
              disabled
              options={DETAIL_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
              onValueChange={setAgentDetail}
              aria-label={t('account.preferences.agentDetail')}
            />
          </FieldRow>
          <FieldRow label={t('account.preferences.agentFormat')}>
            <Select
              value={agentFormat}
              disabled
              options={FORMAT_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
              onValueChange={setAgentFormat}
              aria-label={t('account.preferences.agentFormat')}
            />
          </FieldRow>
        </div>
        <Notice radius="lg" tone="warning">{t('account.preferences.unavailable')}</Notice>
      </SettingsCard>
    </div>
  )
}
