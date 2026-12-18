import { createPolicySettingsAdapter } from '@/capabilities/policysettings'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/** 装配层单例；仅在 admin 路由的 lazy 回调内动态 import。 */
export const appPolicySettingsAdapter = createPolicySettingsAdapter(runtime)
