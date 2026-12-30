import { describe, expect, test } from 'bun:test'
import {
  buildStorageResourceQuery,
  scopeFilterIncomplete,
  type StorageResourceFilterDraft,
} from './resource-query'

const EMPTY: StorageResourceFilterDraft = {
  keyword: '',
  userQuery: '',
  kind: '',
  location: '',
  state: '',
  sort: '',
  userId: '',
  projectId: '',
  canvasId: '',
  scopeType: '',
  scopeId: '',
  provider: '',
  bucket: '',
  status: '',
  page: 1,
  pageSize: 20,
}

describe('存储资源筛选 → AdminStorageResourceQuery', () => {
  test('空表单只带分页；空串 / 纯空白不下发任何筛选', () => {
    expect(buildStorageResourceQuery({ ...EMPTY, keyword: '   ', userQuery: ' ', userId: ' ', scopeType: ' ' })).toEqual({
      keyword: undefined,
      userQuery: undefined,
      kind: undefined,
      location: undefined,
      state: undefined,
      sort: undefined,
      userId: undefined,
      projectId: undefined,
      canvasId: undefined,
      scopeType: undefined,
      scopeId: undefined,
      provider: undefined,
      bucket: undefined,
      status: undefined,
      page: 1,
      pageSize: 20,
    })
  })

  test('状态 / 排序下拉值原样进入查询；文本字段 trim 后下发', () => {
    const query = buildStorageResourceQuery({
      ...EMPTY,
      keyword: ' cat ',
      userQuery: ' alice ',
      kind: 'image',
      location: 'object_storage',
      state: 'trashed',
      sort: 'stored_bytes_desc',
      userId: ' u1 ',
      projectId: ' p1 ',
      canvasId: ' c1 ',
      scopeType: ' task ',
      scopeId: ' t1 ',
      provider: ' oss ',
      bucket: ' bashart ',
      status: 'blocked',
      page: 3,
      pageSize: 10,
    })
    expect(query).toEqual({
      keyword: 'cat',
      userQuery: 'alice',
      kind: 'image',
      location: 'object_storage',
      state: 'trashed',
      sort: 'stored_bytes_desc',
      userId: 'u1',
      projectId: 'p1',
      canvasId: 'c1',
      scopeType: 'task',
      scopeId: 't1',
      provider: 'oss',
      bucket: 'bashart',
      status: 'blocked',
      page: 3,
      pageSize: 10,
    })
  })

  test('active 状态与升序排序同样原样透传（不在前端重写白名单）', () => {
    const query = buildStorageResourceQuery({
      ...EMPTY,
      state: 'active',
      sort: 'created_at_asc',
    })
    expect(query.state).toBe('active')
    expect(query.sort).toBe('created_at_asc')
  })

  test('scopeFilterIncomplete：type 与 id 一有一无才算不完整，两者皆空或皆填均通过', () => {
    expect(scopeFilterIncomplete('', '')).toBe(false)
    expect(scopeFilterIncomplete('  ', ' ')).toBe(false)
    expect(scopeFilterIncomplete('task', 't1')).toBe(false)
    expect(scopeFilterIncomplete('task', '')).toBe(true)
    expect(scopeFilterIncomplete('', 't1')).toBe(true)
    expect(scopeFilterIncomplete('  task ', '')).toBe(true)
  })
})
