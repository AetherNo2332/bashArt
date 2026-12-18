import type { VideoHTMLAttributes } from 'react'

/**
 * 视频媒体原语：视频加载属性的唯一入口（设计 §9.1）。
 *
 * 默认 preload="none" + muted + playsInline + loop：不自动播放、不预取视频流；
 * 类型层面移除 autoPlay 与 preload="auto"，禁止自动播放与首屏外视频预取。
 * 纯呈现组件：不发请求、不拼 URL；播放 / 暂停 / 离屏暂停归所属域 hook。
 */

export interface MediaVideoProps
  extends Omit<VideoHTMLAttributes<HTMLVideoElement>, 'preload' | 'autoPlay'> {
  /** 带控件的播放器可有意识地改为 metadata；仍不允许 auto。 */
  preload?: 'none' | 'metadata'
  loop?: boolean
}

export function MediaVideo({
  preload = 'none',
  loop = true,
  muted = true,
  playsInline = true,
  ...rest
}: MediaVideoProps) {
  return <video preload={preload} loop={loop} muted={muted} playsInline={playsInline} {...rest} />
}
