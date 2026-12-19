import { errorKeys } from '../../model/labels'
import { useState } from 'react'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import { Input } from '@/shared/ui/input'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import { useT } from '@/i18n/react'
import type { DramaWorkspacePorts } from '../../model/ports'
import { useDramaStudio, type Studio } from '../../hooks/use-drama-studio'
import { StudioTopbar } from './studio-topbar'
import { EpisodeRail } from './episode-rail'
import { EpisodeViews } from './episode-views'
import { QueueBar } from './queue-bar'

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
  const t = useT(),
    s = useDramaStudio(ports, projectId, episodeId)
  return (
    <div className="flex h-full min-h-0 flex-col bg-app">
      <StudioTopbar studio={s} back={() => onNavigate?.('/projects')} />
      {s.error && (
        <div role="alert" className="flex items-center gap-2 bg-danger-soft p-3 text-danger">
          {t(errorKeys[s.error])}
          <Button onClick={s.retry}>{t('drama.list.retry')}</Button>
        </div>
      )}
      {s.loading ? (
        <p role="status">{t('drama.list.loading')}</p>
      ) : s.unavailable ? (
        !s.error && <p>{t('drama.error.unavailable')}</p>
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
            <main className="min-w-0 flex-1 overflow-auto p-5">
              {s.activeEpisodeId ? <EpisodeViews studio={s} /> : <Recovery studio={s} />}
            </main>
          </div>
          <QueueBar studio={s} />
        </>
      )}
    </div>
  )
}
function Recovery({ studio: s }: { studio: Studio }) {
  const t = useT(),
    [text, setText] = useState(''),
    [per, setPer] = useState<number>(limits.minChapters)
  const p = s.project!,
    flow = s.episodeFlow
  if (!flow || p.revision === undefined) return <p>{t('drama.studio.episode.empty')}</p>
  return (
    <section className="grid max-w-xl gap-4 rounded-xl border border-line bg-surface p-5">
      <h2>{t('drama.studio.episode.empty')}</h2>
      {p.chapters?.length ? (
        <form
          className="flex items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            s.write(() => flow.split(p.id, per))
          }}
        >
          <label>
            {t('drama.create.split.chaptersPerEpisode')}
            <Input
              type="number"
              required
              min={limits.minChapters}
              max={limits.maxEpisodeChapters}
              value={per || ''}
              onChange={(e) => setPer(Number(e.target.value))}
            />
          </label>
          <Button disabled={s.busy} type="submit">
            {t('drama.split')}
          </Button>
        </form>
      ) : (
        <>
          <Textarea
            aria-label={t('drama.source')}
            placeholder={t('drama.separator')}
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
          <Button
            disabled={s.busy || !text.trim()}
            onClick={() => s.write(() => flow.import(p.id, p.revision!, text, p.title))}
          >
            {t('drama.import')}
          </Button>
        </>
      )}
    </section>
  )
}
