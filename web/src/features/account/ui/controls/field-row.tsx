import type { ReactNode } from 'react'

/**
 * 表单行：标签 + 控件 + 提示文案。控件由调用方传入，本组件不绑定具体控件类型。
 */
export function FieldRow(props: {
  label: string
  hint?: string
  htmlFor?: string
  children: ReactNode
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={props.htmlFor} className="text-ui text-fg">
        {props.label}
      </label>
      {props.children}
      {props.hint ? <p className="text-caption text-muted">{props.hint}</p> : null}
    </div>
  )
}
