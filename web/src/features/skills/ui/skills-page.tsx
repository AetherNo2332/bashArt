import { useCallback, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n/index'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import { useSkillDetail } from '../hooks/use-skill-detail'
import { useSkillEditorDrawer } from '../hooks/use-skill-editor-drawer'
import { useSkillInstall } from '../hooks/use-skill-install'
import { useSkillLibrary } from '../hooks/use-skill-library'
import type { SkillsPorts } from '../model/ports'
import { SKILL_PAGE_SIZES, SKILL_SORTS } from '../model/types'
import type { SkillItem, SkillSort } from '../model/types'
import { CategoryManagementDialog } from './category-management-dialog'
import { CategoryRail } from './category-rail'
import { EmptyState } from './empty-state'
import { ScopeRail } from './scope-rail'
import { SkillCard } from './skill-card'
import { SkillDetailModal } from './skill-detail-modal'
import { SkillEditorDrawer } from './skill-editor-drawer'
import { SkillInstallModal } from './skill-install-modal'

const SORT_LABEL_KEY: Record<SkillSort, string> = {
  mostAdded: 'skills.sort.mostAdded',
  latest: 'skills.sort.latest',
  updated: 'skills.sort.updated',
}

export interface SkillsPageProps {
  /** 装配层注入的端口；缺省回退未接入占位。 */
  ports?: SkillsPorts
  /** 路由层注入的工作台跳转回调（`/skills/:skillId/edit`）。 */
  onOpenWorkbench?: (skillId: string) => void
}

/** 技能库页面：编排目录、安装、编辑、删除、个人分类与详情弹窗。 */
export function SkillsPage(props: SkillsPageProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableSkillsPorts(), [props.ports])

  const library = useSkillLibrary(ports)
  const detail = useSkillDetail(ports)
  const install = useSkillInstall(ports, {
    onInstalled: () => library.reload(),
  })
  const editor = useSkillEditorDrawer(ports, {
    onSaved: () => library.reload(),
  })
  const [manageOpen, setManageOpen] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const [pendingDelete, setPendingDelete] = useState<SkillItem | null>(null)
  const [deleting, setDeleting] = useState(false)

  const toggleAdded = useCallback(
    (skill: SkillItem) => {
      setActionError(null)
      void ports
        .toggleAdded(skill.id, !skill.isAdded)
        .then(() => {
          library.reload()
          if (detail.skill?.id === skill.id) {
            detail.openDetail({ ...detail.skill, isAdded: !skill.isAdded })
          }
        })
        .catch(() => setActionError(t('skills.common.actionFailed')))
    },
    [ports, library.reload, detail, t],
  )

  const toggleFavorite = useCallback(
    (skill: SkillItem) => {
      setActionError(null)
      void ports
        .toggleFavorite(skill.id, !skill.isFavorite)
        .then(() => {
          library.reload()
          if (detail.skill?.id === skill.id) {
            detail.openDetail({ ...detail.skill, isFavorite: !skill.isFavorite })
          }
        })
        .catch(() => setActionError(t('skills.common.actionFailed')))
    },
    [ports, library.reload, detail, t],
  )

  const setLibraryCategory = useCallback(
    (skill: SkillItem, categoryId: string) => {
      setActionError(null)
      void ports
        .setLibraryCategory(skill.id, categoryId)
        .then(() => library.reload())
        .catch(() => setActionError(t('skills.card.libraryCategoryUpdateFailed')))
    },
    [ports, library.reload, t],
  )

  const handleCreateCategory = useCallback(
    async (name: string): Promise<boolean> => {
      setActionError(null)
      try {
        await ports.createCategory(name)
        library.reload()
        return true
      } catch {
        setActionError(t('skills.category.createFailed'))
        return false
      }
    },
    [ports, library.reload, t],
  )

  const handleDeleteCategory = useCallback(
    async (categoryId: string): Promise<void> => {
      setActionError(null)
      try {
        await ports.deleteCategory(categoryId)
        if (library.filter.categoryId === categoryId) {
          library.patchFilter({ categoryId: null })
        }
        library.reload()
      } catch {
        setActionError(t('skills.category.deleteFailed'))
      }
    },
    [ports, library, t],
  )

  const handleConfirmDelete = useCallback(() => {
    if (pendingDelete === null || deleting) return
    setDeleting(true)
    setActionError(null)
    const targetId = pendingDelete.id
    void ports
      .deleteSkill(targetId)
      .then(() => {
        setPendingDelete(null)
        if (detail.skill?.id === targetId) detail.close()
        library.reload()
      })
      .catch(() => setActionError(t('skills.card.deleteFailed')))
      .finally(() => setDeleting(false))
  }, [pendingDelete, deleting, ports, detail, library, t])

  const openWorkbench = useCallback(
    (skill: SkillItem) => {
      props.onOpenWorkbench?.(skill.id)
    },
    [props.onOpenWorkbench],
  )

  const personalCategories = library.categories.filter((category) => category.scope === 'personal')
  const sortOptions = SKILL_SORTS.map((sort) => ({
    value: sort,
    label: t(SORT_LABEL_KEY[sort] as MessageKey),
  }))
  const pageSizeOptions = SKILL_PAGE_SIZES.map((size) => ({ value: String(size), label: String(size) }))

  return (
    <div className="flex h-full flex-col gap-3 p-4">
      <header className="flex flex-wrap items-center gap-2">
        <div className="min-w-0 flex-1">
          <h1 className="text-title font-semibold text-fg">{t('skills.page.title')}</h1>
          <p className="text-body text-muted">{t('skills.page.subtitle')}</p>
        </div>
        <Button variant="default" size="sm" disabled={!ports.available} onClick={install.openModal}>
          {t('skills.page.install')}
        </Button>
      </header>

      <div className="flex min-h-0 flex-1 gap-3">
        <aside className="flex w-60 shrink-0 flex-col gap-4 overflow-y-auto rounded-lg border border-line bg-surface p-2">
          <ScopeRail scope={library.scope} counts={library.counts} onScope={library.changeScope} />
          <CategoryRail
            categories={library.categories}
            activeCategory={library.filter.categoryId}
            onCategory={(id) => library.patchFilter({ categoryId: id })}
            available={ports.available}
            canManage={library.scope !== 'public'}
            onManage={() => setManageOpen(true)}
            onDeleteCategory={(id) => void handleDeleteCategory(id)}
          />
        </aside>

        <section className="flex min-w-0 flex-1 flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              className="max-w-72"
              placeholder={t('skills.toolbar.searchPlaceholder')}
              value={library.filter.keyword}
              onChange={(event) => library.patchFilter({ keyword: event.target.value })}
            />
            <Select
              className="w-40"
              options={sortOptions}
              value={library.sort}
              onValueChange={(value) => library.changeSort(value as SkillSort)}
            />
            <Select
              className="w-28"
              options={pageSizeOptions}
              value={String(library.pageSize)}
              onValueChange={(value) => library.changePageSize(Number(value))}
            />
            <Button variant="ghost" size="sm" onClick={library.reload}>
              {t('skills.toolbar.refresh')}
            </Button>
          </div>

          {actionError ? (
            <p role="alert" className="text-caption text-danger">
              {actionError}
            </p>
          ) : null}

          {library.status === 'error' ? (
            <EmptyState
              title={t('skills.common.loadFailed')}
              description={library.error ?? undefined}
              action={
                <Button variant="outline" size="sm" onClick={library.reload}>
                  {t('skills.common.retry')}
                </Button>
              }
            />
          ) : library.items.length === 0 && library.status === 'ready' ? (
            <EmptyState
              title={t('skills.common.empty')}
              description={ports.available ? undefined : t('skills.common.unavailable')}
            />
          ) : (
            <div className="grid grid-cols-1 gap-3 overflow-y-auto sm:grid-cols-2 xl:grid-cols-3">
              {library.items.map((skill) => (
                <SkillCard
                  key={skill.id}
                  skill={skill}
                  available={ports.available}
                  onDetail={detail.openDetail}
                  onToggleAdded={toggleAdded}
                  onToggleFavorite={toggleFavorite}
                  onEdit={editor.openEditor}
                  onDelete={(target) => setPendingDelete(target)}
                  onOpenWorkbench={openWorkbench}
                  personalCategories={personalCategories}
                  onSetLibraryCategory={setLibraryCategory}
                />
              ))}
            </div>
          )}

          {library.pageCount > 1 ? (
            <div className="flex items-center justify-end gap-2">
              <Button
                variant="ghost"
                size="sm"
                disabled={library.page <= 1}
                onClick={() => library.changePage(library.page - 1)}
              >
                {t('skills.toolbar.prev')}
              </Button>
              <span className="text-caption text-muted">
                {library.page} / {library.pageCount}
              </span>
              <Button
                variant="ghost"
                size="sm"
                disabled={library.page >= library.pageCount}
                onClick={() => library.changePage(library.page + 1)}
              >
                {t('skills.toolbar.next')}
              </Button>
            </div>
          ) : null}
        </section>
      </div>

      <SkillDetailModal
        detail={detail}
        available={ports.available}
        onEdit={editor.openEditor}
        onOpenWorkbench={openWorkbench}
        onToggleAdded={toggleAdded}
        onToggleFavorite={toggleFavorite}
      />
      <SkillInstallModal install={install} categories={personalCategories} />
      <SkillEditorDrawer
        editor={editor}
        categories={personalCategories}
        onOpenWorkbench={openWorkbench}
      />
      <CategoryManagementDialog
        open={manageOpen}
        categories={personalCategories}
        available={ports.available}
        onClose={() => setManageOpen(false)}
        onCreate={handleCreateCategory}
        onDelete={handleDeleteCategory}
      />
      <ConfirmDialog
        open={pendingDelete !== null}
        title={t('skills.card.deleteConfirmTitle')}
        description={t('skills.card.deleteConfirmBody', { name: pendingDelete?.name ?? '' })}
        confirmLabel={t('skills.card.menu.delete')}
        cancelLabel={t('skills.common.cancel')}
        danger
        onConfirm={handleConfirmDelete}
        onCancel={() => {
          if (!deleting) setPendingDelete(null)
        }}
      />
    </div>
  )
}
