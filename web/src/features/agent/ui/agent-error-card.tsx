import { Check, ChevronDown, CircleAlert, Copy, LoaderCircle, RefreshCw } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { useCopyText } from '../hooks/use-copy-text'
import type { MessageError } from '../model/types'

/**
 * 错误卡：warning / error 双档；诊断号与 Run ID 收进折叠 details；重试按钮带重试中态。
 * 重试在后端缺口未接时由 `canRetry` 占位禁用。
 */

interface AgentErrorCardProps {
  error: MessageError
  canRetry: boolean
  onRetry: () => void
}

function RunIdCopy({ runId }: { runId: string }) {
  const t = useT()
  const { copied, copy } = useCopyText()
  return (
    <button
      type="button"
      aria-label={t('agent.message.copy')}
      onClick={(event) => copy(runId, event.currentTarget)}
      className="inline-flex items-center gap-1 rounded-xs text-label text-muted transition-colors hover:text-fg"
    >
      {copied ? <Check className="size-3 text-success" /> : <Copy className="size-3" />}
      {copied ? t('agent.message.copied') : t('agent.message.copy')}
    </button>
  )
}

export function AgentErrorCard({ error, canRetry, onRetry }: AgentErrorCardProps) {
  const t = useT()
  const severity = error.severity ?? 'error'
  const warning = severity === 'warning'
  const tone = warning
    ? {
        shell: 'border-warning-soft bg-warning-soft/40',
        icon: 'text-warning',
        iconShell: 'bg-warning-soft/60',
        title: 'agent.message.error.warningTitle',
      }
    : {
        shell: 'border-danger-soft bg-danger-soft/40',
        icon: 'text-danger',
        iconShell: 'bg-danger-soft/60',
        title: 'agent.message.error.errorTitle',
      }

  return (
    <div className={`flex w-full max-w-[560px] flex-col gap-2 rounded-xl border px-4 py-3.5 ${tone.shell}`}>
      <div className="flex items-center gap-2">
        <span className={`grid size-6 place-items-center rounded-md ${tone.iconShell} ${tone.icon}`}>
          <CircleAlert className="size-3.5" />
        </span>
        <span className="text-body font-medium text-fg">{t(tone.title as MessageKey)}</span>
      </div>
      <p className="whitespace-pre-wrap text-caption leading-6 text-muted">{error.message}</p>

      {error.diagnostic || error.runId ? (
        <details className="text-caption">
          <summary className="flex min-h-6 w-fit cursor-pointer items-center gap-1 rounded-md text-label text-muted hover:text-fg">
            <ChevronDown className="size-3 transition-transform" />
            {t('agent.message.error.diagnostics')}
          </summary>
          <div className="mt-2 flex flex-col gap-1 rounded-md bg-control-surface px-3 py-2 text-muted">
            {error.diagnostic ? (
              <span>
                {t('agent.message.error.diagnosticHint')}
                <code className="ml-1 font-mono">{error.diagnostic}</code>
              </span>
            ) : null}
            {error.runId ? (
              <span className="inline-flex items-center gap-1.5">
                {t('agent.message.error.runId', { runId: error.runId })}
                <RunIdCopy runId={error.runId} />
              </span>
            ) : null}
          </div>
        </details>
      ) : null}

      {error.meta ? <div className="text-label text-faint">{error.meta}</div> : null}

      <Button
        variant="ghost"
        size="sm"
        disabled={!canRetry || error.retrying === true}
        onClick={onRetry}
        className="mt-1 w-fit"
      >
        {error.retrying ? <LoaderCircle className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
        {error.retrying ? t('agent.message.error.retrying') : t('agent.message.error.retryRound')}
      </Button>
    </div>
  )
}
