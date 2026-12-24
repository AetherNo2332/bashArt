import type { PluginFilter, PluginItem, SkillFilter, SkillItem, SkillSort } from './types'

/** 关键词匹配：名称 / 作者 / 分类 / 简介，小写包含。 */
export function matchesKeyword(skill: SkillItem, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (query === '') return true
  const haystack = [skill.name, skill.author, skill.category, skill.summary, skill.description]
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

/** 按分类与关键词过滤技能目录。 */
export function filterSkills(skills: readonly SkillItem[], filter: SkillFilter): SkillItem[] {
  return skills.filter((skill) => {
    if (
      filter.categoryId !== null &&
      skill.category !== filter.categoryId &&
      skill.libraryCategoryId !== filter.categoryId
    )
      return false
    if (!matchesKeyword(skill, filter.keyword)) return false
    return true
  })
}

/** 排序口径：mostAdded 加入数降序；latest 最新创建；updated 最近更新。 */
export function sortSkills(skills: readonly SkillItem[], sort: SkillSort): SkillItem[] {
  const copy = [...skills]
  switch (sort) {
    case 'mostAdded':
      return copy.sort((a, b) => b.addedCount - a.addedCount)
    case 'latest':
      return copy.sort((a, b) => b.createdAt - a.createdAt)
    case 'updated':
      return copy.sort((a, b) => b.updatedAt - a.updatedAt)
  }
}

export interface SkillPage {
  items: SkillItem[]
  total: number
  page: number
  pageCount: number
}

/** 分页：page 从 1 起；越界回落到末页。 */
export function paginateSkills(
  skills: readonly SkillItem[],
  page: number,
  pageSize: number,
): SkillPage {
  const total = skills.length
  const pageCount = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(Math.max(1, page), pageCount)
  const start = (safePage - 1) * pageSize
  return { items: skills.slice(start, start + pageSize), total, page: safePage, pageCount }
}

/** 插件关键词匹配：名称 / 描述 / 标签 / 贡献类型。 */
export function pluginMatchesKeyword(plugin: PluginItem, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (query === '') return true
  const haystack = [
    plugin.name,
    plugin.description,
    plugin.contributionType,
    plugin.entryPosition,
    ...plugin.capabilityTags,
  ]
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

/** 按分类 / 状态 / 来源 / 关键词过滤插件目录。 */
export function filterPlugins(plugins: readonly PluginItem[], filter: PluginFilter): PluginItem[] {
  return plugins.filter((plugin) => {
    if (filter.category !== null && filter.category !== 'all' && !plugin.categories.includes(filter.category))
      return false
    if (filter.status !== 'all' && plugin.status !== filter.status) return false
    if (filter.source !== 'all' && plugin.source !== filter.source) return false
    if (!pluginMatchesKeyword(plugin, filter.keyword)) return false
    return true
  })
}
