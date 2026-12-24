import { useCallback, useEffect, useMemo, useState } from 'react'
import type { WizardStep } from '../model/provider-catalog-labels'
import {
  matchesProvider,
  usedCatalogTags,
  validMarkup,
} from '../model/provider-catalog-pricing'
import type { AdminPorts } from '../model/ports'
import type {
  AdminProviderCatalogFailure,
  AdminProviderCatalogInstallReceipt,
  AdminProviderCatalogProvider,
  AdminProviderCatalogVerifyResult,
  AdminProviderCatalogView,
} from '../model/types'

/**
 * 服务商目录向导状态机（pick → connect → pricing）。
 *
 * 目录读 / 校验 / 安装全部经注入的 `AdminPorts` 能力轴执行；失败保留分类化原因，
 * 校验失败可显式跳过进入 pricing（此时安装以 `enabled: false` 创建停用渠道）。
 * 安装成功后回读目录刷新 installed_count，并回调刷新渠道列表。
 */
export interface ProviderCatalogController {
  step: WizardStep
  catalog: AdminProviderCatalogView | null
  loading: boolean
  loadFailure: AdminProviderCatalogFailure | null
  keyword: string
  tagFilter: string
  visibleProviders: AdminProviderCatalogProvider[]
  usedTags: AdminProviderCatalogView['tags']
  tagLookup: Map<string, AdminProviderCatalogView['tags'][number]>
  provider: AdminProviderCatalogProvider | null
  channelName: string
  apiKey: string
  verifying: boolean
  verifyResult: AdminProviderCatalogVerifyResult | null
  verifyFailure: AdminProviderCatalogFailure | null
  markup: number | null
  overrides: Record<string, number | null>
  selected: Record<string, boolean>
  chosenModels: AdminProviderCatalogProvider['models']
  totalTiers: number
  overridesValid: boolean
  canInstall: boolean
  installing: boolean
  installFailure: AdminProviderCatalogFailure | null
  installReceipt: AdminProviderCatalogInstallReceipt | null
  load: (refresh?: boolean) => Promise<void>
  setKeyword: (value: string) => void
  setTagFilter: (value: string) => void
  choose: (next: AdminProviderCatalogProvider) => void
  back: () => void
  setChannelName: (value: string) => void
  setApiKey: (value: string) => void
  verify: (skip: boolean) => Promise<void>
  setMarkup: (value: number | null) => void
  setOverride: (modelKey: string, value: number | null) => void
  toggleModel: (modelKey: string, checked: boolean) => void
  install: () => Promise<void>
}

const MISSING_KEY_FAILURE: AdminProviderCatalogFailure = {
  kind: 'invalid_input',
  status: 0,
  code: '',
  message: '',
}

export function useProviderCatalog(
  ports: AdminPorts,
  onInstalled?: () => void | Promise<void>,
): ProviderCatalogController {
  const [step, setStep] = useState<WizardStep>('pick')
  const [catalog, setCatalog] = useState<AdminProviderCatalogView | null>(null)
  const [loading, setLoading] = useState(false)
  const [loadFailure, setLoadFailure] = useState<AdminProviderCatalogFailure | null>(null)
  const [keyword, setKeyword] = useState('')
  const [tagFilter, setTagFilter] = useState('')

  const [provider, setProvider] = useState<AdminProviderCatalogProvider | null>(null)
  const [channelName, setChannelName] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [verifying, setVerifying] = useState(false)
  const [verifyResult, setVerifyResult] = useState<AdminProviderCatalogVerifyResult | null>(null)
  const [verifyFailure, setVerifyFailure] = useState<AdminProviderCatalogFailure | null>(null)

  const [markup, setMarkup] = useState<number | null>(30)
  const [overrides, setOverrides] = useState<Record<string, number | null>>({})
  const [selected, setSelected] = useState<Record<string, boolean>>({})
  const [installing, setInstalling] = useState(false)
  const [installFailure, setInstallFailure] = useState<AdminProviderCatalogFailure | null>(null)
  const [installReceipt, setInstallReceipt] = useState<AdminProviderCatalogInstallReceipt | null>(null)

  const load = useCallback(
    async (refresh = false) => {
      setLoading(true)
      setLoadFailure(null)
      try {
        const result = refresh
          ? await ports.refreshProviderCatalog()
          : await ports.getProviderCatalog()
        if (!result.ok) {
          setLoadFailure(result)
          return
        }
        setCatalog(result.catalog)
      } catch {
        // 端口契约保证返回分类化结果；异常路径不伪造空目录。
        setLoadFailure({
          kind: 'unknown',
          status: 0,
          code: '',
          message: '',
        })
      } finally {
        setLoading(false)
      }
    },
    [ports],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  const visibleProviders = useMemo(
    () =>
      (catalog?.providers ?? []).filter(
        (item) =>
          (tagFilter === '' || item.tags.includes(tagFilter)) && matchesProvider(item, keyword),
      ),
    [catalog, keyword, tagFilter],
  )
  const tagLookup = useMemo(
    () => new Map((catalog?.tags ?? []).map((item) => [item.id, item])),
    [catalog],
  )
  const usedTags = useMemo(
    () => usedCatalogTags(catalog?.tags ?? [], catalog?.providers ?? []),
    [catalog],
  )

  const choose = useCallback((next: AdminProviderCatalogProvider) => {
    setProvider(next)
    setChannelName(next.name)
    setApiKey('')
    setVerifyResult(null)
    setVerifyFailure(null)
    setOverrides({})
    setSelected(Object.fromEntries(next.models.map((item) => [item.modelKey, item.supported])))
    setInstallFailure(null)
    setInstallReceipt(null)
    setStep('connect')
  }, [])

  const back = useCallback(() => {
    setStep((current) => (current === 'pricing' ? 'connect' : 'pick'))
  }, [])

  const verify = useCallback(
    async (skip: boolean) => {
      if (provider === null) return
      if (skip) {
        setVerifyResult(null)
        setVerifyFailure(null)
        setStep('pricing')
        return
      }
      if (!apiKey.trim()) {
        setVerifyFailure(MISSING_KEY_FAILURE)
        return
      }
      setVerifying(true)
      setVerifyFailure(null)
      try {
        const result = await ports.verifyProviderCatalogKey(provider.id, apiKey.trim())
        if (!result.ok) {
          setVerifyResult(null)
          setVerifyFailure(result)
          return
        }
        setVerifyResult(result.result)
        const missing = new Set(result.result.missingModels)
        setSelected((current) =>
          Object.fromEntries(
            provider.models.map((item) => [
              item.modelKey,
              Boolean(current[item.modelKey]) && item.supported && !missing.has(item.modelKey),
            ]),
          ),
        )
        setStep('pricing')
      } catch {
        setVerifyResult(null)
        setVerifyFailure({ kind: 'unknown', status: 0, code: '', message: '' })
      } finally {
        setVerifying(false)
      }
    },
    [apiKey, ports, provider],
  )

  const toggleModel = useCallback((modelKey: string, checked: boolean) => {
    setSelected((current) => ({ ...current, [modelKey]: checked }))
  }, [])

  const setOverride = useCallback((modelKey: string, value: number | null) => {
    setOverrides((current) => ({ ...current, [modelKey]: value }))
  }, [])

  const chosenModels = useMemo(
    () => (provider?.models ?? []).filter((item) => selected[item.modelKey] === true),
    [provider, selected],
  )
  const totalTiers = chosenModels.reduce((sum, item) => sum + item.priceTiers.length, 0)
  const overridesValid = chosenModels.every(
    (item) =>
      overrides[item.modelKey] === undefined ||
      overrides[item.modelKey] === null ||
      validMarkup(overrides[item.modelKey]),
  )
  const canInstall =
    provider !== null &&
    chosenModels.length > 0 &&
    validMarkup(markup) &&
    overridesValid &&
    channelName.trim() !== '' &&
    apiKey.trim() !== ''

  const install = useCallback(async () => {
    if (provider === null || !canInstall || markup === null) return
    setInstalling(true)
    setInstallFailure(null)
    try {
      const result = await ports.installProviderCatalog(provider.id, {
        name: channelName.trim(),
        apiKey: apiKey.trim(),
        markupPercent: markup,
        models: chosenModels.map((item) => ({
          modelKey: item.modelKey,
          markupPercent: overrides[item.modelKey] ?? null,
        })),
        // 跳过校验时先停用，避免未确认可用的渠道进入线上路由。
        enabled: verifyResult !== null,
      })
      if (!result.ok) {
        setInstallFailure(result)
        return
      }
      setInstallReceipt(result.receipt)
      await onInstalled?.()
      void load(false)
    } catch {
      setInstallFailure({ kind: 'unknown', status: 0, code: '', message: '' })
    } finally {
      setInstalling(false)
    }
  }, [
    apiKey,
    canInstall,
    channelName,
    chosenModels,
    load,
    markup,
    onInstalled,
    overrides,
    ports,
    provider,
    verifyResult,
  ])

  return {
    step,
    catalog,
    loading,
    loadFailure,
    keyword,
    tagFilter,
    visibleProviders,
    usedTags,
    tagLookup,
    provider,
    channelName,
    apiKey,
    verifying,
    verifyResult,
    verifyFailure,
    markup,
    overrides,
    selected,
    chosenModels,
    totalTiers,
    overridesValid,
    canInstall,
    installing,
    installFailure,
    installReceipt,
    load,
    setKeyword,
    setTagFilter,
    choose,
    back,
    setChannelName,
    setApiKey,
    verify,
    setMarkup,
    setOverride,
    toggleModel,
    install,
  }
}
