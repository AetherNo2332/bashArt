import { useEffect, useState } from 'react'
import type { AnnouncementsBannerPort } from '../model/ports'
import type { AnnouncementBannerItem } from '../model/types'

export interface AnnouncementBannersState {
  status: 'idle' | 'loading' | 'ready' | 'unavailable'
  banners: AnnouncementBannerItem[]
}

const NO_BANNERS: AnnouncementBannerItem[] = []

/**
 * 公开横幅投影：端口就绪即读取一次；不可用 / 空列表都安静回落为空，不阻塞外壳。
 * 端口替换或卸载时中止在途请求，不把旧响应写回新端口。
 */
export function useAnnouncementBanners(port?: AnnouncementsBannerPort): AnnouncementBannersState {
  const [state, setState] = useState<AnnouncementBannersState>(() =>
    port ? { status: 'loading', banners: NO_BANNERS } : { status: 'idle', banners: NO_BANNERS },
  )

  useEffect(() => {
    if (!port) {
      setState((current) =>
        current.status === 'idle' ? current : { status: 'idle', banners: NO_BANNERS },
      )
      return
    }
    const controller = new AbortController()
    let alive = true
    setState({ status: 'loading', banners: NO_BANNERS })
    port
      .loadActiveBanners(controller.signal)
      .then((result) => {
        if (!alive) return
        setState(
          result.status === 'ok'
            ? { status: 'ready', banners: result.banners }
            : { status: 'unavailable', banners: NO_BANNERS },
        )
      })
      .catch(() => {
        if (alive) setState({ status: 'unavailable', banners: NO_BANNERS })
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [port])

  return state
}
