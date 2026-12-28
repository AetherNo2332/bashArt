import { describe, expect, test } from 'bun:test'
import { ADMIN_CONFIGS, EMBEDDED_CONFIGS } from './registry'
import { WORKSPACES } from './workspaces'

/** 全部已声明配置对象 id（导航 + 内嵌），用于 configId 引用校验。 */
const KNOWN_CONFIG_IDS = new Set(
  [...ADMIN_CONFIGS, ...EMBEDDED_CONFIGS].map((config) => config.id),
)

/** 统计某配置对象在全部工作区成员中出现的次数。 */
function mountCount(configId: string): number {
  let count = 0
  for (const workspace of WORKSPACES) {
    for (const member of workspace.members) {
      if ('configId' in member && member.configId === configId) count += 1
    }
  }
  return count
}

describe('admin 工作区声明', () => {
  test('每个 hostConfigId 都是存在于 ADMIN_CONFIGS 且带 route 的导航配置', () => {
    const unknown = WORKSPACES.map((workspace) => workspace.hostConfigId).filter(
      (id) => !ADMIN_CONFIGS.some((config) => config.id === id && config.route.length > 0),
    )
    expect(unknown).toEqual([])
  })

  test('每个 configId 都能在 ADMIN_CONFIGS 或 EMBEDDED_CONFIGS 中找到', () => {
    const unknown: string[] = []
    for (const workspace of WORKSPACES) {
      for (const member of workspace.members) {
        if ('configId' in member && !KNOWN_CONFIG_IDS.has(member.configId)) {
          unknown.push(`${workspace.id}:${member.configId}`)
        }
      }
    }
    expect(unknown).toEqual([])
  })

  test('每个 configId 在所有工作区中最多挂载一次', () => {
    const mountedIds = new Set(
      WORKSPACES.flatMap((workspace) =>
        workspace.members.flatMap((member) => ('configId' in member ? [member.configId] : [])),
      ),
    )
    const duplicated = [...mountedIds].filter((id) => mountCount(id) > 1)
    expect(duplicated).toEqual([])
  })

  test('每个无 route 的内嵌配置恰好属于一个工作区', () => {
    // 锁的是数据事实而非行为：内嵌配置条目集合变化只更新期望集合。
    const missing = EMBEDDED_CONFIGS.map((config) => config.id).filter(
      (id) => mountCount(id) === 0,
    )
    const duplicated = EMBEDDED_CONFIGS.map((config) => config.id).filter(
      (id) => mountCount(id) > 1,
    )
    expect(missing).toEqual([])
    expect(duplicated).toEqual([])
    // 内嵌配置与导航配置互补划分：内嵌一律不带 route。
    expect(EMBEDDED_CONFIGS.every((config) => config.route === undefined)).toBe(true)
  })

  test('声明 sections 时每个成员都有声明内的 sectionKey 且每节至少一个成员；未声明 sections 时成员不得带 sectionKey', () => {
    for (const workspace of WORKSPACES) {
      if (workspace.sections === undefined) {
        for (const member of workspace.members) {
          expect(member.sectionKey).toBeUndefined()
        }
        continue
      }
      const sectionKeys = workspace.sections.map((section) => section.key)
      expect(sectionKeys.length).toBeGreaterThan(0)
      expect(new Set(sectionKeys).size).toBe(sectionKeys.length)
      const used = new Set<string>()
      for (const member of workspace.members) {
        const sectionKey = member.sectionKey
        expect(sectionKey).toBeDefined()
        expect(sectionKeys).toContain(sectionKey as string)
        used.add(sectionKey as string)
      }
      expect([...used].sort()).toEqual([...sectionKeys].sort())
    }
  })

  test('paneKey 非空且在同一工作区内不重复', () => {
    for (const workspace of WORKSPACES) {
      const paneKeys: string[] = []
      for (const member of workspace.members) {
        if (!('paneKey' in member)) continue
        expect(member.paneKey.trim().length).toBeGreaterThan(0)
        paneKeys.push(member.paneKey)
      }
      expect(new Set(paneKeys).size).toBe(paneKeys.length)
    }
  })
})
