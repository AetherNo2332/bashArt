import { AlertTriangle, RefreshCw } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import type { MessageError } from '../model/types'

/**
 * 错误卡：诊断号 / Run ID / 重试。重试在后端缺口未接时为 disabled 占位。
 */

export interface AgentErrorCardProps {
  error: MessageError
  canRetry: boolean
  onRetry: () => void
}

export function AgentErrorCard({ error, canRetry, onRetry }: AgentErrorCardProps) {
  const t = useT()
  return (
    <div className="flex flex-col gap-2 rounded-md border border-danger-soft bg-danger-soft px-3 py-2">
      <div className="flex items-center gap-2 text-danger">
        <AlertTriangle className="size-4" />
        <span className="text-ui font-medium">{t('agent.message.error.title')}</span>
      </div>
      <p className="text-caption text-fg">{error.message}</p>
      {error.runId ? (
        <div className="text-caption text-muted">
          {t('agent.message.error.runId' as MessageKey, { runId: error.runId })}
        </div>
      ) : null}
      {error.diagnostic ? (
        <div className="text-caption text-muted">
          {t('agent.message.error.diagnostic' as MessageKey, { diagnostic: error.diagnostic })}
        </div>
      ) : null}
      <Button variant="outline" size="sm" disabled={!canRetry} onClick={onRetry}>
        <RefreshCw className="size-3.5" />
        {t('agent.message.error.retry')}
      </Button>
    </div>
  )
}
