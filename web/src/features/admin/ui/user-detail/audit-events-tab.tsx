import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import type { AdminPorts } from '../../model/ports'
import { useUserSubpanel } from './use-user-subpanel'

const AUDIT_PAGE_SIZE = 20

/**
 * 用户审计事件子页签：经 AdminPorts 读取分页审计投影。
 * 端口返回 null 时展示明确不可用空态，不造审计记录。
 */
export function AuditEventsTab(props: {
  userId: string
  ports: AdminPorts
}) {
  const t = useT()
  const { userId, ports } = props
  const [page, setPage] = useState(1)

  const load = useCallback(
    () => ports.getUserAuditEvents(userId, { page, pageSize: AUDIT_PAGE_SIZE }),
    [ports, userId, page],
  )
  const state = useUserSubpanel(load)
  const audit = state.data
  const totalPages = Math.max(1, Math.ceil(Math.max(0, audit?.total ?? 0) / AUDIT_PAGE_SIZE))

  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-ui font-medium text-fg">{t('admin.users.audit.title')}</h3>

      {state.status === 'loading' ? <p className="text-caption text-muted">{t('admin.common.loading')}</p> : null}
      {state.status === 'failed' ? (
        <div className="flex flex-col gap-2">
          <Notice tone="danger">{t('admin.users.audit.loadFailed')}</Notice>
          <Button variant="outline" size="sm" onClick={state.reload}>
            {t('admin.users.retry')}
          </Button>
        </div>
      ) : null}
      {state.status === 'unavailable' ? (
        <EmptyState variant="muted" title={t('admin.users.audit.empty')} description={t('admin.users.audit.unavailable')} />
      ) : null}
      {state.status === 'ready' && audit !== null && audit.entries.length === 0 ? (
        <EmptyState variant="muted" title={t('admin.users.audit.empty')} description={t('admin.common.emptyHint')} />
      ) : null}
      {state.status === 'ready' && audit !== null && audit.entries.length > 0 ? (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-caption">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.createdAt')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.actor')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.action')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.target')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.summary')}</th>
                <th className="px-2 py-2 text-left font-semibold text-muted">{t('admin.column.reason')}</th>
              </tr>
            </thead>
            <tbody>
              {audit.entries.map((entry) => (
                <tr key={entry.id} className="border-b border-line last:border-b-0">
                  <td className="px-2 py-2 text-fg">{entry.createdAt}</td>
                  <td className="px-2 py-2 text-fg">{entry.actorUserId}</td>
                  <td className="px-2 py-2 text-fg">{entry.action}</td>
                  <td className="px-2 py-2 text-fg">{`${entry.targetType}:${entry.targetId}`}</td>
                  <td className="max-w-40 truncate px-2 py-2 text-fg">{entry.summary}</td>
                  <td className="max-w-40 truncate px-2 py-2 text-fg">{entry.reason}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {state.status === 'ready' && audit !== null && audit.total > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-caption text-muted">
            {t('admin.pagination.summary', {
              page: String(page),
              pages: String(totalPages),
              total: String(audit.total),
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
