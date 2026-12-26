import { useCallback, useEffect, useRef, useState } from 'react'
import type { SkillStatusUpdateResult, SkillsPorts } from '../model/ports'
import type { SkillItem } from '../model/types'

export type SkillPublicationTargetStatus = 'draft' | 'published'

export type SkillPublicationSurface = 'page' | 'detail' | 'editor'

export type SkillPublicationAfterCommit = (
  skill: SkillItem,
  result: SkillStatusUpdateResult,
  signal: AbortSignal,
) => void | Promise<void>

export interface SkillPublicationAction {
  kind: 'publish' | 'withdraw'
  targetStatus: SkillPublicationTargetStatus
  labelKey: 'skills.status.publish' | 'skills.status.unpublish'
}

export interface SkillPublicationFailure {
  skillId: string
  surface: SkillPublicationSurface
}

export interface SkillPublication {
  pendingSkillId: string | null
  failure: SkillPublicationFailure | null
  updateStatus: (
    skill: SkillItem,
    targetStatus: SkillPublicationTargetStatus,
    surface: SkillPublicationSurface,
    afterCommit?: SkillPublicationAfterCommit,
  ) => Promise<SkillStatusUpdateResult | null>
  clearFailure: (surface?: SkillPublicationSurface) => void
}

/**
 * 作者发布 / 撤回入口的唯一资格判据：仅已接入、owner、user scope 且
 * 当前为可流转状态（draft ↔ published）的技能提供操作。disabled 归管理面，
 * 非 owner 与 marketplace / system 技能没有作者状态动作。
 */
export function skillPublicationActionFor(
  skill: Pick<SkillItem, 'isOwner' | 'kind' | 'status'>,
  available: boolean,
): SkillPublicationAction | null {
  if (!available || !skill.isOwner || skill.kind !== 'user') return null
  if (skill.status === 'draft') {
    return {
      kind: 'publish',
      targetStatus: 'published',
      labelKey: 'skills.status.publish',
    }
  }
  if (skill.status === 'published') {
    return {
      kind: 'withdraw',
      targetStatus: 'draft',
      labelKey: 'skills.status.unpublish',
    }
  }
  return null
}

/**
 * 技能发布状态写会话：唯一入口调用 `ports.updateSkillStatus`，以技能快照的
 * `revision` 作为 `expectedRevision`；同一时刻只允许一个发布写飞行，成功后
 * 在仍保持 pending 的状态下等待调用方刷新详情 / 编辑抽屉，避免用旧 revision
 * 重复提交。失败只记录失败面，不伪造成功或本地改写技能状态。
 */
export function useSkillPublication(ports: SkillsPorts): SkillPublication {
  const [pendingSkillId, setPendingSkillId] = useState<string | null>(null)
  const [failure, setFailure] = useState<SkillPublicationFailure | null>(null)
  const mountedRef = useRef(true)
  const inFlightRef = useRef(false)
  const operationRef = useRef(0)
  const controllerRef = useRef<AbortController | null>(null)
  const portsRef = useRef(ports)

  useEffect(() => {
    mountedRef.current = true
    if (portsRef.current !== ports) {
      portsRef.current = ports
      operationRef.current += 1
      inFlightRef.current = false
      controllerRef.current?.abort()
      controllerRef.current = null
      setPendingSkillId(null)
      setFailure(null)
    }
    return () => {
      mountedRef.current = false
      operationRef.current += 1
      inFlightRef.current = false
      controllerRef.current?.abort()
      controllerRef.current = null
    }
  }, [ports])

  const clearFailure = useCallback((surface?: SkillPublicationSurface) => {
    setFailure((previous) => {
      if (previous === null) return previous
      if (surface !== undefined && previous.surface !== surface) return previous
      return null
    })
  }, [])

  const updateStatus = useCallback(
    async (
      skill: SkillItem,
      targetStatus: SkillPublicationTargetStatus,
      surface: SkillPublicationSurface,
      afterCommit?: SkillPublicationAfterCommit,
    ): Promise<SkillStatusUpdateResult | null> => {
      const action = skillPublicationActionFor(skill, ports.available)
      if (
        action === null ||
        action.targetStatus !== targetStatus ||
        !mountedRef.current ||
        inFlightRef.current
      ) {
        return null
      }

      const operation = ++operationRef.current
      const controller = new AbortController()
      controllerRef.current = controller
      inFlightRef.current = true
      setPendingSkillId(skill.id)
      setFailure(null)

      try {
        const result = await ports.updateSkillStatus(
          skill.id,
          action.targetStatus,
          skill.revision,
          controller.signal,
        )
        if (
          !mountedRef.current ||
          operationRef.current !== operation ||
          controller.signal.aborted
        ) {
          return null
        }
        if (afterCommit) {
          try {
            await afterCommit(skill, result, controller.signal)
          } catch {
            // 状态写入已由服务端确认；后续刷新失败不冒充当次写入失败，也不保留旧快照。
          }
        }
        if (
          !mountedRef.current ||
          operationRef.current !== operation ||
          controller.signal.aborted
        ) {
          return null
        }
        return result
      } catch {
        if (
          mountedRef.current &&
          operationRef.current === operation &&
          !controller.signal.aborted
        ) {
          setFailure({ skillId: skill.id, surface })
        }
        return null
      } finally {
        if (operationRef.current === operation) {
          inFlightRef.current = false
          if (controllerRef.current === controller) controllerRef.current = null
          if (mountedRef.current) {
            setPendingSkillId((current) => (current === skill.id ? null : current))
          }
        }
      }
    },
    [ports],
  )

  return { pendingSkillId, failure, updateStatus, clearFailure }
}
