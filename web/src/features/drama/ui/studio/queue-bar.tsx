import { actionKeys } from '../../model/labels'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { Studio } from '../../hooks/use-drama-studio'
export function QueueBar({ studio: s }: { studio: Studio }) {
  const t = useT()
  return (
    <footer className="flex flex-wrap items-center gap-2 border-t border-line bg-surface p-3">
      {(['dispatch', 'reconcile', 'advance'] as const).map((op) => (
        <Button
          key={op}
          disabled={s.busy || !s.queue || (op !== 'reconcile' && s.project?.status !== 'running')}
          onClick={() => s.queue?.(op)}
        >
          {t(actionKeys[op])}
        </Button>
      ))}
      {s.summary && (
        <span role="status" className="text-ui text-muted">
          {t('drama.summary', s.summary)}
        </span>
      )}
    </footer>
  )
}
