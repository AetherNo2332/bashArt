/**
 * tasks 域唯一对外门面：只再导出窄接口，不含实现。
 * 其他域 / 装配层只允许 `import ... from '@/features/tasks'`，不得深层 import。
 */

export { TasksPage } from './ui/tasks-page'
export type { TasksPageProps } from './ui/tasks-page'

export { createUnavailableTasksPorts, UnavailablePortError } from './api/unavailable-ports'

export { TaskPortError, toTaskFailure } from './model/errors'
export type { TaskFailure, TaskFailureKind } from './model/errors'

export { unavailableAxes, wiredTaskAxes } from './model/ports'
export type {
  TaskActionPort,
  TaskAssetAccessPort,
  TaskAssetResolveMode,
  TaskAxisAvailability,
  TaskCancelRequest,
  TaskCancelResult,
  TaskCatalogMetaPort,
  TaskCatalogPort,
  TaskListPage,
  TaskLogPage,
  TaskPageRequest,
  TaskResolvedAssetURL,
  TaskRetryGateResult,
  TaskSyncPort,
  TaskUnavailableReason,
  TasksPorts,
} from './model/ports'

export type {
  CanvasOption,
  MediaSyncMode,
  MediaSyncState,
  ModelOption,
  TaskActionHint,
  TaskBilling,
  TaskFilters,
  TaskGroup,
  TaskGroupCounts,
  TaskItem,
  TaskKind,
  TaskLogEntry,
  TaskLogLevel,
  TaskMedia,
  TaskRescueResource,
  TaskRescueResult,
  TaskStatus,
  TaskStatusFilter,
  TaskViewMode,
} from './model/types'

export {
  TASK_LOG_PAGE_SIZE,
  TASK_KINDS,
  TASK_PAGE_SIZE,
  TASK_STATUSES,
  TASK_STATUS_FILTERS,
  emptyFilters,
  emptySyncState,
} from './model/types'

export {
  cancelGateAllowed,
  classifyStatus,
  countByStatus,
  filterByStatus,
  isActive,
  isFailed,
  isRetryBlocked,
  rescueGateAvailability,
  retryGateAvailability,
} from './model/status'
export {
  distinctCanvases,
  distinctModels,
  filterTasks,
  groupTasks,
  matchesFilter,
} from './model/filters'
export { applyCatalogNames, mergeTaskDetail } from './model/catalog'
export {
  canvasDisplayName,
  formatCredits,
  formatTaskTime,
  modelDisplayName,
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
export { summarizeTasks } from './model/stats'
export type { TaskStats } from './model/stats'
