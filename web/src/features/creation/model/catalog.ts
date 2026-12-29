import type { TemplateCategory, TemplateItem } from './types'

/** 画廊可选分类；`all` 是前端筛选态，不属于后端目录分类。 */
export type GalleryCategoryFilter = TemplateCategory | 'all'

export const TEMPLATE_CATEGORIES: readonly TemplateCategory[] = [
  'video',
  'image',
  'film',
  'text',
]

/**
 * 模板筛选：分类精确匹配 + 关键词命中标题 / 摘要 / 作者 / 标签（大小写不敏感）。
 * 纯函数：不读端口、不持状态。
 */
export function filterTemplates(
  templates: readonly TemplateItem[],
  category: GalleryCategoryFilter,
  keyword: string,
): TemplateItem[] {
  const normalized = keyword.trim().toLowerCase()
  return templates.filter((template) => {
    if (category !== 'all' && template.category !== category) return false
    if (normalized === '') return true
    const haystack = [template.title, template.summary, template.author, ...template.tags]
      .join(' ')
      .toLowerCase()
    return haystack.includes(normalized)
  })
}
