import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import type { WorkbenchQuote } from '../model/types'

interface ComposerFooterProps {
  quote: WorkbenchQuote
  canSubmit: boolean
  unavailable: boolean
  onSubmit: () => void
}

/** 提交区：积分预估 + 提交按钮；报价未知或链路未接入时禁用并展示缺口文案。 */
export function ComposerFooter({ quote, canSubmit, unavailable, onSubmit }: ComposerFooterProps) {
  const t = useT()

  return (
    <footer className="flex flex-col gap-2 border-t border-line bg-surface px-4 pb-4 pt-3">
      <div className="flex items-center justify-between">
        <span className="text-ui font-semibold text-fg">
          {quote.known && quote.credits !== null
            ? t('workbench.footer.quoteEstimate', { credits: quote.credits })
            : t('workbench.footer.quoteUnavailable')}
        </span>
        <Button
          variant="default"
          size="lg"
          className="min-w-[148px]"
          disabled={!canSubmit || unavailable}
          onClick={onSubmit}
        >
          {t('workbench.footer.submit')}
        </Button>
      </div>
      {unavailable ? (
        <span className="text-caption text-faint">{t('workbench.footer.submitGap')}</span>
      ) : null}
    </footer>
  )
}
