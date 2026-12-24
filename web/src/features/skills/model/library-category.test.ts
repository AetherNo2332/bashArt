import { describe, expect, test } from 'bun:test'
import {
  UNASSIGNED_LIBRARY_CATEGORY,
  libraryCategoryIdFromSelectValue,
  libraryCategorySelectValue,
} from './library-category'

describe('个人库分类选择器值映射', () => {
  test('未分类用哨兵值展示，选择哨兵值还原为空串（清除归属）', () => {
    expect(libraryCategorySelectValue('')).toBe(UNASSIGNED_LIBRARY_CATEGORY)
    expect(libraryCategorySelectValue('cat-1')).toBe('cat-1')
    expect(libraryCategoryIdFromSelectValue(UNASSIGNED_LIBRARY_CATEGORY)).toBe('')
    expect(libraryCategoryIdFromSelectValue('cat-1')).toBe('cat-1')
  })
})
