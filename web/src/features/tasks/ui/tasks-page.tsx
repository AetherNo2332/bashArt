import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { createUnavailableTasksPorts } from '../api/unavailable-ports'
import { useTaskActions } from '../hooks/use-task-actions'
import { useTaskDetail } from '../hooks/use-task-detail'
import { useTasks } from '../hooks/use-tasks'
import { useVisibilityRefresh } from '../hooks/use-visibility-refresh'
import type { TasksPorts } from '../model/ports'
import type { TaskItem } from '../model/types'
import { EmptyState } from './empty-state'
import { TaskDetailModal } from './task-detail-modal'
import { TaskGridCard } from './task-grid-card'
import { TaskGroupHeader } from './task-group-header'
import { TaskListRow } from './task-list-row'
import { MediaSyncModal } from './media-sync-modal'
import { Toolbar } from './toolbar'

/** 缺省回退端口：模块级单例，保证未注入 ports 时身份稳定（每渲染新建会触发读 hook 的 effect 反复重跑，形成无限重渲染）。 */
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

  const retryById = useCallback(
    (taskId: string) => {
      void actions.retry(taskId)
    },
    [actions],
  )
  const cancelById = useCallback(
    (taskId: string) => {
      void actions.cancel(taskId)
    },
    [actions],
  )
  const recoverById = useCallback(
    (taskId: string) => {
      void actions.recoverMedia(taskId)
    },
    [actions],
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

  const openTask = useCallback((task: TaskItem) => detail.open(task.id), [detail.open])
  const retryTask = useCallback((task: TaskItem) => retryById(task.id), [retryById])

  const filters = tasks.filters
  const hasFilter =
    filters.keyword.trim() !== '' ||
    filters.canvasId !== null ||
    filters.kind !== null ||
    filters.modelId !== null ||
    filters.status !== 'all'

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="text-title font-semibold text-fg">{t('tasks.page.title')}</h1>
          <p className="text-body text-muted">{t('tasks.page.subtitle')}</p>
        </div>
        <Button
          variant="default"
          disabled={!ports.available}
          title={t('tasks.page.gap')}
          onClick={() => undefined}
        >
          {t('tasks.page.new')}
        </Button>
      </header>

      {!ports.available ? <p className="text-caption text-muted">{t('tasks.page.gap')}</p> : null}

      <Toolbar
        counts={tasks.counts}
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

      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">
        {tasks.items.length === 0 ? (
          <EmptyState filtered={hasFilter} />
        ) : filters.groupByCanvas ? (
          tasks.groups.map((group) => (
            <section key={group.canvasId || 'ungrouped'} className="flex flex-col gap-2">
              <TaskGroupHeader group={group} />
              {filters.viewMode === 'grid' ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                  {group.items.map((task) => (
                    <TaskGridCard
                      key={task.id}
                      task={task}
                      available={ports.available}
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
                      available={ports.available}
                      onOpen={openTask}
                      onRetry={retryTask}
                    />
                  ))}
                </div>
              )}
            </section>
          ))
        ) : filters.viewMode === 'grid' ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {tasks.items.map((task) => (
              <TaskGridCard
                key={task.id}
                task={task}
                available={ports.available}
                onOpen={openTask}
                onRetry={retryTask}
              />
            ))}
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            {tasks.items.map((task) => (
              <TaskListRow
                key={task.id}
                task={task}
                available={ports.available}
                onOpen={openTask}
                onRetry={retryTask}
              />
            ))}
          </div>
        )}
      </div>

      <TaskDetailModal
        task={detail.task}
        logs={detail.logs}
        loading={detail.loading}
        available={ports.available}
        busy={actions.busy}
        lastError={actions.lastError}
        onClose={detail.close}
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
