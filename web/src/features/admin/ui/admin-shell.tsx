import { useCallback, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Input } from '@/shared/ui/input'
import { cn } from '@/shared/ui/cn'
import { createUnavailableAdminPorts } from '../api/unavailable-ports'
import { useAdminConfigData, type AdminConfigData } from '../hooks/use-admin-data'
import { useAdminSearch } from '../hooks/use-admin-search'
import { GROUPS } from '../model/configs/groups'
import { configById, configsByGroup, type ResolvedRoute } from '../model/route'
import type { AdminPorts } from '../model/ports'
import type { AdminConfig } from '../model/types'
import { ConfigForm } from './config-form'
import { ConfigList } from './config-list'
import { EmptyState } from './controls/empty-state'
import { LogsPane } from './panes/logs-pane'
import { OverviewPane } from './panes/overview-pane'
import { UsersPane } from './panes/users-pane'
import { PageFrame } from './page-frame'
import { StorageResourcesPanel } from './storage-resources-panel'

/**
 * 后台外壳：左侧八组导航 + 全局搜索，主区按注册表解析结果渲染。
 * 不在 feature 内建嵌套路由或路由守卫；数据经端口投影，未接入回退空态。
 */

function NavList(props: { configs: readonly AdminConfig[]; activeId: string | null }) {
  const t = useT()
  return (
    <ul className="flex flex-col gap-0.5">
      {props.configs.map((config) => {
        const active = props.activeId === config.id
        return (
          <li key={config.id}>
            <Link
              to={config.route}
              aria-current={active ? 'page' : undefined}
              className={cn(
                'flex h-menu-item items-center gap-2 rounded-md px-3 text-ui font-medium',
                active
                  ? 'bg-control-selected-bg text-control-selected-fg'
                  : 'text-muted hover:bg-line-subtle hover:text-fg',
              )}
            >
              <span className="min-w-0 flex-1 truncate">{t(config.titleKey as MessageKey)}</span>
            </Link>
          </li>
        )
      })}
    </ul>
  )
}

function ConfigBody(props: {
  config: AdminConfig
  data: AdminConfigData
  ports: AdminPorts
  onReload: () => void
}) {
  if (props.config.id === 'resources') return <StorageResourcesPanel ports={props.ports} />
  if (props.config.kind === 'overview') return <OverviewPane config={props.config} data={props.data} />
  if (props.config.kind === 'logs') return <LogsPane config={props.config} data={props.data} ports={props.ports} />
  if (props.config.kind === 'form') return <ConfigForm config={props.config} data={props.data} ports={props.ports} />
  if (props.config.id === 'users') return <UsersPane config={props.config} data={props.data} ports={props.ports} />
  return <ConfigList config={props.config} data={props.data} ports={props.ports} onReload={props.onReload} />
}

export function AdminShell(props: { route: ResolvedRoute; ports?: AdminPorts }) {
  const t = useT()
  const [query, setQuery] = useState('')
  const matched = useAdminSearch(query)

  const resolvedPorts = props.ports ?? createUnavailableAdminPorts()
  const fallback = configById('overview')
  const activeConfig = props.route.config ?? fallback
  const [reloadKey, setReloadKey] = useState(0)
  const data = useAdminConfigData(activeConfig, resolvedPorts, undefined, reloadKey)
  const reload = useCallback(() => setReloadKey((key) => key + 1), [])

  const grouped = GROUPS.map((group) => ({ group, configs: configsByGroup(group.id) }))
  const searching = query.trim().length > 0

  const content: ReactNode = props.route.config ? (
    <PageFrame config={props.route.config}>
      <ConfigBody config={props.route.config} data={data} ports={resolvedPorts} onReload={reload} />
    </PageFrame>
  ) : (
    <EmptyState title={t('admin.notFound.title')} description={t('admin.notFound.body')} />
  )

  return (
    <div className="flex h-full min-h-0">
      <aside className="flex w-64 shrink-0 flex-col gap-4 border-r border-line-subtle bg-app px-5 pb-3 pt-5">
        <Input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t('admin.shell.searchPlaceholder')}
          aria-label={t('admin.shell.label')}
        />
        <nav aria-label={t('admin.shell.label')} className="flex min-h-0 flex-col gap-6 overflow-y-auto">
          {searching ? (
            <NavList configs={matched} activeId={props.route.config?.id ?? null} />
          ) : (
            grouped.map(({ group, configs }) => (
              <div key={group.id} className="flex flex-col gap-1.5">
                <p className="px-2 text-caption font-medium text-muted">{t(group.labelKey as MessageKey)}</p>
                <NavList configs={configs} activeId={props.route.config?.id ?? null} />
              </div>
            ))
          )}
        </nav>
      </aside>
      <main className="min-w-0 flex-1 overflow-y-auto p-4">{content}</main>
    </div>
  )
}
