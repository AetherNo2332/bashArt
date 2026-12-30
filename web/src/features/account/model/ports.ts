import type { AvatarPreset } from './avatar-preset'
import type { DiagnosticWindow } from './diagnostics'
import type {
  AccountFeatureFlags,
  AccountFeedbackDraft,
  AccountPreferences,
  AccountProfile,
  AccountStorageGrantEntry,
  AccountStorageUsage,
  AccountUserOSSDraft,
  AccountUserOSSProbe,
  AccountUserOSSSettings,
  FeedbackItem,
  MemoryItem,
  ModelDefaultOption,
  PromptTemplate,
  WalletBalance,
  WalletLedgerEntry,
} from './types'

/**
 * account 域端口（纯类型声明）。IO（fetch / 剪贴板外的网络与持久化）一律经此注入，
 * 业务组件不直接访问 services / localStorage / localforage。
 *
 * 后端合同未对齐的能力，端口返回 null / 空数组 / 不可用结果，页面据此渲染外壳与空态；
 * 不造本地假成功提交链路。
 */
/**
 * 自助写操作分类结果：`ok=true` 表示成功；`ok=false` 携带机器可读 kind 与后端 message。
 * 不用 boolean / null 含糊表达失败。
 */
export type AccountWriteResult =
  | { ok: true }
  | { ok: false; kind: string; message: string }

/** 存储用量读轴：本人配额读模型；未接入 / 不可用返回 null。 */
export interface StorageUsagePort {
  getStorageUsage(signal?: AbortSignal): Promise<AccountStorageUsage | null>
}

/** 额度账本读轴：本人发放记录（最新在前）；未接入返回空数组。 */
export interface StorageGrantsPort {
  listStorageGrants(signal?: AbortSignal): Promise<AccountStorageGrantEntry[]>
}

/** 本人自带 OSS 设置轴：masked 读、追加修订保存、已保存配置自检。 */
export interface UserOSSPort {
  /** 读取当前生效 masked 配置与修订历史；未接入 / 不可用返回 null。 */
  getUserOSS(): Promise<AccountUserOSSSettings | null>
  /** 追加一条 OSS 修订；凭证成对留空保留既有密封凭证；失败返回分类化 kind 与 message。 */
  saveUserOSS(draft: AccountUserOSSDraft): Promise<AccountWriteResult>
  /** 对已保存配置跑一轮连通性自检；后端故障返回 null。 */
  testUserOSS(): Promise<AccountUserOSSProbe | null>
}

export interface AccountPorts extends StorageUsagePort, StorageGrantsPort, UserOSSPort {
  /** 功能开关快照（policysettings）。 */
  getFeatureFlags(): Promise<AccountFeatureFlags>
  /** 当前账号资料；未接入返回 null。 */
  getProfile(): Promise<AccountProfile | null>
  /** 偏好投影；未接入返回 null。 */
  getPreferences(): Promise<AccountPreferences | null>
  /** 模型默认候选（按能力分组，候选来自公共目录、选中态来自默认值）；未接入返回空数组。 */
  getModelDefaults(): Promise<ModelDefaultOption[]>
  /**
   * 写当前用户的默认模型（user 级）；expectedRevision 为 CAS 期望版本（新建为 0）。
   * 失败返回分类化 kind 与后端 message，不伪造成功回执。
   */
  updateModelDefault(
    capability: string,
    modelID: string,
    expectedRevision: number,
  ): Promise<AccountWriteResult>
  /** 提示词模板；未接入返回空数组。 */
  getPromptTemplates(): Promise<PromptTemplate[]>
  /** Agent 记忆条目；未接入返回空数组。 */
  getAgentMemory(): Promise<MemoryItem[]>
  /** 我的反馈；未接入返回空数组。 */
  getFeedbacks(): Promise<FeedbackItem[]>
  /** 提交一条反馈；失败返回分类化 kind 与后端 message，不伪造成功回执。 */
  submitFeedback(draft: AccountFeedbackDraft): Promise<AccountWriteResult>
  /**
   * 上传一个反馈附件；成功返回资源 id；失败返回分类化 kind 与 message，
   * 不伪造成功回执。未接入链路返回不可用回执。
   */
  uploadFeedbackAttachment(file: File): Promise<
    { ok: true; resourceId: string } | { ok: false; kind: string; message: string }
  >
  /** 钱包余额；未接入返回 null。 */
  getWalletBalance(): Promise<WalletBalance | null>
  /** 钱包流水（按 limit/offset 分页）；未接入返回空数组。 */
  getWalletLedger(query: { limit: number; offset: number }): Promise<WalletLedgerEntry[]>
  /** 自助兑换码核销；成功后由调用方刷新余额与流水读轴；失败返回分类化 kind 与后端 message。 */
  redeemWalletCode(code: string): Promise<AccountWriteResult>
  /** 导出诊断包；未接入返回 null，页面禁用导出并提示缺口。 */
  exportDiagnostics(
    description: string,
    window: DiagnosticWindow,
  ): Promise<{ bundleId: string } | null>

  // ── 自助写面（identity 凭据 / 验证码 / 头像 / 联邦重绑定）───────────────────

  /**
   * 修改当前账号密码。成功后后端吊销旧会话并下发本设备新会话；
   * 失败返回分类化 `kind` 与后端 message，不伪造成功回执。
   */
  changePassword(currentPassword: string, newPassword: string): Promise<AccountWriteResult>

  /** 请求改邮箱验证码（带当前密码重认证）；成功返回倒计时秒数。 */
  requestEmailCode(
    email: string,
    currentPassword: string,
  ): Promise<{ ok: true; retryAfter: number } | { ok: false; kind: string; message: string }>

  /** 修改账号邮箱（新邮箱 + 验证码 + 当前密码）。 */
  changeEmail(email: string, code: string, currentPassword: string): Promise<AccountWriteResult>

  /** 读取本人头像 PNG 字节；未存储 / 不可用返回 null（调用方据此回退预设或首字展示）。 */
  getAvatarBlob(): Promise<ArrayBuffer | null>
  /** 上传头像 PNG 字节；成功返回刷新后的资料投影，未接入返回 null。 */
  updateAvatar(bytes: Uint8Array): Promise<AccountProfile | null>

  /** 选择闭集内预设头像；成功返回刷新后的资料投影，未接入返回 null。 */
  selectAvatarPreset(preset: AvatarPreset): Promise<AccountProfile | null>

  /** 恢复默认预设头像；成功返回刷新后的资料投影，未接入返回 null。 */
  resetAvatar(): Promise<AccountProfile | null>

  /**
   * 发起第三方重绑定；成功后由装配层跳转提供商授权页。未绑定账号的“首次绑定”流程
   * 待后端合同明确后接入，本轮不造假链路。
   */
  beginOAuthRebind(provider: string): Promise<AccountWriteResult>
}
