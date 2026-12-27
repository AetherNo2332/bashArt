import { Confirmation, ConfirmationAction, ConfirmationActions, ConfirmationRequest, ConfirmationTitle } from '@/shared/ui/ai-elements/confirmation'
import { ArtifactHeader, ArtifactContent, ArtifactActions } from '@/shared/ui/ai-elements/artifact'
import { Textarea } from '@/shared/ui/textarea'
import { Film, ImagePlus, LoaderCircle, MessageSquare, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import type { TagTone } from '@/shared/ui/tag'
import type { ApprovalDecision } from '../api/ports'
import {
  approvalCanApprove,
  approvalDecidedCount,
  approvalOpTone,
  approvalOperationLabelKey,
} from '../model/approval'
import type { AgentApprovalSnapshot, ApprovalObject } from '../model/types'

/**
 * 审批卡：标题 / 徽标 / 对象清单（逐项允许或跳过）/ 拒绝理由（可选）/ 同意或暂不执行。
 *
 * 拒绝理由不进入审批合同：拒绝成功后由对话 hook 以用户消息发给 Agent（见
 * use-agent-conversation 的 decideApproval）。审批链本身（gateway → Node → store）
 * 保持只认 decision + idempotency_key。
 * 审批合同缺口 B-06：未接入时操作 disabled，仅展示示例 / 空态。
 * 外观对齐老 AgentApprovalCard：raised 表面卡、30px 图标块、10px 圆角对象卡、116px 主按钮。
 */

const REASON_MAX_LENGTH = 2000

const OP_TONE_CLASS: Record<TagTone, string> = {
  default: 'bg-line-subtle text-muted',
  success: 'bg-success-soft text-success',
  warning: 'bg-warning-soft text-warning',
  danger: 'bg-danger-soft text-danger',
  info: 'bg-info-soft text-info',
}

export interface AgentApprovalCardProps {
  approval: AgentApprovalSnapshot
  connected: boolean
  onDecide: (decision: ApprovalDecision, reason: string) => void
  /** 提交中（端口回执缺口；预留态）。 */
  submitting?: boolean
  /** 定位画布对象（由装配层注入）。 */
  onFocusNode?: (nodeId: string) => void
}

function ObjectRow({
  object,
  disabled,
  onAllow,
  onSkip,
  onFocusNode,
}: {
  object: ApprovalObject
  disabled: boolean
  onAllow: () => void
  onSkip: () => void
  onFocusNode?: (nodeId: string) => void
}) {
  const t = useT()
  const opLabelKey = approvalOperationLabelKey(object.operation)
  const opTone = approvalOpTone(object.operation)

  const title =
    object.nodeId && onFocusNode ? (
      <button
        type="button"
        title={t('agent.approval.focusNode')}
        className="min-w-0 flex-1 truncate rounded-md px-1.5 py-0.5 text-left text-caption font-semibold text-fg hover:bg-info-soft hover:text-info"
        onClick={() => object.nodeId && onFocusNode(object.nodeId)}
      >
        {object.label}
      </button>
    ) : (
      <span className="min-w-0 flex-1 truncate text-caption font-semibold text-fg">{object.label}</span>
    )

  return (
    <div className="grid min-w-0 gap-1.5 rounded-chip bg-line-subtle/60 px-2.5 py-2">
      <div className="flex min-w-0 items-center gap-1.5">
        <span
          className={`flex-none rounded-sm px-1.5 py-0.5 text-label font-bold leading-4 ${OP_TONE_CLASS[opTone]}`}
        >
          {t(opLabelKey as MessageKey)}
        </span>
        <div className="flex min-w-0 items-center gap-1.5">
          {title}
          {object.nodeTypeLabel ? (
            <span className="flex-none rounded-xs bg-line-subtle px-1.5 text-label leading-tight text-muted">
              {object.nodeTypeLabel}
            </span>
          ) : null}
        </div>
      </div>

      {object.fields && object.fields.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {object.fields.map((field) => (
            <span key={field} className="rounded-xs bg-line-subtle px-1.5 py-0.5 text-label text-muted">
              {field}
            </span>
          ))}
        </div>
      ) : null}

      {object.details && object.details.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {object.details.map((detail) => (
            <span key={detail} className="rounded-xs bg-line-subtle px-1.5 py-0.5 text-label text-muted">
              {detail}
            </span>
          ))}
        </div>
      ) : null}

      {object.resultTitle ? (
        <span className="text-caption text-info">《{object.resultTitle}》</span>
      ) : null}

      {object.decision === 'pending' ? (
        <div className="flex items-center justify-end gap-1.5">
          <Button variant="ghost" size="sm" disabled={disabled} onClick={onAllow}>
            {t('agent.approval.allowItem')}
          </Button>
          <Button variant="ghost" size="sm" disabled={disabled} onClick={onSkip}>
            {t('agent.approval.skipItem')}
          </Button>
        </div>
      ) : (
        <div className="flex items-center justify-end">
          <span
            className={
              object.decision === 'allow'
                ? 'rounded-xs bg-success-soft px-1.5 py-0.5 text-label text-success'
                : 'rounded-xs bg-line-subtle px-1.5 py-0.5 text-label text-muted'
            }
          >
            {object.decision === 'allow'
              ? t('agent.approval.decided.allow')
              : t('agent.approval.decided.skip')}
          </span>
        </div>
      )}
    </div>
  )
}

export function AgentApprovalCard({
  approval,
  connected,
  onDecide,
  submitting = false,
  onFocusNode,
}: AgentApprovalCardProps) {
  const t = useT()
  // 拒绝理由是用户输入，不能用服务端审批原因（approval.reason）预填；否则不展开
  // 直接跳过也会把 Agent 的"为什么需要审批"当作用户消息发给模型。
  const [reason, setReason] = useState('')
  const [reasonOpen, setReasonOpen] = useState(false)
  const decidedCount = approvalDecidedCount(approval.objects)
  const canApprove = approvalCanApprove(approval.objects, connected, submitting)
  const allowAllLabel = decidedCount > 0 ? t('agent.approval.allowAll') : t('agent.approval.confirm')
  const reasonText = reason.trim()

  if (approval.generationRequired || approval.generation) {
    const item = approval.generation
    const Icon = item?.kind === 'video' ? Film : ImagePlus
    const busy = !connected || submitting
    return (
      <Confirmation state="approval-requested" approval={{ id: approval.approvalId }}
        role="region" aria-label={t('agent.approval.badge')} data-agent-generation-confirmation>
        <ConfirmationRequest>
          <ArtifactHeader className="flex-wrap justify-start gap-2 border-0 p-0">
            <Icon className="size-5 text-muted" />
            <ConfirmationTitle className="text-body font-semibold">
              {item ? t(item.kind === 'image' ? 'agent.mediaTask.image' : 'agent.mediaTask.video') : t('agent.activity.confirm')}
            </ConfirmationTitle>
            {item && <span className="ml-auto text-ui font-semibold tabular-nums text-fg">
              {t('agent.approval.generation.microcredits', { n: item.amountMicrocredits.toLocaleString() })}
            </span>}
          </ArtifactHeader>
          <ArtifactContent className="flex-none space-y-2 p-0">
            {item ? <>
              <p className="break-words text-caption text-muted">
                {[item.model, item.resolution, item.durationSeconds && t('agent.approval.generation.seconds', { n: item.durationSeconds })].filter(Boolean).join(' · ')}
              </p>
              <p className="max-h-[22vh] overflow-auto whitespace-pre-wrap break-words text-ui leading-relaxed text-fg">{item.prompt}</p>
            </> : <p role="alert" className="text-caption text-danger">{t('agent.approval.generationSummaryInvalid')}</p>}
            {reasonOpen && <>
              <Textarea value={reason} maxLength={REASON_MAX_LENGTH} disabled={busy}
                onChange={(event) => setReason(event.target.value)}
                placeholder={t('agent.approval.reasonPlaceholder')} aria-label={t('agent.approval.reasonLabel')} />
              <p className="text-caption text-muted">{t('agent.approval.reasonHint')}</p>
            </>}
            {!connected && <p role="status">{t('agent.approval.disabled')}</p>}
          </ArtifactContent>
          <ArtifactActions className="flex-wrap gap-2">
            <Button variant="ghost" size="sm" disabled={busy} aria-expanded={reasonOpen}
              onClick={() => setReasonOpen(!reasonOpen)}>
              <MessageSquare className="size-3.5" />{t('agent.activity.reason')}
            </Button>
            <ConfirmationActions className="ml-auto">
              <ConfirmationAction variant="ghost" disabled={busy} onClick={() => onDecide('skip', reasonText)}>
                {t('agent.activity.decline')}
              </ConfirmationAction>
              <ConfirmationAction variant="default" disabled={busy || !item} onClick={() => onDecide('allow', '')}>
                {submitting ? t('agent.approval.submitting') : t('agent.activity.generate')}
              </ConfirmationAction>
            </ConfirmationActions>
          </ArtifactActions>
        </ConfirmationRequest>
      </Confirmation>
    )
  }

  return (
    <section
      aria-label={t('agent.approval.badge')}
      className="flex min-w-0 flex-col gap-2 rounded-xl bg-raised p-5"
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="grid size-[30px] flex-none place-items-center rounded-md bg-info-soft text-info">
          <ShieldCheck className="size-4" />
        </span>
        <h3 className="min-w-0 flex-1 truncate text-body font-semibold leading-5 text-fg">
          {approval.title}
        </h3>
        <span className="flex-none rounded-full bg-info-soft px-2 py-1 text-label font-semibold leading-4 text-info">
          {t('agent.approval.badge')}
        </span>
      </div>

      <p className="text-ui leading-5 text-muted">{t('agent.approval.description')}</p>

      <div className="mt-1 flex max-h-[min(360px,42vh)] flex-col gap-2 overflow-y-auto pr-0.5">
        {approval.objects.map((object) => (
          <ObjectRow
            key={object.opId}
            object={object}
            disabled={!connected || submitting}
            onAllow={() => onDecide('allow', '')}
            onSkip={() => onDecide('skip', reasonText)}
            onFocusNode={onFocusNode}
          />
        ))}
      </div>

      <button
        type="button"
        aria-expanded={reasonOpen}
        disabled={submitting}
        onClick={() => setReasonOpen((value) => !value)}
        className="mt-2.5 inline-flex self-start rounded-sm px-1 py-0.5 text-caption text-info hover:underline"
      >
        {reasonOpen ? t('agent.approval.reasonToggle.hide') : t('agent.approval.reasonToggle.show')}
      </button>

      {reasonOpen ? (
        <>
          <textarea
            value={reason}
            maxLength={REASON_MAX_LENGTH}
            disabled={!connected}
            onChange={(event) => setReason(event.target.value)}
            placeholder={t('agent.approval.reasonPlaceholder')}
            aria-label={t('agent.approval.reasonLabel')}
            className="mt-1.5 w-full resize-none rounded-md border border-line bg-surface px-2.5 py-2 text-ui leading-relaxed text-fg placeholder:text-faint focus:shadow-none focus-visible:outline-none! disabled:bg-control-surface-disabled disabled:text-muted"
          />
          <p className="text-caption leading-5 text-muted">{t('agent.approval.reasonHint')}</p>
        </>
      ) : null}

      <div className="mt-3 flex items-center justify-end gap-2">
        {!connected ? (
          <span className="mr-auto text-label text-faint">{t('agent.approval.disabled')}</span>
        ) : null}
        <Button
          variant="outline"
          size="md"
          className="min-h-9 rounded-md px-3.5 text-ui font-semibold"
          disabled={!connected}
          onClick={() => onDecide('defer', '')}
        >
          {t('agent.approval.defer')}
        </Button>
        <Button
          variant="default"
          size="md"
          className="min-h-9 min-w-[116px] rounded-md px-3.5 text-ui font-semibold"
          disabled={!canApprove}
          onClick={() => onDecide('allow', '')}
        >
          {submitting ? <LoaderCircle className="size-3.5 animate-spin" /> : null}
          {submitting ? t('agent.approval.submitting') : allowAllLabel}
        </Button>
      </div>
    </section>
  )
}
