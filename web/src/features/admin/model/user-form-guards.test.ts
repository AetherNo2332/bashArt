import { describe, expect, test } from 'bun:test'
import {
  ADMIN_ROLE,
  SELF_FORBIDDEN_STATUS,
  isSelfTarget,
  lockedRoleOptions,
  lockedStatusOptions,
} from './user-form-guards'
import type { AdminCurrentActor } from './types'

const adminActor: AdminCurrentActor = { userId: 'u1', role: ADMIN_ROLE }

describe('user-form-guards：自我编辑限制（U2）', () => {
  test('isSelfTarget：目标与当前管理员一致才判定为自我；actor 缺省 / 空 id 不锁定', () => {
    expect(isSelfTarget(adminActor, 'u1')).toBe(true)
    expect(isSelfTarget(adminActor, 'u2')).toBe(false)
    expect(isSelfTarget(adminActor, '')).toBe(false)
    expect(isSelfTarget(undefined, 'u1')).toBe(false)
    expect(isSelfTarget({ userId: '', role: ADMIN_ROLE }, 'u1')).toBe(false)
  })

  test('lockedStatusOptions：自我编辑锁定 disabled，非自我不锁', () => {
    expect([...lockedStatusOptions(true)]).toEqual([SELF_FORBIDDEN_STATUS])
    expect(lockedStatusOptions(false).size).toBe(0)
  })

  test('lockedRoleOptions：自我 + 管理员锁定 user/member；自我非管理员 / 非自我不锁', () => {
    expect([...lockedRoleOptions(true, ADMIN_ROLE)].sort()).toEqual(['member', 'user'])
    expect(lockedRoleOptions(true, 'member').size).toBe(0)
    expect(lockedRoleOptions(false, ADMIN_ROLE).size).toBe(0)
  })
})
