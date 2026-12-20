import * as Dialog from '@radix-ui/react-dialog'
import { ArrowLeft, Pause, Play, Settings2 } from 'lucide-react'
import { useState } from 'react'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { actionKeys, errorKeys, workModeKeys } from '../../model/labels'
import type { Settings } from '../../model/types'
import type { Studio } from '../../hooks/use-drama-studio'
import { StatusChip } from '../collection/status-chip'

const FIELD_CLASS = 'flex flex-col gap-2 text-caption font-medium text-muted'
const MODES = ['sample_confirm', 'episode_confirm', 'auto'] as const

export function StudioTopbar({ studio: s, back }: { studio: Studio; back: () => void }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const p = s.project
  const action = s.action
  const ActionIcon = action === 'pause' ? Pause : Play

  return (
    <header className="flex h-14 min-h-14 shrink-0 flex-nowrap items-center gap-3 border-b border-line bg-app px-2 pr-4 py-0">
      <Button variant="ghost" size="icon" aria-label={t('drama.studio.back')} onClick={back}>
        <ArrowLeft />
      </Button>
      {p ? (
        <>
          <h1 className="min-w-0 truncate text-heading font-semibold text-fg">{p.title}</h1>
          <StatusChip status={p.status} size="bar" />
          {p.doneEpisodes !== undefined && p.totalEpisodes !== undefined && p.totalEpisodes > 0 ? (
            <div className="hidden min-w-0 items-center gap-2 whitespace-nowrap text-label text-muted xl:flex">
              <span className="h-[5px] w-[120px] overflow-hidden rounded-full bg-line-strong">
                <span
                  className="bc-drama-meter-fill block h-full rounded-full"
                  style={{
                    width: `${Math.min(100, Math.round((p.doneEpisodes / p.totalEpisodes) * 100))}%`,
                  }}
                />
              </span>
              <span className="truncate">
                {t('drama.studio.progress', {
                  done: p.doneEpisodes,
                  total: p.totalEpisodes,
                  chapters: p.chapters?.length ?? 0,
                })}
              </span>
            </div>
          ) : null}
          <div className="ml-auto flex shrink-0 items-center gap-2">
            {p.settings && s.workCommand && p.revision !== undefined ? (
              <Dialog.Root open={open} onOpenChange={setOpen}>
                <Dialog.Trigger asChild>
                  <Button variant="outline" size="sm" disabled={s.busy}>
                    <Settings2 />
                    {t('drama.edit')}
                  </Button>
                </Dialog.Trigger>
                <Dialog.Portal>
                  <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
                  <Dialog.Content
                    aria-describedby={undefined}
                    className="fixed left-1/2 top-1/2 z-modal max-h-[calc(100dvh-2rem)] w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-y-auto bc-dialog rounded-2xl border border-line bg-raised p-5"
                  >
                    <Dialog.Title className="mb-4 text-heading font-semibold text-fg">{t('drama.edit')}</Dialog.Title>
                    <SettingsForm key={p.revision} initial={p.settings} studio={s} close={() => setOpen(false)} />
                  </Dialog.Content>
                </Dialog.Portal>
              </Dialog.Root>
            ) : null}
            {action ? (
              <Button
                variant={action === 'pause' ? 'outline' : 'default'}
                disabled={s.busy || !s.change}
                onClick={s.change}
              >
                <ActionIcon />
                {t(actionKeys[action])}
              </Button>
            ) : null}
          </div>
        </>
      ) : null}
    </header>
  )
}

function SettingsForm({ initial, studio: s, close }: { initial: Settings; studio: Studio; close: () => void }) {
  const t = useT()
  const [value, set] = useState(initial)
  const p = s.project!

  return (
    <form
      className="grid gap-4 text-ui"
      onSubmit={(event) => {
        event.preventDefault()
        s.write(() => s.workCommand!.update(p.id, p.revision!, value), undefined, close)
      }}
    >
      <div className="grid grid-cols-2 gap-3">
        <label className={`${FIELD_CLASS} col-span-2`}>
          {t('drama.create.settings.name')}
          <Input required value={value.title} onChange={(event) => set({ ...value, title: event.target.value })} />
        </label>
        <label className={FIELD_CLASS}>
          {t('drama.create.settings.ratio')}
          <Input
            required
            value={value.aspect_ratio}
            onChange={(event) => set({ ...value, aspect_ratio: event.target.value })}
          />
        </label>
        <label className={FIELD_CLASS}>
          {t('drama.create.settings.language')}
          <Input
            required
            value={value.language}
            onChange={(event) => set({ ...value, language: event.target.value })}
          />
        </label>
        <label className={`${FIELD_CLASS} col-span-2`}>
          {t('drama.mode')}
          <Select
            aria-label={t('drama.mode')}
            value={value.mode}
            options={MODES.map((mode) => ({
              value: mode,
              label: t(workModeKeys[mode]),
            }))}
            onValueChange={(mode) => set({ ...value, mode: mode as Settings['mode'] })}
          />
        </label>
        <label className={FIELD_CLASS}>
          {t('drama.concurrency')}
          <Input
            required
            type="number"
            min={limits.minConcurrency}
            max={limits.maxConcurrency}
            value={value.concurrency || ''}
            onChange={(event) => set({ ...value, concurrency: Number(event.target.value) })}
          />
        </label>
        <label className={FIELD_CLASS}>
          {t('drama.promptMax')}
          <Input
            required
            type="number"
            min={limits.minPromptChars}
            max={limits.maxPromptMax}
            value={value.prompt_max_chars || ''}
            onChange={(event) => set({ ...value, prompt_max_chars: Number(event.target.value) })}
          />
        </label>
      </div>
      {s.error ? (
        <p
          role="alert"
          className="rounded-lg border border-danger-soft bg-danger-soft px-3 py-2 text-caption text-danger"
        >
          {t(errorKeys[s.error])}
        </p>
      ) : null}
      <div className="flex justify-end gap-2 border-t border-line-subtle pt-3">
        <Dialog.Close asChild>
          <Button variant="outline">{t('drama.common.close')}</Button>
        </Dialog.Close>
        <Button type="submit" disabled={s.busy} variant="default">
          {t('drama.save')}
        </Button>
      </div>
    </form>
  )
}
