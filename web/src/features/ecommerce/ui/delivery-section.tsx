import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ComposerBlock } from './composer-block'

/** 交付导出：ZIP / 长图 / 商品视频 / 下一组 / 资产库；导出链路未接入时 disabled。 */
export function DeliverySection(props: {
  currentRoundId: string | null
  unavailable: boolean
  onZip: (roundId: string) => void
  onLongImage: (roundId: string) => void
  onVideo: (roundId: string) => void
  onNextBatch: () => void
  onAssetLibrary: () => void
}) {
  const t = useT()
  const { currentRoundId, unavailable, onZip, onLongImage, onVideo, onNextBatch, onAssetLibrary } = props

  return (
    <ComposerBlock title={t('ecommerce.delivery.label')}>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        <Button
          variant="outline"
          size="md"
          disabled={unavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onZip(currentRoundId)}
        >
          {t('ecommerce.delivery.zip')}
        </Button>
        <Button
          variant="outline"
          size="md"
          disabled={unavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onLongImage(currentRoundId)}
        >
          {t('ecommerce.delivery.longImage')}
        </Button>
        <Button
          variant="outline"
          size="md"
          disabled={unavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onVideo(currentRoundId)}
        >
          {t('ecommerce.delivery.video')}
        </Button>
        <Button variant="subtle" size="md" disabled={unavailable} onClick={onNextBatch}>
          {t('ecommerce.delivery.nextBatch')}
        </Button>
        <Button variant="subtle" size="md" disabled={unavailable} onClick={onAssetLibrary}>
          {t('ecommerce.delivery.assetLibrary')}
        </Button>
      </div>
      <p className="text-caption text-faint">{t('ecommerce.delivery.gap')}</p>
    </ComposerBlock>
  )
}
