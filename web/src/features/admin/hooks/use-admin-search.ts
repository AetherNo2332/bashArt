import { useMemo } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { ADMIN_CONFIGS } from '../model/configs/registry'
import { scoreNavigation } from '../model/navigation-search'
import type { AdminNavConfig } from '../model/types'

/**
 * 后台导航搜索：按标题 / 描述的译文做多词 AND 命中，标题优先计分。
 * 查询为空时返回导航入口全量；匹配在渲染期求值，不缓存第二份清单。
 */
export function useAdminSearch(query: string): readonly AdminNavConfig[] {
  const t = useT()

  return useMemo(() => {
    const trimmed = query.trim()
    if (trimmed.length === 0) return ADMIN_CONFIGS

    return ADMIN_CONFIGS.map((config) => {
      const titleScore = scoreNavigation(t(config.titleKey as MessageKey), trimmed)
      const descriptionScore = scoreNavigation(t(config.descriptionKey as MessageKey), trimmed)
      return { config, score: Math.max(titleScore, descriptionScore) }
    })
      .filter((entry) => entry.score > 0)
      .sort((a, b) => b.score - a.score)
      .map((entry) => entry.config)
  }, [query, t])
}
