import { createElement, useEffect, useMemo, useState, type ComponentType, type ReactNode } from 'react'
import { createAccountCapabilityPorts } from '../adapters/account-capability-ports'
import { createAdminCapabilityPorts } from '../adapters/admin-capability-ports'
import { createAssetsCapabilityPorts } from '../adapters/assets-capability-ports'
import { createDramaCapabilityPorts } from '../adapters/drama-capability-ports'
import { createAuthCapabilityPorts } from '../adapters/identity-auth-ports'
import { createBillingAdminPorts } from '../adapters/billing-admin-ports'
import { createCreationCapabilityPorts } from '../adapters/creation-capability-ports'
import { createPaymentAdminPorts } from '../adapters/payment-admin-ports'
import { createWorkbenchCapabilityPorts } from '../adapters/workbench-capability-ports'
import { useIdentitySession, useRefreshIdentitySession } from '../providers/identity-session'
import type {
  AgentPageHostProps,
  AgentPanelBindings,
  AgentPanelDeclaration,
  AgentPorts,
} from '@/features/agent'
import type { CanvasLibraryPorts } from '@/features/canvas'
import type {
  CreationPorts,
  HomeAgentModelOption,
  HomeAgentStartOptions,
  InspirationPorts,
} from '@/features/creation'
import type { SkillIdePageProps, SkillsPageProps } from '@/features/skills'
import type { TasksPageProps } from '@/features/tasks'
import type { PublicAppearance } from '@/capabilities/policysettings'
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

/** creation 页面注入 props：端口由装配层注入，发送门禁由路由侧注入，外观投影由路由侧注入。 */
type CreationPageProps = {
  ports?: CreationPorts
  onRequireAuth?: () => boolean | Promise<boolean>
  onStartAgentConversation?: (prompt: string, options?: HomeAgentStartOptions) => void
  modelOptions?: readonly HomeAgentModelOption[]
  appearance?: PublicAppearance
  canvasLibrary?: CanvasLibraryPorts
  onOpenCanvas?: (canvasId: string) => void
  onBrowseCanvases?: () => void
  inspirations?: InspirationPorts
  onNotify?: (notice: { tone: 'success' | 'warning'; title: string }) => void
  greetingName?: string
}

async function loadPublicTextModels(signal: AbortSignal): Promise<HomeAgentModelOption[]> {
  const [{ appAgentAdapter }, { toAgentPublicModelOptions }] = await Promise.all([
    import('../adapters/agent-runtime'),
    import('../adapters/agent-capability-ports'),
  ])
  const models = await appAgentAdapter.listModels(signal)
  return toAgentPublicModelOptions(models)
}

async function loadDramaPorts() {
  const runtime = await import('../adapters/drama-runtime')
  const { createDramaCapabilityPorts } = await import('../adapters/drama-capability-ports')
  return createDramaCapabilityPorts(runtime.appDramaAdapter)
}

// creation
export const CreationHomePage = componentFrom<'creation', CreationPageProps>('creation', async (module) => {
  return function CreationHomePageWithSession(props) {
    const { profile } = useIdentitySession()
    const [loadedModels, setLoadedModels] = useState<readonly HomeAgentModelOption[]>([])
    useEffect(() => {
      if (props.modelOptions !== undefined) return
      const controller = new AbortController()
      void loadPublicTextModels(controller.signal)
        .then((models) => {
          if (!controller.signal.aborted) setLoadedModels(models)
        })
        .catch(() => {
          if (!controller.signal.aborted) setLoadedModels([])
        })
      return () => controller.abort()
    }, [props.modelOptions])
    const displayName =
      (typeof profile?.display_name === 'string' ? profile.display_name.trim() : '') ||
      (typeof profile?.username === 'string' ? profile.username.trim() : '')
    return createElement(module.HomePage, {
      ...props,
      modelOptions: props.modelOptions ?? loadedModels,
      greetingName: props.greetingName ?? (displayName || undefined),
    })
  }
})
export const CreationSessionPage = componentFrom<'creation', CreationPageProps>('creation', async (module) => {
  const ports = createCreationCapabilityPorts(module.createUnavailableCreationPorts())
  return (props) => createElement(module.CreatePage, { ports, ...props })
})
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
  const [runtime, quotaRuntime] = await Promise.all([
    import('../adapters/assets-runtime'),
    import('../adapters/storage-quota-runtime'),
  ])
  return function AssetsPageWithPorts(props) {
    const { profile } = useIdentitySession()
    const accountScope = profile?.user_id ?? ''
    const ports = useMemo(
      () =>
        createAssetsCapabilityPorts(
          runtime.appAssetsAdapter,
          quotaRuntime.appStorageQuotaAdapter,
          module.createUnavailableAssetsPorts(),
          { accountScope },
        ),
      [accountScope],
    )
    return createElement(module.AssetsPage, { ...props, ports })
  }
})

// tasks
export const TasksPage = componentFrom<'tasks', TasksPageProps>('tasks', async (module) => {
  const [runtimeModule, taskCapability, portsModule, assetsRuntime] = await Promise.all([
    import('../adapters/capability-runtime'),
    import('@/capabilities/task'),
    import('../adapters/tasks-capability-ports'),
    import('../adapters/assets-runtime'),
  ])
  const runtime = runtimeModule.createCapabilityRuntime()
  const taskAdapter = taskCapability.createTaskAdapter(runtime)
  const assetResolve = assetsRuntime.appAssetsAdapter.resolve
  return function TasksPageWithPorts(props) {
    const { profile } = useIdentitySession()
    const accountScope = profile?.user_id ?? ''
    const ports = useMemo(
      () =>
        portsModule.createTasksCapabilityPorts(taskAdapter, {
          ...runtime,
          accountScope,
          assets: { resolve: assetResolve },
        }),
      [accountScope],
    )
    return createElement(module.TasksPage, { ...props, ports: props.ports ?? ports })
  }
})

// workbench（需要 workbench / logicalmodel 能力适配器提供真实端口）
async function loadWorkbenchPorts(): Promise<ReturnType<typeof createWorkbenchCapabilityPorts>> {
  const runtime = await import('../adapters/workbench-runtime')
  return createWorkbenchCapabilityPorts(runtime.appWorkbenchAdapter, runtime.appWorkbenchModelAdapter)
}

export const ImageWorkbenchPage = componentFrom<'workbench', Record<string, never>>(
  'workbench',
  async (module) => {
    const ports = await loadWorkbenchPorts()
    return () =>
      createElement(module.ImageWorkbenchPage, {
        catalog: ports.catalog,
        generation: ports.generation,
      })
  },
)
export const VideoWorkbenchPage = componentFrom<'workbench', Record<string, never>>(
  'workbench',
  async (module) => {
    const ports = await loadWorkbenchPorts()
    return () =>
      createElement(module.VideoWorkbenchPage, {
        catalog: ports.catalog,
        generation: ports.generation,
      })
  },
)

// skills
async function loadSkillsRuntime() {
  return Promise.all([
    import('../adapters/skills-runtime'),
    import('../adapters/skills-capability-ports'),
  ])
}

export const SkillsPage = componentFrom<'skills', SkillsPageProps>('skills', async (module) => {
  const [runtime, capabilityPorts] = await loadSkillsRuntime()
  return function SkillsPageWithPorts(props) {
    const { profile } = useIdentitySession()
    const accountScope = profile?.user_id ?? ''
    const ports = useMemo(
      () =>
        capabilityPorts.createSkillsCapabilityPorts(runtime.appSkillsAdapter, {
          accountScope,
        }),
      [accountScope],
    )
    return createElement(module.SkillsPage, { ...props, ports: props.ports ?? ports })
  }
})
export const SkillIdePage = componentFrom<'skills', SkillIdePageProps>('skills', async (module) => {
  const [runtime, capabilityPorts] = await loadSkillsRuntime()
  return function SkillIdePageWithPorts(props) {
    const { profile } = useIdentitySession()
    const accountScope = profile?.user_id ?? ''
    const ports = useMemo(
      () =>
        capabilityPorts.createSkillsCapabilityPorts(runtime.appSkillsAdapter, {
          accountScope,
        }),
      [accountScope],
    )
    return createElement(module.SkillIdePage, { ...props, ports: props.ports ?? ports })
  }
})

// ecommerce
export const EcommercePage = componentFrom('ecommerce', (module) => module.EcommercePage)

// account（需要 identity / billing / policysettings 能力适配器提供真实端口）
export const SettingsPage = componentFrom<'account', Record<string, never>>('account', async (module) => {
  const [
    identityRuntime,
    billingRuntime,
    policyRuntime,
    logicalModelRuntime,
    storageQuotaRuntime,
    assetsRuntime,
    feedbackRuntime,
  ] = await Promise.all([
    import('../adapters/identity-runtime'),
    import('../adapters/billing-runtime'),
    import('../adapters/policysettings-runtime'),
    import('../adapters/logicalmodel-runtime'),
    import('../adapters/storage-quota-runtime'),
    import('../adapters/assets-runtime'),
    import('../adapters/feedback-runtime'),
  ])
  return function SettingsPageWithPorts() {
    const refreshIdentity = useRefreshIdentitySession()
    const ports = useMemo(() => createAccountCapabilityPorts(
      identityRuntime.appIdentityAdapter,
      billingRuntime.appBillingAdapter,
      policyRuntime.appPolicySettingsAdapter,
      logicalModelRuntime.appLogicalModelAdapter,
      storageQuotaRuntime.appStorageQuotaAdapter,
      assetsRuntime.appAssetsAdapter,
      module.createUnavailableAccountPorts(),
      { refreshIdentity },
      feedbackRuntime.appFeedbackAdapter,
    ), [refreshIdentity])
    return createElement(module.SettingsPage, { ports })
  }
})
export const ReferralPage = componentFrom<'affiliate', Record<string, never>>('affiliate', async (module) => {
  const [runtime, { createAffiliateFeaturePorts }] = await Promise.all([
    import('../adapters/affiliate-runtime'),
    import('../adapters/affiliate-feature-ports'),
  ])
  const ports = createAffiliateFeaturePorts(runtime.appAffiliateAdapter)
  return () => createElement(module.ReferralPage, { ports })
})

// admin（需要 policysettings / assets / affiliate / payment / billing / identity / audit / logicalmodel / mail / channeladmin / announcements 能力适配器提供真实端口）
type AdminPageProps = {
  headerAccount?: ReactNode
  onNavigate?: (to: string) => void
  onOpenWorkspace?: () => void
  onOpenSettings?: () => void
}

export const AdminPage = componentFrom<'admin', AdminPageProps>('admin', async (module) => {
  const [
    policySettings,
    assets,
    affiliateRuntime,
    announcementsRuntime,
    paymentRuntime,
    billingRuntime,
    identityRuntime,
    auditRuntime,
    logicalModelRuntime,
    mailRuntime,
    channelAdminRuntime,
    workbenchRuntime,
    adminRuntime,
    storageQuotaRuntime,
    capabilityRuntime,
    taskCapability,
    observabilityRuntime,
    feedbackRuntime,
    providerCatalogRuntime,
    skillsRuntime,
  ] = await Promise.all([
    import('../adapters/policysettings-runtime'),
    import('../adapters/assets-runtime'),
    import('../adapters/affiliate-runtime'),
    import('../adapters/announcements-runtime'),
    import('../adapters/payment-runtime'),
    import('../adapters/billing-runtime'),
    import('../adapters/identity-runtime'),
    import('../adapters/audit-runtime'),
    import('../adapters/logicalmodel-runtime'),
    import('../adapters/mail-runtime'),
    import('../adapters/channeladmin-runtime'),
    import('../adapters/workbench-runtime'),
    import('../adapters/admin-runtime'),
    import('../adapters/storage-quota-runtime'),
    import('../adapters/capability-runtime'),
    import('@/capabilities/task'),
    import('../adapters/observability-runtime'),
    import('../adapters/feedback-runtime'),
    import('../adapters/provider-catalog-runtime'),
    import('../adapters/skills-runtime'),
  ])
  const taskAdapter = taskCapability.createTaskAdapter(capabilityRuntime.createCapabilityRuntime())
  // 组合链：policysettings / identity / audit / logicalmodel / assets / affiliate / mail / channeladmin / announcements → workbench / payment → billing → 未接通回退。
  const billingPorts = createBillingAdminPorts(
    billingRuntime.appBillingAdapter,
    module.createUnavailableAdminPorts(),
  )
  const paymentPorts = createPaymentAdminPorts(paymentRuntime.appPaymentAdapter, billingPorts)
  const ports = createAdminCapabilityPorts(
    policySettings.appPolicySettingsAdapter,
    identityRuntime.appIdentityAdapter,
    auditRuntime.appAuditAdapter,
    logicalModelRuntime.appLogicalModelAdapter,
    assets.appAssetsAdapter,
    affiliateRuntime.appAffiliateAdapter,
    mailRuntime.appMailAdapter,
    channelAdminRuntime.appChannelAdminAdapter,
    announcementsRuntime.appAnnouncementsAdapter,
    workbenchRuntime.appWorkbenchAdapter,
    adminRuntime.appAdminProtocolAdapter,
    paymentPorts,
    storageQuotaRuntime.appStorageQuotaAdapter,
    affiliateRuntime.appAffiliateAdapter,
    billingRuntime.appBillingAdapter,
    taskAdapter,
    billingPorts,
    billingPorts,
    billingRuntime.appBillingAdapter,
    logicalModelRuntime.appLogicalModelAdapter,
    observabilityRuntime.appObservabilityAdapter,
    feedbackRuntime.appFeedbackAdapter,
    providerCatalogRuntime.appProviderCatalogAdapter,
    skillsRuntime.appSkillsAdapter,
  )
  return (props) => {
    const { profile, role } = useIdentitySession()
    const currentActor = { userId: profile?.user_id ?? '', role: role ?? '' }
    return createElement(module.AdminPage, { ports, currentActor, ...props })
  }
})

// agent（全局面板宿主 + 首页整页对话，首屏后挂载/按需懒加载）
type AgentPanelHostProps = {
  declaration?: AgentPanelDeclaration | null
  ports?: AgentPorts
  bindings?: AgentPanelBindings
  onNavigate?: (to: string) => void
}

type AgentPageHostRouteProps = Omit<AgentPageHostProps, 'ports'> & {
  ports?: AgentPorts
}

async function loadAgentProductionDeps() {
  const [runtime, skillsRuntime, capabilityPorts] = await Promise.all([
    import('../adapters/agent-runtime'),
    import('../adapters/skills-runtime'),
    import('../adapters/agent-capability-ports'),
  ])
  return { runtime, skillsRuntime, capabilityPorts }
}

async function loadHomeMediaDeps() {
  const [taskCapability, taskPorts, assetsRuntime, capabilityRuntimeModule] = await Promise.all([
    import('@/capabilities/task'),
    import('../adapters/tasks-capability-ports'),
    import('../adapters/assets-runtime'),
    import('../adapters/capability-runtime'),
  ])
  return { taskCapability, taskPorts, assetsRuntime, capabilityRuntimeModule }
}

type AgentProductionDeps = Awaited<ReturnType<typeof loadAgentProductionDeps>>

function useAgentProductionPorts(deps: AgentProductionDeps, accountScope: string, media?: Awaited<ReturnType<typeof loadHomeMediaDeps>>): AgentPorts {
  const { runtime, skillsRuntime, capabilityPorts } = deps
  return useMemo(
    () => {
      const options = { accountScope, skills: skillsRuntime.appSkillsAdapter }
      if (!media) return capabilityPorts.createAgentCapabilityPorts(runtime.appAgentAdapter, options)
      const { taskCapability, taskPorts, assetsRuntime, capabilityRuntimeModule } = media
      const capabilityRuntime = capabilityRuntimeModule.createCapabilityRuntime()
      const taskAdapter = taskCapability.createTaskAdapter(capabilityRuntime)
      const tasks = taskPorts.createTasksCapabilityPorts(taskAdapter, { ...capabilityRuntime, accountScope })
      const mediaTasks = {
        async get(taskId: string, signal?: AbortSignal) {
          const task = await tasks.catalog.get(taskId, signal)
          return {
            status: task.status,
            media: task.media.filter((item) => item.kind === 'image' || item.kind === 'video').map((item) => ({
              resourceId: item.mediaId,
              kind: item.kind === 'video' ? 'video' as const : 'image' as const,
              label: item.label,
            })),
          }
        },
        async cancel(taskId: string, signal?: AbortSignal) {
          await tasks.actions.cancel(taskId, {}, signal)
        },
        async resolve(resourceId: string, signal?: AbortSignal) {
          const resolved = await assetsRuntime.appAssetsAdapter.resolve(resourceId, 'file', signal)
          return resolved.URL
        },
      }
      return capabilityPorts.createAgentCapabilityPorts(runtime.appAgentAdapter, {
        ...options,
        mediaTasks,
      })
    },
    [accountScope, capabilityPorts, runtime.appAgentAdapter, skillsRuntime.appSkillsAdapter, media],
  )
}

/**
 * 生产装配注入真实 capability 端口。accountScope 取单一身份 profile 真源，
 * 账号切换时新的 ports 让 Host 关闭面板并清会话态；DEV 演示 ports 显式传入时
 * 仍优先演示端口，不污染生产链路。未接通的子轴由 agent-capability-ports 诚实回退。
 */
export const AgentPanelHost = componentFrom<'agent', AgentPanelHostProps>('agent', async (module) => {
  const deps = await loadAgentProductionDeps()
  return function AgentPanelHostWithPorts(props) {
    const { profile } = useIdentitySession()
    const accountScope = profile?.user_id ?? ''
    const productionPorts = useAgentProductionPorts(deps, accountScope)
    return createElement(module.AgentPanelHost, { ...props, ports: props.ports ?? productionPorts })
  }
})

/**
 * 整页 Agent 工作区：与 AgentPanelHost 共用同一生产端口装配；
 * 页面本身使用局部 store，与悬浮面板全局单例隔离。
 */
export const AgentPageHost = componentFrom<'agent', AgentPageHostRouteProps>(
  'agent',
  async (module) => {
    const [deps, media] = await Promise.all([loadAgentProductionDeps(), loadHomeMediaDeps()])
    return function AgentPageHostWithPorts(props) {
      const { profile } = useIdentitySession()
      const accountScope = profile?.user_id ?? ''
      const productionPorts = useAgentProductionPorts(deps, accountScope, media)
      return createElement(module.AgentPageHost, {
        ...props,
        ports: props.ports ?? productionPorts,
      })
    }
  },
)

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
export const OAuthCallbackPage = preloadableLazy(async () => {
  const { module, ports } = await loadAuthScene()
  return { default: () => createElement(module.OAuthCallbackPage, { ports }) }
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
  assets: [AssetsPage],
  tasks: [TasksPage],
  workbench: [ImageWorkbenchPage, VideoWorkbenchPage],
  skills: [SkillsPage, SkillIdePage],
  ecommerce: [EcommercePage],
  account: [SettingsPage],
  affiliate: [ReferralPage],
  admin: [AdminPage],
  agent: [AgentPanelHost, AgentPageHost],
  auth: [LoginPage, RegisterPage, ForgotPasswordPage, OAuthCallbackPage, ShareCanvasScene, AuthDialogHost],
}

/**
 * 预取某域的全部路由页面组件（模块 + 文案 + 端口准备一次完成）。
 * 失败被 preload 吞掉，真正打开页面时按需重试。
 */
export function preloadFeature(key: FeatureKey): Promise<void> {
  return Promise.all(FEATURE_PAGES[key].map((page) => page.preload())).then(() => undefined)
}
