import { useCallback, useEffect, useRef, useState } from 'react'
import type { AnnouncementsFeedPort } from '../model/ports'
import type { AnnouncementItem } from '../model/types'

export interface AnnouncementFeedState {
  status: 'idle' | 'loading' | 'ready' | 'guest' | 'unavailable'
  items: AnnouncementItem[]
  unreadCount: number
}

export interface AnnouncementFeedController extends AnnouncementFeedState {
  marking: boolean
  markReadFailed: boolean
  /** 调端口标记已读；仅服务端确认后更新本地已读状态并重算未读数。 */
  markRead: (announcementIds: string[]) => Promise<boolean>
}

const NO_ITEMS: AnnouncementItem[] = []
const IDLE_STATE: AnnouncementFeedState = { status: 'idle', items: NO_ITEMS, unreadCount: 0 }

/**
 * 登录用户公告 feed 投影。
 *
 * - `enabled=false`（游客 / 会话未定时）绝不调用端口，不制造受保护请求；
 * - 端口返回 `unauthenticated`（401）时安静落到 `guest`，由视图隐藏入口；
 * - 其它失败落到 `unavailable`，由视图给温和空态；
 * - 标记已读只在服务端回执成功后才把对应条目改为已读并重算未读数，失败不伪造已读。
 */
export function useAnnouncementFeed(
  port: AnnouncementsFeedPort | undefined,
  enabled: boolean,
): AnnouncementFeedController {
  const [state, setState] = useState<AnnouncementFeedState>(IDLE_STATE)
  const [marking, setMarking] = useState(false)
  const [markReadFailed, setMarkReadFailed] = useState(false)
  const pendingIdsRef = useRef<Set<string>>(new Set())

  useEffect(() => {
    if (!enabled || !port) {
      setMarkReadFailed(false)
      setState((current) => (current.status === 'idle' ? current : IDLE_STATE))
      return
    }
    const controller = new AbortController()
    let alive = true
    setMarkReadFailed(false)
    setState({ status: 'loading', items: NO_ITEMS, unreadCount: 0 })
    port
      .loadFeed(controller.signal)
      .then((result) => {
        if (!alive) return
        if (result.status === 'ok') {
          setState({
            status: 'ready',
            items: result.feed.items,
            unreadCount: result.feed.unreadCount,
          })
          return
        }
        setState({
          status: result.status === 'unauthenticated' ? 'guest' : 'unavailable',
          items: NO_ITEMS,
          unreadCount: 0,
        })
      })
      .catch(() => {
        if (alive) setState({ status: 'unavailable', items: NO_ITEMS, unreadCount: 0 })
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [port, enabled])

  const markRead = useCallback(
    async (announcementIds: string[]): Promise<boolean> => {
      if (!port) return false
      const ids = announcementIds.filter((id) => !pendingIdsRef.current.has(id))
      if (ids.length === 0) return false
      for (const id of ids) pendingIdsRef.current.add(id)
      setMarking(true)
      setMarkReadFailed(false)
      try {
        const result = await port.markRead(ids)
        if (result.status === 'marked') {
          const marked = new Set(ids)
          setState((current) => {
            if (current.status !== 'ready') return current
            const items = current.items.map((item) =>
              marked.has(item.id) && item.readAt === null
                ? { ...item, readAt: new Date().toISOString() }
                : item,
            )
            return {
              ...current,
              items,
              unreadCount: items.filter((item) => item.readAt === null).length,
            }
          })
          return true
        }
        if (result.status === 'unauthenticated') {
          setState({ status: 'guest', items: NO_ITEMS, unreadCount: 0 })
          return false
        }
        setMarkReadFailed(true)
        return false
      } catch {
        setMarkReadFailed(true)
        return false
      } finally {
        for (const id of ids) pendingIdsRef.current.delete(id)
        if (pendingIdsRef.current.size === 0) setMarking(false)
      }
    },
    [port],
  )

  return { ...state, marking, markReadFailed, markRead }
}
