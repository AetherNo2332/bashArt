import { useLayoutEffect, useRef, useState, type UIEvent } from 'react'
import { Outlet, useLocation, useMatch } from 'react-router-dom'
import type { AgentPanelDeclaration } from '@/features/agent'
import { AgentPanelMount } from './agent-panel-mount'
import { AppTopNav } from './app-top-nav'

/** 页面级 agent 声明：非画布页面用平台助手；画布路由绑定当前画布作用域。 */
const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.agent',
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

/**
 * Workspace shell.
 *
 * Non-canvas pages use the 64px sticky StudioNavigation port with the common
 * product controls and real account menu. Canvas keeps its own independent
 * 64px CanvasTopBar (ProductControls is injected there through headerActions)
 * and never renders a second chrome strip.
 */
export function AppShell() {
  const canvasMatch = useMatch('/canvas/:canvasId')
  const skillIdeMatch = useMatch('/skills/:skillId/edit')
  const { pathname } = useLocation()
  const isCanvas = canvasMatch !== null
  const isSkillIde = skillIdeMatch !== null
  const declaration = canvasMatch ? canvasDeclaration(canvasMatch.params.canvasId ?? '') : PLATFORM_DECLARATION
  const [scrolled, setScrolled] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    if (scrollRef.current) {
      scrollRef.current.scrollTop = 0
      setScrolled(false)
    }
  }, [pathname])

  if (isCanvas) {
    return (
      <div className="relative flex h-full min-h-0 flex-col bg-app text-fg">
        <div key={canvasMatch.params.canvasId ?? 'canvas'} className="bc-page-fade flex min-h-0 flex-1 flex-col">
          <Outlet />
        </div>
        <AgentPanelMount
          declaration={declaration}
          bindings={{ scopeId: canvasMatch.params.canvasId ?? '', extensions: [] }}
        />
      </div>
    )
  }

  // /agent/* 为独立整页 Agent 工作区：保留公共顶栏、固定视口高度，内容与顶栏 1280px 安全区对齐，不挂载第二个 platform/self 浮窗。
  if (pathname === '/agent' || pathname.startsWith('/agent/')) {
    return (
      <div className="relative flex h-full min-h-0 flex-col overflow-hidden bg-app text-fg">
        <AppTopNav scrolled={false} />
        <main className="bc-page-fade relative flex min-h-0 w-full flex-1 overflow-hidden">
          <Outlet />
        </main>
      </div>
    )
  }

  // 后台自带半透明顶栏外壳（品牌 / 当前区域 / 搜索 / 返回工作台）；不再叠加公共工作区顶栏。
  if (pathname === '/admin' || pathname.startsWith('/admin/')) {
    return (
      <div className="relative flex h-full min-h-0 flex-col bg-app text-fg">
        <div className="bc-page-fade min-h-0 flex-1">
          <Outlet />
        </div>
        <AgentPanelMount declaration={declaration} />
      </div>
    )
  }

  // 首页与短剧列表页自带 max-w-[1280px] px-6（首页 footer 需要满幅顶边）；Skill IDE 为满幅编辑器。
  const isFullBleedMain = pathname === '/' || pathname === '/projects' || isSkillIde

  const handleScroll = (event: UIEvent<HTMLDivElement>) => {
    const next = event.currentTarget.scrollTop > 0
    setScrolled((current) => (current === next ? current : next))
  }

  return (
    <div className="relative flex h-full min-h-0 flex-col overflow-hidden bg-app text-fg">
      {/* 顶栏独立于滚动容器之外，切换任何页面（含 /agent 与长/短页）都不因滚动条槽位产生左右抖动。 */}
      <AppTopNav scrolled={scrolled} />
      <div
        ref={scrollRef}
        className="app-workspace-scroll relative flex min-h-0 flex-1 flex-col overflow-y-auto"
        onScroll={handleScroll}
      >
        <main
          key={pathname}
          className={
            isFullBleedMain
              ? isSkillIde
                ? 'bc-page-fade relative min-w-0 flex-1 shrink-0'
                : 'bc-page-enter relative min-w-0 flex-1 shrink-0'
              : 'bc-page-enter relative mx-auto w-full min-w-0 max-w-[1280px] flex-1 shrink-0 px-2'
          }
        >
          <Outlet />
        </main>
      </div>
      <AgentPanelMount declaration={declaration} />
    </div>
  )
}
