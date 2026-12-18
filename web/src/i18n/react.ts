import { useSyncExternalStore } from 'react'
import {
  changeLocale,
  currentLocale,
  getLocaleRevision,
  subscribeLocale,
  t,
  type Locale,
  type MessageKey,
} from './index'

/**
 * 渲染期取译文。订阅 `languageChanged` 等价事件（内核 revision），
 * 切语言只重渲染，不 reload、不重建业务状态。
 */
export function useT(): (key: MessageKey, params?: Record<string, string | number>) => string {
  useSyncExternalStore(subscribeLocale, getLocaleRevision, getLocaleRevision)
  return t
}

export function useLocale(): {
  locale: Locale
  changeLocale: typeof changeLocale
} {
  useSyncExternalStore(subscribeLocale, getLocaleRevision, getLocaleRevision)
  return { locale: currentLocale(), changeLocale }
}