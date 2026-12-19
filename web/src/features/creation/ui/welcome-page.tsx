import { ArrowLeft, ArrowRight } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Segmented } from '@/shared/ui/segmented'
import { useWelcomeLook, type WelcomeLook } from '../hooks/use-welcome-look'

const LOOK_OPTIONS: { value: WelcomeLook; labelKey: 'creation.welcome.look.default' | 'creation.welcome.look.vivid' | 'creation.welcome.look.mono' }[] = [
  { value: 'default', labelKey: 'creation.welcome.look.default' },
  { value: 'vivid', labelKey: 'creation.welcome.look.vivid' },
  { value: 'mono', labelKey: 'creation.welcome.look.mono' },
]

const LOOK_PREVIEW: Record<WelcomeLook, string> = {
  default: 'bg-surface border-line',
  vivid: 'bg-accent-soft border-line',
  mono: 'bg-sunken border-line',
}

/**
 * 公开欢迎页（`/welcome`）：工作区外壳之外的独立整页。
 * 滚动叙事 + 外观预览切换（仅本地预览态，不建第二套主题）+ 作品 / 贡献者占位。
 * 页面不依赖 AppShell；门禁合同（B-06）接入后由路由侧裁决可达性。
 */
export function WelcomePage() {
  const t = useT()
  const { look, setLook } = useWelcomeLook()

  return (
    <div className="min-h-dvh bg-app text-fg">
      <header className="mx-auto flex w-full max-w-5xl items-center justify-between px-4 py-4">
        <a
          href="/"
          className="inline-flex items-center gap-1.5 text-ui text-muted transition-colors duration-[var(--motion-dur-fast)] hover:text-fg"
        >
          <ArrowLeft />
          {t('creation.welcome.backToCreate')}
        </a>
        <Segmented
          value={look}
          onValueChange={setLook}
          options={LOOK_OPTIONS.map((option) => ({ value: option.value, label: t(option.labelKey) }))}
          aria-label={t('creation.welcome.lookLabel')}
        />
      </header>

      <main className="mx-auto flex w-full max-w-5xl flex-col gap-12 px-4 pb-16">
        <section className="flex flex-col items-center gap-4 pt-16 pb-8 text-center">
          <h1 className="text-display text-fg">{t('creation.welcome.heroTitle')}</h1>
          <p className="max-w-2xl text-ui leading-[var(--lh-body)] text-muted">
            {t('creation.welcome.heroSubtitle')}
          </p>
          <a
            href="/create"
            className="inline-flex h-control-lg items-center gap-1.5 rounded-md bg-accent px-4 text-body font-medium text-accent-fg shadow-button-primary transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:bg-accent-hover active:bg-accent-active active:shadow-button-primary-active"
          >
            {t('creation.welcome.ctaStart')}
            <ArrowRight />
          </a>
        </section>

        <section className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
            <p className="text-ui font-medium text-fg">{t('creation.welcome.narrativeOne')}</p>
          </div>
          <div className="flex flex-col gap-2 rounded-lg border border-line bg-surface p-4">
            <p className="text-ui font-medium text-fg">{t('creation.welcome.narrativeTwo')}</p>
          </div>
        </section>

        <section className={`flex flex-col gap-3 rounded-2xl border p-6 ${LOOK_PREVIEW[look]}`}>
          <span className="text-label uppercase tracking-[var(--ls-caps)] text-muted">
            {t('creation.welcome.lookLabel')}
          </span>
          <p className="text-title text-fg">{t('creation.welcome.heroTitle')}</p>
          <p className="max-w-xl text-ui text-muted">{t('creation.welcome.heroSubtitle')}</p>
        </section>

        <section className="flex flex-col gap-3">
          <h2 className="text-heading text-fg">{t('creation.welcome.showcaseTitle')}</h2>
          <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center">
            <p className="text-caption leading-[var(--lh-body)] text-muted">
              {t('creation.welcome.showcaseEmpty')}
            </p>
          </div>
        </section>

        <section className="flex flex-col gap-3">
          <h2 className="text-heading text-fg">{t('creation.welcome.contributorsTitle')}</h2>
          <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-line-subtle bg-sunken px-4 py-8 text-center">
            <p className="text-caption leading-[var(--lh-body)] text-muted">
              {t('creation.welcome.contributorsEmpty')}
            </p>
          </div>
        </section>
      </main>

      <footer className="border-t border-line-subtle px-4 py-6 text-center text-caption text-muted">
        {t('creation.footer.tagline')}
      </footer>
    </div>
  )
}
