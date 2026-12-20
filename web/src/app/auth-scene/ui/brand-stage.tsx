import { Bot, Clapperboard, Frame, Play, ShoppingBag } from 'lucide-react'
import { useT } from '@/i18n/react'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import { cn } from '@/shared/ui/cn'
import { usePublicAppearance } from '../../providers/public-settings-provider'

export type BrandStageVariant = 'scene' | 'dialog'

export interface BrandStageProps {
  variant: BrandStageVariant
  /** 品牌影片地址；缺省回退海报，再缺省回退纯色块。 */
  videoSrc?: string
  posterSrc?: string
  /** 品牌主标题；缺省回退外观投影，再回退 i18n 默认文案。 */
  title?: string
  /** 品牌描述；缺省回退外观投影，再回退 i18n 默认文案。 */
  description?: string
}

/**
 * 左侧品牌舞台：页面双栏与登录弹窗共用。
 * 影片三级回退（视频 → 海报 → 纯色块）；不自动播放，手动播放按钮在无视频时 disabled；
 * reduced-motion 下不启任何动画（CSS 全局降级，组件不判断媒体查询）。
 * 品牌名 / 标题 / 描述 / 媒体取自公开外观投影；未配置时回退安全默认文案，不伪造素材。
 */
export function BrandStage({ variant, videoSrc, posterSrc, title, description }: BrandStageProps) {
  const t = useT()
  const appearance = usePublicAppearance()
  const mediaVideo = videoSrc ?? appearance.loginVideo
  const mediaPoster = posterSrc ?? appearance.loginPoster
  const heading = title?.trim() || appearance.loginTitle || t('auth.brand.title')
  const copy = description?.trim() || appearance.loginDescription || t('auth.brand.description')
  const hasVideo = Boolean(mediaVideo)
  const autoplay = appearance.loginAutoplay === true

  return (
    <section
      data-brand-stage={variant}
      className={cn(
        'relative flex h-full flex-col justify-between gap-8 overflow-hidden border-b border-line-subtle bg-surface p-6 md:border-b-0 md:border-r lg:p-10',
        variant === 'dialog' && 'gap-7',
      )}
    >
      {hasVideo ? (
        <div className="relative flex aspect-video items-center justify-center overflow-hidden rounded-lg border border-line bg-sunken">
          <MediaVideo
            src={mediaVideo}
            poster={mediaPoster}
            autoPlay={autoplay}
            className="h-full w-full object-cover"
          />
          <button
            type="button"
            aria-label={t('auth.brand.play')}
            className="absolute inline-flex size-11 items-center justify-center rounded-full bg-accent text-accent-fg shadow-sm transition-colors duration-[var(--motion-dur-fast)] hover:bg-accent-hover"
          >
            <Play className="size-5" />
          </button>
        </div>
      ) : mediaPoster ? (
        <div className="relative aspect-video overflow-hidden rounded-lg border border-line bg-sunken">
          <MediaImage
            priority={variant === 'scene' ? 'hero' : 'lazy'}
            src={mediaPoster}
            alt={t('auth.brand.posterAlt')}
            className="h-full w-full object-cover"
          />
        </div>
      ) : (
        <div
          aria-hidden="true"
          className={cn(
            'bc-dot-matrix-stage relative flex items-center justify-center rounded-xl border border-line',
            variant === 'scene' ? 'min-h-80 flex-1' : 'min-h-56 w-full',
          )}
        >
          <div className="bc-dot-matrix-grid" />
          <div className="bc-dot-matrix-pulse" />
          <div className="bc-dot-matrix-mask" />
          <span className="relative z-10 inline-flex size-12 items-center justify-center rounded-lg border border-line bg-raised/90 text-fg shadow-sm backdrop-blur-sm">
            <span className="studio-navigation-logo-glyph size-6" />
          </span>
        </div>
      )}

      <div className="min-w-0">
        <h1 className="text-title font-semibold leading-[var(--lh-heading)] tracking-[var(--ls-title)] text-fg">
          {heading}
        </h1>
        <p className="mt-2.5 text-body leading-[var(--lh-body)] text-muted">{copy}</p>

        {variant === 'dialog' ? (
          <ul className="mt-6 grid grid-cols-2 gap-x-5 gap-y-3">
            <li className="flex items-center gap-2 whitespace-nowrap text-ui text-fg">
              <Clapperboard className="size-4 shrink-0 text-muted" />
              <span>{t('auth.brand.capability.drama')}</span>
            </li>
            <li className="flex items-center gap-2 whitespace-nowrap text-ui text-fg">
              <ShoppingBag className="size-4 shrink-0 text-muted" />
              <span>{t('auth.brand.capability.ecommerce')}</span>
            </li>
            <li className="flex items-center gap-2 whitespace-nowrap text-ui text-fg">
              <Frame className="size-4 shrink-0 text-muted" />
              <span>{t('auth.brand.capability.canvas')}</span>
            </li>
            <li className="flex items-center gap-2 whitespace-nowrap text-ui text-fg">
              <Bot className="size-4 shrink-0 text-muted" />
              <span>{t('auth.brand.capability.agent')}</span>
            </li>
          </ul>
        ) : null}
      </div>
    </section>
  )
}
