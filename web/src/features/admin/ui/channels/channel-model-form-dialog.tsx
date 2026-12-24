import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { ProtocolMetadataDTO } from '@/capabilities/protocol'
import type { AdminActionResult } from '../../model/ports'
import type {
  AdminChannelModelRecord,
  AdminChannelRecord,
  ChannelModelWriteInput,
} from '../../model/types'
import { ResultFailureNotice, WorkspaceDialog } from './dialog'

interface Draft {
  channelId: string
  modelKey: string
  providerModelKey: string
  displayName: string
  channelLabel: string
  capability: string
  protocol: string
  billingMode: string
  unitPrice: string
  inputPrice: string
  outputPrice: string
  cachedPrice: string
  cacheWritePrice: string
  priceConfigured: boolean
  enabled: boolean
  sortOrder: string
  description: string
  tagsJson: string
  icon: string
  capabilityConfigJson: string
}

function draftFrom(item: AdminChannelModelRecord | null, defaultChannelId: string): Draft {
  return {
    channelId: item?.channelId ?? defaultChannelId,
    modelKey: item?.modelKey ?? '',
    providerModelKey: item?.providerModelKey ?? '',
    displayName: item?.displayName ?? '',
    channelLabel: item?.channelLabel ?? '',
    capability: item?.capability ?? '',
    protocol: item?.protocol ?? '',
    billingMode: item?.billingMode ?? '',
    unitPrice: String(item?.unitPriceMicrocredits ?? 0),
    inputPrice: String(item?.inputTokenPriceMicrocredits ?? 0),
    outputPrice: String(item?.outputTokenPriceMicrocredits ?? 0),
    cachedPrice: String(item?.cachedTokenPriceMicrocredits ?? 0),
    cacheWritePrice: String(item?.cacheWriteTokenPriceMicrocredits ?? 0),
    priceConfigured: item?.priceConfigured ?? false,
    enabled: item?.enabled ?? true,
    sortOrder: String(item?.sortOrder ?? 0),
    description: item?.description ?? '',
    tagsJson: item?.tagsJson ?? '',
    icon: item?.icon ?? '',
    capabilityConfigJson: item?.capabilityConfigJson ?? '',
  }
}

/**
 * 渠道模型新增 / 编辑 / 复制表单（纯展示 + 回调，无 IO）。
 *
 * 复制模式清空 modelKey 与 id，走新建链路；编辑模式保留既有 channelId 与 modelKey。
 * 提交失败保留分类化原因，不关闭弹窗、不造假成功。
 */
export function ChannelModelFormDialog(props: {
  open: boolean
  mode: 'create' | 'edit' | 'copy'
  initial: AdminChannelModelRecord | null
  channels: AdminChannelRecord[]
  protocols: ProtocolMetadataDTO[]
  busy: boolean
  onClose: () => void
  onSubmit: (input: ChannelModelWriteInput, id?: string) => Promise<AdminActionResult>
}) {
  const t = useT()
  const [draft, setDraft] = useState<Draft>(() => draftFrom(null, ''))
  const [errorKey, setErrorKey] = useState<string | null>(null)
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)

  useEffect(() => {
    if (!props.open) return
    const defaultChannel = props.initial?.channelId ?? props.channels[0]?.id ?? ''
    setDraft(draftFrom(props.mode === 'copy' ? null : props.initial, defaultChannel))
    setErrorKey(null)
    setFailure(null)
  }, [props.open, props.mode, props.initial, props.channels])

  const patch = <K extends keyof Draft>(key: K, value: Draft[K]) =>
    setDraft((current) => ({ ...current, [key]: value }))

  const save = async () => {
    setErrorKey(null)
    setFailure(null)
    if (!draft.channelId) {
      setErrorKey('admin.channelWorkspace.modelForm.channelRequired')
      return
    }
    if (!draft.modelKey.trim()) {
      setErrorKey('admin.channelWorkspace.modelForm.modelKeyRequired')
      return
    }
    if (!draft.displayName.trim()) {
      setErrorKey('admin.channelWorkspace.modelForm.displayNameRequired')
      return
    }
    if (!draft.capability.trim()) {
      setErrorKey('admin.channelWorkspace.modelForm.capabilityRequired')
      return
    }
    const prices = [
      draft.unitPrice,
      draft.inputPrice,
      draft.outputPrice,
      draft.cachedPrice,
      draft.cacheWritePrice,
    ].map(Number)
    if (prices.some((value) => !Number.isFinite(value) || value < 0)) {
      setErrorKey('admin.channelWorkspace.modelForm.priceInvalid')
      return
    }
    const result = await props.onSubmit(
      {
        channelId: draft.channelId,
        modelKey: draft.modelKey.trim(),
        providerModelKey: draft.providerModelKey.trim(),
        displayName: draft.displayName.trim(),
        channelLabel: draft.channelLabel.trim(),
        tagsJson: draft.tagsJson.trim(),
        description: draft.description.trim(),
        sortOrder: Number(draft.sortOrder) || 0,
        icon: draft.icon.trim(),
        capability: draft.capability.trim(),
        protocol: draft.protocol.trim(),
        billingMode: draft.billingMode.trim(),
        unitPriceMicrocredits: prices[0] ?? 0,
        inputTokenPriceMicrocredits: prices[1] ?? 0,
        outputTokenPriceMicrocredits: prices[2] ?? 0,
        cachedTokenPriceMicrocredits: prices[3] ?? 0,
        cacheWriteTokenPriceMicrocredits: prices[4] ?? 0,
        priceConfigured: draft.priceConfigured,
        capabilityConfigJson: draft.capabilityConfigJson.trim(),
        enabled: draft.enabled,
      },
      props.mode === 'edit' ? props.initial?.id : undefined,
    )
    if (result.ok) {
      props.onClose()
      return
    }
    setFailure(result)
  }

  const titleKey =
    props.mode === 'edit'
      ? 'admin.channelWorkspace.modelForm.editTitle'
      : props.mode === 'copy'
        ? 'admin.channelWorkspace.modelForm.copyTitle'
        : 'admin.channelWorkspace.modelForm.createTitle'

  return (
    <WorkspaceDialog
      open={props.open}
      title={t(titleKey)}
      busy={props.busy}
      onClose={props.onClose}
      wide
      footer={
        <>
          <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onClose}>
            {t('admin.common.cancel')}
          </Button>
          <Button variant="default" size="sm" disabled={props.busy} onClick={() => void save()}>
            {t('admin.common.save')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {errorKey ? <Notice tone="danger">{t(errorKey as 'admin.channelWorkspace.modelForm.channelRequired')}</Notice> : null}
        {failure ? <ResultFailureNotice result={failure} /> : null}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.channel')}</span>
            <Select
              value={draft.channelId}
              options={props.channels.map((channel) => ({ value: channel.id, label: channel.name }))}
              placeholder={t('admin.channelWorkspace.order.selectPlaceholder')}
              onValueChange={(value) => patch('channelId', value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capability')}</span>
            <Select
              value={draft.capability}
              options={[
                { value: 'text', label: t('admin.channelWorkspace.capability.text') },
                { value: 'image', label: t('admin.channelWorkspace.capability.image') },
                { value: 'video', label: t('admin.channelWorkspace.capability.video') },
                { value: 'audio', label: t('admin.channelWorkspace.capability.audio') },
              ]}
              placeholder={t('admin.channelWorkspace.order.selectPlaceholder')}
              onValueChange={(value) => patch('capability', value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.modelKey')}</span>
            <Input
              value={draft.modelKey}
              disabled={props.mode === 'edit'}
              onChange={(event) => patch('modelKey', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.providerModelKey')}</span>
            <Input
              value={draft.providerModelKey}
              onChange={(event) => patch('providerModelKey', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.displayName')}</span>
            <Input
              value={draft.displayName}
              onChange={(event) => patch('displayName', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.channelLabel')}</span>
            <Input
              value={draft.channelLabel}
              onChange={(event) => patch('channelLabel', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.protocol')}</span>
            <Input
              list="admin-channel-model-protocols"
              value={draft.protocol}
              onChange={(event) => patch('protocol', event.target.value)}
            />
            <datalist id="admin-channel-model-protocols">
              {props.protocols.map((protocol) => (
                <option key={protocol.id} value={protocol.id}>
                  {protocol.name}
                </option>
              ))}
            </datalist>
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.billingMode')}</span>
            <Input
              value={draft.billingMode}
              onChange={(event) => patch('billingMode', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.unitPrice')}</span>
            <Input
              type="number"
              min={0}
              value={draft.unitPrice}
              onChange={(event) => patch('unitPrice', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.inputPrice')}</span>
            <Input
              type="number"
              min={0}
              value={draft.inputPrice}
              onChange={(event) => patch('inputPrice', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.outputPrice')}</span>
            <Input
              type="number"
              min={0}
              value={draft.outputPrice}
              onChange={(event) => patch('outputPrice', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.cachedPrice')}</span>
            <Input
              type="number"
              min={0}
              value={draft.cachedPrice}
              onChange={(event) => patch('cachedPrice', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.cacheWritePrice')}</span>
            <Input
              type="number"
              min={0}
              value={draft.cacheWritePrice}
              onChange={(event) => patch('cacheWritePrice', event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.sortOrder')}</span>
            <Input
              type="number"
              value={draft.sortOrder}
              onChange={(event) => patch('sortOrder', event.target.value)}
            />
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.description')}</span>
          <Textarea rows={2} value={draft.description} onChange={(event) => patch('description', event.target.value)} />
        </label>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.tagsJson')}</span>
            <Input value={draft.tagsJson} onChange={(event) => patch('tagsJson', event.target.value)} />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.icon')}</span>
            <Input value={draft.icon} onChange={(event) => patch('icon', event.target.value)} />
          </label>
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.channelWorkspace.modelForm.capabilityConfigJson')}</span>
          <Input
            value={draft.capabilityConfigJson}
            onChange={(event) => patch('capabilityConfigJson', event.target.value)}
          />
        </label>
        <div className="flex flex-wrap gap-4">
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={draft.priceConfigured}
              onChange={(event) => patch('priceConfigured', event.target.checked)}
            />
            <span className="text-ui text-fg">{t('admin.channelWorkspace.modelForm.priceConfigured')}</span>
          </label>
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={draft.enabled}
              onChange={(event) => patch('enabled', event.target.checked)}
            />
            <span className="text-ui text-fg">{t('admin.channelWorkspace.modelForm.enabled')}</span>
          </label>
        </div>
      </div>
    </WorkspaceDialog>
  )
}
