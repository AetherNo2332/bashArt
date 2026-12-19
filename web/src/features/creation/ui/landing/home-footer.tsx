import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

/**
 * 着陆页底部：产品一句话定位 + 文档 / 仓库 / 政策占位链接。
 * 链接目标未接入前为 disabled 按钮，不做导航跳转。
 */
export function HomeFooter() {
  const t = useT()
  return (
    <footer className="mx-auto flex w-full max-w-[1264px] flex-col items-center gap-3 border-t border-line-subtle px-6 py-8">
      <p className="text-caption text-muted">{t('creation.footer.tagline')}</p>
      <div className="flex items-center gap-2">
        <Button variant="ghost" size="sm" disabled>
          {t('creation.footer.docs')}
        </Button>
        <Button variant="ghost" size="sm" disabled>
          {t('creation.footer.github')}
        </Button>
        <Button variant="ghost" size="sm" disabled>
          {t('creation.footer.privacy')}
        </Button>
      </div>
    </footer>
  )
}
