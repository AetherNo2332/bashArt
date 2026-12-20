import { useCallback, useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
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

/**
 * 用户目录管理面：列表筛选 / 行选择 / 新建 / 编辑 / 停用 / 批量停用 / 详情抽屉。
 * 写链路经 `AdminPorts` 注入 identity 管理目录能力包；失败按分类 kind + 后端 message 提示，
 * 未接通端口由 fallback 返回不可用结果，面板不造本地假成功提交链路。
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
      .listUsers({ search: search.trim() || undefined, page: 1, pageSize: 20 })
      .then((page) => {
        if (cancelled) return
        setRows(page?.rows ?? [])
        setLoading(false)
      })
      .catch(() => {
        if (cancelled) return
        setRows([])
        setLoading(false)
        setNotice({ tone: 'danger', text: t('admin.users.loadFailed') })
      })
    return () => {
      cancelled = true
    }
  }, [ports, search, reloadTick, t])

  const rowById = (rowId: string) => rows.find((row) => String(row.id) === rowId)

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
    const result = await ports.bulkDisableUsers([...selected])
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

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Input
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('admin.users.searchPlaceholder')}
          aria-label={t('admin.users.searchPlaceholder')}
          className="max-w-64"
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

      {rows.length === 0 && !loading ? (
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
