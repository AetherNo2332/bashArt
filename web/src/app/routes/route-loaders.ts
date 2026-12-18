import { ensureLocaleAreas, type LocaleArea } from '@/i18n'
import type { FeatureKey } from './route-paths'

/**
 * 域门面加载器 + 文案域加载：整个应用只有这一份「域 → chunk」声明。
 * 路由懒加载、首屏当前路由预热、空闲后台预取、导航悬停预取全部复用它，
 * 同一域的并发加载合并成一个 Promise；失败后移除缓存，真正打开时允许重试。
 *
 * 本文件不 import React：入口 `main.tsx` 可以直接静态引用，在 i18n 门之前
 * 并行发起当前路由域字节下载，而不会把 React / 路由表拉进入口静态闭包。
 */
const featureLoaders = {
  account: () => import('@/features/account'),
  affiliate: () => import('@/features/affiliate'),
  admin: () => import('@/features/admin'),
  agent: () => import('@/features/agent'),
  assets: () => import('@/features/assets'),
  canvas: () => import('@/features/canvas'),
  creation: () => import('@/features/creation'),
  drama: () => import('@/features/drama'),
  ecommerce: () => import('@/features/ecommerce'),
  shortplay: () => import('@/features/shortplay'),
  skills: () => import('@/features/skills'),
  tasks: () => import('@/features/tasks'),
  workbench: () => import('@/features/workbench'),
  auth: () => import('@/app/auth-scene'),
} as const satisfies Record<FeatureKey, () => Promise<unknown>>

export type FeatureModule<K extends FeatureKey> = Awaited<ReturnType<(typeof featureLoaders)[K]>>

const FEATURE_MESSAGE_AREA: Readonly<Record<FeatureKey, LocaleArea>> = {
  account: 'account',
  affiliate: 'affiliate',
  admin: 'admin',
  agent: 'agent',
  assets: 'assets',
  canvas: 'canvas',
  creation: 'creation',
  drama: 'drama',
  ecommerce: 'ecommerce',
  shortplay: 'shortplay',
  skills: 'skills',
  tasks: 'tasks',
  workbench: 'workbench',
  auth: 'auth',
}

/** 该域对应的文案域（启动门只预载 app + 当前路由域）。 */
export function featureMessageArea(key: FeatureKey): LocaleArea {
  return FEATURE_MESSAGE_AREA[key]
}

const pending = new Map<FeatureKey, Promise<unknown>>()
const loaded = new Set<FeatureKey>()

/** 加载域门面 chunk，并补齐该域文案；并发调用共享同一 Promise。 */
export function loadFeature<K extends FeatureKey>(key: K): Promise<FeatureModule<K>> {
  const existing = pending.get(key)
  if (existing) return existing as Promise<FeatureModule<K>>
  const promise = Promise.all([featureLoaders[key](), ensureLocaleAreas([FEATURE_MESSAGE_AREA[key]])])
    .then(([module]) => {
      loaded.add(key)
      return module
    })
    .catch((error: unknown) => {
      pending.delete(key)
      throw error
    })
  pending.set(key, promise)
  return promise as Promise<FeatureModule<K>>
}

/** 只发起域模块 + 文案字节下载，不关心结果（预取失败留给真正打开时按需重试）。 */
export function preloadFeatureModule(key: FeatureKey): void {
  void loadFeature(key).catch(() => undefined)
}

export function isFeatureLoaded(key: FeatureKey): boolean {
  return loaded.has(key)
}