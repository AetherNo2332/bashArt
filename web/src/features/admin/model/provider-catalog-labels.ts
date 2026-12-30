/**
 * 服务商目录向导的域内自有枚举 → 文案 / 色调映射（唯一 owner，§7.10 第 7 条）。
 *
 * 标签集合、价格档与规格键全部由后端目录声明派生，本文件只持有 admin 域自己的
 * UI 文案 key 与语义色调映射，不构成第二份业务清单。
 */

import type { MessageKey } from '@/i18n'
import type {
  AdminProviderCatalogFailureKind,
  AdminProviderCatalogSource,
} from './types'

export type WizardStep = 'pick' | 'connect' | 'pricing'
export type CatalogTagTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

export const PROVIDER_CATALOG_STEPS: readonly {
  step: WizardStep
  labelKey: MessageKey
}[] = [
  { step: 'pick', labelKey: 'admin.providerCatalog.step.pick' },
  { step: 'connect', labelKey: 'admin.providerCatalog.step.connect' },
  { step: 'pricing', labelKey: 'admin.providerCatalog.step.pricing' },
]

export const PROVIDER_CATALOG_SOURCE_KEYS: Readonly<
  Record<AdminProviderCatalogSource, MessageKey>
> = {
  live: 'admin.providerCatalog.source.live',
  cache: 'admin.providerCatalog.source.cache',
  unavailable: 'admin.providerCatalog.source.unavailable',
  disabled: 'admin.providerCatalog.source.disabled',
}

export const PROVIDER_CATALOG_FAILURE_KEYS: Readonly<
  Record<AdminProviderCatalogFailureKind, MessageKey>
> = {
  forbidden: 'admin.providerCatalog.error.forbidden',
  invalid_input: 'admin.providerCatalog.error.invalid_input',
  not_found: 'admin.providerCatalog.error.not_found',
  conflict: 'admin.providerCatalog.error.conflict',
  unavailable: 'admin.providerCatalog.error.unavailable',
  invalid_credentials: 'admin.providerCatalog.error.invalid_credentials',
  aborted: 'admin.providerCatalog.error.aborted',
  network: 'admin.providerCatalog.error.network',
  unknown: 'admin.providerCatalog.error.unknown',
}

/** 域内能力词表 → 文案 key；未知取值由视图层原样展示。 */
export const PROVIDER_CATALOG_CAPABILITY_KEYS: Readonly<Record<string, MessageKey>> = {
  text: 'admin.providerCatalog.capability.text',
  image: 'admin.providerCatalog.capability.image',
  video: 'admin.providerCatalog.capability.video',
  audio: 'admin.providerCatalog.capability.audio',
}

/** 后端标签 tone → 共享 Tag 语义色调；未知归 default。 */
export function catalogTagTone(tone: string): CatalogTagTone {
  switch (tone) {
    case 'success':
    case 'warning':
    case 'danger':
    case 'info':
      return tone
    default:
      return 'default'
  }
}
