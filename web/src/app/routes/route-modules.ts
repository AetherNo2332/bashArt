import { createElement, type ComponentType } from 'react'
import { createAccountCapabilityPorts } from '../adapters/account-capability-ports'
import { createAssetsCapabilityPorts } from '../adapters/assets-capability-ports'
import { createAuthCapabilityPorts } from '../adapters/identity-auth-ports'
import { loadFeature, type FeatureModule } from './route-loaders'
import { preloadableLazy, type PreloadableComponent } from './route-lazy'
import type { FeatureKey } from './route-paths'

/**
 * 路由页面组件的唯一声明处。
 *
 * 路由渲染与预取（T1 当前路由预热 / 首屏后空闲预取 / 导航悬停预取）用**同一个组件实例**：
 * 预取完成后切页同步渲染，不闪加载态；同时这里也是「域 → 页面」的唯一清单。
 * 路由文件只做「取参数 / 注入导航回调 / 套 Suspense」，不直接写动态 import。
 */
function componentFrom<K extends FeatureKey, P extends object>(
  key: K,
  resolve: (module: FeatureModule<K>) => ComponentType<P> | Promise<ComponentType<P>>,
): PreloadableComponent<P> {
  return preloadableLazy(async () => ({ default: await loadFeature(key).then(resolve) }))
}

async function loadDramaPorts() {
  const runtime = await import('../adapters/drama-runtime')
  const { createDramaCapabilityPorts } = await import('../adapters/drama-capability-ports')
  return createDramaCapabilityPorts(runtime.appDramaAdapter)
}

// creation
export const CreationHomePage = componentFrom('creation', (module) => module.HomePage)
export const CreationSessionPage = componentFrom('creation', (module) => module.CreatePage)
export const WelcomePage = componentFrom('creation', (module) => module.WelcomePage)

// canvas
export const CanvasPage = componentFrom('canvas', (module) => module.CanvasPage)
export const CanvasLibraryPage = componentFrom('canvas', (module) => module.CanvasLibraryPage)

// drama
function dramaPage<P extends object>(
  page: (
    module: FeatureModule<'drama'>,
    ports: Awaited<ReturnType<typeof loadDramaPorts>>,
    props: P,
    userScope: string,
  ) => ReturnType<typeof createElement>,
) {
  return componentFrom<'drama', P>('drama', async (module) => {
    const [ports, { DramaScope }] = await Promise.all([
      loadDramaPorts(),
      import('../adapters/drama-scope'),
    ])
    return (props) =>
      createElement(DramaScope, { render: (userScope) => page(module, ports, props, userScope) })
  })
}
type Navigation = { onNavigate?: (to: string) => void }
type Workspace = Navigation & { projectId: string }
export const DramaProjectsPage = dramaPage<Navigation>((m, p, props, userScope) =>
  createElement(m.ProjectsPage, { ...props, userScope, projectRead: p.projectRead }),
)
export const DramaNewProjectPage = dramaPage<Navigation>((m, p, props, userScope) =>
  createElement(m.NewProjectPage, { ...props, userScope, projectCommand: p.projectCommand }),
)
export const DramaProjectWorkspacePage = dramaPage<Workspace>((m, p, props, userScope) =>
  createElement(m.ProjectWorkspacePage, {
    ...props,
    ...p.workspace,
    userScope,
    key: props.projectId,
  }),
)
export const DramaEpisodeWorkspacePage = dramaPage<Workspace & { episodeId: string }>(
  (m, p, props, userScope) =>
    createElement(m.EpisodeWorkspacePage, {
      ...props,
      ...p.workspace,
      userScope,
      key: JSON.stringify([props.projectId, props.episodeId]),
    }),
)

// assets
export const AssetsPage = componentFrom<'assets', Record<string, never>>('assets', async (module) => {
  const runtime = await import('../adapters/assets-runtime')
  const ports = createAssetsCapabilityPorts(runtime.appAssetsAdapter, module.createUnavailableAssetsPorts())
  return () => createElement(module.AssetsPage, { ports })
})
export const EagleSourcePage = componentFrom<'assets', Record<string, never>>('assets', async (module) => {
  const runtime = await import('../adapters/assets-runtime')
  const ports = createAssetsCapabilityPorts(runtime.appAssetsAdapter, module.createUnavailableAssetsPorts())
  return () => createElement(module.EagleSourcePage, { ports })
})

// tasks
export const TasksPage = componentFrom('tasks', (module) => module.TasksPage)

// workbench
export const ImageWorkbenchPage = componentFrom('workbench', (module) => module.ImageWorkbenchPage)
export const VideoWorkbenchPage = componentFrom('workbench', (module) => module.VideoWorkbenchPage)

// skills
export const SkillsPage = componentFrom('skills', (module) => module.SkillsPage)
export const SkillIdePage = componentFrom('skills', (module) => module.SkillIdePage)
export const PluginsPage = componentFrom('skills', (module) => module.PluginsPage)

// ecommerce
export const EcommercePage = componentFrom('ecommerce', (module) => module.EcommercePage)

// shortplay
export const ShortplaysPage = componentFrom('shortplay', (module) => module.ShortplaysPage)
export const NewShortplayPage = componentFrom('shortplay', (module) => module.NewShortplayPage)
export const ShortplayDetailPage = componentFrom('shortplay', (module) => module.ShortplayDetailPage)

// account（需要 identity 能力适配器提供真实端口）
export const SettingsPage = componentFrom<'account', Record<string, never>>('account', async (module) => {
  const runtime = await import('../adapters/identity-runtime')
  const ports = createAccountCapabilityPorts(runtime.appIdentityAdapter, module.createUnavailableAccountPorts())
  return () => createElement(module.SettingsPage, { ports })
})
export const ReferralPage = componentFrom<'account', Record<string, never>>('account', async (module) => {
  const runtime = await import('../adapters/identity-runtime')
  const ports = createAccountCapabilityPorts(runtime.appIdentityAdapter, module.createUnavailableAccountPorts())
  return () => createElement(module.ReferralPage, { ports })
})

// admin
export const AdminPage = componentFrom('admin', (module) => module.AdminPage)

// agent（全局面板宿主，首屏后挂载）
export const AgentPanelHost = componentFrom('agent', (module) => module.AgentPanelHost)

// auth-scene（独立场景 + 全局登录弹窗宿主）
async function loadAuthScene(): Promise<{ module: FeatureModule<'auth'>; ports: ReturnType<typeof createAuthCapabilityPorts> }> {
  const [module, runtime] = await Promise.all([loadFeature('auth'), import('../adapters/identity-runtime')])
  return {
    module,
    ports: createAuthCapabilityPorts(runtime.appIdentityAdapter, module.createUnavailableAuthPorts()),
  }
}

export const LoginPage = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return { default: () => createElement(module.LoginPage, { ports }) }
})
export const RegisterPage = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return { default: () => createElement(module.RegisterPage, { ports }) }
})
export const ForgotPasswordPage = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return { default: () => createElement(module.ForgotPasswordPage, { ports }) }
})
export const ShareCanvasScene = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return {
    default: (props: { token: string }) => createElement(module.ShareCanvasScene, { token: props.token, ports }),
  }
})
export const AuthDialogHost = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return { default: () => createElement(module.AuthDialogHost, { ports }) }
})

interface Preloadable {
  preload: () => Promise<void>
}

/** 预取某域时一并预热的页面组件（同一域模块 Promise 合并，仅各自记住已解析组件）。 */
const FEATURE_PAGES: Readonly<Record<FeatureKey, readonly Preloadable[]>> = {
  creation: [CreationHomePage, CreationSessionPage, WelcomePage],
  canvas: [CanvasPage, CanvasLibraryPage],
  drama: [DramaProjectsPage, DramaNewProjectPage, DramaProjectWorkspacePage, DramaEpisodeWorkspacePage],
  assets: [AssetsPage, EagleSourcePage],
  tasks: [TasksPage],
  workbench: [ImageWorkbenchPage, VideoWorkbenchPage],
  skills: [SkillsPage, SkillIdePage, PluginsPage],
  ecommerce: [EcommercePage],
  shortplay: [ShortplaysPage, NewShortplayPage, ShortplayDetailPage],
  account: [SettingsPage, ReferralPage],
  admin: [AdminPage],
  agent: [AgentPanelHost],
  auth: [LoginPage, RegisterPage, ForgotPasswordPage, ShareCanvasScene, AuthDialogHost],
}

/**
 * 预取某域的全部路由页面组件（模块 + 文案 + 端口准备一次完成）。
 * 失败被 preload 吞掉，真正打开页面时按需重试。
 */
export function preloadFeature(key: FeatureKey): Promise<void> {
  return Promise.all(FEATURE_PAGES[key].map((page) => page.preload())).then(() => undefined)
}
