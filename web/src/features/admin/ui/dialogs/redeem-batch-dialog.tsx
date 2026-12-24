import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { useDevice } from '@/shared/device/device-context'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { FieldRow } from '@/shared/ui/field-row'
import type { CreateBatchDialogState } from '../../hooks/use-admin-action'
import type { RedeemBatchDraft } from '../../model/types'

/**
 * 新建兑换码批次弹窗。
 *
 * - 表单态：额度 / 数量 / 备注 / 可选有效期，本地校验后提交；
 * - 回执态：明文码仅在创建响应一次性返回，弹窗展示一次，关闭后不回显、不进列表；
 * - 纯展示 + 回调：提交态与端口调用由 hook 注入，组件不直接发 IO。
 */
export function RedeemBatchDialog(props: {
  state: CreateBatchDialogState
  onSubmit: (draft: RedeemBatchDraft) => void
  onCancel: () => void
  onDismissResult: () => void
}) {
  const t = useT()
  const device = useDevice()
  const { state } = props
  const [microcredits, setMicrocredits] = useState<number | null>(null)
  const [count, setCount] = useState<number | null>(null)
  const [note, setNote] = useState('')
  const [expiresAt, setExpiresAt] = useState('')
  const [error, setError] = useState<MessageKey | null>(null)
  const [copied, setCopied] = useState(false)

  const result = state.result
  const codes = result?.ok ? result.codes : []
  const resultExpiresAt = result?.ok ? result.expiresAt : ''
  const totalPreview =
    Number.isFinite(microcredits) && Number.isFinite(count) && (microcredits ?? 0) > 0 && (count ?? 0) > 0
      ? (microcredits ?? 0) * (count ?? 0)
      : null

  const handleSubmit = () => {
    if (microcredits === null || count === null) {
      setError('admin.dialog.batch.error.empty')
      return
    }
    if (!Number.isFinite(microcredits) || microcredits <= 0) {
      setError('admin.dialog.batch.error.amount')
      return
    }
    if (!Number.isFinite(count) || count < 1 || count > 5000) {
      setError('admin.dialog.batch.error.count')
      return
    }
    let expiresAtIso: string | undefined
    if (expiresAt.trim() !== '') {
      const ms = new Date(expiresAt).getTime()
      // 空值 = 永不过期；非空必须是可解析且位于未来的时刻（UTC 下发）。
      if (!Number.isFinite(ms) || ms <= Date.now()) {
        setError('admin.dialog.batch.error.expires')
        return
      }
      expiresAtIso = new Date(ms).toISOString()
    }
    setError(null)
    props.onSubmit({
      microcredits,
      count,
      note: note.trim() || undefined,
      expiresAt: expiresAtIso,
    })
  }

  const copyAll = async () => {
    if (codes.length === 0) return
    try {
      await device.clipboard.writeText(codes.join('\n'))
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  // 回执态：一次性明文码清单，关闭后不可回显。
  if (result !== null) {
    return (
      <ConfirmDialog
        open
        title={t('admin.dialog.batch.codesTitle')}
        confirmLabel={t('admin.dialog.batch.close')}
        cancelLabel={t('admin.common.cancel')}
        onConfirm={props.onDismissResult}
        onCancel={props.onDismissResult}
      >
        <div className="flex flex-col gap-3 px-4 pb-2">
          <p className="text-caption leading-[var(--lh-body)] text-warning">
            {t('admin.dialog.batch.codesNotice')}
          </p>
          {resultExpiresAt !== '' ? (
            <p className="text-caption text-muted">
              {t('admin.dialog.batch.expiresValue')} {resultExpiresAt}
            </p>
          ) : null}
          <ul className="max-h-56 overflow-y-auto rounded-md border border-line bg-surface p-3">
            {codes.map((code) => (
              <li key={code} className="truncate font-mono text-ui text-fg">
                {code}
              </li>
            ))}
          </ul>
          <ButtonRow copied={copied} onCopy={copyAll} />
        </div>
      </ConfirmDialog>
    )
  }

  return (
    <ConfirmDialog
      open
      title={t('admin.dialog.batch.title')}
      confirmLabel={t('admin.common.save')}
      cancelLabel={t('admin.common.cancel')}
      onConfirm={handleSubmit}
      onCancel={props.onCancel}
    >
      <div className="flex flex-col gap-3 px-4 pb-2">
        <FieldRow label={t('admin.dialog.batch.amountLabel')} htmlFor="batch-microcredits">
          <InputNumber
            id="batch-microcredits"
            value={microcredits}
            min={1}
            onChange={setMicrocredits}
            placeholder={t('admin.dialog.batch.amountPlaceholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.batch.countLabel')} htmlFor="batch-count">
          <InputNumber
            id="batch-count"
            value={count}
            min={1}
            max={5000}
            onChange={setCount}
            placeholder={t('admin.dialog.batch.countPlaceholder')}
          />
        </FieldRow>
        {totalPreview !== null ? (
          <p className="text-caption text-muted">
            {t('admin.dialog.batch.totalPreview' as MessageKey, { total: String(totalPreview) })}
          </p>
        ) : null}
        <FieldRow label={t('admin.dialog.batch.noteLabel')} htmlFor="batch-note">
          <Input
            id="batch-note"
            value={note}
            onChange={(event) => setNote(event.target.value)}
            placeholder={t('admin.dialog.batch.notePlaceholder')}
          />
        </FieldRow>
        <FieldRow label={t('admin.dialog.batch.expiresLabel')} htmlFor="batch-expires">
          <Input
            id="batch-expires"
            type="datetime-local"
            value={expiresAt}
            onChange={(event) => setExpiresAt(event.target.value)}
          />
        </FieldRow>
        <p className="text-caption text-muted">{t('admin.dialog.batch.expiresHint')}</p>
        {error !== null ? <p className="text-caption text-danger">{t(error)}</p> : null}
        {state.submitting ? (
          <p className="text-caption text-muted">{t('admin.dialog.submitting')}</p>
        ) : null}
      </div>
    </ConfirmDialog>
  )
}

function ButtonRow(props: { copied: boolean; onCopy: () => void }) {
  const t = useT()
  return (
    <div className="flex justify-end gap-2">
      <button
        type="button"
        onClick={props.onCopy}
        className="inline-flex h-9 items-center rounded-md border border-line px-3 text-ui text-fg hover:bg-raised"
      >
        {props.copied ? t('admin.dialog.batch.copied') : t('admin.dialog.batch.copyAll')}
      </button>
    </div>
  )
}
