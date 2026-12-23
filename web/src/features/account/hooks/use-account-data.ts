import { useEffect, useState } from 'react'
import type { AccountPorts } from '../model/ports'
import type {
  AccountFeatureFlags,
  AccountPreferences,
  AccountProfile,
  AccountStorageGrantEntry,
  AccountStorageUsage,
  FeedbackItem,
  MemoryItem,
  ModelDefaultOption,
  PromptTemplate,
  WalletBalance,
  WalletLedgerEntry,
} from '../model/types'
import { UNAVAILABLE_FEATURE_FLAGS } from '../model/types'

export type AccountDataStatus = 'loading' | 'ready' | 'error'

export interface AccountData {
  status: AccountDataStatus
  flags: AccountFeatureFlags
  profile: AccountProfile | null
  preferences: AccountPreferences | null
  models: ModelDefaultOption[]
  prompts: PromptTemplate[]
  memory: MemoryItem[]
  feedbacks: FeedbackItem[]
  wallet: WalletBalance | null
  walletEntries: WalletLedgerEntry[]
  storageUsage: AccountStorageUsage | null
  storageGrants: AccountStorageGrantEntry[]
}

const INITIAL: AccountData = {
  status: 'loading',
  flags: UNAVAILABLE_FEATURE_FLAGS,
  profile: null,
  preferences: null,
  models: [],
  prompts: [],
  memory: [],
  feedbacks: [],
  wallet: null,
  walletEntries: [],
  storageUsage: null,
  storageGrants: [],
}

/**
 * 设置页数据投影：经端口拉取资料 / 偏好 / 模型 / 模板 / 记忆 / 反馈。
 * 各来源独立兜底，单项缺失不拖垮整页；端口未接入时整体保持空态外壳。
 */
export function useAccountData(ports: AccountPorts): AccountData {
  const [data, setData] = useState<AccountData>(INITIAL)

  useEffect(() => {
    let alive = true

    void (async () => {
      const [
        flags,
        profile,
        preferences,
        models,
        prompts,
        memory,
        feedbacks,
        wallet,
        walletEntries,
        storageUsage,
        storageGrants,
      ] = await Promise.all([
        ports.getFeatureFlags().catch(() => null),
        ports.getProfile().catch(() => null),
        ports.getPreferences().catch(() => null),
        ports.getModelDefaults().catch(() => []),
        ports.getPromptTemplates().catch(() => []),
        ports.getAgentMemory().catch(() => []),
        ports.getFeedbacks().catch(() => []),
        ports.getWalletBalance().catch(() => null),
        ports.getWalletLedger({ limit: 20, offset: 0 }).catch(() => []),
        ports.getStorageUsage().catch(() => null),
        ports.listStorageGrants().catch(() => []),
      ])
      if (!alive) return
      setData({
        status: 'ready',
        flags: flags ?? UNAVAILABLE_FEATURE_FLAGS,
        profile,
        preferences,
        models,
        prompts,
        memory,
        feedbacks,
        wallet,
        walletEntries,
        storageUsage,
        storageGrants,
      })
    })()

    return () => {
      alive = false
    }
  }, [ports])

  return data
}
