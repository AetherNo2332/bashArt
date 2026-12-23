import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { useSkillsAdmin } from '../hooks/use-skills-admin'
import { StatusBadge } from './controls/status-badge'
import type { AdminPorts } from '../model/ports'

/**
 * 后台「技能管理」列表面板：搜索、状态筛选、启用/停用（CAS）、编辑跳转、删除确认。
 */
export function SkillsAdminPanel(props: {
  ports: AdminPorts
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const skills = useSkillsAdmin(props.ports)

  const statusOptions = [
    { value: '', label: t('admin.filter.all') },
    { value: 'draft', label: t('admin.skills.status.draft') },
    { value: 'published', label: t('admin.skills.status.published') },
    { value: 'disabled', label: t('admin.skills.status.disabled') },
  ]

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={skills.keyword}
          onChange={(event) => skills.setKeyword(event.target.value)}
          placeholder={t('admin.skills.filter.keywordPlaceholder')}
          aria-label={t('admin.skills.filter.keyword')}
          className="max-w-64"
        />
        <div className="w-40">
          <Select
            value={skills.statusFilter}
            options={statusOptions}
            placeholder={t('admin.column.status')}
            onValueChange={(next) => skills.setStatusFilter(next)}
          />
        </div>
        <Button variant="default" size="sm" disabled={skills.loading} onClick={skills.applySearch}>
          {t('admin.skills.filter.apply')}
        </Button>
        <Button variant="ghost" size="sm" disabled={skills.loading} onClick={skills.reload}>
          {t('admin.skills.action.refresh')}
        </Button>
      </div>

      {skills.loadFailed ? (
        <Notice tone="danger">{t('admin.skills.loadFailed')}</Notice>
      ) : null}
      {skills.notice ? (
        <Notice tone={skills.notice.tone}>
          {t(skills.notice.messageKey)}
          {skills.notice.detail ? ` · ${skills.notice.detail}` : ''}
        </Notice>
      ) : null}

      {skills.loading ? (
        <p className="text-caption text-muted">{t('admin.common.loading')}</p>
      ) : !skills.loadFailed && skills.rows.length === 0 ? (
        <EmptyState
          variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.skills.emptyHint')}
        />
      ) : skills.rows.length > 0 ? (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.name')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.kind')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.status')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.time')}
                </th>
                <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                  {t('admin.common.actions')}
                </th>
              </tr>
            </thead>
            <tbody>
              {skills.rows.map((row) => {
                const rowId = String(row.id ?? '')
                const isPublished = row.status === 'published'
                const busy = skills.submittingId === rowId
                return (
                  <tr
                    key={rowId}
                    className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
                  >
                    <td className="max-w-64 truncate px-3 py-2 text-fg">
                      {String(row.name ?? '')}
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.kind ?? '')}</td>
                    <td className="px-3 py-2">
                      <StatusBadge status={String(row.status ?? '')} />
                    </td>
                    <td className="max-w-44 truncate px-3 py-2 text-caption text-muted">
                      {String(row.time ?? '')}
                    </td>
                    <td className="px-3 py-2">
                      <div className="flex justify-end gap-1.5">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy}
                          onClick={() => void skills.toggleStatus(row)}
                        >
                          {isPublished
                            ? t('admin.action.disable')
                            : t('admin.action.enable')}
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() =>
                            props.onNavigate?.(`/admin/skills/${encodeURIComponent(rowId)}/edit`)
                          }
                        >
                          {t('admin.common.edit')}
                        </Button>
                        <Button
                          variant="danger"
                          size="sm"
                          disabled={busy}
                          onClick={() => skills.setPendingDelete(row)}
                        >
                          {t('admin.common.delete')}
                        </Button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : null}

      <ConfirmDialog
        open={skills.pendingDelete !== null}
        title={t('admin.skills.confirm.deleteTitle')}
        description={t('admin.skills.confirm.deleteBody', {
          name: String(skills.pendingDelete?.name ?? ''),
        })}
        confirmLabel={t('admin.common.delete')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void skills.confirmDelete()}
        onCancel={() => skills.setPendingDelete(null)}
      />
    </div>
  )
}
