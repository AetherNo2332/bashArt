import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import type { AdminConfigData } from '../hooks/use-admin-data'
import type { AdminConfig, AdminRow } from '../model/types'
import { EmptyState } from './controls/empty-state'
import { StatusBadge } from './controls/status-badge'

/**
 * 声明驱动的配置列表：列定义 / 动作从注册表声明派生。
 * 未接入时渲染统一空态；动作按声明禁用，不调用写端口。
 */

function cellValue(row: AdminRow, columnKey: string): AdminRow[string] {
  return row[columnKey] ?? null
}

export function ConfigList(props: { config: AdminConfig; data: AdminConfigData }) {
  const t = useT()
  const columns = props.config.columns ?? []
  const rows = props.data.rows
  const unavailable = props.data.status === 'unavailable'

  const actions = (props.config.actions ?? []).map((action) => (
    <Button
      key={action.key}
      variant={action.variant ?? 'outline'}
      size="sm"
      disabled={action.disabled ?? unavailable}
    >
      {t(action.labelKey as MessageKey)}
    </Button>
  ))

  return (
    <div className="flex flex-col gap-3">
      {actions.length > 0 ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}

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
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
