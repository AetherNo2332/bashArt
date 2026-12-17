import { useMemo } from 'react'
import { emptyUrlParams, parseEcommerceUrlParams } from '../model/rules'
import type { EcommerceUrlParams } from '../model/types'

/**
 * 读取 location search 上的外部入参（画布 Agent 节点跳入等）。
 * 纯解析归 model/rules；这里只负责在渲染期读取 `window.location.search`，
 * 不写回、不监听路由变化。真实深链由装配层经端口 / props 注入亦可。
 */
export function useEcommerceUrlParams(): EcommerceUrlParams {
  return useMemo(() => {
    if (typeof window === 'undefined') return emptyUrlParams()
    return parseEcommerceUrlParams(window.location.search)
  }, [])
}
