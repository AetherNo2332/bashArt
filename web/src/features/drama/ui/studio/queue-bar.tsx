import { ListChecks } from 'lucide-react'
import { actionKeys } from '../../model/labels'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { Studio } from '../../hooks/use-drama-studio'

export function QueueBar({ studio: s }: { studio: Studio }) {
  const t = useT()
  return (
    <footer className="flex min-h-[42px] flex-wrap items-center gap-2 border-t border-line bg-raised px-4 py-1.5">
      <span className="mr-1 inline-flex items-center gap-2 text-caption font-medium text-muted">
        <ListChecks aria-hidden className="size-4 text-faint" />
        {t('drama.studio.queue.title')}
      </span>
      <div className="flex flex-wrap items-center gap-2">
        {(['dispatch', 'reconcile', 'advance'] as const).map((op) => (
          <Button
            key={op}
            size="sm"
            variant={op === 'dispatch' ? 'default' : 'outline'}
            disabled={
              s.busy || !s.queue || (op !== 'reconcile' && s.project?.status !== 'running')
            }
            onClick={() => s.queue?.(op)}
          >
            {t(actionKeys[op])}
          </Button>
        ))}
      </div>
      {s.summary ? (
        <span
          role="status"
          className="ml-auto inline-flex min-h-7 items-center rounded-md border border-line-subtle bg-sunken px-2.5 text-caption tabular-nums text-muted"
        >
          {t('drama.summary', s.summary)}
        </span>
      ) : null}
    </footer>
  )
}
