import type {
  ReferralBonus,
  ReferralCheckinResult,
  ReferralOverview,
  ReferralRecordKind,
  ReferralRecordPage,
} from './types'

/**
 * affiliate 域端口（纯类型声明）。
 *
 * 概览 / 记录 / 奖励 / 签到经能力包适配器注入；未接入时返回 null / 空页 /
 * 不可用回执，页面渲染空态；不造本地假成功链路。
 */
export interface AffiliatePorts {
  /** 推广概览；不可用 / 403 时 available=false。 */
  getReferralOverview(): Promise<ReferralOverview | null>
  /** 推广记录分页。 */
  getReferralRecords(kind: ReferralRecordKind, page: number): Promise<ReferralRecordPage>
  /** 奖励状态；未接入 / 不可用返回 null。 */
  getBonusStatus(): Promise<ReferralBonus | null>
  /** 每日签到；同日幂等，失败返回分类化 kind 与后端 message。 */
  checkin(): Promise<
    | { ok: true; result: ReferralCheckinResult }
    | { ok: false; kind: string; message: string }
  >
}