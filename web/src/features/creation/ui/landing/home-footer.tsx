import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'

/**
 * 着陆页底部：版权文案 + 购买链接（站点外观投影）+ 文档 / 仓库 / 政策占位链接。
 * 外观未配置时回退默认定位文案；未接入的占位链接保持 disabled，不做导航跳转。
 */
export function HomeFooter({
  copyright,
  purchaseLink,
}: {
  copyright?: string
  purchaseLink?: string
}) {
  const t = useT()
  const copy = copyright?.trim() || t('creation.footer.tagline')
  return (
    <footer className="mx-auto flex w-full max-w-[1264px] flex-col items-center gap-3 border-t border-line-subtle px-6 py-8">
      <p className="text-caption text-muted">{copy}</p>
      <div className="flex items-center gap-2">
        {purchaseLink ? (
          <a
            href={purchaseLink}
            rel="noopener noreferrer"
            className="inline-flex h-[30px] shrink-0 select-none items-center gap-1.5 rounded-md px-2 text-caption font-medium text-button-ghost-fg transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-button-ghost-hover-bg hover:text-button-ghost-hover-fg"
          >
            {t('creation.footer.purchase')}
          </a>
        ) : null}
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
