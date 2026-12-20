import { useReducedMotion } from 'motion/react'
import { useState } from 'react'
import { useAsciiStage } from '../hooks/use-ascii-stage'

/**
 * 登录弹窗 / 登录页品牌侧栏的无媒体回退：整块侧栏铺满字符点阵动画。
 *
 * 内容由 `ascii.rest` 的五个原生作品（MIT：galaxy / aurora / jellyfish / fireworks / starfield）轮换，
 * 每 10 秒淡入切换，四周铺本页的慢闪星点；登录标题与功能清单叠在动画上方（z-10）。
 * 减少动态效果偏好或库不可用时退回静态点阵占位，不阻断登录表单。
 */
export function AsciiBrandStage() {
  const reducedMotion = useReducedMotion() === true
  const [failed, setFailed] = useState(false)
  const canvasRef = useAsciiStage(!reducedMotion && !failed, () => setFailed(true))
  const staticMode = reducedMotion || failed

  return (
    <div
      aria-hidden="true"
      data-ascii-brand-stage={staticMode ? 'static' : 'canvas'}
      className="pointer-events-none absolute inset-0 overflow-hidden"
    >
      {staticMode ? (
        <div className="bc-dot-matrix-stage absolute inset-0 flex items-center justify-center">
          <div className="bc-dot-matrix-grid" />
          <div className="bc-dot-matrix-pulse" />
          <div className="bc-dot-matrix-mask" />
          <span className="relative z-10 inline-flex size-12 items-center justify-center rounded-lg border border-line bg-raised/90 text-fg shadow-sm backdrop-blur-sm">
            <span className="studio-navigation-logo-glyph size-6" />
          </span>
        </div>
      ) : (
        <canvas
          ref={canvasRef}
          data-ascii-brand-canvas
          className="absolute inset-0 h-full w-full invert dark:invert-0"
        />
      )}
      <div className="absolute inset-0 bg-gradient-to-t from-surface from-0% via-surface/85 via-30% to-transparent to-50%" />
    </div>
  )
}
