/**
 * creation 域纯数据形状（DTO / 端口载荷）。
 *
 * 纪律：本文件不 import React / services / 兄弟层；字段是后端快照在前端的投影，
 * 后端协议 / 会话快照为唯一真源，前端不另存本地配置副本（AGENTS §7.4）。
 */

/** 创作模式：图片 / 视频 / 文本 / Agent。 */
export type CreationMode = 'image' | 'video' | 'text' | 'agent'

/** 模板画廊分类（老项目：视频 / 图片 / 电影感 / 文本）。 */
export type TemplateCategory = 'video' | 'image' | 'film' | 'text'

export type MessageRole = 'user' | 'assistant'
export type MessageStatus = 'pending' | 'done' | 'failed' | 'canceled'
export type ResultKind = 'image' | 'video' | 'text'

/** 模型目录候选（logicalmodel/provider 能力探测，B-03 未接入前为空）。 */
export interface ModelOption {
  id: string
  label: string
  capability: CreationMode
}

/** 模板 / 灵感条目（目录为唯一真源；本地只叠加收藏态，不复制目录清单）。 */
export interface TemplateItem {
  id: string
  title: string
  category: TemplateCategory
  summary: string
  prompt: string
  author: string
  tags: string[]
  liked: boolean
}

/** 参考内容条目：素材 / 画布节点 / @ 提及。 */
export interface ReferenceItem {
  id: string
  kind: 'asset' | 'node' | 'mention'
  label: string
}

/** 生成结果占位：后端结果链路（B-03/B-04）未接入前只渲染占位卡，不造假媒体。 */
export interface GenerationResult {
  id: string
  kind: ResultKind
  status: 'placeholder'
}

/** 会话消息：用户 / 助手；结果经 results 投影。 */
export interface CreationMessage {
  id: string
  role: MessageRole
  text: string
  status: MessageStatus
  results: GenerationResult[]
}

/** 会话历史摘要（列表 / 抽屉用）。 */
export interface ConversationSummary {
  id: string
  title: string
  updatedAt: number
  messageCount: number
}

/** 报价预估：未接入时 available=false、credits=null。 */
export interface QuoteEstimate {
  available: boolean
  credits: number | null
  note: string
}

/** 历史分组桶：今天 / 昨天 / 本周 / 更早。 */
export type HistoryBucketKey = 'today' | 'yesterday' | 'week' | 'earlier'

export interface HistoryGroup {
  key: HistoryBucketKey
  entries: ConversationSummary[]
}

/** 提交请求快照：模式 + 提示词 + 模型 + 参考 + 设置（不含画布语义）。 */
export interface SubmissionRequest {
  mode: CreationMode
  prompt: string
  modelId: string | null
  references: ReferenceItem[]
  count: number
  ratio: string | null
}

/** 转画布交接结果（B-01/B-08 未接入前返回 null）。 */
export interface CanvasHandoff {
  canvasId: string
}
