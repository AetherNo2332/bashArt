import { stageKeys, confirmKeys, actionKeys } from '../../model/labels'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import type { Studio } from '../../hooks/use-drama-studio'
import { promptText } from '../../model/rules'
export function EpisodeViews({ studio: s }: { studio: Studio }) {
  const t = useT(),
    data = s.context
  if (s.contextLoading) return <p role="status">{t('drama.list.loading')}</p>
  if (!data) return <p>{t('drama.studio.episode.empty')}</p>
  return (
    <section className="grid gap-5">
      <header className="flex flex-wrap items-center gap-3">
        <h2 className="text-heading font-semibold">{data.episode.title}</h2>
        <Tag>{t(stageKeys[data.episode.stage])}</Tag>
        {s.scope && (
          <Button variant="default" disabled={s.busy} onClick={s.confirm}>
            {t(confirmKeys[s.scope])}
          </Button>
        )}
        {s.next && (
          <Button disabled={s.busy || !s.advance} onClick={s.advance}>
            {t('drama.next', { stage: t(stageKeys[s.next]) })}
          </Button>
        )}
      </header>
      <div className="grid gap-3 md:grid-cols-2">
        <section className="rounded-xl border border-line bg-surface p-4">
          <h3>{t('drama.shots')}</h3>
          {!data.shots?.length && <p className="text-muted">{t('drama.empty')}</p>}
          {data.shots?.map((shot) => (
            <p className="border-b border-line-subtle py-3 text-ui" key={shot.id}>
              {t('drama.shot', { index: shot.index, seconds: shot.duration_seconds })} ·{' '}
              {shot.status}
            </p>
          ))}
        </section>
        <section className="rounded-xl border border-line bg-surface p-4">
          <h3>{t('drama.cuts')}</h3>
          {!data.cuts?.length && <p className="text-muted">{t('drama.empty')}</p>}
          {data.cuts?.map((cut) => (
            <div key={cut.id} className="flex flex-wrap gap-2 py-2 text-ui">
              <Tag tone={cut.state === 'current' ? 'success' : 'warning'}>
                {t(actionKeys[cut.state])}
              </Tag>
              {t(actionKeys[cut.kind])}
              <span className="break-all">{cut.resource_id}</span>
            </div>
          ))}
        </section>
      </div>
      <section className="rounded-xl border border-line bg-surface p-4">
        <h3>{t('drama.prompts')}</h3>
        {!data.prompts?.length && <p className="text-muted">{t('drama.empty')}</p>}
        {data.prompts?.map((prompt) => (
          <article
            className="mt-3 whitespace-pre-wrap break-words border-t border-line py-3 text-ui"
            key={prompt.id}
          >
            <span className="block text-caption text-muted">
              {prompt.subject_id} · {prompt.version}
            </span>
            {promptText(prompt.payload_json) ?? t('drama.badPrompt')}
          </article>
        ))}
      </section>
    </section>
  )
}
