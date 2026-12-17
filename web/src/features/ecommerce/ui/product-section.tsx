import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import { Textarea } from '@/shared/ui/textarea'
import { ComposerBlock } from './composer-block'
import type { DraftIssue } from '../model/rules'
import type { EcommercePhraseOption } from '../model/types'

const PHRASE_GROUP_KEYS: Record<string, MessageKey> = {
  background: 'ecommerce.product.phraseGroup.background',
  light: 'ecommerce.product.phraseGroup.light',
  composition: 'ecommerce.product.phraseGroup.composition',
  style: 'ecommerce.product.phraseGroup.style',
  narrative: 'ecommerce.product.phraseGroup.narrative',
}

function phraseGroups(phrases: EcommercePhraseOption[]): Array<{ group: string; items: EcommercePhraseOption[] }> {
  const groups = new Map<string, EcommercePhraseOption[]>()
  for (const phrase of phrases) {
    const list = groups.get(phrase.group) ?? []
    list.push(phrase)
    groups.set(phrase.group, list)
  }
  return [...groups.entries()].map(([group, items]) => ({ group, items }))
}

/** 商品名 + 快捷短语 + 自由 prompt；校验提示走机器码，文案归 messages。 */
export function ProductSection(props: {
  productName: string
  phrases: string[]
  prompt: string
  phraseOptions: EcommercePhraseOption[]
  issues: DraftIssue[]
  onProductName: (name: string) => void
  onTogglePhrase: (phrase: string) => void
  onPrompt: (text: string) => void
}) {
  const t = useT()
  const { productName, phrases, prompt, phraseOptions, issues, onProductName, onTogglePhrase, onPrompt } = props

  const nameError = issues.includes('productNameEmpty')
    ? t('ecommerce.product.nameError.empty')
    : issues.includes('productNameTooLong')
      ? t('ecommerce.product.nameError.tooLong')
      : null

  return (
    <ComposerBlock title={t('ecommerce.product.nameLabel')}>
      <div className="flex flex-col gap-3">
        <div className="flex flex-col gap-1">
          <Input
            value={productName}
            placeholder={t('ecommerce.product.namePlaceholder')}
            onChange={(event) => onProductName(event.target.value)}
          />
          {nameError ? <span className="text-caption text-danger">{nameError}</span> : null}
        </div>

        <div className="flex flex-col gap-2">
          <span className="text-caption text-muted">{t('ecommerce.product.phrasesLabel')}</span>
          {phraseOptions.length > 0 ? (
            phraseGroups(phraseOptions).map((group) => (
              <div key={group.group} className="flex flex-col gap-1.5">
                <span className="text-label text-muted">
                  {PHRASE_GROUP_KEYS[group.group] ? t(PHRASE_GROUP_KEYS[group.group]!) : group.group}
                </span>
                <div className="flex flex-wrap gap-1.5">
                  {group.items.map((phrase) => {
                    const active = phrases.includes(phrase.id)
                    return (
                      <button
                        key={phrase.id}
                        type="button"
                        aria-pressed={active}
                        onClick={() => onTogglePhrase(phrase.id)}
                        className={cn(
                          'inline-flex h-7 items-center gap-1 rounded-full border px-3 text-caption transition-colors duration-[var(--motion-dur-fast)]',
                          active
                            ? 'border-tag-border bg-control-selected-bg text-control-selected-fg'
                            : 'border-tag-border bg-tag-bg text-tag-fg hover:bg-line-subtle',
                        )}
                      >
                        {phrase.label}
                      </button>
                    )
                  })}
                </div>
              </div>
            ))
          ) : (
            <span className="text-caption text-muted">{t('ecommerce.gap.catalog')}</span>
          )}
        </div>

        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('ecommerce.product.promptLabel')}</span>
          <Textarea
            className="min-h-[var(--composer-editor-min-h)]"
            value={prompt}
            placeholder={t('ecommerce.product.promptPlaceholder')}
            onChange={(event) => onPrompt(event.target.value)}
          />
        </div>
      </div>
    </ComposerBlock>
  )
}
