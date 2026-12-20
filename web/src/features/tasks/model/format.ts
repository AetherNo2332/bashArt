import type { TaskItem } from './types'

const recordTime = new Intl.DateTimeFormat(undefined, {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
})

const logTime = new Intl.DateTimeFormat(undefined, {
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
})

/** 时间戳为 0 / 非法时返回空串，避免展示占位日期。 */
export function formatTaskTime(timestamp: number): string {
  if (!Number.isFinite(timestamp) || timestamp <= 0) return ''
  return recordTime.format(new Date(timestamp))
}

export function formatLogTime(timestamp: number): string {
  if (!Number.isFinite(timestamp) || timestamp <= 0) return ''
  return logTime.format(new Date(timestamp))
}

/** 积分 / 费用：null（未知）返回空串，由视图回退为占位文案。 */
export function formatCredits(credits: number | null): string {
  if (credits === null || !Number.isFinite(credits)) return ''
  return String(Math.round(credits * 100) / 100)
}

/** 进度百分比 0–100；不支持进度的任务返回 null。 */
export function progressPercent(task: TaskItem): number | null {
  if (task.progress === null || !Number.isFinite(task.progress)) return null
  return Math.min(100, Math.max(0, Math.round(task.progress)))
}

/** 可展示进度条：进行中且带进度值。 */
export function showsProgress(task: TaskItem): boolean {
  return progressPercent(task) !== null && (task.status === 'queued' || task.status === 'running')
}

/** 媒体条数摘要（供列表行 / 卡片副标题展示）。 */
export function mediaCount(task: TaskItem): number {
  return task.media.length
}

/** 模型展示名：目录名称优先，缺失时回退真实冻结键 / logical model id / 空串。 */
export function modelDisplayName(task: Pick<TaskItem, 'modelName' | 'modelKey' | 'modelId'>): string {
  return task.modelName.trim() || task.modelKey.trim() || task.modelId.trim()
}

/** 画布展示名：目录标题优先，缺失时回退真实画布 id / 空串。 */
export function canvasDisplayName(task: Pick<TaskItem, 'canvasName' | 'canvasId'>): string {
  return task.canvasName.trim() || task.canvasId.trim()
}
