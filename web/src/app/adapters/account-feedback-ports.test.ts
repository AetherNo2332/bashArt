import { describe, expect, test } from 'bun:test'
import {
  createAccountCapabilityPorts,
  type AccountFeedbackCapability,
  type AccountOssCapability,
} from './account-capability-ports'
import { createUnavailableAccountPorts } from '@/features/account'

const row = {
  id: 'fb-1',
  user_id: 'u1',
  user_name: 'Alice',
  user_email: 'a@x.com',
  contact: 'contact@x.com',
  title: '导出失败',
  content: '点导出无反应',
  kind: 'bug',
  status: 'pending',
  reply: '',
  replied_at: '',
  attachment_resource_ids: ['res-1'],
  created_at: '2026-12-24T01:00:00Z',
  updated_at: '2026-12-24T01:00:00Z',
}

function makePorts(feedback: AccountFeedbackCapability, assets: AccountOssCapability = {}) {
  return createAccountCapabilityPorts(
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    assets,
    createUnavailableAccountPorts(),
    {},
    feedback,
  )
}

describe('feedback 用户轴 → account 域端口翻译', () => {
  test('getFeedbacks 投影本人反馈：联系方式 / 附件 id / 状态透传，空回复与未回复时间归零', async () => {
    const ports = makePorts({
      myFeedbacks: async () => ({ items: [row], total: 1, page: 1, page_size: 100 }),
    })
    const items = await ports.getFeedbacks()
    expect(items).toEqual([
      {
        id: 'fb-1',
        kind: 'bug',
        status: 'pending',
        title: '导出失败',
        contact: 'contact@x.com',
        content: '点导出无反应',
        reply: '',
        repliedAt: 0,
        attachmentIds: ['res-1'],
        createdAt: Date.parse('2026-12-24T01:00:00Z'),
      },
    ])
  })

  test('submitFeedback 翻译草稿为 wire 载荷并返回成功回执', async () => {
    const submitted: unknown[] = []
    const ports = makePorts({
      submitFeedback: async (input) => {
        submitted.push(input)
        return row
      },
    })
    const result = await ports.submitFeedback({
      title: '标题',
      kind: 'feature',
      content: '描述',
      contact: 'alice@example.com',
      attachmentIds: ['res-1', 'res-2'],
    })
    expect(result).toEqual({ ok: true })
    expect(submitted[0]).toEqual({
      title: '标题',
      content: '描述',
      kind: 'feature',
      contact: 'alice@example.com',
      attachment_resource_ids: ['res-1', 'res-2'],
    })
  })

  test('submitFeedback 失败归一为分类化回执，不伪造成功', async () => {
    const ports = makePorts({
      submitFeedback: async () => {
        throw { kind: 'validation', message: 'contact 过长' }
      },
    })
    await expect(ports.submitFeedback({
      title: 't',
      kind: 'bug',
      content: 'c',
      contact: '',
      attachmentIds: [],
    })).resolves.toEqual({ ok: false, kind: 'validation', message: 'contact 过长' })
  })

  test('反馈轴未接通：列表落空数组，提交返回不可用回执', async () => {
    const ports = makePorts({})
    await expect(ports.getFeedbacks()).resolves.toEqual([])
    await expect(ports.submitFeedback({
      title: 't',
      kind: 'bug',
      content: 'c',
      contact: '',
      attachmentIds: [],
    })).resolves.toEqual({ ok: false, kind: 'unavailable', message: '' })
  })
})

describe('反馈附件上传 → account 域端口翻译', () => {
  test('图片走 reserve → 分片 → complete，返回资源 id', async () => {
    const calls: Record<string, unknown> = {}
    const assets: AccountOssCapability = {
      async reserve(req) {
        calls.reserve = req
        return { session_id: 's1' } as never
      },
      async uploadChunk(req, index, body) {
        calls.chunk = { req, index, size: body.length }
        return {} as never
      },
      async complete(req) {
        calls.complete = req
        return { id: 'res-9' } as never
      },
    }
    const ports = makePorts({}, assets)
    const file = new File([new Uint8Array([1, 2, 3])], 'shot.png', { type: 'image/png' })
    const result = await ports.uploadFeedbackAttachment(file)
    expect(result).toEqual({ ok: true, resourceId: 'res-9' })
    expect(calls.reserve).toMatchObject({ total_size: 3 })
    expect((calls.reserve as { upload_key: string }).upload_key).toMatch(/^fb-att-/)
    expect(calls.chunk).toMatchObject({ index: 0, size: 3 })
    expect(calls.complete).toMatchObject({ kind: 'image', total_size: 3 })
  })

  test('视频按 video kind 登记', async () => {
    const calls: Record<string, unknown> = {}
    const assets: AccountOssCapability = {
      async reserve(req) {
        calls.reserve = req
        return { session_id: 's1' } as never
      },
      async uploadChunk(req, index, body) {
        calls.chunk = { index, size: body.length }
        return {} as never
      },
      async complete(req) {
        calls.complete = req
        return { id: 'res-10' } as never
      },
    }
    const ports = makePorts({}, assets)
    const file = new File([new Uint8Array([1, 2, 3, 4])], 'clip.mp4', { type: 'video/mp4' })
    await expect(ports.uploadFeedbackAttachment(file)).resolves.toEqual({ ok: true, resourceId: 'res-10' })
    expect(calls.complete).toMatchObject({ kind: 'video', total_size: 4 })
  })

  test('非图片 / 视频拦为 validation，不调用摄入链路', async () => {
    let reserveCalled = false
    const assets: AccountOssCapability = {
      async reserve() {
        reserveCalled = true
        return { session_id: 's1' } as never
      },
    }
    const ports = makePorts({}, assets)
    const file = new File(['note'], 'note.txt', { type: 'text/plain' })
    await expect(ports.uploadFeedbackAttachment(file)).resolves.toEqual({
      ok: false,
      kind: 'validation',
      message: '',
    })
    expect(reserveCalled).toBe(false)
  })

  test('摄入轴未接通返回不可用回执', async () => {
    const ports = makePorts({}, {})
    const file = new File([new Uint8Array([1])], 'a.png', { type: 'image/png' })
    await expect(ports.uploadFeedbackAttachment(file)).resolves.toEqual({
      ok: false,
      kind: 'unavailable',
      message: '',
    })
  })

  test('complete 失败归一为分类化回执，不伪造成功', async () => {
    const assets: AccountOssCapability = {
      async reserve() {
        return { session_id: 's1' } as never
      },
      async uploadChunk() {
        return {} as never
      },
      async complete() {
        throw { kind: 'validation', message: 'kind 不被接受' }
      },
    }
    const ports = makePorts({}, assets)
    const file = new File([new Uint8Array([1])], 'a.mp4', { type: 'video/mp4' })
    await expect(ports.uploadFeedbackAttachment(file)).resolves.toEqual({
      ok: false,
      kind: 'validation',
      message: 'kind 不被接受',
    })
  })
})
