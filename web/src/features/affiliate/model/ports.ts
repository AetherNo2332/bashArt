import type { ReferralOverview, ReferralRecordKind, ReferralRecordPage } from './types'

/**
 * affiliate 域端口（纯类型声明）。
 *
 * 概览 / 记录两条消费面目前尚无后端端点对齐，端口未接入时返回 null / 空页，
 * 页面渲染不可用空态；真实后端端点到位后由 app 装配层注入适配器替换回退。
 * 绑定 / 设置 / 后台佣金三条已对齐端点属于 `capabilities/affiliate`，经 app
 * 注入 auth-scene 与 admin，不塞进本域端口。
 */
export interface AffiliatePorts {
  /** 推广概览；不可用 / 403 时 available=false。 */
  getReferralOverview(): Promise<ReferralOverview | null>
  /** 推广记录分页。 */
  getReferralRecords(kind: ReferralRecordKind, page: number): Promise<ReferralRecordPage>
}