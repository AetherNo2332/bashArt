import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AdminUserGroupDraft } from '../../model/types'

/**
 * 用户分组编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 *
 * 后端 `SaveGroup` 是全列 UPDATE：草稿必须从当前行带出徽章 / 排序 / 单模型倍率覆盖 /
 * 全渠道等全部真实字段，弹窗每次打开或切换编辑行都按 `initial` 重挂重置（key），
 * 不沿用上一次的残留草稿。编辑态 code 只读（后端也拒绝改 code）。
 * 编辑态显式渠道授权从 `listUserGroupChannels` 读取；读取失败时不提交 `channelIds`，
 * 避免把未知授权覆盖成空集。
 */

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

function rowNumber(row: AdminRow | null, key: string): number {
  const value = row?.[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

function rowBoolean(row: AdminRow | null, key: string): boolean {
  return row?.[key] === true
}

type GrantLoadState = 'idle' | 'loading' | 'ready' | 'failed'

function GroupDialogBody(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  ports: AdminPorts
  onSubmit: (input: AdminUserGroupDraft) => void
  onCancel: () => void
}) {
  const t = useT()
  const editing = props.initial !== null
  const [name, setName] = useState(() => rowString(props.initial, 'name'))
  const [code, setCode] = useState(() => rowString(props.initial, 'code'))
  const [description, setDescription] = useState(() => rowString(props.initial, 'description'))
  const [badgeLabel, setBadgeLabel] = useState(() => rowString(props.initial, 'badgeLabel'))
  const [badgeStyle, setBadgeStyle] = useState(() => rowString(props.initial, 'badgeStyle'))
  const [sortOrder, setSortOrder] = useState(() => rowNumber(props.initial, 'sortOrder'))
  const [ratioBasisPoints, setRatioBasisPoints] = useState(() => rowNumber(props.initial, 'ratioBasisPoints'))
  const [pointsPerUsd, setPointsPerUsd] = useState(() => rowNumber(props.initial, 'pointsPerUsd'))
  const [pointsPerCny, setPointsPerCny] = useState(() => rowNumber(props.initial, 'pointsPerCny'))
  const [allChannels, setAllChannels] = useState(() => rowBoolean(props.initial, 'allChannels'))
  const [modelOverridesJson, setModelOverridesJson] = useState(() =>
    rowString(props.initial, 'modelOverridesJson'),
  )
  const [channels, setChannels] = useState<AdminRow[]>([])
  const [selectedChannels, setSelectedChannels] = useState<string[]>([])
  const [grantState, setGrantState] = useState<GrantLoadState>('idle')
  const [error, setError] = useState<MessageKey | null>(null)

  // 编辑态读取渠道目录与当前显式授权；创建态没有 id，不显示渠道勾选（创建后可在编辑态设置）。
  useEffect(() => {
    if (!props.open || props.initial === null) return
    const groupId = String(props.initial.id ?? '')
    let cancelled = false
    setGrantState('loading')
    void Promise.all([props.ports.listChannels(), props.ports.listUserGroupChannels(groupId)])
      .then(([channelPage, grants]) => {
        if (cancelled) return
        // 渠道目录读轴恒返回分页（真实实现失败即抛错，未接通回退给空页），不返回 null；
        // 只有授权读轴 listUserGroupChannels 可能不可用（读取失败 ≠ 没有授权）。
        if (grants === null) {
          setGrantState('failed')
          return
        }
        setChannels(channelPage.rows)
        setSelectedChannels(grants)
        setGrantState('ready')
      })
      .catch(() => {
        if (!cancelled) setGrantState('failed')
      })
    return () => {
      cancelled = true
    }
  }, [props.open, props.ports, props.initial])

  if (!props.open) return null

  const toggleChannel = (channelId: string) => {
    setSelectedChannels((prev) =>
      prev.includes(channelId) ? prev.filter((id) => id !== channelId) : [...prev, channelId],
    )
  }

  const handleConfirm = () => {
    if (name.trim() === '' || code.trim() === '') {
      setError('admin.error.empty')
      return
    }
    const overrides = modelOverridesJson.trim()
    if (overrides !== '') {
      try {
        if (!Array.isArray(JSON.parse(overrides))) {
          setError('admin.error.json')
          return
        }
      } catch {
        setError('admin.error.json')
        return
      }
    }
    setError(null)
    const draft: AdminUserGroupDraft = {
      code: code.trim(),
      name: name.trim(),
      description: description.trim(),
      badgeLabel: badgeLabel.trim(),
      badgeStyle: badgeStyle.trim(),
      sortOrder,
      ratioBasisPoints,
      pointsPerUsd,
      pointsPerCny,
      allChannels,
      modelOverridesJson: overrides,
    }
    // 仅成功读到现有授权时才把 channelIds 交给写轴；读取失败 / 仍在加载时不改写。
    if (editing && grantState === 'ready') {
      draft.channelIds = [...selectedChannels]
    }
    props.onSubmit(draft)
  }

  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.group.editTitle') : t('admin.dialog.group.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto px-4 pb-2">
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
            disabled={editing}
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
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.groupBadgeLabel')} htmlFor="group-badge-label">
            <Input
              id="group-badge-label"
              value={badgeLabel}
              onChange={(event) => setBadgeLabel(event.target.value)}
              placeholder={t('admin.field.groupBadgeLabel.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.groupBadgeStyle')} htmlFor="group-badge-style">
            <Input
              id="group-badge-style"
              value={badgeStyle}
              onChange={(event) => setBadgeStyle(event.target.value)}
              placeholder={t('admin.field.groupBadgeStyle.placeholder')}
            />
          </FieldRow>
        </div>
        <div className="grid grid-cols-4 gap-3">
          <FieldRow label={t('admin.field.groupSortOrder')}>
            <InputNumber
              value={sortOrder}
              min={0}
              onChange={(next) => setSortOrder(next ?? 0)}
            />
          </FieldRow>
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
        <FieldRow label={t('admin.field.groupModelOverrides')} htmlFor="group-model-overrides">
          <Textarea
            id="group-model-overrides"
            rows={2}
            value={modelOverridesJson}
            onChange={(event) => setModelOverridesJson(event.target.value)}
            placeholder={t('admin.field.groupModelOverrides.placeholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.field.allChannels')}>
          <div className="flex h-9 items-center">
            <Switch checked={allChannels} onCheckedChange={setAllChannels} />
          </div>
        </FieldRow>
        {editing ? (
          <FieldRow label={t('admin.field.groupChannels')}>
            <div className="flex flex-col gap-1.5">
              <span className="text-caption text-muted">{t('admin.field.groupChannelsHint')}</span>
              {grantState === 'failed' ? (
                <p className="text-caption text-muted">{t('admin.field.groupChannelsLoadFailed')}</p>
              ) : grantState === 'ready' && channels.length === 0 ? (
                <p className="text-caption text-muted">{t('admin.field.groupChannelsEmpty')}</p>
              ) : (
                <div className="flex max-h-32 flex-wrap gap-x-3 gap-y-1.5 overflow-y-auto">
                  {channels.map((channel) => {
                    const channelId = String(channel.id ?? '')
                    return (
                      <label key={channelId} className="flex items-center gap-1.5 text-ui text-fg">
                        <input
                          type="checkbox"
                          checked={selectedChannels.includes(channelId)}
                          disabled={grantState !== 'ready'}
                          onChange={() => toggleChannel(channelId)}
                          aria-label={String(channel.name ?? channelId)}
                        />
                        {String(channel.name ?? channelId)}
                      </label>
                    )
                  })}
                </div>
              )}
            </div>
          </FieldRow>
        ) : null}
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}

export function GroupDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  ports: AdminPorts
  onSubmit: (input: AdminUserGroupDraft) => void
  onCancel: () => void
}) {
  if (!props.open) return null
  // 打开 / 切换编辑行都重挂 body，按当前 initial 重新初始化全部草稿字段。
  const draftKey = props.initial === null ? 'create' : `edit:${String(props.initial.id ?? props.initial.code ?? '')}`
  return <GroupDialogBody key={draftKey} {...props} />
}
