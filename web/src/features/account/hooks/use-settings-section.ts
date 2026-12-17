import { useSearchParams } from 'react-router-dom'
import { resolveSection, type SettingSectionId } from '../model/settings-sections'
import type { AccountFeatureFlags } from '../model/types'

/**
 * 设置深链：`?section=<id>` 解析为可见分组；非法 / 被门控的分组回落到 profile。
 * 分组选择只改 URL 查询参数，不 reload、不重建页面状态。
 */
export function useSettingsSection(flags: AccountFeatureFlags) {
  const [searchParams, setSearchParams] = useSearchParams()
  const section = resolveSection(searchParams.get('section'), flags)

  const selectSection = (next: SettingSectionId) => {
    if (next === 'profile') {
      setSearchParams({}, { replace: false })
    } else {
      setSearchParams({ section: next }, { replace: false })
    }
  }

  return { section, selectSection }
}
