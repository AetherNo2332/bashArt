import * as Dialog from '@radix-ui/react-dialog'
import { Image as ImageIcon, Mic, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'

interface SegmentDialogProps {
  open: boolean
  onClose: () => void
  unavailable: boolean
}

/** 段详情弹窗：段提示词 / 参考图 / 音色 / 按段生成 / 采用画布视频 / 版本记录（占位）。 */
export function SegmentDialog({ open, onClose, unavailable }: SegmentDialogProps) {
  const t = useT()

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex max-h-[calc(100vh-2rem)] w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <header className="flex items-center justify-between gap-3 px-4 pt-3">
            <Dialog.Title className="text-heading font-semibold text-fg">
              {t('drama.studio.segment.title')}
            </Dialog.Title>
            <Dialog.Close asChild>
              <button
                type="button"
                aria-label={t('drama.common.close')}
                onClick={onClose}
                className="inline-flex h-control-sm w-control-sm items-center justify-center rounded-md text-faint hover:bg-line-subtle hover:text-fg"
              >
                <X />
              </button>
            </Dialog.Close>
          </header>

          <div className="flex min-h-0 flex-col gap-3 overflow-y-auto px-4 pb-3">
            <div className="flex flex-col gap-1">
              <p className="text-caption font-medium text-muted">{t('drama.studio.segment.prompt')}</p>
              <Textarea rows={4} disabled placeholder={t('drama.studio.segment.prompt')} />
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col items-center gap-2 rounded-md border border-dashed border-line-subtle bg-sunken px-3 py-6 text-center">
                <ImageIcon className="text-faint" />
                <p className="text-caption text-faint">{t('drama.studio.segment.referenceImage')}</p>
              </div>
              <div className="flex flex-col items-center gap-2 rounded-md border border-dashed border-line-subtle bg-sunken px-3 py-6 text-center">
                <Mic className="text-faint" />
                <p className="text-caption text-faint">{t('drama.studio.segment.voice')}</p>
              </div>
            </div>

            <div className="flex flex-col gap-1 rounded-md border border-line-subtle p-3">
              <p className="text-caption font-medium text-muted">{t('drama.studio.segment.takes')}</p>
              <p className="text-caption text-faint">{t('drama.studio.settings.empty')}</p>
            </div>
          </div>

          <footer className="flex items-center justify-end gap-2 px-4 pb-3">
            <Button variant="outline" size="sm" disabled={unavailable}>
              {t('drama.studio.segment.adoptCanvasVideo')}
            </Button>
            <Button variant="default" size="sm" disabled={unavailable}>
              {t('drama.studio.segment.generateVideo')}
            </Button>
          </footer>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
