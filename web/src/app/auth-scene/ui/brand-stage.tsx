import { Bot, Clapperboard, Frame, Play, ShoppingBag } from 'lucide-react'
import { useT } from '@/i18n/react'
import { MediaImage } from '@/shared/ui/media-image'
import { MediaVideo } from '@/shared/ui/media-video'
import { cn } from '@/shared/ui/cn'
import { usePublicAppearance } from '../../providers/public-settings-provider'
import { AsciiBrandStage } from './ascii-brand-stage'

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
 * 媒体四级回退（视频 → 海报 → 轮换 ASCII 点阵动画 → 静态点阵占位）；视频手动播放按钮在无视频时不渲染；
 * ASCII 点阵动画遵守 reduced-motion（退回静态点阵）； 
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
  const asciiFallback = !hasVideo && !mediaPoster
  const autoplay = appearance.loginAutoplay === true

  return (
    <section
      data-brand-stage={variant}
      className={cn(
        'relative flex h-full flex-col justify-between gap-8 overflow-hidden border-b border-line-subtle bg-surface p-6 md:border-b-0 md:border-r lg:p-10',
        variant === 'dialog' && 'gap-7',
        asciiFallback && 'min-h-[30rem]',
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
        <AsciiBrandStage />
      )}

      <div className={cn('min-w-0', asciiFallback && 'relative z-10 mt-auto')}>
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
