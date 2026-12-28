import { createAuditAdapter } from '@/capabilities/audit'
import { createChannelAdminAdapter } from '@/capabilities/channeladmin'
import { createLogicalModelAdapter } from '@/capabilities/logicalmodel'
import { createPolicySettingsAdapter } from '@/capabilities/policysettings'
import { createProtocolAdapter } from '@/capabilities/protocol'
import { createWorkbenchAdapter } from '@/capabilities/workbench'
import { createCapabilityRuntime, createOriginCapabilityRuntime } from './capability-runtime'

const runtime = createOriginCapabilityRuntime()

/** 装配层单例；仅在 admin 路由的 lazy 回调内动态 import。 */
export const appAdminChannelAdapter = createChannelAdminAdapter(runtime)
export const appAdminModelAdapter = createLogicalModelAdapter(runtime)
export const appAdminPolicyAdapter = createPolicySettingsAdapter(runtime)
export const appAdminAuditAdapter = createAuditAdapter(runtime)
export const appAdminWorkbenchAdapter = createWorkbenchAdapter(runtime)
/**
 * 协议目录读轴单例；后端 `/admin/protocols` 挂根，前端经 `/api` 反代剥前缀
 * （dev proxy 与生产 nginx 白名单均剥 `/api`），故必须走 capability runtime 的
 * `VITE_API_BASE ?? '/api'`，不能用 origin runtime 直接打 `/admin/protocols`
 * ——那会命中 SPA fallback 返回 HTML 而非 JSON。
 */
export const appAdminProtocolAdapter = createProtocolAdapter(createCapabilityRuntime())
