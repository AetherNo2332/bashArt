import { useCallback, useState, type ReactNode } from 'react'
import { ArrowLeft, ChevronDown, CircleUserRound, ScrollText, Search, X } from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Input } from '@/shared/ui/input'
import { Dropdown, DropdownLabel } from '@/shared/ui/dropdown'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { useAdminSearch } from '../hooks/use-admin-search'
import { GROUPS } from '../model/configs/groups'
import { adminHomeRoute, configsByGroup } from '../model/route'
import type { AdminConfig, GroupId } from '../model/types'
import { cn } from '@/shared/ui/cn'
import { adminNavIcon } from './admin-nav-icons'

/**
 * 后台左侧导航（对齐运行后台的长期形态）：
 * 顶部品牌 + 全局搜索；分组可折叠的配置对象目录（分组/顺序来自注册表）；
 * 底部账户入口、更新日志与返回工作台。
 * < lg 时是带遮罩的抽屉，由 AdminShell 控制开合；桌面固定为左侧栏。
 */
export function AdminSidebar(props: {
  activeConfig: AdminConfig | null
  headerAccount?: ReactNode
  open: boolean
  onClose: () => void
  onNavigate?: (to: string) => void
  onOpenSettings?: () => void
  onOpenWorkspace?: () => void
}) {
  const t = useT()
  const [query, setQuery] = useState('')
  const [collapsed, setCollapsed] = useState<ReadonlySet<GroupId>>(() => new Set())
  const matched = useAdminSearch(query)
  const searching = query.trim().length > 0
  const dismissSearch = useCallback(() => setQuery(''), [])

  useDismissOnOutside({
    active: searching,
    inside: '[data-admin-sidebar-search]',
    onDismiss: dismissSearch,
  })

  const go = () => {
    setQuery('')
    props.onClose()
  }
  const navigate = (route: string) => {
    props.onNavigate?.(route)
    go()
  }
  const homeRoute = adminHomeRoute()
  const brandName = String(t('app.brand.name'))
  const brandInitial = Array.from(brandName)[0]?.toUpperCase() ?? ''

  const toggleGroup = (id: GroupId) => {
    setCollapsed((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  return (
    <>
      {props.open ? (
        <button
          type="button"
          aria-label={t('admin.shell.closeNav')}
          onClick={props.onClose}
          className="fixed inset-0 z-toolbar bg-overlay backdrop-blur-sm lg:hidden"
        />
      ) : null}

      <aside
        id="admin-sidebar"
        data-admin-sidebar
        className={cn(
          'fixed inset-y-0 left-0 z-modal flex w-64 shrink-0 flex-col border-r border-line-subtle bg-app transition-transform duration-200 ease-out-soft',
          'lg:static lg:z-auto lg:translate-x-0 lg:shadow-none',
          props.open ? 'translate-x-0 shadow-lg' : '-translate-x-full',
        )}
      >
        <div className="shrink-0 px-3 pb-2 pt-3">
          <div className="flex items-center justify-between gap-2 px-2">
            <button
              type="button"
              onClick={() => navigate(homeRoute)}
              className="inline-flex min-w-0 items-center gap-2 rounded-md py-1 text-left text-fg"
            >
              <span className="grid size-6 shrink-0 place-items-center rounded-md border border-line-subtle bg-raised text-caption font-semibold text-fg">
                {brandInitial}
              </span>
              <span className="text-ui font-semibold tracking-[-0.01em]">{brandName}</span>
              <span className="rounded-md border border-line-subtle px-1.5 py-0.5 text-label text-muted">
                {t('admin.shell.area')}
              </span>
            </button>
            <button
              type="button"
              aria-label={t('admin.shell.closeNav')}
              onClick={props.onClose}
              className="inline-flex size-8 items-center justify-center rounded-md text-muted hover:bg-surface hover:text-fg lg:hidden"
            >
              <X aria-hidden className="size-4" />
            </button>
          </div>

          <div data-admin-sidebar-search className="relative mt-3">
            <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 z-10 size-3.5 -translate-y-1/2 text-faint" />
            <Input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Escape') setQuery('')
              }}
              placeholder={t('admin.shell.searchPlaceholder')}
              aria-label={t('admin.shell.searchPlaceholder')}
              className="h-9 border-line-subtle bg-raised pl-8 text-ui shadow-none"
            />
            {searching ? (
              <div
                data-admin-sidebar-search-results
                className="absolute inset-x-0 top-[calc(100%+6px)] z-modal max-h-[60vh] overflow-y-auto rounded-xl border border-line-subtle bg-raised p-1 shadow-lg"
              >
                {matched.length === 0 ? (
                  <p className="px-3 py-2 text-caption text-muted">{t('admin.shell.searchEmpty')}</p>
                ) : (
                  matched.slice(0, 14).map((config) => {
                    const group = GROUPS.find((item) => item.id === config.group)
                    const Icon = adminNavIcon(config)
                    return (
                      <button
                        type="button"
                        key={config.id}
                        onClick={() => navigate(config.route)}
                        className="flex min-h-9 w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-ui text-fg hover:bg-menu-item-hover"
                      >
                        <Icon aria-hidden className="size-4 shrink-0 text-muted" />
                        <span className="min-w-0 flex-1 truncate">{t(config.titleKey as MessageKey)}</span>
                        <span className="shrink-0 text-label text-faint">
                          {group ? t(group.labelKey as MessageKey) : ''}
                        </span>
                      </button>
                    )
                  })
                )}
              </div>
            ) : null}
          </div>
        </div>

        <nav
          aria-label={t('admin.shell.label')}
          data-admin-sidebar-nav
          className="min-h-0 flex-1 overflow-y-auto px-3 pb-2 [scrollbar-color:var(--bc-line)_transparent] [scrollbar-width:thin]"
        >
          {GROUPS.map((group) => {
            const items = configsByGroup(group.id)
            const isCollapsed = collapsed.has(group.id)
            const groupActive = items.some((config) => config.id === props.activeConfig?.id)
            return (
              <section key={group.id} data-admin-nav-group={group.id} className="pb-2">
                <button
                  type="button"
                  aria-expanded={!isCollapsed}
                  onClick={() => toggleGroup(group.id)}
                  className={cn(
                    'flex h-8 w-full items-center gap-1.5 rounded-md px-2 text-left text-caption font-medium transition-colors',
                    groupActive ? 'text-muted' : 'text-faint hover:text-muted',
                  )}
                >
                  <span className="truncate">{t(group.labelKey as MessageKey)}</span>
                  <ChevronDown
                    aria-hidden
                    className={cn(
                      'ml-auto size-3.5 transition-transform duration-150 ease-out-soft',
                      isCollapsed && '-rotate-90',
                    )}
                  />
                </button>
                {!isCollapsed ? (
                  <ul className="mt-0.5 flex flex-col gap-0.5">
                    {items.map((config) => {
                      const active = config.id === props.activeConfig?.id
                      const Icon = adminNavIcon(config)
                      return (
                        <li key={config.id}>
                          <button
                            type="button"
                            aria-current={active ? 'page' : undefined}
                            onClick={() => navigate(config.route)}
                            className={cn(
                              'flex h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-ui transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
                              active
                                ? 'bg-raised font-medium text-fg shadow-xs ring-1 ring-line-subtle'
                                : 'text-muted hover:bg-surface hover:text-fg',
                            )}
                          >
                            <Icon aria-hidden className="size-4 shrink-0 opacity-80" strokeWidth={1.75} />
                            <span className="truncate">{t(config.titleKey as MessageKey)}</span>
                          </button>
                        </li>
                      )
                    })}
                  </ul>
                ) : null}
              </section>
            )
          })}
        </nav>

        <div className="shrink-0 border-t border-line-subtle px-3 py-3">
          {props.headerAccount ?? (
            <button
              type="button"
              onClick={() => {
                props.onOpenSettings?.()
                go()
              }}
              className="flex w-full items-center gap-2.5 rounded-lg px-2 py-2 text-left hover:bg-surface"
            >
              <span className="grid size-8 shrink-0 place-items-center rounded-full border border-line bg-raised text-muted">
                <CircleUserRound aria-hidden className="size-4" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-ui font-medium text-fg">{t('admin.shell.accountFallback')}</span>
                <span className="block truncate text-caption text-muted">{t('admin.shell.area')}</span>
              </span>
            </button>
          )}

          <div className="mt-1 flex items-center justify-between gap-1">
            <Dropdown
              side="top"
              align="start"
              trigger={
                <button
                  type="button"
                  className="inline-flex h-8 items-center gap-1.5 rounded-md px-2 text-caption text-faint transition-colors hover:bg-surface hover:text-muted"
                >
                  <ScrollText aria-hidden className="size-3.5" />
                  <span>{t('admin.shell.changelog')}</span>
                </button>
              }
            >
              <DropdownLabel>{t('admin.shell.changelog')}</DropdownLabel>
              <p className="max-w-60 px-3 pb-2 text-caption leading-[var(--lh-body)] text-muted">
                {t('admin.shell.changelogEmpty')}
              </p>
            </Dropdown>
            <button
              type="button"
              onClick={() => {
                props.onOpenWorkspace?.()
                go()
              }}
              className="inline-flex h-8 items-center gap-1.5 rounded-md px-2 text-caption text-faint transition-colors hover:bg-surface hover:text-muted"
            >
              <ArrowLeft aria-hidden className="size-3.5" />
              <span>{t('admin.shell.backToWorkspace')}</span>
            </button>
          </div>
        </div>
      </aside>
    </>
  )
}
