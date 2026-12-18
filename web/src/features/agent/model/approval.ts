import type { TagTone } from '@/shared/ui/tag'
import type { ApprovalObject } from './types'

/**
 * 审批卡纯投影：可否同意、已决计数、操作枚举 → 文案 key / 语义色。
 * 决定提交与理由收集在 hooks / ui 层；本文件不碰 React、i18n 与端口。
 */

/** 是否可以点主同意按钮：已接入、未在提交中、且所有带 opId 的对象都已逐项决定。 */
export function approvalCanApprove(
  objects: readonly ApprovalObject[],
  connected: boolean,
  submitting = false,
): boolean {
  if (!connected || submitting) return false
  return !objects.some((object) => object.opId && object.decision === 'pending')
}

/** 已逐项决定（允许 / 跳过）的对象数。 */
export function approvalDecidedCount(objects: readonly ApprovalObject[]): number {
  return objects.filter((object) => object.decision !== 'pending').length
}

const OPERATION_LABEL_KEYS: Record<string, string> = {
  add_node: 'agent.approval.op.add_node',
  update_node: 'agent.approval.op.update_node',
  delete_node: 'agent.approval.op.delete_node',
  duplicate_node: 'agent.approval.op.duplicate_node',
  connect_nodes: 'agent.approval.op.connect_nodes',
  delete_connection: 'agent.approval.op.delete_connection',
  update_connection: 'agent.approval.op.update_connection',
  set_parent: 'agent.approval.op.set_parent',
  replace_text: 'agent.approval.op.replace_text',
  reorder_nodes: 'agent.approval.op.reorder_nodes',
  reorder_rows: 'agent.approval.op.reorder_rows',
  arrange_nodes: 'agent.approval.op.arrange_nodes',
  generate_media: 'agent.approval.op.generate_media',
  create_storyboard: 'agent.approval.op.create_storyboard',
  edit_storyboard: 'agent.approval.op.edit_storyboard',
  edit_drawing: 'agent.approval.op.edit_drawing',
  bind_asset: 'agent.approval.op.bind_asset',
  create_character: 'agent.approval.op.create_character',
  plan_step: 'agent.approval.op.plan_step',
  director_read: 'agent.approval.op.director_read',
  director_preview: 'agent.approval.op.director_preview',
}

/** 操作枚举 → i18n key；未知操作回落通用业务操作。 */
export function approvalOperationLabelKey(operation?: string): string {
  if (operation && OPERATION_LABEL_KEYS[operation]) return OPERATION_LABEL_KEYS[operation]
  return 'agent.approval.op.unknown'
}

const CREATE_OPS = new Set([
  'add_node',
  'duplicate_node',
  'create_storyboard',
  'create_character',
  'bind_asset',
])
const CONNECT_OPS = new Set(['connect_nodes'])
const MEDIA_OPS = new Set(['generate_media'])

/** 操作语义 → 标签色阶（纯语义映射；具体色值由 token 决定）。 */
export function approvalOpTone(operation?: string): TagTone {
  if (operation && CREATE_OPS.has(operation)) return 'success'
  if (operation && CONNECT_OPS.has(operation)) return 'warning'
  if (operation && MEDIA_OPS.has(operation)) return 'info'
  return 'default'
}
