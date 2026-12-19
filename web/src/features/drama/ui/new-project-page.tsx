import { errorKeys, issueKeys, reviewKeys } from '../model/labels'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { Select } from '@/shared/ui/select'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import type { DramaProjectCommandPort } from '../model/ports'
import { RATIO_OPTIONS } from '../model/types'
import { useDramaDraft } from '../hooks/use-drama-draft'
import { keys } from '../hooks/queries'

export function NewProjectPage({
  projectCommand,
  userScope = 'isolated',
  onNavigate,
}: {
  projectCommand?: DramaProjectCommandPort
  userScope?: string
  onNavigate?: (path: string) => void
}) {
  const t = useT(),
    client = useQueryClient()
  const { draft, setDraft, issues, canCreate, submit } = useDramaDraft(
    undefined,
    undefined,
    projectCommand,
  )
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
    <main className="h-full overflow-auto p-6">
      <h1 className="mb-5 text-title font-semibold">{t('drama.create.title')}</h1>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (canCreate && !mutation.isPending && !saved) mutation.mutate()
        }}
      >
        <fieldset
          disabled={!projectCommand || mutation.isPending || !!saved}
          className="grid gap-5 lg:grid-cols-3"
        >
          <label className="flex flex-col gap-3 rounded-2xl border border-line bg-surface p-5 lg:col-span-2">
            {t('drama.source')}
            <Textarea
              rows={18}
              value={draft.sourceText}
              onChange={(e) => setDraft({ sourceText: e.target.value })}
            />
            <span className="text-caption text-muted">{t('drama.separator')}</span>
          </label>
          <section className="flex flex-col gap-4 rounded-2xl border border-line bg-surface p-5 text-ui">
            <label>
              {t('drama.create.settings.name')}
              <Input value={draft.title} onChange={(e) => setDraft({ title: e.target.value })} />
            </label>
            <label>
              {t('drama.create.split.chaptersPerEpisode')}
              <Input
                type="number"
                min={limits.minChapters}
                max={limits.maxEpisodeChapters}
                value={draft.chaptersPerEpisode || ''}
                onChange={(e) => setDraft({ chaptersPerEpisode: Number(e.target.value) })}
              />
            </label>
            <label>
              {t('drama.create.settings.language')}
              <Input
                required
                value={draft.dialogueLanguage}
                onChange={(e) => setDraft({ dialogueLanguage: e.target.value })}
              />
            </label>
            <label>
              {t('drama.create.settings.ratio')}
              <Select
                aria-label={t('drama.create.settings.ratio')}
                value={draft.ratio}
                options={RATIO_OPTIONS.map((value) => ({ value, label: value }))}
                onValueChange={(ratio) => setDraft({ ratio: ratio as typeof draft.ratio })}
              />
            </label>
            <label>
              {t('drama.mode')}
              <Select
                aria-label={t('drama.mode')}
                value={draft.reviewMode}
                options={(['sample', 'promptPerEpisode', 'automatic'] as const).map((value) => ({
                  value,
                  label: t(reviewKeys[value]),
                }))}
                onValueChange={(reviewMode) =>
                  setDraft({ reviewMode: reviewMode as typeof draft.reviewMode })
                }
              />
            </label>
            {issues.length > 0 && (
              <p className="text-caption text-muted">{t(issueKeys[issues[0]!])}</p>
            )}
            <Button type="submit" variant="default" disabled={!canCreate}>
              {t('drama.createWork')}
            </Button>
          </section>
        </fieldset>
      </form>
      {mutation.isPending && <p role="status">{t('drama.creating')}</p>}
      {failure && (
        <p role="alert">
          {t(errorKeys[failure.reason])}{' '}
          {saved && <Button onClick={() => open(saved)}>{t('drama.recover')}</Button>}
        </p>
      )}
    </main>
  )
}
