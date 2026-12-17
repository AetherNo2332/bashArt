import { Sparkles } from 'lucide-react'
import { useAgentStore } from '../model/store'

/**
 * 场景起步胶囊：技能 / 常用场景快捷入口，点击回填草稿。
 * 技能目录缺口 B-05；无技能时不渲染胶囊。
 */

export function AgentSceneCapsules({ onPick }: { onPick: (text: string) => void }) {
  const skills = useAgentStore((state) => state.skills)
  if (skills.length === 0) return null

  return (
    <div className="flex flex-wrap items-center gap-1.5 px-3 pb-1">
      <Sparkles className="size-3.5 text-faint" />
      {skills.map((skill) => (
        <button
          key={skill.id}
          type="button"
          onClick={() => onPick(skill.label)}
          className="rounded-full bg-control-surface px-2.5 py-1 text-caption text-muted transition-colors hover:bg-control-surface-hover hover:text-fg"
        >
          {skill.label}
        </button>
      ))}
    </div>
  )
}
