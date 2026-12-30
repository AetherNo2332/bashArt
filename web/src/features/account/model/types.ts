/**
 * account 域纯数据形状（DTO / 端口载荷）。
 *
 * 纪律：本文件不 import React / services / 兄弟层；字段是后端快照在前端的投影，
 * 后端协议 / 会话快照为唯一真源，前端不另存本地配置副本（见 AGENTS §7.4）。
 */

/** 功能开关门控，来自后台策略快照（policysettings `/features`），未接入时由端口回退表达。 */
export interface AccountFeatureFlags {
  /** 积分 / 钱包入口（wallet 分组）。 */
  creditsEnabled: boolean
  /** 自定义渠道入口（channels 分组）。 */
  customChannelsEnabled: boolean
  /** 前端模型默认候选入口（models 分组）。 */
  frontendModelsEnabled: boolean
  /** RunningHub 插件运行时入口（runninghub 分组）。 */
  runningHubEnabled: boolean
  /** 方舟资产概览入口（ark-assets 分组）。 */
  arkAssetsEnabled: boolean
}

/** 未接入 / 快照缺失时的回退开关：门控分组一律隐藏入口。 */
export const UNAVAILABLE_FEATURE_FLAGS: AccountFeatureFlags = {
  creditsEnabled: false,
  customChannelsEnabled: false,
  frontendModelsEnabled: false,
  runningHubEnabled: false,
  arkAssetsEnabled: false,
}

export interface AccountProfile {
  displayName: string
  email: string
  emailVerified: boolean
  avatarUrl: string | null
  /** 头像模式：`preset` 预设 / `upload` 上传图；空串表示后端未声明。 */
  avatarMode: string
  /** 当前预设标识（`avatarMode=preset` 时有效）；空串表示未选预设。 */
  avatarPreset: string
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
  /** system 表示当前生效的是系统默认（只读）；custom 表示可写回的个人默认候选。 */
  scope: ModelScope
  unit: ModelUnit
  selected: boolean
  /** CAS 期望版本：由能力包 getDefault 带出；未设置或系统默认时为 0。 */
  revision: number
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

/** 反馈生命周期：pending 待处理 / processing 处理中 / resolved 已解决 / closed 已关闭。 */
export type FeedbackStatus = 'pending' | 'processing' | 'resolved' | 'closed'

/** 一条本人反馈投影（附件只存资源 id，不拉取素材元数据）。 */
export interface FeedbackItem {
  id: string
  kind: string
  status: FeedbackStatus
  title: string
  contact: string
  content: string
  /** 管理员可见回复；未回复为空串。 */
  reply: string
  repliedAt: number
  attachmentIds: string[]
  createdAt: number
}

/** 反馈提交草稿；contact 留空由后端回落快照邮箱 / 用户名。 */
export interface AccountFeedbackDraft {
  title: string
  kind: string
  content: string
  contact: string
  attachmentIds: string[]
}

/** 钱包余额（积分单位；由后端微积分换算，前端不做金额换算）。 */
export interface WalletBalance {
  availableCredits: number
  reservedCredits: number
}

/** 一条钱包流水（积分单位；时间为 epoch 毫秒）。 */
export interface WalletLedgerEntry {
  id: string
  type: string
  amountCredits: number
  balanceAfterCredits: number
  memo: string
  referenceKey: string
  orderId: string
  createdAt: number
}

/** 本人存储配额读模型投影（用量 / 额度 / 宽限 / 只读；时间为 RFC3339 字符串）。 */
export interface AccountStorageUsage {
  usedBytes: number
  reservedBytes: number
  effectiveBytes: number
  baseBytes: number
  dailyUsedBytes: number
  dailyBudgetBytes: number
  overLimit: boolean
  graceExpired: boolean
  readOnly: boolean
  overLimitSince: string | null
}

/** 账本行当前状态：生效 / 未开始 / 已过期 / 已撤销。 */
export type AccountStorageGrantStatus = 'active' | 'pending' | 'expired' | 'revoked'

/** 本人自带 OSS masked 配置（读模型；secret 不回显，只报是否已配置）。 */
export interface AccountUserOSSConfig {
  provider: string
  enabled: boolean
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  s3Preset: string
  pathStyle: boolean
  credentialConfigured: boolean
  locationID: string
  version: number
  createdAt: string
  /** 最近一次自检通过时间（RFC3339）；未测过为空串。 */
  testedAt: string
  /** 最近一次自检通过摘要；未测过为空串。 */
  testedDigest: string
}

/** 一条 OSS 历史修订记录（非密历史）。 */
export interface AccountUserOSSVersionMeta {
  version: number
  provider: string
  enabled: boolean
  locationID: string
  createdAt: string
}

/** 当前生效 masked 配置 + 修订历史；从未保存时 config 为 null。 */
export interface AccountUserOSSSettings {
  config: AccountUserOSSConfig | null
  history: AccountUserOSSVersionMeta[]
  /** 后台是否开放用户自有 S3 兼容存储；关闭时 S3 选项禁用、保存拦截。 */
  allowUserS3: boolean
}

/** 保存用户 OSS 草稿；凭证成对留空保留既有密封凭证。 */
export interface AccountUserOSSDraft {
  provider: string
  enabled: boolean
  bucket: string
  endpoint: string
  region: string
  pathPrefix: string
  publicBaseURL: string
  cdnBaseURL: string
  s3Preset: string
  pathStyle: boolean
  accessKeyID: string
  secretAccessKey: string
  sessionToken: string
}

/** 用户 OSS 连通性自检结论；`reason` 为后端稳定机器可读判定。 */
export interface AccountUserOSSProbe {
  ok: boolean
  message: string
  reason: string
  testedAt: string
  /** 本次自检结论摘要。 */
  digest: string
}

/** 一条本人额度账本行（展示投影；null 时间表示未设置）。 */
export interface AccountStorageGrantEntry {
  id: string
  source: string
  productName: string
  bytes: number
  durationDays: number
  startsAt: string | null
  expiresAt: string | null
  revokedAt: string | null
  note: string
  revokeReason: string
  createdAt: string | null
  status: AccountStorageGrantStatus
}

