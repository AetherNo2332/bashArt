import * as Dialog from '@radix-ui/react-dialog'
import { Sparkles, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { Input } from '@/shared/ui/input'
import { filterScenes } from '../model/rules'
import type { WorkbenchCategory, WorkbenchScene } from '../model/types'

interface SceneLibraryModalProps {
  open: boolean
  categories: WorkbenchCategory[]
  scenes: WorkbenchScene[]
  selectedSceneId: string | null
  onSelect: (id: string) => void
  onClose: () => void
}

/** 出品场景库弹窗：分类 rail + 搜索 + 场景卡片网格，选中回填到表单。 */
export function SceneLibraryModal({
  open,
  categories,
  scenes,
  selectedSceneId,
  onSelect,
  onClose,
}: SceneLibraryModalProps) {
  const t = useT()
  const [categoryId, setCategoryId] = useState<string | null>(null)
  const [keyword, setKeyword] = useState('')

  const filtered = useMemo(
    () => filterScenes(scenes, { categoryId, keyword }),
    [scenes, categoryId, keyword],
  )

  const pick = (id: string) => {
    onSelect(id)
    onClose()
  }

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal flex max-h-[calc(100vh-2rem)] w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col gap-3 rounded-2xl border border-line bg-elevated shadow-xl">
          <header className="flex items-center justify-between gap-3 border-b border-line px-6 pb-3 pt-4">
            <Dialog.Title className="text-heading font-semibold text-fg">
              {t('workbench.sceneLibrary.title')}
            </Dialog.Title>
            <Dialog.Close asChild>
              <button
                type="button"
                aria-label={t('workbench.common.close')}
                onClick={onClose}
                className="inline-flex h-control-sm w-control-sm items-center justify-center rounded-md text-faint hover:bg-line-subtle hover:text-fg"
              >
                <X />
              </button>
            </Dialog.Close>
          </header>

          <div className="flex min-h-0 flex-1 gap-3">
            <nav className="flex w-44 shrink-0 flex-col gap-0.5 overflow-y-auto border-r border-line p-3">
              <button
                type="button"
                aria-pressed={categoryId === null}
                onClick={() => setCategoryId(null)}
                className={cn(
                  'rounded-md px-3 py-2 text-ui text-muted transition-colors hover:bg-sunken hover:text-fg',
                  categoryId === null && 'bg-control-selected-bg text-control-selected-fg',
                )}
              >
                {t('workbench.sceneLibrary.allCategories')}
              </button>
              {categories.map((category) => (
                <button
                  key={category.id}
                  type="button"
                  aria-pressed={categoryId === category.id}
                  onClick={() => setCategoryId(category.id)}
                  className={cn(
                    'rounded-md px-3 py-2 text-ui text-muted transition-colors hover:bg-sunken hover:text-fg',
                    categoryId === category.id && 'bg-control-selected-bg text-control-selected-fg',
                  )}
                >
                  {category.title}
                </button>
              ))}
            </nav>

            <div className="flex min-w-0 flex-1 flex-col gap-3 px-5 pb-5">
              <Input
                value={keyword}
                onChange={(event) => setKeyword(event.target.value)}
                placeholder={t('workbench.sceneLibrary.searchPlaceholder')}
                aria-label={t('workbench.sceneLibrary.searchPlaceholder')}
              />
              {filtered.length === 0 ? (
                <div className="flex flex-1 items-center justify-center text-body text-muted">
                  {t('workbench.sceneLibrary.emptyTitle')}
                </div>
              ) : (
                <div className="grid grid-cols-2 gap-3 overflow-y-auto">
                  <button
                    type="button"
                    aria-pressed={selectedSceneId === null}
                    onClick={() => pick('')}
                    className={cn(
                      'flex flex-col items-start gap-1 rounded-lg border border-dashed border-line bg-sunken p-4 text-left transition-colors',
                      selectedSceneId === null && 'border-line-strong bg-control-selected-bg',
                    )}
                  >
                    <Sparkles />
                    <span className="text-body font-semibold text-fg">{t('workbench.scene.freeCreate')}</span>
                  </button>
                  {filtered.map((scene) => {
                    const selected = selectedSceneId === scene.id
                    return (
                      <button
                        key={scene.id}
                        type="button"
                        aria-pressed={selected}
                        onClick={() => pick(scene.id)}
                        className={cn(
                          'flex flex-col items-start gap-1 rounded-lg bg-sunken p-4 text-left transition-colors',
                          selected
                            ? 'border border-line-strong bg-control-selected-bg'
                            : 'hover:bg-control-surface-hover',
                        )}
                      >
                        <span className="text-body font-semibold text-fg">{scene.title}</span>
                        {scene.description ? (
                          <span className="text-caption text-muted">{scene.description}</span>
                        ) : null}
                      </button>
                    )
                  })}
                </div>
              )}
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
