import { Library, Sparkles } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import type { WorkbenchScene } from '../model/types'

interface SceneSectionProps {
  currentScene: WorkbenchScene | null
  quickScenes: WorkbenchScene[]
  onSelectScene: (id: string) => void
  onOpenLibrary: () => void
}

/** 出品场景：当前场景 + 常用场景 chips + 场景库入口。 */
export function SceneSection({
  currentScene,
  quickScenes,
  onSelectScene,
  onOpenLibrary,
}: SceneSectionProps) {
  const t = useT()

  const chipClass = (selected: boolean) =>
    cn(
      'inline-flex items-center gap-1 whitespace-nowrap rounded-md border px-2 py-1 text-body transition-colors',
      selected
        ? 'border-info-soft bg-info-soft text-info'
        : 'border-tag-border bg-tag-bg text-tag-fg hover:bg-line-subtle',
    )

  return (
    <section className="flex flex-col gap-2">
      <span className="text-label uppercase tracking-[var(--ls-caps)] text-faint">
        {t('workbench.scene.label')}
      </span>
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          aria-pressed={currentScene === null}
          onClick={() => onSelectScene('')}
          className={chipClass(currentScene === null)}
        >
          <Sparkles />
          {t('workbench.scene.freeCreate')}
        </button>
        {quickScenes.map((scene) => {
          const selected = currentScene?.id === scene.id
          return (
            <button
              key={scene.id}
              type="button"
              aria-pressed={selected}
              aria-label={selected ? t('workbench.scene.current') : undefined}
              onClick={() => onSelectScene(scene.id)}
              className={chipClass(selected)}
            >
              {scene.title}
            </button>
          )
        })}
        <Button variant="ghost" size="sm" onClick={onOpenLibrary}>
          <Library />
          {t('workbench.scene.openLibrary')}
        </Button>
      </div>
    </section>
  )
}
