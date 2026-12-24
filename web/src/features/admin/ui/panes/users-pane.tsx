import { useCallback, useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Popover } from '@/shared/ui/popover'
import { Segmented } from '@/shared/ui/segmented'
import { Select } from '@/shared/ui/select'
import type { AdminConfigData } from '../../hooks/use-admin-data'
import type { AdminPorts, AdminActionResult } from '../../model/ports'
import type {
  AdminConfig,
  AdminCurrentActor,
  AdminRow,
  AdminUserCreditAccountView,
} from '../../model/types'
import { isSelfTarget } from '../../model/user-form-guards'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatusBadge } from '../controls/status-badge'
import { CreditAdjustDialog } from '../user-detail/credit-adjust-dialog'
import {
  DEFAULT_USER_COLUMNS,
  USER_COLUMN_KEYS,
  readUserColumnSettings,
  writeUserColumnSettings,
  type UserColumnKey,
} from '../user-detail/user-column-settings'
import { UserDetailDrawer } from './user-detail-drawer'
import { UsersFormDialog, type UserFormDraft } from './users-form-dialog'

type EditorState = { mode: 'create' } | { mode: 'edit'; row: AdminRow } | null

type ConfirmState = { type: 'single'; userId: string } | { type: 'bulk' } | null

interface NoticeState {
  tone: 'info' | 'warning' | 'danger'
  text: string
}

const USERS_PAGE_SIZE = 20

// 列文案 key 沿用 admin.column.* 既有词表；identityProvider 为 U5 新增键（i18n 补丁清单随回报上交）。
const USER_COLUMN_LABELS: Record<UserColumnKey, string> = {
  name: 'admin.column.name',
  role: 'admin.column.role',
  promoter: 'admin.column.promoter',
  status: 'admin.column.status',
  provider: 'admin.column.identityProvider',
  group: 'admin.column.group',
  email: 'admin.column.email',
  time: 'admin.column.time',
  availableMicrocredits: 'admin.column.availableCredits',
  reservedMicrocredits: 'admin.column.reservedCredits',
}

/**
 * 用户目录管理面：列表筛选（search / role / status / group + 分页）/ 行选择 / 新建 / 编辑 /
 * 停用 / 启用 / 批量停用 / 调额 / 列设置 / 详情抽屉。写链路经 `AdminPorts` 注入；
 * 失败按分类 kind + 后端 message 提示，未接通端口由 fallback 返回不可用结果，面板不造本地
 * 假成功提交链路。批量停用抛错时保留选中与确认态，直接展示分类化失败原因。
 */
export function UsersPane(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  /** 当前会话管理员快照（装配层注入）；缺省视为非自我，不锁自我编辑选项。 */
  currentActor?: AdminCurrentActor
}) {
  const t = useT()
  const { data, ports, currentActor } = props

  const [rows, setRows] = useState<AdminRow[]>(data.rows)
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [notice, setNotice] = useState<NoticeState | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [search, setSearch] = useState('')
  const [roleFilter, setRoleFilter] = useState('')
  const [promoterFilter, setPromoterFilter] = useState<'all' | 'yes' | 'no'>('all')
  const [statusFilter, setStatusFilter] = useState('')
  const [groupFilter, setGroupFilter] = useState('')
  const [groupOptions, setGroupOptions] = useState<AdminRow[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(data.total ?? data.rows.length)
  const [creditAccounts, setCreditAccounts] = useState<Map<string, AdminUserCreditAccountView>>(new Map())
  const [visibleColumns, setVisibleColumns] = useState<Set<UserColumnKey>>(() => readUserColumnSettings())
  const [editor, setEditor] = useState<EditorState>(null)
  const [confirm, setConfirm] = useState<ConfirmState>(null)
  const [detailUserId, setDetailUserId] = useState<string | null>(null)
  const [adjustUserId, setAdjustUserId] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [reloadTick, setReloadTick] = useState(0)

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  // 分组选项来自 listUserGroups（含 default）；读取失败按空选项展示，不伪造分组。
  useEffect(() => {
    let cancelled = false
    void ports
      .listUserGroups()
      .then((page) => {
        if (!cancelled) setGroupOptions(page.rows)
      })
      .catch(() => {
        if (!cancelled) setGroupOptions([])
      })
    return () => {
      cancelled = true
    }
  }, [ports])

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setLoadFailed(false)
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
        const nextRows = result.rows
        const nextTotal = result.total
        setRows(nextRows)
        setTotal(nextTotal)
        setLoading(false)
        // 当前页可能因筛选 / 停用后总数缩小而越界：回退到最后一页（触发一次重读）。
        const lastPage = Math.max(1, Math.ceil(nextTotal / USERS_PAGE_SIZE))
        if (page > lastPage) setPage(lastPage)

        // 当前页列表加载后调一次积分账户读轴；失败 / 空集合按无数据展示 '—'，不伪造余额。
        void ports
          .getUserCreditAccounts(nextRows.map((row) => String(row.id)))
          .then((accounts) => {
            if (cancelled) return
            setCreditAccounts(new Map((accounts ?? []).map((account) => [account.userId, account])))
          })
          .catch(() => {
            if (cancelled) return
            setCreditAccounts(new Map())
          })
      })
      .catch(() => {
        if (cancelled) return
        setRows([])
        setTotal(0)
        setCreditAccounts(new Map())
        setLoading(false)
        setLoadFailed(true)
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

  /**
   * 当前管理员 id 未由 AdminConfigData / AdminPorts 暴露，故跳过「不选择自己」限制；
   * 已停用行一律不可勾选，避免对已停用账号重复批量停用。
   */
  const selectableRowIds = rows.filter((row) => row.status !== 'disabled').map((row) => String(row.id))

  const toggleSelect = (rowId: string) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(rowId)) next.delete(rowId)
      else next.add(rowId)
      return next
    })
  }

  const toggleAll = () => {
    if (selected.size === selectableRowIds.length && selectableRowIds.length > 0) {
      setSelected(new Set())
    } else {
      setSelected(new Set(selectableRowIds))
    }
  }

  const showColumn = (key: UserColumnKey) => visibleColumns.has(key)
  const toggleColumn = (key: UserColumnKey) => {
    setVisibleColumns((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      writeUserColumnSettings(next)
      return next
    })
  }
  const resetColumns = () => {
    const next = new Set(DEFAULT_USER_COLUMNS)
    setVisibleColumns(next)
    writeUserColumnSettings(next)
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
        status: draft.status,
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

  async function enableUser(row: AdminRow) {
    const rowId = String(row.id)
    // 当前 AdminUserUpdateDraft 要求带齐字段；从行投影回传原值，仅把 status 切为 active。
    const result = await ports.updateUser(rowId, {
      displayName: String(row.name ?? ''),
      role: String(row.role ?? ''),
      status: 'active',
      userGroup: String(row.group ?? ''),
      isPromoter: row.isPromoter === true,
    })
    if (result.ok) {
      setNotice({ tone: 'info', text: t('admin.users.enableSuccess') })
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
    const skippedDetail =
      result.skipped.length > 0
        ? ` ${t('admin.users.bulkDisableSkipped' as MessageKey, { ids: result.skipped.join(', ') })}`
        : ''
    setNotice({
      tone: 'info',
      text: `${t('admin.users.bulkDisableSummary', {
        disabled: result.disabled.length,
        skipped: result.skipped.length,
      })}${skippedDetail}`,
    })
    reload()
  }

  const selectedRows = [...selected].map(rowById).filter((row): row is AdminRow => row !== undefined)
  const confirmTargetName =
    confirm?.type === 'single' ? (rowById(confirm.userId)?.name ?? '') : ''
  const adjustTarget = adjustUserId !== null ? rowById(adjustUserId) : undefined
  const adjustTargetName = adjustTarget ? String(adjustTarget.name ?? '') : ''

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
        <Select
          aria-label={t('admin.users.filter.group')}
          value={groupFilter}
          onValueChange={(next) => {
            setGroupFilter(next)
            resetPaging()
          }}
          options={[
            { value: '', label: t('admin.filter.all') },
            ...groupOptions.map((group) => ({
              value: String(group.code ?? ''),
              label: String(group.name ?? group.code ?? ''),
            })),
          ]}
          className="max-w-40"
        />
        <div className="flex-1" />
        <Popover
          ariaLabel={t('admin.users.columns.title')}
          trigger={
            <Button variant="outline" size="sm">
              {t('admin.users.columns.title')}
            </Button>
          }
        >
          <div className="flex flex-col gap-2">
            {USER_COLUMN_KEYS.map((key) => (
              <label key={key} className="flex items-center gap-2 text-ui text-fg">
                <input
                  type="checkbox"
                  checked={showColumn(key)}
                  onChange={() => toggleColumn(key)}
                  aria-label={t(USER_COLUMN_LABELS[key] as MessageKey)}
                />
                {t(USER_COLUMN_LABELS[key] as MessageKey)}
              </label>
            ))}
            <Button variant="ghost" size="sm" onClick={resetColumns}>
              {t('admin.users.columns.reset')}
            </Button>
          </div>
        </Popover>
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
      {loadFailed && !loading ? (
        <div>
          <Button variant="outline" size="sm" onClick={reload}>
            {t('admin.users.retry')}
          </Button>
        </div>
      ) : null}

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
                    checked={selectableRowIds.length > 0 && selected.size === selectableRowIds.length}
                    onChange={toggleAll}
                    disabled={selectableRowIds.length === 0}
                    aria-label={t('admin.users.selectAll')}
                  />
                </th>
                {showColumn('name') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.name')}</th>
                ) : null}
                {showColumn('role') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.role')}</th>
                ) : null}
                {showColumn('promoter') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.promoter')}</th>
                ) : null}
                {showColumn('status') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.status')}</th>
                ) : null}
                {showColumn('provider') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t(USER_COLUMN_LABELS.provider as MessageKey)}
                  </th>
                ) : null}
                {showColumn('group') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.group')}</th>
                ) : null}
                {showColumn('email') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.email')}</th>
                ) : null}
                {showColumn('time') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">{t('admin.column.time')}</th>
                ) : null}
                {showColumn('availableMicrocredits') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.column.availableCredits')}
                  </th>
                ) : null}
                {showColumn('reservedMicrocredits') ? (
                  <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                    {t('admin.column.reservedCredits')}
                  </th>
                ) : null}
                <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
                  {t('admin.common.actions')}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => {
                const rowId = String(row.id)
                const isSelected = selected.has(rowId)
                const isDisabled = row.status === 'disabled'
                const account = creditAccounts.get(rowId)
                return (
                  <tr key={rowId} className="h-11 border-b border-line last:border-b-0 hover:bg-raised">
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        checked={isSelected}
                        disabled={isDisabled}
                        onChange={() => toggleSelect(rowId)}
                        aria-label={t('admin.users.selectRow', { name: String(row.name ?? '') })}
                      />
                    </td>
                    {showColumn('name') ? (
                      <td className="max-w-64 truncate px-3 py-2 text-fg">{String(row.name ?? '')}</td>
                    ) : null}
                    {showColumn('role') ? (
                      <td className="px-3 py-2 text-fg">{String(row.role ?? '')}</td>
                    ) : null}
                    {showColumn('promoter') ? (
                      <td className="px-3 py-2 text-fg">
                        {row.isPromoter === true ? t('admin.users.promoterBadge') : '—'}
                      </td>
                    ) : null}
                    {showColumn('status') ? (
                      <td className="px-3 py-2">
                        <StatusBadge status={String(row.status ?? '')} />
                      </td>
                    ) : null}
                    {showColumn('provider') ? (
                      <td className="px-3 py-2 text-fg">{String(row.provider ?? '') || '—'}</td>
                    ) : null}
                    {showColumn('group') ? (
                      <td className="px-3 py-2 text-fg">{String(row.group ?? '')}</td>
                    ) : null}
                    {showColumn('email') ? (
                      <td className="max-w-56 truncate px-3 py-2 text-fg">{String(row.email ?? '')}</td>
                    ) : null}
                    {showColumn('time') ? (
                      <td className="max-w-40 truncate px-3 py-2 text-fg">{String(row.time ?? '')}</td>
                    ) : null}
                    {showColumn('availableMicrocredits') ? (
                      <td className="px-3 py-2 text-fg">{account ? account.availableMicrocredits : '—'}</td>
                    ) : null}
                    {showColumn('reservedMicrocredits') ? (
                      <td className="px-3 py-2 text-fg">{account ? account.reservedMicrocredits : '—'}</td>
                    ) : null}
                    <td className="px-3 py-2">
                      <div className="flex items-center gap-1">
                        <Button variant="ghost" size="sm" onClick={() => setDetailUserId(rowId)}>
                          {t('admin.users.detail')}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => openEdit(row)}>
                          {t('admin.common.edit')}
                        </Button>
                        <Button variant="ghost" size="sm" onClick={() => setAdjustUserId(rowId)}>
                          {t('admin.action.adjustCredit')}
                        </Button>
                        {isDisabled ? (
                          <Button variant="ghost" size="sm" onClick={() => void enableUser(row)}>
                            {t('admin.action.enable')}
                          </Button>
                        ) : (
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => setConfirm({ type: 'single', userId: rowId })}
                          >
                            {t('admin.action.disable')}
                          </Button>
                        )}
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
        selfTarget={
          editor?.mode === 'edit' &&
          isSelfTarget(currentActor, String(editor.row.id ?? ''))
        }
        currentRole={editor?.mode === 'edit' ? String(editor.row.role ?? '') : ''}
        groupOptions={groupOptions}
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

      <CreditAdjustDialog
        open={adjustTarget !== undefined}
        userId={adjustUserId ?? ''}
        userName={adjustTargetName}
        ports={ports}
        onClose={() => setAdjustUserId(null)}
        onSuccess={() => {
          setNotice({ tone: 'info', text: t('admin.users.creditAdjust.success') })
          reload()
        }}
      />

      <UserDetailDrawer
        userId={detailUserId}
        currentActor={currentActor}
        onClose={() => setDetailUserId(null)}
        ports={ports}
      />
    </div>
  )
}
