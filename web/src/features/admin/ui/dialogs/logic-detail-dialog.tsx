import { useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Switch } from '@/shared/ui/switch'
import { Textarea } from '@/shared/ui/textarea'
import type { LogicDetailDialogState } from '../../hooks/use-admin-action'
import type { LogicalPriceSKUDraft, LogicalRouteDraft } from '../../model/types'

/**
 * 逻辑模型明细管理弹窗（路由 / 价格档双模式）。纯展示 + 回调；不直接发 IO，
 * 明细加载、提交态与端口调用由 hook 注入。state 直接取冻结的 controller
 * `logicDetailDialog` 类型，切换模式 / 模型 / 修订时重挂 body 重置草稿。
 */

function LogicDetailDialogBody(props: {
  state: LogicDetailDialogState
  onSaveRoute: (input: LogicalRouteDraft) => void
  onDeleteRoute: (id: string) => void
  onSaveSku: (input: LogicalPriceSKUDraft) => void
  onDeleteSku: (id: string) => void
  onCancel: () => void
}) {
  const t = useT()
  const { state } = props
  const isRoutes = state.mode === 'routes'
  const noRevision = state.revisionId === null
  const locked = noRevision || state.submitting

  const [error, setError] = useState<MessageKey | null>(null)

  // 新增路由草稿
  const [channelModelId, setChannelModelId] = useState('')
  const [priority, setPriority] = useState(0)
  const [weight, setWeight] = useState(0)
  const [routeEnabled, setRouteEnabled] = useState(true)

  // 新增价格档草稿
  const [skuCode, setSkuCode] = useState('')
  const [skuName, setSkuName] = useState('')
  const [selectorKey, setSelectorKey] = useState('')
  const [selectorJson, setSelectorJson] = useState('{}')
  const [billingMode, setBillingMode] = useState('')
  const [unitPrice, setUnitPrice] = useState(0)
  const [inputPrice, setInputPrice] = useState(0)
  const [outputPrice, setOutputPrice] = useState(0)
  const [cachedPrice, setCachedPrice] = useState(0)
  const [skuPriority, setSkuPriority] = useState(0)
  const [skuEnabled, setSkuEnabled] = useState(true)

  const resetRouteForm = () => {
    setChannelModelId('')
    setPriority(0)
    setWeight(0)
    setRouteEnabled(true)
  }

  const resetSkuForm = () => {
    setSkuCode('')
    setSkuName('')
    setSelectorKey('')
    setSelectorJson('{}')
    setBillingMode('')
    setUnitPrice(0)
    setInputPrice(0)
    setOutputPrice(0)
    setCachedPrice(0)
    setSkuPriority(0)
    setSkuEnabled(true)
  }

  const handleSaveRoute = () => {
    if (locked) return
    if (channelModelId.trim() === '') {
      setError('admin.error.empty')
      return
    }
    setError(null)
    props.onSaveRoute({
      logicalModelRevisionId: state.revisionId ?? '',
      channelModelId: channelModelId.trim(),
      enabled: routeEnabled,
      priority,
      weight,
    })
    resetRouteForm()
  }

  const handleSaveSku = () => {
    if (locked) return
    if (skuCode.trim() === '' || skuName.trim() === '' || selectorKey.trim() === '') {
      setError('admin.error.empty')
      return
    }
    try {
      JSON.parse(selectorJson)
    } catch {
      setError('admin.error.json')
      return
    }
    if ([unitPrice, inputPrice, outputPrice, cachedPrice].some((p) => Number.isNaN(p) || p < 0)) {
      setError('admin.error.invalidNumber')
      return
    }
    setError(null)
    props.onSaveSku({
      logicalModelRevisionId: state.revisionId ?? '',
      code: skuCode.trim(),
      name: skuName.trim(),
      selectorKey: selectorKey.trim(),
      selectorJson: selectorJson.trim(),
      billingMode: billingMode.trim(),
      unitPriceMicrocredits: unitPrice,
      inputTokenPriceMicrocredits: inputPrice,
      outputTokenPriceMicrocredits: outputPrice,
      cachedTokenPriceMicrocredits: cachedPrice,
      priority: skuPriority,
      enabled: skuEnabled,
    })
    resetSkuForm()
  }

  const detail = state.detail
  const title = t(isRoutes ? 'admin.logicalModel.dialog.routes' : 'admin.logicalModel.dialog.skus')

  return (
    <Dialog.Root open onOpenChange={(next) => (next ? undefined : props.onCancel())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 bc-dialog rounded-2xl border border-line bg-raised">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">{title}</Dialog.Title>
          <Dialog.Description className="px-4 pb-2 pt-1 text-caption text-muted">
            {state.code}
          </Dialog.Description>
          <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto px-4 pb-2">
            {state.loading ? (
              <p className="text-caption text-muted">{t('admin.logicalModel.detail.loading')}</p>
            ) : noRevision ? (
              <p className="text-caption text-muted">{t('admin.logicalModel.detail.noRevision')}</p>
            ) : detail === null ? (
              <p className="text-caption text-muted">{t('admin.logicalModel.detail.noRevision')}</p>
            ) : isRoutes ? (
              detail.routes.length === 0 ? (
                <p className="text-caption text-muted">{t('admin.logicalModel.detail.emptyRoutes')}</p>
              ) : (
                <div className="flex flex-col gap-1.5">
                  {detail.routes.map((route) => (
                    <div
                      key={route.id}
                      className="flex items-center gap-2 rounded-md border border-line px-3 py-2 text-ui text-fg"
                    >
                      <span className="min-w-0 flex-1 truncate">{route.channelModelId}</span>
                      <span className="text-caption text-muted">
                        {t('admin.logicalModel.field.priority')}: {route.priority}
                      </span>
                      <span className="text-caption text-muted">
                        {t('admin.logicalModel.field.weight')}: {route.weight}
                      </span>
                      <span className="text-caption text-muted">
                        {route.enabled ? t('admin.common.yes') : t('admin.common.no')}
                      </span>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={state.submitting}
                        onClick={() => props.onDeleteRoute(route.id)}
                      >
                        {t('admin.common.delete')}
                      </Button>
                    </div>
                  ))}
                </div>
              )
            ) : detail.priceSkus.length === 0 ? (
              <p className="text-caption text-muted">{t('admin.logicalModel.detail.emptySkus')}</p>
            ) : (
              <div className="flex flex-col gap-1.5">
                {detail.priceSkus.map((sku) => (
                  <div
                    key={sku.id}
                    className="flex flex-col gap-1 rounded-md border border-line px-3 py-2 text-ui text-fg"
                  >
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate">
                        {sku.code} · {sku.name}
                      </span>
                      <span className="text-caption text-muted">{sku.selectorKey}</span>
                      <span className="text-caption text-muted">{sku.billingMode}</span>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={state.submitting}
                        onClick={() => props.onDeleteSku(sku.id)}
                      >
                        {t('admin.common.delete')}
                      </Button>
                    </div>
                    <div className="flex flex-wrap gap-x-3 text-caption text-muted">
                      <span>{t('admin.logicalModel.field.unitPrice')}: {sku.unitPrice}</span>
                      <span>{t('admin.logicalModel.field.inputPrice')}: {sku.inputPrice}</span>
                      <span>{t('admin.logicalModel.field.outputPrice')}: {sku.outputPrice}</span>
                      <span>{t('admin.logicalModel.field.cachedPrice')}: {sku.cachedPrice}</span>
                      <span>{t('admin.logicalModel.field.priority')}: {sku.priority}</span>
                    </div>
                  </div>
                ))}
              </div>
            )}

            {isRoutes ? (
              <div className="flex flex-col gap-3 border-t border-line-subtle pt-3">
                <div className="grid grid-cols-3 gap-3">
                  <FieldRow label={t('admin.logicalModel.field.channelModelId')}>
                    <Input
                      value={channelModelId}
                      disabled={locked}
                      onChange={(event) => setChannelModelId(event.target.value)}
                    />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.priority')}>
                    <InputNumber value={priority} disabled={locked} onChange={(next) => setPriority(next ?? 0)} />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.weight')}>
                    <InputNumber value={weight} disabled={locked} onChange={(next) => setWeight(next ?? 0)} />
                  </FieldRow>
                </div>
                <FieldRow label={t('admin.logicalModel.field.enabled')}>
                  <div className="flex h-9 items-center">
                    <Switch checked={routeEnabled} disabled={locked} onCheckedChange={setRouteEnabled} />
                  </div>
                </FieldRow>
                <div>
                  <Button variant="outline" size="sm" disabled={locked} onClick={handleSaveRoute}>
                    {t('admin.common.new')}
                  </Button>
                </div>
              </div>
            ) : (
              <div className="flex flex-col gap-3 border-t border-line-subtle pt-3">
                <div className="grid grid-cols-2 gap-3">
                  <FieldRow label={t('admin.logicalModel.field.code')}>
                    <Input value={skuCode} disabled={locked} onChange={(event) => setSkuCode(event.target.value)} />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.name')}>
                    <Input value={skuName} disabled={locked} onChange={(event) => setSkuName(event.target.value)} />
                  </FieldRow>
                </div>
                <div className="grid grid-cols-2 gap-3">
                  <FieldRow label={t('admin.logicalModel.field.selectorKey')}>
                    <Input
                      value={selectorKey}
                      disabled={locked}
                      onChange={(event) => setSelectorKey(event.target.value)}
                    />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.billingMode')}>
                    <Input
                      value={billingMode}
                      disabled={locked}
                      onChange={(event) => setBillingMode(event.target.value)}
                    />
                  </FieldRow>
                </div>
                <FieldRow label={t('admin.logicalModel.field.selectorJson')}>
                  <Textarea
                    rows={2}
                    value={selectorJson}
                    disabled={locked}
                    onChange={(event) => setSelectorJson(event.target.value)}
                  />
                </FieldRow>
                <div className="grid grid-cols-4 gap-3">
                  <FieldRow label={t('admin.logicalModel.field.unitPrice')}>
                    <InputNumber value={unitPrice} disabled={locked} onChange={(next) => setUnitPrice(next ?? 0)} />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.inputPrice')}>
                    <InputNumber value={inputPrice} disabled={locked} onChange={(next) => setInputPrice(next ?? 0)} />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.outputPrice')}>
                    <InputNumber value={outputPrice} disabled={locked} onChange={(next) => setOutputPrice(next ?? 0)} />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.cachedPrice')}>
                    <InputNumber value={cachedPrice} disabled={locked} onChange={(next) => setCachedPrice(next ?? 0)} />
                  </FieldRow>
                </div>
                <div className="grid grid-cols-2 gap-3">
                  <FieldRow label={t('admin.logicalModel.field.priority')}>
                    <InputNumber
                      value={skuPriority}
                      disabled={locked}
                      onChange={(next) => setSkuPriority(next ?? 0)}
                    />
                  </FieldRow>
                  <FieldRow label={t('admin.logicalModel.field.enabled')}>
                    <div className="flex h-9 items-center">
                      <Switch checked={skuEnabled} disabled={locked} onCheckedChange={setSkuEnabled} />
                    </div>
                  </FieldRow>
                </div>
                <div>
                  <Button variant="outline" size="sm" disabled={locked} onClick={handleSaveSku}>
                    {t('admin.common.new')}
                  </Button>
                </div>
              </div>
            )}

            {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
            {state.submitting ? (
              <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
            ) : null}
          </div>
          <div className="flex justify-end border-t border-line-subtle px-4 pb-4 pt-3">
            <Button variant="ghost" size="sm" onClick={props.onCancel}>
              {t('admin.common.close')}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

export function LogicDetailDialog(props: {
  state: LogicDetailDialogState
  onSaveRoute: (input: LogicalRouteDraft) => void
  onDeleteRoute: (id: string) => void
  onSaveSku: (input: LogicalPriceSKUDraft) => void
  onDeleteSku: (id: string) => void
  onCancel: () => void
}) {
  const { state } = props
  // 模式 / 模型 / 修订变化都重挂 body，避免上一上下文的草稿残留。
  const bodyKey = `${state.mode}:${state.modelId}:${state.revisionId ?? ''}`
  return <LogicDetailDialogBody key={bodyKey} {...props} />
}
