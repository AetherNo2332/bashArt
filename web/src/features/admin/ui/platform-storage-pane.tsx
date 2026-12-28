import type { MessageKey } from '@/i18n'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { EmptyState } from '@/shared/ui/empty-state'
import { FieldRow } from '@/shared/ui/field-row'
import { Input } from '@/shared/ui/input'
import { Notice, type NoticeTone } from '@/shared/ui/notice'
import { Select } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'
import { Tag } from '@/shared/ui/tag'
import { usePlatformStorage } from '../hooks/use-platform-storage'
import { formatStorageDate, isZeroTime } from '../model/format'
import type { AdminPorts } from '../model/ports'
import {
  sessionTokenVisible,
  type StorageDraftErrors,
  type StorageFieldError,
} from '../model/storage-validation'
import type { AdminPlatformStorageDraft } from '../model/types'

/** 驱动枚举（对齐后端 `policy.Driver*`）；选项文案经 i18n 渲染期求值。 */
const DRIVERS = [
  { value: 'local', labelKey: 'admin.platformStorage.driver.local' },
  { value: 'aliyun', labelKey: 'admin.platformStorage.driver.aliyun' },
  { value: 'tencent', labelKey: 'admin.platformStorage.driver.tencent' },
  { value: 'qiniu', labelKey: 'admin.platformStorage.driver.qiniu' },
  { value: 'volcengine', labelKey: 'admin.platformStorage.driver.volcengine' },
  { value: 's3', labelKey: 'admin.platformStorage.driver.s3' },
] as const

const CDN_AUTH_MODES = [
  { value: '', labelKey: 'admin.platformStorage.cdnAuthMode.none' },
  { value: 'public', labelKey: 'admin.platformStorage.cdnAuthMode.public' },
  { value: 'qiniu', labelKey: 'admin.platformStorage.cdnAuthMode.qiniu' },
] as const

const S3_PRESETS = [
  { value: 'aws', labelKey: 'admin.platformStorage.s3Preset.aws' },
  { value: 'r2', labelKey: 'admin.platformStorage.s3Preset.r2' },
  { value: 'b2', labelKey: 'admin.platformStorage.s3Preset.b2' },
  { value: 'rustfs', labelKey: 'admin.platformStorage.s3Preset.rustfs' },
  { value: 'custom', labelKey: 'admin.platformStorage.s3Preset.custom' },
] as const

/** 草稿字段错误码 → i18n 词条；文案由渲染层按码取，规则口径归 model 纯函数。 */
const ERROR_KEY: Record<StorageFieldError, MessageKey> = {
  empty: 'admin.platformStorage.error.empty',
  invalid_url: 'admin.platformStorage.error.invalid_url',
  invalid_endpoint: 'admin.platformStorage.error.invalid_endpoint',
  akid_required: 'admin.platformStorage.error.akid_required',
  path_style_locked: 'admin.platformStorage.error.path_style_locked',
}

/**
 * 平台存储配置管理面（B18c / 后端 B9b）：
 * masked 读投影、CAS 保存、草稿自检；凭证留空保留既有密封凭证，不回显 secret。
 * 视图只消费 hook 状态与端口结果，不直接取数 / 拼线格式。
 */
export function PlatformStoragePane(props: { ports: AdminPorts }) {
  const t = useT()
  const ctrl = usePlatformStorage(props.ports)
  const { status, config, draft, dirty, saving, probing, probe, notice, errors } = ctrl

  if (status === 'loading') {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.platformStorage.unavailable')}
        description={t('admin.platformStorage.description')}
      />
    )
  }

  if (status === 'unavailable' || config === null) {
    return (
      <EmptyState
        variant="muted"
        title={t('admin.platformStorage.unavailable')}
        description={t('admin.platformStorage.description')}
      />
    )
  }

  const locked = saving || probing
  const isLocal = draft.driver === 'local'
  const showRemoteLocation = !isLocal
  const showSessionToken = sessionTokenVisible(draft.driver)

  const patch = <K extends keyof AdminPlatformStorageDraft>(
    key: K,
    value: AdminPlatformStorageDraft[K],
  ) => ctrl.patch(key, value)

  const fieldError = (key: keyof StorageDraftErrors): string | null => {
    const code = errors[key]
    return code === undefined ? null : t(ERROR_KEY[code])
  }
  // 字段错误与输入框建立 aria 关联：错误展示时标 aria-invalid 并指向对应错误文本节点。
  const errorAria = (
    key: keyof StorageDraftErrors,
    errorId: string,
  ): { 'aria-invalid'?: true; 'aria-describedby'?: string } =>
    fieldError(key) === null
      ? {}
      : { 'aria-invalid': true, 'aria-describedby': errorId }

  const errorText = (key: keyof StorageDraftErrors, errorId: string) =>
    fieldError(key) ? (
      <p id={errorId} className="text-caption text-danger">
        {fieldError(key)}
      </p>
    ) : null

  const updatedAtLabel =
    config.updatedAt === '' || isZeroTime(config.updatedAt)
      ? t('admin.platformStorage.notSaved')
      : t('admin.platformStorage.updatedAt', { date: formatStorageDate(config.updatedAt) })

  return (
    <div className="flex flex-col gap-4">
      <FieldRow label={t('admin.platformStorage.driver')} htmlFor="ps-driver">
        <Select
          id="ps-driver"
          aria-label={t('admin.platformStorage.driver')}
          value={draft.driver}
          disabled={locked}
          options={DRIVERS.map((option) => ({
            value: option.value,
            label: t(option.labelKey),
          }))}
          onValueChange={(next) => ctrl.changeDriver(next)}
        />
      </FieldRow>

      {showRemoteLocation ? (
        <div className="flex flex-col gap-3">
          <p className="text-label font-semibold uppercase tracking-[var(--ls-caps)] text-muted">
            {t('admin.platformStorage.section.location')}
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <FieldRow label={t('admin.platformStorage.bucket')} htmlFor="ps-bucket">
              <Input
                id="ps-bucket"
                value={draft.bucket}
                disabled={locked}
                aria-label={t('admin.platformStorage.bucket')}
                {...errorAria('bucket', 'ps-bucket-error')}
                onChange={(event) => patch('bucket', event.target.value)}
              />
              {errorText('bucket', 'ps-bucket-error')}
            </FieldRow>
            <FieldRow label={t('admin.platformStorage.endpoint')} htmlFor="ps-endpoint">
              <Input
                id="ps-endpoint"
                value={draft.endpoint}
                disabled={locked}
                aria-label={t('admin.platformStorage.endpoint')}
                {...errorAria('endpoint', 'ps-endpoint-error')}
                onChange={(event) => patch('endpoint', event.target.value)}
              />
              {errorText('endpoint', 'ps-endpoint-error')}
            </FieldRow>
            <FieldRow label={t('admin.platformStorage.region')} htmlFor="ps-region">
              <Input
                id="ps-region"
                value={draft.region}
                disabled={locked}
                aria-label={t('admin.platformStorage.region')}
                {...errorAria('region', 'ps-region-error')}
                onChange={(event) => patch('region', event.target.value)}
              />
              {errorText('region', 'ps-region-error')}
            </FieldRow>
            <FieldRow label={t('admin.platformStorage.pathPrefix')} htmlFor="ps-prefix">
              <Input
                id="ps-prefix"
                value={draft.pathPrefix}
                disabled={locked}
                onChange={(event) => patch('pathPrefix', event.target.value)}
              />
            </FieldRow>
            {draft.driver === 's3' ? (
              <>
                <FieldRow label={t('admin.platformStorage.s3Preset')} htmlFor="ps-s3-preset">
                  <Select
                    aria-label={t('admin.platformStorage.s3Preset')}
                    value={draft.s3Preset}
                    disabled={locked}
                    options={S3_PRESETS.map((option) => ({
                      value: option.value,
                      label: t(option.labelKey),
                    }))}
                    onValueChange={(next) => patch('s3Preset', next)}
                  />
                </FieldRow>
                <FieldRow label={t('admin.platformStorage.pathStyle')}>
                  <Switch
                    checked={draft.pathStyle}
                    disabled={locked}
                    {...errorAria('pathStyle', 'ps-path-style-error')}
                    onCheckedChange={(next) => patch('pathStyle', next)}
                  />
                  {errorText('pathStyle', 'ps-path-style-error')}
                </FieldRow>
              </>
            ) : null}
          </div>
        </div>
      ) : null}

      <div className="flex flex-col gap-3">
        <p className="text-label font-semibold uppercase tracking-[var(--ls-caps)] text-muted">
          {t('admin.platformStorage.section.publicAccess')}
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <FieldRow label={t('admin.platformStorage.publicBaseURL')} htmlFor="ps-public-url">
            <Input
              id="ps-public-url"
              value={draft.publicBaseURL}
              disabled={locked}
              aria-label={t('admin.platformStorage.publicBaseURL')}
              {...errorAria('publicBaseURL', 'ps-public-url-error')}
              onChange={(event) => patch('publicBaseURL', event.target.value)}
            />
            {errorText('publicBaseURL', 'ps-public-url-error')}
          </FieldRow>
          <FieldRow label={t('admin.platformStorage.cdnBaseURL')} htmlFor="ps-cdn-url">
            <Input
              id="ps-cdn-url"
              value={draft.cdnBaseURL}
              disabled={locked}
              aria-label={t('admin.platformStorage.cdnBaseURL')}
              {...errorAria('cdnBaseURL', 'ps-cdn-url-error')}
              onChange={(event) => patch('cdnBaseURL', event.target.value)}
            />
            {errorText('cdnBaseURL', 'ps-cdn-url-error')}
          </FieldRow>
          <FieldRow label={t('admin.platformStorage.cdnAuthMode')} htmlFor="ps-cdn-auth">
            <Select
              aria-label={t('admin.platformStorage.cdnAuthMode')}
              value={draft.cdnAuthMode}
              disabled={locked}
              options={CDN_AUTH_MODES.map((option) => ({
                value: option.value,
                label: t(option.labelKey),
              }))}
              onValueChange={(next) => patch('cdnAuthMode', next)}
            />
          </FieldRow>
          <FieldRow label={t('admin.platformStorage.requireCDN')}>
            <Switch
              checked={draft.requireCDN}
              disabled={locked}
              onCheckedChange={(next) => patch('requireCDN', next)}
            />
          </FieldRow>
          <FieldRow label={t('admin.platformStorage.allowPrivateProxy')}>
            <Switch
              checked={draft.allowPrivateProxy}
              disabled={locked}
              onCheckedChange={(next) => patch('allowPrivateProxy', next)}
            />
          </FieldRow>
        </div>
      </div>

      {showRemoteLocation ? (
        <div className="flex flex-col gap-3">
          <p className="text-label font-semibold uppercase tracking-[var(--ls-caps)] text-muted">
            {t('admin.platformStorage.section.credentials')}
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            <FieldRow label={t('admin.platformStorage.accessKeyID')} htmlFor="ps-access-key-id">
              <Input
                id="ps-access-key-id"
                autoComplete="off"
                value={draft.accessKeyID}
                disabled={locked}
                aria-label={t('admin.platformStorage.accessKeyID')}
                {...errorAria('accessKeyID', 'ps-access-key-id-error')}
                onChange={(event) => patch('accessKeyID', event.target.value)}
              />
              {errorText('accessKeyID', 'ps-access-key-id-error')}
            </FieldRow>
            <FieldRow
              label={t('admin.platformStorage.accessKeySecret')}
              hint={config.hasAccessKeySecret ? t('admin.platformStorage.credentialConfigured') : undefined}
              htmlFor="ps-access-key-secret"
            >
              <Input
                id="ps-access-key-secret"
                type="password"
                autoComplete="new-password"
                value={draft.accessKeySecret}
                disabled={locked}
                onChange={(event) => patch('accessKeySecret', event.target.value)}
              />
            </FieldRow>
            {showSessionToken ? (
              <FieldRow
                label={t('admin.platformStorage.sessionToken')}
                hint={config.hasSessionToken ? t('admin.platformStorage.sessionTokenConfigured') : undefined}
                htmlFor="ps-session-token"
              >
                <Input
                  id="ps-session-token"
                  type="password"
                  autoComplete="new-password"
                  value={draft.sessionToken}
                  disabled={locked}
                  onChange={(event) => patch('sessionToken', event.target.value)}
                />
              </FieldRow>
            ) : null}
          </div>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        {config.testedDigest ? (
          <Tag tone="success">
            {t('admin.platformStorage.testedDigest')}: {config.testedDigest}
          </Tag>
        ) : null}
        {config.testedAt ? (
          <Tag tone="default">
            {t('admin.platformStorage.testedAt')}: {formatStorageDate(config.testedAt)}
          </Tag>
        ) : null}
        {probe ? (
          <Tag tone={probe.ok ? 'success' : 'danger'}>
            {probe.ok
              ? t('admin.platformStorage.probeSuccessTag')
              : t('admin.platformStorage.probeFailedTag')}
          </Tag>
        ) : null}
        <span className="text-caption text-muted">
          {updatedAtLabel}
          {config.updatedBy ? ` · ${t('admin.platformStorage.updatedBy', { by: config.updatedBy })}` : ''}
        </span>
      </div>

      {notice ? (
        <Notice tone={notice.tone as NoticeTone}>
          {t(notice.messageKey, notice.params)}
          {notice.detail ? `: ${notice.detail}` : ''}
        </Notice>
      ) : null}

      {dirty ? <Notice tone="warning">{t('admin.platformStorage.dirtyHint')}</Notice> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button variant="default" size="sm" disabled={locked || !dirty} onClick={ctrl.save}>
          {t('admin.platformStorage.save')}
        </Button>
        <Button variant="outline" size="sm" disabled={locked} onClick={ctrl.test}>
          {t('admin.platformStorage.probe')}
        </Button>
        <Button variant="ghost" size="sm" disabled={locked || !dirty} onClick={ctrl.reset}>
          {t('admin.platformStorage.reset')}
        </Button>
      </div>
    </div>
  )
}
