import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, BookOpenText, ClipboardPaste, Sparkles } from 'lucide-react'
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
const PIPELINE = [
  'drama.list.pipeline.step1.title',
  'drama.list.pipeline.step2.title',
  'drama.list.pipeline.step3.title',
  'drama.list.pipeline.step4.title',
  'drama.list.pipeline.step5.title',
] as const
const SOURCE_FORMATS = [
  { key: 'drama.create.source.format.novel', available: true },
  { key: 'drama.create.source.format.script', available: false },
  { key: 'drama.create.source.format.storyboard', available: false },
] as const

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
  const { draft, setDraft, issues, canCreate, submit } = useDramaDraft(undefined, undefined, projectCommand)
  const [touched, setTouched] = useState(false)
  const [composerOpen, setComposerOpen] = useState(false)
  const patchDraft = (patch: Parameters<typeof setDraft>[0]) => {
    setTouched(true)
    setDraft(patch)
  }
  const open = (id: string) => onNavigate?.('/projects/' + encodeURIComponent(id))
  const mutation = useMutation({
    mutationFn: submit,
    onSuccess: async (result) => {
      if (result.projectId)
        await client.invalidateQueries({
          queryKey: keys.list(userScope),
          exact: true,
        })
      if (result.ok) open(result.projectId)
    },
  })
  const failure = mutation.data && !mutation.data.ok ? mutation.data : null
  const saved = failure?.projectId
  const landing = !composerOpen && draft.sourceText.trim() === ''

  return (
    <div className="flex h-full min-h-0 w-full flex-col">
      <header className="flex h-14 shrink-0 items-center gap-2 px-2">
        <Button
          variant="ghost"
          size="icon"
          aria-label={t('drama.studio.back')}
          onClick={() => onNavigate?.('/projects')}
        >
          <ArrowLeft />
        </Button>
        <h1 className="text-heading font-semibold tracking-[var(--ls-title)] text-fg">{t('drama.create.title')}</h1>
      </header>

      {landing ? (
        <div className="flex min-h-0 flex-1 flex-col px-4 pb-4">
          <div
            className="mx-auto mb-3 grid w-full max-w-[860px] grid-cols-1 gap-2 sm:grid-cols-3"
            role="radiogroup"
            aria-label={t('drama.source')}
          >
            {SOURCE_FORMATS.map((format) => (
              <div
                key={format.key}
                role="radio"
                aria-checked={format.available}
                aria-disabled={!format.available}
                className={
                  format.available
                    ? 'grid min-h-16 grid-cols-[18px_minmax(0,1fr)] items-start gap-2 rounded-xl border border-accent bg-accent-soft p-4 text-left'
                    : 'grid min-h-16 grid-cols-[18px_minmax(0,1fr)] items-start gap-2 rounded-xl border border-line bg-surface p-4 text-left text-muted'
                }
              >
                <span
                  aria-hidden
                  className={
                    format.available
                      ? 'mt-0.5 grid size-[18px] place-items-center rounded-full border border-accent'
                      : 'mt-0.5 grid size-[18px] place-items-center rounded-full border border-line-strong'
                  }
                >
                  {format.available ? <span className="size-2 rounded-full bg-accent" /> : null}
                </span>
                <span className="flex min-w-0 flex-col gap-1">
                  <span className="text-label font-semibold text-fg">{t(format.key)}</span>
                  {!format.available ? (
                    <span className="text-label text-muted">{t('drama.create.source.format.pending')}</span>
                  ) : null}
                </span>
              </div>
            ))}
          </div>
          <div className="bc-drama-drop flex min-h-[360px] flex-1 flex-col items-center justify-center gap-4 rounded-2xl border-[1.5px] border-dashed border-line-strong px-6 py-10 text-center">
            <span className="grid size-[72px] place-items-center rounded-2xl bg-surface text-accent shadow-md">
              <BookOpenText aria-hidden className="size-7" />
            </span>
            <div className="flex max-w-[560px] flex-col gap-2">
              <h2 className="text-title font-semibold text-fg">{t('drama.list.empty.title')}</h2>
              <p className="text-body leading-[1.7] text-muted">{t('drama.list.empty.hint')}</p>
            </div>
            <Button
              variant="default"
              size="lg"
              disabled={!projectCommand || mutation.isPending}
              onClick={() => setComposerOpen(true)}
            >
              <ClipboardPaste />
              {t('drama.list.hero.paste')}
            </Button>
            <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
              {PIPELINE.map((key, index) => (
                <span
                  key={key}
                  className="inline-flex h-8 items-center gap-2 rounded-full border border-line bg-surface pl-2 pr-4 text-label text-muted"
                >
                  <span className="grid size-5 place-items-center rounded-full bg-accent-soft text-label font-semibold tabular-nums text-accent">
                    {index + 1}
                  </span>
                  {t(key)}
                </span>
              ))}
            </div>
          </div>
        </div>
      ) : null}

      <form
        className="flex min-h-0 flex-1 flex-col px-4 pb-4"
        hidden={landing}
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
            <span className="text-caption leading-[var(--lh-body)] text-muted">{t('drama.separator')}</span>
          </label>

          <section className="flex min-h-0 flex-col gap-4 rounded-2xl border border-line bg-surface p-5 text-ui shadow-xs">
            <h2 className="text-heading font-semibold text-fg">{t('drama.create.column.settings.title')}</h2>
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
                onChange={(event) => patchDraft({ chaptersPerEpisode: Number(event.target.value) })}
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
                options={RATIO_OPTIONS.map((value) => ({
                  value,
                  label: value,
                }))}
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
                  patchDraft({
                    reviewMode: reviewMode as typeof draft.reviewMode,
                  })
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
