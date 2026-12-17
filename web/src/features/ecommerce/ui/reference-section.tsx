import { useT } from '@/i18n/react'
import type { MessageKey } from '@/i18n'
import { Button } from '@/shared/ui/button'
import { Segmented } from '@/shared/ui/segmented'
import { Tag } from '@/shared/ui/tag'
import { ComposerBlock } from './composer-block'
import type {
  EcommerceReferenceItem,
  EcommerceReferenceMethod,
  EcommerceReferenceRole,
} from '../model/types'
import { REFERENCE_METHODS } from '../model/types'
import { referenceCapacity } from '../model/rules'

const ROLE_KEYS: Record<EcommerceReferenceRole, MessageKey> = {
  mainImage: 'ecommerce.reference.role.mainImage',
  detail: 'ecommerce.reference.role.detail',
  sku: 'ecommerce.reference.role.sku',
  style: 'ecommerce.reference.role.style',
  logo: 'ecommerce.reference.role.logo',
  packaging: 'ecommerce.reference.role.packaging',
  competitor: 'ecommerce.reference.role.competitor',
  model: 'ecommerce.reference.role.model',
}

const METHOD_KEYS: Record<EcommerceReferenceMethod, MessageKey> = {
  product: 'ecommerce.reference.method.product',
  style: 'ecommerce.reference.method.style',
  detail: 'ecommerce.reference.method.detail',
}

/** 参考素材：八类角色槽位 + 参考方式三选；上传 / 选库走端口，未接入时 disabled。 */
export function ReferenceSection(props: {
  references: EcommerceReferenceItem[]
  method: EcommerceReferenceMethod
  unavailable: boolean
  onMethodChange: (method: EcommerceReferenceMethod) => void
  onPick: (role: EcommerceReferenceRole, refs: EcommerceReferenceItem['refs']) => void
}) {
  const t = useT()
  const { references, method, unavailable, onMethodChange, onPick } = props
  const remaining = referenceCapacity(references)

  return (
    <ComposerBlock
      title={t('ecommerce.reference.label')}
      hint={t('ecommerce.reference.capacity', { remaining })}
    >
      <Segmented
        aria-label={t('ecommerce.reference.methodLabel')}
        value={method}
        onValueChange={onMethodChange}
        options={REFERENCE_METHODS.map((value) => ({ value, label: t(METHOD_KEYS[value]!) }))}
      />

      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {references.map((item) => (
          <div
            key={item.role}
            className="flex flex-col gap-1.5 rounded-lg border border-line-subtle bg-surface px-3 py-2"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="text-caption font-medium text-fg">{t(ROLE_KEYS[item.role]!)}</span>
              <span className="text-caption text-faint">{item.refs.length}</span>
            </div>
            {item.refs.length > 0 ? (
              <div className="flex flex-wrap gap-1">
                {item.refs.map((ref) => (
                  <Tag key={ref.resourceId}>{ref.label}</Tag>
                ))}
              </div>
            ) : (
              <span className="text-caption text-faint">{t('ecommerce.reference.emptySlot')}</span>
            )}
            <Button
              variant="subtle"
              size="sm"
              disabled={unavailable}
              onClick={() => onPick(item.role, item.refs)}
            >
              {t('ecommerce.reference.pickFromLibrary')}
            </Button>
          </div>
        ))}
      </div>
      <p className="text-caption text-muted">{t('ecommerce.reference.pasteHint')}</p>
    </ComposerBlock>
  )
}
