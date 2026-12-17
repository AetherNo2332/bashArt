import { Mic, Paperclip, SendHorizonal, SlidersHorizontal } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { Textarea } from '@/shared/ui/textarea'
import type { ComposerState } from '../../hooks/use-composer'
import type { CreationSessionApi } from '../../hooks/use-creation-session'
import type { CreationPorts } from '../../model/ports'
import { canSubmitDraft } from '../../model/session'

const MODE_OPTIONS: { value: ComposerState['mode']; labelKey: 'creation.mode.image' | 'creation.mode.video' | 'creation.mode.text' | 'creation.mode.agent' }[] = [
  { value: 'image', labelKey: 'creation.mode.image' },
  { value: 'video', labelKey: 'creation.mode.video' },
  { value: 'text', labelKey: 'creation.mode.text' },
  { value: 'agent', labelKey: 'creation.mode.agent' },
]

/**
 * 会话底部 composer：模式页签 + 参考轨道 + 设置入口 + 报价占位 + 发送。
 * 生成设置 / 参考上传 / 报价（B-03/B-05）未接入前控件禁用，只保留外壳。
 */
export function ThreadComposer({
  ports,
  composer,
  session,
}: {
  ports: CreationPorts
  composer: ComposerState
  session: CreationSessionApi
}) {
  const t = useT()

  return (
    <div className="flex flex-col gap-3 border-t border-line-subtle px-4 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          value={composer.mode}
          onValueChange={composer.setMode}
          options={MODE_OPTIONS.map((option) => ({
            value: option.value,
            label: t(option.labelKey),
          }))}
          aria-label={t('creation.composer.mode')}
        />
        <div className="flex-1" />
        <Button variant="ghost" size="icon-sm" disabled title={t('creation.action.attachments')}>
          <Paperclip />
        </Button>
        <Button variant="ghost" size="icon-sm" disabled title={t('creation.action.voice')}>
          <Mic />
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-label text-faint">{t('creation.composer.references')}:</span>
        {composer.references.length === 0 ? (
          <span className="text-caption text-faint">{t('creation.composer.referencesEmpty')}</span>
        ) : (
          composer.references.map((reference) => <Tag key={reference.id}>{reference.label}</Tag>)
        )}
      </div>

      <Textarea
        value={session.draft}
        onChange={(event) => session.setDraft(event.target.value)}
        placeholder={t('creation.home.inputPlaceholder')}
        rows={2}
        aria-label={t('creation.home.inputPlaceholder')}
        className="text-body"
      />

      <div className="flex items-center gap-2">
        <Button variant="ghost" size="sm" disabled title={t('creation.composer.settings')}>
          <SlidersHorizontal />
          {t('creation.composer.settings')}
        </Button>
        <div className="flex-1" />
        {composer.quote.available && composer.quote.credits !== null ? (
          <span className="text-caption text-muted">{composer.quote.note}</span>
        ) : (
          <span className="text-caption text-faint">{t('creation.composer.quoteUnavailable')}</span>
        )}
        <Button
          variant="default"
          size="md"
          disabled={!canSubmitDraft(session.draft) || !ports.available}
          onClick={() => {
            void session.submit()
          }}
        >
          <SendHorizonal />
          {t('creation.composer.send')}
        </Button>
      </div>
    </div>
  )
}
