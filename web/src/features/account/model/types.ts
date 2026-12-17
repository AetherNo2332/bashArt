/**
 * account 域纯数据形状（DTO / 端口载荷）。
 *
 * 纪律：本文件不 import React / services / 兄弟层；字段是后端快照在前端的投影，
 * 后端协议 / 会话快照为唯一真源，前端不另存本地配置副本（见 AGENTS §7.4）。
 */

/** 功能开关门控，来自后台策略快照（policysettings），未接入时由端口回退表达。 */
export interface AccountFeatureFlags {
  /** 自定义渠道入口（channels 分组）。 */
  customChannelsEnabled: boolean
  /** RunningHub 插件运行时入口（runninghub 分组）。 */
  runningHubEnabled: boolean
  /** 方舟资产概览入口（ark-assets 分组）。 */
  arkAssetsEnabled: boolean
}

/** 未接入 / 快照缺失时的回退开关：三个门控分组一律隐藏入口。 */
export const UNAVAILABLE_FEATURE_FLAGS: AccountFeatureFlags = {
  customChannelsEnabled: false,
  runningHubEnabled: false,
  arkAssetsEnabled: false,
}

export interface AccountProfile {
  displayName: string
  email: string
  avatarUrl: string | null
  /** 第三方登录提供方标识（如 oauth provider），未绑定为 null。 */
  oauthProvider: string | null
}

/** 偏好投影；本机偏好语义里，语言归 i18n 内核、主题归 app provider，不在此重复。 */
export interface AccountPreferences {
  notifyOnGenerationDone: boolean
  playNotificationSound: boolean
  defaultGenerateCount: number
  agentOutputLanguage: string
  agentOutputTone: string
  agentOutputDetail: string
  agentOutputFormat: string
}

export type ModelScope = 'system' | 'custom'
export type ModelUnit = 'token' | 'second' | 'request'

export interface ModelDefaultOption {
  id: string
  label: string
  /** 能力轴（图片 / 视频 / 文本 / 音频…），按它分组渲染单选网格。 */
  capability: string
  scope: ModelScope
  unit: ModelUnit
  selected: boolean
}

export interface PromptTemplate {
  id: string
  name: string
  content: string
  builtin: boolean
}

export interface MemoryItem {
  id: string
  label: string
  note: string
  updatedAt: number
}

export type FeedbackStatus = 'open' | 'archived'

export interface FeedbackItem {
  id: string
  type: string
  status: FeedbackStatus
  title: string
  createdAt: number
}

export interface ReferralStats {
  /** 邀请注册数。 */
  registered: number
  /** 已充值用户数。 */
  paidUsers: number
  /** 邀请充值金额。 */
  rechargeAmount: number
  /** 累计返佣积分。 */
  commissionCredits: number
}

export interface ReferralOverview {
  /** 入口不可见 / 403 时为 false，页面渲染不可用空态。 */
  available: boolean
  link: string
  code: string
  /** 返佣比例（百分比数值，0–100）。 */
  commissionRate: number
  stats: ReferralStats
}

export type ReferralRecordKind = 'invite' | 'commission'

export interface ReferralRecord {
  id: string
  kind: ReferralRecordKind
  description: string
  amount: number
  createdAt: number
}

export interface ReferralRecordPage {
  records: ReferralRecord[]
  total: number
  page: number
}
