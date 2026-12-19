import type { DiagnosticWindow } from './diagnostics'
import type {
  AccountFeatureFlags,
  AccountPreferences,
  AccountProfile,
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
export interface AccountPorts {
  /** 功能开关快照（policysettings）。 */
  getFeatureFlags(): Promise<AccountFeatureFlags>
  /** 当前账号资料；未接入返回 null。 */
  getProfile(): Promise<AccountProfile | null>
  /** 偏好投影；未接入返回 null。 */
  getPreferences(): Promise<AccountPreferences | null>
  /** 模型默认候选（按能力分组）；未接入返回空数组。 */
  getModelDefaults(): Promise<ModelDefaultOption[]>
  /** 提示词模板；未接入返回空数组。 */
  getPromptTemplates(): Promise<PromptTemplate[]>
  /** Agent 记忆条目；未接入返回空数组。 */
  getAgentMemory(): Promise<MemoryItem[]>
  /** 我的反馈；未接入返回空数组。 */
  getFeedbacks(): Promise<FeedbackItem[]>
  /** 钱包余额；未接入返回 null。 */
  getWalletBalance(): Promise<WalletBalance | null>
  /** 钱包流水（按 limit/offset 分页）；未接入返回空数组。 */
  getWalletLedger(query: { limit: number; offset: number }): Promise<WalletLedgerEntry[]>
  /** 导出诊断包；未接入返回 null，页面禁用导出并提示缺口。 */
  exportDiagnostics(
    description: string,
    window: DiagnosticWindow,
  ): Promise<{ bundleId: string } | null>
}
