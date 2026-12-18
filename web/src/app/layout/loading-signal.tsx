import { cn } from '@/shared/ui/cn'

/**
 * 统一加载信号条（160×1 px 发丝扫光）：与 index.html 启动壳 .boot-hairline 共用同一套
 * 尺寸、时长与关键帧（160×1、1.1s ease-in-out、translateX(-100% → 350%)）。
 * 相位由宿主元素 style 上的 `--loader-clock` 决定；纯呈现组件，不含状态与 IO。
 */
export function LoadingSignal({ className }: { className?: string }) {
  return (
    <span className={cn('loading-signal', className)} aria-hidden="true">
      <i />
    </span>
  )
}