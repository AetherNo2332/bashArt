import { describe, expect, test } from 'bun:test'
import { SECONDARY_NAV, selectSecondaryNav } from './workspace-nav'

/** The admin rail entry is derived from the same role flag the route gate consumes. */
function hasAdmin(items: readonly { to: string }[]): boolean {
  return items.some((item) => item.to === '/admin')
}

describe('workspace secondary nav visibility', () => {
  test('admin profile shows the admin entry', () => {
    expect(hasAdmin(selectSecondaryNav(true))).toBe(true)
  })

  test('non-admin profile hides the admin entry but keeps settings', () => {
    const items = selectSecondaryNav(false)
    expect(hasAdmin(items)).toBe(false)
    expect(items.some((item) => item.to === '/settings')).toBe(true)
  })

  test('the declaration itself carries the admin gate marker', () => {
    const admin = SECONDARY_NAV.find((item) => item.to === '/admin')
    expect(admin?.requiresAdmin).toBe(true)
    const settings = SECONDARY_NAV.find((item) => item.to === '/settings')
    expect(settings?.requiresAdmin).toBeUndefined()
  })
})
