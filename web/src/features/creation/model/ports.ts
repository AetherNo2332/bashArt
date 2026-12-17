import type {
  CanvasHandoff,
  ConversationSummary,
  CreationMode,
  ModelOption,
  QuoteEstimate,
  SubmissionRequest,
  TemplateItem,
} from './types'

/**
 * creation 域端口（纯类型声明）。IO（fetch / localStorage / localforage / EventSource）
 * 一律经此注入，业务组件不直接访问 services / 存储（守卫 G4）。
 *
 * 后端合同未对齐的能力，端口返回 null / 空数组 / 不可用结果，页面据此渲染外壳与空态；
 * 不造本地假成功提交链路（见 recon 01-creation.md §6：B-03 / B-04 / B-06）。
 */
export interface CreationPorts {
  /** 域整体是否接入；false 时页面所有写链路与候选列表按不可用处理。 */
  available: boolean

  /** 模板目录（B-06：creation module 目录合同未定义；未接入返回空数组）。 */
  listTemplates(signal?: AbortSignal): Promise<TemplateItem[]>

  /** 模型目录候选（B-03：logicalmodel/provider 能力探测；未接入返回空数组）。 */
  listModels(mode: CreationMode, signal?: AbortSignal): Promise<ModelOption[]>

  /** 提交生成任务（B-03/B-04：generation + task 提交 / 冻结 / fingerprint）；未接入返回 null。 */
  submitGeneration(req: SubmissionRequest, signal?: AbortSignal): Promise<{ taskId: string } | null>

  /** 会话历史列表（B-06：creation 会话读模型合同未定义；未接入返回空数组）。 */
  listHistory(signal?: AbortSignal): Promise<ConversationSummary[]>

  /** 重命名会话；未接入返回 false。 */
  renameConversation(id: string, title: string): Promise<boolean>

  /** 删除会话；未接入返回 false。 */
  deleteConversation(id: string): Promise<boolean>

  /** 导出会话 Markdown；未接入返回 null。 */
  exportConversation(id: string): Promise<string | null>

  /** 积分报价预估（B-03：模型单价 / 能力矩阵；未接入返回不可用估算）。 */
  estimateQuote(req: SubmissionRequest): Promise<QuoteEstimate>

  /** 转画布交接（B-01/B-08：canvas 三端口 + Surface=program 回写；未接入返回 null）。 */
  handoffToCanvas(conversationId: string): Promise<CanvasHandoff | null>

  /** 公开欢迎页门禁（B-06：`/public/welcome` 合同未定义；未接入按可用渲染外壳）。 */
  welcomeEnabled(signal?: AbortSignal): Promise<boolean>
}
