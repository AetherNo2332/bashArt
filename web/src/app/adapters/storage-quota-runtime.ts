import { createStorageQuotaAdapter } from '@/capabilities/storage-quota'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/** 装配层单例；仅在对应路由的 lazy 回调内动态 import。 */
export const appStorageQuotaAdapter = createStorageQuotaAdapter(runtime)
