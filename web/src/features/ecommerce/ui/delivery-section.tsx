import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ComposerBlock } from './composer-block'

/** 交付导出：ZIP / 长图（交付轴）/ 商品视频 / 资产库（导航轴）/ 下一组；未接入时对应按钮 disabled。 */
export function DeliverySection(props: {
  currentRoundId: string | null
  deliveryUnavailable: boolean
  navigationUnavailable: boolean
  nextBatchDisabled: boolean
  onZip: (roundId: string) => void
  onLongImage: (roundId: string) => void
  onVideo: (roundId: string) => void
  onNextBatch: () => void
  onAssetLibrary: () => void
}) {
  const {
    currentRoundId,
    deliveryUnavailable,
    navigationUnavailable,
    nextBatchDisabled,
    onZip,
    onLongImage,
    onVideo,
    onNextBatch,
    onAssetLibrary,
  } = props
  const t = useT()

  return (
    <ComposerBlock title={t('ecommerce.delivery.label')}>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        <Button
          variant="outline"
          size="md"
          disabled={deliveryUnavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onZip(currentRoundId)}
        >
          {t('ecommerce.delivery.zip')}
        </Button>
        <Button
          variant="outline"
          size="md"
          disabled={deliveryUnavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onLongImage(currentRoundId)}
        >
          {t('ecommerce.delivery.longImage')}
        </Button>
        <Button
          variant="outline"
          size="md"
          disabled={navigationUnavailable || currentRoundId === null}
          onClick={() => currentRoundId !== null && onVideo(currentRoundId)}
        >
          {t('ecommerce.delivery.video')}
        </Button>
        <Button variant="subtle" size="md" disabled={nextBatchDisabled} onClick={onNextBatch}>
          {t('ecommerce.delivery.nextBatch')}
        </Button>
        <Button variant="subtle" size="md" disabled={navigationUnavailable} onClick={onAssetLibrary}>
          {t('ecommerce.delivery.assetLibrary')}
        </Button>
      </div>
      <p className="text-caption text-faint">{t('ecommerce.delivery.gap')}</p>
    </ComposerBlock>
  )
}
