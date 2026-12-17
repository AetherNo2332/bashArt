import type { ImgHTMLAttributes } from 'react'

/**
 * 图片媒体原语：图片加载属性（loading / decoding / fetchPriority）的唯一入口（设计 §9.1）。
 *
 * 纯呈现组件：不发请求、不拼 URL、不探测尺寸；srcSet / sizes / 格式协商由资产能力包给出后透传。
 * feature / app 里禁止裸写 loading / fetchPriority 分派，统一走本原语。
 */

export type MediaImagePriority = 'hero' | 'eager' | 'lazy'

export interface MediaImageProps
  extends Omit<ImgHTMLAttributes<HTMLImageElement>, 'loading' | 'decoding' | 'fetchPriority'> {
  /** 首屏最大图（hero / LCP 候选）才允许 high；其余位置不设高优先级。 */
  priority?: MediaImagePriority
}

export function MediaImage({ priority = 'lazy', ...rest }: MediaImageProps) {
  return (
    <img
      decoding="async"
      loading={priority === 'lazy' ? 'lazy' : 'eager'}
      fetchPriority={priority === 'hero' ? 'high' : undefined}
      {...rest}
    />
  )
}
