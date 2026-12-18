interface StudioEmptyProps {
  title: string
  hint?: string
}

/** 制作台视图空态占位：设置 / 全局配置等待后端接入的面板统一外观。 */
export function StudioEmpty({ title, hint }: StudioEmptyProps) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2 px-4 py-10 text-center">
      <p className="text-body text-muted">{title}</p>
      {hint ? <p className="max-w-md text-caption leading-[var(--lh-body)] text-muted">{hint}</p> : null}
    </div>
  )
}
