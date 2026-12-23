import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import type { AdminConfig } from '../model/types'
import { Notice } from '@/shared/ui/notice'

/**
 * 配置对象页外壳：标题 + 描述 + 操作位 + 真实缺口说明 + 内容槽位。
 * 标题 / 描述 / 缺口文案全部走 i18n，渲染期求值。
 * 只有声明了真实 `gap` 的配置对象才展示缺口 Notice；已接通能力不显示误导性占位提示。
 */
export function PageFrame(props: {
  config: AdminConfig
  actions?: ReactNode
  children: ReactNode
}) {
  const t = useT()
  const { gap, gapLabelKey } = props.config
  const noticeTone = gap === 'capability' ? 'info' : 'warning'

  return (
    <div className="flex flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-title font-semibold tracking-[-0.02em] text-fg">
            {t(props.config.titleKey as MessageKey)}
          </h1>
          <p className="mt-1.5 max-w-3xl text-ui leading-[var(--lh-body)] text-muted">
            {t(props.config.descriptionKey as MessageKey)}
          </p>
        </div>
        {props.actions ? (
          <div className="flex shrink-0 items-center gap-2">{props.actions}</div>
        ) : null}
      </header>
      {gap !== undefined && gapLabelKey !== undefined ? (
        <Notice tone={noticeTone}>{t(gapLabelKey as MessageKey)}</Notice>
      ) : null}
      {props.children}
    </div>
  )
}
