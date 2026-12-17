import type { JSX } from 'react'
import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { usePerfProbe } from '../hooks/use-perf-probe'
import { useCanvasStore, type PerformanceMode } from '../model/store'
import { PERFORMANCE_REASON_KEY } from '../model/store-ui'

/**
 * 性能观测 HUD（设计 §4.8 / §7）：仅探针开启（`?canvasPerf=1`）时挂载。
 *
 * 展示：帧 P50/P95、挂载 / 访问节点与边数、小地图重画次数与最近耗时、当前档位与原因。
 * 文案全部走 messages；样式只用 token / 语义类（G12/G13/G15/no-hardcoded-type）。
 * 本组件不挂 rAF、不写 store / 视口通道；快照由渲染期从 perf-metrics 读取。
 */

const MODE_KEY: Record<PerformanceMode, MessageKey> = {
  auto: 'canvas.toolbar.mode.auto',
  balanced: 'canvas.toolbar.mode.balanced',
  performance: 'canvas.toolbar.mode.performance',
}

function formatMs(value: number): string {
  return Number.isFinite(value) ? value.toFixed(1) : '0.0'
}

export function PerfHud(): JSX.Element | null {
  const t = useT()
  const probe = usePerfProbe()
  const mode = useCanvasStore((state) => state.performanceMode)
  const reason = useCanvasStore((state) => state.performanceReason)

  if (!probe.enabled) return null

  const snapshot = probe.snapshot()
  const { scene } = snapshot
  const modeKey = MODE_KEY[mode] ?? MODE_KEY.auto
  const reasonKey = PERFORMANCE_REASON_KEY[reason] ?? PERFORMANCE_REASON_KEY.default

  return (
    <aside
      className="absolute right-inset-x top-topbar-offset z-panel-floating w-52 rounded-lg border border-line bg-canvas-panel p-2.5 shadow-[var(--canvas-panel-shadow)]"
      data-perf-hud
      aria-label={t('canvas.perf.title')}
    >
      <div className="text-label font-medium text-fg">{t('canvas.perf.title')}</div>
      <dl className="mt-1.5 flex flex-col gap-1 text-caption text-muted">
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.frameP50.label')}</dt>
          <dd className="font-mono text-label text-faint">{formatMs(snapshot.frameP50)}ms</dd>
        </div>
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.frameP95.label')}</dt>
          <dd className="font-mono text-label text-faint">{formatMs(snapshot.frameP95)}ms</dd>
        </div>
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.nodes.label')}</dt>
          <dd className="font-mono text-label text-faint">
            {scene.mountedNodes}/{scene.visitedNodes}
          </dd>
        </div>
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.edges.label')}</dt>
          <dd className="font-mono text-label text-faint">
            {scene.mountedEdges}/{scene.visitedEdges}
          </dd>
        </div>
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.minimap.label')}</dt>
          <dd className="font-mono text-label text-faint">
            {snapshot.minimapDraws} · {formatMs(snapshot.minimapLastMs)}ms
          </dd>
        </div>
        <div className="flex items-center justify-between gap-2">
          <dt>{t('canvas.perf.mode.label')}</dt>
          <dd className="text-label text-fg">
            {t(modeKey)}
            <span className="ml-1 text-caption text-faint">{t(reasonKey)}</span>
          </dd>
        </div>
      </dl>
    </aside>
  )
}
