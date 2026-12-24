import { describe, expect, test } from 'bun:test'
import {
  FEEDBACK_KIND_OPTIONS,
  FEEDBACK_STATUS_OPTIONS,
  emptyFeedbackQuery,
  feedbackKindOption,
  feedbackStatusOption,
  filterValue,
} from './feedback-query'

describe('emptyFeedbackQuery', () => {
  test('初始查询第一页、无筛选、关键字为 null', () => {
    expect(emptyFeedbackQuery()).toEqual({
      page: 1,
      pageSize: 20,
      status: null,
      kind: null,
      keyword: null,
    })
  })

  test('可指定起始页', () => {
    expect(emptyFeedbackQuery(3).page).toBe(3)
  })
})

describe('filterValue', () => {
  test('空串归一为 null，非空原样返回', () => {
    expect(filterValue('')).toBeNull()
    expect(filterValue('pending')).toBe('pending')
  })
})

describe('状态 / 类型词表', () => {
  test('状态词表闭合：pending / processing / resolved / closed，无 archived', () => {
    expect(FEEDBACK_STATUS_OPTIONS.map((option) => option.value)).toEqual([
      'pending',
      'processing',
      'resolved',
      'closed',
    ])
    expect(FEEDBACK_STATUS_OPTIONS.some((option) => option.value === 'archived')).toBe(false)
  })

  test('词表外取值返回 null，由调用方原样展示', () => {
    expect(feedbackStatusOption('archived')).toBeNull()
    expect(feedbackKindOption('unknown')).toBeNull()
  })
})
