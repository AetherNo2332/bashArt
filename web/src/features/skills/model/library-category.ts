/**
 * 个人库分类选择器的值映射：Radix SelectItem 不能用空字符串 value，所以
 * “未分类”在控件内用哨兵值表示；进入端口 / 服务端前必须还原为空串。
 */
export const UNASSIGNED_LIBRARY_CATEGORY = '__unassigned__'

export function libraryCategorySelectValue(categoryId: string): string {
  return categoryId === '' ? UNASSIGNED_LIBRARY_CATEGORY : categoryId
}

export function libraryCategoryIdFromSelectValue(value: string): string {
  return value === UNASSIGNED_LIBRARY_CATEGORY ? '' : value
}
