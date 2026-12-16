import { useState } from 'react'
import { AnimatePresence, m } from 'motion/react'
import { ListTodo, PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'

/**
 * 右上任务浮动面板：本地折叠状态，不编造任务数据；
 * 任务列表接入前只渲染空态与 gap 文案。
 */
export function CanvasTaskPanel() {
  const t = useT()
  const [open, setOpen] = useState(true)

  return (
    <section
      className="surface-float pointer-events-none shrink-0 rounded-2xl"
      aria-label={t('canvas.tasks.title')}
      data-task-panel={open ? 'open' : 'closed'}
    >
      <div className="pointer-events-auto">
      <header className="flex h-8 items-center gap-2 px-2">
        <ListTodo size={14} aria-hidden className="text-muted" />
        <span className="min-w-0 flex-1 truncate text-ui font-medium text-fg">
          {t('canvas.tasks.title')}
        </span>
        <button
          type="button"
          aria-label={open ? t('canvas.tasks.collapse') : t('canvas.tasks.expand')}
          onClick={() => setOpen((value) => !value)}
          className="flex h-7 w-7 items-center justify-center rounded-md text-muted hover:bg-line-subtle hover:text-fg"
        >
          {open ? (
            <PanelLeftClose size={15} aria-hidden />
          ) : (
            <PanelLeftOpen size={15} aria-hidden />
          )}
        </button>
      </header>

      <AnimatePresence initial={false}>
        {open ? (
          <m.div
            key="body"
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.15, ease: 'easeOut' }}
            className={cn('overflow-hidden px-3 pb-3')}
          >
            <p className="text-ui text-muted">{t('canvas.tasks.empty')}</p>
            <p className="mt-1 text-caption text-faint">{t('canvas.tasks.gap')}</p>
          </m.div>
        ) : null}
      </AnimatePresence>
      </div>
    </section>
  )
}
