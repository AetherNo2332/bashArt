import { describe, expect, test } from 'bun:test'
import {
  createAccountCapabilityPorts,
  type AccountFeedbackCapability,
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

function makePorts(feedback: AccountFeedbackCapability) {
  return createAccountCapabilityPorts(
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
    {} as never,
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
