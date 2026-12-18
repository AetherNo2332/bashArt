import type { FieldDraft } from './ports'
import type { ConflictEntry } from './store'
import type { CanvasNode } from './types'

/**
 * 导出未保存草稿（冲突三动作之一）。
 * 纯函数：只产出文件内容与文件名，下载属于 IO，由 `CanvasFileSink` 端口执行。
 */
export interface DraftExport {
  filename: string
  mime: string
  content: string
}

export function buildDraftExport(input: {
  canvasId: string
  revision: number
  nodes: Record<string, CanvasNode>
  drafts: Record<string, FieldDraft>
  conflicts: readonly ConflictEntry[]
  now: number
}): DraftExport {
  const timestamp = new Date(input.now).toISOString().replace(/[:.]/g, '-')
  const payload = {
    kind: 'canvas.draft-export',
    exportedAt: new Date(input.now).toISOString(),
    canvasId: input.canvasId,
    baseRevision: input.revision,
    nodes: Object.values(input.nodes),
    drafts: Object.values(input.drafts),
    conflicts: input.conflicts,
  }
  return {
    filename: `canvas-${input.canvasId}-draft-${timestamp}.json`,
    mime: 'application/json',
    content: JSON.stringify(payload, null, 2),
  }
}