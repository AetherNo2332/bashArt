import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { createUnavailableTasksPorts } from '../api/unavailable-ports'
import { TaskActionFeedback } from './action-feedback'
import { useTaskActions } from '../hooks/use-task-actions'
import { useTaskDetail } from '../hooks/use-task-detail'
import { useTasks } from '../hooks/use-tasks'
import { useVisibilityRefresh } from '../hooks/use-visibility-refresh'
import type { TasksPorts } from '../model/ports'
import type { TaskItem } from '../model/types'
import { EmptyState } from './empty-state'
import { TaskErrorBanner } from './error-banner'
import { TaskDetailModal } from './task-detail-modal'
import { TaskGridCard } from './task-grid-card'
import { TaskGroupHeader } from './task-group-header'
import { TaskListRow } from './task-list-row'
import { TaskStatsCards } from './task-stats-cards'
import { MediaSyncModal } from './media-sync-modal'
import { Toolbar } from './toolbar'

/** 缺省回退端口：模块级单例，保证未注入 ports 时身份稳定（每渲染新建会触发读 hook 的 effect 反复重跑）。 */
const fallbackPorts = createUnavailableTasksPorts()

export interface TasksPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染筛选 / 分组 / 列表 / 空态 / 弹窗外壳。 */
  ports?: TasksPorts
}

/** 任务中心页面：只做编排，取数 / 写操作经 hooks 与端口，视图不直接摸 IO。 */
export function TasksPage({ ports: portsProp }: TasksPageProps) {
  const t = useT()
  const ports = portsProp ?? fallbackPorts

  const tasks = useTasks(ports)
  const detail = useTaskDetail(ports)
  const actions = useTaskActions(ports)
  const [syncTaskId, setSyncTaskId] = useState<string | null>(null)

  useVisibilityRefresh(() => tasks.reload(), ports.available)

  const { clearFeedback } = actions
  const { reload: reloadTasks } = tasks
  const { reload: reloadDetail } = detail

  const openTask = useCallback(
    (task: TaskItem) => {
      clearFeedback()
      detail.open(task)
    },
    [clearFeedback, detail],
  )
  const closeDetail = useCallback(() => {
    clearFeedback()
    detail.close()
  }, [clearFeedback, detail])

  const retryTask = useCallback(
    (task: TaskItem) => {
      void actions.retry(task.id)
    },
    [actions],
  )
  const retryById = useCallback(
    (taskId: string) => {
      void actions.retry(taskId)
    },
    [actions],
  )
  const cancelById = useCallback(
    (taskId: string) => {
      void actions.cancel(taskId).then((result) => {
        if (result === null) return
        // 取消回执可能是“已请求取消（仍在运行）”：刷新快照与列表，不在本地改写状态。
        reloadTasks()
        reloadDetail()
      })
    },
    [actions, reloadTasks, reloadDetail],
  )
  const recoverById = useCallback(
    (taskId: string) => {
      void actions.recoverMedia(taskId).then((result) => {
        if (result === null) return
        // 重存成功后刷新快照与列表，不在本地伪造完整 TaskItem。
        reloadTasks()
        reloadDetail()
      })
    },
    [actions, reloadTasks, reloadDetail],
  )
  const queryProviderById = useCallback(
    (taskId: string) => {
      void actions.queryProvider(taskId)
    },
    [actions],
  )
  const exportDiagnosticsById = useCallback(
    (taskId: string) => {
      void actions.exportDiagnostics(taskId)
    },
    [actions],
  )

  const filters = tasks.filters
  const hasFilter =
    filters.keyword.trim() !== '' ||
    filters.canvasId !== null ||
    filters.kind !== null ||
    filters.modelId !== null ||
    filters.status !== 'all' ||
    tasks.page > 1
  const retryAvailable = ports.availability.retryGate && !actions.busy

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="text-title font-semibold text-fg">{t('tasks.page.title')}</h1>
          <p className="text-body text-muted">{t('tasks.page.subtitle')}</p>
        </div>
        <Button variant="default" disabled title={t('tasks.page.newUnavailable')}>
          {t('tasks.page.new')}
        </Button>
      </header>

      {ports.unavailable !== null ? (
        <p className="text-caption text-muted">
          {t(
            ports.unavailable === 'unauthenticated'
              ? 'tasks.page.unauthenticated'
              : 'tasks.page.gap',
          )}
        </p>
      ) : null}

      <TaskStatsCards stats={tasks.stats} />

      <Toolbar
        status={filters.status}
        onStatusChange={(status) => tasks.setFilter({ status })}
        groupByCanvas={filters.groupByCanvas}
        onToggleGroup={(groupByCanvas) => tasks.setFilter({ groupByCanvas })}
        viewMode={filters.viewMode}
        onViewModeChange={(viewMode) => tasks.setFilter({ viewMode })}
        keyword={filters.keyword}
        onKeywordChange={(keyword) => tasks.setFilter({ keyword })}
        canvases={tasks.canvases}
        canvasId={filters.canvasId}
        onCanvasChange={(canvasId) => tasks.setFilter({ canvasId })}
        models={tasks.models}
        modelId={filters.modelId}
        onModelChange={(modelId) => tasks.setFilter({ modelId })}
        kind={filters.kind}
        onKindChange={(kind) => tasks.setFilter({ kind })}
        available={ports.available}
      />

      {ports.available && filters.status === 'active' ? (
        <p className="text-caption text-muted">{t('tasks.filter.activeHint')}</p>
      ) : null}
      {ports.available && filters.keyword.trim() !== '' ? (
        <p className="text-caption text-muted">{t('tasks.filter.keywordHint')}</p>
      ) : null}

      {detail.task === null ? (
        <TaskActionFeedback
          lastError={actions.lastError}
          lastRetry={actions.lastRetry}
          lastCancel={actions.lastCancel}
        />
      ) : null}

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">
        {tasks.error !== null ? (
          <div className="flex flex-col items-start gap-2">
            <TaskErrorBanner failure={tasks.error} className="w-full" />
            <Button variant="outline" size="sm" onClick={tasks.reload}>
              {t('tasks.action.reload')}
            </Button>
          </div>
        ) : null}

        {tasks.loading && tasks.items.length === 0 ? (
          <p role="status" className="text-caption text-muted">
            {t('tasks.common.loading')}
          </p>
        ) : null}

        {tasks.error === null && !tasks.loading && tasks.items.length === 0 ? (
          <EmptyState filtered={hasFilter} />
        ) : null}

        {tasks.items.length > 0
          ? filters.groupByCanvas
            ? tasks.groups.map((group) => (
                <section
                  key={group.canvasId || 'ungrouped'}
                  className="flex flex-col gap-2"
                >
                  <TaskGroupHeader group={group} />
                  {filters.viewMode === 'grid' ? (
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                      {group.items.map((task) => (
                        <TaskGridCard
                          key={task.id}
                          task={task}
                          retryAvailable={retryAvailable}
                          onOpen={openTask}
                          onRetry={retryTask}
                        />
                      ))}
                    </div>
                  ) : (
                    <div className="flex flex-col gap-2">
                      {group.items.map((task) => (
                        <TaskListRow
                          key={task.id}
                          task={task}
                          retryAvailable={retryAvailable}
                          onOpen={openTask}
                          onRetry={retryTask}
                        />
                      ))}
                    </div>
                  )}
                </section>
              ))
            : filters.viewMode === 'grid'
              ? (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    {tasks.items.map((task) => (
                      <TaskGridCard
                        key={task.id}
                        task={task}
                        retryAvailable={retryAvailable}
                        onOpen={openTask}
                        onRetry={retryTask}
                      />
                    ))}
                  </div>
                )
              : (
                  <div className="flex flex-col gap-2">
                    {tasks.items.map((task) => (
                      <TaskListRow
                        key={task.id}
                        task={task}
                        retryAvailable={retryAvailable}
                        onOpen={openTask}
                        onRetry={retryTask}
                      />
                    ))}
                  </div>
                )
          : null}
      </div>

      {tasks.total > 0 && tasks.error === null ? (
        <nav
          aria-label={t('tasks.pagination.label')}
          className="flex flex-wrap items-center justify-between gap-2"
        >
          <span className="text-caption text-muted">
            {t('tasks.pagination.summary', {
              page: tasks.page,
              count: tasks.items.length,
              total: tasks.total,
            })}
          </span>
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={tasks.page <= 1 || tasks.loading}
              onClick={tasks.prevPage}
            >
              {t('tasks.pagination.prev')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!tasks.hasNext || tasks.loading}
              onClick={tasks.nextPage}
            >
              {t('tasks.pagination.next')}
            </Button>
          </div>
        </nav>
      ) : null}

      <TaskDetailModal
        task={detail.task}
        logs={detail.logs}
        logsAvailable={ports.availability.logs}
        logsHasNext={detail.logsHasNext}
        logsLoadingMore={detail.logsLoadingMore}
        onLoadMoreLogs={detail.loadMoreLogs}
        loading={detail.loading}
        availability={ports.availability}
        busy={actions.busy}
        error={detail.error}
        lastError={actions.lastError}
        lastRetry={actions.lastRetry}
        lastCancel={actions.lastCancel}
        lastRescue={actions.lastRescue}
        lastProviderQuery={actions.lastProviderQuery}
        resolveResource={(resourceId, mode) => ports.access.resolve(resourceId, mode)}
        onClose={closeDetail}
        onRetry={retryById}
        onCancel={cancelById}
        onRecoverMedia={recoverById}
        onQueryProvider={queryProviderById}
        onExportDiagnostics={exportDiagnosticsById}
        onOpenSync={setSyncTaskId}
      />

      <MediaSyncModal ports={ports} taskId={syncTaskId} onClose={() => setSyncTaskId(null)} />
    </div>
  )
}
