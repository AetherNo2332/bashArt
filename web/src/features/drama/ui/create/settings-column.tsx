import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Segmented } from '@/shared/ui/segmented'
import type { DraftIssue } from '../../model/rules'
import type { DramaDraft, DramaQuote, ModelOption } from '../../model/types'
import { RATIO_OPTIONS } from '../../model/types'
import { FieldLabel, SectionCard } from './compose-controls'

interface SettingsColumnProps {
  draft: DramaDraft
  issues: DraftIssue[]
  canCreate: boolean
  quote: DramaQuote
  models: ModelOption[]
  unavailable: boolean
  modelsAvailable: boolean
  setDraft: (patch: Partial<DramaDraft>) => void
  setModel: (id: string | null) => void
  onSubmit: () => void
  onSaveDraft: () => void
}

/** 右栏：制作配置 + 报价预估 + 提交 / 存草稿操作。 */
export function SettingsColumn({
  draft,
  issues,
  canCreate,
  quote,
  models,
  unavailable,
  modelsAvailable,
  setDraft,
  setModel,
  onSubmit,
  onSaveDraft,
}: SettingsColumnProps) {
  const t = useT()
  const hasIssue = (issue: DraftIssue) => issues.includes(issue)

  return (
    <aside className="flex flex-col gap-3">
      <SectionCard title={t('drama.create.column.settings.title')}>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.name')}</FieldLabel>
          <Input
            placeholder={t('drama.create.settings.namePlaceholder')}
            value={draft.title}
            onChange={(event) => setDraft({ title: event.target.value })}
          />
          {hasIssue('titleEmpty') ? (
            <p className="text-caption text-danger">{t('drama.create.issue.titleEmpty')}</p>
          ) : null}
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.ratio')}</FieldLabel>
          <div className="grid grid-cols-3 gap-2">
            {RATIO_OPTIONS.map((ratio) => (
              <button
                key={ratio}
                type="button"
                aria-pressed={draft.ratio === ratio}
                disabled={unavailable}
                onClick={() => setDraft({ ratio })}
                className={cn(
                  'rounded-lg border border-line bg-surface px-2 py-2 text-caption text-muted transition-colors',
                  'hover:border-line-strong disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:text-muted disabled:hover:border-line-subtle',
                  draft.ratio === ratio && 'border-line-strong bg-accent-soft',
                )}
              >
                {ratio}
              </button>
            ))}
          </div>
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.episodeDuration')}</FieldLabel>
          <InputNumber
            min={15}
            max={600}
            value={draft.episodeDuration}
            onChange={(value) => setDraft({ episodeDuration: value ?? 60 })}
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.language')}</FieldLabel>
          <Select
            disabled
            placeholder={t('drama.create.settings.languagePlaceholder')}
            options={[]}
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.rhythm')}</FieldLabel>
          <Segmented
            className="w-full"
            options={[
              { value: 'sequential', label: t('drama.create.rhythm.sequential') },
              { value: 'parallel', label: t('drama.create.rhythm.parallel') },
            ]}
            value={draft.rhythm}
            onValueChange={(value) => setDraft({ rhythm: value as DramaDraft['rhythm'] })}
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.continuity')}</FieldLabel>
          <Segmented
            className="w-full"
            options={[
              { value: 'lastFrame', label: t('drama.create.continuity.lastFrame') },
              { value: 'parallel', label: t('drama.create.continuity.parallel') },
            ]}
            value={draft.continuity}
            onValueChange={(value) =>
              setDraft({ continuity: value as DramaDraft['continuity'] })
            }
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.model')}</FieldLabel>
          <Select
            disabled={!modelsAvailable || models.length === 0}
            placeholder={t('drama.create.model.unavailable')}
            value={draft.modelId ?? undefined}
            onValueChange={setModel}
            options={models.map((model) => ({ value: model.id, label: model.label }))}
          />
        </div>
        <div className="flex flex-col gap-1">
          <FieldLabel>{t('drama.create.settings.budgetCap')}</FieldLabel>
          <InputNumber
            min={0}
            value={draft.budgetCap}
            onChange={(value) => setDraft({ budgetCap: value })}
          />
        </div>
      </SectionCard>

      <section className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4 shadow-xs">
        <FieldLabel>{t('drama.create.quote.title')}</FieldLabel>
        {quote.known && quote.episodeCount !== null ? (
          <>
            <p className="text-ui text-fg">
              {t('drama.create.quote.episodes', { count: quote.episodeCount })}
            </p>
            {quote.creditsMin !== null && quote.creditsMax !== null ? (
              <p className="text-caption text-muted">
                {t('drama.create.quote.credits', { min: quote.creditsMin, max: quote.creditsMax })}
              </p>
            ) : null}
          </>
        ) : (
          <p className="text-caption text-muted">{t('drama.create.quote.unavailable')}</p>
        )}
      </section>

      <div className="flex flex-col gap-2">
        <Button variant="default" disabled={!canCreate} onClick={onSubmit}>
          {t('drama.create.action.start')}
        </Button>
        <Button variant="outline" disabled={!canCreate} onClick={onSubmit}>
          {t('drama.create.action.autoStart')}
        </Button>
        <Button variant="ghost" disabled={unavailable} onClick={onSaveDraft}>
          {t('drama.create.action.saveDraft')}
        </Button>
        {!canCreate ? (
          <p className="text-caption text-muted">{t('drama.create.action.disabledHint')}</p>
        ) : null}
      </div>
    </aside>
  )
}
