import { Blocks, Layers3 } from 'lucide-react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { useAgentStore, type AgentStoreApi } from '../model/store'

/**
 * 场景起步胶囊：技能 / 常用场景快捷入口，点击回填草稿。
 * 技能目录缺口 B-05；无技能时不渲染胶囊。
 * 外观对齐老 AgentSceneCapsules：标题行 + 横向滚动单行胶囊（icon + 名称 + 状态 meta）。
 */

const SOURCE_META_KEY: Record<string, string> = {
  installed: 'agent.scene.skill.installed',
  default: 'agent.scene.skill.owned',
  market: 'agent.scene.skill.pending',
}

export function AgentSceneCapsules({
  onPick,
  store = useAgentStore,
}: {
  onPick: (text: string) => void
  store?: AgentStoreApi
}) {
  const t = useT()
  const skills = useStore(store, (state) => state.skills)
  if (skills.length === 0) return null

  const stopPointer = (event: React.SyntheticEvent) => event.stopPropagation()

  return (
    <div className="mx-3 mb-2 flex min-w-0 flex-col">
      <div className="flex items-center gap-1.5 text-caption text-muted">
        <Blocks aria-hidden="true" className="size-3.5" />
        <span>{t('agent.scene.heading')}</span>
      </div>
      <div className="flex gap-2 overflow-x-auto px-1 py-2">
        {skills.map((skill) => {
          const metaKey = SOURCE_META_KEY[skill.source ?? 'installed']
          return (
            <button
              key={skill.id}
              type="button"
              title={skill.description}
              onMouseDown={stopPointer}
              onPointerDown={stopPointer}
              onClick={() => onPick(skill.label)}
              className="flex shrink-0 items-center gap-1.5 rounded-full bg-control-surface px-2.5 py-1.5 text-caption text-fg transition-colors duration-[var(--motion-dur-fast)] hover:bg-control-surface-hover"
            >
              <Layers3 aria-hidden="true" className="size-3.5 text-muted" />
              <span className="whitespace-nowrap">{skill.label}</span>
              <span className="text-label text-muted">
                {metaKey ? t(metaKey as MessageKey) : null}
              </span>
            </button>
          )
        })}
      </div>
      <p className="px-1 text-label text-faint">{t('agent.scene.note')}</p>
    </div>
  )
}
