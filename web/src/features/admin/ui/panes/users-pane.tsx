import { useCallback, useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Segmented } from '@/shared/ui/segmented'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts, AdminActionResult } from '../../model/ports'
import type { AdminConfig, AdminRow } from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatusBadge } from '../controls/status-badge'
import { UserDetailDrawer } from './user-detail-drawer'
import { UsersFormDialog, type UserFormDraft } from './users-form-dialog'

type EditorState = { mode: 'create' } | { mode: 'edit'; row: AdminRow } | null

type ConfirmState = { type: 'single'; userId: string } | { type: 'bulk' } | null

interface NoticeState {
  tone: 'info' | 'warning' | 'danger'
  text: string
}

const USERS_PAGE_SIZE = 20

/**
 * 用户目录管理面：列表筛选（search / role / status / group + 分页）/ 行选择 / 新建 / 编辑 /
 * 停用 / 批量停用 / 详情抽屉。写链路经 `AdminPorts` 注入 identity 管理目录能力包；
 * 失败按分类 kind + 后端 message 提示，未接通端口由 fallback 返回不可用结果，面板不造本地
 * 假成功提交链路。批量停用抛错时保留选中与确认态，直接展示分类化失败原因。
 */
export function UsersPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
}) {
  const t = useT()
  const { data, ports } = props

  const [rows, setRows] = useState<AdminRow[]>(data.rows)
  const [loading, setLoading] = useState(false)
  const [notice, setNotice] = useState<NoticeState | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [search, setSearch] = useState('')
  const [roleFilter, setRoleFilter] = useState('')
  const [promoterFilter, setPromoterFilter] = useState<'all' | 'yes' | 'no'>('all')
  const [statusFilter, setStatusFilter] = useState('')
  const [groupFilter, setGroupFilter] = useState('')
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(data.total ?? data.rows.length)
  const [editor, setEditor] = useState<EditorState>(null)
  const [confirm, setConfirm] = useState<ConfirmState>(null)
  const [detailUserId, setDetailUserId] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [reloadTick, setReloadTick] = useState(0)

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    ports
      .listUsers({
        search: search.trim() || undefined,
        role: roleFilter || undefined,
        promoter: promoterFilter === 'all' ? undefined : promoterFilter === 'yes',
        status: statusFilter || undefined,
        group: groupFilter.trim() || undefined,
        page,
        pageSize: USERS_PAGE_SIZE,
      })
      .then((result) => {
        if (cancelled) return
        const nextRows = result?.rows ?? []
        const nextTotal = result?.total ?? 0
        setRows(nextRows)
        setTotal(nextTotal)
        setLoading(false)
        // 当前页可能因筛选 / 停用后总数缩小而越界：回退到最后一页（触发一次重读）。
        const lastPage = Math.max(1, Math.ceil(nextTotal / USERS_PAGE_SIZE))
        if (page > lastPage) setPage(lastPage)
      })
      .catch(() => {
        if (cancelled) return
        setRows([])
        setTotal(0)
        setLoading(false)
        setNotice({ tone: 'danger', text: t('admin.users.loadFailed') })
      })
    return () => {
      cancelled = true
    }
  }, [ports, search, roleFilter, promoterFilter, statusFilter, groupFilter, page, reloadTick, t])

  const rowById = (rowId: string) => rows.find((row) => String(row.id) === rowId)

  const resetPaging = () => {
    setPage(1)
    setSelected(new Set())
  }

  const toggleSelect = (rowId: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(rowId)) next.delete(rowId)
      else next.add(rowId)
      return next
    })
  }

  const toggleAll = () => {
    if (selected.size === rows.length && rows.length > 0) {
      setSelected(new Set())
    } else {
      setSelected(new Set(rows.map((row) => String(row.id))))
    }
  }

  const openCreate = () => setEditor({ mode: 'create' })
  const openEdit = (row: AdminRow) => setEditor({ mode: 'edit', row })

  async function submitForm(draft: UserFormDraft) {
    if (!editor) return
    setSubmitting(true)
    let result: AdminActionResult
    if (editor.mode === 'create') {
      result = await ports.createUser({
        username: draft.username.trim(),
        email: draft.email.trim(),
        phone: draft.phone.trim(),
        password: draft.password,
        displayName: draft.displayName.trim(),
        role: draft.role,
        userGroup: draft.userGroup.trim(),
        isPromoter: draft.isPromoter,
      })
    } else {
      result = await ports.updateUser(String(editor.row.id), {
        displayName: draft.displayName.trim(),
        role: draft.role,
        status: draft.status,
        userGroup: draft.userGroup.trim(),
        isPromoter: draft.isPromoter,
      })
    }
    setSubmitting(false)
    if (result.ok) {
      setNotice({ tone: 'info', text: t('admin.users.saveSuccess') })
      setEditor(null)
      setSelected(new Set())
      reload()
    } else {
      setNotice({ tone: 'danger', text: result.message || t('admin.users.actionFailed') })
    }
  }

  async function confirmDisableSingle() {
    if (confirm?.type !== 'single') return
    const result = await ports.disableUser(confirm.userId)
    setConfirm(null)
    if (result.ok) {
      setNotice({ tone: 'info', text: t('admin.users.disableSuccess') })
      setSelected(new Set())
      reload()
    } else {
      setNotice({ tone: 'danger', text: result.message || t('admin.users.actionFailed') })
    }
  }

  async function confirmBulkDisable() {
    if (confirm?.type !== 'bulk') return
    let result: Awaited<ReturnType<AdminPorts['bulkDisableUsers']>>
    try {
      result = await ports.bulkDisableUsers([...selected])
    } catch (err) {
      const classified = err as Partial<{ kind: string; message: string }>
      // 失败时保留选中行与确认弹窗，用户可直接重试或取消；展示机器可读 kind 与后端原文。
      setNotice({
        tone: 'danger',
        text: t('admin.users.bulkDisableFailed', {
          kind: typeof classified.kind === 'string' ? classified.kind : 'unknown',
          detail: typeof classified.message === 'string' ? classified.message : '',
        }),
      })
      return
    }
    setConfirm(null)
    setSelected(new Set())
    setNotice({
      tone: 'info',
      text: t('admin.users.bulkDisableSummary', {
        disabled: result.disabled.length,
        skipped: result.skipped.length,
      }),
    })
    reload()
  }

  const selectedRows = [...selected].map(rowById).filter((row): row is AdminRow => row !== undefined)
  const confirmTargetName =
    confirm?.type === 'single' ? (rowById(confirm.userId)?.name ?? '') : ''

  const totalPages = Math.max(1, Math.ceil(Math.max(0, total) / USERS_PAGE_SIZE))
  const goPage = (next: number) => {
    if (loading || next < 1 || next > totalPages || next === page) return
    setPage(next)
    setSelected(new Set())
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            resetPaging()
          }}
          placeholder={t('admin.users.searchPlaceholder')}
          aria-label={t('admin.users.searchPlaceholder')}
          className="max-w-64"
        />
        <Segmented
          aria-label={t('admin.users.filter.role')}
          value={roleFilter || 'all'}
          onValueChange={(next) => {
            setRoleFilter(next === 'all' ? '' : next)
            resetPaging()
          }}
          options={[
            { value: 'all', label: t('admin.filter.all') },
            { value: 'user', label: t('admin.filter.role.user') },
            { value: 'member', label: t('admin.filter.role.member') },
            { value: 'admin', label: t('admin.filter.role.admin') },
          ]}
        />
        <Segmented
          aria-label={t('admin.users.filter.promoter')}
          value={promoterFilter}
          onValueChange={(next) => {
            setPromoterFilter(next)
            resetPaging()
          }}
          options={[
            { value: 'all', label: t('admin.filter.all') },
            { value: 'yes', label: t('admin.users.filter.promoter.yes') },
            { value: 'no', label: t('admin.users.filter.promoter.no') },
          ]}
        />
        <Segmented
          aria-label={t('admin.users.filter.status')}
          value={statusFilter || 'all'}
          onValueChange={(next) => {
            setStatusFilter(next === 'all' ? '' : next)
            resetPaging()
          }}
          options={[
            { value: 'all', label: t('admin.filter.all') },
            { value: 'active', label: t('admin.filter.status.active') },
            { value: 'disabled', label: t('admin.filter.status.disabled') },
          ]}
        />
        <Input
          value={groupFilter}
          onChange={(event) => {
            setGroupFilter(event.target.value)
            resetPaging()
          }}
          placeholder={t('admin.users.filter.groupPlaceholder')}
          aria-label={t('admin.users.filter.group')}
          className="max-w-40"
        />
        <div className="flex-1" />
        <Button variant="default" size="sm" onClick={openCreate}>
          {t('admin.common.new')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={selected.size === 0}
          onClick={() => setConfirm({ type: 'bulk' })}
        >
          {t('admin.action.bulkDisable')}
        </Button>
      </div>

      {notice ? <Notice tone={notice.tone}>{notice.text}</Notice> : null}

      {loading ? (
        <p className="text-caption text-muted">{t('admin.common.loading')}</p>
      ) : rows.length === 0 ? (
        <EmptyState variant="prominent" title={t('admin.common.emptyTitle')} description={t('admin.common.emptyHint')} />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                <th className="w-10 px-3 py-2">
                  <input
                    type="checkbox"
                    checked={rows.length > 0 && selected.size === rows.length}
                    onChange={toggleAll}
                    aria-label={t('admin.users.selectAll')}
                  />
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.name')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.role')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.promoter')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.status')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.group')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.email')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.column.time')}
                </th>
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.common.actions')}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const rowId = String(row.id)
                const isSelected = selected.has(rowId)
                return (
                  <tr key={rowId} className="h-11 border-b border-line last:border-b-0 hover:bg-raised">
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        checked={isSelected}
                        onChange={() => toggleSelect(rowId)}
                        aria-label={t('admin.users.selectRow', { name: String(row.name ?? '') })}
                      />
                    </td>
                    <td className="max-w-64 truncate px-3 py-2 text-fg">{String(row.name ?? '')}</td>
                    <td className="px-3 py-2 text-fg">{String(row.role ?? '')}</td>
                    <td className="px-3 py-2 text-fg">
                      {row.isPromoter === true ? t('admin.users.promoterBadge') : '—'}
                    </td>
                    <td className="px-3 py-2">
                      <StatusBadge status={String(row.status ?? '')} />
                    </td>
                    <td className="px-3 py-2 text-fg">{String(row.group ?? '')}</td>
                    <td className="max-w-56 truncate px-3 py-2 text-fg">{String(row.email ?? '')}</td>
                    <td className="max-w-40 truncate px-3 py-2 text-fg">{String(row.time ?? '')}</td>
                    <td className="px-3 py-2">
                      <div className="flex items-center gap-1">
                        <Button variant="ghost" size="sm" onClick={() => setDetailUserId(rowId)}>
                          {t('admin.users.detail')}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => openEdit(row)}>
                          {t('admin.common.edit')}
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() => setConfirm({ type: 'single', userId: rowId })}
                        >
                          {t('admin.action.disable')}
                        </Button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      {selectedRows.length > 0 ? (
        <p className="text-caption text-muted">
          {t('admin.users.selectedCount', { count: String(selectedRows.length) })}
        </p>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-caption text-muted">
          {t('admin.pagination.summary', {
            page: String(page),
            pages: String(totalPages),
            total: String(total),
          })}
        </p>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page <= 1}
            onClick={() => goPage(page - 1)}
          >
            {t('admin.pagination.prev')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={loading || page >= totalPages}
            onClick={() => goPage(page + 1)}
          >
            {t('admin.pagination.next')}
          </Button>
        </div>
      </div>

      <UsersFormDialog
        open={editor !== null}
        mode={editor?.mode === 'edit' ? 'edit' : 'create'}
        row={editor?.mode === 'edit' ? editor.row : undefined}
        submitting={submitting}
        onClose={() => setEditor(null)}
        onSubmit={submitForm}
      />

      <ConfirmDialog
        open={confirm?.type === 'single'}
        title={t('admin.users.disableTitle')}
        description={t('admin.users.disableSingleBody', { name: String(confirmTargetName) })}
        confirmLabel={t('admin.action.disable')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void confirmDisableSingle()}
        onCancel={() => setConfirm(null)}
      />

      <ConfirmDialog
        open={confirm?.type === 'bulk'}
        title={t('admin.users.disableTitle')}
        description={t('admin.users.disableBulkBody', { count: String(selected.size) })}
        confirmLabel={t('admin.action.bulkDisable')}
        cancelLabel={t('admin.common.cancel')}
        danger
        onConfirm={() => void confirmBulkDisable()}
        onCancel={() => setConfirm(null)}
      />

      <UserDetailDrawer userId={detailUserId} onClose={() => setDetailUserId(null)} ports={ports} />
    </div>
  )
}
