/**
 * 能力规格声明项 → 文案 key 的消费方策略表。
 *
 * 声明项名称（inputs / options / operations 的键）来自渠道来源规格；本模块只负责
 * 已知名称的展示文案映射，未登记的名称回退到原始键名，不在此补造第二份声明清单。
 */

import type { MessageKey } from '@/i18n'
import { normalizeSpecScalar } from '../../model/capability-specs'

const INPUT_LABEL_KEYS: Record<string, MessageKey> = {
  image: 'admin.logicalModel.label.input.image',
  mask: 'admin.logicalModel.label.input.mask',
  video: 'admin.logicalModel.label.input.video',
  audio: 'admin.logicalModel.label.input.audio',
}

const INPUT_UNIT_KEYS: Record<string, MessageKey> = {
  image: 'admin.logicalModel.unit.image',
  mask: 'admin.logicalModel.unit.mask',
  video: 'admin.logicalModel.unit.video',
  audio: 'admin.logicalModel.unit.audio',
}

const OPTION_LABEL_KEYS: Record<string, MessageKey> = {
  size: 'admin.logicalModel.label.option.size',
  quality: 'admin.logicalModel.label.option.quality',
  transparentBackground: 'admin.logicalModel.label.option.transparentBackground',
  count: 'admin.logicalModel.label.option.count',
  videoSeconds: 'admin.logicalModel.label.option.videoSeconds',
  vquality: 'admin.logicalModel.label.option.vquality',
  videoGenerateAudio: 'admin.logicalModel.label.option.videoGenerateAudio',
  videoWatermark: 'admin.logicalModel.label.option.videoWatermark',
  audioVoice: 'admin.logicalModel.label.option.audioVoice',
  audioFormat: 'admin.logicalModel.label.option.audioFormat',
  audioSpeed: 'admin.logicalModel.label.option.audioSpeed',
  audioInstructions: 'admin.logicalModel.label.option.audioInstructions',
}

const OPTION_UNIT_KEYS: Record<string, MessageKey> = {
  count: 'admin.logicalModel.unit.count',
  videoSeconds: 'admin.logicalModel.unit.videoSeconds',
  audioSpeed: 'admin.logicalModel.unit.audioSpeed',
}

const OPERATION_LABEL_KEYS: Record<string, MessageKey> = {
  text_to_image: 'admin.logicalModel.operation.text_to_image',
  image_to_image: 'admin.logicalModel.operation.image_to_image',
  text_to_video: 'admin.logicalModel.operation.text_to_video',
  image_to_video: 'admin.logicalModel.operation.image_to_video',
  reference_to_video: 'admin.logicalModel.operation.reference_to_video',
  audio_to_video: 'admin.logicalModel.operation.audio_to_video',
  extend: 'admin.logicalModel.operation.extend',
  inpaint: 'admin.logicalModel.operation.inpaint',
  replace_element: 'admin.logicalModel.operation.replace_element',
  camera_motion: 'admin.logicalModel.operation.camera_motion',
  style_transfer: 'admin.logicalModel.operation.style_transfer',
  text_to_audio: 'admin.logicalModel.operation.text_to_audio',
}

function lookup(table: Record<string, MessageKey>, name: string): MessageKey | undefined {
  return table[name]
}

export function labelKeyForInput(name: string): MessageKey | undefined {
  return lookup(INPUT_LABEL_KEYS, name)
}

export function unitKeyForInput(name: string): MessageKey | undefined {
  return lookup(INPUT_UNIT_KEYS, name)
}

export function labelKeyForOption(name: string): MessageKey | undefined {
  return lookup(OPTION_LABEL_KEYS, name)
}

export function unitKeyForOption(name: string): MessageKey | undefined {
  return lookup(OPTION_UNIT_KEYS, name)
}

export function labelKeyForOperation(operation: string): MessageKey | undefined {
  return lookup(OPERATION_LABEL_KEYS, operation)
}

/** 布尔 / 通配标量的展示文案 key；其余标量回退到字符串原值。 */
export function scalarLabelKey(value: unknown): MessageKey | undefined {
  if (value === true) return 'admin.logicalModel.scalar.true'
  if (value === false) return 'admin.logicalModel.scalar.false'
  if (normalizeSpecScalar(value) === '*') return 'admin.logicalModel.scalar.wildcard'
  return undefined
}

/** 标量比较键：区分布尔 / 数字 / 字符串，避免 `1` 与 `"1"` 混选。 */
export function scalarKey(value: unknown): string {
  const normalized = normalizeSpecScalar(value)
  return `${typeof normalized}:${String(normalized)}`
}
