import { ArrowRight, Clock3, Frame, Layers3, RefreshCw } from 'lucide-react'
import { m, useReducedMotion } from 'motion/react'
import { formatDateTime } from '@/i18n'
import { useT } from '@/i18n/react'
import { motionTokens } from '@/shared/ui/motion-tokens'
import { TextureButton } from '@/shared/ui/texture-button'
import { TextureCard } from '@/shared/ui/texture-card'
import type { CanvasLibraryPorts, CanvasSummary } from '@/features/canvas'
import { useRecentCanvases } from '../../hooks/use-recent-canvases'

const SKELETON_CARDS = [0, 1, 2, 3, 4, 5] as const
const CARD_GRID = 'grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-3'
const STATE_BOX =
  'flex flex-col items-center gap-2 rounded-2xl border border-dashed border-line-subtle bg-sunken/60 px-6 py-12 text-center'

/**
 * 首页最近访问画布区：只消费 CanvasLibraryPorts.read.list 的 CanvasSummary。
 * 加载用同尺寸骨架，未接线 / 失败 / 空态都给可理解说明，不写假标题、节点数或时间。
 */
export function RecentCanvases({
  ports,
  onOpenCanvas,
  onBrowseCanvases,
}: {
  ports?: CanvasLibraryPorts
  onOpenCanvas?: (canvasId: string) => void
  onBrowseCanvases?: () => void
}) {
  const t = useT()
  const { canvases, loading, error, available, reload } = useRecentCanvases(ports)

  return (
    <section
      data-recent-canvases
      className="mx-auto mt-14 flex w-full max-w-[1264px] flex-col gap-5 px-6 pb-16 sm:mt-20"
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="text-heading font-semibold tracking-tight text-fg sm:text-title">
          {t('creation.recentCanvases.title')}
        </h2>
        <TextureButton
          variant="minimal"
          size="sm"
          className="h-8 w-auto text-muted hover:text-fg"
          innerClassName="gap-1.5 px-3 text-caption font-normal"
          disabled={!onBrowseCanvases}
          onClick={() => onBrowseCanvases?.()}
        >
          {t('creation.recentCanvases.browseAll')}
          <ArrowRight aria-hidden className="size-3.5" />
        </TextureButton>
      </div>

      {!available ? (
        <div data-recent-canvases-unavailable className={STATE_BOX}>
          <Frame aria-hidden className="size-8 text-faint" />
          <p className="text-ui font-medium text-fg">{t('creation.recentCanvases.unavailable')}</p>
          <p className="max-w-md text-caption leading-[var(--lh-body)] text-muted">
            {t('creation.recentCanvases.unavailableHint')}
          </p>
        </div>
      ) : loading && canvases.length === 0 ? (
        <div role="status" aria-busy="true" aria-live="polite" data-recent-canvases-loading className={CARD_GRID}>
          <span className="sr-only">{t('creation.recentCanvases.loading')}</span>
          {SKELETON_CARDS.map((index) => (
            <div
              key={index}
              aria-hidden
              className="flex flex-col gap-3 rounded-lg border border-line bg-surface p-4"
            >
              <div className="aspect-video animate-pulse rounded-md bg-sunken motion-reduce:animate-none" />
              <div className="h-4 w-2/3 animate-pulse rounded bg-sunken motion-reduce:animate-none" />
              <div className="h-3 w-1/3 animate-pulse rounded bg-sunken motion-reduce:animate-none" />
            </div>
          ))}
        </div>
      ) : error ? (
        <div role="alert" data-recent-canvases-error className={STATE_BOX}>
          <Frame aria-hidden className="size-8 text-faint" />
          <p className="text-ui font-medium text-fg">{t('creation.recentCanvases.errorTitle')}</p>
          <p className="max-w-md text-caption leading-[var(--lh-body)] text-muted">
            {t('creation.recentCanvases.errorHint')}
          </p>
          <TextureButton
            variant="secondary"
            size="sm"
            innerClassName="gap-1.5 px-3 text-caption font-normal"
            onClick={reload}
          >
            <RefreshCw aria-hidden className="size-3.5" />
            {t('creation.recentCanvases.retry')}
          </TextureButton>
        </div>
      ) : canvases.length === 0 ? (
        <div data-recent-canvases-empty className={STATE_BOX}>
          <Frame aria-hidden className="size-8 text-faint" />
          <p className="text-ui font-medium text-fg">{t('creation.recentCanvases.empty')}</p>
          <p className="max-w-md text-caption leading-[var(--lh-body)] text-muted">
            {t('creation.recentCanvases.emptyHint')}
          </p>
          {onBrowseCanvases ? (
            <TextureButton
              variant="secondary"
              size="sm"
              innerClassName="gap-1.5 px-3 text-caption font-normal"
              onClick={onBrowseCanvases}
            >
              {t('creation.recentCanvases.emptyAction')}
              <ArrowRight aria-hidden className="size-3.5" />
            </TextureButton>
          ) : null}
        </div>
      ) : (
        <CanvasCards canvases={canvases} onOpenCanvas={onOpenCanvas} />
      )}
    </section>
  )
}

function CanvasCards({
  canvases,
  onOpenCanvas,
}: {
  canvases: readonly CanvasSummary[]
  onOpenCanvas?: (canvasId: string) => void
}) {
  const t = useT()
  const reducedMotion = useReducedMotion()

  return (
    <ul className={CARD_GRID}>
      {canvases.map((canvas, index) => (
        <m.li
          key={canvas.id}
          initial={reducedMotion ? false : { opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{
            duration: reducedMotion ? 0 : motionTokens.duration.state,
            delay: reducedMotion ? 0 : index * 0.04,
            ease: motionTokens.easing.enter,
          }}
        >
          <TextureCard className="h-full">
            <button
              type="button"
              data-recent-canvas-card={canvas.id}
              aria-label={t('creation.recentCanvases.open', { title: canvas.title })}
              className="flex h-full w-full flex-col text-left"
              onClick={() => onOpenCanvas?.(canvas.id)}
            >
              <div className="relative flex aspect-video items-center justify-center rounded-[19px] bg-sunken">
                <Frame aria-hidden className="size-8 text-faint" />
                <span className="absolute left-2 top-2 inline-flex items-center gap-1 rounded-md border border-line-subtle bg-raised px-1.5 py-0.5 text-caption text-muted">
                  <Layers3 aria-hidden />
                  <span>{canvas.nodeCount}</span>
                  <span className="sr-only">{t('creation.recentCanvases.nodesAria')}</span>
                </span>
              </div>
              <div className="flex min-w-0 flex-col gap-1 px-4 pb-3 pt-3">
                <span title={canvas.title} className="truncate text-ui font-medium text-fg">
                  {canvas.title}
                </span>
                <time
                  dateTime={canvas.updatedAt}
                  className="inline-flex items-center gap-1 text-caption text-muted"
                >
                  <Clock3 aria-hidden />
                  <span>{t('creation.recentCanvases.updatedAt', { time: formatDateTime(new Date(canvas.updatedAt)) })}</span>
                </time>
              </div>
            </button>
          </TextureCard>
        </m.li>
      ))}
    </ul>
  )
}
