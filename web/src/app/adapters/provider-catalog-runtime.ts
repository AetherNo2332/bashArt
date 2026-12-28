import { createProviderCatalogAdapter } from '@/capabilities/providercatalog'
import { createCapabilityRuntime } from './capability-runtime'

/**
 * 装配层单例；后端 `/admin/provider-catalog/*` 挂根，前端经 `/api` 反代剥前缀
 * （dev proxy 与生产 nginx 白名单均剥 `/api`），故走 capability runtime 的
 * `VITE_API_BASE ?? '/api'`；仅在 admin 路由 lazy 回调内动态 import。
 */
export const appProviderCatalogAdapter = createProviderCatalogAdapter(createCapabilityRuntime())
