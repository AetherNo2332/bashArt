import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Switch } from '@/shared/ui/switch'
import type { EcommerceQuote } from '../model/types'
import type { SummaryRow, SummaryRowId } from '../model/rules'

const ROW_KEYS: Record<SummaryRowId, MessageKey> = {
  scene: 'ecommerce.summary.scene',
  references: 'ecommerce.summary.references',
  productName: 'ecommerce.summary.productName',
  market: 'ecommerce.summary.market',
  language: 'ecommerce.summary.language',
  model: 'ecommerce.summary.model',
  ratio: 'ecommerce.summary.ratio',
  count: 'ecommerce.summary.count',
  creative: 'ecommerce.summary.creative',
}

/** 确认配置弹窗：9 项配置 + 预估积分 + 下次不再弹出；报价 / 提交链路未接入时禁用主按钮。 */
export function ConfirmDialogSection(props: {
  open: boolean
  rows: SummaryRow[]
  quote: EcommerceQuote
  dontShowAgain: boolean
  canSubmit: boolean
  onToggleDontShow: (checked: boolean) => void
  onConfirm: () => void
  onCancel: () => void
  resolveValue: (row: SummaryRow) => string
}) {
  const t = useT()
  const { open, rows, quote, dontShowAgain, canSubmit, onToggleDontShow, onConfirm, onCancel, resolveValue } = props

  return (
    <ConfirmDialog
      open={open}
      title={t('ecommerce.confirm.title')}
      confirmLabel={t('ecommerce.confirm.submit')}
      cancelLabel={t('ecommerce.common.cancel')}
      onConfirm={onConfirm}
      onCancel={onCancel}
    >
      <div className="flex flex-col gap-2 px-4 py-2">
        {rows.map((row) => (
          <div key={row.id} className="flex items-start justify-between gap-4">
            <span className="text-caption text-muted">{t(ROW_KEYS[row.id]!)}</span>
            <span className="min-w-0 flex-1 text-right text-ui text-fg">{resolveValue(row)}</span>
          </div>
        ))}
        <div className="flex items-center justify-between gap-4 pt-1">
          <label className="flex items-center gap-2">
            <Switch checked={dontShowAgain} onCheckedChange={onToggleDontShow} />
            <span className="text-caption text-fg">{t('ecommerce.confirm.dontShowAgain')}</span>
          </label>
          <span className="text-ui text-fg">
            {quote.known && quote.credits !== null
              ? t('ecommerce.confirm.quoteEstimate', { credits: quote.credits })
              : t('ecommerce.confirm.quoteUnavailable')}
          </span>
        </div>
        {!canSubmit ? <p className="text-caption text-danger">{t('ecommerce.gap.generation')}</p> : null}
      </div>
    </ConfirmDialog>
  )
}
