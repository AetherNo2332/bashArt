/**
 * 旧导入路径的唯一转发门面。
 *
 * 实现已归位 `@/foundation/http`；`features/canvas/api/http-transport.ts` 仍按
 * 既有 wire 导入路径引这里（本轮不动 features/canvas/**，由 canvas owner 迁移后删除本文件）。
 * 不在此重新实现或复制任何解包逻辑。
 */
export { HttpError, requestJson } from '@/foundation/http'
export type { FetchLike } from '@/foundation/http'