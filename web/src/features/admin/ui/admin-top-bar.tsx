import { useCallback, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import {
  ArrowLeft,
  ChevronDown,
  CircleUserRound,
  Menu,
  ScrollText,
  Search,
} from 'lucide-react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Dropdown, DropdownItem, DropdownLabel, DropdownSeparator } from '@/shared/ui/dropdown'
import { Input } from '@/shared/ui/input'
import { useDismissOnOutside } from '@/shared/hooks/use-dismiss-on-outside'
import { useAdminSearch } from '../hooks/use-admin-search'
import { GROUPS } from '../model/configs/groups'
import { configsByGroup } from '../model/route'
import type { AdminConfig } from '../model/types'

/**
 * 半透明后台顶栏：品牌 / 当前区域 / 全局搜索 / 业务分类下拉 / 更新日志 / 账户 / 返回工作台。
 * 分类与搜索都从注册表派生；更新日志尚无 capability 端口，只展示诚实的空记录说明。
 */
export function AdminTopBar({
  activeConfig,
  headerAccount,
  onNavigate,
}: {
  activeConfig: AdminConfig | null
  headerAccount?: ReactNode
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const [query, setQuery] = useState('')
  const matched = useAdminSearch(query)
  const searching = query.trim().length > 0
  const dismissSearch = useCallback(() => setQuery(''), [])

  useDismissOnOutside({
    active: searching,
    inside: '[data-admin-search]',
    onDismiss: dismissSearch,
  })

  return (
    <header
      data-admin-topbar
      className="sticky top-0 z-toolbar flex min-h-16 shrink-0 flex-wrap items-center gap-2 border-b border-line-subtle bg-app/80 px-4 py-2 backdrop-blur-md"
    >
      <Link
        to="/admin"
        className="inline-flex h-8 items-center rounded-md px-2 text-ui font-semibold text-fg hover:bg-line-subtle"
      >
        {t('app.brand.name')}
      </Link>
      <span className="hidden text-faint sm:inline">/</span>
      <Link
        to="/admin"
        className="hidden h-8 items-center rounded-md px-2 text-caption text-muted hover:bg-line-subtle hover:text-fg sm:inline-flex"
      >
        {t('admin.shell.area')}
      </Link>
      {activeConfig ? (
        <>
          <span className="hidden text-faint md:inline">/</span>
          <span className="hidden max-w-52 truncate text-caption text-muted md:inline">
            {t(activeConfig.titleKey as MessageKey)}
          </span>
        </>
      ) : null}

      <Dropdown
        align="start"
        className="max-h-[70vh] min-w-72 overflow-y-auto"
        trigger={
          <Button variant="ghost" size="sm" className="h-8 gap-1.5 px-2 text-caption text-muted hover:text-fg">
            <Menu aria-hidden className="size-3.5" />
            <span>{t('admin.shell.categories')}</span>
            <ChevronDown aria-hidden className="size-3.5" />
          </Button>
        }
      >
        {GROUPS.map((group, index) => (
          <div key={group.id}>
            {index > 0 ? <DropdownSeparator /> : null}
            <DropdownLabel>{t(group.labelKey as MessageKey)}</DropdownLabel>
            {configsByGroup(group.id).map((config) => (
              <DropdownItem
                key={config.id}
                selected={config.id === activeConfig?.id}
                onSelect={() => onNavigate?.(config.route)}
              >
                {t(config.titleKey as MessageKey)}
              </DropdownItem>
            ))}
          </div>
        ))}
      </Dropdown>

      <div
        data-admin-search
        className="relative order-last min-w-0 basis-full sm:order-none sm:ml-auto sm:basis-64"
      >
        <Search
          aria-hidden
          className="pointer-events-none absolute left-2.5 top-1/2 z-10 size-3.5 -translate-y-1/2 text-faint"
        />
        <Input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Escape') setQuery('')
          }}
          placeholder={t('admin.shell.searchPlaceholder')}
          aria-label={t('admin.shell.label')}
          className="h-8 pl-8! text-caption"
        />
        {searching ? (
          <div
            data-admin-search-results
            className="absolute left-0 right-0 top-[calc(100%+6px)] z-modal max-h-80 overflow-y-auto rounded-2xl bc-quiet bg-raised p-1 text-ui shadow-md"
          >
            {matched.length === 0 ? (
              <p className="px-3 py-2 text-caption text-muted">{t('admin.shell.searchEmpty')}</p>
            ) : (
              matched.slice(0, 12).map((config) => {
                const group = GROUPS.find((item) => item.id === config.group)
                return (
                  <Link
                    key={config.id}
                    to={config.route}
                    onClick={dismissSearch}
                    className="flex min-h-9 items-center justify-between gap-2 rounded-xl px-3 py-2 text-ui text-fg hover:bg-menu-item-hover"
                  >
                    <span className="min-w-0 truncate">{t(config.titleKey as MessageKey)}</span>
                    <span className="shrink-0 text-caption text-muted">
                      {group ? t(group.labelKey as MessageKey) : ''}
                    </span>
                  </Link>
                )
              })
            )}
          </div>
        ) : null}
      </div>

      <Dropdown
        align="end"
        trigger={
          <Button variant="ghost" size="sm" className="h-8 gap-1.5 px-2 text-caption text-muted hover:text-fg">
            <ScrollText aria-hidden className="size-3.5" />
            <span className="hidden md:inline">{t('admin.shell.changelog')}</span>
          </Button>
        }
      >
        <DropdownLabel>{t('admin.shell.changelog')}</DropdownLabel>
        <p className="max-w-60 px-3 pb-2 text-caption leading-[var(--lh-body)] text-muted">
          {t('admin.shell.changelogEmpty')}
        </p>
      </Dropdown>

      {headerAccount ?? (
        <Link
          to="/settings"
          aria-label={t('app.account.label')}
          title={t('app.account.label')}
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-full text-muted hover:bg-line-subtle hover:text-fg"
        >
          <CircleUserRound aria-hidden className="size-4" />
        </Link>
      )}

      <Link
        to="/"
        aria-label={t('admin.shell.backToWorkspace')}
        className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2 text-caption text-muted hover:bg-line-subtle hover:text-fg"
      >
        <ArrowLeft aria-hidden className="size-3.5" />
        <span className="hidden md:inline">{t('admin.shell.backToWorkspace')}</span>
      </Link>
    </header>
  )
}
