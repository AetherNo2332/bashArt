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

/**
 * 每日轮换提示词：按 dayKey 做确定性起点偏移，隔夜回前台重排；不依赖当前时间，
 * 便于窄测。pool 为消息层提供的候选文案，本函数只负责取前 count 条。
 */
export function rotateSuggestions(
  pool: readonly string[],
  dayKey: string,
  count: number,
  offset = 0,
): string[] {
  if (pool.length === 0) return []
  let hash = 0
  for (const char of dayKey) hash = (hash * 31 + char.charCodeAt(0)) >>> 0
  const start = (((hash % pool.length) + offset) % pool.length + pool.length) % pool.length
  const out: string[] = []
  for (let i = 0; i < Math.min(count, pool.length); i += 1) {
    const item = pool[(start + i) % pool.length]
    if (item !== undefined) out.push(item)
  }
  return out
}
