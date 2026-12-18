import type { AgentMessage, ToolCallEntry } from './types'

/**
 * 操作记录聚合：连续的工具调用折成一段；纯函数，不碰 React / 服务。
 * 段内报最新一步摘要；失败段由任一 failed / rejected 状态判定。
 */

export interface OperationSegment {
  id: string
  toolCalls: readonly ToolCallEntry[]
  latestSummary: string
  failed: boolean
}

/** 把消息流里连续带工具调用的消息聚合为操作段，其余消息打断分段。 */
export function buildOperationSegments(messages: readonly AgentMessage[]): OperationSegment[] {
  const segments: OperationSegment[] = []
  let buffer: Array<{ id: string; toolCalls: ToolCallEntry[] }> = []

  const flush = () => {
    if (buffer.length === 0) return
    const first = buffer[0]
    if (!first) return
    const toolCalls = buffer.flatMap((item) => item.toolCalls)
    const last = toolCalls[toolCalls.length - 1]
    segments.push({
      id: first.id,
      toolCalls,
      latestSummary: last?.summary ?? '',
      failed: toolCalls.some((call) => call.status === 'failed' || call.status === 'rejected'),
    })
    buffer = []
  }

  for (const message of messages) {
    if (message.toolCalls.length > 0) {
      buffer.push({ id: message.id, toolCalls: [...message.toolCalls] })
    } else {
      flush()
    }
  }
  flush()
  return segments
}
