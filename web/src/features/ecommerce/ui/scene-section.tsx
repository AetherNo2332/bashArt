import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { cn } from '@/shared/ui/cn'
import { ComposerBlock } from './composer-block'
import type { EcommerceSceneKind, EcommerceSceneOption } from '../model/types'
import { SCENE_KINDS } from '../model/types'

const KIND_KEYS: Record<EcommerceSceneKind, MessageKey> = {
  whiteBg: 'ecommerce.scene.kind.whiteBg',
  single: 'ecommerce.scene.kind.single',
  mainSub: 'ecommerce.scene.kind.mainSub',
  set: 'ecommerce.scene.kind.set',
  detail: 'ecommerce.scene.kind.detail',
  marketing: 'ecommerce.scene.kind.marketing',
}

/** 选场景：目录端口注入场景卡片；目录缺失时回退结构六档外壳，文案走 i18n。 */
export function SceneSection(props: {
  scenes: EcommerceSceneOption[]
  selectedId: string | null
  unavailable: boolean
  onSelect: (id: string) => void
}) {
  const t = useT()
  const { scenes, selectedId, unavailable, onSelect } = props

  const options: EcommerceSceneOption[] =
    scenes.length > 0
      ? scenes
      : SCENE_KINDS.map((kind) => ({
          id: kind,
          kind,
          label: t(KIND_KEYS[kind]!),
          note: t('ecommerce.scene.note'),
        }))

  return (
    <ComposerBlock title={t('ecommerce.scene.label')} hint={t('ecommerce.scene.note')}>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        {options.map((scene) => {
          const selected = scene.id === selectedId
          return (
            <button
              key={scene.id}
              type="button"
              aria-pressed={selected}
              disabled={unavailable}
              onClick={() => onSelect(scene.id)}
              className={cn(
                'flex flex-col gap-1 rounded-md border px-3 py-2 text-left transition-colors duration-[var(--motion-dur-fast)]',
                'disabled:cursor-not-allowed disabled:text-muted disabled:bg-control-surface-disabled disabled:border-line-subtle',
                'disabled:hover:bg-control-surface-disabled disabled:hover:border-line-subtle',
                'disabled:active:bg-control-surface-disabled disabled:active:border-line-subtle',
                selected
                  ? 'border-tag-border bg-control-selected-bg'
                  : 'border-transparent bg-control-track hover:bg-control-surface-hover',
              )}
            >
              <span className="text-ui font-medium text-fg">{scene.label}</span>
              <span className="text-label text-muted">{scene.note}</span>
            </button>
          )
        })}
      </div>
    </ComposerBlock>
  )
}
