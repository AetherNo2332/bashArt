import {
  createContext,
  useContext,
  useEffect,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react'
import type {
  CanvasFileSink,
  CanvasLibraryPorts,
  CanvasSessionPorts,
  CanvasTransport,
  CanvasViewportPreferenceStore,
} from '@/features/canvas'
import { createBrowserLocalKvPort } from '@/foundation/storage/browser-storage'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { loaderClock } from '../layout/loader-clock'
import { LoadingSignal } from '../layout/loading-signal'

const CanvasPortsContext = createContext<CanvasSessionPorts | null>(null)

const VIEWPORT_PREFERENCE_KEY = (scope: string, canvasId: string) =>
  `canvas.viewport.v1:${scope}:${canvasId}`

function createFileSink(device: ReturnType<typeof useDevice>): CanvasFileSink {
  return {
    save(filename, content, mime) {
      const blob = new Blob([content], { type: mime })
      const url = device.download.createObjectUrl(blob)
      try {
        device.download.triggerDownload(url, filename)
      } finally {
        device.download.revokeObjectUrl(url)
      }
    },
  }
}

function createViewportPreferenceStore(): CanvasViewportPreferenceStore {
  const kv = createBrowserLocalKvPort()
  return {
    load(scope, canvasId) {
      return kv.get(VIEWPORT_PREFERENCE_KEY(scope, canvasId))
    },
    save(scope, canvasId, raw) {
      kv.set(VIEWPORT_PREFERENCE_KEY(scope, canvasId), raw)
    },
  }
}

export function useCanvasPorts(): CanvasSessionPorts {
  const ports = useContext(CanvasPortsContext)
  if (!ports) throw new Error('CanvasSessionProvider is missing')
  return ports
}

/**
 * 装配层：唯一认识"真实实现 / fake 实现"的地方。
 *
 * - 开发默认 fake（`VITE_CANVAS_BACKEND !== 'http'`），生产只走 HTTP；
 * - fake 只在 DEV 分支动态 import，生产构建不含 fake chunk；
 * - 外协后端交付后，只换 transport 的实现，不动内核。
 */
export function CanvasSessionProvider({ children }: { children: ReactNode }) {
  const device = useDevice()
  const [ports, setPorts] = useState<CanvasSessionPorts | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    void (async () => {
      try {
        let transport: CanvasTransport
        let library: CanvasLibraryPorts | undefined
        if (import.meta.env.DEV && import.meta.env.VITE_CANVAS_BACKEND !== 'http') {
          const [{ createFakeCanvasTransport }, { createFakeCanvasLibraryPorts }] = await Promise.all([
            import('@/app/mock/canvas-fake'),
            import('@/app/mock/canvas-library-fake'),
          ])
          transport = createFakeCanvasTransport()
          // 列表与编辑器复用同一个 transport 实例，nodeCount 与 fake 画布同源。
          library = createFakeCanvasLibraryPorts(transport, 'local-account')
        } else {
          const { createCanvasHttpLibraryPorts, createCanvasHttpTransport } = await import('@/features/canvas')
          const baseUrl = import.meta.env.VITE_API_BASE ?? '/api'
          transport = createCanvasHttpTransport({ baseUrl })
          library = createCanvasHttpLibraryPorts({ baseUrl, accountScope: 'local-account' })
        }
        if (!alive) return
        setPorts({
          transport,
          clock: {
            now: () => Date.now(),
            newOpId: () => crypto.randomUUID(),
          },
          files: createFileSink(device),
          viewportPreference: createViewportPreferenceStore(),
          accountScope: 'local-account',
          ...(library ? { library } : {}),
        })
      } catch (cause) {
        if (!alive) return
        setError(cause instanceof Error ? cause.message : String(cause))
      }
    })()
    return () => {
      alive = false
    }
  }, [device])

  if (!ports) return <CanvasSessionFallback error={error} />

  return <CanvasPortsContext.Provider value={ports}>{children}</CanvasPortsContext.Provider>
}

/**
 * 会话端口准备期间的占位：沿用 index.html 启动壳同一条发丝扫光（LoadingSignal + loaderClock
 * 相位对齐）与同一条启动文案，不再另起第二套加载条；端口就绪后由当前路由内容直接替换。
 */
function CanvasSessionFallback({ error }: { error: string | null }) {
  const t = useT()
  const [style] = useState<CSSProperties>(() => loaderClock.read() as CSSProperties)

  useEffect(() => {
    loaderClock.enter()
    return () => loaderClock.leave()
  }, [])

  if (error) {
    return (
      <div className="grid h-full place-items-center" role="alert">
        <p className="font-mono text-label text-danger">{error}</p>
      </div>
    )
  }

  return (
    <div
      data-session-loading="true"
      role="status"
      aria-live="polite"
      aria-busy="true"
      className="grid h-full place-items-center"
      style={style}
    >
      <div className="flex flex-col items-center gap-[var(--space-3)]">
        <LoadingSignal />
        <span className="text-ui text-fg">{t('app.loading.boot')}</span>
      </div>
    </div>
  )
}