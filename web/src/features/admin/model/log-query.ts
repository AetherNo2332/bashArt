import type { AnalyticsLogQuery } from './types'

/** 调用日志操作枚举唯一真源＝能力包生成物；经 model 层再导出供同层 model / ui 消费（G31 不直连能力包实现）。 */
export { CALL_LOG_OPERATIONS } from '@/capabilities/channeladmin'
export type { CallLogOperation } from '@/capabilities/channeladmin'

/** 调用日志分页大小（后端 `page_size` 默认 20；此处显式声明，避免隐式漂移）。 */
export const LOG_PAGE_SIZE = 20

/** 调用日志读轴的初始查询：无筛选、第一页。 */
export function emptyLogQuery(): AnalyticsLogQuery {
  return {
    page: 1,
    pageSize: LOG_PAGE_SIZE,
    status: null,
    model: null,
    user: null,
    channel: null,
    capability: null,
    keyword: null,
    from: null,
    to: null,
    operation: null,
  }
}
