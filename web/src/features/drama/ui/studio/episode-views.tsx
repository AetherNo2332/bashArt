import {
  Check,
  CheckCircle2,
  Clapperboard,
  Film,
  ListChecks,
  Play,
  ScrollText,
  type LucideIcon,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { Tag } from '@/shared/ui/tag'
import type { Studio } from '../../hooks/use-drama-studio'
import { actionKeys, confirmKeys, stageKeys as stageLabelKeys } from '../../model/labels'
import { promptText } from '../../model/rules'
import { STAGE_KEYS } from '../../model/types'

export function EpisodeViews({ studio: s }: { studio: Studio }) {
  const t = useT()
  const data = s.context
  if (s.contextLoading) {
    return (
      <p role="status" className="text-ui text-muted">
        {t('drama.list.loading')}
      </p>
    )
  }
  if (!data) {
    return <p className="text-ui text-muted">{t('drama.studio.episode.empty')}</p>
  }

  const currentStage = STAGE_KEYS.indexOf(data.episode.stage)
  const shots = data.shots ?? []
  const cuts = data.cuts ?? []
  const prompts = data.prompts ?? []
  const scope = s.scope
  const nextStage = s.next
  const titleIsNumber =
    data.episode.title.replace(/\s+/g, '') ===
    (t('drama.studio.episode.numberLabel', { number: data.episode.index }) || '').replace(
      /\s+/g,
      '',
    )

  return (
    <section className="mx-auto flex max-w-6xl flex-col gap-4">
      <header className="flex flex-wrap items-center gap-3 rounded-lg border border-line bg-surface px-4 py-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2.5">
            <h2 className="min-w-0 truncate text-heading font-semibold text-fg">
              {data.episode.title}
            </h2>
            <Tag>{t(stageLabelKeys[data.episode.stage])}</Tag>
          </div>
          {titleIsNumber ? null : (
            <p className="mt-1.5 text-caption text-muted">
              {t('drama.studio.episode.numberLabel', { number: data.episode.index })}
            </p>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {scope ? (
            <Button variant="default" disabled={s.busy} onClick={s.confirm}>
              <CheckCircle2 />
              {t(confirmKeys[scope])}
            </Button>
          ) : null}
          {nextStage ? (
            <Button variant="outline" disabled={s.busy || !s.advance} onClick={s.advance}>
              <Play />
              {t('drama.next', { stage: t(stageLabelKeys[nextStage]) })}
            </Button>
          ) : null}
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-1.5">
        {STAGE_KEYS.map((stage, index) => {
          const state =
            index < currentStage ? 'done' : index === currentStage ? 'current' : 'upcoming'
          return (
            <span
              key={stage}
              className={cn(
                'inline-flex h-6 items-center gap-1 rounded-full border px-2 text-label font-medium',
                state === 'done' && 'border-success-soft bg-success-soft text-success',
                state === 'current' && 'border-info-soft bg-info-soft text-info',
                state === 'upcoming' && 'border-line-subtle bg-sunken text-muted',
              )}
            >
              {state === 'done' ? <Check aria-hidden className="size-3" /> : null}
              {t(stageLabelKeys[stage])}
            </span>
          )
        })}
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <section className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4">
          <PanelTitle icon={Clapperboard} title={t('drama.shots')} count={shots.length} />
          {shots.length === 0 ? (
            <EmptyHint label={t('drama.empty')} />
          ) : (
            <div className="flex flex-col gap-2">
              {shots.map((shot) => (
                <article
                  key={shot.id}
                  className="flex flex-wrap items-center gap-3 rounded-lg border border-line-subtle bg-sunken px-3 py-2.5"
                >
                  <span className="grid size-7 place-items-center rounded-md bg-control-selected-bg text-label font-semibold tabular-nums text-fg">
                    {shot.index}
                  </span>
                  <p className="min-w-0 flex-1 text-ui font-medium text-fg">
                    {t('drama.shot', {
                      index: shot.index,
                      seconds: shot.duration_seconds,
                    })}
                  </p>
                  <Tag>{shot.status}</Tag>
                </article>
              ))}
            </div>
          )}
        </section>

        <section className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4">
          <PanelTitle icon={Film} title={t('drama.cuts')} count={cuts.length} />
          {cuts.length === 0 ? (
            <EmptyHint label={t('drama.empty')} />
          ) : (
            <div className="flex flex-col gap-2">
              {cuts.map((cut) => (
                <article
                  key={cut.id}
                  className="flex flex-wrap items-center gap-2 rounded-lg border border-line-subtle bg-sunken px-3 py-2.5 text-ui"
                >
                  <Tag tone={cut.state === 'current' ? 'success' : 'warning'}>
                    {t(actionKeys[cut.state])}
                  </Tag>
                  <span className="font-medium text-fg">{t(actionKeys[cut.kind])}</span>
                  <span className="ml-auto min-w-0 max-w-full break-all font-mono text-caption text-muted">
                    {cut.resource_id}
                  </span>
                </article>
              ))}
            </div>
          )}
        </section>
      </div>

      <section className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4">
        <PanelTitle icon={ScrollText} title={t('drama.prompts')} count={prompts.length} />
        {prompts.length === 0 ? (
          <EmptyHint label={t('drama.empty')} />
        ) : (
          <div className="flex flex-col gap-2">
            {prompts.map((prompt) => (
              <article
                key={prompt.id}
                className="flex flex-col gap-1.5 rounded-lg border border-line-subtle bg-sunken px-3 py-3"
              >
                <header className="flex flex-wrap items-center gap-2 text-caption text-muted">
                  <ListChecks aria-hidden className="size-3.5 text-faint" />
                  <span className="font-mono">{prompt.subject_id}</span>
                  <span aria-hidden>·</span>
                  <span>v{prompt.version}</span>
                </header>
                <p className="whitespace-pre-wrap break-words text-ui leading-[1.7] text-fg">
                  {promptText(prompt.payload_json) ?? t('drama.badPrompt')}
                </p>
              </article>
            ))}
          </div>
        )}
      </section>
    </section>
  )
}

function PanelTitle({
  icon: Icon,
  title,
  count,
}: {
  icon: LucideIcon
  title: string
  count: number
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="grid size-7 place-items-center rounded-md bg-sunken text-muted">
        <Icon aria-hidden className="size-4" />
      </span>
      <h3 className="text-ui font-semibold text-fg">{title}</h3>
      <span className="ml-auto inline-flex h-6 min-w-6 items-center justify-center rounded-full bg-sunken px-2 text-label font-medium tabular-nums text-muted">
        {count}
      </span>
    </div>
  )
}

function EmptyHint({ label }: { label: string }) {
  return (
    <p className="flex min-h-24 items-center justify-center rounded-lg border border-dashed border-line-subtle bg-sunken px-3 py-6 text-caption text-muted">
      {label}
    </p>
  )
}
