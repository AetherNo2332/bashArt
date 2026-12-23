import { ArrowUpRight } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useT } from '@/i18n/react'

const GITHUB_URL = 'https://github.com/AetherNo2332/bashArt'

const ICP_FILING_URL = 'https://beian.miit.gov.cn/'

/**
 * 着陆页底部：左品牌标识 + 右三列导航（产品 / 创作 / 资源）+ 底部版权 / ICP 行。
 * 品牌名、版权文案、购买链接与 ICP 备案号来自公开外观投影；未配置时回退 i18n 默认。
 * 只链接仓库真实拥有的路由（不放已退役的 shortplay 入口）；未接入的文档/政策保持弱化占位。
 */
export function HomeFooter({
  brandName,
  copyright,
  purchaseLink,
  icpEnabled,
  icpNumber,
}: {
  brandName?: string
  copyright?: string
  purchaseLink?: string
  icpEnabled?: boolean
  icpNumber?: string
}) {
  const t = useT()
  const brand = brandName?.trim() || t('app.brand.name')
  const copy = copyright?.trim() || t('creation.footer.copyright')
  const icp = icpEnabled === true ? icpNumber?.trim() ?? '' : ''

  const linkClass =
    'inline-flex w-fit items-center gap-1 text-caption text-muted transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:text-fg'
  const disabledClass = 'inline-flex w-fit cursor-default items-center text-caption text-faint'

  return (
    <footer className="w-full border-t border-line-subtle bg-app">
      <div className="mx-auto w-full max-w-[1280px] px-6 pb-10 pt-12">
        <div className="flex flex-col gap-10 md:flex-row md:items-start md:justify-between">
          <div className="flex flex-col gap-3">
            <Link to="/" className="studio-navigation-brand w-fit" aria-label={brand}>
              <span className="studio-navigation-logo" aria-hidden="true">
                <span className="studio-navigation-logo-glyph" />
              </span>
              <span data-home-footer-brand>{brand}</span>
            </Link>
            <p className="max-w-xs text-caption text-faint">{t('creation.footer.tagline')}</p>
          </div>

          <div className="grid grid-cols-2 gap-x-16 gap-y-8 sm:grid-cols-3 lg:gap-x-24">
            <div className="flex flex-col gap-3">
              <h2 className="text-caption font-semibold text-fg">{t('creation.footer.group.product')}</h2>
              <Link to="/" className={linkClass}>
                {t('creation.footer.link.home')}
              </Link>
              <Link to="/canvas" className={linkClass}>
                {t('creation.footer.link.canvas')}
              </Link>
              <Link to="/projects" className={linkClass}>
                {t('creation.footer.link.projects')}
              </Link>
              <Link to="/toolbox/image" className={linkClass}>
                {t('creation.footer.link.imageWorkbench')}
              </Link>
              <Link to="/toolbox/video" className={linkClass}>
                {t('creation.footer.link.videoWorkbench')}
              </Link>
            </div>

            <div className="flex flex-col gap-3">
              <h2 className="text-caption font-semibold text-fg">{t('creation.footer.group.create')}</h2>
              <Link to="/skills" className={linkClass}>
                {t('creation.footer.link.skills')}
              </Link>
              <Link to="/plugins" className={linkClass}>
                {t('creation.footer.link.plugins')}
              </Link>
              <Link to="/assets" className={linkClass}>
                {t('creation.footer.link.assets')}
              </Link>
              <Link to="/tasks" className={linkClass}>
                {t('creation.footer.link.tasks')}
              </Link>
            </div>

            <div className="flex flex-col gap-3">
              <h2 className="text-caption font-semibold text-fg">{t('creation.footer.group.resources')}</h2>
              <span className={disabledClass} aria-disabled="true">
                {t('creation.footer.docs')}
              </span>
              <a href={GITHUB_URL} target="_blank" rel="noopener noreferrer" className={linkClass}>
                <span>{t('creation.footer.github')}</span>
                <ArrowUpRight aria-hidden className="size-3.5 text-faint" />
              </a>
              {purchaseLink ? (
                <a href={purchaseLink} target="_blank" rel="noopener noreferrer" className={linkClass}>
                  <span>{t('creation.footer.purchase')}</span>
                  <ArrowUpRight aria-hidden className="size-3.5 text-faint" />
                </a>
              ) : null}
              <span className={disabledClass} aria-disabled="true">
                {t('creation.footer.privacy')}
              </span>
            </div>
          </div>
        </div>

        <div className="mt-12 flex flex-col gap-2 text-caption text-faint sm:flex-row sm:items-center sm:justify-between">
          <span>{copy}</span>
          {icp ? (
            <a
              href={ICP_FILING_URL}
              target="_blank"
              rel="noopener noreferrer"
              className="w-fit transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:text-fg"
              data-home-footer-icp
            >
              {icp}
            </a>
          ) : null}
        </div>
      </div>
    </footer>
  )
}