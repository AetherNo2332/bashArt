import { createWorkbenchAdapter } from '@/capabilities/workbench'
import { createOriginCapabilityRuntime } from './capability-runtime'
import { appLogicalModelAdapter } from './logicalmodel-runtime'

const runtime = createOriginCapabilityRuntime()

/** 装配层单例；仅在 workbench 路由的 lazy 回调内动态 import。 */
export const appWorkbenchAdapter = createWorkbenchAdapter(runtime)
export const appWorkbenchModelAdapter = appLogicalModelAdapter
