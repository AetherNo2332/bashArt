import { createAuditAdapter } from '@/capabilities/audit'
import { createChannelAdminAdapter } from '@/capabilities/channeladmin'
import { createLogicalModelAdapter } from '@/capabilities/logicalmodel'
import { createPolicySettingsAdapter } from '@/capabilities/policysettings'
import { createWorkbenchAdapter } from '@/capabilities/workbench'
import { createOriginCapabilityRuntime } from './capability-runtime'

const runtime = createOriginCapabilityRuntime()

/** 装配层单例；仅在 admin 路由的 lazy 回调内动态 import。 */
export const appAdminChannelAdapter = createChannelAdminAdapter(runtime)
export const appAdminModelAdapter = createLogicalModelAdapter(runtime)
export const appAdminPolicyAdapter = createPolicySettingsAdapter(runtime)
export const appAdminAuditAdapter = createAuditAdapter(runtime)
export const appAdminWorkbenchAdapter = createWorkbenchAdapter(runtime)
