import { errorKeys, actionKeys } from '../../model/labels'
import * as Dialog from '@radix-ui/react-dialog'
import { useState } from 'react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { useT } from '@/i18n/react'
import { projectStatusKey, projectStatusTone } from '../../model/rules'
import type { Studio } from '../../hooks/use-drama-studio'
import type { Settings } from '../../model/types'
import { DRAMA_LIMITS as limits } from '@/contracts/drama-limits'

export function StudioTopbar({ studio: s, back }: { studio: Studio; back: () => void }) {
  const t = useT(),
    [open, setOpen] = useState(false)
  const p = s.project
  return (
    <header className="flex flex-wrap items-center gap-3 border-b border-line bg-surface px-4 py-3">
      <Button variant="ghost" onClick={back}>
        {t('drama.list.title')}
      </Button>
      {p && (
        <>
          <h1 className="truncate text-heading font-semibold">{p.title}</h1>
          <Tag tone={projectStatusTone(p.status)}>{t(projectStatusKey(p.status))}</Tag>
          <div className="ml-auto flex gap-2">
            {p.settings && s.workCommand && p.revision !== undefined && (
              <Dialog.Root open={open} onOpenChange={setOpen}>
                <Dialog.Trigger asChild>
                  <Button disabled={s.busy}>{t('drama.edit')}</Button>
                </Dialog.Trigger>
                <Dialog.Portal>
                  <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
                  <Dialog.Content
                    aria-describedby={undefined}
                    className="fixed left-1/2 top-1/2 z-modal w-full max-w-md -translate-x-1/2 -translate-y-1/2 bc-dialog max-h-dvh overflow-y-auto rounded-2xl border border-line bg-raised p-5"
                  >
                    <Dialog.Title className="mb-4 text-heading font-semibold">
                      {t('drama.edit')}
                    </Dialog.Title>
                    <SettingsForm
                      key={p.revision}
                      initial={p.settings}
                      studio={s}
                      close={() => setOpen(false)}
                    />
                  </Dialog.Content>
                </Dialog.Portal>
              </Dialog.Root>
            )}
            {s.action && (
              <Button variant="default" disabled={s.busy || !s.change} onClick={s.change}>
                {t(actionKeys[s.action])}
              </Button>
            )}
          </div>
        </>
      )}
    </header>
  )
}
function SettingsForm({
  initial,
  studio: s,
  close,
}: {
  initial: Settings
  studio: Studio
  close: () => void
}) {
  const t = useT(),
    [value, set] = useState(initial)
  const p = s.project!
  return (
    <form
      className="grid gap-3 text-ui"
      onSubmit={(e) => {
        e.preventDefault()
        s.write(() => s.workCommand!.update(p.id, p.revision!, value), undefined, close)
      }}
    >
      <label>
        {t('drama.create.settings.name')}
        <Input
          required
          value={value.title}
          onChange={(e) => set({ ...value, title: e.target.value })}
        />
      </label>
      <label>
        {t('drama.create.settings.language')}
        <Input
          required
          value={value.language}
          onChange={(e) => set({ ...value, language: e.target.value })}
        />
      </label>
      <label>
        {t('drama.create.settings.ratio')}
        <Input
          required
          value={value.aspect_ratio}
          onChange={(e) => set({ ...value, aspect_ratio: e.target.value })}
        />
      </label>
      <label>
        {t('drama.mode')}
        <select
          className="bc-field h-control w-full rounded-md bg-control-surface px-3"
          value={value.mode}
          onChange={(e) => set({ ...value, mode: e.target.value as Settings['mode'] })}
        >
          <option value="sample_confirm">{t('drama.create.review.sample')}</option>
          <option value="episode_confirm">{t('drama.create.review.promptPerEpisode')}</option>
          <option value="auto">{t('drama.create.review.automatic')}</option>
        </select>
      </label>
      <label>
        {t('drama.concurrency')}
        <Input
          required
          type="number"
          min={limits.minConcurrency}
          max={limits.maxConcurrency}
          value={value.concurrency || ''}
          onChange={(e) => set({ ...value, concurrency: Number(e.target.value) })}
        />
      </label>
      <label>
        {t('drama.promptMax')}
        <Input
          required
          type="number"
          min={limits.minPromptChars}
          max={limits.maxPromptMax}
          value={value.prompt_max_chars || ''}
          onChange={(e) => set({ ...value, prompt_max_chars: Number(e.target.value) })}
        />
      </label>
      {s.error && <p role="alert">{t(errorKeys[s.error])}</p>}
      <div className="flex justify-end gap-2">
        <Dialog.Close asChild>
          <Button>{t('drama.common.close')}</Button>
        </Dialog.Close>
        <Button type="submit" disabled={s.busy} variant="default">
          {t('drama.save')}
        </Button>
      </div>
    </form>
  )
}
