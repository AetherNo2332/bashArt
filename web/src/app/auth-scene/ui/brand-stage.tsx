import { Bot, Clapperboard, Frame, Play, ShoppingBag } from 'lucide-react'
import { useT } from '@/i18n/react'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import { cn } from '@/shared/ui/cn'

export type BrandStageVariant = 'scene' | 'dialog'

export interface BrandStageProps {
  variant: BrandStageVariant
  /** 品牌影片地址；缺省回退海报，再缺省回退纯色块。 */
  videoSrc?: string
  posterSrc?: string
}

/**
 * 左侧品牌舞台：页面双栏与登录弹窗共用。
 * 影片三级回退（视频 → 海报 → 纯色块）；不自动播放，手动播放按钮在无视频时 disabled；
 * reduced-motion 下不启任何动画（CSS 全局降级，组件不判断媒体查询）。
 */
export function BrandStage({ variant, videoSrc, posterSrc }: BrandStageProps) {
  const t = useT()
  const hasVideo = Boolean(videoSrc)

  return (
    <section
      data-brand-stage={variant}
      className={cn(
        'relative flex flex-col justify-between gap-8 overflow-hidden bg-surface p-6 lg:p-10',
        variant === 'dialog' && 'justify-center gap-6',
      )}
    >
      <div className="relative flex min-h-40 items-center justify-center rounded-lg border border-line bg-sunken">
        {hasVideo ? (
          <MediaVideo src={videoSrc} poster={posterSrc} className="h-full w-full object-cover" />
        ) : posterSrc ? (
          <MediaImage
            priority={variant === 'scene' ? 'hero' : 'lazy'}
            src={posterSrc}
            alt={t('auth.brand.posterAlt')}
            className="h-full w-full object-cover"
          />
        ) : null}
        <button
          type="button"
          disabled={!hasVideo}
          aria-label={t('auth.brand.play')}
          className="inline-flex size-11 items-center justify-center rounded-full bg-accent text-accent-fg shadow-sm transition-colors duration-[var(--motion-dur-fast)] hover:bg-accent-hover disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:active:bg-control-surface-disabled"
        >
          <Play className="size-5" />
        </button>
      </div>

      <div className="min-w-0">
        <h1 className="text-title font-semibold leading-[var(--lh-heading)] tracking-[var(--ls-title)] text-fg">
          {t('auth.brand.title')}
        </h1>
        <p className="mt-2 text-body leading-[var(--lh-body)] text-muted">{t('auth.brand.description')}</p>

        {variant === 'dialog' ? (
          <ul className="mt-5 grid grid-cols-2 gap-3">
            <li className="flex items-center gap-2 text-ui text-fg">
              <Clapperboard className="size-4 text-muted" />
              {t('auth.brand.capability.drama')}
            </li>
            <li className="flex items-center gap-2 text-ui text-fg">
              <ShoppingBag className="size-4 text-muted" />
              {t('auth.brand.capability.ecommerce')}
            </li>
            <li className="flex items-center gap-2 text-ui text-fg">
              <Frame className="size-4 text-muted" />
              {t('auth.brand.capability.canvas')}
            </li>
            <li className="flex items-center gap-2 text-ui text-fg">
              <Bot className="size-4 text-muted" />
              {t('auth.brand.capability.agent')}
            </li>
          </ul>
        ) : null}
      </div>
    </section>
  )
}
