import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Notice } from '@/shared/ui/notice'
import type { DefaultsBudgetView } from '../model/skill-curation-budget'
import { StatCard } from './controls/stat-card'

/**
 * Enabled-draft prompt budget: totals/limit warning and composed preview both
 * come straight from the shared `buildSkillPromptBudget`; wording stays
 * estimate-only and never claims billing or final runtime output.
 */
export function SkillDefaultsBudget(props: {
  budget: DefaultsBudgetView
  onRetryMissing?: () => void
}) {
  const t = useT()
  const enabled = props.budget.enabled
  const incomplete = enabled.missingInstructions > 0

  return (
    <section
      data-defaults-budget
      data-budget-total-chars={String(enabled.totalChars)}
      data-budget-total-tokens={String(enabled.totalTokens)}
      data-budget-limit={String(enabled.limitChars)}
      data-budget-exceeded={enabled.exceeded ? 'true' : 'false'}
      data-budget-missing={String(enabled.missingInstructions)}
      data-budget-incomplete={incomplete ? 'true' : 'false'}
      data-budget-preview-truncated={enabled.previewTruncated ? 'true' : 'false'}
      className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4"
    >
      <div className="flex flex-col gap-1">
        <h2 className="text-ui font-semibold text-fg">
          {t('admin.skillCuration.budget.title')}
        </h2>
        <p className="text-caption text-muted">
          {t('admin.skillCuration.budget.hint')}
        </p>
        <p className="text-caption text-muted">
          {t('admin.skillCuration.budget.scopeNote')}
        </p>
      </div>

      <div className="grid gap-3 sm:grid-cols-3">
        <StatCard
          label={t('admin.skillCuration.budget.stats.chars')}
          value={
            incomplete
              ? t('admin.skillCuration.budget.incompleteValue', {
                  value: enabled.totalChars,
                })
              : String(enabled.totalChars)
          }
        />
        <StatCard
          label={t('admin.skillCuration.budget.stats.tokens')}
          value={String(enabled.totalTokens)}
        />
        <StatCard
          label={t('admin.skillCuration.budget.stats.limit')}
          value={String(enabled.limitChars)}
        />
      </div>

      {enabled.exceeded ? (
        <Notice tone="warning">
          <span data-budget-warning>
            {t('admin.skillCuration.budget.overLimit', {
              chars: enabled.totalChars,
              limit: enabled.limitChars,
              overBy: enabled.overBy,
            })}
          </span>
        </Notice>
      ) : null}

      {incomplete ? (
        <Notice tone="warning">
          <span className="flex flex-wrap items-center gap-2">
            <span data-budget-incomplete-notice>
              {t('admin.skillCuration.budget.incomplete', {
                count: enabled.missingInstructions,
              })}
            </span>
            {props.onRetryMissing ? (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                data-budget-retry
                onClick={props.onRetryMissing}
              >
                {t('admin.skillCuration.budget.retry')}
              </Button>
            ) : null}
          </span>
        </Notice>
      ) : null}

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-ui font-semibold text-fg">
            {t('admin.skillCuration.budget.preview.title')}
          </h3>
          {enabled.previewTruncated ? (
            <span data-preview-truncated className="text-caption text-warning">
              {t('admin.skillCuration.budget.preview.truncated', {
                limit: enabled.limitChars,
              })}
            </span>
          ) : null}
        </div>
        <p className="text-caption text-muted">
          {t('admin.skillCuration.budget.preview.hint')}
        </p>
        {enabled.preview ? (
          <pre
            data-defaults-preview
            className="max-h-96 overflow-auto whitespace-pre-wrap break-words rounded-md border border-line bg-sunken p-3 font-mono text-caption text-fg"
          >
            {enabled.preview}
          </pre>
        ) : (
          <p
            data-defaults-preview-empty
            className="rounded-md border border-line bg-sunken p-3 text-caption text-muted"
          >
            {t('admin.skillCuration.budget.preview.empty')}
          </p>
        )}
      </div>
    </section>
  )
}
