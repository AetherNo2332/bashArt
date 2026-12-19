import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import { keys } from '../hooks/queries'
import { useDramaDraft } from '../hooks/use-drama-draft'
import { errorKeys, issueKeys, reviewKeys } from '../model/labels'
import type { DramaProjectCommandPort } from '../model/ports'
import { RATIO_OPTIONS } from '../model/types'

const FIELD_CLASS = 'flex flex-col gap-2 text-caption font-medium text-muted'

export function NewProjectPage({
  projectCommand,
  userScope = 'isolated',
  onNavigate,
}: {
  projectCommand?: DramaProjectCommandPort
  userScope?: string
  onNavigate?: (path: string) => void
}) {
  const t = useT()
  const client = useQueryClient()
  const { draft, setDraft, issues, canCreate, submit } = useDramaDraft(
    undefined,
    undefined,
    projectCommand,
  )
  const [touched, setTouched] = useState(false)
  const patchDraft = (patch: Parameters<typeof setDraft>[0]) => {
    setTouched(true)
    setDraft(patch)
  }
  const open = (id: string) => onNavigate?.('/projects/' + encodeURIComponent(id))
  const mutation = useMutation({
    mutationFn: submit,
    onSuccess: async (result) => {
      if (result.projectId)
        await client.invalidateQueries({ queryKey: keys.list(userScope), exact: true })
      if (result.ok) open(result.projectId)
    },
  })
  const failure = mutation.data && !mutation.data.ok ? mutation.data : null
  const saved = failure?.projectId

  return (
    <div className="mx-auto flex h-full min-h-0 w-full max-w-[1400px] flex-col gap-5 p-6">
      <header className="flex min-h-9 items-center gap-2">
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('drama.studio.back')}
          onClick={() => onNavigate?.('/projects')}
        >
          <ArrowLeft />
        </Button>
        <h1 className="text-heading font-semibold tracking-[var(--ls-title)] text-fg">
          {t('drama.create.title')}
        </h1>
      </header>

      <form
        className="flex min-h-0 flex-1 flex-col"
        onSubmit={(event) => {
          event.preventDefault()
          if (canCreate && !mutation.isPending && !saved) mutation.mutate()
        }}
      >
        <fieldset
          disabled={!projectCommand || mutation.isPending || !!saved}
          className="grid min-h-0 flex-1 items-stretch gap-5 lg:grid-cols-[minmax(0,1fr)_380px]"
        >
          <label className="flex min-h-0 min-w-0 flex-col gap-3 rounded-2xl border border-line bg-surface p-5 shadow-xs">
            <span className="text-heading font-semibold text-fg">{t('drama.source')}</span>
            <Textarea
              className="min-h-64 flex-1 text-body leading-[var(--lh-body)]"
              placeholder={t('drama.create.source.textPlaceholder')}
              value={draft.sourceText}
              onChange={(event) => patchDraft({ sourceText: event.target.value })}
            />
            <span className="text-caption leading-[var(--lh-body)] text-muted">
              {t('drama.separator')}
            </span>
          </label>

          <section className="flex min-h-0 flex-col gap-4 rounded-2xl border border-line bg-surface p-5 text-ui shadow-xs">
            <h2 className="text-heading font-semibold text-fg">
              {t('drama.create.column.settings.title')}
            </h2>
            <label className={FIELD_CLASS}>
              {t('drama.create.settings.name')}
              <Input
                required
                placeholder={t('drama.create.settings.namePlaceholder')}
                value={draft.title}
                onChange={(event) => patchDraft({ title: event.target.value })}
              />
            </label>
            <label className={FIELD_CLASS}>
              {t('drama.create.split.chaptersPerEpisode')}
              <Input
                type="number"
                required
                min={limits.minChapters}
                max={limits.maxEpisodeChapters}
                value={draft.chaptersPerEpisode || ''}
                onChange={(event) =>
                  patchDraft({ chaptersPerEpisode: Number(event.target.value) })
                }
              />
            </label>
            <label className={FIELD_CLASS}>
              {t('drama.create.settings.language')}
              <Input
                required
                value={draft.dialogueLanguage}
                onChange={(event) => patchDraft({ dialogueLanguage: event.target.value })}
              />
            </label>
            <div className="flex flex-col gap-2 text-caption font-medium text-muted">
              <span>{t('drama.create.settings.ratio')}</span>
              <Segmented
                className="w-full [&>button]:flex-1"
                aria-label={t('drama.create.settings.ratio')}
                options={RATIO_OPTIONS.map((value) => ({ value, label: value }))}
                value={draft.ratio}
                onValueChange={(ratio) => patchDraft({ ratio: ratio as typeof draft.ratio })}
              />
            </div>
            <label className={FIELD_CLASS}>
              {t('drama.mode')}
              <Select
                aria-label={t('drama.mode')}
                value={draft.reviewMode}
                options={(['sample', 'promptPerEpisode', 'automatic'] as const).map((value) => ({
                  value,
                  label: t(reviewKeys[value]),
                }))}
                onValueChange={(reviewMode) =>
                  patchDraft({ reviewMode: reviewMode as typeof draft.reviewMode })
                }
              />
            </label>

            {touched && issues.length > 0 ? (
              <ul className="flex flex-col gap-1 rounded-lg border border-danger-soft bg-danger-soft px-3 py-2 text-caption text-danger">
                {issues.map((issue) => (
                  <li key={issue}>{t(issueKeys[issue])}</li>
                ))}
              </ul>
            ) : null}

            <div className="mt-auto flex flex-col gap-2 pt-1">
              <Button type="submit" variant="default" className="w-full" disabled={!canCreate}>
                <Sparkles />
                {t('drama.createWork')}
              </Button>
              {!canCreate ? (
                <p className="text-caption leading-[var(--lh-body)] text-muted">
                  {t('drama.create.action.disabledHint')}
                </p>
              ) : null}
            </div>
          </section>
        </fieldset>
      </form>

      {mutation.isPending ? (
        <p role="status" className="text-ui text-muted">
          {t('drama.creating')}
        </p>
      ) : null}
      {failure ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-xl border border-danger-soft bg-danger-soft px-4 py-3 text-ui text-danger"
        >
          <span>{t(errorKeys[failure.reason])}</span>
          {saved ? (
            <Button variant="outline" size="sm" onClick={() => open(saved)}>
              {t('drama.recover')}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
