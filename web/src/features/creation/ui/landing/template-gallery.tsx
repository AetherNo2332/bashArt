import { Clapperboard, FileText, Heart, Image as ImageIcon, Search, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { ConfirmDialog } from '@/shared/ui/dialog'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Tag } from '@/shared/ui/tag'
import { TextureButton } from '@/shared/ui/texture-button'
import type { CreationPorts } from '../../model/ports'
import { filterTemplates, type GalleryCategoryFilter } from '../../model/catalog'
import type { TemplateItem } from '../../model/types'
import { useTemplateGallery } from '../../hooks/use-template-gallery'

const CATEGORY_FILTERS: {
  value: GalleryCategoryFilter
  labelKey:
    | 'creation.gallery.category.all'
    | 'creation.gallery.category.video'
    | 'creation.gallery.category.image'
    | 'creation.gallery.category.film'
    | 'creation.gallery.category.text'
  icon?: typeof Clapperboard
}[] = [
  { value: 'all', labelKey: 'creation.gallery.category.all' },
  { value: 'video', labelKey: 'creation.gallery.category.video', icon: Clapperboard },
  { value: 'image', labelKey: 'creation.gallery.category.image', icon: ImageIcon },
  { value: 'film', labelKey: 'creation.gallery.category.film', icon: Sparkles },
  { value: 'text', labelKey: 'creation.gallery.category.text', icon: FileText },
]

/**
 * 模板画廊（原灵感大厅并入）：对齐 legacy V0 模板区布局（左标题 + 右侧 TextureButton 筛选胶囊）。
 * 目录数据经端口读取；本地只叠加收藏态，不落本地持久化（G4）。
 */
export function TemplateGallery({
  ports,
  onUseTemplate,
}: {
  ports: CreationPorts
  onUseTemplate: (prompt: string) => void
}) {
  const t = useT()
  const { items } = useTemplateGallery(ports)
  const [category, setCategory] = useState<GalleryCategoryFilter>('all')
  const [keyword, setKeyword] = useState('')
  const [favorites, setFavorites] = useState<ReadonlySet<string>>(new Set())
  const [detail, setDetail] = useState<TemplateItem | null>(null)

  const filtered = filterTemplates(items, category, keyword)

  const toggleFavorite = (id: string) => {
    setFavorites((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  return (
    <section className="mx-auto mt-14 flex w-full max-w-[1264px] flex-col gap-5 px-6 pb-16 sm:mt-20">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h2 className="text-heading font-semibold tracking-tight text-fg sm:text-title">
          {t('creation.gallery.title')}
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          {CATEGORY_FILTERS.map((filter) => {
            const Icon = filter.icon
            const active = category === filter.value
            return (
              <TextureButton
                key={filter.value}
                variant="secondary"
                size="sm"
                aria-pressed={active}
                className={active ? 'h-8 w-auto text-fg' : 'h-8 w-auto text-muted hover:text-fg'}
                innerClassName="gap-1.5 px-3 text-caption font-normal"
                onClick={() => setCategory(active && filter.value !== 'all' ? 'all' : filter.value)}
              >
                {Icon ? <Icon aria-hidden className="size-3.5 text-faint" /> : null}
                <span>{t(filter.labelKey)}</span>
              </TextureButton>
            )
          })}
          <div className="relative w-full sm:w-48">
            <Search
              aria-hidden
              className="pointer-events-none absolute left-2.5 top-1/2 z-10 size-3.5 -translate-y-1/2 text-faint"
            />
            <Input
              className="h-8 pl-8! text-caption"
              surface="bare"
              value={keyword}
              onChange={(event) => setKeyword(event.target.value)}
              placeholder={t('creation.gallery.searchPlaceholder')}
              aria-label={t('creation.gallery.searchPlaceholder')}
            />
          </div>
        </div>
      </div>

      {filtered.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-2xl border border-dashed border-line-subtle bg-sunken/60 px-6 py-12 text-center">
          <p className="text-ui text-muted">{t('creation.gallery.empty')}</p>
          <p className="max-w-md text-caption leading-[var(--lh-body)] text-faint">
            {t('creation.gallery.emptyHint')}
          </p>
        </div>
      ) : (
        <div className="grid gap-x-6 gap-y-8 sm:grid-cols-2 lg:grid-cols-3">
          {filtered.map((template) => (
            <article
              key={template.id}
              role="button"
              tabIndex={0}
              className="flex cursor-pointer flex-col gap-2 rounded-2xl border border-line bg-surface p-3.5 transition-colors duration-[180ms] ease-out-soft hover:border-line-strong hover:bg-surface-hover"
              onClick={() => setDetail(template)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') setDetail(template)
              }}
            >
              <div className="flex items-start justify-between gap-2">
                <h3 className="min-w-0 truncate text-body font-semibold text-fg">{template.title}</h3>
                <button
                  type="button"
                  aria-label={t('creation.gallery.favorite')}
                  className="inline-flex shrink-0 items-center justify-center rounded-xs text-muted transition-colors duration-[var(--motion-dur-fast)] hover:text-fg"
                  onClick={(event) => {
                    event.stopPropagation()
                    toggleFavorite(template.id)
                  }}
                >
                  <Heart className={favorites.has(template.id) ? 'text-danger' : ''} />
                </button>
              </div>
              <p className="text-caption leading-[var(--lh-body)] text-muted">{template.summary}</p>
              <div className="flex flex-wrap gap-1">
                {template.tags.map((tag) => (
                  <Tag key={tag}>{tag}</Tag>
                ))}
              </div>
              <div className="mt-1 flex items-center justify-between gap-2">
                <span className="text-caption text-muted">{template.author}</span>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!ports.available}
                  onClick={(event) => {
                    event.stopPropagation()
                    onUseTemplate(template.prompt)
                  }}
                >
                  {t('creation.gallery.use')}
                </Button>
              </div>
            </article>
          ))}
        </div>
      )}

      <ConfirmDialog
        open={detail !== null}
        title={detail?.title ?? ''}
        description={detail?.summary}
        confirmLabel={t('creation.gallery.use')}
        cancelLabel={t('creation.gallery.detail')}
        onConfirm={() => {
          if (detail) onUseTemplate(detail.prompt)
          setDetail(null)
        }}
        onCancel={() => setDetail(null)}
      >
        {detail ? (
          <div className="flex flex-col gap-2 px-4 pb-2">
            <div className="flex flex-wrap gap-1">
              {detail.tags.map((tag) => (
                <Tag key={tag}>{tag}</Tag>
              ))}
            </div>
            <p className="text-caption text-muted">
              {t('creation.gallery.author')}: {detail.author}
            </p>
          </div>
        ) : null}
      </ConfirmDialog>
    </section>
  )
}
