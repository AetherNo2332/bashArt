import type {
  CreationMessage,
  CreationMode,
  QuoteEstimate,
  ResultKind,
} from './types'

export const CREATION_MODES: readonly CreationMode[] = ['image', 'video', 'text', 'agent']

export function isCreationMode(value: string): value is CreationMode {
  return (CREATION_MODES as readonly string[]).includes(value)
}

/** 提交门禁：提示词去空白后非空才允许发送（生成链路本身的闸门在后端端口侧）。 */
export function canSubmitDraft(prompt: string): boolean {
  return prompt.trim().length > 0
}

/** 草稿归一：去首尾空白；其余格式校验归提交链路端口。 */
export function normalizePrompt(prompt: string): string {
  return prompt.trim()
}

export interface ShotRailItem {
  id: string
  kind: ResultKind
}

/** 镜头时间线轨道：从助手消息的视频 / 图片结果派生，供顶部轨道跳转；无结果返回空。 */
export function shotRailFromMessages(messages: readonly CreationMessage[]): ShotRailItem[] {
  const items: ShotRailItem[] = []
  for (const message of messages) {
    if (message.role !== 'assistant') continue
    for (const result of message.results) {
      items.push({ id: result.id, kind: result.kind })
    }
  }
  return items
}

/** 报价未接入的占位估算：不可用、无积分、说明由 UI 展示缺口文案。 */
export function unavailableQuote(): QuoteEstimate {
  return { available: false, credits: null, note: '' }
}
