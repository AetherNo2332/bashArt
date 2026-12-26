import { useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import { FolderPlus, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { EmptyState } from './empty-state'
import type { SkillLibraryCategory } from '../model/types'

export interface CategoryManagementDialogProps {
  open: boolean
  categories: SkillLibraryCategory[]
  available: boolean
  onClose: () => void
  onCreate: (name: string) => Promise<boolean>
  onDelete: (categoryId: string) => Promise<void>
}

/** 个人分类管理弹窗：清单 + 新建输入框 + 删除。 */
export function CategoryManagementDialog(props: CategoryManagementDialogProps) {
  const t = useT()
  const { open, categories, available, onClose, onCreate, onDelete } = props
  const [name, setName] = useState('')
  const [creating, setCreating] = useState(false)

  if (!open) return null

  const submitCreate = () => {
    const trimmed = name.trim()
    if (!trimmed || creating || !available) return
    setCreating(true)
    void onCreate(trimmed)
      .then((ok) => {
        if (ok) setName('')
      })
      .finally(() => setCreating(false))
  }

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">
            {t('skills.category.manage')}
          </Dialog.Title>

          <div className="flex flex-col gap-3 px-4 py-3">
            <div className="flex items-center gap-2">
              <Input
                value={name}
                disabled={!available || creating}
                placeholder={t('skills.category.namePlaceholder')}
                onChange={(event) => setName(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault()
                    submitCreate()
                  }
                }}
              />
              <Button
                variant="outline"
                size="sm"
                disabled={!available || creating || name.trim() === ''}
                onClick={submitCreate}
              >
                <FolderPlus className="size-3.5" />
                {t('skills.category.new')}
              </Button>
            </div>

            {categories.length === 0 ? (
              <EmptyState title={t('skills.common.empty')} />
            ) : (
              <ul className="flex flex-col gap-1">
                {categories.map((category) => (
                  <li
                    key={category.id}
                    className="flex h-9 items-center gap-2 rounded-md px-3 text-ui text-fg"
                  >
                    <span className="min-w-0 flex-1 truncate">{category.name}</span>
                    <Tag tone={category.scope === 'platform' ? 'info' : 'default'}>
                      {category.scope === 'platform'
                        ? t('skills.category.platform')
                        : t('skills.category.personal')}
                    </Tag>
                    <button
                      type="button"
                      aria-label={t('skills.category.delete')}
                      disabled={!available || category.scope !== 'personal'}
                      onClick={() => void onDelete(category.id)}
                      className="inline-flex items-center rounded-xs text-muted transition-colors hover:bg-line-subtle hover:text-danger disabled:cursor-not-allowed disabled:bg-transparent disabled:text-muted disabled:hover:bg-transparent disabled:hover:text-muted"
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  </li>
                ))}
              </ul>
            )}

            <div className="flex justify-end">
              <Button variant="ghost" size="sm" onClick={onClose}>
                {t('skills.common.close')}
              </Button>
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
