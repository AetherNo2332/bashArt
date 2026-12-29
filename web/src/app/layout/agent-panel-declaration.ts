import type { AgentPanelBindings, AgentPanelDeclaration } from '@/features/agent'

/**
 * Agent 面板声明解析（纯函数）：路由对象 → 声明 + 绑定。
 *
 * 各业务作用域各自声明，不做 platform → global 等隐式别名；无业务对象的页面
 * 使用 platform/self。画布、短剧作品（drama）、短剧分集（drama_episode）各自
 * 绑定真实对象 id。短剧分集还需要作品定位项：它进入 bindings.selections，
 * 随每次发送并入 AgentRunRequest.refs → 线格式 selections，供 drama 上下文
 * 提供者定位 workId + episodeId（selection 只是定位，不授予访问权）。
 */

export const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

export function canvasDeclaration(canvasId: string): AgentPanelDeclaration {
  return {
    configId: 'canvas',
    businessType: 'canvas',
    definitionId: 'canvas.default',
    scope: { kind: 'canvas', id: canvasId },
    enabled: true,
  }
}

export function canvasBindings(canvasId: string): AgentPanelBindings {
  return { scopeId: canvasId, extensions: [] }
}

/** 短剧作品（`/projects/:projectId`）声明：scope=drama/<作品 id>。 */
export function dramaWorkDeclaration(workId: string): AgentPanelDeclaration {
  return {
    configId: 'drama',
    businessType: 'drama',
    definitionId: 'drama.analysis',
    scope: { kind: 'drama', id: workId },
    enabled: true,
  }
}

/** 短剧分集（`/projects/:projectId/e/:episodeId`）声明：scope=drama_episode/<剧集 id>。 */
export function dramaEpisodeDeclaration(episodeId: string): AgentPanelDeclaration {
  return {
    configId: 'drama',
    businessType: 'drama',
    definitionId: 'drama.analysis',
    scope: { kind: 'drama_episode', id: episodeId },
    enabled: true,
  }
}

/** 短剧分集面板的绑定：剧集是 scope，所属作品是固定 selection 定位项。 */
export function dramaEpisodeBindings(workId: string, episodeId: string): AgentPanelBindings {
  return {
    scopeId: episodeId,
    selections: [{ kind: 'drama', refId: workId, label: workId }],
    extensions: [],
  }
}

export interface AgentPanelMountSpec {
  declaration: AgentPanelDeclaration
  bindings?: AgentPanelBindings
}

const CANVAS_PATH = /^\/canvas\/([^/]+)$/
const DRAMA_EPISODE_PATH = /^\/projects\/([^/]+)\/e\/([^/]+)$/
const DRAMA_WORK_PATH = /^\/projects\/([^/]+)$/

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

/**
 * 解析当前 pathname 对应的 Agent 面板声明与绑定。
 * `/projects`、`/projects/new` 以及其它非业务对象页面落 platform/self。
 */
export function resolveAgentPanelMount(pathname: string): AgentPanelMountSpec {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') || '/' : pathname

  const canvasMatch = CANVAS_PATH.exec(path)
  if (canvasMatch) {
    const canvasId = decodeSegment(canvasMatch[1] ?? '')
    return { declaration: canvasDeclaration(canvasId), bindings: canvasBindings(canvasId) }
  }

  const episodeMatch = DRAMA_EPISODE_PATH.exec(path)
  if (episodeMatch) {
    const workId = decodeSegment(episodeMatch[1] ?? '')
    const episodeId = decodeSegment(episodeMatch[2] ?? '')
    return {
      declaration: dramaEpisodeDeclaration(episodeId),
      bindings: dramaEpisodeBindings(workId, episodeId),
    }
  }

  const workMatch = DRAMA_WORK_PATH.exec(path)
  if (workMatch) {
    const workId = decodeSegment(workMatch[1] ?? '')
    if (workId !== 'new') return { declaration: dramaWorkDeclaration(workId) }
  }

  return { declaration: PLATFORM_DECLARATION }
}
