import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'
import { useT } from '@/i18n/react'
import type {
  LanguageOption,
  ModelChoice,
  ModelSlotOption,
  ReferenceSchemeOption,
  ShortplaySettings,
  StyleOption,
} from '../model/types'
import { MODEL_SLOT_IDS } from '../model/types'
import { GapBanner } from './gap-banner'

/** 设置标签：画幅只读 / 风格 / 语言 / 参考方案 / 7 模型槽；整份保存，回执为权威。 */
export interface SettingsTabProps {
  settings: ShortplaySettings
  styles: StyleOption[]
  languages: LanguageOption[]
  schemes: ReferenceSchemeOption[]
  modelSlots: ModelSlotOption[]
  dirty: boolean
  saving: boolean
  available: boolean
  onPatch: (patch: Partial<ShortplaySettings>) => void
  onSetModelSlot: (slotId: string, choice: ModelChoice) => void
  onSave: () => void
  onReset: () => void
}

export function SettingsTab({
  settings,
  styles,
  languages,
  schemes,
  modelSlots,
  dirty,
  saving,
  available,
  onPatch,
  onSetModelSlot,
  onSave,
  onReset,
}: SettingsTabProps) {
  const t = useT()
  const modelSlotsEmpty = modelSlots.length === 0

  return (
    <div className="flex flex-col gap-4">
      <GapBanner noticeKey="shortplay.detail.settings.gapNotice" />

      <section className="flex flex-col gap-3 rounded-lg border border-line-subtle bg-surface p-4">
        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('shortplay.detail.settings.aspectLabel')}</span>
          <span className="text-body text-fg">{settings.aspectRatio}</span>
        </div>
        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('shortplay.detail.settings.styleLabel')}</span>
          <Select
            value={settings.styleId ?? ''}
            disabled={!available || styles.length === 0}
            options={styles.map((style) => ({ value: style.id, label: style.label }))}
            onValueChange={(id) => onPatch({ styleId: id === '' ? null : id })}
          />
        </div>
        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('shortplay.detail.settings.languageLabel')}</span>
          <Select
            value={settings.languageId ?? ''}
            disabled={!available || languages.length === 0}
            options={languages.map((language) => ({ value: language.id, label: language.label }))}
            onValueChange={(id) => onPatch({ languageId: id === '' ? null : id })}
          />
        </div>
        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">
            {t('shortplay.detail.settings.referenceSchemeLabel')}
          </span>
          <Select
            value={settings.referenceSchemeId ?? ''}
            disabled={!available || schemes.length === 0}
            options={schemes.map((scheme) => ({ value: scheme.id, label: scheme.label }))}
            onValueChange={(id) => onPatch({ referenceSchemeId: id === '' ? null : id })}
          />
        </div>
      </section>

      <section className="flex flex-col gap-3 rounded-lg border border-line-subtle bg-surface p-4">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-caption font-medium text-muted">
            {t('shortplay.detail.settings.modelSlotsLabel')}
          </h2>
        </div>
        {modelSlotsEmpty ? (
          <GapBanner noticeKey="shortplay.detail.settings.modelSlotUnavailable" />
        ) : null}
        <div className="grid gap-3 sm:grid-cols-2">
          {MODEL_SLOT_IDS.map((slotId, index) => {
            const choice = settings.modelSlots.find((slot) => slot.slotId === slotId)
            const slotOptions = modelSlots
              .filter((slot) => slot.slotId === slotId)
              .map((slot) => ({
                value: slot.modelId ?? '',
                label: slot.modelLabel ?? slot.label,
              }))
            return (
              <div key={slotId} className="flex flex-col gap-1">
                <span className="text-caption text-muted">
                  {t('shortplay.detail.settings.modelSlot', { n: index + 1 })}
                </span>
                <Select
                  value={choice?.modelId ?? ''}
                  disabled={!available || modelSlotsEmpty}
                  options={slotOptions}
                  onValueChange={(id) =>
                    onSetModelSlot(slotId, {
                      slotId,
                      modelId: id === '' ? null : id,
                      modelLabel: slotOptions.find((option) => option.value === id)?.label ?? null,
                    })
                  }
                />
              </div>
            )
          })}
        </div>
      </section>

      <div className="flex items-center justify-end gap-2">
        <Button variant="ghost" disabled={!available || saving} onClick={onReset}>
          {t('shortplay.detail.settings.reset')}
        </Button>
        <Button
          variant="default"
          disabled={!available || !dirty || saving}
          onClick={onSave}
        >
          {t('shortplay.detail.settings.save')}
        </Button>
      </div>
    </div>
  )
}
