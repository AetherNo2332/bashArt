import { useEffect, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { InputNumber } from '@/shared/ui/input-number'
import { Select } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { MessageKey } from '@/i18n'
import type {
  AdminRow,
  CallLogRecoveryBatchResult,
  CallLogRecoveryDecision,
  CallLogRecoveryDraft,
  CallLogRecoveryReceipt,
  CallLogUpstreamTask,
  CallLogUpstreamTaskBatchResult,
  CallLogUpstreamTaskDraft,
  CallLogUpstreamTaskFailureReason,
  CallLogUpstreamTaskOutcome,
  CallLogUpstreamTaskReceipt,
  CallLogUrlRecoveryDraft,
} from '../../model/types'
import { newCallLogRecoveryIdempotencyKey } from '../../model/call-log-recovery'
import { WorkspaceDialog } from '../channels/dialog'

/** 单次批量恢复上限（对齐后端 MaxMediaRecoveryBatchSize=50）。 */
export const CALL_LOG_RECOVERY_BATCH_LIMIT = 50

interface FormState {
  decision: CallLogRecoveryDecision
  amountMicrocredits: number
  reason: string
  idempotencyKey: string
  /** URL 转存专用：待转存的上游媒体 URL。 */
  url: string
  /** URL 转存专用：上游请求 ID（可选）。 */
  providerRequestId: string
}

const EMPTY_FORM: FormState = {
  decision: 'restore_charge',
  amountMicrocredits: 0,
  reason: '',
  idempotencyKey: '',
  url: '',
  providerRequestId: '',
}

/** 校验失败的稳定文案键；null = 通过。 */
type FormError = 'emptyReason' | 'amountInvalid' | 'urlInvalid' | null

const FORM_ERROR_KEYS = {
  emptyReason: 'admin.logs.recover.emptyReason',
  amountInvalid: 'admin.logs.recover.amountInvalid',
  urlInvalid: 'admin.logs.recoverUrl.urlInvalid',
} as const

/** URL 仅允许 http/https 且 host 非空；非法 / 空串返回 false。 */
function isValidHttpUrl(raw: string): boolean {
  const value = raw.trim()
  if (value === '') return false
  let parsed: URL
  try {
    parsed = new URL(value)
  } catch {
    return false
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false
  return parsed.hostname !== ''
}

/** 新建恢复表单：默认携带一个打开期内稳定的幂等键；用户可编辑 / 清空。 */
function freshRecoveryForm(prefix: string): FormState {
  return { ...EMPTY_FORM, idempotencyKey: newCallLogRecoveryIdempotencyKey(prefix) }
}

function useRecoveryForm(resetKey: string | null, idempotencyPrefix: string) {
  const [form, setForm] = useState<FormState>(() => freshRecoveryForm(idempotencyPrefix))
  const [error, setError] = useState<FormError>(null)

  useEffect(() => {
    setForm(freshRecoveryForm(idempotencyPrefix))
    setError(null)
  }, [resetKey, idempotencyPrefix])

  /**
   * 校验：原因必填；`restore_charge` 金额必须为正、`waive` 金额恒为 0；
   * `requireUrl` 时 URL 必须为 http/https 且 host 非空。
   */
  const validate = (requireUrl: boolean): FormError => {
    if (form.reason.trim() === '') return 'emptyReason'
    if (form.decision === 'restore_charge' && !(form.amountMicrocredits > 0)) return 'amountInvalid'
    if (requireUrl && !isValidHttpUrl(form.url)) return 'urlInvalid'
    return null
  }

  const toDraft = (logId: string): CallLogRecoveryDraft => ({
    logId,
    decision: form.decision,
    amountMicrocredits: form.decision === 'waive' ? 0 : form.amountMicrocredits,
    reason: form.reason.trim(),
    idempotencyKey: form.idempotencyKey.trim() === '' ? undefined : form.idempotencyKey.trim(),
  })

  const toUrlDraft = (logId: string): CallLogUrlRecoveryDraft => ({
    logId,
    url: form.url.trim(),
    providerRequestId:
      form.providerRequestId.trim() === '' ? undefined : form.providerRequestId.trim(),
    decision: form.decision,
    amountMicrocredits: form.decision === 'waive' ? 0 : form.amountMicrocredits,
    reason: form.reason.trim(),
    idempotencyKey: form.idempotencyKey.trim() === '' ? undefined : form.idempotencyKey.trim(),
  })

  return { form, setForm, error, setError, validate, toDraft, toUrlDraft }
}

function rowSummary(row: AdminRow): string {
  const model = String(row.model ?? '')
  const user = String(row.user ?? '')
  return [model, user].filter(Boolean).join(' / ')
}

/** 回执展示：成功带任务 / 订单；失败原样展示后端错误码，不翻译猜测。 */
function ReceiptLine(props: { receipt: CallLogRecoveryReceipt }) {
  const t = useT()
  const { receipt } = props
  const detail = [receipt.taskId ? `task: ${receipt.taskId}` : '', receipt.orderId ? `order: ${receipt.orderId}` : '']
    .filter(Boolean)
    .join(' · ')
  if (receipt.error !== undefined && receipt.error !== '') {
    return (
      <li className="text-danger">
        {t('admin.logs.recover.entryError', { logId: receipt.logId, error: t(receiptErrorKey(receipt.error)) })}
      </li>
    )
  }
  return (
    <li className="text-success">
      {receipt.logId}
      {detail ? ` · ${detail}` : ''} ·{' '}
      {receipt.replayed === true ? t('admin.logs.recover.receipt.replayed') : receipt.status}
    </li>
  )
}

/** 单条媒体恢复弹窗：决策 / 金额 / 原因 / 幂等键；未接通由装配层归一 null，面板不伪造成功回执。 */
export function CallLogRecoveryDialog(props: {
  open: boolean
  target: AdminRow | null
  submitting: boolean
  receipt: CallLogRecoveryReceipt | null
  onClose: () => void
  onSubmit: (draft: CallLogRecoveryDraft) => void
}) {
  const t = useT()
  const { form, setForm, error, setError, validate, toDraft } = useRecoveryForm(
    props.target ? String(props.target.id ?? '') : null,
    'log-recover',
  )

  const decisionOptions = [
    { value: 'restore_charge', label: t('admin.logs.recover.decision.restoreCharge') },
    { value: 'waive', label: t('admin.logs.recover.decision.waive') },
  ]

  const submit = () => {
    const failure = validate(false)
    setError(failure)
    if (failure !== null || props.target === null) return
    props.onSubmit(toDraft(String(props.target.id)))
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.logs.recover.title')}
      busy={props.submitting}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('admin.common.cancel')}</Button>
          <Button variant="default" disabled={props.submitting} onClick={() => submit()}>
            {props.submitting ? t('admin.logs.recover.submitting') : t('admin.logs.recover.submit')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">{rowSummary(props.target ?? {})}</p>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.decision')}</span>
          <Select
            value={form.decision}
            options={decisionOptions}
            onValueChange={(next) => setForm((current) => ({ ...current, decision: next as CallLogRecoveryDecision }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.amount')}</span>
          <InputNumber
            min={0}
            disabled={form.decision === 'waive'}
            value={form.decision === 'waive' ? 0 : form.amountMicrocredits}
            onChange={(next) => setForm((current) => ({ ...current, amountMicrocredits: next ?? 0 }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.reason')}</span>
          <Textarea
            rows={3}
            value={form.reason}
            onChange={(event) => setForm((current) => ({ ...current, reason: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.idempotencyKey')}</span>
          <Input
            value={form.idempotencyKey}
            onChange={(event) => setForm((current) => ({ ...current, idempotencyKey: event.target.value }))}
          />
        </label>
        {error !== null ? <p className="text-caption text-danger">{t(FORM_ERROR_KEYS[error])}</p> : null}
        {props.receipt !== null ? (
          <ul className="flex flex-col gap-1 text-caption">
            <ReceiptLine receipt={props.receipt} />
          </ul>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}

/** 批量媒体恢复弹窗：勾选上限 50 条，共享决策 / 金额 / 原因，逐条回执如实展示。 */
export function CallLogBatchRecoveryDialog(props: {
  open: boolean
  rows: AdminRow[]
  selectedIds: ReadonlySet<string>
  submitting: boolean
  result: CallLogRecoveryBatchResult | null
  onToggle: (id: string, checked: boolean) => void
  onClose: () => void
  onSubmit: (drafts: CallLogRecoveryDraft[]) => void
}) {
  const t = useT()
  const { form, setForm, error, setError, validate, toDraft } = useRecoveryForm(
    props.open ? 'batch' : null,
    'log-recover-batch',
  )

  const decisionOptions = [
    { value: 'restore_charge', label: t('admin.logs.recover.decision.restoreCharge') },
    { value: 'waive', label: t('admin.logs.recover.decision.waive') },
  ]

  const available = props.rows.slice(0, CALL_LOG_RECOVERY_BATCH_LIMIT)
  const overLimit = props.rows.length > CALL_LOG_RECOVERY_BATCH_LIMIT

  const submit = () => {
    const failure = validate(false)
    setError(failure)
    if (failure !== null || props.selectedIds.size === 0) return
    const drafts = available
      .filter((row) => props.selectedIds.has(String(row.id ?? '')))
      .map((row) => toDraft(String(row.id ?? '')))
    props.onSubmit(drafts)
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.logs.recover.batchTitle')}
      busy={props.submitting}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('admin.common.cancel')}</Button>
          <Button
            variant="default"
            disabled={props.submitting || props.selectedIds.size === 0}
            onClick={() => submit()}
          >
            {props.submitting ? t('admin.logs.recover.submitting') : t('admin.logs.recover.submit')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">
          {t('admin.logs.recover.batchLimit', { count: String(CALL_LOG_RECOVERY_BATCH_LIMIT) })}
          {overLimit ? `（${props.rows.length}）` : ''}
        </p>
        <div className="flex max-h-48 flex-col gap-1 overflow-y-auto rounded-md border border-line p-2">
          {available.map((row) => {
            const id = String(row.id ?? '')
            const checked = props.selectedIds.has(id)
            return (
              <label key={id} className="flex items-center gap-2 text-caption">
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={(event) => props.onToggle(id, event.target.checked)}
                />
                <span className="min-w-0 flex-1 truncate">{rowSummary(row)}</span>
                <span className="text-muted">{String(row.status ?? '')}</span>
              </label>
            )
          })}
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.decision')}</span>
          <Select
            value={form.decision}
            options={decisionOptions}
            onValueChange={(next) => setForm((current) => ({ ...current, decision: next as CallLogRecoveryDecision }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.amount')}</span>
          <InputNumber
            min={0}
            disabled={form.decision === 'waive'}
            value={form.decision === 'waive' ? 0 : form.amountMicrocredits}
            onChange={(next) => setForm((current) => ({ ...current, amountMicrocredits: next ?? 0 }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.reason')}</span>
          <Textarea
            rows={3}
            value={form.reason}
            onChange={(event) => setForm((current) => ({ ...current, reason: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.idempotencyKey')}</span>
          <Input
            value={form.idempotencyKey}
            onChange={(event) => setForm((current) => ({ ...current, idempotencyKey: event.target.value }))}
          />
        </label>
        {error !== null ? <p className="text-caption text-danger">{t(FORM_ERROR_KEYS[error])}</p> : null}
        {props.result !== null ? (
          <div className="flex flex-col gap-1">
            <p className="text-caption text-muted">{t('admin.logs.recover.batchReceipt')}</p>
            <ul className="flex flex-col gap-1 text-caption">
              {props.result.items.map((receipt) => <ReceiptLine key={receipt.logId} receipt={receipt} />)}
            </ul>
          </div>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}

// ── 上游任务查询（query-task）弹窗与批量查询 ────────────────────────────────

/** query-task 决策词表：`none` = 不携带退款决策（非退款订单路径）。 */
type QueryDecision = 'none' | CallLogRecoveryDecision

interface QueryFormState {
  providerRequestId: string
  decision: QueryDecision
  amountMicrocredits: number
  reason: string
  idempotencyKey: string
}

const EMPTY_QUERY_FORM: QueryFormState = {
  providerRequestId: '',
  decision: 'none',
  amountMicrocredits: 0,
  reason: '',
  idempotencyKey: '',
}

/** 新建查询表单：默认携带一个打开期内稳定的幂等键；用户可编辑 / 清空。 */
function freshQueryForm(prefix: string): QueryFormState {
  return { ...EMPTY_QUERY_FORM, idempotencyKey: newCallLogRecoveryIdempotencyKey(prefix) }
}

/** 校验失败的稳定文案键；null = 通过。 */
type QueryFormError = 'emptyReason' | 'amountInvalid' | null

const QUERY_FORM_ERROR_KEYS = {
  emptyReason: 'admin.logs.queryTask.emptyReason',
  amountInvalid: 'admin.logs.queryTask.amountInvalid',
} as const

/** 批量回执稳定错误码 → 稳定文案键；媒体恢复与查询回执共用同一套后端词汇。 */
const RECEIPT_ERROR_KEYS: Record<string, MessageKey> = {
  invalid_request: 'admin.logs.queryTask.error.invalidRequest',
  call_log_not_found: 'admin.logs.queryTask.error.callLogNotFound',
  call_log_no_task: 'admin.logs.queryTask.error.callLogNoTask',
  task_recovery_failed: 'admin.logs.queryTask.error.taskRecoveryFailed',
  recovery_conflict: 'admin.logs.queryTask.error.recoveryConflict',
}

/** 未登记的回执码回退到通用失败文案，不吞成成功。 */
function receiptErrorKey(code: string | undefined): MessageKey {
  if (code === undefined || code === '') return 'admin.logs.queryTask.error.unknown'
  return RECEIPT_ERROR_KEYS[code] ?? 'admin.logs.queryTask.error.unknown'
}

/** 单条查询失败原因 → 稳定文案键；按 HTTP status 映射，与适配器口径一致。 */
const QUERY_REASON_KEYS: Record<CallLogUpstreamTaskFailureReason, MessageKey> = {
  invalid: 'admin.logs.queryTask.error.invalidRequest',
  forbidden: 'admin.logs.queryTask.error.forbidden',
  not_found: 'admin.logs.queryTask.error.callLogNotFound',
  conflict: 'admin.logs.queryTask.error.conflict',
  unavailable: 'admin.logs.queryTask.error.unavailable',
  unknown: 'admin.logs.queryTask.error.unknown',
}

/** 校验：携带决策时原因必填；`restore_charge` 金额必须为正；不携带决策不校验。 */
function validateQueryForm(form: QueryFormState): QueryFormError {
  if (form.decision === 'none') return null
  if (form.reason.trim() === '') return 'emptyReason'
  if (form.decision === 'restore_charge' && !(form.amountMicrocredits > 0)) return 'amountInvalid'
  return null
}

/** 查询表单 → 域草稿；可选字段留空省略，决策仅在选择时携带。 */
function queryDraftFromForm(logId: string, form: QueryFormState): CallLogUpstreamTaskDraft {
  const draft: CallLogUpstreamTaskDraft = { logId }
  if (form.providerRequestId.trim() !== '') draft.providerRequestId = form.providerRequestId.trim()
  if (form.decision !== 'none') {
    draft.decision = form.decision
    if (form.decision === 'restore_charge') draft.amountMicrocredits = form.amountMicrocredits
    draft.reason = form.reason.trim()
  }
  if (form.idempotencyKey.trim() !== '') draft.idempotencyKey = form.idempotencyKey.trim()
  return draft
}

/** 单条查询结果展示：上游处理中 / 成功 / 失败 / 取消与恢复状态如实区分，不伪造成功。 */
function QueryTaskResultView({ task }: { task: CallLogUpstreamTask }) {
  const t = useT()
  const processing = (task.providerStatus === 'processing' || task.providerStatus === 'pending') && !task.recovered
  const detailLines: Array<[string, string | undefined]> = [
    [t('admin.logs.queryTask.result.taskId'), task.taskId],
    [t('admin.logs.queryTask.result.orderId'), task.orderId],
    [t('admin.logs.queryTask.result.status'), task.status],
    [t('admin.logs.queryTask.result.providerStatus'), task.providerStatus],
  ]
  return (
    <div className="flex flex-col gap-1 text-caption">
      {processing ? <p className="text-warning">{t('admin.logs.queryTask.result.processing')}</p> : null}
      <p className="text-fg">
        {task.recovered ? t('admin.logs.queryTask.result.recovered') : t('admin.logs.queryTask.result.notRecovered')}
        {task.replayed ? ` · ${t('admin.logs.queryTask.result.replayed')}` : ''}
      </p>
      {detailLines
        .filter(([, value]) => value !== undefined && value !== '')
        .map(([label, value]) => (
          <p key={label} className="text-muted">{label}: <span className="text-fg">{value}</span></p>
        ))}
      {task.resource !== undefined ? (
        <p className="text-muted">
          {t('admin.logs.queryTask.result.resource')}:{' '}
          <span className="text-fg">{task.resource.kind} {task.resource.name}（{task.resource.id}）</span>
        </p>
      ) : null}
    </div>
  )
}

/** 单条查询失败：按分类原因展示对应文案，不统一落成通用不可用。 */
function QueryTaskErrorView({ reason }: { reason: CallLogUpstreamTaskFailureReason }) {
  const t = useT()
  return <p className="text-caption text-danger">{t(QUERY_REASON_KEYS[reason])}</p>
}

/** 批量查询逐条回执：成功带供应商状态 / 资源名；失败原样展示错误码文案。 */
function QueryReceiptLine({ receipt }: { receipt: CallLogUpstreamTaskReceipt }) {
  const t = useT()
  if (receipt.error !== undefined && receipt.error !== '') {
    return (
      <li className="text-danger">
        {t('admin.logs.queryTask.entryError', { logId: receipt.logId, error: t(receiptErrorKey(receipt.error)) })}
      </li>
    )
  }
  const task = receipt.task
  const detail = [
    task?.providerStatus,
    task?.recovered ? t('admin.logs.queryTask.result.recovered') : t('admin.logs.queryTask.result.notRecovered'),
    task?.resource?.name,
  ]
    .filter(Boolean)
    .join(' · ')
  return <li className="text-success">{receipt.logId}{detail ? ` · ${detail}` : ''}</li>
}

/** 单条上游任务查询弹窗：可选请求 ID / 退款决策 / 幂等键；未接通由装配层归一 null。 */
export function CallLogQueryTaskDialog(props: {
  open: boolean
  target: AdminRow | null
  submitting: boolean
  outcome: CallLogUpstreamTaskOutcome | null
  onClose: () => void
  onSubmit: (draft: CallLogUpstreamTaskDraft) => void
}) {
  const t = useT()
  const resetKey = props.target ? String(props.target.id ?? '') : null
  const [form, setForm] = useState<QueryFormState>(() => freshQueryForm('log-query-task'))
  const [error, setError] = useState<QueryFormError>(null)

  useEffect(() => {
    setForm(freshQueryForm('log-query-task'))
    setError(null)
  }, [resetKey])

  const decisionOptions = [
    { value: 'none', label: t('admin.logs.queryTask.decision.none') },
    { value: 'restore_charge', label: t('admin.logs.recover.decision.restoreCharge') },
    { value: 'waive', label: t('admin.logs.recover.decision.waive') },
  ]

  const submit = () => {
    const failure = validateQueryForm(form)
    setError(failure)
    if (failure !== null || props.target === null) return
    props.onSubmit(queryDraftFromForm(String(props.target.id), form))
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.logs.queryTask.title')}
      busy={props.submitting}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('admin.common.cancel')}</Button>
          <Button variant="default" disabled={props.submitting} onClick={() => submit()}>
            {props.submitting ? t('admin.logs.queryTask.submitting') : t('admin.logs.queryTask.submit')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">{rowSummary(props.target ?? {})}</p>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.providerRequestId')}</span>
          <Input
            aria-label={t('admin.logs.queryTask.providerRequestId')}
            value={form.providerRequestId}
            onChange={(event) => setForm((current) => ({ ...current, providerRequestId: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.decision')}</span>
          <Select
            value={form.decision}
            options={decisionOptions}
            onValueChange={(next) => setForm((current) => ({ ...current, decision: next as QueryDecision }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.amount')}</span>
          <InputNumber
            min={0}
            disabled={form.decision !== 'restore_charge'}
            value={form.decision === 'restore_charge' ? form.amountMicrocredits : 0}
            onChange={(next) => setForm((current) => ({ ...current, amountMicrocredits: next ?? 0 }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.reason')}</span>
          <Textarea
            aria-label={t('admin.logs.queryTask.reason')}
            rows={3}
            value={form.reason}
            onChange={(event) => setForm((current) => ({ ...current, reason: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.idempotencyKey')}</span>
          <Input
            value={form.idempotencyKey}
            onChange={(event) => setForm((current) => ({ ...current, idempotencyKey: event.target.value }))}
          />
        </label>
        {error !== null ? <p className="text-caption text-danger">{t(QUERY_FORM_ERROR_KEYS[error])}</p> : null}
        {props.outcome !== null && props.outcome.ok ? (
          <QueryTaskResultView task={props.outcome.task} />
        ) : props.outcome !== null ? (
          <QueryTaskErrorView reason={props.outcome.reason} />
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}

/** 批量上游任务查询弹窗：勾选上限 50 条，共享可选退款决策，逐条回执如实展示。 */
export function CallLogBatchQueryDialog(props: {
  open: boolean
  rows: AdminRow[]
  selectedIds: ReadonlySet<string>
  submitting: boolean
  result: CallLogUpstreamTaskBatchResult | null
  onToggle: (id: string, checked: boolean) => void
  onClose: () => void
  onSubmit: (drafts: CallLogUpstreamTaskDraft[]) => void
}) {
  const t = useT()
  const [form, setForm] = useState<QueryFormState>(() => freshQueryForm('log-query-batch'))
  const [error, setError] = useState<QueryFormError>(null)

  useEffect(() => {
    setForm(freshQueryForm('log-query-batch'))
    setError(null)
  }, [props.open])

  const decisionOptions = [
    { value: 'none', label: t('admin.logs.queryTask.decision.none') },
    { value: 'restore_charge', label: t('admin.logs.recover.decision.restoreCharge') },
    { value: 'waive', label: t('admin.logs.recover.decision.waive') },
  ]

  const available = props.rows.slice(0, CALL_LOG_RECOVERY_BATCH_LIMIT)
  const overLimit = props.rows.length > CALL_LOG_RECOVERY_BATCH_LIMIT

  const submit = () => {
    const failure = validateQueryForm(form)
    setError(failure)
    if (failure !== null || props.selectedIds.size === 0) return
    const drafts = available
      .filter((row) => props.selectedIds.has(String(row.id ?? '')))
      .map((row) => queryDraftFromForm(String(row.id ?? ''), form))
    props.onSubmit(drafts)
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.logs.queryTask.batchTitle')}
      busy={props.submitting}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('admin.common.cancel')}</Button>
          <Button
            variant="default"
            disabled={props.submitting || props.selectedIds.size === 0}
            onClick={() => submit()}
          >
            {props.submitting ? t('admin.logs.queryTask.submitting') : t('admin.logs.queryTask.submit')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">
          {t('admin.logs.queryTask.batchLimit', { count: String(CALL_LOG_RECOVERY_BATCH_LIMIT) })}
          {overLimit ? `（${props.rows.length}）` : ''}
        </p>
        <div className="flex max-h-48 flex-col gap-1 overflow-y-auto rounded-md border border-line p-2">
          {available.map((row) => {
            const id = String(row.id ?? '')
            const checked = props.selectedIds.has(id)
            return (
              <label key={id} className="flex items-center gap-2 text-caption">
                <input
                  type="checkbox"
                  checked={checked}
                  onChange={(event) => props.onToggle(id, event.target.checked)}
                />
                <span className="min-w-0 flex-1 truncate">{rowSummary(row)}</span>
                <span className="text-muted">{String(row.status ?? '')}</span>
              </label>
            )
          })}
        </div>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.decision')}</span>
          <Select
            value={form.decision}
            options={decisionOptions}
            onValueChange={(next) => setForm((current) => ({ ...current, decision: next as QueryDecision }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.amount')}</span>
          <InputNumber
            min={0}
            disabled={form.decision !== 'restore_charge'}
            value={form.decision === 'restore_charge' ? form.amountMicrocredits : 0}
            onChange={(next) => setForm((current) => ({ ...current, amountMicrocredits: next ?? 0 }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.reason')}</span>
          <Textarea
            aria-label={t('admin.logs.queryTask.reason')}
            rows={3}
            value={form.reason}
            onChange={(event) => setForm((current) => ({ ...current, reason: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.queryTask.idempotencyKey')}</span>
          <Input
            value={form.idempotencyKey}
            onChange={(event) => setForm((current) => ({ ...current, idempotencyKey: event.target.value }))}
          />
        </label>
        {error !== null ? <p className="text-caption text-danger">{t(QUERY_FORM_ERROR_KEYS[error])}</p> : null}
        {props.result !== null ? (
          <div className="flex flex-col gap-1">
            <p className="text-caption text-muted">{t('admin.logs.queryTask.batchReceipt')}</p>
            <ul className="flex flex-col gap-1 text-caption">
              {props.result.items.map((receipt) => <QueryReceiptLine key={receipt.logId} receipt={receipt} />)}
            </ul>
          </div>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}

/** URL 转存恢复弹窗：上游 URL / 可选请求 ID / 决策 / 金额 / 原因 / 幂等键；未接通由装配层归一 null。 */
export function CallLogUrlRecoveryDialog(props: {
  open: boolean
  target: AdminRow | null
  submitting: boolean
  receipt: CallLogRecoveryReceipt | null
  onClose: () => void
  onSubmit: (draft: CallLogUrlRecoveryDraft) => void
}) {
  const t = useT()
  const { form, setForm, error, setError, validate, toUrlDraft } = useRecoveryForm(
    props.target ? String(props.target.id ?? '') : null,
    'log-url-recover',
  )

  const decisionOptions = [
    { value: 'restore_charge', label: t('admin.logs.recover.decision.restoreCharge') },
    { value: 'waive', label: t('admin.logs.recover.decision.waive') },
  ]

  const submit = () => {
    const failure = validate(true)
    setError(failure)
    if (failure !== null || props.target === null) return
    props.onSubmit(toUrlDraft(String(props.target.id)))
  }

  return (
    <WorkspaceDialog
      open={props.open}
      title={t('admin.logs.recoverUrl.title')}
      busy={props.submitting}
      onClose={props.onClose}
      footer={
        <>
          <Button variant="outline" onClick={props.onClose}>{t('admin.common.cancel')}</Button>
          <Button variant="default" disabled={props.submitting} onClick={() => submit()}>
            {props.submitting ? t('admin.logs.recover.submitting') : t('admin.logs.recover.submit')}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-caption text-muted">{rowSummary(props.target ?? {})}</p>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recoverUrl.url')}</span>
          <Input
            aria-label={t('admin.logs.recoverUrl.url')}
            value={form.url}
            onChange={(event) => setForm((current) => ({ ...current, url: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recoverUrl.providerRequestId')}</span>
          <Input
            aria-label={t('admin.logs.recoverUrl.providerRequestId')}
            value={form.providerRequestId}
            onChange={(event) =>
              setForm((current) => ({ ...current, providerRequestId: event.target.value }))
            }
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.decision')}</span>
          <Select
            aria-label={t('admin.logs.recover.decision')}
            value={form.decision}
            options={decisionOptions}
            onValueChange={(next) => setForm((current) => ({ ...current, decision: next as CallLogRecoveryDecision }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.amount')}</span>
          <InputNumber
            min={0}
            disabled={form.decision === 'waive'}
            value={form.decision === 'waive' ? 0 : form.amountMicrocredits}
            onChange={(next) => setForm((current) => ({ ...current, amountMicrocredits: next ?? 0 }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.reason')}</span>
          <Textarea
            aria-label={t('admin.logs.recover.reason')}
            rows={3}
            value={form.reason}
            onChange={(event) => setForm((current) => ({ ...current, reason: event.target.value }))}
          />
        </label>
        <label className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.logs.recover.idempotencyKey')}</span>
          <Input
            value={form.idempotencyKey}
            onChange={(event) => setForm((current) => ({ ...current, idempotencyKey: event.target.value }))}
          />
        </label>
        {error !== null ? <p className="text-caption text-danger">{t(FORM_ERROR_KEYS[error])}</p> : null}
        {props.receipt !== null ? (
          <ul className="flex flex-col gap-1 text-caption">
            <ReceiptLine receipt={props.receipt} />
          </ul>
        ) : null}
      </div>
    </WorkspaceDialog>
  )
}
