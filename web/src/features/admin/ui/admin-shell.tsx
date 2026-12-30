import { useEffect, useState, type ReactNode } from 'react'
import { Menu } from 'lucide-react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { EmptyState } from '@/shared/ui/empty-state'
import { createUnavailableAdminPorts } from '../api/unavailable-ports'
import { useAdminConfigData, type AdminConfigData } from '../hooks/use-admin-data'
import { emptyLogQuery } from '../model/log-query'
import { adminHomeRoute, configById, type ResolvedRoute } from '../model/route'
import type { AdminPorts } from '../model/ports'
import type { AdminConfig, AdminCurrentActor, AnalyticsLogQuery } from '../model/types'
import { AdminSidebar } from './admin-sidebar'
import { AppearancePane } from './appearance-pane'
import { ConfigForm } from './config-form'
import { ConfigList } from './config-list'
import { LogsPane } from './panes/logs-pane'
import { OverviewPane } from './panes/overview-pane'
import { UsersPane } from './panes/users-pane'
import { PageFrame } from './page-frame'
import { PlatformStoragePane } from './platform-storage-pane'
import { StorageQuotaPolicyPane } from './storage-quota-policy-pane'
import { TaskPolicyPane } from './task-policy-pane'
import { IdentityPolicyPane } from './identity-policy-pane'
import { ModelDefaultsPane } from './model-defaults-pane'
import { AssetsPolicyPane } from './assets-policy-pane'
import { SystemPerformancePane } from './system-performance-pane'
import { FeedbackInboxPane } from './feedback-inbox-pane'
import { AffiliatePolicyPane } from './affiliate/affiliate-policy-pane'
import { ProviderCatalogWizard } from './provider-catalog-wizard'
import { ResponseInterceptionPane } from './response-interception-pane'
import { StorageResourcesPanel } from './storage-resources-panel'
import { UserStoragePanel } from './user-storage-panel'
import { SkillsAdminPanel } from './skills-admin-panel'
import { SkillEditPanel } from './skill-edit-panel'
import { CreditPolicyPanel } from './credit-policy-panel'
import { SkillCurationPanel } from './skill-curation-panel'
import { ChannelsWorkspace } from './channels/channels-workspace'
import { LogicalModelsPane } from './logical-models/logical-models-pane'
import { PaymentChannelsPane, PaymentProductsPane, PaymentSettingsPane } from './panes/payment-channels-pane'

function ConfigBody(props: {
  config: AdminConfig
  params: Record<string, string>
  search?: string
  data: AdminConfigData
  ports: AdminPorts
  onReload: () => void
  logQuery: AnalyticsLogQuery
  onLogQueryChange: (next: AnalyticsLogQuery) => void
  currentActor?: AdminCurrentActor
  onNavigate?: (to: string) => void
}) {
  if (props.config.id === 'resources') return <StorageResourcesPanel ports={props.ports} />
  if (props.config.id === 'user-storage') return <UserStoragePanel ports={props.ports} />
  if (props.config.id === 'skills') {
    return <SkillsAdminPanel ports={props.ports} onNavigate={props.onNavigate} />
  }
  if (props.config.id === 'skill-edit') {
    return (
      <SkillEditPanel
        skillId={props.params.skillId ?? ''}
        ports={props.ports}
        onNavigate={props.onNavigate}
      />
    )
  }
  if (props.config.id === 'skill-curation') {
    const initialTab =
      new URLSearchParams(props.search ?? '').get('tab') === 'defaults' ? 'defaults' : 'curation'
    return <SkillCurationPanel ports={props.ports} initialTab={initialTab} />
  }
  if (props.config.id === 'logical-models') return <LogicalModelsPane ports={props.ports} />
  if (props.config.id === 'credit-operations') {
    return (
      <div className="flex flex-col gap-4">
        <CreditPolicyPanel ports={props.ports} />
        <ConfigList config={props.config} data={props.data} ports={props.ports} onReload={props.onReload} />
      </div>
    )
  }
  if (props.config.id === 'payment-channels') return <PaymentChannelsPane ports={props.ports} />
  if (props.config.id === 'payment-products') return <PaymentProductsPane ports={props.ports} />
  if (props.config.id === 'payment-settings') return <PaymentSettingsPane ports={props.ports} />
  if (props.config.id === 'channels') {
    return (
      <ChannelsWorkspace
        ports={props.ports}
        initialView="channels"
        onChanged={props.onReload}
        onNavigate={props.onNavigate}
      />
    )
  }
  if (props.config.id === 'models') {
    return (
      <ChannelsWorkspace
        ports={props.ports}
        initialView="models"
        onChanged={props.onReload}
        onNavigate={props.onNavigate}
      />
    )
  }
  if (props.config.kind === 'overview') {
    return <OverviewPane config={props.config} data={props.data} ports={props.ports} />
  }
  if (props.config.kind === 'logs') {
    return (
      <LogsPane
        config={props.config}
        data={props.data}
        ports={props.ports}
        query={props.logQuery}
        onQueryChange={props.onLogQueryChange}
      />
    )
  }
  if (props.config.kind === 'platform-storage') {
    return <PlatformStoragePane ports={props.ports} />
  }
  if (props.config.kind === 'storage-quota-policy') {
    return <StorageQuotaPolicyPane ports={props.ports} />
  }
  if (props.config.kind === 'task-policy') {
    return <TaskPolicyPane ports={props.ports} />
  }
  if (props.config.kind === 'identity-policy') {
    return <IdentityPolicyPane ports={props.ports} />
  }
  if (props.config.kind === 'assets-policy') {
    return <AssetsPolicyPane ports={props.ports} />
  }
  if (props.config.kind === 'model-defaults') {
    return <ModelDefaultsPane ports={props.ports} />
  }
  if (props.config.kind === 'system-performance') {
    return <SystemPerformancePane ports={props.ports} />
  }
  if (props.config.kind === 'feedback-inbox') {
    return <FeedbackInboxPane ports={props.ports} />
  }
  if (props.config.kind === 'affiliate-policy') {
    return <AffiliatePolicyPane ports={props.ports} />
  }
  if (props.config.kind === 'provider-catalog') {
    return (
      <ProviderCatalogWizard
        ports={props.ports}
        onInstalled={props.onReload}
        onNavigate={props.onNavigate}
      />
    )
  }
  if (props.config.kind === 'response-interception') {
    return (
      <ResponseInterceptionPane config={props.config} data={props.data} ports={props.ports} />
    )
  }
  if (props.config.id === 'appearance') {
    return <AppearancePane config={props.config} data={props.data} ports={props.ports} />
  }
  if (props.config.kind === 'form') {
    return (
      <ConfigForm
        config={props.config}
        data={props.data}
        ports={props.ports}
        onNavigate={props.onNavigate}
      />
    )
  }
  if (props.config.id === 'users') return <UsersPane config={props.config} data={props.data} ports={props.ports} currentActor={props.currentActor} />
  return <ConfigList config={props.config} data={props.data} ports={props.ports} onReload={props.onReload} />
}

export function AdminShell(props: {
  route: ResolvedRoute
  ports?: AdminPorts
  headerAccount?: ReactNode
  currentActor?: AdminCurrentActor
  onNavigate?: (to: string) => void
  onOpenWorkspace?: () => void
  onOpenSettings?: () => void
}) {
  const t = useT()
  const resolvedPorts = props.ports ?? createUnavailableAdminPorts()
  const activeConfig = props.route.config ?? configById('overview')
  const homeRoute = adminHomeRoute()
  // 调用日志筛选 / 分页是当前日志页的真实读轴查询：由外壳持有，传入取数 hook 与 LogsPane。
  const [logQuery, setLogQuery] = useState<AnalyticsLogQuery>(() => emptyLogQuery())
  const [navOpen, setNavOpen] = useState(false)
  const data = useAdminConfigData(
    activeConfig,
    resolvedPorts,
    activeConfig?.kind === 'logs' ? logQuery : undefined,
  )
  const reload = () => data.reload?.()

  // 路由切换后收起移动端抽屉；桌面端状态不受影响。
  useEffect(() => {
    setNavOpen(false)
  }, [activeConfig?.id])

  const content: ReactNode = props.route.config ? (
    <PageFrame config={props.route.config}>
      <ConfigBody
        config={props.route.config}
        params={props.route.params}
        search={props.route.search}
        data={data}
        ports={resolvedPorts}
        onReload={reload}
        logQuery={logQuery}
        onLogQueryChange={setLogQuery}
        currentActor={props.currentActor}
        onNavigate={props.onNavigate}
      />
    </PageFrame>
  ) : (
    <EmptyState variant="prominent" title={t('admin.notFound.title')} description={t('admin.notFound.body')} />
  )

  return (
    <div data-admin-shell className="flex h-full min-h-0 overflow-hidden bg-app text-fg">
      <AdminSidebar
        activeConfig={activeConfig ?? null}
        headerAccount={props.headerAccount}
        open={navOpen}
        onClose={() => setNavOpen(false)}
        onNavigate={props.onNavigate}
        onOpenWorkspace={props.onOpenWorkspace}
        onOpenSettings={props.onOpenSettings}
      />

      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center gap-2 border-b border-line-subtle px-3 lg:hidden">
          <button
            type="button"
            aria-label={t('admin.shell.openNav')}
            aria-controls="admin-sidebar"
            aria-expanded={navOpen}
            onClick={() => setNavOpen(true)}
            className="inline-flex size-9 shrink-0 items-center justify-center rounded-lg text-muted hover:bg-surface hover:text-fg"
          >
            <Menu aria-hidden className="size-4.5" />
          </button>
          <button
            type="button"
            onClick={() => props.onNavigate?.(homeRoute)}
            className="inline-flex items-center gap-1.5 text-ui font-semibold text-fg"
          >
            {t('app.brand.name')}
          </button>
          {activeConfig ? (
            <>
              <span className="text-faint">/</span>
              <span className="min-w-0 truncate text-ui text-muted">
                {t(activeConfig.titleKey as MessageKey)}
              </span>
            </>
          ) : null}
        </header>

        <main data-admin-main className="min-h-0 flex-1 overflow-y-auto">
          <div className="mx-auto w-full max-w-[1500px] px-4 py-5 sm:px-6 sm:py-6 lg:px-9 lg:py-8">
            {content}
          </div>
        </main>
      </div>
    </div>
  )
}
