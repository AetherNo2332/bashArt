import type { AgentMessage, ReplyOption } from './types'

/**
 * 快捷回复选项提取与挂载判定：纯函数。
 * 代码围栏内的编号行不生成选项；选项最多取 4 条。
 */

const MAX_OPTIONS = 4

const NUMBERED_LINE = /^\s*\d+\s*[.、)]\s*(.+)$/

/** 从助手正文提取编号选项；标题 / 说明按冒号拆分。 */
export function extractReplyOptions(text: string): ReplyOption[] {
  const options: ReplyOption[] = []
  let inFence = false

  for (const rawLine of text.split('\n')) {
    const line = rawLine.trim()
    if (line.startsWith('```')) {
      inFence = !inFence
      continue
    }
    if (inFence) continue
    const match = line.match(NUMBERED_LINE)
    if (!match) continue
    const rest = match[1] ?? ''
    const colon = rest.search(/[：:]/)
    if (colon < 0) {
      options.push({ label: rest })
    } else {
      const label = rest.slice(0, colon).trim()
      const detail = rest.slice(colon + 1).trim()
      options.push({ label, detail: detail || undefined })
    }
    if (options.length >= MAX_OPTIONS) break
  }
  return options
}

/**
 * 挂载判定：最后一条带选项的助手消息；流式 / busy 期间不展示。
 * 无候选时返回 null。
 */
export function replyOptionsTarget(messages: readonly AgentMessage[]): AgentMessage | null {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const message = messages[i]
    if (!message) continue
    if (message.kind !== 'assistant') continue
    if (message.streaming) return null
    if (message.replyOptions && message.replyOptions.length > 0) return message
    return null
  }
  return null
}
