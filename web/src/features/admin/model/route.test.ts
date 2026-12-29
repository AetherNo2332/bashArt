import { describe, expect, test } from 'bun:test'
import { matchRoute, resolveAdminRoute, splitPath } from './route'

describe('admin 路由解析', () => {
  test('splitPath 去空段、小写化', () => {
    expect(splitPath('/Admin/Logs/')).toEqual(['admin', 'logs'])
  })

  test('matchRoute 静态段精确匹配', () => {
    expect(matchRoute('/admin/logs', ['admin', 'logs'])).toEqual({})
  })

  test('matchRoute 段数不等返回 null', () => {
    expect(matchRoute('/admin/users', ['admin', 'users', 'extra'])).toBeNull()
  })

  test('matchRoute 静态段不符返回 null', () => {
    expect(matchRoute('/admin/users', ['admin', 'channels'])).toBeNull()
  })

  test('matchRoute 捕获参数段', () => {
    expect(matchRoute('/admin/skills/:skillId/edit', ['admin', 'skills', 'skill-12', 'edit'])).toEqual({
      skillId: 'skill-12',
    })
  })

  test('resolveAdminRoute 命中总览 /admin', () => {
    const route = resolveAdminRoute('/admin')
    expect(route.matched).toBe(true)
    expect(route.config?.id).toBe('overview')
  })

  test('resolveAdminRoute 命中请求明细 /admin/logs', () => {
    const route = resolveAdminRoute('/admin/logs')
    expect(route.matched).toBe(true)
    expect(route.config?.id).toBe('logs')
  })

  test('resolveAdminRoute 命中技能编辑参数路由', () => {
    const route = resolveAdminRoute('/admin/skills/skill-7/edit')
    expect(route.matched).toBe(true)
    expect(route.config?.id).toBe('skill-edit')
    expect(route.params).toEqual({ skillId: 'skill-7' })
  })

  test('resolveAdminRoute 保留参数段原始大小写并解码', () => {
    const route = resolveAdminRoute('/admin/skills/Skill-AbC%2D9/edit')
    expect(route.matched).toBe(true)
    expect(route.config?.id).toBe('skill-edit')
    expect(route.params).toEqual({ skillId: 'Skill-AbC-9' })
  })

  test('resolveAdminRoute 未命中回落 matched=false', () => {
    const route = resolveAdminRoute('/admin/not-exists')
    expect(route.matched).toBe(false)
    expect(route.config).toBeNull()
  })

  test('resolveAdminRoute 命中支付对账 /admin/payment-reconciliations', () => {
    const route = resolveAdminRoute('/admin/payment-reconciliations')
    expect(route.matched).toBe(true)
    expect(route.config?.id).toBe('payment-reconciliations')
  })

  test('resolveAdminRoute 非 /admin 前缀不命中', () => {
    const route = resolveAdminRoute('/canvas/abc')
    expect(route.matched).toBe(false)
  })
})
