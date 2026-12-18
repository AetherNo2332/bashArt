import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { cn } from '@/shared/ui/cn'
import { SKILL_SCOPES } from '../model/types'
import type { SkillScope } from '../model/types'

const SCOPE_LABEL_KEY: Record<SkillScope, string> = {
  public: 'skills.scope.public',
  mine: 'skills.scope.mine',
  created: 'skills.scope.created',
  favorites: 'skills.scope.favorites',
}

export interface ScopeRailProps {
  scope: SkillScope
  counts: Record<SkillScope, number>
  onScope: (scope: SkillScope) => void
}

/** 技能库范围导航：广场 / 我的 / 创建 / 收藏，各项附计数。 */
export function ScopeRail(props: ScopeRailProps) {
  const t = useT()
  return (
    <nav aria-label={t('skills.page.title')} className="flex w-full flex-col gap-1">
      {SKILL_SCOPES.map((scope) => {
        const selected = scope === props.scope
        return (
          <button
            key={scope}
            type="button"
            aria-pressed={selected}
            onClick={() => props.onScope(scope)}
            className={cn(
              'flex h-9 items-center gap-2 rounded-md px-3 text-ui text-muted',
              'transition-colors duration-[var(--motion-dur-fast)]',
              'hover:bg-line-subtle hover:text-fg',
              selected && 'bg-control-selected-bg text-control-selected-fg',
            )}
          >
            <span className="min-w-0 flex-1 truncate text-left">{t(SCOPE_LABEL_KEY[scope] as MessageKey)}</span>
            <span className="text-caption text-muted">{t('skills.scope.count', { count: props.counts[scope] })}</span>
          </button>
        )
      })}
    </nav>
  )
}
