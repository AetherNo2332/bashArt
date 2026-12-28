import { Fragment, useRef, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { useAdminAction } from '../hooks/use-admin-action'
import { actionDisabled } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type { AdminActionIntent, AdminConfig, AdminRow } from '../model/types'
import { DetailDrawer } from './detail-drawer'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { StatusBadge } from './controls/status-badge'
import { BannerDialog } from './dialogs/banner-dialog'
import { GroupDialog } from './dialogs/group-dialog'
import { AnnouncementDialog } from './dialogs/announcement-dialog'
import { ChannelDialog } from './dialogs/channel-dialog'
import { RedeemBatchDialog } from './dialogs/redeem-batch-dialog'
import { ResolveDialog } from './dialogs/resolve-dialog'
import { BulkResolveDialog } from './dialogs/bulk-resolve-dialog'
import { GrantDialog } from './dialogs/grant-dialog'
import { PaymentOrderDialog } from './dialogs/payment-order-dialog'
import { ReconcileDialog } from './dialogs/reconcile-dialog'
import { UpstreamImportDialog } from './upstream-import-dialog'

/**
 * 声明驱动的配置列表：列定义 / 动作从注册表声明派生。
 * 未接入时渲染统一空态；动作按声明禁用，只有声明了 `intent` 且可用的动作才绑定执行，
 * 执行逻辑全部走 `use-admin-action`（视图不发 IO、不碰下载 API）。
 */

/** 行内直接执行意图（走 triggerRowAction；其余行内意图走 triggerAction → 确认 / 弹窗）。 */
const CHANNEL_MODEL_ROW_INTENTS: readonly AdminActionIntent[] = [
  'toggleChannelModel',
  'probeChannelModel',
  'reorderChannelUp',
  'reorderChannelDown',
  'fetchUpstream',
  // 逻辑模型目录：编辑直接打开编辑器弹窗。
  'editLogicalModel',
]

/** 分页档位（固定 20 / 50 / 100；与渠道工作区分页一致）。 */
const PAGE_SIZES = ['20', '50', '100'] as const

/** 邮件日志统计概览项：静态映射文案 key，禁止模板串拼接（G9）。 */
const MAIL_LOG_STAT_ITEMS = [
  { key: 'sent', labelKey: 'admin.mail.stats.sent' },
  { key: 'failed', labelKey: 'admin.mail.stats.failed' },
  { key: 'skipped', labelKey: 'admin.mail.stats.skipped' },
] as const

function cellValue(row: AdminRow, columnKey: string): AdminRow[string] {
  return row[columnKey] ?? null
}

/** 行内动作按钮文案：仅启停按当前状态切换启用 / 禁用标签，其余沿用声明文案。 */
function rowActionLabel(actionKey: string, row: AdminRow, declared: MessageKey): MessageKey {
  if (actionKey === 'toggle') {
    return row.status === true ? 'admin.action.disable' : 'admin.action.enable'
  }
  return declared
}

/** 删除 / 关闭确认弹窗标题：按 intent 取对应文案。 */
function confirmTitle(intent: AdminActionIntent): MessageKey {
  switch (intent) {
    case 'closeAnnouncement':
      return 'admin.dialog.announcement.confirmCloseTitle'
    case 'deleteBanner':
      return 'admin.dialog.banner.confirmDeleteTitle'
    case 'deleteUserGroup':
      return 'admin.dialog.group.confirmDeleteTitle'
    case 'deleteChannel':
      return 'admin.dialog.channel.confirmDeleteTitle'
    case 'deleteChannelModel':
      return 'admin.dialog.channelModel.confirmDeleteTitle'
    case 'archiveLogicalModel':
      return 'admin.dialog.logicalModel.confirmDeleteTitle'
    case 'disableRedemptionBatch':
    case 'disableRedemptionCode':
      return 'admin.redeem.confirm.title'
    default:
      return 'admin.common.delete'
  }
}

/** 删除 / 关闭确认弹窗正文：按 intent 取对应文案。 */
function confirmDescription(intent: AdminActionIntent): MessageKey {
  switch (intent) {
    case 'closeAnnouncement':
      return 'admin.dialog.announcement.confirmCloseBody'
    case 'deleteBanner':
      return 'admin.dialog.banner.confirmDeleteBody'
    case 'deleteUserGroup':
      return 'admin.dialog.group.confirmDeleteBody'
    case 'deleteChannel':
      return 'admin.dialog.channel.confirmDeleteBody'
    case 'deleteChannelModel':
      return 'admin.dialog.channelModel.confirmDeleteBody'
    case 'archiveLogicalModel':
      return 'admin.dialog.logicalModel.confirmDeleteBody'
    case 'disableRedemptionBatch':
    case 'disableRedemptionCode':
      return 'admin.redeem.confirm.body'
    default:
      return 'admin.dialog.banner.confirmDeleteBody'
  }
}

export function ConfigList(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  reload?: () => void
  now?: () => number
  onReload?: () => void
}) {
  const t = useT()
  const columns = props.config.columns ?? []
  const rows = props.data.rows
  const unavailable = props.data.status === 'unavailable'
  const target: 'channel' | 'model' = props.config.port === 'listChannels' ? 'channel' : 'model'
  const onReload = props.onReload ?? props.reload
  const actionApi = useAdminAction(props.ports, { now: props.now, onReload })
  const [selected, setSelected] = useState<AdminRow | null>(null)
  // 工具栏只有一个导入动作，用单个 ref 承载隐藏文件选择器。
  const importFileRef = useRef<HTMLInputElement>(null)
  const hasDetail = props.config.detail !== undefined

  // 声明式筛选条：仅在控制器提供回写回调时渲染（夹具 / 只读空态不挂交互控件）。
  const declaredFilters = props.config.filters ?? []
  const activeFilters = props.data.filters ?? {}
  const hasFilterBar = declaredFilters.length > 0 && props.data.setFilter !== undefined

  // 声明式分页器：总条数 > 0 且控制器提供回写回调时渲染。
  const pageSize = props.data.pageSize ?? 20
  const total = props.data.total
  const page = props.data.page ?? 1
  const pageCount = Math.max(1, Math.ceil(total / pageSize))
  const currentPage = Math.min(page, pageCount)
  const hasPager = props.data.setPage !== undefined && total > 0

  // 统计快照（邮件日志 last_24h）：只在有键且至少一项 > 0 时展示，零值不刷屏。
  const stats = props.config.port === 'listEmailLogs' ? props.data.stats : undefined
  const hasStats =
    stats !== undefined &&
    Object.keys(stats).length > 0 &&
    Object.values(stats).some((value) => value > 0)

  const toolbarActions = (props.config.actions ?? []).map((action) => {
    const disabled = actionDisabled(action, unavailable)
    const intent = action.intent
    // 配置文件导入：按钮点击触发隐藏文件选择器，选中后把 File 交给 controller。
    if (intent === 'importChannelsConfig') {
      return (
        <Fragment key={action.key}>
          <input
            ref={importFileRef}
            type="file"
            accept="application/json,.json"
            style={{ display: 'none' }}
            onChange={(event) => {
              const file = event.target.files?.[0]
              if (file !== undefined) void actionApi.importChannelsConfigFile(file)
              // 清空以便重复选择同一文件仍触发 change。
              event.target.value = ''
            }}
          />
          <Button
            variant={action.variant ?? 'outline'}
            size="sm"
            disabled={disabled}
            onClick={disabled ? undefined : () => importFileRef.current?.click()}
          >
            {t(action.labelKey as MessageKey)}
          </Button>
        </Fragment>
      )
    }
    return (
      <Button
        key={action.key}
        variant={action.variant ?? 'outline'}
        size="sm"
        disabled={disabled}
        onClick={
          intent !== undefined && !disabled ? () => actionApi.triggerAction(action) : undefined
        }
      >
        {t(action.labelKey as MessageKey)}
      </Button>
    )
  })

  const rowActions = props.config.rowActions ?? []
  const hasRowActions = rowActions.length > 0

  const renderRowActions = (row: AdminRow) =>
    rowActions
      .filter((action) => {
        if (action.hideWhenStatus === row.status) return false
        if (
          action.showWhenStatus !== undefined &&
          (typeof row.status !== 'string' || !action.showWhenStatus.includes(row.status))
        ) {
          return false
        }
        return true
      })
      .map((action) => {
        const disabled = actionDisabled(action, unavailable)
        const intent = action.intent
        const labelKey = CHANNEL_MODEL_ROW_INTENTS.includes(intent)
          ? rowActionLabel(action.key, row, action.labelKey as MessageKey)
          : action.labelKey
        return (
          <Button
            key={action.key}
            variant={action.variant ?? 'outline'}
            size="sm"
            disabled={disabled}
            onClick={
              intent !== undefined && !disabled
                ? () => {
                    if (CHANNEL_MODEL_ROW_INTENTS.includes(intent)) {
                      actionApi.triggerRowAction(action, row, rows, target)
                    } else {
                      actionApi.triggerAction(action, row)
                    }
                  }
                : undefined
            }
          >
            {t(labelKey as MessageKey)}
          </Button>
        )
      })

  return (
    <div className="flex flex-col gap-3">
      {hasStats && stats ? (
        <div className="flex flex-wrap items-center gap-3">
          {MAIL_LOG_STAT_ITEMS.map((item) => (
            <span key={item.key} className="text-caption text-muted">
              {t(item.labelKey as MessageKey)}{' '}
              <span className="tabular-nums font-semibold text-fg">{stats[item.key] ?? 0}</span>
            </span>
          ))}
        </div>
      ) : null}
      {hasStats && stats && (stats.failed ?? 0) > 0 ? (
        <Notice tone="warning">{t('admin.mail.logs.failureAlert')}</Notice>
      ) : null}

      {hasFilterBar ? (
        <div className="flex flex-wrap items-center gap-2">
          {declaredFilters.map((filter) => {
            const value = activeFilters[filter.key] ?? ''
            if (filter.kind === 'select') {
              return (
                <Select
                  key={filter.key}
                  aria-label={t(filter.labelKey as MessageKey)}
                  value={value}
                  options={(filter.options ?? []).map((option) => ({
                    value: option.value,
                    label: t(option.labelKey as MessageKey),
                  }))}
                  placeholder={t('admin.filter.all')}
                  onValueChange={(next) => props.data.setFilter?.(filter.key, next)}
                />
              )
            }
            return (
              <Input
                key={filter.key}
                aria-label={t(filter.labelKey as MessageKey)}
                value={value}
                placeholder={filter.placeholderKey ? t(filter.placeholderKey as MessageKey) : undefined}
                onChange={(event) => props.data.setFilter?.(filter.key, event.target.value)}
              />
            )
          })}
          {Object.keys(activeFilters).length > 0 ? (
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                declaredFilters.forEach((filter) => props.data.setFilter?.(filter.key, ''))
              }
            >
              {t('admin.list.clearFilters')}
            </Button>
          ) : null}
        </div>
      ) : null}

      {toolbarActions.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">{toolbarActions}</div>
      ) : null}

      {actionApi.notice ? (
        <Notice tone={actionApi.notice.tone}>
          {t(actionApi.notice.messageKey, actionApi.notice.params)}
          {actionApi.notice.detail ? `: ${actionApi.notice.detail}` : ''}
          {actionApi.notice.details && actionApi.notice.details.length > 0 ? (
            <ul className="mt-1 list-disc space-y-0.5 pl-4">
              {actionApi.notice.details.map((item, index) => (
                <li key={`${index}-${item}`}>{item}</li>
              ))}
            </ul>
          ) : null}
        </Notice>
      ) : null}

      {actionApi.importDialog ? (
        <UpstreamImportDialog
          candidates={actionApi.importDialog.candidates}
          selected={actionApi.importDialog.selected}
          submitting={actionApi.importDialog.submitting}
          error={actionApi.importDialog.error}
          onToggle={actionApi.toggleCandidate}
          onConfirm={actionApi.confirmImport}
          onCancel={actionApi.cancelImport}
        />
      ) : null}

      {actionApi.reconcileDialog ? (
        <ReconcileDialog
          state={actionApi.reconcileDialog}
          onDayChange={actionApi.setReconcileDay}
          onConfirm={actionApi.confirmReconcile}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}

      {actionApi.orderDialog ? (
        <PaymentOrderDialog
          state={actionApi.orderDialog}
          onConfirm={actionApi.confirmOrderAction}
          onCancel={actionApi.cancelDialog}
          onReasonChange={actionApi.setOrderReason}
        />
      ) : null}

      <AnnouncementDialog
        open={actionApi.announcementDialog !== null}
        initial={actionApi.announcementDialog?.row ?? null}
        submitting={actionApi.announcementDialog?.submitting ?? false}
        onSubmit={actionApi.submitAnnouncement}
        onCancel={actionApi.cancelDialog}
      />

      <BannerDialog
        open={actionApi.bannerDialog !== null}
        initial={actionApi.bannerDialog?.row ?? null}
        submitting={actionApi.bannerDialog?.submitting ?? false}
        onSubmit={actionApi.submitBanner}
        onCancel={actionApi.cancelDialog}
      />

<GroupDialog
        open={actionApi.groupDialog !== null}
        initial={actionApi.groupDialog?.row ?? null}
        submitting={actionApi.groupDialog?.submitting ?? false}
        ports={props.ports}
        onSubmit={actionApi.submitGroup}
        onCancel={actionApi.cancelDialog}
      />

      <ChannelDialog
        open={actionApi.channelDialog !== null}
        initial={actionApi.channelDialog?.row ?? null}
        submitting={actionApi.channelDialog?.submitting ?? false}
        onSubmit={actionApi.submitChannel}
        onCancel={actionApi.cancelDialog}
      />

      {actionApi.createBatchDialog ? (
        <RedeemBatchDialog
          state={actionApi.createBatchDialog}
          onSubmit={actionApi.submitCreateBatch}
          onCancel={actionApi.cancelDialog}
          onDismissResult={actionApi.dismissCreateBatchResult}
        />
      ) : null}

      {actionApi.resolveDialog ? (
        <ResolveDialog
          state={actionApi.resolveDialog}
          onSubmit={actionApi.submitResolve}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}

      {actionApi.bulkDialog ? (
        <BulkResolveDialog
          state={actionApi.bulkDialog}
          rows={rows}
          onSubmit={actionApi.submitBulk}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}

      {actionApi.grantDialog ? (
        <GrantDialog
          state={actionApi.grantDialog}
          onSubmit={actionApi.submitGrant}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}

      {actionApi.confirmState ? (
        <ConfirmDialog
          open
          title={t(confirmTitle(actionApi.confirmState.intent))}
description={t(confirmDescription(actionApi.confirmState.intent))}
          confirmLabel={
            actionApi.confirmState.intent === 'closeAnnouncement'
              ? t('admin.common.close')
              : actionApi.confirmState.intent === 'disableRedemptionBatch' ||
                  actionApi.confirmState.intent === 'disableRedemptionCode'
                ? t('admin.action.disable')
                : t('admin.common.delete')
          }
          cancelLabel={t('admin.common.cancel')}
          danger
          onConfirm={actionApi.confirmRowAction}
          onCancel={actionApi.cancelDialog}
        >
          {actionApi.confirmState.intent === 'disableRedemptionBatch' ||
          actionApi.confirmState.intent === 'disableRedemptionCode' ? (
            <div className="px-4 pb-4">
              <Input
                value={actionApi.confirmState.note ?? ''}
                placeholder={t('admin.redeem.confirm.notePlaceholder')}
                onChange={(event) => actionApi.setConfirmNote(event.target.value)}
              />
            </div>
          ) : null}
        </ConfirmDialog>
      ) : null}

      {rows.length === 0 ? (
        <EmptyState variant="prominent"
          title={t('admin.common.emptyTitle')}
          description={t('admin.common.emptyHint')}
        />
      ) : (
        <div className="overflow-x-auto rounded-md border border-line bg-surface">
          <table className="w-full border-collapse text-ui">
            <thead>
              <tr className="border-b border-line bg-raised">
                {columns.map((column) => (
                  <th
                    key={column.key}
                    className="px-3 py-2 text-left text-caption font-semibold text-muted"
                  >
                    {t(column.labelKey as MessageKey)}
                  </th>
                ))}
                {hasRowActions ? (
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.column.actions')}
                  </th>
                ) : null}
                {hasDetail ? (
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted"> </th>
                ) : null}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, rowIndex) => (
                <tr
                  key={String(row.id ?? rowIndex)}
                  className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
                >
                  {columns.map((column) => {
                    const value = cellValue(row, column.key)
                    const text = value === null ? '' : String(value)
                    return (
                      <td key={column.key} className="max-w-64 truncate px-3 py-2 text-fg">
                        {column.toneKey === 'badge' ? <StatusBadge status={text} /> : text}
                      </td>
                    )
                  })}
                  {hasRowActions ? (
                    <td className="px-3 py-2">
                      <div className="flex justify-end gap-1.5">{renderRowActions(row)}</div>
                    </td>
                  ) : null}
                  {hasDetail ? (
                    <td className="px-3 py-2 text-right">
                      <Button variant="ghost" size="sm" onClick={() => setSelected(row)}>
                        {t('admin.detail.view')}
                      </Button>
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {hasPager ? (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-3 py-2 text-caption text-muted">
          <span className="tabular-nums">
            {t('admin.list.pageOf', { page: String(currentPage), total: String(pageCount) })}
          </span>
          <div className="flex items-center gap-2">
            <Select
              className="w-28"
              aria-label={t('admin.list.pageSize')}
              value={String(pageSize)}
              options={PAGE_SIZES.map((size) => ({ value: size, label: size }))}
              onValueChange={(next) => {
                props.data.setPageSize?.(Number(next))
                props.data.setPage?.(1)
              }}
            />
            <Button
              variant="ghost"
              size="icon-sm"
              disabled={currentPage <= 1}
              aria-label={t('admin.list.pagePrev')}
              onClick={() => props.data.setPage?.(currentPage - 1)}
            >
              <ChevronLeft className="size-4" />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              disabled={currentPage >= pageCount}
              aria-label={t('admin.list.pageNext')}
              onClick={() => props.data.setPage?.(currentPage + 1)}
            >
              <ChevronRight className="size-4" />
            </Button>
          </div>
        </div>
      ) : null}

      {hasDetail && selected !== null ? (
        <DetailDrawer
          config={props.config}
          parentRow={selected}
          ports={props.ports}
          action={actionApi}
          onClose={() => setSelected(null)}
          onChanged={() => props.data.reload?.()}
        />
      ) : null}
    </div>
  )
}
