import { useMemo } from 'react'
import { useStore } from 'zustand'
import { applyCapabilities, resolveAgentPanelConfig } from '../model/panel-config'
import { useAgentStore, type AgentStoreApi } from '../model/store'
import type { AgentPanelDeclaration, AgentPanelConfig } from '../model/types'

/**
 * 配置解析门面：声明 → 静态 config → 服务端 capabilities 覆盖。
 * 覆盖规则单点在 model/panel-config；本 hook 只做装配与缓存，ui 不直取 model 变换函数。
 */

export function useAgentPanelConfig(
  declaration: AgentPanelDeclaration | null,
  store: AgentStoreApi = useAgentStore,
): AgentPanelConfig | null {
  const capabilities = useStore(store, (state) => state.capabilities)
  return useMemo(() => {
    if (!declaration) return null
    const base = resolveAgentPanelConfig(declaration.configId)
    if (!base) return null
    return applyCapabilities(base, capabilities)
  }, [declaration, capabilities])
}
