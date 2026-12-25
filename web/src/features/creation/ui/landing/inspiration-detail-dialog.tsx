import * as Dialog from '@radix-ui/react-dialog'
import { ArrowUpRight, Check, Copy, ExternalLink, Film, FileText, Image as ImageIcon, Star, Video, X } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { safeExternalUrl, type InspirationItem, type InspirationSource } from '../../model/inspirations'
import type { TemplateCategory } from '../../model/types'

const CATEGORY_META: Record<TemplateCategory, { labelKey: string; Icon: typeof Video; glow: string }> = {
  video: { labelKey: 'creation.gallery.category.video', Icon: Video, glow: 'var(--node-tone-video)' },
  image: { labelKey: 'creation.gallery.category.image', Icon: ImageIcon, glow: 'var(--node-tone-image)' },
  film: { labelKey: 'creation.gallery.category.film', Icon: Film, glow: 'var(--node-tone-script)' },
  text: { labelKey: 'creation.gallery.category.text', Icon: FileText, glow: 'var(--node-tone-text)' },
}

export interface InspirationDetailDialogProps {
  item: InspirationItem | null
  source?: InspirationSource
  favorited: boolean
  onClose: () => void
  onToggleFavorite: (id: string) => void
  onCopyPrompt: (prompt: string) => Promise<boolean>
  onUsePrompt: (prompt: string) => void
}

/**
 * 灵感详情弹窗：展示封面（如有）、来源署名、完整可复制提示词，并支持一键填入首页输入框。
 */
export function InspirationDetailDialog({
  item,
  source,
  favorited,
  onClose,
  onToggleFavorite,
  onCopyPrompt,
  onUsePrompt,
}: InspirationDetailDialogProps) {
  const t = useT()
  const [imgFailed, setImgFailed] = useState(false)
  const [copied, setCopied] = useState(false)

  const handleOpenChange = (open: boolean) => {
    if (!open) {
      setImgFailed(false)
      setCopied(false)
      onClose()
    }
  }

  const handleCopy = async () => {
    if (!item) return
    const ok = await onCopyPrompt(item.prompt)
    if (ok) setCopied(true)
  }

  const meta = item ? CATEGORY_META[item.category] : null
  const Icon = meta?.Icon ?? FileText
  const externalUrl = item ? safeExternalUrl(item.sourceUrl) : null
  const showCover = Boolean(item?.coverUrl && !imgFailed)

  return (
    <Dialog.Root open={item !== null} onOpenChange={handleOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="bc-dialog-overlay fixed inset-0 z-overlay bg-overlay backdrop-blur-sm" />
        <Dialog.Content className="bc-dialog-content fixed left-1/2 top-1/2 z-modal flex max-h-[calc(100dvh-2.5rem)] w-[min(640px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl border border-line bg-raised shadow-xl">
          {item && meta ? (
            <>
              <button
                type="button"
                aria-label={t('creation.inspiration.close')}
                onClick={() => handleOpenChange(false)}
                className="absolute right-3.5 top-3.5 z-10 inline-flex size-8 items-center justify-center rounded-full border border-line-subtle bg-glass text-muted backdrop-blur-sm transition-colors hover:bg-surface-hover hover:text-fg"
              >
                <X className="size-4" />
              </button>

              <div className="min-h-0 flex-1 overflow-y-auto">
                <div
                  className="relative aspect-[16/9] w-full overflow-hidden border-b border-line-subtle bg-surface"
                  style={
                    showCover
                      ? undefined
                      : {
                          backgroundImage: `radial-gradient(80% 90% at 25% 15%, color-mix(in oklch, ${meta.glow} 22%, transparent), transparent 70%)`,
                        }
                  }
                >
                  {showCover ? (
                    <img
                      src={item.coverUrl}
                      alt={item.title}
                      onError={() => setImgFailed(true)}
                      className="h-full w-full object-cover"
                    />
                  ) : (
                    <div className="flex h-full w-full flex-col items-center justify-center gap-2 p-6 text-center">
                      <Icon className="size-9 text-faint" aria-hidden="true" />
                      <p className="max-w-md text-caption text-muted">{item.summary}</p>
                    </div>
                  )}
                  <span className="absolute left-3.5 top-3.5 inline-flex items-center gap-1 rounded-full border border-line-subtle bg-glass px-2.5 py-1 text-label font-medium text-fg backdrop-blur-sm">
                    <Icon className="size-3" aria-hidden="true" />
                    {t(meta.labelKey as Parameters<typeof t>[0])}
                  </span>
                </div>

                <div className="flex flex-col gap-4 p-5 sm:p-6">
                  <div className="flex flex-col gap-1.5">
                    <Dialog.Title className="text-heading font-semibold leading-snug text-fg">
                      {item.title}
                    </Dialog.Title>
                    <Dialog.Description className="flex flex-wrap items-center gap-x-3 gap-y-1 text-caption text-muted">
                      <span>{t('creation.gallery.author')}: {item.author}</span>
                      {source ? (
                        <span className="rounded-sm border border-line-subtle bg-surface px-1.5 py-0.5 text-label text-faint">
                          {source.name} · {source.license}
                        </span>
                      ) : null}
                      {externalUrl ? (
                        <a
                          href={externalUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex items-center gap-1 text-muted underline underline-offset-2 transition-colors hover:text-fg"
                        >
                          {t('creation.inspiration.sourceLink')}
                          <ExternalLink className="size-3" aria-hidden="true" />
                        </a>
                      ) : null}
                    </Dialog.Description>
                  </div>

                  <div className="flex flex-col gap-1.5">
                    <p className="text-label font-medium tracking-[var(--ls-caps)] text-faint">
                      {t('creation.inspiration.promptLabel')}
                    </p>
                    <pre className="max-h-60 overflow-y-auto whitespace-pre-wrap break-words rounded-xl border border-line bg-surface p-3.5 font-mono text-caption leading-[var(--lh-body)] text-fg">
                      {item.prompt}
                    </pre>
                  </div>

                  {item.tags.length > 0 ? (
                    <div className="flex flex-wrap gap-1.5">
                      {item.tags.map((tag) => (
                        <span
                          key={tag}
                          className="rounded-md border border-line-subtle bg-surface px-2 py-0.5 text-label text-muted"
                        >
                          #{tag}
                        </span>
                      ))}
                    </div>
                  ) : null}
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line-subtle bg-surface px-5 py-3.5 sm:px-6">
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => onToggleFavorite(item.id)}
                    aria-pressed={favorited}
                  >
                    <Star className={cn('size-3.5', favorited && 'fill-current')} aria-hidden="true" />
                    {favorited ? t('creation.gallery.unfavorite') : t('creation.gallery.favorite')}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      void handleCopy()
                    }}
                  >
                    {copied ? (
                      <Check className="size-3.5" aria-hidden="true" />
                    ) : (
                      <Copy className="size-3.5" aria-hidden="true" />
                    )}
                    {copied ? t('creation.inspiration.copied') : t('creation.inspiration.copy')}
                  </Button>
                </div>

                <Button
                  type="button"
                  variant="default"
                  size="sm"
                  onClick={() => {
                    onUsePrompt(item.prompt)
                    handleOpenChange(false)
                  }}
                >
                  {t('creation.inspiration.usePrompt')}
                  <ArrowUpRight className="size-3.5" aria-hidden="true" />
                </Button>
              </div>
            </>
          ) : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
