import { describe, expect, test } from 'bun:test'
import type { ComponentType } from 'react'
import { Window } from 'happy-dom'
import type {
  DramaCastReadPort,
  DramaEpisodeCommandPort,
  DramaEpisodeReadPort,
  DramaInboxReadPort,
  DramaModelCatalogPort,
  DramaProjectCommandPort,
  DramaProjectReadPort,
  DramaQueueReadPort,
  DramaQuotePort,
} from '../model/ports'

/**
 * drama 页面外壳挂载回归：缺省端口轴与接入内联 fake 端口两种情况下，
 * 列表 / 新建 / 项目制作台 / 剧集制作台都要能完整渲染空态与外壳；
 * 不接真实后端、不造假数据。
 *
 * 注意：i18n 注册表由集成者收尾 `i18n:gen` 生成，本批新 key 尚未注册，
 * 因此这里只断言结构存在，不断言译文文案。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLDivElement = win.HTMLDivElement
scope.HTMLFormElement = win.HTMLFormElement
scope.HTMLInputElement = win.HTMLInputElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

const projectRead: DramaProjectReadPort = {
  listProjects: async () => [],
  getProject: async () => null,
}
const projectCommand: DramaProjectCommandPort = {
  createProject: async () => ({ ok: true, projectId: 'p1' }),
  saveDraft: async () => ({ ok: true }),
  deleteProject: async () => ({ ok: true }),
}
const modelCatalog: DramaModelCatalogPort = { listModels: async () => [] }
const quote: DramaQuotePort = {
  estimateQuote: async () => ({ known: false, episodeCount: null, creditsMin: null, creditsMax: null }),
}
const episodeRead: DramaEpisodeReadPort = { listEpisodes: async () => [] }
const castRead: DramaCastReadPort = { listCast: async () => [] }
const inboxRead: DramaInboxReadPort = { listInbox: async () => [] }
const queueRead: DramaQueueReadPort = { listQueue: async () => [] }
const episodeCommand: DramaEpisodeCommandPort = {
  renameEpisode: async () => ({ ok: true }),
  addEpisode: async () => ({ ok: true }),
  deleteEpisode: async () => ({ ok: true }),
}

async function renderPage<P extends Record<string, unknown>>(Page: ComponentType<P>, props: P) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  await initI18n()

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)

  await act(async () => {
    root.render(
      createElement(TooltipProvider, null, createElement(Page, props)),
    )
  })
  return host
}

describe('drama 页面外壳（缺省端口轴）', () => {
  test('ProjectsPage 渲染搜索 / 筛选 / 空态流水线', async () => {
    const { ProjectsPage } = await import('./projects-page')
    const host = await renderPage(ProjectsPage, {})
    expect(host.querySelector('input[aria-label]')).not.toBeNull()
    expect(host.querySelector('[role="group"]')).not.toBeNull()
    expect(host.querySelector('button')).not.toBeNull()
    host.remove()
  })

  test('NewProjectPage 渲染三栏表单与提交占位', async () => {
    const { NewProjectPage } = await import('./new-project-page')
    const host = await renderPage(NewProjectPage, {})
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('input')).not.toBeNull()
    expect(host.querySelectorAll('button').length).toBeGreaterThan(0)
    host.remove()
  })

  test('ProjectWorkspacePage 渲染顶栏 / 剧集 rail / 队列条', async () => {
    const { ProjectWorkspacePage } = await import('./project-workspace-page')
    const host = await renderPage(ProjectWorkspacePage, { projectId: 'demo-project' })
    expect(host.querySelector('aside')).not.toBeNull()
    expect(host.querySelector('[role="group"]')).not.toBeNull()
    expect(host.querySelectorAll('button').length).toBeGreaterThan(0)
    host.remove()
  })

  test('EpisodeWorkspacePage 按 URL 剧集定位渲染外壳', async () => {
    const { EpisodeWorkspacePage } = await import('./episode-workspace-page')
    const host = await renderPage(EpisodeWorkspacePage, {
      projectId: 'demo-project',
      episodeId: 'demo-episode',
    })
    expect(host.querySelector('aside')).not.toBeNull()
    expect(host.querySelector('[role="group"]')).not.toBeNull()
    host.remove()
  })
})

describe('drama 页面外壳（内联 fake 端口轴）', () => {
  test('ProjectsPage 接入项目读 / 命令轴后仍渲染外壳', async () => {
    const { ProjectsPage } = await import('./projects-page')
    const host = await renderPage(ProjectsPage, {
      projectRead,
      projectCommand,
      onNavigate: () => {},
    })
    expect(host.querySelector('input[aria-label]')).not.toBeNull()
    expect(host.querySelector('button')).not.toBeNull()
    host.remove()
  })

  test('NewProjectPage 接入目录 / 报价 / 命令轴后仍渲染表单外壳', async () => {
    const { NewProjectPage } = await import('./new-project-page')
    const host = await renderPage(NewProjectPage, {
      modelCatalog,
      quote,
      projectCommand,
      onNavigate: () => {},
    })
    expect(host.querySelector('textarea')).not.toBeNull()
    expect(host.querySelector('button')).not.toBeNull()
    host.remove()
  })

  test('ProjectWorkspacePage 接入读轴与剧集命令轴后仍渲染制作台外壳', async () => {
    const { ProjectWorkspacePage } = await import('./project-workspace-page')
    const host = await renderPage(ProjectWorkspacePage, {
      projectId: 'demo-project',
      projectRead,
      episodeRead,
      castRead,
      inboxRead,
      queueRead,
      modelCatalog,
      episodeCommand,
      onNavigate: () => {},
      onHandoff: () => {},
    })
    expect(host.querySelector('aside')).not.toBeNull()
    expect(host.querySelectorAll('button').length).toBeGreaterThan(0)
    host.remove()
  })

  test('EpisodeWorkspacePage 接入读轴与剧集命令轴后仍渲染外壳', async () => {
    const { EpisodeWorkspacePage } = await import('./episode-workspace-page')
    const host = await renderPage(EpisodeWorkspacePage, {
      projectId: 'demo-project',
      episodeId: 'demo-episode',
      projectRead,
      episodeRead,
      castRead,
      inboxRead,
      queueRead,
      modelCatalog,
      episodeCommand,
      onNavigate: () => {},
      onHandoff: () => {},
    })
    expect(host.querySelector('aside')).not.toBeNull()
    host.remove()
  })
})
