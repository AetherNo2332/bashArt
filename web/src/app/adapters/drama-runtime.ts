import { createDramaAdapter } from '@/capabilities/drama'
import { createLogicalModelAdapter } from '@/capabilities/logicalmodel'
import { createOriginCapabilityRuntime } from './capability-runtime'

const runtime = createOriginCapabilityRuntime()

/** 装配层单例；仅在 drama 路由的 lazy 回调内动态 import。 */
export const appDramaAdapter = createDramaAdapter(runtime)
export const appDramaModelAdapter = createLogicalModelAdapter(runtime)
