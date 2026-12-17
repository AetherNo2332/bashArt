import type { DiagnosticWindow } from './diagnostics'
import type {
  AccountFeatureFlags,
  AccountPreferences,
  AccountProfile,
  FeedbackItem,
  MemoryItem,
  ModelDefaultOption,
  PromptTemplate,
  ReferralOverview,
  ReferralRecordKind,
  ReferralRecordPage,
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
  /** 推广概览；不可用 / 403 时 available=false。 */
  getReferralOverview(): Promise<ReferralOverview | null>
  /** 推广记录分页。 */
  getReferralRecords(kind: ReferralRecordKind, page: number): Promise<ReferralRecordPage>
  /** 导出诊断包；未接入返回 null，页面禁用导出并提示缺口。 */
  exportDiagnostics(
    description: string,
    window: DiagnosticWindow,
  ): Promise<{ bundleId: string } | null>
}
