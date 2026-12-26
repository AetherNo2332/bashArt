import type { SkillItem, SkillSort } from './types'

/** 排序口径：latest 最新创建；updated 最近更新。 */
export function sortSkills(skills: readonly SkillItem[], sort: SkillSort): SkillItem[] {
  const copy = [...skills]
  switch (sort) {
    case 'latest':
      return copy.sort((a, b) => b.createdAt - a.createdAt)
    case 'updated':
      return copy.sort((a, b) => b.updatedAt - a.updatedAt)
  }
}
