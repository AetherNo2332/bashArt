/**
 * 装配层能力包运行时配置：baseUrl 与 fetch 由 app 注入，能力包不直连部署常量。
 *
 * - 能力包适配器（`@/capabilities/*`）只收 `{ baseUrl, fetchImpl }`；
 * - `import.meta.env.VITE_API_BASE` 与全局 `fetch` 只在装配层读取；
 * - identity / assets 各自 runtime 模块只在对应路由 lazy chunk 内动态加载，
 *   避免把能力包适配器拖进入口壳（bundle 分层）。
 */

import type { FetchLike } from '@/foundation/http'

export interface CapabilityRuntimeDeps {
  baseUrl: string
  fetchImpl: FetchLike
}

/** 从部署环境读取一次；测试或非浏览器装配可显式传入依赖。 */
export function createCapabilityRuntime(): CapabilityRuntimeDeps {
  return {
    baseUrl: import.meta.env.VITE_API_BASE ?? '/api',
    fetchImpl: globalThis.fetch,
  }
}

/**
 * 根路径能力包运行时：供路径已自带 `/api/*` 或挂载在根路径（`/admin/*`、`/billing/*`、`/agent/*`）
 * 的后端 HTTP 适配器使用，避免重复拼出 `/api/api/*`。
 */
export function createOriginCapabilityRuntime(): CapabilityRuntimeDeps {
  return {
    baseUrl: import.meta.env.VITE_API_ORIGIN ?? '',
    fetchImpl: globalThis.fetch,
  }
}