import { useEffect, useMemo, useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { Notice } from '@/shared/ui/notice'
import { EmptyState } from '@/shared/ui/empty-state'
import type { AccountWriteResult } from '../../model/ports'
import type { ModelDefaultOption, ModelScope, ModelUnit } from '../../model/types'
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

/** 写结果分类 → 文案；未知 kind 与端口异常统一走通用失败文案。 */
const ERROR_KEY: Record<string, MessageKey> = {
  invalid: 'account.models.error.invalid',
  unauthenticated: 'account.models.error.unauthenticated',
  forbidden: 'account.models.error.forbidden',
  conflict: 'account.models.error.conflict',
  unavailable: 'account.models.error.unavailable',
}

const SYSTEM_SCOPE: ModelScope = 'system'

interface NoticeState {
  tone: 'info' | 'danger'
  text: string
}

function ModelCard({
  model,
  capability,
  busy,
  onSelect,
}: {
  model: ModelDefaultOption
  capability: string
  busy: boolean
  onSelect: (capability: string, model: ModelDefaultOption) => void
}) {
  const t = useT()
  const readOnly = model.scope === SYSTEM_SCOPE

  return (
    <button
      type="button"
      aria-pressed={model.selected}
      disabled={readOnly || busy}
      onClick={() => onSelect(capability, model)}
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
 * 模型默认：按能力分组的单选网格。候选来自公共模型目录，选中态来自默认设定端口；
 * 点击写回 user 级默认并刷新列表，system 级默认只读。所有 IO 经注入端口，不直连能力包。
 */
export function ModelsPane({ ports, data }: PaneProps) {
  const t = useT()
  const [models, setModels] = useState(data.models)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState<NoticeState | null>(null)

  useEffect(() => {
    setModels(data.models)
  }, [data.models])

  const groups = useMemo(() => {
    const map = new Map<string, ModelDefaultOption[]>()
    for (const model of models) {
      const list = map.get(model.capability) ?? []
      list.push(model)
      map.set(model.capability, list)
    }
    return [...map.entries()]
  }, [models])

  async function select(capability: string, model: ModelDefaultOption) {
    if (model.scope === SYSTEM_SCOPE || model.selected || busy) return
    setBusy(true)
    try {
      const result: AccountWriteResult = await ports.updateModelDefault(
        capability,
        model.id,
        model.revision,
      )
      if (result.ok) {
        setNotice({ tone: 'info', text: t('account.models.saved') })
        setModels(await ports.getModelDefaults())
      } else {
        setNotice({
          tone: 'danger',
          text: t(ERROR_KEY[result.kind] ?? 'account.models.saveFailed'),
        })
      }
    } catch {
      setNotice({ tone: 'danger', text: t('account.models.saveFailed') })
    } finally {
      setBusy(false)
    }
  }

  if (groups.length === 0) {
    return (
      <SettingsCard title={t('account.models.title')} description={t('account.models.description')}>
        <EmptyState title={t('account.models.empty')} description={t('account.models.emptyHint')} />
      </SettingsCard>
    )
  }

  return (
    <div className="flex flex-col gap-4">
      {notice ? <Notice radius="lg" tone={notice.tone}>{notice.text}</Notice> : null}
      {groups.map(([capability, options]) => (
        <SettingsCard key={capability} title={capability}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {options.map((model) => (
              <ModelCard
                key={model.id}
                model={model}
                capability={capability}
                busy={busy}
                onSelect={select}
              />
            ))}
          </div>
        </SettingsCard>
      ))}
      <p className="text-caption text-muted">{t('account.models.hint')}</p>
    </div>
  )
}
