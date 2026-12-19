import { AlertTriangle, FileUp, LoaderCircle, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { useDramaStudio, type Studio } from '../../hooks/use-drama-studio'
import { errorKeys } from '../../model/labels'
import type { DramaWorkspacePorts } from '../../model/ports'
import { EpisodeRail } from './episode-rail'
import { EpisodeViews } from './episode-views'
import { QueueBar } from './queue-bar'
import { StudioTopbar } from './studio-topbar'

export function DramaStudio({
  projectId,
  episodeId,
  onNavigate,
  ...ports
}: DramaWorkspacePorts & {
  projectId: string
  episodeId?: string
  onNavigate?: (to: string) => void
  onHandoff?: unknown
}) {
  const t = useT()
  const s = useDramaStudio(ports, projectId, episodeId)

  return (
    <div className="flex h-full min-h-0 flex-col bg-app">
      <StudioTopbar studio={s} back={() => onNavigate?.('/projects')} />
      {s.error ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 border-b border-danger-soft bg-danger-soft px-4 py-2.5 text-ui text-danger"
        >
          <AlertTriangle aria-hidden className="size-4 shrink-0" />
          <span>{t(errorKeys[s.error])}</span>
          <Button variant="outline" size="sm" onClick={s.retry}>
            {t('drama.list.retry')}
          </Button>
        </div>
      ) : null}
      {s.loading ? (
        <div
          role="status"
          aria-busy="true"
          className="flex min-h-0 flex-1 items-center justify-center gap-2 text-ui text-muted"
        >
          <LoaderCircle aria-hidden className="size-4 animate-spin text-faint" />
          {t('drama.list.loading')}
        </div>
      ) : s.unavailable ? (
        !s.error && (
          <div className="flex min-h-0 flex-1 items-center justify-center p-6">
            <p
              role="status"
              className="w-full max-w-md rounded-2xl border border-line bg-surface p-8 text-center text-ui text-muted"
            >
              {t('drama.error.unavailable')}
            </p>
          </div>
        )
      ) : (
        <>
          <div className="flex min-h-0 flex-1 flex-col md:flex-row">
            <EpisodeRail
              episodes={s.episodes}
              activeId={s.activeEpisodeId ?? null}
              search={s.episodeSearch}
              onSearch={s.setEpisodeSearch}
              onSelect={(id) =>
                onNavigate
                  ? onNavigate(
                      '/projects/' + encodeURIComponent(projectId) + '/e/' + encodeURIComponent(id),
                    )
                  : s.selectEpisode(id)
              }
            />
            <div className="min-w-0 flex-1 overflow-auto bg-app p-5">
              {s.activeEpisodeId ? <EpisodeViews studio={s} /> : <Recovery studio={s} />}
            </div>
          </div>
          <QueueBar studio={s} />
        </>
      )}
    </div>
  )
}

function Recovery({ studio: s }: { studio: Studio }) {
  const t = useT()
  const [text, setText] = useState('')
  const [per, setPer] = useState<number>(limits.minChapters)
  const p = s.project
  const flow = s.episodeFlow
  if (!flow || !p || p.revision === undefined) {
    return (
      <p className="mx-auto max-w-xl rounded-2xl border border-line bg-surface p-8 text-center text-ui text-muted">
        {t('drama.studio.episode.empty')}
      </p>
    )
  }
  return (
    <section className="mx-auto flex max-w-xl flex-col gap-4 rounded-2xl border border-line bg-surface p-5 shadow-xs">
      <h2 className="text-heading font-semibold text-fg">{t('drama.studio.episode.empty')}</h2>
      {p.chapters?.length ? (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(event) => {
            event.preventDefault()
            s.write(() => flow.split(p.id, per))
          }}
        >
          <label className="flex flex-col gap-2 text-caption font-medium text-muted">
            {t('drama.create.split.chaptersPerEpisode')}
            <Input
              className="w-32"
              type="number"
              required
              min={limits.minChapters}
              max={limits.maxEpisodeChapters}
              value={per || ''}
              onChange={(event) => setPer(Number(event.target.value))}
            />
          </label>
          <Button disabled={s.busy} type="submit">
            <Sparkles />
            {t('drama.split')}
          </Button>
        </form>
      ) : (
        <div className="flex flex-col gap-3">
          <Textarea
            rows={8}
            aria-label={t('drama.source')}
            placeholder={t('drama.separator')}
            value={text}
            onChange={(event) => setText(event.target.value)}
          />
          <div className="flex justify-end">
            <Button
              variant="default"
              disabled={s.busy || !text.trim()}
              onClick={() => s.write(() => flow.import(p.id, p.revision!, text, p.title))}
            >
              <FileUp />
              {t('drama.import')}
            </Button>
          </div>
        </div>
      )}
    </section>
  )
}
