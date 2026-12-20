import { useMemo } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import type { ModelDefaultOption, ModelScope, ModelUnit } from '../../model/types'
import { EmptyState } from '@/shared/ui/empty-state'
import { SettingsCard } from '../controls/settings-card'
import type { PaneProps } from './shared'

const SCOPE_LABEL: Record<ModelScope, MessageKey> = {
  system: 'account.models.scope.system',
  custom: 'account.models.scope.custom',
}

const UNIT_LABEL: Record<ModelUnit, MessageKey> = {
  token: 'account.models.unit.token',
  second: 'account.models.unit.second',
  request: 'account.models.unit.request',
}

function ModelCard({ model }: { model: ModelDefaultOption }) {
  const t = useT()
  return (
    <button
      type="button"
      aria-pressed={model.selected}
      disabled
      className={cn(
        'flex flex-col gap-2 rounded-md border border-line-subtle bg-control-surface px-3 py-2 text-left',
        'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:border-line-subtle disabled:hover:bg-control-surface-disabled disabled:hover:border-line-subtle disabled:active:bg-control-surface-disabled disabled:active:border-line-subtle',
        model.selected && 'border-line-strong bg-control-selected-bg',
      )}
    >
      <span className="truncate text-ui text-fg">{model.label}</span>
      <span className="flex flex-wrap items-center gap-1.5">
        <Tag>{t(SCOPE_LABEL[model.scope])}</Tag>
        <Tag>{t(UNIT_LABEL[model.unit])}</Tag>
      </span>
    </button>
  )
}

/**
 * 模型默认：按能力分组的单选网格。模型目录 / 计价依赖 logicalmodel/provider（B-03/B-06），
 * 未接入时为空态；选中态只做快照投影，不写回。
 */
export function ModelsPane({ data }: PaneProps) {
  const t = useT()

  const groups = useMemo(() => {
    const map = new Map<string, ModelDefaultOption[]>()
    for (const model of data.models) {
      const list = map.get(model.capability) ?? []
      list.push(model)
      map.set(model.capability, list)
    }
    return [...map.entries()]
  }, [data.models])

  if (groups.length === 0) {
    return (
      <SettingsCard title={t('account.models.title')} description={t('account.models.description')}>
        <EmptyState title={t('account.models.empty')} description={t('account.models.emptyHint')} />
      </SettingsCard>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      {groups.map(([capability, options]) => (
        <SettingsCard key={capability} title={capability}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {options.map((model) => (
              <ModelCard key={model.id} model={model} />
            ))}
          </div>
        </SettingsCard>
      ))}
      <p className="text-caption text-muted">{t('account.models.hint')}</p>
    </div>
  )
}
