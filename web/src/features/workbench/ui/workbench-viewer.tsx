import * as Dialog from '@radix-ui/react-dialog'
import { Clapperboard, Download, Star, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type {
  WorkbenchActionOutcome,
  WorkbenchReferenceOutcome,
} from '../model/ports'
import type { WorkbenchOutput } from '../model/types'

interface WorkbenchViewerProps {
  output: WorkbenchOutput | null
  outputAvailable: boolean
  referenceAvailable: boolean
  navigationAvailable: boolean
  onClose: () => void
  onDownload: (output: WorkbenchOutput) => Promise<WorkbenchActionOutcome>
  onUseAsReference: (output: WorkbenchOutput) => Promise<WorkbenchReferenceOutcome>
  onMakeVideo: (output: WorkbenchOutput) => Promise<WorkbenchActionOutcome>
}

/** 作品查看器：大图 / 播放占位 + 下载 / 用作参考 / 做成视频；各产物轴未接入时对应按钮 disabled。 */
export function WorkbenchViewer({
  output,
  outputAvailable,
  referenceAvailable,
  navigationAvailable,
  onClose,
  onDownload,
  onUseAsReference,
  onMakeVideo,
}: WorkbenchViewerProps) {
  const t = useT()

  const run = (action: (output: WorkbenchOutput) => Promise<unknown>) => {
    if (output) void action(output)
  }

  return (
    <Dialog.Root open={output !== null} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <header className="flex items-center justify-between gap-3 px-4 pt-3">
            <Dialog.Title className="text-heading font-semibold text-fg">
              {t('workbench.viewer.title')}
            </Dialog.Title>
            <Dialog.Close asChild>
              <button
                type="button"
                aria-label={t('workbench.common.close')}
                onClick={onClose}
                className="inline-flex h-control-sm w-control-sm items-center justify-center rounded-md text-faint hover:bg-line-subtle hover:text-fg"
              >
                <X />
              </button>
            </Dialog.Close>
          </header>

          <div className="flex aspect-video items-center justify-center rounded-lg bg-sunken px-4">
            {output?.thumbnailUrl ? (
              // 真实产物 URL 由端口解析；未接入前不渲染 <img>，避免悬空引用。
              <span className="text-body text-fg">{output.resourceId}</span>
            ) : (
              <span className="text-body text-faint">{t('workbench.viewer.title')}</span>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t border-line px-5 pb-5 pt-4">
            <Button
              variant="outline"
              size="sm"
              disabled={!outputAvailable}
              onClick={() => run(onDownload)}
            >
              <Download />
              {t('workbench.viewer.download')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!referenceAvailable}
              onClick={() => run(onUseAsReference)}
            >
              <Star />
              {t('workbench.viewer.useAsReference')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!navigationAvailable}
              onClick={() => run(onMakeVideo)}
            >
              <Clapperboard />
              {t('workbench.viewer.makeVideo')}
            </Button>
            {!outputAvailable && !referenceAvailable && !navigationAvailable ? (
              <span className="text-caption text-faint">{t('workbench.viewer.actionGap')}</span>
            ) : null}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
