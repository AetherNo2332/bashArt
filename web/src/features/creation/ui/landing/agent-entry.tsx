import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { HoverBorderGradient } from '@/shared/ui/hover-border-gradient'

/**
 * Agent 建画布入口：依赖会话能力与画布交接（B-01/B-08），未接入前整组 disabled + 缺口说明。
 * 按 2026-12-19 裁定不使用悬浮球，外框采用中性 HoverBorderGradient 质感描边。
 */
export function AgentEntry() {
  const t = useT()
  return (
    <div className="mx-auto mb-12 w-full max-w-[1264px] px-6">
      <HoverBorderGradient containerClassName="border border-line bg-surface" className="rounded-2xl bg-surface p-7">
        <div className="flex flex-col items-center gap-2">
          <Button variant="subtle" size="lg" disabled>
            {t('creation.agentEntry.title')}
          </Button>
          <p className="max-w-md text-center text-ui leading-[var(--lh-body)] text-muted">
            {t('creation.agentEntry.hint')}
          </p>
        </div>
      </HoverBorderGradient>
    </div>
  )
}
