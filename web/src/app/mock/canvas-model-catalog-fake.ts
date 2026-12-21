import type {
  CanvasModelCapability,
  CanvasModelCatalogPort,
  CanvasModelChoice,
} from '@/features/canvas'

/**
 * 开发期 fake 模型目录 / 模型能力（仅 DEV fake 分支动态 import）。
 * 形状与真实适配器一致；内容只用于本地演示，不代表任何真实模型能力。
 */
const CHOICES: readonly CanvasModelChoice[] = [
  { ref: 'demo-image', id: 'lm-demo-image', code: 'demo-image', name: 'Demo Image', capability: 'image', enabled: true },
  { ref: 'demo-video', id: 'lm-demo-video', code: 'demo-video', name: 'Demo Video', capability: 'video', enabled: true },
  { ref: 'demo-audio', id: 'lm-demo-audio', code: 'demo-audio', name: 'Demo Audio', capability: 'audio', enabled: true },
]

const CAPABILITIES: Readonly<Record<string, CanvasModelCapability>> = {
  'demo-image': {
    modelRef: 'demo-image',
    capability: 'image',
    options: {
      ratio: { values: ['1:1', '16:9', '9:16', '4:3'], default: '1:1' },
      resolution: { values: ['1k', '2k'], default: '1k' },
      quality: { values: ['standard', 'high'], default: 'standard' },
    },
  },
  'demo-video': {
    modelRef: 'demo-video',
    capability: 'video',
    options: {
      ratio: { values: ['16:9', '9:16'], default: '16:9' },
      resolution: { values: ['720p', '1080p'], default: '720p' },
      quality: { values: ['standard', 'high'], default: 'standard' },
    },
  },
  'demo-audio': {
    modelRef: 'demo-audio',
    capability: 'audio',
    options: {
      voice: { values: ['alloy', 'verse'], default: 'alloy' },
    },
  },
}

export function createFakeCanvasModelCatalog(): CanvasModelCatalogPort {
  return {
    async listModels() {
      return [...CHOICES]
    },
    async capability(modelRef) {
      const capability = CAPABILITIES[modelRef]
      if (!capability) throw new Error(`fake model capability not found: ${modelRef}`)
      return capability
    },
  }
}