import { NavLink, Outlet, useMatch } from 'react-router-dom'
import type { AgentPanelDeclaration } from '@/features/agent'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { useIdentitySession } from '../providers/identity-session'
import { usePublicAppearance, usePublicFeatureFlags } from '../providers/public-settings-provider'
import { preloadFeature } from '../routes/route-modules'
import { resolveRouteFeature } from '../routes/route-paths'
import { AgentPanelMount } from './agent-panel-mount'
import { ProductControls } from './product-controls'
import { PRIMARY_NAV, selectSecondaryNav, type NavItem } from './workspace-nav'

/**
 * 导航入口 → 特性开关映射（仅接 HEAD 已存在的非排除域入口）。
 * 排除域（短剧 / 短剧集 / 电商 / 图片工作台 / 视频工作台）不接开关，也不在此登记。
 */
const NAV_GATES: Record<string, 'taskCenterEnabled' | 'pluginCenterEnabled'> = {
  '/tasks': 'taskCenterEnabled',
}

/** 页面级 agent 声明：非画布页面用平台助手；画布路由绑定当前画布作用域。 */
const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.default',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

function canvasDeclaration(canvasId: string): AgentPanelDeclaration {
  return {
    configId: 'canvas',
    businessType: 'canvas',
    definitionId: 'canvas.default',
    scope: { kind: 'canvas', id: canvasId },
    enabled: true,
  }
}

function NavItemLink({ item }: { item: NavItem }) {
  const t = useT()
  const Icon = item.icon
  const feature = resolveRouteFeature(item.to)
  const warmRoute = (): void => {
    if (feature) void preloadFeature(feature)
  }
  return (
    <NavLink
      to={item.to}
      end={item.end}
      onMouseEnter={warmRoute}
      onFocus={warmRoute}
      className={({ isActive }) =>
        cn(
          // 老项目侧栏导航链接：min-height 40px、圆角 12px、padding-inline 12px（globals.css L2079）。
          'inline-flex min-h-10 items-center gap-2 rounded-lg px-3 text-ui text-muted',
          'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
          'hover:bg-line-subtle hover:text-fg',
          isActive && 'bg-control-selected-bg text-control-selected-fg',
        )
      }
    >
      <Icon className="h-4 w-4 shrink-0" />
      <span className="truncate">{t(item.labelKey)}</span>
    </NavLink>
  )
}

/**
 * Workspace shell for non-canvas pages.
 *
 * The canvas page owns its own 64px top bar (with `ProductControls` injected through
 * `headerActions`); the shell must not add a second navigation strip there. Every other
 * workspace route gets the left navigation rail + theme/language controls.
 */
export function AppShell() {
  const t = useT()
  const { isAdmin } = useIdentitySession()
  const appearance = usePublicAppearance()
  const flags = usePublicFeatureFlags()
  const canvasMatch = useMatch('/canvas/:canvasId')
  const isCanvas = canvasMatch !== null
  const declaration = canvasMatch ? canvasDeclaration(canvasMatch.params.canvasId ?? '') : PLATFORM_DECLARATION

  const brandName = appearance.brandName || t('app.brand.name')
  const primaryNav = PRIMARY_NAV.filter((item) => {
    const gate = NAV_GATES[item.to]
    return gate === undefined || flags[gate]
  })

  if (isCanvas) {
    return (
      <div className="relative flex h-full min-h-0 flex-col bg-app text-fg">
        <Outlet />
        <AgentPanelMount declaration={declaration} />
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 bg-app text-fg">
      <aside className="flex w-52 shrink-0 flex-col border-r border-line bg-surface">
        <div className="flex h-14 items-center px-4">
          <span className="text-heading font-semibold tracking-[var(--ls-title)]">{brandName}</span>
        </div>
        <nav
          aria-label={t('app.nav.label')}
          className="flex flex-1 flex-col gap-0.5 overflow-y-auto px-2 py-2"
        >
          {primaryNav.map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
          <div className="my-2 h-px bg-line-subtle" role="presentation" />
          {selectSecondaryNav(isAdmin).map((item) => (
            <NavItemLink key={item.to} item={item} />
          ))}
        </nav>
        <div className="flex items-center border-t border-line px-3 py-2">
          <ProductControls />
        </div>
      </aside>
      <main className="relative min-w-0 flex-1 overflow-y-auto">
        <Outlet />
      </main>
      <AgentPanelMount declaration={declaration} />
    </div>
  )
}