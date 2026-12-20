import { createAgentAdapter } from '@/capabilities/agent'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/**
 * Agent 管理面单例。公开路径 `/api/agent/*` 由部署层与开发代理重写到 Go
 * `/agent/*` 网关；仅在面板懒加载时由装配层动态 import，避免进入首屏壳。
 */
export const appAgentAdapter = createAgentAdapter(runtime)
