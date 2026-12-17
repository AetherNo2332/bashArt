/**
 * 空态：列表 / 记录无数据时的统一占位外观。
 * 区分“暂无数据”与“无匹配筛选”两种引导。
 */
export function EmptyState(props: { title: string; description?: string }) {
  return (
    <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center">
      <p className="text-ui text-muted">{props.title}</p>
      {props.description ? (
        <p className="max-w-md text-caption leading-[var(--lh-body)] text-faint">
          {props.description}
        </p>
      ) : null}
    </div>
  )
}
