import { ArrowUp, FolderOpen, ImagePlus, Plus } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem } from '@/shared/ui/dropdown'
import { InputBezel, PromptInput, PromptInputActions, PromptInputTextarea } from '@/shared/ui/prompt-input'
import { Select } from '@/shared/ui/select'
import { SpotlightSurface } from '@/shared/ui/spotlight-surface'
import type { HomeAgentEntry } from '../../hooks/use-home-agent-entry'

const WEEKDAY_KEYS = [
  'creation.home.weekday.0',
  'creation.home.weekday.1',
  'creation.home.weekday.2',
  'creation.home.weekday.3',
  'creation.home.weekday.4',
  'creation.home.weekday.5',
  'creation.home.weekday.6',
] as const

const GREETING_KEYS = {
  morning: [
    'creation.home.greetingMorning.1',
    'creation.home.greetingMorning.2',
    'creation.home.greetingMorning.3',
  ],
  afternoon: [
    'creation.home.greetingAfternoon.1',
    'creation.home.greetingAfternoon.2',
    'creation.home.greetingAfternoon.3',
  ],
  evening: [
    'creation.home.greetingEvening.1',
    'creation.home.greetingEvening.2',
    'creation.home.greetingEvening.3',
  ],
  lateNight: [
    'creation.home.greetingLateNight.1',
    'creation.home.greetingLateNight.2',
    'creation.home.greetingLateNight.3',
  ],
} as const

function greetingKeyForNow(now: Date) {
  const hour = now.getHours()
  const day = now.getDay()
  const bucket =
    hour >= 5 && hour < 12
      ? GREETING_KEYS.morning
      : hour >= 12 && hour < 18
        ? GREETING_KEYS.afternoon
        : hour >= 18 && hour < 22
          ? GREETING_KEYS.evening
          : GREETING_KEYS.lateNight
  return bucket[(day + hour) % bucket.length] ?? bucket[0]
}

/**
 * 着陆主输入区：极简双层倒角质感框（外层柔和发丝槽 + 内层微高光雾面）。
 * 视图只收 hooks 投影与入口回调；提交与登录门禁规则不在本文件。
 */
export function LandingHero({
  entry,
  greetingName,
}: {
  entry: HomeAgentEntry
  greetingName?: string
}) {
  const t = useT()
  const now = new Date()
  const weekdayKey = WEEKDAY_KEYS[now.getDay()] ?? 'creation.home.weekday.0'
  const greetingKey = greetingKeyForNow(now)
  const trimmedName = greetingName?.trim() ?? ''

  return (
    <section className="mx-auto flex w-full max-w-[720px] flex-col items-center px-4 pb-6 pt-12 sm:pt-16">
      <div className="mb-7 flex w-full flex-col items-center gap-2 text-center sm:mb-8">
        <h1 className="v0-home-greeting w-full break-words text-display font-semibold leading-tight tracking-[-0.025em] text-fg">
          <span>{t(greetingKey, { weekday: t(weekdayKey) })}</span>
          <span className="v0-home-greeting-accent font-normal">
            {trimmedName || t('creation.home.greetingFriend')}
          </span>
        </h1>
        <p className="text-body text-muted">{t('creation.home.subtitle')}</p>
      </div>

      <SpotlightSurface className="w-full rounded-shell">
        <InputBezel>
          <PromptInput
            value={entry.draft}
            onValueChange={entry.setDraft}
            onSubmit={() => {
              if (entry.canSend) void entry.submit()
            }}
            className="w-full p-4 pb-3"
          >
            <PromptInputTextarea
              placeholder={t('creation.home.inputPlaceholder')}
              rows={2}
              aria-label={t('creation.home.inputPlaceholder')}
              className="min-h-16 px-1.5 py-1 text-heading leading-relaxed text-fg placeholder:text-faint"
            />

            <PromptInputActions
              className="mt-2 flex min-w-0 items-center gap-2 pt-1"
              onClick={(event) => event.stopPropagation()}
            >
              <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-1.5">
                <Dropdown
                  side="top"
                  trigger={
                    <button
                      type="button"
                      aria-label={t('creation.home.add')}
                      title={t('creation.home.add')}
                      className="grid size-7 shrink-0 place-items-center rounded-full border-0 bg-control-surface p-0 text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out hover:bg-control-surface-hover hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--bc-focus)]"
                    >
                      <Plus className="size-4" aria-hidden="true" />
                    </button>
                  }
                >
                  <DropdownItem disabled>
                    <span className="inline-flex items-center gap-2">
                      <ImagePlus className="size-3.5" aria-hidden="true" />
                      {t('creation.home.menu.upload')}
                    </span>
                  </DropdownItem>
                  <DropdownItem disabled>
                    <span className="inline-flex items-center gap-2">
                      <FolderOpen className="size-3.5" aria-hidden="true" />
                      {t('creation.home.menu.assets')}
                    </span>
                  </DropdownItem>
                </Dropdown>

                <Select
                  value={entry.modelId}
                  options={entry.models.map((model) => ({ value: model.id, label: model.label }))}
                  disabled={entry.models.length === 0}
                  placeholder={
                    entry.models.length === 0
                      ? t('creation.home.modelUnavailable')
                      : t('creation.home.modelPlaceholder')
                  }
                  onValueChange={entry.setModelId}
                  aria-label={t('creation.home.model')}
                  className="h-7! w-auto! min-w-0! max-w-56! gap-1! rounded-full! border-0! bg-transparent! px-2! text-caption! font-medium! shadow-none! hover:bg-control-surface-hover! [&>svg]:size-3.5!"
                />

                <Select
                  value={entry.reasoningLevel}
                  options={entry.reasoningOptions.map((option) => ({
                    value: option.value,
                    label: t(option.labelKey),
                  }))}
                  disabled={entry.models.length === 0}
                  onValueChange={entry.setReasoningLevel}
                  aria-label={t('creation.home.reasoning')}
                  className="h-7! w-auto! min-w-0! shrink-0! gap-1! whitespace-nowrap rounded-full! border-0! bg-control-surface! px-2.5! text-label! text-muted! shadow-none! hover:bg-control-surface-hover! hover:text-fg! [&>svg]:size-3!"
                />
              </div>

              <div className="flex shrink-0 items-center justify-end gap-2">
                <Button
                  variant="default"
                  size="icon-sm"
                  disabled={!entry.canSend}
                  aria-label={t('creation.home.send')}
                  title={t('creation.home.send')}
                  className="size-8 shrink-0 rounded-full"
                  onClick={() => {
                    void entry.submit()
                  }}
                >
                  <ArrowUp className="size-4" aria-hidden="true" />
                </Button>
              </div>
            </PromptInputActions>
          </PromptInput>
        </InputBezel>
      </SpotlightSurface>
    </section>
  )
}
