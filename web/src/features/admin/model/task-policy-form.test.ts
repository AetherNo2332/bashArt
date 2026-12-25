import { describe, expect, test } from 'bun:test'
import { evaluateTaskPolicyForm, policyToForm, type TaskPolicyForm } from './task-policy-form'
import { TASK_POLICY_FIELDS } from './task-policy-fields'
import type { AdminTaskPolicy } from './types'

const POLICY: AdminTaskPolicy = {
  workerConcurrency: 8,
  activeTaskLimit: 5,
  imageTimeoutMinutes: 8,
  textTimeoutMinutes: 8,
  audioTimeoutMinutes: 8,
  videoTimeoutMinutes: 60,
  defaultTimeoutMinutes: 10,
}

describe('task.policy 表单求值', () => {
  test('快照 → 表单 → 策略往返不丢字段（0 表示缺省原样保留）', () => {
    const evaluation = evaluateTaskPolicyForm(policyToForm(POLICY))
    expect(evaluation.errors).toEqual({})
    expect(evaluation.policy).toEqual(POLICY)

    const absent = evaluateTaskPolicyForm({ ...policyToForm(POLICY), activeTaskLimit: '0' })
    expect(absent.errors).toEqual({})
    expect(absent.policy?.activeTaskLimit).toBe(0)
  })

  test('字段清单覆盖能力包元数据的全部叶子（区间 / 默认值随元数据下发）', () => {
    const form = policyToForm(POLICY) as Record<string, string>
    expect(Object.keys(form).sort()).toEqual(TASK_POLICY_FIELDS.map((field) => field.key).sort())
    const video = TASK_POLICY_FIELDS.find((field) => field.key === 'videoTimeoutMinutes')
    expect(video).toMatchObject({ min: 5, max: 9999, defaultValue: 60 })
  })

  test('空值 / 非整数 / 越界分别报 required / invalid / range，且不产出策略', () => {
    const form: TaskPolicyForm = {
      ...policyToForm(POLICY),
      workerConcurrency: ' ',
      activeTaskLimit: '1.5',
      videoTimeoutMinutes: '4',
    }
    const evaluation = evaluateTaskPolicyForm(form)
    expect(evaluation.policy).toBeNull()
    expect(evaluation.errors).toEqual({
      workerConcurrency: 'required',
      activeTaskLimit: 'invalid',
      videoTimeoutMinutes: 'range',
    })
  })

  test('区间上界放行、超上界拒绝（999 / 9999）', () => {
    const ok = evaluateTaskPolicyForm({
      ...policyToForm(POLICY),
      workerConcurrency: '999',
      activeTaskLimit: '999',
      defaultTimeoutMinutes: '9999',
    })
    expect(ok.errors).toEqual({})
    expect(ok.policy?.workerConcurrency).toBe(999)

    const over = evaluateTaskPolicyForm({
      ...policyToForm(POLICY),
      workerConcurrency: '1000',
      activeTaskLimit: '1000',
      defaultTimeoutMinutes: '10000',
    })
    expect(over.policy).toBeNull()
    expect(over.errors).toEqual({
      workerConcurrency: 'range',
      activeTaskLimit: 'range',
      defaultTimeoutMinutes: 'range',
    })
  })
})
