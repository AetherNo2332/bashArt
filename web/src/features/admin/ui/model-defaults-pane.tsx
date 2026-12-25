import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Tag } from '@/shared/ui/tag'
import { useModelDefaults } from '../hooks/use-model-defaults'
import type { AdminPorts } from '../model/ports'
import { slotSelectOptions, type ModelDefaultFieldError } from '../model/model-defaults-form'
import type { AdminModelDefaultsView } from '../model/types'

/**
 * 系统默认模型管理面（logicalmodel 能力包，`/admin/model-defaults` 的 system 作用域）：
 * 按 capability 槽位读取 / 编辑默认模型，逐槽位 revision-CAS 保存。
 *
 * 槽位轴由「已存默认行 ∪ 启用模型候选」派生（不手写 capability 清单）；
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼 wire。后端没有重置端点，故不提供恢复默认。
 */

const ERROR_KEY: Record<ModelDefaultFieldError, MessageKey> = {
  empty: 'admin.modelDefaults.error.empty',
  notSelectable: 'admin.modelDefaults.error.notSelectable',
}

function SlotRow(props: {
  view: AdminModelDefaultsView
  capability: string
  revision: number
  value: string
  error: ModelDefaultFieldError | undefined
  saving: boolean
  locked: boolean
  dirty: boolean
  onChange: (modelId: string) => void
  onSave: () => void
}) {
  const t = useT()
  const options = slotSelectOptions(props.view, props.capability, props.value)
  const errorId = 'md-' + props.capability + '-error'

  return (
    <div className="flex flex-col gap-2 border-b border-line-subtle pb-3 last:border-b-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-2">
        <Tag tone="default">{props.capability}</Tag>
        <div className="min-w-0 flex-1">
          <Select
            value={props.value === '' ? undefined : props.value}
            options={options}
            placeholder={t('admin.modelDefaults.picker.placeholder')}
            disabled={props.locked || options.length === 0}
            aria-label={props.capability}
            onValueChange={props.onChange}
          />
        </div>
        <Tag tone="default">
          {t('admin.modelDefaults.slot.revision', { revision: String(props.revision) })}
        </Tag>
        <Button
          variant="outline"
          size="sm"
          disabled={props.locked || !props.dirty || props.error !== undefined}
          onClick={props.onSave}
        >
          {props.saving ? t('admin.modelDefaults.saving') : t('admin.modelDefaults.save')}
        </Button>
      </div>
      {options.length === 0 ? (
        <p className="text-caption text-muted">{t('admin.modelDefaults.error.noOptions')}</p>
      ) : null}
      {props.error ? (
        <p id={errorId} className="text-caption text-danger">
          {t(ERROR_KEY[props.error])}
        </p>
      ) : null}
    </div>
  )
}

export function ModelDefaultsPane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = useModelDefaults(props.ports)
  const { status, view, slots, dirty, errors, savingCapability, notice } = ctrl

  if (status === 'loading' || status === 'unavailable' || view === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.modelDefaults.unavailable')}
        description={t('admin.modelDefaults.description')}
      />
    )
  }

  const locked = savingCapability !== null

  return (
    <div className="flex flex-col gap-4">
      <Notice tone="info">{t('admin.modelDefaults.hint.system')}</Notice>

      <div className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <p className="text-caption font-semibold text-muted">{t('admin.modelDefaults.section.slots')}</p>
        {slots.length === 0 ? (
          <p className="text-caption text-muted">{t('admin.modelDefaults.empty')}</p>
        ) : (
          slots.map((slot) => (
            <SlotRow
              key={slot.capability}
              view={view}
              capability={slot.capability}
              revision={slot.revision}
              value={ctrl.draft[slot.capability] ?? ''}
              error={errors[slot.capability]}
              saving={savingCapability === slot.capability}
              locked={locked}
              dirty={ctrl.dirtyCapabilities.includes(slot.capability)}
              onChange={(modelId) => ctrl.patch(slot.capability, modelId)}
              onSave={() => ctrl.save(slot.capability)}
            />
          ))
        )}
      </div>

      {notice ? (
        <Notice tone={notice.tone}>
          {t(notice.messageKey, notice.params)}
          {notice.detail ? ': ' + notice.detail : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('admin.modelDefaults.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="ghost" size="sm" disabled={locked} onClick={ctrl.reload}>
          {t('admin.modelDefaults.retry')}
        </Button>
      </div>
    </div>
  )
}
