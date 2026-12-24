import {
  ArrowLeft,
  Check,
  ExternalLink,
  Gift,
  RefreshCw,
  Search,
  SlidersHorizontal,
  TriangleAlert,
} from 'lucide-react'
import { useState } from 'react'
import type { MessageKey } from '@/i18n'
import { useLocale, useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { Input } from '@/shared/ui/input'
import { Notice } from '@/shared/ui/notice'
import { Tag } from '@/shared/ui/tag'
import type { ProviderCatalogController } from '../hooks/use-provider-catalog'
import { useProviderCatalog } from '../hooks/use-provider-catalog'
import {
  catalogTagTone,
  PROVIDER_CATALOG_CAPABILITY_KEYS,
  PROVIDER_CATALOG_FAILURE_KEYS,
  PROVIDER_CATALOG_SOURCE_KEYS,
  PROVIDER_CATALOG_STEPS,
  type WizardStep,
} from '../model/provider-catalog-labels'
import {
  formatCatalogDate,
  formatCredits,
  hostOf,
  keyPatternMatches,
  parseMarkupInput,
  promotionExpiryDays,
  tierPriceLines,
  tierSpecLabel,
  validMarkup,
} from '../model/provider-catalog-pricing'
import type { AdminPorts } from '../model/ports'
import type {
  AdminProviderCatalogFailure,
  AdminProviderCatalogProvider,
} from '../model/types'

/**
 * 服务商目录向导（providercatalog 能力包管理面）。
 *
 * 三步交互：pick（目录浏览 / 刷新 / 关键字与标签过滤）→ connect（Key 输入 / 校验或跳过）
 * → pricing（模型多选 / 默认 30% 加价与逐模型覆盖 / 积分换算 / 一键安装）。
 * 视图只消费 hook 状态与端口回执，不直接取数、不重写定价与错误规则；
 * 标签、价格档与规格一律由后端目录声明派生。
 */

function FailureNotice(props: { failure: AdminProviderCatalogFailure; tone?: 'danger' | 'warning' }) {
  const t = useT()
  const text = [t(PROVIDER_CATALOG_FAILURE_KEYS[props.failure.kind]), props.failure.message]
    .filter(Boolean)
    .join(': ')
  return (
    <Notice tone={props.tone ?? 'danger'}>
      <span className="inline-flex items-center gap-1.5">
        <TriangleAlert className="size-4 shrink-0" />
        <span>{text}</span>
      </span>
    </Notice>
  )
}

function ProviderLogo(props: { name: string; logo: string }) {
  const [failed, setFailed] = useState(false)
  if (!props.logo || failed) {
    return (
      <span
        aria-hidden="true"
        className="flex size-10 shrink-0 items-center justify-center rounded-md border border-line bg-raised text-body font-semibold text-fg"
      >
        {props.name.slice(0, 1).toUpperCase()}
      </span>
    )
  }
  return (
    <span aria-hidden="true" className="flex size-10 shrink-0 items-center justify-center rounded-md border border-line bg-raised">
      <img
        src={props.logo}
        alt=""
        loading="lazy"
        referrerPolicy="no-referrer"
        className="size-8 rounded-xs object-contain"
        onError={() => setFailed(true)}
      />
    </span>
  )
}

function windowText(provider: AdminProviderCatalogProvider, t: ReturnType<typeof useT>): string {
  if (provider.permanent) return t('admin.providerCatalog.window.permanent')
  return t('admin.providerCatalog.window.range', {
    startsAt: formatCatalogDate(provider.startsAt),
    endsAt: formatCatalogDate(provider.endsAt),
  })
}

function expiryText(provider: AdminProviderCatalogProvider, t: ReturnType<typeof useT>): string {
  if (provider.permanent) return t('admin.providerCatalog.expiry.continuous')
  const date = formatCatalogDate(provider.endsAt)
  const days = promotionExpiryDays(provider.endsAt)
  return days > 0
    ? t('admin.providerCatalog.expiry.ends', { date, days: String(days) })
    : t('admin.providerCatalog.expiry.expired', { date })
}

function WizardHeader(props: {
  step: WizardStep
  busy: boolean
  onBack: () => void
}) {
  const t = useT()
  const stepIndex = PROVIDER_CATALOG_STEPS.findIndex((item) => item.step === props.step)
  return (
    <header className="flex flex-col gap-3 border-b border-line pb-3">
      <div className="flex items-center gap-2">
        {props.step !== 'pick' ? (
          <Button
            variant="ghost"
            size="sm"
            disabled={props.busy}
            aria-label={t('admin.providerCatalog.back')}
            onClick={props.onBack}
          >
            <ArrowLeft className="size-4" />
            {t('admin.providerCatalog.back')}
          </Button>
        ) : null}
        <h2 className="text-title font-semibold text-fg">
          {t('admin.config.provider-catalog.title')}
        </h2>
      </div>
      <ol className="flex flex-wrap items-center gap-2" aria-label={t('admin.config.provider-catalog.title')}>
        {PROVIDER_CATALOG_STEPS.map((item, index) => (
          <li
            key={item.step}
            data-state={index < stepIndex ? 'done' : index === stepIndex ? 'current' : 'todo'}
            aria-current={index === stepIndex ? 'step' : undefined}
            className="inline-flex items-center gap-1.5 rounded-md border border-line bg-surface px-2 py-1 text-caption text-fg"
          >
            <span className="inline-flex size-4 items-center justify-center rounded-full border border-line text-caption">
              {index < stepIndex ? <Check className="size-3" /> : index + 1}
            </span>
            {t(item.labelKey)}
          </li>
        ))}
      </ol>
    </header>
  )
}

function PickStep(props: {
  ctrl: ProviderCatalogController
  onCustom: () => void
}) {
  const t = useT()
  const { ctrl } = props
  const catalog = ctrl.catalog
  const sourceKey = catalog === null ? null : PROVIDER_CATALOG_SOURCE_KEYS[catalog.source]

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-64 flex-1">
          <Input
            type="search"
            value={ctrl.keyword}
            aria-label={t('admin.providerCatalog.searchLabel')}
            placeholder={t('admin.providerCatalog.searchPlaceholder')}
            onChange={(event) => ctrl.setKeyword(event.target.value)}
          />
        </div>
        <span title={catalog?.fetchedAt ? t('admin.providerCatalog.updatedAt', { date: catalog.fetchedAt }) : undefined}>
          <span className="text-caption text-muted">
            {sourceKey === null ? '' : t(sourceKey)}
            {catalog?.updatedAt ? ` · ${catalog.updatedAt.slice(5, 10)}` : ''}
          </span>
          <Button
            variant="ghost"
            size="sm"
            disabled={ctrl.loading}
            aria-label={t('admin.providerCatalog.refresh')}
            onClick={() => void ctrl.load(true)}
          >
            <RefreshCw className="size-4" />
            {t('admin.providerCatalog.refresh')}
          </Button>
        </span>
      </div>

      {ctrl.usedTags.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t('admin.providerCatalog.filterTags')}>
          <button
            type="button"
            aria-pressed={ctrl.tagFilter === ''}
            onClick={() => ctrl.setTagFilter('')}
            className="rounded-md border border-line bg-surface px-2 py-1 text-caption text-fg"
          >
            {t('admin.providerCatalog.allTags', { count: String(catalog?.providers.length ?? 0) })}
          </button>
          {ctrl.usedTags.map((tag) => (
            <button
              key={tag.id}
              type="button"
              aria-pressed={ctrl.tagFilter === tag.id}
              onClick={() => ctrl.setTagFilter(ctrl.tagFilter === tag.id ? '' : tag.id)}
              className="rounded-md border border-line bg-surface px-2 py-1 text-caption text-fg"
            >
              {tag.label}
            </button>
          ))}
        </div>
      ) : null}

      {ctrl.loadFailure ? <FailureNotice failure={ctrl.loadFailure} /> : null}
      {catalog?.source === 'unavailable' ? (
        <Notice tone="warning">
          {catalog.notice || t('admin.providerCatalog.noticeUnavailable')}
        </Notice>
      ) : null}
      {catalog?.source === 'disabled' ? (
        <Notice tone="warning">
          {catalog.notice || t('admin.providerCatalog.noticeDisabled')}
        </Notice>
      ) : null}
      {catalog?.notice && catalog.source !== 'unavailable' && catalog.source !== 'disabled' ? (
        <Notice tone="info">{catalog.notice}</Notice>
      ) : null}
      {ctrl.loading && catalog === null ? (
        <p className="text-caption text-muted" role="status">
          {t('admin.providerCatalog.loading')}
        </p>
      ) : null}
      {catalog !== null && catalog.providers.length === 0 && ctrl.loadFailure === null ? (
        <EmptyState variant="muted" title={t('admin.providerCatalog.empty')} />
      ) : null}
      {catalog !== null && catalog.providers.length > 0 && ctrl.visibleProviders.length === 0 ? (
        <Notice tone="info">{t('admin.providerCatalog.noMatch')}</Notice>
      ) : null}

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
        <button
          type="button"
          onClick={props.onCustom}
          className="flex items-start gap-3 rounded-md border border-line bg-surface p-3 text-left hover:bg-raised"
        >
          <span className="flex size-10 shrink-0 items-center justify-center rounded-md border border-line bg-raised">
            <SlidersHorizontal className="size-5 text-muted" />
          </span>
          <span className="flex min-w-0 flex-col gap-1">
            <span className="text-body font-semibold text-fg">{t('admin.providerCatalog.custom.title')}</span>
            <span className="text-caption text-muted">{t('admin.providerCatalog.custom.summary')}</span>
          </span>
        </button>

        {ctrl.visibleProviders.map((provider) => (
          <button
            key={provider.id}
            type="button"
            onClick={() => ctrl.choose(provider)}
            className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3 text-left hover:bg-raised"
          >
            <span className="flex items-center gap-3">
              <ProviderLogo name={provider.name} logo={provider.logo} />
              <span className="flex min-w-0 flex-col gap-0.5">
                <span className="truncate text-body font-semibold text-fg">{provider.name}</span>
                <span className="truncate text-caption text-muted">
                  {provider.summary || hostOf(provider.baseUrl)}
                </span>
              </span>
            </span>
            {provider.tags.length > 0 ? (
              <span className="flex flex-wrap gap-1">
                {provider.tags.map((tagId) => {
                  const tag = ctrl.tagLookup.get(tagId)
                  return (
                    <Tag key={tagId} tone={catalogTagTone(tag?.tone ?? 'default')}>
                      {tag?.label ?? tagId}
                    </Tag>
                  )
                })}
              </span>
            ) : null}
            <span className="flex flex-wrap items-center gap-2 text-caption text-muted">
              <span>{t('admin.providerCatalog.card.modelCount', { count: String(provider.models.length) })}</span>
              {provider.installedCount > 0 ? (
                <span className="inline-flex items-center gap-1 text-success">
                  <Check className="size-3" />
                  {t('admin.providerCatalog.card.installed', { count: String(provider.installedCount) })}
                </span>
              ) : null}
            </span>
            <span className="truncate text-caption text-muted" title={provider.models.map((model) => model.providerModelKey).join(', ')}>
              {t('admin.providerCatalog.card.recommended', {
                models: provider.models
                  .map((model) =>
                    model.displayName === model.providerModelKey
                      ? model.displayName
                      : `${model.displayName} / ${model.providerModelKey}`,
                  )
                  .join(', '),
              })}
            </span>
            {provider.keyGuide.promo ? (
              <span className="inline-flex items-center gap-1 text-caption text-muted">
                <Gift className="size-3 shrink-0" />
                {t('admin.providerCatalog.card.promo', { promo: provider.keyGuide.promo })}
              </span>
            ) : null}
            <span className="flex flex-col gap-0.5 text-caption text-muted">
              <span>{windowText(provider, t)}</span>
              <span>{expiryText(provider, t)}</span>
            </span>
          </button>
        ))}
      </div>
    </div>
  )
}

function ConnectStep(props: { ctrl: ProviderCatalogController }) {
  const t = useT()
  const { ctrl } = props
  const provider = ctrl.provider
  if (provider === null) return null
  const guide = provider.keyGuide
  const keyHint = keyPatternMatches(guide.keyPattern, ctrl.apiKey)

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <section aria-label={t('admin.providerCatalog.connect.title', { name: provider.name })} className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <div className="flex items-center gap-3">
          <ProviderLogo name={provider.name} logo={provider.logo} />
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-body font-semibold text-fg">{provider.name}</span>
            <span className="text-caption text-muted">{windowText(provider, t)}</span>
          </div>
        </div>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.providerCatalog.connect.channelName')}</span>
          <Input
            value={ctrl.channelName}
            maxLength={80}
            placeholder={t('admin.providerCatalog.connect.channelNamePlaceholder')}
            onChange={(event) => ctrl.setChannelName(event.target.value)}
          />
        </label>

        <label className="flex flex-col gap-1.5">
          <span className="text-caption text-muted">{t('admin.providerCatalog.connect.apiKey')}</span>
          <Input
            type="password"
            autoComplete="new-password"
            value={ctrl.apiKey}
            placeholder={t('admin.providerCatalog.connect.apiKeyPlaceholder')}
            onChange={(event) => {
              ctrl.setApiKey(event.target.value)
            }}
            onKeyDown={(event) => {
              if (event.key === 'Enter') void ctrl.verify(false)
            }}
          />
          {keyHint === true ? (
            <em className="text-caption text-success not-italic">{t('admin.providerCatalog.connect.keyFormatOk')}</em>
          ) : null}
          {keyHint === false ? (
            <em className="text-caption text-warning not-italic">{t('admin.providerCatalog.connect.keyFormatWarning')}</em>
          ) : null}
        </label>

        <div className="flex flex-col gap-1">
          <span className="text-caption text-muted">{t('admin.providerCatalog.connect.baseUrl')}</span>
          <code className="break-all rounded-md border border-line bg-raised px-2 py-1 text-caption text-fg">
            {provider.baseUrl}
          </code>
        </div>

        {ctrl.verifyFailure ? <FailureNotice failure={ctrl.verifyFailure} /> : null}

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="default"
            size="sm"
            disabled={ctrl.verifying || !ctrl.apiKey.trim() || !ctrl.channelName.trim()}
            onClick={() => void ctrl.verify(false)}
          >
            {ctrl.verifying
              ? t('admin.providerCatalog.connect.verifying')
              : t('admin.providerCatalog.connect.verify')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={ctrl.verifying || !ctrl.apiKey.trim() || !ctrl.channelName.trim()}
            onClick={() => void ctrl.verify(true)}
          >
            {t('admin.providerCatalog.connect.skipVerify')}
          </Button>
        </div>
        <p className="text-caption text-muted">{t('admin.providerCatalog.connect.skipVerifyHint')}</p>
      </section>

      <aside aria-label={t('admin.providerCatalog.connect.guide.title')} className="flex flex-col gap-3 rounded-md border border-line bg-surface p-4">
        <h3 className="text-body font-semibold text-fg">{t('admin.providerCatalog.connect.guide.title')}</h3>
        {guide.steps.length > 0 ? (
          <ol className="flex flex-col gap-2">
            {guide.steps.map((stepText, index) => (
              <li key={index} className="flex items-start gap-2 text-caption text-fg">
                <span className="inline-flex size-5 shrink-0 items-center justify-center rounded-full border border-line text-caption text-muted">
                  {index + 1}
                </span>
                <span>{stepText}</span>
              </li>
            ))}
          </ol>
        ) : (
          <p className="text-caption text-muted">{t('admin.providerCatalog.connect.guide.empty')}</p>
        )}
        {guide.promo ? (
          <p className="inline-flex items-center gap-1.5 text-caption text-muted">
            <Gift className="size-4 shrink-0" />
            {t('admin.providerCatalog.connect.guide.promo', { promo: guide.promo })}
          </p>
        ) : null}
        {guide.url || provider.website ? (
          <a
            href={guide.url || provider.website}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 text-caption text-info hover:underline"
          >
            <ExternalLink className="size-4" />
            {t('admin.providerCatalog.connect.guide.open', { name: provider.name })}
          </a>
        ) : null}
      </aside>
    </div>
  )
}

function PricingStep(props: {
  ctrl: ProviderCatalogController
  onNavigate?: (to: string) => void
}) {
  const t = useT()
  const { locale } = useLocale()
  const { ctrl } = props
  const provider = ctrl.provider
  if (provider === null) return null

  const missing = new Set(ctrl.verifyResult?.missingModels ?? [])
  const markupValid = validMarkup(ctrl.markup)
  const markupText = ctrl.markup === null || Number.isNaN(ctrl.markup) ? '' : String(ctrl.markup)

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3">
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2">
            <span className="text-caption text-muted">{t('admin.providerCatalog.pricing.markup')}</span>
            <Input
              type="number"
              min={0}
              max={1000}
              step={0.01}
              className="w-28"
              aria-label={t('admin.providerCatalog.pricing.markup')}
              value={markupText}
              onChange={(event) => ctrl.setMarkup(parseMarkupInput(event.target.value))}
            />
            <span className="text-caption text-muted">%</span>
          </label>
          <span className="text-caption text-muted">{t('admin.providerCatalog.pricing.formula')}</span>
          {ctrl.verifyResult ? (
            <Tag tone="success">
              <Check className="size-3" />
              {t('admin.providerCatalog.pricing.verified', {
                available: String(ctrl.verifyResult.availableModels.length),
                total: String(provider.models.length),
              })}
            </Tag>
          ) : (
            <Tag tone="warning">{t('admin.providerCatalog.pricing.unverified')}</Tag>
          )}
        </div>
        {!markupValid ? (
          <p className="text-caption text-danger">{t('admin.providerCatalog.error.invalid_input')}</p>
        ) : null}
        {ctrl.verifyResult ? (
          <div className="flex flex-wrap flex-col gap-1 text-caption text-muted">
            <span>
              {t('admin.providerCatalog.pricing.upstreamCount', {
                count: String(ctrl.verifyResult.upstreamModelCount),
              })}
            </span>
            {ctrl.verifyResult.availableModels.length > 0 ? (
              <span>
                {t('admin.providerCatalog.pricing.availableModels', {
                  models: ctrl.verifyResult.availableModels.join(', '),
                })}
              </span>
            ) : null}
            {ctrl.verifyResult.missingModels.length > 0 ? (
              <span>
                {t('admin.providerCatalog.pricing.missingModels', {
                  models: ctrl.verifyResult.missingModels.join(', '),
                })}
              </span>
            ) : null}
          </div>
        ) : null}
      </div>

      <div className="flex flex-col gap-3">
        {provider.models.map((item) => {
          const isMissing = missing.has(item.modelKey)
          const disabledReason = !item.supported
            ? item.unsupportedReason || t('admin.providerCatalog.pricing.unsupported')
            : isMissing
              ? t('admin.providerCatalog.pricing.missingUpstream')
              : ''
          const override = ctrl.overrides[item.modelKey]
          const effective = validMarkup(override)
            ? override
            : (markupValid ? ctrl.markup : 0) ?? 0
          const checked = ctrl.selected[item.modelKey] === true
          const capabilityKey = PROVIDER_CATALOG_CAPABILITY_KEYS[item.capability]

          return (
            <div
              key={item.modelKey}
              data-checked={checked || undefined}
              data-disabled={disabledReason ? true : undefined}
              className="flex flex-col gap-2 rounded-md border border-line bg-surface p-3"
            >
              <div className="flex flex-wrap items-center gap-2">
                <label className="inline-flex items-center gap-2 text-body font-semibold text-fg">
                  <input
                    type="checkbox"
                    checked={checked}
                    disabled={disabledReason !== '' && !checked}
                    aria-label={item.displayName}
                    onChange={(event) => ctrl.toggleModel(item.modelKey, event.target.checked)}
                  />
                  {item.displayName}
                </label>
                <Tag tone="default">
                  {capabilityKey === undefined ? item.capability : t(capabilityKey)}
                </Tag>
                <code className="text-caption text-muted">{item.providerModelKey}</code>
                <span className="flex-1" />
                {disabledReason ? (
                  <span className="text-caption text-warning">{disabledReason}</span>
                ) : (
                  <label className="flex items-center gap-1.5">
                    <span className="text-caption text-muted">
                      {t('admin.providerCatalog.pricing.override')}
                    </span>
                    <Input
                      type="number"
                      min={0}
                      max={1000}
                      step={0.01}
                      className="w-24"
                      aria-label={`${item.displayName} ${t('admin.providerCatalog.pricing.override')}`}
                      placeholder={t('admin.providerCatalog.pricing.overridePlaceholder')}
                      value={override === null || override === undefined || Number.isNaN(override) ? '' : String(override)}
                      disabled={!checked}
                      onChange={(event) => ctrl.setOverride(item.modelKey, parseMarkupInput(event.target.value))}
                    />
                    <span className="text-caption text-muted">%</span>
                  </label>
                )}
              </div>
              {item.description ? (
                <p className="text-caption text-muted">{item.description}</p>
              ) : null}
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-caption">
                  <thead>
                    <tr className="border-b border-line text-muted">
                      <th scope="col" className="px-2 py-1 text-left">{t('admin.providerCatalog.pricing.col.spec')}</th>
                      <th scope="col" className="px-2 py-1 text-left">{t('admin.providerCatalog.pricing.col.billing')}</th>
                      <th scope="col" className="px-2 py-1 text-right">{t('admin.providerCatalog.pricing.col.cost')}</th>
                      <th scope="col" className="px-2 py-1 text-right">{t('admin.providerCatalog.pricing.col.sale')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {item.priceTiers.flatMap((tier, tierIndex) =>
                      tierPriceLines(item.capability, tier, effective).map((line, lineIndex) => (
                        <tr key={`${tierIndex}-${lineIndex}`} className="border-b border-line last:border-b-0">
                          <td className="px-2 py-1 text-fg">
                            {lineIndex === 0
                              ? tierSpecLabel(tier.selector) || t('admin.providerCatalog.pricing.spec.default')
                              : ''}
                          </td>
                          <td className="px-2 py-1 text-muted">{t(line.labelKey as MessageKey)}</td>
                          <td className="px-2 py-1 text-right text-fg">{formatCredits(line.cost, locale)}</td>
                          <td className="px-2 py-1 text-right font-semibold text-fg">
                            {formatCredits(line.sale, locale)}
                          </td>
                        </tr>
                      )),
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )
        })}
      </div>

      {ctrl.installFailure ? <FailureNotice failure={ctrl.installFailure} /> : null}
      {ctrl.installReceipt ? (
        <Notice tone="info">
          <span className="flex flex-wrap items-center gap-2">
            <span>
              {t(
                ctrl.verifyResult
                  ? 'admin.providerCatalog.pricing.installSuccessEnabled'
                  : 'admin.providerCatalog.pricing.installSuccessDisabled',
                {
                  name: ctrl.installReceipt.channelName,
                  count: String(ctrl.installReceipt.installedModelCount),
                },
              )}
            </span>
            {props.onNavigate ? (
              <Button variant="outline" size="sm" onClick={() => props.onNavigate?.('/admin/channels')}>
                {t('admin.providerCatalog.pricing.viewChannels')}
              </Button>
            ) : null}
          </span>
        </Notice>
      ) : null}

      <footer className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-3">
        <span className="text-caption text-muted">
          {t('admin.providerCatalog.pricing.summary', {
            models: String(ctrl.chosenModels.length),
            tiers: String(ctrl.totalTiers),
          })}
        </span>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" disabled={ctrl.installing} onClick={ctrl.back}>
            {t('admin.providerCatalog.back')}
          </Button>
          <Button
            variant="default"
            size="sm"
            disabled={!ctrl.canInstall || ctrl.installing}
            onClick={() => void ctrl.install()}
          >
            {ctrl.installing
              ? t('admin.providerCatalog.pricing.installing')
              : t('admin.providerCatalog.pricing.install')}
          </Button>
        </div>
      </footer>
    </div>
  )
}

export function ProviderCatalogWizard(props: {
  ports: AdminPorts
  onInstalled?: () => void | Promise<void>
  onNavigate?: (to: string) => void
}) {
  const ctrl = useProviderCatalog(props.ports, props.onInstalled)
  const busy = ctrl.loading || ctrl.verifying || ctrl.installing

  return (
    <div className="flex flex-col gap-4">
      <WizardHeader step={ctrl.step} busy={busy} onBack={ctrl.back} />
      {ctrl.step === 'pick' ? (
        <PickStep ctrl={ctrl} onCustom={() => props.onNavigate?.('/admin/channels')} />
      ) : null}
      {ctrl.step === 'connect' ? <ConnectStep ctrl={ctrl} /> : null}
      {ctrl.step === 'pricing' ? <PricingStep ctrl={ctrl} onNavigate={props.onNavigate} /> : null}
    </div>
  )
}
