/**
 * 空态：列表 / 记录无数据时的统一占位外观。
 * 区分“暂无数据”与“无匹配筛选”两种引导。
 */
export function EmptyState(props: { title: string; description?: string }) {
  return (
    <div className="flex flex-col items-center gap-2 rounded-lg border border-line bg-sunken px-4 py-10 text-center">
      <p className="text-heading font-medium text-fg">{props.title}</p>
      {props.description ? (
        <p className="max-w-md text-body leading-[var(--lh-body)] text-muted">
          {props.description}
        </p>
      ) : null}
    </div>
  )
}
