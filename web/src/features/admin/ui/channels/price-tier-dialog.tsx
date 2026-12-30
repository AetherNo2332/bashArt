import { useEffect, useState } from 'react'
import { useLocale, useT } from '@/i18n/react'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { Button } from '@/shared/ui/button'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import {
  formatCreditAmount,
  tierPriceLines,
  tierSpecLabel,
} from '../../model/channel-pricing'
import {
  newPriceTierDraft,
  priceTierDraftFromRecord,
  priceTierErrorKey,
  priceTierFromDraft,
  type PriceTierDraft,
  type PriceTierFormError,
} from '../../model/price-tier-form'
import type { AdminActionResult } from '../../model/ports'
import type {
  AdminChannelModelRecord,
  AdminPriceTierRecord,
} from '../../model/types'
import { ResultFailureNotice, WorkspaceConfirm, WorkspaceDialog } from './dialog'
import { TierFormFields } from './tier-form-fields'

/**
 * 规格价格档管理：列表展示规格摘要 / 售价 / 启停状态，新增 / 编辑 / 删除。
 * 校验与换算全部走 `model/price-tier-form` 与 `model/channel-pricing`；
 * 提交失败保留分类原因且不关窗、不假成功；删除走二次确认。
 */
export function PriceTierDialog(props: {
  open: boolean
  model: AdminChannelModelRecord | null
  tiers: AdminPriceTierRecord[]
  loading: boolean
  unavailable?: boolean
  busy: boolean
  onClose: () => void
  onSave: (tier: AdminPriceTierRecord) => Promise<AdminActionResult>
  onDelete: (id: string) => Promise<AdminActionResult>
}) {
  const t = useT()
  const { locale } = useLocale()
  const [draft, setDraft] = useState<PriceTierDraft | null>(null)
  const [errors, setErrors] = useState<PriceTierFormError[]>([])
  const [failure, setFailure] = useState<{ ok: false; kind: string; message: string } | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<AdminPriceTierRecord | null>(null)

  const modelId = props.model?.id ?? ''
  useEffect(() => {
    if (!props.open) return
    setDraft(null)
    setErrors([])
    setFailure(null)
    setDeleteTarget(null)
  }, [props.open, modelId])

  const startCreate = () => {
    if (!props.model) return
    setDraft(newPriceTierDraft(props.model))
    setErrors([])
    setFailure(null)
  }

  const startEdit = (tier: AdminPriceTierRecord) => {
    const parsed = priceTierDraftFromRecord(tier)
    setFailure(null)
    if (!parsed.ok) {
      setDraft(null)
      setErrors([{ field: 'selector', reason: parsed.reason, detail: parsed.field }])
      return
    }
    setErrors([])
    setDraft(parsed.draft)
  }

  const save = async () => {
    if (!props.model || !draft) return
    setFailure(null)
    const result = priceTierFromDraft(draft, props.model.id)
    if (!result.ok) {
      setErrors(result.errors)
      return
    }
    setErrors([])
    const action = await props.onSave(result.record)
    if (!action.ok) {
      setFailure(action)
      return
    }
    setDraft(null)
  }

  const remove = async () => {
    if (!deleteTarget) return
    const target = deleteTarget
    setDeleteTarget(null)
    setFailure(null)
    const action = await props.onDelete(target.id)
    if (!action.ok) setFailure(action)
  }

  return (
    <>
      <WorkspaceDialog
        open={props.open}
        title={t('admin.channelWorkspace.tier.title')}
        description={
          props.model
            ? t('admin.channelWorkspace.tier.description', {
                name: props.model.displayName || props.model.modelKey,
              })
            : undefined
        }
        wide
        busy={props.busy}
        onClose={props.onClose}
        footer={
          <>
            <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onClose}>
              {t('admin.common.close')}
            </Button>
            <Button
              variant="default"
              size="sm"
              disabled={props.busy || !draft}
              onClick={() => void save()}
            >
              {t('admin.common.save')}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-3">
          {failure ? <ResultFailureNotice result={failure} /> : null}
          {errors.length > 0 ? (
            <Notice tone="danger">
              <ul className="flex flex-col gap-1">
                {errors.map((error, index) => (
                  <li key={`${error.field}:${error.reason}:${index}`}>
                    {t(priceTierErrorKey(error.reason))}
                    {error.detail ? ` (${error.detail})` : ''}
                  </li>
                ))}
              </ul>
            </Notice>
          ) : null}
          {props.loading ? (
            <p className="text-caption text-muted">{t('admin.channelWorkspace.loading')}</p>
          ) : null}
          {props.unavailable ? (
            <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.unavailable')}</p>
          ) : null}

          <div className="flex flex-col gap-2">
            {props.tiers.map((tier) => {
              const lines = tierPriceLines(tier, props.model?.capability ?? '')
              return (
                <div
                  key={tier.id}
                  className="flex flex-col gap-2 rounded-md border border-line bg-surface px-3 py-2"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2 text-caption text-fg">
                      <span className="font-medium">
                        {tierSpecLabel(tier) || t('admin.channelWorkspace.cost.defaultSpec')}
                      </span>
                      <Tag tone={tier.enabled ? 'success' : 'default'}>
                        {tier.enabled
                          ? t('admin.channelWorkspace.form.enabled')
                          : t('admin.channelWorkspace.tier.disabled')}
                      </Tag>
                      <span className="text-muted">
                        {t('admin.channelWorkspace.tier.version', { version: String(tier.priceVersion) })}
                      </span>
                      {tier.tokenPriceRulesEnabled ? (
                        <Tag tone="info">{t('admin.channelWorkspace.tier.tokenRulesBadge')}</Tag>
                      ) : null}
                    </div>
                    <div className="flex gap-2">
                      <Button
                        size="sm"
                        disabled={props.busy}
                        aria-label={t('admin.channelWorkspace.edit')}
                        onClick={() => startEdit(tier)}
                      >
                        <Pencil className="size-3.5" />
                        {t('admin.channelWorkspace.edit')}
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        disabled={props.busy}
                        aria-label={t('admin.channelWorkspace.tier.delete')}
                        onClick={() => setDeleteTarget(tier)}
                      >
                        <Trash2 className="size-4" />
                      </Button>
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-muted">
                    {tier.priceConfigured ? (
                      lines.map((line) => (
                        <span key={line.field} className="tabular-nums">
                          {t(line.labelKey)} {formatCreditAmount(line.microcredits, locale)} {t(line.unitKey)}
                        </span>
                      ))
                    ) : (
                      <span>{t('admin.channelWorkspace.tier.priceUnset')}</span>
                    )}
                  </div>
                </div>
              )
            })}
            {!props.loading && !props.unavailable && props.tiers.length === 0 ? (
              <p className="text-caption text-muted">{t('admin.channelWorkspace.tier.empty')}</p>
            ) : null}
          </div>

          {props.model ? (
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3">
              <Button size="sm" disabled={props.busy || props.unavailable} onClick={startCreate}>
                <Plus className="size-4" />
                {t('admin.channelWorkspace.tier.add')}
              </Button>
            </div>
          ) : null}

          {draft && props.model ? (
            <div className="flex flex-col gap-3 rounded-md border border-line bg-raised p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-ui font-semibold text-fg">
                  {draft.id
                    ? t('admin.channelWorkspace.tier.editTitle')
                    : t('admin.channelWorkspace.tier.addTitle')}
                </h3>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={props.busy}
                  onClick={() => {
                    setDraft(null)
                    setErrors([])
                  }}
                >
                  {t('admin.channelWorkspace.tier.cancelEdit')}
                </Button>
              </div>
              <TierFormFields
                draft={draft}
                capability={props.model.capability}
                errors={errors}
                disabled={props.busy}
                onChange={setDraft}
              />
            </div>
          ) : null}
        </div>
      </WorkspaceDialog>
      <WorkspaceConfirm
        open={deleteTarget !== null}
        title={t('admin.channelWorkspace.tier.confirmDeleteTitle')}
        description={t('admin.channelWorkspace.tier.confirmDeleteBody')}
        confirmLabel={t('admin.channelWorkspace.confirmDelete')}
        danger
        busy={props.busy}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => void remove()}
      />
    </>
  )
}
