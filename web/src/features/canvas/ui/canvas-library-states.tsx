import type { ReactNode } from 'react'
import { Frame, Info } from 'lucide-react'
import { Button } from '@/shared/ui/button'

/** 目录服务未接入提示条：信息图标 + 缺口文案。 */
export function LibraryUnavailableNotice({ notice }: { notice: string }) {
  return (
    <div data-library-unavailable className="flex items-start gap-2 rounded-lg border border-line-subtle bg-surface p-3">
      <Info className="mt-0.5 size-4 shrink-0 text-muted" aria-hidden />
      <p className="text-caption leading-[var(--lh-body)] text-muted">{notice}</p>
    </div>
  )
}

/** 加载态：无数据时展示，aria-busy 标注进行中。 */
export function LibraryLoading({ label }: { label: string }) {
  return (
    <div aria-busy="true" data-library-loading className="flex h-full flex-col items-center justify-center p-8">
      <p className="text-body text-muted">{label}</p>
    </div>
  )
}

/** 错误态：标题 + 说明 + 重试动作；无数据时展示。 */
export function LibraryErrorState(props: {
  title: string
  hint: string
  retryLabel: string
  onRetry: () => void
}) {
  return (
    <div role="alert" data-library-error className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
      <p className="text-heading font-medium text-fg">{props.title}</p>
      <p className="max-w-sm text-body text-muted">{props.hint}</p>
      <Button variant="outline" size="sm" onClick={props.onRetry}>
        {props.retryLabel}
      </Button>
    </div>
  )
}

/** 首用空态：标题 + 说明 + 可选主操作（新建按钮由页面注入）。 */
export function LibraryEmptyState(props: { title: string; hint: string; action?: ReactNode }) {
  return (
    <div data-library-empty className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
      <Frame className="size-10 text-faint" aria-hidden />
      <div className="flex flex-col gap-1">
        <p className="text-heading font-medium text-fg">{props.title}</p>
        <p className="max-w-sm text-body text-muted">{props.hint}</p>
      </div>
      {props.action}
    </div>
  )
}

/** 筛选无结果态：标题带关键词 + 清除筛选动作。 */
export function LibraryNoResultsState(props: {
  title: string
  hint: string
  clearLabel: string
  onClear: () => void
}) {
  return (
    <div data-library-no-results className="flex h-full flex-col items-center justify-center gap-2 p-8 text-center">
      <p className="text-heading font-medium text-fg">{props.title}</p>
      <p className="max-w-sm text-body text-muted">{props.hint}</p>
      <Button variant="outline" size="sm" onClick={props.onClear}>
        {props.clearLabel}
      </Button>
    </div>
  )
}
