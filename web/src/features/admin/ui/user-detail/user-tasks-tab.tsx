import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import type { AdminPorts } from '../../model/ports'
import { useUserSubpanel } from './use-user-subpanel'

const TASKS_PAGE_SIZE = 20

/**
 * 用户生成任务子页签：经 AdminPorts 读取分页任务投影（状态筛选 + 分页）。
 * 端口返回 null 时展示明确不可用空态，不造任务行。
 */
export function UserTasksTab(props: {
  userId: string
  ports: AdminPorts
}) {
  const t = useT()
  const { userId, ports } = props
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(1)

  const load = useCallback(
    () =>
      ports.getUserTasks(userId, {
        status: status || undefined,
        page,
        pageSize: TASKS_PAGE_SIZE,
      }),
    [ports, userId, status, page],
  )
  const state = useUserSubpanel(load)
  const tasks = state.data
  const totalPages = Math.max(1, Math.ceil(Math.max(0, tasks?.total ?? 0) / TASKS_PAGE_SIZE))

  const statusOptions = [
    { value: '', label: t('admin.users.tasks.status.all') },
    { value: 'queued', label: t('admin.users.tasks.status.queued') },
    { value: 'running', label: t('admin.users.tasks.status.running') },
    { value: 'succeeded', label: t('admin.users.tasks.status.succeeded') },
    { value: 'failed', label: t('admin.users.tasks.status.failed') },
    { value: 'canceled', label: t('admin.users.tasks.status.canceled') },
  ]

  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-ui font-medium text-fg">{t('admin.users.tasks.title')}</h3>
      <div role="group" aria-label={t('admin.users.tasks.filter.status')} className="flex flex-wrap gap-1">
        {statusOptions.map((option) => (
          <Button
            key={option.value}
            variant="ghost"
            size="sm"
            aria-pressed={status === option.value}
            onClick={() => {
              setStatus(option.value)
              setPage(1)
            }}
          >
            {option.label}
          </Button>
        ))}
      </div>

      {state.status === 'loading' ? <p className="text-caption text-muted">{t('admin.common.loading')}</p> : null}
      {state.status === 'failed' ? (
        <div className="flex flex-col gap-2">
          <Notice tone="danger">{t('admin.users.tasks.loadFailed')}</Notice>
          <Button variant="outline" size="sm" onClick={state.reload}>
            {t('admin.users.retry')}
          </Button>
        </div>
      ) : null}
      {state.status === 'unavailable' ? (
        <EmptyState variant="muted" title={t('admin.users.tasks.empty')} description={t('admin.users.tasks.unavailable')} />
      ) : null}
      {state.status === 'ready' && tasks !== null && tasks.items.length === 0 ? (
        <EmptyState variant="muted" title={t('admin.users.tasks.empty')} description={t('admin.common.emptyHint')} />
      ) : null}
      {state.status === 'ready' && tasks !== null && tasks.items.length > 0 ? (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-caption">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.createdAt')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.kind')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.capability')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.status')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.stage')}</th>
                <th className="px-2 py-2 text-right font-semibold text-muted">{t('admin.column.progress')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.model')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.error')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.updatedAt')}</th>
              </tr>
            </thead>
            <tbody>
              {tasks.items.map((item) => (
                <tr key={item.id} className="border-b border-line last:border-b-0">
                  <td className="px-2 py-2 text-fg">{item.createdAt}</td>
                  <td className="px-2 py-2 text-fg">{item.type}</td>
                  <td className="px-2 py-2 text-fg">{item.capability}</td>
                  <td className="px-2 py-2 text-fg">{item.status}</td>
                  <td className="px-2 py-2 text-fg">{item.stage}</td>
                  <td className="px-2 py-2 text-right text-fg">{item.progress}</td>
                  <td className="px-2 py-2 text-fg">{item.model}</td>
                  <td className="max-w-40 truncate px-2 py-2 text-fg">{item.error}</td>
                  <td className="px-2 py-2 text-fg">{item.updatedAt}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {state.status === 'ready' && tasks !== null && tasks.total > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption text-muted">
            {t('admin.pagination.summary', {
              page: String(tasks.page || page),
              pages: String(totalPages),
              total: String(tasks.total),
            })}
          </p>
          <div className="flex items-center gap-2">
            <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage((current) => current - 1)}>
              {t('admin.pagination.prev')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={page >= totalPages}
              onClick={() => setPage((current) => current + 1)}
            >
              {t('admin.pagination.next')}
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  )
}
