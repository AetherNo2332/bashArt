import { BookMarked, Undo2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { MemoryChange, MemoryUpdate } from '../model/types'

/**
 * 记忆更新卡：标题按 pending / applied / undone 三态；变更列表 ≤4 条；撤销按钮本地态占位。
 * 撤销接口属 B-06 缺口，未接通时 `onUndo` 不传即为占位。
 */

const MAX_CHANGES = 4

const SECTION_KEY: Record<MemoryChange['section'], string> = {
  user: 'agent.message.memory.section.user',
  notes: 'agent.message.memory.section.notes',
}

const CHANGE_KEY: Record<MemoryChange['kind'], string> = {
  add: 'agent.message.memory.change.add',
  replace: 'agent.message.memory.change.replace',
  remove: 'agent.message.memory.change.remove',
}

interface AgentMemoryCardProps {
  memory: MemoryUpdate
  onUndo?: () => void
}

export function AgentMemoryCard({ memory, onUndo }: AgentMemoryCardProps) {
  const t = useT()
  const titleKey =
    memory.status === 'pending'
      ? 'agent.message.memory.titlePending'
      : memory.status === 'undone'
        ? 'agent.message.memory.titleUndone'
        : 'agent.message.memory.titleApplied'

  return (
    <div className="flex items-start gap-2 text-caption leading-5" role="status">
      <span className="grid size-5 shrink-0 place-items-center rounded-full bg-sunken text-accent">
        <BookMarked className="size-3" />
      </span>
      <div className="min-w-0 flex-1 flex flex-col gap-1">
        <div className="flex flex-wrap items-center gap-x-2">
          <span className="font-medium text-fg">{t(titleKey as MessageKey)}</span>
          {memory.summary ? <span className="opacity-70 text-muted">{memory.summary}</span> : null}
        </div>

        {memory.changes.length > 0 ? (
          <ul className={`mt-1 flex flex-col gap-0.5 ${memory.status === 'undone' ? 'line-through opacity-60' : 'opacity-70'}`}>
            {memory.changes.slice(0, MAX_CHANGES).map((change, index) => (
              <li key={index} className="text-muted">
                {t(CHANGE_KEY[change.kind] as MessageKey)} · {t(SECTION_KEY[change.section] as MessageKey)}
                {change.after ?? change.before ? `：${change.after ?? change.before}` : ''}
              </li>
            ))}
          </ul>
        ) : null}

        {memory.status === 'pending' ? (
          <span className="text-label text-faint">{t('agent.message.memory.pendingHint')}</span>
        ) : null}

        {memory.status !== 'pending' && memory.revisionId && memory.status !== 'undone' ? (
          <button
            type="button"
            aria-label={t('agent.message.memory.undo')}
            onClick={onUndo}
            className="inline-flex w-fit items-center gap-1 rounded-md text-label text-muted transition-colors hover:text-fg"
          >
            <Undo2 className="size-3.5" />
            {t('agent.message.memory.undo')}
          </button>
        ) : null}
      </div>
    </div>
  )
}
