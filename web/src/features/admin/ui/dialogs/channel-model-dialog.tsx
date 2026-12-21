import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import { FieldRow } from '@/shared/ui/field-row'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import { ProtocolSelect } from '../protocol-select'
import type { AdminPorts } from '../../model/ports'
import type { AdminRow, ChannelModelWriteInput } from '../../model/types'

/**
 * 渠道模型编辑器弹窗（新建 / 编辑共用）。纯展示 + 回调；不直接发 IO，提交态与端口调用由 hook 注入。
 * 渠道下拉来自 `listChannels`；定价 / 能力 / 标签字段随快照行预填。
 */

function rowString(row: AdminRow | null, key: string): string {
  const value = row?.[key]
  return typeof value === 'string' ? value : ''
}

function rowNumber(row: AdminRow | null, key: string, fallback: number): number {
  const value = row?.[key]
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

function rowBool(row: AdminRow | null, key: string, fallback: boolean): boolean {
  const value = row?.[key]
  return typeof value === 'boolean' ? value : fallback
}

export function ChannelModelDialog(props: {
  open: boolean
  initial: AdminRow | null
  submitting: boolean
  ports: AdminPorts
  /** 协议目录；由集成者从 capabilities/protocol 查出后传入，默认空数组。 */
  protocols?: readonly ProtocolMetadataDTO[]
  onSubmit: (input: ChannelModelWriteInput) => void
  onCancel: () => void
}) {
  const t = useT()
  const editing = props.initial !== null
  const [channels, setChannels] = useState<AdminRow[]>([])
  const [channelId, setChannelId] = useState(() => rowString(props.initial, 'channelId'))
  const [modelKey, setModelKey] = useState(() => rowString(props.initial, 'modelKey'))
  const [providerModelKey, setProviderModelKey] = useState(() => rowString(props.initial, 'providerModelKey'))
  const [displayName, setDisplayName] = useState(() => rowString(props.initial, 'name') || rowString(props.initial, 'displayName'))
  const [channelLabel, setChannelLabel] = useState(() => rowString(props.initial, 'channelLabel'))
  const [tagsJson, setTagsJson] = useState(() => rowString(props.initial, 'tagsJson'))
  const [description, setDescription] = useState(() => rowString(props.initial, 'description'))
  const [sortOrder, setSortOrder] = useState(() => rowNumber(props.initial, 'sortOrder', 0))
  const [icon, setIcon] = useState(() => rowString(props.initial, 'icon'))
  const [capability, setCapability] = useState(() => rowString(props.initial, 'scope') || rowString(props.initial, 'capability'))
  const [protocol, setProtocol] = useState(() => rowString(props.initial, 'protocol'))
  const [billingMode, setBillingMode] = useState(() => rowString(props.initial, 'billingMode'))
  const [unitPrice, setUnitPrice] = useState(() => rowNumber(props.initial, 'unitPriceMicrocredits', 0))
  const [inputPrice, setInputPrice] = useState(() => rowNumber(props.initial, 'inputTokenPriceMicrocredits', 0))
  const [outputPrice, setOutputPrice] = useState(() => rowNumber(props.initial, 'outputTokenPriceMicrocredits', 0))
  const [cachedPrice, setCachedPrice] = useState(() => rowNumber(props.initial, 'cachedTokenPriceMicrocredits', 0))
  const [cacheWritePrice, setCacheWritePrice] = useState(() => rowNumber(props.initial, 'cacheWriteTokenPriceMicrocredits', 0))
  const [priceConfigured, setPriceConfigured] = useState(() => rowBool(props.initial, 'priceConfigured', false))
  const [capabilityConfigJson, setCapabilityConfigJson] = useState(() => rowString(props.initial, 'capabilityConfigJson'))
  const [enabled, setEnabled] = useState(() => props.initial?.status === true)
  const [error, setError] = useState<MessageKey | null>(null)

  useEffect(() => {
    if (!props.open) return
    let cancelled = false
    void props.ports.listChannels().then((page) => {
      if (!cancelled) setChannels(page?.rows ?? [])
    })
    return () => {
      cancelled = true
    }
  }, [props.open, props.ports])

  if (!props.open) return null

  const channelOptions = channels.map((channel) => ({
    value: String(channel.id ?? ''),
    label: String(channel.name ?? channel.id ?? ''),
  }))

  const handleConfirm = () => {
    if (
      channelId === '' || modelKey.trim() === '' || displayName.trim() === '' ||
      capability.trim() === '' || protocol.trim() === ''
    ) {
      setError('admin.error.empty')
      return
    }
    if (
      [unitPrice, inputPrice, outputPrice, cachedPrice, cacheWritePrice].some(
        (price) => Number.isNaN(price) || price < 0,
      )
    ) {
      setError('admin.error.invalidNumber')
      return
    }
    setError(null)
    props.onSubmit({
      channelId,
      modelKey: modelKey.trim(),
      providerModelKey: providerModelKey.trim(),
      displayName: displayName.trim(),
      channelLabel: channelLabel.trim(),
      tagsJson: tagsJson.trim(),
      description: description.trim(),
      sortOrder,
      icon: icon.trim(),
      capability: capability.trim(),
      protocol: protocol.trim(),
      billingMode: billingMode.trim(),
      unitPriceMicrocredits: unitPrice,
      inputTokenPriceMicrocredits: inputPrice,
      outputTokenPriceMicrocredits: outputPrice,
      cachedTokenPriceMicrocredits: cachedPrice,
      cacheWriteTokenPriceMicrocredits: cacheWritePrice,
      priceConfigured,
      capabilityConfigJson: capabilityConfigJson.trim(),
      enabled,
    })
  }

  return (
    <ConfirmDialog
      open
      title={editing ? t('admin.dialog.channelModel.editTitle') : t('admin.dialog.channelModel.createTitle')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleConfirm}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.field.channel')} htmlFor="model-channel">
          <Select
            value={channelId}
            options={channelOptions}
            placeholder={t('admin.field.channel.placeholder')}
            onValueChange={setChannelId}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.modelKey')} htmlFor="model-key">
            <Input
              id="model-key"
              value={modelKey}
              disabled={editing}
              onChange={(event) => setModelKey(event.target.value)}
              placeholder={t('admin.field.modelKey.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.providerModelKey')} htmlFor="model-provider-key">
            <Input
              id="model-provider-key"
              value={providerModelKey}
              onChange={(event) => setProviderModelKey(event.target.value)}
              placeholder={t('admin.field.providerModelKey.placeholder')}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.displayName')} htmlFor="model-display-name">
          <Input
            id="model-display-name"
            value={displayName}
            onChange={(event) => setDisplayName(event.target.value)}
            placeholder={t('admin.field.displayName.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.channelLabel')} htmlFor="model-channel-label">
            <Input
              id="model-channel-label"
              value={channelLabel}
              onChange={(event) => setChannelLabel(event.target.value)}
              placeholder={t('admin.field.channelLabel.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.sortOrder')} htmlFor="model-sort-order">
            <Input
              id="model-sort-order"
              type="number"
              min={0}
              value={sortOrder}
              onChange={(event) => setSortOrder(Number(event.target.value))}
            />
          </FieldRow>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.capability')} htmlFor="model-capability">
            <Input
              id="model-capability"
              value={capability}
              onChange={(event) => setCapability(event.target.value)}
              placeholder={t('admin.field.capability.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.protocol')} htmlFor="model-protocol">
            <ProtocolSelect
              protocols={props.protocols ?? []}
              value={protocol}
              onChange={setProtocol}
              capability={capability}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.description')} htmlFor="model-description">
          <Textarea
            id="model-description"
            rows={2}
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            placeholder={t('admin.field.description.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.unitPriceMicrocredits')} htmlFor="model-unit-price">
            <Input
              id="model-unit-price"
              type="number"
              min={0}
              value={unitPrice}
              onChange={(event) => setUnitPrice(Number(event.target.value))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.inputTokenPriceMicrocredits')} htmlFor="model-input-price">
            <Input
              id="model-input-price"
              type="number"
              min={0}
              value={inputPrice}
              onChange={(event) => setInputPrice(Number(event.target.value))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.outputTokenPriceMicrocredits')} htmlFor="model-output-price">
            <Input
              id="model-output-price"
              type="number"
              min={0}
              value={outputPrice}
              onChange={(event) => setOutputPrice(Number(event.target.value))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.cachedTokenPriceMicrocredits')} htmlFor="model-cached-price">
            <Input
              id="model-cached-price"
              type="number"
              min={0}
              value={cachedPrice}
              onChange={(event) => setCachedPrice(Number(event.target.value))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.cacheWriteTokenPriceMicrocredits')} htmlFor="model-cache-write-price">
            <Input
              id="model-cache-write-price"
              type="number"
              min={0}
              value={cacheWritePrice}
              onChange={(event) => setCacheWritePrice(Number(event.target.value))}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.billingMode')} htmlFor="model-billing-mode">
            <Input
              id="model-billing-mode"
              value={billingMode}
              onChange={(event) => setBillingMode(event.target.value)}
              placeholder={t('admin.field.billingMode.placeholder')}
            />
          </FieldRow>
        </div>
        <FieldRow label={t('admin.field.tagsJson')} htmlFor="model-tags-json">
          <Textarea
            id="model-tags-json"
            rows={2}
            value={tagsJson}
            onChange={(event) => setTagsJson(event.target.value)}
            placeholder={t('admin.field.tagsJson.placeholder')}
          />
        </FieldRow>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.icon')} htmlFor="model-icon">
            <Input
              id="model-icon"
              value={icon}
              onChange={(event) => setIcon(event.target.value)}
              placeholder={t('admin.field.icon.placeholder')}
            />
          </FieldRow>
          <FieldRow label={t('admin.field.capabilityConfigJson')} htmlFor="model-cap-config">
            <Input
              id="model-cap-config"
              value={capabilityConfigJson}
              onChange={(event) => setCapabilityConfigJson(event.target.value)}
              placeholder={t('admin.field.capabilityConfigJson.placeholder')}
            />
          </FieldRow>
        </div>
        <div className="grid grid-cols-2 gap-3">
          <FieldRow label={t('admin.field.priceConfigured')}>
            <div className="flex h-9 items-center">
              <Switch checked={priceConfigured} onCheckedChange={setPriceConfigured} />
            </div>
          </FieldRow>
          <FieldRow label={t('admin.field.enabled')}>
            <div className="flex h-9 items-center">
              <Switch checked={enabled} onCheckedChange={setEnabled} />
            </div>
          </FieldRow>
        </div>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {props.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}
