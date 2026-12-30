import { createProviderCatalogAdapter } from '@/capabilities/providercatalog'
import { createOriginCapabilityRuntime } from './capability-runtime'

const runtime = createOriginCapabilityRuntime()

/** 装配层单例；后端 `/admin/provider-catalog/*` 挂根，沿用 origin runtime；仅在 admin 路由 lazy 回调内动态 import。 */
export const appProviderCatalogAdapter = createProviderCatalogAdapter(runtime)
