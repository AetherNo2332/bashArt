import { Mic, Paperclip, SendHorizonal } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { ComposerState } from '../../hooks/use-composer'
import type { CreationSessionApi } from '../../hooks/use-creation-session'
import type { CreationPorts } from '../../model/ports'
import { rotateSuggestions } from '../../model/catalog'
import { canSubmitDraft } from '../../model/session'
import type { CreationMode } from '../../model/types'

const MODE_OPTIONS: { value: CreationMode; labelKey: Parameters<ReturnType<typeof useT>>[0] }[] = [
  { value: 'image', labelKey: 'creation.mode.image' },
  { value: 'video', labelKey: 'creation.mode.video' },
  { value: 'text', labelKey: 'creation.mode.text' },
  { value: 'agent', labelKey: 'creation.mode.agent' },
]

/**
 * 着陆主输入区：提示词输入 + 模式 / 模型选择 + 素材 / 语音入口 + 快捷提示词胶囊。
 * 视图只收 hooks 投影与端口结果；提交与取数规则不在本文件。
 */
export function LandingHero({
  ports,
  session,
  composer,
}: {
  ports: CreationPorts
  session: CreationSessionApi
  composer: ComposerState
}) {
  const t = useT()

  const suggestionKeys = [
    'creation.suggestion.1',
    'creation.suggestion.2',
    'creation.suggestion.3',
    'creation.suggestion.4',
  ] as const
  const todayKey = new Date().toISOString().slice(0, 10)
  const suggestions = rotateSuggestions(
    suggestionKeys.map((key) => t(key)),
    todayKey,
    4,
  )

  return (
    <section className="mx-auto flex w-full max-w-[720px] flex-col items-center gap-5 px-4 pt-16 pb-8 sm:pt-24">
      <div className="flex flex-col items-center gap-2 text-center">
        <h1 className="text-title text-fg">{t('creation.home.greeting')}</h1>
        <p className="text-ui text-muted">{t('creation.home.subtitle')}</p>
      </div>

      <div className="flex w-full flex-col gap-3 rounded-2xl border border-line bg-raised p-3 shadow-md">
        <Textarea
          value={session.draft}
          onChange={(event) => session.setDraft(event.target.value)}
          placeholder={t('creation.home.inputPlaceholder')}
          rows={3}
          aria-label={t('creation.home.inputPlaceholder')}
          className="text-body"
        />
        <div className="flex flex-wrap items-center gap-2">
          <Select
            className="w-auto"
            value={composer.mode}
            onValueChange={(value) => composer.setMode(value as CreationMode)}
            options={MODE_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
            aria-label={t('creation.composer.mode')}
          />
          <Select
            className="w-auto"
            disabled
            placeholder={t('creation.model.placeholder')}
            options={[]}
            aria-label={t('creation.model.placeholder')}
          />
          <div className="flex-1" />
          <Button variant="ghost" size="icon-sm" disabled title={t('creation.action.attachments')}>
            <Paperclip />
          </Button>
          <Button variant="ghost" size="icon-sm" disabled title={t('creation.action.voice')}>
            <Mic />
          </Button>
          <Button
            variant="default"
            size="md"
            disabled={!canSubmitDraft(session.draft) || !ports.available}
            onClick={() => {
              void session.submit()
            }}
          >
            <SendHorizonal />
            {t('creation.action.send')}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-center gap-2.5">
        {suggestions.map((suggestion) => (
          <button
            key={suggestion}
            type="button"
            className="inline-flex h-10 items-center rounded-full border border-line bg-control-surface px-3.5 text-body font-medium text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-line-subtle hover:text-fg"
            onClick={() => session.setDraft(suggestion)}
          >
            {suggestion}
          </button>
        ))}
      </div>

      {!ports.available ? (
        <p className="max-w-md text-center text-caption leading-[var(--lh-body)] text-faint">
          {t('creation.generation.unavailableHint')}
        </p>
      ) : null}
    </section>
  )
}
