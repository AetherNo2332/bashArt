import { useEffect, useRef } from 'react'
import { selectModelRefs } from '../model/selectors'
import type { CanvasSessionPorts } from '../model/ports'
import { useCanvasStore } from '../model/store'

function isAbortError(cause: unknown): boolean {
  return cause instanceof Error && cause.name === 'AbortError'
}

/**
 * 把外部模型目录 / 模型能力投影进画布 store：
 * - 挂载时经注入端口拉公共模型目录（节点 `model` 字段候选）；
 * - 目录到齐后一次性预取所有已启用模型的能力并缓存（adapter 按模型去重），
 *   之后在节点里切换模型只读本地缓存，不再逐个请求；
 * - document.nodes 里出现目录外的模型引用（例如历史节点引用已停用模型）时按需补拉；
 * - 不做轮询（G37）：只在端口或模型引用变化时请求，卸载 / 换端口时取消。
 */
export function useCanvasModelCatalog(ports: CanvasSessionPorts): void {
  const modelCatalog = ports.modelCatalog
  const refs = useCanvasStore(selectModelRefs)
  const requested = useRef(new Set<string>())
  const controllers = useRef(new Map<string, AbortController>())

  const requestCapability = (port: NonNullable<CanvasSessionPorts['modelCatalog']>, modelRef: string) => {
    if (requested.current.has(modelRef)) return
    requested.current.add(modelRef)
    const controller = new AbortController()
    controllers.current.set(modelRef, controller)
    useCanvasStore.getState().beginModelCapability(modelRef)
    port
      .capability(modelRef, controller.signal)
      .then((capability) => {
        if (controller.signal.aborted) return
        useCanvasStore.getState().setModelCapability(modelRef, capability)
      })
      .catch((cause: unknown) => {
        if (controller.signal.aborted || isAbortError(cause)) return
        useCanvasStore.getState().failModelCapability(modelRef)
        // 失败允许后续重新触发（例如节点重新引用该模型）。
        requested.current.delete(modelRef)
      })
      .finally(() => {
        if (controllers.current.get(modelRef) === controller) controllers.current.delete(modelRef)
      })
  }

  useEffect(() => {
    if (!modelCatalog) return
    requested.current.clear()
    for (const controller of controllers.current.values()) controller.abort()
    controllers.current.clear()
    useCanvasStore.getState().resetModelCatalog()
    useCanvasStore.getState().setModelCatalogStatus('loading')
    const controller = new AbortController()
    modelCatalog
      .listModels(controller.signal)
      .then((choices) => {
        if (controller.signal.aborted) return
        useCanvasStore.getState().setModelCatalogChoices(choices)
        // 前端一次预取全部已启用模型能力，模型切换不触发新请求。
        for (const choice of choices) {
          if (choice.enabled) requestCapability(modelCatalog, choice.ref)
        }
      })
      .catch((cause: unknown) => {
        if (controller.signal.aborted || isAbortError(cause)) return
        useCanvasStore.getState().setModelCatalogStatus('error')
      })
    return () => {
      controller.abort()
      for (const pending of controllers.current.values()) pending.abort()
      controllers.current.clear()
    }
    // requestCapability 只读写 refs/store，不参与依赖；端口变化时整体重建。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [modelCatalog])

  useEffect(() => {
    if (!modelCatalog) return
    for (const modelRef of refs) {
      requestCapability(modelCatalog, modelRef)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refs, modelCatalog])

  useEffect(
    () => () => {
      for (const controller of controllers.current.values()) controller.abort()
      controllers.current.clear()
    },
    [],
  )
}