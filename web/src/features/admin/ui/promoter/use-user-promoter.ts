import { useEffect, useState } from 'react'
import type { AdminPorts } from '../../model/ports'
import type { AdminPromoterView, AffiliateSettingsView } from '../../model/types'

/**
 * 推广人联动取数：按 userId 经 `AdminPorts` 读取单用户推广人投影与返佣策略快照。
 *
 * - 两条轴来自端口，失败 / null 分别落 `failed` / `unavailable`，不造本地假数字；
 * - 非推广人（端口返回 null）与端口未接通统一按 unavailable 展示明确空态；
 * - 只做取数与状态收敛，返佣资格语义由 `PromoterHint` 依端口快照解释。
 */
export type UserPromoterStatus = 'loading' | 'ready' | 'unavailable' | 'failed'

export interface UserPromoterState {
  status: UserPromoterStatus
  promoter: AdminPromoterView | null
  settings: AffiliateSettingsView | null
}

const INITIAL: UserPromoterState = { status: 'loading', promoter: null, settings: null }

export function useUserPromoter(ports: AdminPorts, userId: string | null): UserPromoterState {
  const [state, setState] = useState<UserPromoterState>(INITIAL)

  useEffect(() => {
    if (userId === null) {
      setState({ status: 'unavailable', promoter: null, settings: null })
      return
    }
    let cancelled = false
    setState(INITIAL)
    Promise.all([ports.getAdminPromoter(userId), ports.getAffiliateSettings()])
      .then(([promoter, settings]) => {
        if (cancelled) return
        setState({
          status: promoter === null || settings === null ? 'unavailable' : 'ready',
          promoter,
          settings,
        })
      })
      .catch(() => {
        if (cancelled) return
        setState({ status: 'failed', promoter: null, settings: null })
      })
    return () => {
      cancelled = true
    }
  }, [ports, userId])

  return state
}
