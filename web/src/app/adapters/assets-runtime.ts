import { createAssetsAdapter } from '@/capabilities/assets'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/** 装配层单例；仅在 assets 路由的 lazy 回调内动态 import。 */
export const appAssetsAdapter = createAssetsAdapter(runtime)