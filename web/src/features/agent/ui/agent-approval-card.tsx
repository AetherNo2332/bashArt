import { useState } from 'react'
import { ShieldCheck, ShieldAlert } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Tag } from '@/shared/ui/tag'
import type { ApprovalDecision } from '../api/ports'
import type { AgentApprovalSnapshot, ApprovalObject } from '../model/types'

/**
 * 审批卡：标题 / 徽标 / 对象清单（逐项允许或跳过）/ 拒绝理由 / 同意或暂不执行。
 * 审批合同缺口 B-06：未接入时操作 disabled，仅展示示例 / 空态。
 */

const REASON_MAX_LENGTH = 2000

export interface AgentApprovalCardProps {
  approval: AgentApprovalSnapshot
  connected: boolean
  onDecide: (decision: ApprovalDecision, reason: string) => void
}

function ObjectRow({
  object,
  disabled,
  onAllow,
  onSkip,
}: {
  object: ApprovalObject
  disabled: boolean
  onAllow: () => void
  onSkip: () => void
}) {
  const t = useT()
  return (
    <div className="flex items-center gap-2 rounded-md bg-sunken px-3 py-2">
      <span className="min-w-0 flex-1 truncate text-ui text-fg">{object.label}</span>
      {object.decision === 'pending' ? (
        <Tag tone="warning">{t('agent.approval.badge')}</Tag>
      ) : object.decision === 'allow' ? (
        <Tag tone="success">{t('agent.approval.allow')}</Tag>
      ) : (
        <Tag tone="default">{t('agent.approval.skip')}</Tag>
      )}
      <Button variant="ghost" size="sm" disabled={disabled} onClick={onAllow}>
        <ShieldCheck className="size-3.5" />
        {t('agent.approval.allow')}
      </Button>
      <Button variant="ghost" size="sm" disabled={disabled} onClick={onSkip}>
        <ShieldAlert className="size-3.5" />
        {t('agent.approval.skip')}
      </Button>
    </div>
  )
}

export function AgentApprovalCard({ approval, connected, onDecide }: AgentApprovalCardProps) {
  const t = useT()
  const [reason, setReason] = useState(approval.reason)
  const decidedCount = approval.objects.filter((object) => object.decision !== 'pending').length
  const allowAllLabel = decidedCount > 0 ? t('agent.approval.allowAll') : t('agent.approval.confirm')

  return (
    <section
      aria-label={t('agent.approval.badge')}
      className="mx-3 mt-2 flex shrink-0 flex-col gap-2 rounded-lg border border-warning-soft bg-warning-soft p-3"
    >
      <div className="flex items-center gap-2">
        <Tag tone="warning">{t('agent.approval.badge')}</Tag>
        <span className="text-ui font-medium text-fg">{approval.title}</span>
      </div>

      <div className="flex flex-col gap-1.5">
        <span className="text-caption text-muted">{t('agent.approval.objects')}</span>
        {approval.objects.map((object) => (
          <ObjectRow
            key={object.opId}
            object={object}
            disabled={!connected}
            onAllow={() => onDecide('allow', reason)}
            onSkip={() => onDecide('skip', reason)}
          />
        ))}
      </div>

      <label className="flex flex-col gap-1">
        <span className="text-caption text-muted">{t('agent.approval.reasonLabel')}</span>
        <textarea
          value={reason}
          maxLength={REASON_MAX_LENGTH}
          disabled={!connected}
          onChange={(event) => setReason(event.target.value)}
          placeholder={t('agent.approval.reasonPlaceholder')}
          className="w-full resize-none rounded-md border border-transparent bg-surface px-3 py-2 text-ui text-fg placeholder:text-faint focus:shadow-none focus-visible:outline-none! disabled:bg-control-surface-disabled disabled:text-faint"
        />
      </label>

      <div className="flex items-center justify-end gap-2">
        {!connected ? (
          <span className="text-caption text-faint">{t('agent.approval.disabled')}</span>
        ) : null}
        <Button variant="ghost" size="sm" disabled={!connected} onClick={() => onDecide('defer', reason)}>
          {t('agent.approval.defer')}
        </Button>
        <Button variant="default" size="sm" disabled={!connected} onClick={() => onDecide('allow', reason)}>
          {allowAllLabel}
        </Button>
      </div>
    </section>
  )
}
