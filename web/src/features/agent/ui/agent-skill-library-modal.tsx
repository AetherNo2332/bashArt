import * as Dialog from '@radix-ui/react-dialog'
import { useMemo, useState } from 'react'
import { Blocks, Check, ExternalLink, Search, X } from 'lucide-react'
import { useStore } from 'zustand'
import { formatNumber } from '@/i18n'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import {
  buildSkillPromptBudget,
  effectiveSkillIds,
  type SkillPromptBudgetEntry,
  type SkillPromptBudgetInput,
} from '@/lib/skill-prompt-budget'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { SkillSummary } from '../model/types'

/**
 * 技能库大模态：侧栏搜索 + 三 tab 筛选，主区卡片网格 + 启用切换。
 * 默认 / 锁定技能始终按 `defaults ∪ selected` 自动生效、不可移除；预算经共享 helper 投影。
 */

type SkillTab = 'all' | 'installed' | 'enabled'

const TAB_LABEL_KEY: Record<SkillTab, MessageKey> = {
  all: 'agent.skills.tab.all',
  installed: 'agent.skills.tab.installed',
  enabled: 'agent.skills.tab.enabled',
}

export interface AgentSkillLibraryModalProps {
  open: boolean
  onClose: () => void
  store?: AgentStoreApi
  onToggleSkill?: (id: string) => void
  /** app 注入的 `/skills` 管理动作；与 onNavigate 二选一。 */
  onManageSkills?: () => void
  /** app 注入的导航回调；未提供 onManageSkills 时以 `/skills` 调用。 */
  onNavigate?: (to: string) => void
}

function isLockedSkill(skill: SkillSummary): boolean {
  return skill.locked || skill.source === 'default'
}

function toBudgetInput(skill: SkillSummary): SkillPromptBudgetInput {
  return {
    id: skill.id,
    name: skill.label,
    ...(skill.version ? { version: skill.version } : {}),
    ...(typeof skill.instructions === 'string' ? { instructions: skill.instructions } : {}),
    ...(typeof skill.estimatedTokens === 'number' ? { estimatedTokens: skill.estimatedTokens } : {}),
  }
}

function matchesQuery(skill: SkillSummary, query: string): boolean {
  const needle = query.trim().toLowerCase()
  if (!needle) return true
  return [skill.label, skill.description, skill.author ?? ''].some((field) => field.toLowerCase().includes(needle))
}

function skillCategory(skill: SkillSummary): string {
  return (skill.category ?? '').trim()
}

/** 分类只从当前已加载的技能派生：trim 后非空、去重、保持首次出现顺序。 */
function deriveSkillCategories(items: readonly SkillSummary[]): string[] {
  const seen = new Set<string>()
  for (const skill of items) {
    const category = skillCategory(skill)
    if (category !== '') seen.add(category)
  }
  return [...seen]
}

export function AgentSkillLibraryModal({
  open,
  onClose,
  store = useAgentStore,
  onToggleSkill,
  onManageSkills,
  onNavigate,
}: AgentSkillLibraryModalProps) {
  const t = useT()
  const skills = useStore(store, (state) => state.skills)
  const skillIds = useStore(store, (state) => state.skillIds)
  const [query, setQuery] = useState('')
  const [tab, setTab] = useState<SkillTab>('all')
  const [selectedCategory, setSelectedCategory] = useState<string | null>(null)

  const defaults = useMemo(() => skills.filter(isLockedSkill), [skills])
  const effectiveIds = useMemo(() => effectiveSkillIds(defaults, skillIds), [defaults, skillIds])
  const effectiveIdSet = useMemo(() => new Set(effectiveIds), [effectiveIds])
  const categories = useMemo(() => deriveSkillCategories(skills), [skills])
  // 已加载目录里该分类消失时自动回落到「全部分类」；派生回落而非 effect 同步，不产生状态循环。
  const activeCategory =
    selectedCategory !== null && categories.includes(selectedCategory) ? selectedCategory : null

  const budget = useMemo(() => {
    const byId = new Map(skills.map((skill) => [skill.id, skill]))
    return buildSkillPromptBudget(
      effectiveIds.map((id) => {
        const skill = byId.get(id)
        return skill ? toBudgetInput(skill) : { id }
      }),
    )
  }, [effectiveIds, skills])

  const catalogBudgetById = useMemo(() => {
    const catalog = buildSkillPromptBudget(skills.map(toBudgetInput))
    return new Map<string, SkillPromptBudgetEntry>(catalog.entries.map((entry) => [entry.id, entry]))
  }, [skills])

  const filtered = useMemo(() => {
    return skills.filter((skill) => {
      if (activeCategory !== null && skillCategory(skill) !== activeCategory) return false
      if (!matchesQuery(skill, query)) return false
      if (tab === 'installed' && skill.source !== 'installed') return false
      if (tab === 'enabled' && !effectiveIdSet.has(skill.id)) return false
      return true
    })
  }, [skills, query, tab, effectiveIdSet, activeCategory])

  const defaultCount = defaults.length
  const enabledCount = effectiveIds.length
  const pendingCount = skills.filter((skill) => !isLockedSkill(skill) && !effectiveIdSet.has(skill.id)).length
  const summaryParts = [
    ...(defaultCount > 0 ? [t('agent.skills.countDefault', { n: defaultCount })] : []),
    ...(enabledCount > 0 ? [t('agent.skills.countEnabled', { n: enabledCount })] : []),
    ...(pendingCount > 0 ? [t('agent.skills.countPending', { n: pendingCount })] : []),
  ]

  const emptyKey: MessageKey =
    tab === 'enabled' ? 'agent.skills.empty.enabled' : tab === 'installed' ? 'agent.skills.empty.installed' : 'agent.skills.empty.market'

  const canManageSkills = onManageSkills !== undefined || onNavigate !== undefined
  const limitLabel = formatNumber(budget.limitChars)

  const handleManageSkills = () => {
    onClose()
    if (onManageSkills) {
      onManageSkills()
      return
    }
    onNavigate?.('/skills')
  }

  // 默认 / 锁定技能始终自动生效：不提供任何移除 / 取消入口，命中默认 id 也不外抛 toggle。
  const handleToggle = (skill: SkillSummary) => {
    if (isLockedSkill(skill)) return
    onToggleSkill?.(skill.id)
  }

  const budgetTextFor = (entry: SkillPromptBudgetEntry | undefined): string => {
    if (!entry || entry.missingInstructions) return t('agent.skills.budget.itemMissing')
    return t('agent.skills.budget.item', {
      chars: formatNumber(entry.chars),
      tokens: formatNumber(entry.tokens),
    })
  }

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content
          aria-label={t('agent.skills.dialogAria')}
          data-agent-skill-library
          className="fixed left-1/2 top-1/2 z-modal flex max-h-[calc(100dvh-88px)] h-[min(700px,66dvh)] w-[min(1180px,66vw)] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl border border-line bg-elevated shadow-xl"
        >
          <Dialog.Title className="sr-only">{t('agent.skills.title')}</Dialog.Title>

          <div className="grid min-h-0 flex-1 grid-cols-[176px_minmax(0,1fr)]">
            <aside className="flex min-h-0 min-w-0 flex-col gap-5 border-r border-line-subtle px-3 my-6">
              <div className="relative">
                <Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-faint" />
                <Input
                  value={query}
                  onChange={(event) => setQuery(event.target.value)}
                  placeholder={t('agent.skills.search')}
                  aria-label={t('agent.skills.searchAria')}
                  className="h-12 rounded-full bg-sunken pl-9"
                />
              </div>
              <nav className="thin-scrollbar flex min-h-0 flex-col gap-1 overflow-y-auto p-1" aria-label={t('agent.skills.dialogAria')}>
                {(Object.keys(TAB_LABEL_KEY) as SkillTab[]).map((item) => {
                  const active = tab === item
                  const count =
                    item === 'enabled'
                      ? enabledCount
                      : item === 'installed'
                        ? skills.filter((skill) => skill.source === 'installed').length
                        : skills.length
                  return (
                    <button
                      key={item}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setTab(item)}
                      data-skill-tab={item}
                      className={cn(
                        'flex min-h-12 shrink-0 items-center gap-3 rounded-lg px-3 text-left text-ui text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                        active ? 'text-fg font-semibold' : 'hover:bg-line-subtle',
                      )}
                    >
                      <span className={cn('size-1 rounded-full bg-current opacity-40', active && 'opacity-100')} />
                      <span className="min-w-0 flex-1">{t(TAB_LABEL_KEY[item])}</span>
                      <span className="ml-auto text-caption tabular-nums text-muted">{count}</span>
                    </button>
                  )
                })}
              </nav>
            </aside>

            <div className="flex min-w-0 min-h-0 flex-col">
              <header className="flex min-w-0 shrink-0 items-center justify-between gap-4 px-6 py-5">
                <h2 className="min-w-0 flex-1 truncate text-title font-semibold text-fg">{t('agent.skills.header')}</h2>
                {summaryParts.length > 0 ? (
                  <span className="flex shrink-0 whitespace-nowrap items-center gap-1 rounded-full bg-sunken px-3.5 py-1.5 text-caption tabular-nums text-fg">
                    {summaryParts.join(' · ')}
                  </span>
                ) : null}
                <Button variant="ghost" size="icon-sm" className="shrink-0 rounded-full" onClick={onClose} aria-label={t('agent.header.close')}>
                  <X className="size-4" />
                </Button>
              </header>

              <div
                data-agent-skill-budget
                className="mx-6 mb-4 flex shrink-0 flex-col gap-2 rounded-xl border border-line-subtle bg-sunken px-4 py-3"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span data-agent-skill-budget-total className="text-caption font-medium tabular-nums text-fg">
                    {t('agent.skills.budget.summary', {
                      n: enabledCount,
                      chars: formatNumber(budget.totalChars),
                      limit: limitLabel,
                      tokens: formatNumber(budget.totalTokens),
                    })}
                  </span>
                  <Button
                    variant="outline"
                    size="sm"
                    className="shrink-0"
                    disabled={!canManageSkills}
                    onClick={handleManageSkills}
                    aria-label={t('agent.skills.manage')}
                    data-agent-skills-manage
                  >
                    <ExternalLink className="size-3.5" />
                    {t('agent.skills.manage')}
                  </Button>
                </div>
                {budget.exceeded ? (
                  <p role="alert" className="text-caption text-warning" data-agent-skill-budget-over>
                    {t('agent.skills.budget.over', { limit: limitLabel, over: formatNumber(budget.overBy) })}
                  </p>
                ) : (
                  <p className="text-caption text-muted" data-agent-skill-budget-note>
                    {t('agent.skills.budget.note', { limit: limitLabel })}
                  </p>
                )}
                {budget.missingInstructions > 0 ? (
                  <p className="text-caption text-muted" data-agent-skill-budget-missing>
                    {t('agent.skills.budget.missing', { n: budget.missingInstructions })}
                  </p>
                ) : null}
              </div>

              <div
                className="mx-6 mb-4 flex shrink-0 flex-wrap items-center gap-1.5"
                role="group"
                aria-label={t('agent.skills.category.all')}
                data-agent-skill-categories
              >
                <Button
                  variant="ghost"
                  size="sm"
                  className="rounded-full"
                  aria-pressed={activeCategory === null}
                  data-skill-category-filter="all"
                  onClick={() => setSelectedCategory(null)}
                >
                  {t('agent.skills.category.all')}
                </Button>
                {categories.map((category) => (
                  <Button
                    key={category}
                    variant="ghost"
                    size="sm"
                    className="rounded-full"
                    aria-pressed={activeCategory === category}
                    data-skill-category-filter={category}
                    onClick={() => setSelectedCategory(activeCategory === category ? null : category)}
                  >
                    {category}
                  </Button>
                ))}
              </div>

              {filtered.length === 0 ? (
                <div className="grid min-h-[260px] col-span-1 flex-1 place-items-center gap-3 p-6 text-body text-center text-muted">
                  <Blocks className="size-6" />
                  <span>{t(emptyKey)}</span>
                </div>
              ) : (
                <div className="thin-scrollbar grid min-h-0 flex-1 grid-cols-3 gap-x-4 gap-y-6 overflow-y-auto px-6 pb-6">
                  {filtered.map((skill) => {
                    const selected = effectiveIdSet.has(skill.id)
                    const locked = isLockedSkill(skill)
                    const budgetEntry = catalogBudgetById.get(skill.id)
                    const category = skillCategory(skill)
                    return (
                      <article
                        key={skill.id}
                        data-skill-id={skill.id}
                        className="flex min-w-0 flex-col rounded-2xl transition-transform duration-[var(--motion-dur-base)] ease-out-soft hover:-translate-y-0.5 hover:bg-line-subtle"
                      >
                        <div className="relative aspect-video shrink-0 overflow-hidden rounded-2xl bg-sunken">
                          <Blocks className="absolute left-1/2 top-1/2 size-6 -translate-x-1/2 -translate-y-1/2 text-muted" />
                          {selected || locked ? (
                            <span className="absolute right-3 top-3 grid size-8 place-items-center rounded-full bg-control-selected-bg text-control-selected-fg">
                              <Check className="size-4" />
                            </span>
                          ) : null}
                          {category !== '' ? (
                            <span
                              data-skill-category-badge={category}
                              className="absolute bottom-3 left-3 max-w-[calc(100%-24px)] truncate rounded-sm bg-fg/75 px-2 py-1 text-label text-raised backdrop-blur"
                            >
                              {category}
                            </span>
                          ) : null}
                        </div>
                        <div className="flex min-w-0 flex-1 flex-col gap-2 pt-3">
                          <div className="flex min-w-0 items-center justify-between gap-3">
                            <h3 className="min-w-0 truncate text-heading font-semibold leading-snug text-fg">{skill.label}</h3>
                          </div>
                          <p className="line-clamp-2 min-w-0 text-body leading-relaxed text-muted">
                            {skill.description || t('agent.settings.skillEmptyDesc')}
                          </p>
                          <div className="flex min-w-0 items-center gap-2 text-caption text-faint">
                            <span className="flex-1 truncate">
                              {skill.author ?? t('agent.skills.authorFallback')}
                              {skill.version ? ` · ${skill.version}` : ''}
                              {skill.usageCount !== undefined ? ` · ${skill.usageCount}` : ''}
                            </span>
                          </div>
                          <p className="text-caption tabular-nums text-muted" data-skill-budget={skill.id}>
                            {budgetTextFor(budgetEntry)}
                          </p>
                          {locked ? <p className="text-caption text-faint">{t('agent.skills.defaultNote')}</p> : null}
                        </div>
                        <div className="flex shrink-0 justify-end pt-2">
                          {locked ? (
                            <Tag tone="info">{t('agent.skills.state.enabled')}</Tag>
                          ) : (
                            <Button
                              variant={selected ? 'subtle' : 'default'}
                              size="sm"
                              disabled={!onToggleSkill}
                              aria-pressed={selected}
                              data-skill-toggle={skill.id}
                              onClick={() => handleToggle(skill)}
                            >
                              {selected ? t('agent.skills.state.enabled') : t('agent.skills.state.add')}
                            </Button>
                          )}
                        </div>
                      </article>
                    )
                  })}
                </div>
              )}

              <footer className="flex min-h-12 flex-0 items-center justify-between gap-4 border-t border-line-subtle px-6 py-2 text-caption text-muted">
                <span>
                  {tab === 'enabled'
                    ? t('agent.skills.footer.enabled', { n: enabledCount })
                    : tab === 'installed'
                      ? t('agent.skills.footer.installed', { n: skills.filter((skill) => skill.source === 'installed').length })
                      : t('agent.skills.footer.market', { n: filtered.length })}
                </span>
                <span className="text-caption text-muted">{t('agent.skills.allLoaded')}</span>
              </footer>
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
