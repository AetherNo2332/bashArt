import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { AffiliateSettingsView } from '../../model/types'

/**
 * 返佣资格联动提示：语义完全来自端口返回的 `AffiliateSettingsView`。
 *
 * - disabled=true → 返佣未启用；
 * - mode=assigned → 仅被标记为推广人的账号可获得返佣；
 * - mode=all → 所有账号均可推广；
 * - 其他 mode → 如实展示策略值，不臆造业务判断。
 *
 * settings 为 null（端口未接通）时不渲染提示，避免把"取不到策略"说成"未启用"。
 */
export function PromoterHint(props: { settings: AffiliateSettingsView | null }) {
  const t = useT()
  const { settings } = props
  if (settings === null) return null

  let key: MessageKey
  let params: Record<string, string | number> | undefined
  if (!settings.enabled) {
    key = 'admin.promoter.hint.disabled'
  } else if (settings.mode === 'assigned') {
    key = 'admin.promoter.hint.assigned'
  } else if (settings.mode === 'all') {
    key = 'admin.promoter.hint.all'
  } else {
    key = 'admin.promoter.hint.mode'
    params = { mode: settings.mode }
  }

  return <p className="text-caption text-muted">{t(key, params)}</p>
}
