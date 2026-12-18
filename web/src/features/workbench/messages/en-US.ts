/**
 * workbench 域唯一文案落点（en-US，与 zh-CN key 及占位符一致）。
 * 只放译文，不放逻辑。
 */
const messages = {
  'workbench.common.close': 'Close',
  'workbench.common.retry': 'Retry',
  'workbench.common.cancel': 'Cancel',
  'workbench.common.refresh': 'Refresh',

  'workbench.page.title.image': 'Image Workbench',
  'workbench.page.title.video': 'Video Workbench',
  'workbench.page.subtitle.image': 'Pick a scene and references, describe the image, and generate',
  'workbench.page.subtitle.video': 'Pick a scene and references, describe the shot, and generate video',
  'workbench.page.tab.compose': 'Compose',
  'workbench.page.tab.gallery': 'Works',

  'workbench.scene.label': 'Scene',
  'workbench.scene.current': 'Current scene',
  'workbench.scene.openLibrary': 'All scenes',
  'workbench.scene.freeCreate': 'Free creation',

  'workbench.sceneLibrary.title': 'Scene Library',
  'workbench.sceneLibrary.searchPlaceholder': 'Search scene title or description',
  'workbench.sceneLibrary.allCategories': 'All categories',
  'workbench.sceneLibrary.emptyTitle': 'No scenes available',

  'workbench.reference.label': 'References',
  'workbench.reference.slot.firstFrame': 'First frame',
  'workbench.reference.slot.lastFrame': 'Last frame',
  'workbench.reference.slot.reference': 'Reference',
  'workbench.reference.chooseFromLibrary': 'Pick from asset library',
  'workbench.reference.emptySlot': 'No asset added',

  'workbench.prompt.label': 'Prompt',
  'workbench.prompt.placeholder': 'Describe the desired image; type @ to reference an asset',
  'workbench.prompt.remaining': '{count} characters left',
  'workbench.prompt.presets': 'Scene presets',
  'workbench.prompt.phraseTab.background': 'Background',
  'workbench.prompt.phraseTab.light': 'Light',
  'workbench.prompt.phraseTab.composition': 'Composition',
  'workbench.prompt.phraseTab.style': 'Style',
  'workbench.prompt.phraseTab.camera': 'Camera',
  'workbench.prompt.phraseTab.rhythm': 'Rhythm',
  'workbench.prompt.phraseTab.atmosphere': 'Atmosphere',
  'workbench.prompt.mentionEmpty': 'No asset available to reference',
  'workbench.prompt.mentionTrigger': 'Reference assets',

  'workbench.spec.model': 'Model',
  'workbench.spec.specification': 'Specification',
  'workbench.spec.audio': 'Generate audio',
  'workbench.spec.watermark': 'Watermark',

  'workbench.count.label': 'Count',
  'workbench.count.max': 'Up to {max} per batch',

  'workbench.footer.quoteUnavailable': 'Quote unavailable',
  'workbench.footer.quoteEstimate': 'Estimated {credits} credits',
  'workbench.footer.submit': 'Generate',
  'workbench.footer.submitGap': 'Generation and task pipeline are not connected yet',

  'workbench.gallery.filter.all': 'All',
  'workbench.gallery.filter.running': 'In progress',
  'workbench.gallery.filter.succeeded': 'Completed',
  'workbench.gallery.filter.failed': 'Failed',
  'workbench.gallery.searchPlaceholder': 'Search prompt, model, specification',
  'workbench.gallery.emptyTitle': 'No generation records yet',
  'workbench.gallery.emptyBody': 'Batch works will appear here after you submit a generation',
  'workbench.gallery.moreRecordsHint': 'Earlier records are available in the task center',
  'workbench.gallery.action.reuseParams': 'Reuse parameters',
  'workbench.gallery.action.copyPrompt': 'Copy prompt',
  'workbench.gallery.action.downloadAll': 'Download all',
  'workbench.gallery.action.more': 'More actions',

  'workbench.viewer.title': 'Work preview',
  'workbench.viewer.download': 'Download',
  'workbench.viewer.useAsReference': 'Use as reference',
  'workbench.viewer.makeVideo': 'Make video',
  'workbench.viewer.actionGap': 'Asset and output actions are not connected yet',

  'workbench.error.unavailable': 'Not connected yet',
  'workbench.error.validation': 'Invalid submission; please check and retry',
  'workbench.error.conflict': 'State changed; please refresh and retry',
  'workbench.error.not_found': 'Record not found or removed',
  'workbench.error.unknown': 'Operation failed; please try again later',
}

export default messages
