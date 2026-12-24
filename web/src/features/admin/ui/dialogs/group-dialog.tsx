import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { FieldRow } from '@/shared/ui/field-row'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, AdminUserGroupDraft } from '../../model/types'
import {
  BADGE_STYLE_NONE,
  BADGE_STYLE_SVIP,
  BADGE_STYLE_VIP,
  MAX_GROUP_RATIO_BPS,
  bpsToRatioDecimal,
  creditsToMicro,
  groupChannelWarning,
  microToCredits,
  normalizeBadgeStyle,
  parseOverrideRows,
  ratioDecimalToBps,
  serializeOverrideRows,
} from '../../model/group-pricing'
import type { GroupOverrideRow } from '../../model/group-pricing'

/**
 * 用户分组编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 *
 * 后端 `SaveGroup` 是全列 UPDATE：草稿必须从当前行带出徽章 / 排序 / 单模型倍率覆盖 /
 * 全渠道等全部真实字段，弹窗每次打开或切换编辑行都按 `initial` 重挂重置（key），
 * 不沿用上一次的残留草稿。编辑态 code 只读（后端也拒绝改 code）。
 * 编辑态显式渠道授权从 `listUserGroupChannels` 读取；读取失败时不提交 `channelIds`，
 * 避免把未知授权覆盖成空集。
 *
 * 单位换算（U10）：倍率录入小数（1 = 100%）提交 ×10000；积分录入展示值提交 ×1e6；展示 ÷10000 / ÷1e6。
 * 模型覆盖（U11）走结构化行编辑，组装 `GroupOverrideRow[]` 再序列化 JSON；空列表落 `[]`。
 * 徽章样式（U12）词表选择 none / vip / svip，自由字符串不再下发。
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

const EMPTY_OVERRIDE: GroupOverrideRow = {
  modelKey: '',
  ratioBasisPoints: 0,
  pointsPerUsdMicro: 0,
  pointsPerCnyMicro: 0,
}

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
  const [badgeStyle, setBadgeStyle] = useState(() => normalizeBadgeStyle(rowString(props.initial, 'badgeStyle')))
  const [sortOrder, setSortOrder] = useState(() => rowNumber(props.initial, 'sortOrder'))
  const [ratioBps, setRatioBps] = useState(() => rowNumber(props.initial, 'ratioBasisPoints'))
  const [pointsPerUsdMicro, setPointsPerUsdMicro] = useState(() => rowNumber(props.initial, 'pointsPerUsd'))
  const [pointsPerCnyMicro, setPointsPerCnyMicro] = useState(() => rowNumber(props.initial, 'pointsPerCny'))
  const [allChannels, setAllChannels] = useState(() => rowBoolean(props.initial, 'allChannels'))
  const [rows, setRows] = useState<GroupOverrideRow[]>(
    () => parseOverrideRows(rowString(props.initial, 'modelOverridesJson')) ?? [],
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

  const updateRow = (index: number, patch: Partial<GroupOverrideRow>) => {
    setRows((prev) => prev.map((row, rowIndex) => (rowIndex === index ? { ...row, ...patch } : row)))
  }

  const addRow = () => {
    setRows((prev) => [...prev, { ...EMPTY_OVERRIDE }])
  }

  const removeRow = (index: number) => {
    setRows((prev) => prev.filter((_, rowIndex) => rowIndex !== index))
  }

  const handleConfirm = () => {
    if (name.trim() === '' || code.trim() === '') {
      setError('admin.error.empty')
      return
    }
    // 部分填写的覆盖行：模型标识为空则丢弃；模型标识存在而倍率越界交后端拒绝。
    const kept = rows.filter((row) => row.modelKey !== '')
    const invalid = kept.some(
      (row) =>
        row.ratioBasisPoints < 0 ||
        row.ratioBasisPoints > MAX_GROUP_RATIO_BPS,
    )
    if (invalid) {
      setError('admin.error.invalid')
      return
    }
    setError(null)
    const draft: AdminUserGroupDraft = {
      code: code.trim(),
      name: name.trim(),
      description: description.trim(),
      badgeLabel: badgeLabel.trim(),
      badgeStyle,
      sortOrder,
      ratioBasisPoints: ratioBps,
      pointsPerUsd: pointsPerUsdMicro,
      pointsPerCny: pointsPerCnyMicro,
      allChannels,
      modelOverridesJson: serializeOverrideRows(kept),
    }
    // 仅成功读到现有授权时才把 channelIds 交给写轴；读取失败 / 仍在加载时不改写。
    if (editing && grantState === 'ready') {
      draft.channelIds = [...selectedChannels]
    }
    props.onSubmit(draft)
  }

  const badgeStyleOptions = [
    { value: BADGE_STYLE_NONE, labelKey: 'admin.field.groupBadgeStyle.option.none' },
    { value: BADGE_STYLE_VIP, labelKey: 'admin.field.groupBadgeStyle.option.vip' },
    { value: BADGE_STYLE_SVIP, labelKey: 'admin.field.groupBadgeStyle.option.svip' },
  ].map((option) => ({ value: option.value, label: t(option.labelKey as MessageKey) }))
  const badgePreviewVisible = badgeStyle !== BADGE_STYLE_NONE && badgeLabel.trim() !== ''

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
            <div className="flex items-center gap-2">
              <Select
                aria-label={t('admin.field.groupBadgeStyle')}
                value={badgeStyle}
                onValueChange={setBadgeStyle}
                options={badgeStyleOptions}
              />
              {badgePreviewVisible ? (
                <span className="rounded border border-line bg-surface px-1.5 py-0.5 text-caption text-fg">
                  {badgeLabel.trim()}
                </span>
              ) : null}
            </div>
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
              value={bpsToRatioDecimal(ratioBps)}
              min={0}
              step={0.01}
              onChange={(next) => setRatioBps(next === null ? 0 : ratioDecimalToBps(next))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.pointsPerUsd')}>
            <InputNumber
              value={microToCredits(pointsPerUsdMicro)}
              min={0}
              step={0.01}
              onChange={(next) => setPointsPerUsdMicro(next === null ? 0 : creditsToMicro(next))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.pointsPerCny')}>
            <InputNumber
              value={microToCredits(pointsPerCnyMicro)}
              min={0}
              step={0.01}
              onChange={(next) => setPointsPerCnyMicro(next === null ? 0 : creditsToMicro(next))}
            />
          </FieldRow>
        </div>

        <FieldRow label={t('admin.field.groupModelOverrides')}>
          <div className="flex flex-col gap-2">
            {rows.map((row, index) => (
              <div key={index} className="grid grid-cols-[1fr_1fr_1fr_1fr_auto] items-center gap-2">
                <Input
                  aria-label={t('admin.field.groupOverride.modelKey' as MessageKey)}
                  value={row.modelKey}
                  onChange={(event) => updateRow(index, { modelKey: event.target.value })}
                  placeholder={t('admin.field.groupOverride.modelKey' as MessageKey)}
                />
                <InputNumber
                  aria-label={t('admin.field.groupOverride.ratio' as MessageKey)}
                  value={bpsToRatioDecimal(row.ratioBasisPoints)}
                  min={0}
                  step={0.01}
                  onChange={(next) =>
                    updateRow(index, { ratioBasisPoints: next === null ? 0 : ratioDecimalToBps(next) })
                  }
                />
                <InputNumber
                  aria-label={t('admin.field.groupOverride.usd' as MessageKey)}
                  value={microToCredits(row.pointsPerUsdMicro)}
                  min={0}
                  step={0.01}
                  onChange={(next) =>
                    updateRow(index, { pointsPerUsdMicro: next === null ? 0 : creditsToMicro(next) })
                  }
                />
                <InputNumber
                  aria-label={t('admin.field.groupOverride.cny' as MessageKey)}
                  value={microToCredits(row.pointsPerCnyMicro)}
                  min={0}
                  step={0.01}
                  onChange={(next) =>
                    updateRow(index, { pointsPerCnyMicro: next === null ? 0 : creditsToMicro(next) })
                  }
                />
                <button
                  type="button"
                  aria-label={t('admin.field.groupOverride.remove' as MessageKey)}
                  onClick={() => removeRow(index)}
                  className="text-caption text-danger hover:underline"
                >
                  {t('admin.field.groupOverride.remove' as MessageKey)}
                </button>
              </div>
            ))}
            <button
              type="button"
              aria-label={t('admin.field.groupOverride.add' as MessageKey)}
              onClick={addRow}
              className="self-start text-caption text-brand hover:underline"
            >
              {t('admin.field.groupOverride.add' as MessageKey)}
            </button>
          </div>
        </FieldRow>

        <FieldRow label={t('admin.field.allChannels')}>
          <div className="flex flex-col gap-1">
            <div className="flex h-9 items-center">
              <Switch checked={allChannels} onCheckedChange={setAllChannels} />
            </div>
            {groupChannelWarning(allChannels, selectedChannels) ? (
              <span className="text-caption text-muted">{t('admin.field.groupChannelsNoModels' as MessageKey)}</span>
            ) : null}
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
