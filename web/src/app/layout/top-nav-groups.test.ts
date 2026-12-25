import { describe, expect, test } from 'bun:test'
import {
  TOP_NAV_GROUPS,
  TOP_NAV_ITEM_FEATURES,
  activeTopNavGroupId,
  visibleTopNavGroups,
} from './top-nav-groups'
import type { PublicFeatures } from '@/capabilities/policysettings'

function flags(overrides: Partial<PublicFeatures> = {}): PublicFeatures {
  return {
    welcomeEnabled: false,
    creditsEnabled: false,
    customChannelsEnabled: false,
    frontendModelsEnabled: false,
    taskCenterEnabled: false,
    pluginCenterEnabled: false,
    systemPluginsVisibleToUsers: false,
    inspirationSourcesVisible: false,
    timelineTranscriptionEnabled: false,
    shortDramaEnabled: false,
    imageWorkbenchEnabled: false,
    videoWorkbenchEnabled: false,
    ecommerceEnabled: false,
    ecommerceVideoEnabled: false,
    ...overrides,
  }
}

const itemPaths = (groups: ReturnType<typeof visibleTopNavGroups>) =>
  groups.map((group) => [group.id, group.items.map((item) => item.to)] as const)

describe('公共顶栏入口声明', () => {
  test('保留四组分类，并补齐 /plugins 到资源组；不恢复 shortplay', () => {
    expect(TOP_NAV_GROUPS.map((group) => group.id)).toEqual(['create', 'tools', 'resources', 'history'])
    const resources = TOP_NAV_GROUPS.find((group) => group.id === 'resources')
    expect(resources?.items.map((item) => item.to)).toContain('/plugins')
    expect(resources?.items.map((item) => item.to)).toContain('/skills')
    expect(resources?.items.map((item) => item.to)).toContain('/assets')
    expect(TOP_NAV_GROUPS.flatMap((group) => group.items).some((item) => item.to.includes('shortplay'))).toBe(false)
  })

  test('每个入口都是真实路由声明并可推导当前分类', () => {
    const all = TOP_NAV_GROUPS.flatMap((group) => group.items)
    expect(all.every((item) => item.to.startsWith('/') && item.labelKey.length > 0)).toBe(true)
    expect(activeTopNavGroupId('/plugins')).toBe('resources')
    expect(activeTopNavGroupId('/toolbox/image')).toBe('tools')
    expect(activeTopNavGroupId('/projects/work-1')).toBe('create')
    expect(activeTopNavGroupId('/tasks')).toBe('history')
  })

  test('受门控入口只登记已有真实守卫的四个域；未落地壳域不新增假门控', () => {
    expect(TOP_NAV_ITEM_FEATURES).toEqual({
      '/projects': 'shortDramaEnabled',
      '/toolbox/image': 'imageWorkbenchEnabled',
      '/toolbox/video': 'videoWorkbenchEnabled',
      '/tasks': 'taskCenterEnabled',
    })
    expect(TOP_NAV_ITEM_FEATURES['/plugins']).toBeUndefined()
    expect(TOP_NAV_ITEM_FEATURES['/ecommerce']).toBeUndefined()
  })

  test('未配置 / 未加载：受门控入口全部隐藏，无门控入口保持现状，空分组不渲染', () => {
    const allEnabled = flags({
      taskCenterEnabled: true,
      shortDramaEnabled: true,
      imageWorkbenchEnabled: true,
      videoWorkbenchEnabled: true,
    })
    for (const groups of [
      visibleTopNavGroups(false, allEnabled),
      visibleTopNavGroups(false, flags()),
    ]) {
      expect(itemPaths(groups)).toEqual([
        ['create', ['/canvas']],
        ['tools', ['/ecommerce']],
        ['resources', ['/skills', '/plugins', '/assets']],
        ['history', ['/agent']],
      ])
    }
  })

  test('已配置：逐项按开关放行，仅隐藏关闭的门控入口', () => {
    const groups = visibleTopNavGroups(
      true,
      flags({
        taskCenterEnabled: true,
        shortDramaEnabled: true,
        imageWorkbenchEnabled: true,
        videoWorkbenchEnabled: false,
      }),
    )
    expect(itemPaths(groups)).toEqual([
      ['create', ['/canvas', '/projects']],
      ['tools', ['/ecommerce', '/toolbox/image']],
      ['resources', ['/skills', '/plugins', '/assets']],
      ['history', ['/agent', '/tasks']],
    ])
    expect(activeTopNavGroupId('/projects', groups)).toBe('create')
    expect(activeTopNavGroupId('/tasks', groups)).toBe('history')

    const withoutTasks = visibleTopNavGroups(true, flags())
    expect(itemPaths(withoutTasks)).toEqual([
      ['create', ['/canvas']],
      ['tools', ['/ecommerce']],
      ['resources', ['/skills', '/plugins', '/assets']],
      ['history', ['/agent']],
    ])
    expect(activeTopNavGroupId('/tasks', withoutTasks)).toBeNull()
  })
})
