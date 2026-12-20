import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Switch } from '@/shared/ui/switch'
import { FieldRow } from '@/shared/ui/field-row'
import type { AdminRow, AdminUserGroupDraft } from '../../model/types'

/**
 * 用户分组编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 徽章 / 排序 / 单模型倍率覆盖不在本弹窗范围（见 lane 报告后置项）。
 */

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

function rowNumber(row: AdminRow | null, key: string): number {
  const value = row?.[key]
  return typeof value === 'number' ? value : 0
}

function rowBoolean(row: AdminRow | null, key: string): boolean {
  return row?.[key] === true
}

export function GroupDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  onSubmit: (input: AdminUserGroupDraft) => void
  onCancel: () => void
}) {
  const t = useT()
  const [name, setName] = useState(() => rowString(props.initial, 'name'))
  const [code, setCode] = useState(() => rowString(props.initial, 'code'))
  const [description, setDescription] = useState(() => rowString(props.initial, 'description'))
  const [ratioBasisPoints, setRatioBasisPoints] = useState(() => rowNumber(props.initial, 'ratioBasisPoints'))
  const [pointsPerUsd, setPointsPerUsd] = useState(() => rowNumber(props.initial, 'pointsPerUsd'))
  const [pointsPerCny, setPointsPerCny] = useState(() => rowNumber(props.initial, 'pointsPerCny'))
  const [allChannels, setAllChannels] = useState(() => rowBoolean(props.initial, 'allChannels'))
  const [error, setError] = useState<MessageKey | null>(null)

  if (!props.open) return null

  const handleConfirm = () => {
    if (name.trim() === '' || code.trim() === '') {
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSubmit({
      code: code.trim(),
      name: name.trim(),
      description: description.trim(),
      ratioBasisPoints,
      pointsPerUsd,
      pointsPerCny,
      allChannels,
    })
  }

  const editing = props.initial !== null
  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.group.editTitle') : t('admin.dialog.group.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.field.groupName')} htmlFor="group-name">
          <Input
            id="group-name"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder={t('admin.field.name.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.groupCode')} htmlFor="group-code">
          <Input
            id="group-code"
            value={code}
            onChange={(event) => setCode(event.target.value)}
            placeholder={t('admin.field.groupCode.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.groupDescription')} htmlFor="group-description">
          <Input
            id="group-description"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            placeholder={t('admin.field.groupDescription.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-3 gap-3">
          <FieldRow label={t('admin.field.ratioBasisPoints')}>
            <InputNumber
              value={ratioBasisPoints}
              min={0}
              onChange={(next) => setRatioBasisPoints(next ?? 0)}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.pointsPerUsd')}>
            <InputNumber
              value={pointsPerUsd}
              min={0}
              onChange={(next) => setPointsPerUsd(next ?? 0)}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.pointsPerCny')}>
            <InputNumber
              value={pointsPerCny}
              min={0}
              onChange={(next) => setPointsPerCny(next ?? 0)}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.allChannels')}>
          <div className="flex h-9 items-center">
            <Switch checked={allChannels} onCheckedChange={setAllChannels} />
          </div>
        </FieldRow>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
