import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { formatStorageDateTime } from '../../model/format'
import { isStorageZeroTime } from '../../model/storage-grant'
import { useOssSettings } from '../../hooks/use-oss-settings'
import type { AccountPorts } from '../../model/ports'
import type { AccountUserOSSDraft } from '../../model/types'
import { SettingsCard } from './settings-card'

/** 提供方枚举（后端 `UserOSSProvider*`；local 属平台侧，不在用户可选集合）。 */
const PROVIDERS = [
  { value: 'aliyun', labelKey: 'account.oss.provider.aliyun' },
  { value: 'tencent', labelKey: 'account.oss.provider.tencent' },
  { value: 'qiniu', labelKey: 'account.oss.provider.qiniu' },
  { value: 'volcengine', labelKey: 'account.oss.provider.volcengine' },
  { value: 's3', labelKey: 'account.oss.provider.s3' },
] as const

const S3_PRESETS = [
  { value: 'aws', labelKey: 'account.oss.s3Preset.aws' },
  { value: 'r2', labelKey: 'account.oss.s3Preset.r2' },
  { value: 'b2', labelKey: 'account.oss.s3Preset.b2' },
  { value: 'rustfs', labelKey: 'account.oss.s3Preset.rustfs' },
  { value: 'custom', labelKey: 'account.oss.s3Preset.custom' },
] as const

/**
 * 本人自带 OSS 设置卡片（B18d / 后端 B8b）：
 * masked 读投影、追加修订保存、已保存配置连通性自检；凭证留空保留既有密封凭证。
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼线格式。
 */
export function OssConfigCard({ ports }: { ports: AccountPorts }) {
  const t = useT()
  const ctrl = useOssSettings(ports)
  const { status, settings, draft, dirty, saving, probing, probe, notice } = ctrl

  if (status === 'unavailable' || settings === null) {
    return (
      <SettingsCard title={t('account.oss.title')} description={t('account.oss.description')}>
        <Notice radius="lg" tone="info">{t('account.oss.unavailable')}</Notice>
      </SettingsCard>
    )
  }

  const locked = saving || probing
  const patch = <K extends keyof AccountUserOSSDraft>(
    key: K,
    value: AccountUserOSSDraft[K],
  ) => {
    if (key === 'provider') {
      // 切换提供方时清空 S3 专属草稿字段，避免残留旧厂商取值。
      ctrl.patch('s3Preset', '')
      ctrl.patch('pathStyle', false)
    }
    ctrl.patch(key, value)
  }
  const configured = settings.config?.credentialConfigured === true
  const persistedTestedAt =
    settings.config !== null && !isStorageZeroTime(settings.config.testedAt)
      ? settings.config.testedAt
      : ''
  const persistedTestedDigest = settings.config?.testedDigest ?? ''
  const history = settings.history
  // 后台未开放用户自有 S3 兼容存储：禁用 S3 提供方选项并拦截“启用 + S3”保存。
  const s3Closed = settings.allowUserS3 === false
  const s3Blocked = s3Closed && draft.enabled && draft.provider === 's3'

  const providerLabel = (value: string): string => {
    const match = PROVIDERS.find((option) => option.value === value)
    return match ? t(match.labelKey) : value
  }

  return (
    <SettingsCard title={t('account.oss.title')} description={t('account.oss.description')}>
      {s3Closed ? <Notice radius="lg" tone="warning">{t('account.oss.s3ClosedHint')}</Notice> : null}
      <div className="grid gap-4 sm:grid-cols-2">
        <FieldRow label={t('account.oss.provider')} htmlFor="account-oss-provider">
          <Select
            aria-label={t('account.oss.provider')}
            value={draft.provider}
            disabled={locked}
            options={PROVIDERS.map((option) => ({
              value: option.value,
              label: t(option.labelKey),
              disabled: option.value === 's3' && s3Closed,
            }))}
            onValueChange={(next) => patch('provider', next)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.enabled')}>
          <Switch
            checked={draft.enabled}
            disabled={locked}
            onCheckedChange={(next) => patch('enabled', next)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.bucket')} htmlFor="account-oss-bucket">
          <Input
            id="account-oss-bucket"
            value={draft.bucket}
            disabled={locked}
            onChange={(event) => patch('bucket', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.endpoint')} htmlFor="account-oss-endpoint">
          <Input
            id="account-oss-endpoint"
            value={draft.endpoint}
            disabled={locked}
            onChange={(event) => patch('endpoint', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.region')} htmlFor="account-oss-region">
          <Input
            id="account-oss-region"
            value={draft.region}
            disabled={locked}
            onChange={(event) => patch('region', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.pathPrefix')} htmlFor="account-oss-prefix">
          <Input
            id="account-oss-prefix"
            value={draft.pathPrefix}
            disabled={locked}
            onChange={(event) => patch('pathPrefix', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.publicBaseURL')} htmlFor="account-oss-public-url">
          <Input
            id="account-oss-public-url"
            value={draft.publicBaseURL}
            disabled={locked}
            onChange={(event) => patch('publicBaseURL', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.cdnBaseURL')} htmlFor="account-oss-cdn-url">
          <Input
            id="account-oss-cdn-url"
            value={draft.cdnBaseURL}
            disabled={locked}
            onChange={(event) => patch('cdnBaseURL', event.target.value)}
          />
        </FieldRow>
        {draft.provider === 's3' ? (
          <>
            <FieldRow label={t('account.oss.s3Preset')} htmlFor="account-oss-s3-preset">
              <Select
                aria-label={t('account.oss.s3Preset')}
                value={draft.s3Preset}
                disabled={locked}
                options={S3_PRESETS.map((option) => ({
                  value: option.value,
                  label: t(option.labelKey),
                }))}
                onValueChange={(next) => patch('s3Preset', next)}
              />
            </FieldRow>
            <FieldRow label={t('account.oss.pathStyle')}>
              <Switch
                checked={draft.pathStyle}
                disabled={locked}
                onCheckedChange={(next) => patch('pathStyle', next)}
              />
            </FieldRow>
          </>
        ) : null}
        <FieldRow label={t('account.oss.accessKeyID')} htmlFor="account-oss-access-key-id">
          <Input
            id="account-oss-access-key-id"
            autoComplete="off"
            value={draft.accessKeyID}
            disabled={locked}
            onChange={(event) => patch('accessKeyID', event.target.value)}
          />
        </FieldRow>
        <FieldRow
          label={t('account.oss.secretAccessKey')}
          hint={configured ? t('account.oss.credentialConfigured') : undefined}
          htmlFor="account-oss-secret-access-key"
        >
          <Input
            id="account-oss-secret-access-key"
            type="password"
            autoComplete="new-password"
            value={draft.secretAccessKey}
            disabled={locked}
            onChange={(event) => patch('secretAccessKey', event.target.value)}
          />
        </FieldRow>
        <FieldRow label={t('account.oss.sessionToken')} htmlFor="account-oss-session-token">
          <Input
            id="account-oss-session-token"
            type="password"
            autoComplete="new-password"
            value={draft.sessionToken}
            disabled={locked}
            onChange={(event) => patch('sessionToken', event.target.value)}
          />
        </FieldRow>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {configured ? <Tag tone="success">{t('account.oss.credentialConfigured')}</Tag> : null}
        {persistedTestedAt ? (
          <Tag tone="success">
            {t('account.oss.testedAt')}: {formatStorageDateTime(persistedTestedAt)}
          </Tag>
        ) : null}
        {persistedTestedDigest ? (
          <Tag tone="default">{t('account.oss.testedDigest')}: {persistedTestedDigest}</Tag>
        ) : null}
        {probe ? (
          <Tag tone={probe.ok ? 'success' : 'danger'}>
            {probe.ok
              ? t('account.oss.probeSuccessTag')
              : t('account.oss.probeFailedTag')}
          </Tag>
        ) : null}
      </div>

      {history.length > 0 ? (
        <div className="flex flex-col gap-2">
          <span className="text-caption text-muted">{t('account.oss.historyTitle')}</span>
          <ul className="flex flex-col gap-2">
            {history.map((item) => (
              <li
                key={item.version}
                className="flex items-center gap-3 rounded-md border border-line-subtle bg-control-surface px-3 py-2"
              >
                <Tag tone="default">v{item.version}</Tag>
                <span className="min-w-0 flex-1 truncate text-ui text-fg">
                  {providerLabel(item.provider)}
                </span>
                <Tag tone={item.enabled ? 'success' : 'default'}>
                  {item.enabled ? t('account.oss.enabled') : t('account.oss.disabled')}
                </Tag>
                <span className="shrink-0 text-caption text-muted">
                  {formatStorageDateTime(item.createdAt)}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {notice ? (
        <Notice tone={notice.tone as NoticeTone}>
          {t(notice.messageKey, notice.params)}
          {notice.detail ? `: ${notice.detail}` : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('account.oss.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="default"
          size="sm"
          disabled={locked || !dirty || s3Blocked}
          onClick={ctrl.save}
        >
          {t('account.oss.save')}
        </Button>
        <Button variant="outline" size="sm" disabled={locked} onClick={ctrl.test}>
          {t('account.oss.test')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked || !dirty} onClick={ctrl.reset}>
          {t('account.oss.reset')}
        </Button>
      </div>
    </SettingsCard>
  )
}
