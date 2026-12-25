import * as Dialog from '@radix-ui/react-dialog'
import { useMemo, useState } from 'react'
import { Blocks, Check, Search, X } from 'lucide-react'
import { useStore } from 'zustand'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { cn } from '@/shared/ui/cn'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { SkillSummary } from '../model/types'

/**
 * 技能库大模态：侧栏搜索 + 三 tab / 分类筛选，主区卡片网格 + 启用切换。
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
}

function matchesQuery(skill: SkillSummary, query: string): boolean {
  const needle = query.trim().toLowerCase()
  if (!needle) return true
  return [skill.label, skill.description, skill.author ?? ''].some((field) => field.toLowerCase().includes(needle))
}

export function AgentSkillLibraryModal({
  open,
  onClose,
  store = useAgentStore,
  onToggleSkill,
}: AgentSkillLibraryModalProps) {
  const t = useT()
  const skills = useStore(store, (state) => state.skills)
  const skillIds = useStore(store, (state) => state.skillIds)
  const [query, setQuery] = useState('')
  const [tab, setTab] = useState<SkillTab>('all')
  const [activeCategory, setActiveCategory] = useState<string | null>(null)

  const categories = useMemo(() => {
    const set = new Set<string>()
    for (const skill of skills) {
      if (skill.category) set.add(skill.category)
    }
    return [...set]
  }, [skills])

  const filtered = useMemo(() => {
    return skills.filter((skill) => {
      if (!matchesQuery(skill, query)) return false
      if (tab === 'installed' && skill.source !== 'installed') return false
      if (tab === 'enabled' && !skillIds.includes(skill.id)) return false
      if (activeCategory !== null && skill.category !== activeCategory) return false
      return true
    })
  }, [skills, query, tab, skillIds, activeCategory])

  const enabledCount = skills.filter((skill) => skillIds.includes(skill.id)).length
  const pendingCount = skills.filter((skill) => !skill.locked && !skillIds.includes(skill.id)).length

  const emptyKey: MessageKey =
    tab === 'enabled' ? 'agent.skills.empty.enabled' : tab === 'installed' ? 'agent.skills.empty.installed' : 'agent.skills.empty.market'

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content
          aria-label={t('agent.skills.dialogAria')}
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
                  const active = tab === item && activeCategory === null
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
                      onClick={() => {
                        setTab(item)
                        setActiveCategory(null)
                      }}
                      className={cn(
                        'flex min-h-12 flex-0 items-center gap-3 rounded-lg px-3 text-left text-ui text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                        active ? 'text-fg font-semibold' : 'hover:bg-line-subtle',
                      )}
                    >
                      <span className={cn('size-1 rounded-full bg-current opacity-40', active && 'opacity-100')} />
                      <span className="min-w-0 flex-1">{t(TAB_LABEL_KEY[item])}</span>
                      <span className="ml-auto text-caption tabular-nums text-muted">{count}</span>
                    </button>
                  )
                })}
                {categories.map((category) => {
                  const active = activeCategory === category
                  return (
                    <button
                      key={category}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setActiveCategory(active ? null : category)}
                      className={cn(
                        'flex min-h-12 flex-0 items-center gap-3 rounded-lg px-3 text-left text-ui text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                        active ? 'text-fg font-semibold' : 'hover:bg-line-subtle',
                      )}
                    >
                      <span className={cn('size-1 rounded-full bg-current opacity-40', active && 'opacity-100')} />
                      <span className="min-w-0 flex-1 truncate">{category}</span>
                    </button>
                  )
                })}
              </nav>
            </aside>

            <div className="flex min-w-0 min-h-0 flex-col">
              <header className="flex min-w-0 flex-0 items-center justify-between gap-4 px-6 py-5">
                <h2 className="min-w-0 flex-1 truncate text-title font-semibold text-fg">{t('agent.skills.header')}</h2>
                <span className="flex flex-0 items-center gap-1 rounded-full bg-sunken px-3.5 py-1.5 text-caption tabular-nums text-fg">
                  {t('agent.skills.countDefault', { n: skills.length })}
                  {enabledCount > 0 ? ` · ${t('agent.skills.countEnabled', { n: enabledCount })}` : ''}
                  {pendingCount > 0 ? ` · ${t('agent.skills.countPending', { n: pendingCount })}` : ''}
                </span>
                <Button variant="ghost" size="icon-sm" className="rounded-full" onClick={onClose} aria-label={t('agent.header.close')}>
                  <X className="size-4" />
                </Button>
              </header>

              {filtered.length === 0 ? (
                <div className="grid min-h-[260px] col-span-1 flex-1 place-items-center gap-3 p-6 text-body text-center text-muted">
                  <Blocks className="size-6" />
                  <span>{t(emptyKey)}</span>
                </div>
              ) : (
                <div className="thin-scrollbar grid min-h-0 flex-1 grid-cols-3 gap-x-4 gap-y-6 overflow-y-auto px-6 pb-6">
                  {filtered.map((skill) => {
                    const selected = skillIds.includes(skill.id)
                    const locked = skill.locked || skill.source === 'default'
                    return (
                      <article
                        key={skill.id}
                        className="flex min-w-0 flex-col rounded-2xl transition-transform duration-[var(--motion-dur-base)] ease-out-soft hover:-translate-y-0.5 hover:bg-line-subtle"
                      >
                        <div className="relative aspect-video overflow-hidden rounded-2xl bg-sunken">
                          <Blocks className="absolute left-1/2 top-1/2 size-6 -translate-x-1/2 -translate-y-1/2 text-muted" />
                          {selected || locked ? (
                            <span className="absolute right-3 top-3 grid size-8 place-items-center rounded-full bg-control-selected-bg text-control-selected-fg">
                              <Check className="size-4" />
                            </span>
                          ) : null}
                          <span className="absolute bottom-3 left-3 max-w-[calc(100%-24px)] truncate rounded-sm bg-fg/75 px-2 py-1 text-label text-raised backdrop-blur">
                            {skill.category ?? t('agent.skills.categoryOther')}
                          </span>
                        </div>
                        <div className="flex min-w-0 flex-1 flex-col gap-2 pt-3">
                          <div className="flex min-w-0 items-center justify-between gap-3">
                            <h3 className="min-w-0 truncate text-heading font-semibold leading-1.5 text-fg">{skill.label}</h3>
                          </div>
                          <p className="line-clamp-2 min-w-0 text-body leading-1.65 text-muted">
                            {skill.description || t('agent.settings.skillEmptyDesc')}
                          </p>
                          <div className="flex min-w-0 items-center gap-2 text-caption text-faint">
                            <span className="flex-1 truncate">
                              {skill.author ?? t('agent.skills.authorFallback')}
                              {skill.version ? ` · ${skill.version}` : ''}
                              {skill.usageCount !== undefined ? ` · ${skill.usageCount}` : ''}
                            </span>
                          </div>
                        </div>
                        <div className="flex flex-0 justify-end pt-2">
                          {locked ? (
                            <Tag tone="info">{t(selected ? 'agent.skills.state.enabled' : 'agent.skills.state.default')}</Tag>
                          ) : (
                            <Button
                              variant={selected ? 'subtle' : 'default'}
                              size="sm"
                              disabled={!onToggleSkill}
                              onClick={() => onToggleSkill?.(skill.id)}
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
