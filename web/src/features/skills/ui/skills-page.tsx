import { useCallback, useMemo, useState } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Select } from '@/shared/ui/select'
import { createUnavailableSkillsPorts } from '../api/unavailable'
import { useSkillDetail } from '../hooks/use-skill-detail'
import { useSkillEditorDrawer } from '../hooks/use-skill-editor-drawer'
import { useSkillInstall } from '../hooks/use-skill-install'
import { useSkillLibrary } from '../hooks/use-skill-library'
import type { SkillsPorts } from '../model/ports'
import { SKILL_PAGE_SIZES, SKILL_SORTS } from '../model/types'
import type { MessageKey } from '@/i18n/index'
import type { SkillItem, SkillSort } from '../model/types'

const SORT_LABEL_KEY: Record<SkillSort, string> = {
  mostAdded: 'skills.sort.mostAdded',
  latest: 'skills.sort.latest',
  updated: 'skills.sort.updated',
}
import { CategoryManagementDialog } from './category-management-dialog'
import { CategoryRail } from './category-rail'
import { EmptyState } from './empty-state'
import { ScopeRail } from './scope-rail'
import { SkillCard } from './skill-card'
import { SkillDetailModal } from './skill-detail-modal'
import { SkillEditorDrawer } from './skill-editor-drawer'
import { SkillInstallModal } from './skill-install-modal'

export interface SkillsPageProps {
  /** 装配层注入的端口；缺省回退未接入占位，页面仍完整渲染筛选 / 卡片 / 空态 / 弹窗外壳。 */
  ports?: SkillsPorts
}

/** 技能库页面：只做编排，目录 / 弹窗 / 抽屉状态经 hooks 与端口，视图不直接摸 IO。 */
export function SkillsPage(props: SkillsPageProps) {
  const t = useT()
  const ports = useMemo(() => props.ports ?? createUnavailableSkillsPorts(), [props.ports])

  const library = useSkillLibrary(ports)
  const detail = useSkillDetail(ports)
  const install = useSkillInstall(ports)
  const editor = useSkillEditorDrawer(ports)
  const [manageOpen, setManageOpen] = useState(false)
  const [categoryError, setCategoryError] = useState<string | null>(null)

  const toggleAdded = useCallback(
    (skill: SkillItem) => {
      void ports.toggleAdded(skill.id, !skill.isAdded).catch(() => undefined)
    },
    [ports],
  )

  const toggleFavorite = useCallback(
    (skill: SkillItem) => {
      void ports.toggleFavorite(skill.id, !skill.isFavorite).catch(() => undefined)
    },
    [ports],
  )

  const setLibraryCategory = useCallback(
    (skill: SkillItem, categoryId: string) => {
      setCategoryError(null)
      void ports
        .setLibraryCategory(skill.id, categoryId)
        .then(() => library.reload())
        .catch(() => setCategoryError(t('skills.card.libraryCategoryUpdateFailed')))
    },
    [ports, library.reload, t],
  )

  const personalCategories = library.categories.filter((category) => category.scope === 'personal')

  const openWorkbench = useCallback((_skill: SkillItem) => {
    // 工作台路由由 app 装配层接线；本页只保留入口外壳。
  }, [])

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
        <Button variant="ghost" size="sm" disabled={!ports.available}>
          {t('skills.page.guide')}
        </Button>
        <Button variant="ghost" size="sm" disabled={!ports.available}>
          {t('skills.page.recommended')}
        </Button>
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
            onNew={install.openModal}
            onManage={() => setManageOpen(true)}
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

          {categoryError ? (
            <p role="alert" className="text-caption text-danger">
              {categoryError}
            </p>
          ) : null}

          {library.status === 'error' ? (
            <EmptyState
              title={t('skills.common.unavailable')}
              action={
                <Button variant="outline" size="sm" onClick={library.reload}>
                  {t('skills.common.retry')}
                </Button>
              }
            />
          ) : library.items.length === 0 ? (
            <EmptyState title={t('skills.common.empty')} description={t('skills.common.unavailable')} />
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
      <SkillInstallModal install={install} categories={library.categories} />
      <SkillEditorDrawer editor={editor} categories={library.categories} />
      <CategoryManagementDialog
        open={manageOpen}
        categories={library.categories}
        available={ports.available}
        onClose={() => setManageOpen(false)}
        onNew={install.openModal}
      />
    </div>
  )
}
