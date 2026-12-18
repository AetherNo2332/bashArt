/**
 * tasks 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/tasks'`，不得深层 import。
 */

export { TasksPage } from './ui/tasks-page'

export { createUnavailableTasksPorts, UnavailablePortError } from './api/unavailable-ports'

export type { TasksPorts } from './model/ports'

export type {
  CanvasOption,
  MediaSyncMode,
  MediaSyncState,
  ModelOption,
  TaskFilters,
  TaskGroup,
  TaskGroupCounts,
  TaskItem,
  TaskKind,
  TaskLogEntry,
  TaskLogLevel,
  TaskMedia,
  TaskStatus,
  TaskStatusFilter,
  TaskViewMode,
} from './model/types'

export {
  countByStatus,
  filterByStatus,
} from './model/status'
export {
  distinctCanvases,
  distinctModels,
  filterTasks,
  groupTasks,
  matchesFilter,
  matchesKeyword,
} from './model/filters'
export {
  formatCredits,
  formatTaskTime,
  progressPercent,
  showsProgress,
} from './model/format'
export {
  activeSyncMode,
  canSaveSync,
  syncActions,
  syncAvailable,
  syncRuleLevels,
} from './model/sync-rules'
