import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Switch } from '@/shared/ui/switch'
import type {
  DefaultsBodyReason,
  DefaultsBudgetView,
  SkillDetailMap,
} from '../model/skill-curation-budget'
import { initialVersionChoiceId } from '../model/skill-curation-options'
import type { AdminAgentSkillDefaultItem } from '../model/types'
import { StatusBadge } from './controls/status-badge'
import { SkillVersionSelect } from './skill-version-select'

type Translate = ReturnType<typeof useT>

/** Short status label under a draft row's char column when the body is unknown. */
function bodyReasonText(t: Translate, reason: DefaultsBodyReason): string {
  switch (reason) {
    case 'historical-version':
      return t('admin.skillCuration.defaults.chars.historical')
    case 'missing-detail':
      return t('admin.skillCuration.defaults.chars.missing')
    case 'loading':
      return t('admin.skillCuration.defaults.chars.loading')
    case 'no-version-info':
      return t('admin.skillCuration.defaults.chars.noVersion')
    case 'no-entry-file':
      return t('admin.skillCuration.defaults.chars.noEntry')
    case 'dangling':
      return t('admin.skillCuration.defaults.chars.dangling')
    default:
      return t('admin.skillCuration.defaults.chars.unknown')
  }
}

export interface SkillDefaultsTableProps {
  items: readonly AdminAgentSkillDefaultItem[]
  skillDetails: SkillDetailMap
  budget: DefaultsBudgetView
  onToggle: (skillId: string, enabled: boolean) => void
  onMove: (index: number, delta: -1 | 1) => void
  onRemove: (skillId: string) => void
  onVersionChange: (skillId: string, versionId: string) => void
}

/**
 * Draft table for Agent default skills: per-row version repin, status, entry
 * body chars, token estimate, enable toggle, reorder and delete. All numbers
 * come from the pure budget projection; this component only renders them.
 */
export function SkillDefaultsTable(props: SkillDefaultsTableProps) {
  const t = useT()
  return (
    <div className="overflow-x-auto rounded-md border border-line bg-surface">
      <table className="w-full border-collapse text-ui">
        <thead>
          <tr className="border-b border-line bg-raised">
            <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
              {t('admin.skillCuration.field.skillId')}
            </th>
            <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
              {t('admin.skillCuration.defaults.column.version')}
            </th>
            <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
              {t('admin.column.status')}
            </th>
            <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
              {t('admin.skillCuration.defaults.column.chars')}
            </th>
            <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
              {t('admin.skillCuration.defaults.stats.tokens')}
            </th>
            <th className="px-3 py-2 text-left text-caption font-semibold text-muted">
              {t('admin.field.enabled')}
            </th>
            <th className="px-3 py-2 text-right text-caption font-semibold text-muted">
              {t('admin.common.actions')}
            </th>
          </tr>
        </thead>
        <tbody>
          {props.items.map((item, idx) => {
            const detailSnapshot = props.skillDetails[item.skillId]
            const detail = detailSnapshot?.status === 'ready' ? detailSnapshot.detail : null
            const itemBudget = props.budget.items[item.skillId]
            const chars = itemBudget ? itemBudget.chars : null
            const tokens = itemBudget ? itemBudget.tokens : item.estimatedTokens
            const reason = itemBudget ? itemBudget.reason : 'loading'
            const versionValue = detail
              ? item.versionId.trim() || initialVersionChoiceId(detail)
              : item.versionId
            return (
              <tr
                key={item.skillId}
                data-default-row={item.skillId}
                data-default-version={item.versionId}
                data-default-enabled={item.enabled ? 'true' : 'false'}
                data-default-body-reason={reason}
                data-default-tokens={String(tokens)}
                className="h-11 border-b border-line last:border-b-0 hover:bg-raised"
              >
                <td className="px-3 py-2">
                  <div className="flex flex-col">
                    <span className="font-mono text-caption text-fg">{item.skillId}</span>
                    {item.skillName ? (
                      <span className="text-caption text-muted">{item.skillName}</span>
                    ) : null}
                  </div>
                </td>
                <td className="px-3 py-2">
                  {detail ? (
                    <SkillVersionSelect
                      name={`row-${item.skillId}`}
                      className="relative min-w-36"
                      detail={detail}
                      value={versionValue}
                      onChange={(next) => props.onVersionChange(item.skillId, next)}
                      ariaLabel={t('admin.skillCuration.version.label')}
                      placeholder={t('admin.skillCuration.version.unpinned')}
                    />
                  ) : (
                    <span className="font-mono text-caption text-muted">
                      {item.versionId || t('admin.skillCuration.version.unpinned')}
                    </span>
                  )}
                </td>
                <td className="px-3 py-2">
                  {item.dangling ? (
                    <StatusBadge status="dangling" />
                  ) : (
                    <StatusBadge status={item.skillStatus || 'ok'} />
                  )}
                </td>
                <td
                  className="px-3 py-2 text-right text-caption text-fg"
                  data-default-chars={chars === null ? 'unknown' : String(chars)}
                  data-default-body-reason={reason}
                >
                  {chars === null ? (
                    <div className="flex flex-col items-end">
                      <span>{t('admin.skillCuration.defaults.chars.unknown')}</span>
                      <span className="text-caption text-muted">
                        {bodyReasonText(t, reason)}
                      </span>
                    </div>
                  ) : (
                    <div className="flex flex-col items-end">
                      <span>{chars}</span>
                      {itemBudget?.entryPath ? (
                        <span className="text-caption text-muted">{itemBudget.entryPath}</span>
                      ) : null}
                    </div>
                  )}
                </td>
                <td
                  className="px-3 py-2 text-right text-caption text-fg"
                  data-default-tokens={String(tokens)}
                  data-default-server-tokens={String(item.estimatedTokens)}
                >
                  <div className="flex flex-col items-end">
                    <span>{tokens}</span>
                    {item.estimatedTokens > 0 ? (
                      <span className="text-caption text-muted">
                        {t('admin.skillCuration.defaults.tokensServer', {
                          tokens: item.estimatedTokens,
                        })}
                      </span>
                    ) : null}
                  </div>
                </td>
                <td className="px-3 py-2">
                  <Switch
                    checked={item.enabled}
                    onCheckedChange={(checked) => props.onToggle(item.skillId, checked)}
                  />
                </td>
                <td className="px-3 py-2">
                  <div className="flex justify-end gap-1">
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={idx === 0}
                      onClick={() => props.onMove(idx, -1)}
                    >
                      {t('admin.action.moveUp')}
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={idx === props.items.length - 1}
                      onClick={() => props.onMove(idx, 1)}
                    >
                      {t('admin.action.moveDown')}
                    </Button>
                    <Button
                      variant="danger"
                      size="sm"
                      onClick={() => props.onRemove(item.skillId)}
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
  )
}
