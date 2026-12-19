import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import type { AdminConfigData } from '../hooks/use-admin-data'
import { useAdminAction } from '../hooks/use-admin-action'
import { actionDisabled } from '../model/action'
import type { AdminPorts } from '../model/ports'
import type { AdminConfig, AdminRow } from '../model/types'
import { EmptyState } from './controls/empty-state'
import { Notice } from './controls/notice'
import { StatusBadge } from './controls/status-badge'
import { BannerDialog } from './dialogs/banner-dialog'
import { AnnouncementDialog } from './dialogs/announcement-dialog'
import { ExportReconciliationDialog } from './export-reconciliation-dialog'

/**
 * 声明驱动的配置列表：列定义 / 动作从注册表声明派生。
 * 未接入时渲染统一空态；动作按声明禁用，只有声明了 `intent` 且可用的动作才绑定执行，
 * 执行逻辑全部走 `use-admin-action`（视图不发 IO、不碰下载 API）。
 */

function cellValue(row: AdminRow, columnKey: string): AdminRow[string] {
  return row[columnKey] ?? null
}

export function ConfigList(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  reload: () => void
  now?: () => number
}) {
  const t = useT()
  const columns = props.config.columns ?? []
  const rows = props.data.rows
  const unavailable = props.data.status === 'unavailable'
  const actionApi = useAdminAction(props.ports, { now: props.now, reload: props.reload })

  const headerActions = (props.config.actions ?? []).map((action) => {
    const disabled = actionDisabled(action, unavailable)
    const intent = action.intent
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

  const renderRowActions = (row: AdminRow) =>
    rowActions
      .filter((action) => action.hideWhenStatus !== row.status)
      .map((action) => (
        <Button
          key={action.key}
          variant={action.variant ?? 'outline'}
          size="sm"
          disabled={unavailable}
          onClick={() => actionApi.triggerAction(action, row)}
        >
          {t(action.labelKey as MessageKey)}
        </Button>
      ))

  return (
    <div className="flex flex-col gap-3">
      {headerActions.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">{headerActions}</div>
      ) : null}

      {actionApi.notice ? (
        <Notice tone={actionApi.notice.tone}>{t(actionApi.notice.messageKey)}</Notice>
      ) : null}

      {actionApi.dialog ? (
        <ExportReconciliationDialog
          day={actionApi.dialog.day}
          dayError={actionApi.dialog.dayError}
          submitting={actionApi.dialog.submitting}
          onDayChange={actionApi.setDialogDay}
          onConfirm={actionApi.confirmDialog}
          onCancel={actionApi.cancelDialog}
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

      {actionApi.confirmState ? (
        <ConfirmDialog
          open
          title={
            actionApi.confirmState.intent === 'closeAnnouncement'
              ? t('admin.dialog.announcement.confirmCloseTitle')
              : t('admin.dialog.banner.confirmDeleteTitle')
          }
          description={
            actionApi.confirmState.intent === 'closeAnnouncement'
              ? t('admin.dialog.announcement.confirmCloseBody')
              : t('admin.dialog.banner.confirmDeleteBody')
          }
          confirmLabel={
            actionApi.confirmState.intent === 'closeAnnouncement'
              ? t('admin.common.close')
              : t('admin.common.delete')
          }
          cancelLabel={t('admin.common.cancel')}
          danger
          onConfirm={actionApi.confirmRowAction}
          onCancel={actionApi.cancelDialog}
        />
      ) : null}

      {rows.length === 0 ? (
        <EmptyState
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
                {rowActions.length > 0 ? (
                  <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
                    {t('admin.column.actions')}
                  </th>
                ) : null}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, rowIndex) => (
                <tr key={rowIndex} className="border-b border-line last:border-b-0 hover:bg-raised">
                  {columns.map((column) => {
                    const value = cellValue(row, column.key)
                    const text = value === null ? '' : String(value)
                    return (
                      <td key={column.key} className="max-w-64 truncate px-3 py-2 text-fg">
                        {column.toneKey === 'badge' ? <StatusBadge status={text} /> : text}
                      </td>
                    )
                  })}
                  {rowActions.length > 0 ? (
                    <td className="px-3 py-2">
                      <div className="flex justify-end gap-2">{renderRowActions(row)}</div>
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
