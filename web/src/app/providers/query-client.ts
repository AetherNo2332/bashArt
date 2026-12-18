import { QueryClient, type QueryClientConfig } from '@tanstack/react-query'

/**
 * 路由数据复用窗口（ms）：同一路由数据 30s 内重访复用缓存，切页不重复请求。
 */
export const APP_QUERY_STALE_TIME_MS = 30_000

/**
 * 应用 QueryClient 默认值的唯一真源：
 *
 * ① `staleTime` 取 `APP_QUERY_STALE_TIME_MS`：同一路由数据 30s 内复用，切页不重复请求；
 * ② 所有查询 key 必须带 user scope（账号 / 会话标识）。identity 会话恢复轴接入后，
 *    由 identity 能力包 / 装配层提供当前 user scope；**当前不预造 key 生成器**——
 *    没有第二份声明，也不放假门（声明单一真源、不过度抽象）；
 * ③ `retry: 1`、不随窗口聚焦重取，与首屏加载预算一致。
 *
 * 本文件只做纯配置：不 import react / DOM，不持有跨请求状态。
 */
export const APP_QUERY_DEFAULTS = {
  queries: {
    retry: 1,
    staleTime: APP_QUERY_STALE_TIME_MS,
    refetchOnWindowFocus: false,
  },
} satisfies QueryClientConfig['defaultOptions']

/**
 * 创建应用 QueryClient。每次调用返回独立实例，职责不共享可变状态；
 * 默认值只来自 `APP_QUERY_DEFAULTS` 这一份声明。
 */
export function createAppQueryClient(): QueryClient {
  return new QueryClient({ defaultOptions: APP_QUERY_DEFAULTS })
}
