import { createIdentityAdapter } from '@/capabilities/identity'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/** 装配层单例；仅在 auth-scene / account 路由的 lazy 回调内动态 import。 */
export const appIdentityAdapter = createIdentityAdapter(runtime)