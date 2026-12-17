import { useCallback, useEffect, useState } from 'react'
import type { ArkCertifyPort, ArkCertifyRequest, AssetsPorts } from '../model/ports'
import type { ArkGroup } from '../model/types'

/**
 * ARK 认证（B-06）：依赖外部火山方舟服务与 account/admin 配置，新后端无对应 capability。
 * 端口未接入时 `enabled=false`，认证弹窗整体 disabled 占位 + 缺口文案；不放开"提交即成功"。
 */
export interface ArkCertifyApi {
  groups: ArkGroup[]
  loading: boolean
  enabled: boolean
  submit: (req: ArkCertifyRequest) => Promise<void>
}

export function useArkCertify(ports: AssetsPorts): ArkCertifyApi {
  const [groups, setGroups] = useState<ArkGroup[]>([])
  const [loading, setLoading] = useState(false)
  const port: ArkCertifyPort | null = ports.ark

  useEffect(() => {
    if (port === null) return
    const controller = new AbortController()
    setLoading(true)
    port
      .groups(controller.signal)
      .then(setGroups)
      .catch(() => setGroups([]))
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [port])

  const submit = useCallback(
    async (req: ArkCertifyRequest) => {
      if (port === null) return
      await port.submit(req)
    },
    [port],
  )

  return { groups, loading, enabled: port !== null, submit }
}
