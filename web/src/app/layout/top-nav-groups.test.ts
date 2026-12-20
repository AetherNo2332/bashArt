import { describe, expect, test } from 'bun:test'
import { TOP_NAV_GROUPS, activeTopNavGroupId } from './top-nav-groups'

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
})
