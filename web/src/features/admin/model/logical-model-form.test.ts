import { describe, expect, test } from 'bun:test'
import {
  emptyCapabilitySpec, filterLogicalModels, logicalModelDraftFromDetail,
  newLogicalModelDraft, pageLogicalModels, parseCapabilitySpec, parseJsonObject,
  simulationIntentFromDetail, simulationInputRows, validateLogicalModelDraft, validateSimulationIntent,
} from './logical-model-form'
import type { LogicalModelDetailView } from './types'

const specJson = (operation = 'text_to_image') => JSON.stringify({ version: 1, capability: 'image', operations: [operation], inputs: { image: { min: 0, max: 2 } }, options: { size: { values: ['1K', '2K'] } } })

function detail(): LogicalModelDetailView {
  return {
    model: { id: 'm', code: 'image', name: 'Image', icon: '', description: '', capability: 'image', enabled: true, sortOrder: 0, pricePolicy: 'channel', billingMode: 'fixed_request', unitPriceMicrocredits: 10, inputTokenPriceMicrocredits: 0, outputTokenPriceMicrocredits: 0, cachedTokenPriceMicrocredits: 0, cacheWriteTokenPriceMicrocredits: 0, revisionSequence: 1, activeRevisionId: 'r', updatedAt: '' },
    revision: { id: 'r', version: 1, capabilitySpec: { version: 1, capability: 'image', operations: ['text_to_image'], inputs: { image: { min: 0, max: 2 } }, options: { size: { values: ['1K', '2K'] } } }, defaultOptions: { size: '1K' } },
    routeAvailable: true,
    routeError: '',
    capabilitySourceError: '',
    routes: [{ id: 'route', revisionId: 'r', channelModelId: 'cm', channelId: 'ch', enabled: true, priority: 0, weight: 1, channelEnabled: true, channelModelEnabled: true, capabilityConflict: false, reason: '' }],
    priceSkus: [{ id: 's', code: 'std', name: 'Std', selectorKey: '', selector: {}, billingMode: 'fixed_request', unitPrice: 10, inputPrice: 0, outputPrice: 0, cachedPrice: 0, priority: 0, enabled: true }],
  }
}

describe('logical model form', () => {
  test('new draft uses image and a valid default spec', () => {
    const draft = newLogicalModelDraft()
    expect(draft.capability).toBe('image')
    expect(parseCapabilitySpec(draft.capabilitySpecJson)?.operations[0]).toBe('text_to_image')
  })
  test('new enabled draft without routes is rejected', () => {
    expect(validateLogicalModelDraft(newLogicalModelDraft()).some((e) => e.reason === 'empty_routes')).toBe(true)
  })
  test('missing identity fields are rejected', () => {
    const errors = validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false })
    expect(errors.filter((e) => e.reason === 'required')).toHaveLength(2)
  })
  test('invalid capability JSON is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: '{' }).some((e) => e.field === 'capabilitySpecJson')).toBe(true)
  })
  test('spec capability must match selected capability', () => {
    const draft = { ...newLogicalModelDraft(), enabled: false, capability: 'video' }
    expect(validateLogicalModelDraft(draft).some((e) => e.reason === 'invalid_shape')).toBe(true)
  })
  test('reversed input range is rejected', () => {
    const draft = { ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: JSON.stringify({ ...emptyCapabilitySpec('image'), inputs: { image: { min: 2, max: 1 } } }) }
    expect(validateLogicalModelDraft(draft).some((e) => e.field === 'inputs.image')).toBe(true)
  })
  test('negative input range is rejected', () => {
    const draft = { ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: JSON.stringify({ ...emptyCapabilitySpec('image'), inputs: { image: { min: -1, max: 1 } } }) }
    expect(validateLogicalModelDraft(draft).some((e) => e.reason === 'invalid_range')).toBe(true)
  })
  test('invalid default JSON is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, defaultOptionsJson: '[]' }).some((e) => e.field === 'defaultOptionsJson')).toBe(true)
  })
  test('valid populated draft passes', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), name: 'N', code: 'n', capabilitySpecJson: specJson(), defaultOptionsJson: '{"size":"1K"}', routes: [{ logicalModelRevisionId: 'r', channelModelId: 'cm', enabled: true, priority: 0, weight: 1 }] })).toEqual([])
  })
  test('zero weight route is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, routes: [{ logicalModelRevisionId: 'r', channelModelId: 'cm', enabled: true, priority: 0, weight: 0 }] }).some((e) => e.field === 'routes')).toBe(true)
  })
  test('SKU selector must be an object', () => {
    const d = logicalModelDraftFromDetail(detail())
    d.priceSkus[0]!.selectorJson = '[]'
    expect(validateLogicalModelDraft(d).some((e) => e.reason === 'invalid_sku')).toBe(true)
  })
  test('detail conversion retains price and revision facts', () => {
    const d = logicalModelDraftFromDetail(detail())
    expect(d.unitPriceMicrocredits).toBe(10)
    expect(d.routes[0]?.logicalModelRevisionId).toBe('r')
    expect(d.priceSkus[0]?.unitPriceMicrocredits).toBe(10)
  })
  test('undeclared default option key is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: specJson(), defaultOptionsJson: '{"unknown":"x"}' }).some((e) => e.reason === 'unsupported_default')).toBe(true)
  })
  test('wildcard default is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: specJson(), defaultOptionsJson: '{"size":"*"}' }).some((e) => e.reason === 'unsupported_default')).toBe(true)
  })
  test('declared option outside allowed values is rejected', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: specJson(), defaultOptionsJson: '{"size":"4K"}' }).some((e) => e.reason === 'unsupported_default')).toBe(true)
  })
  test('declared option with an allowed value passes', () => {
    expect(validateLogicalModelDraft({ ...newLogicalModelDraft(), enabled: false, capabilitySpecJson: specJson(), defaultOptionsJson: '{"size":"2K"}' }).some((e) => e.reason === 'unsupported_default')).toBe(false)
  })
  test('simulation intent initializes first operation and minimum inputs', () => {
    expect(simulationIntentFromDetail(detail())).toEqual({ capability: 'image', operation: 'text_to_image', input: { image: 0 } })
  })
  test('simulation without revision has no intent', () => {
    const d = detail(); delete d.revision
    expect(simulationIntentFromDetail(d)).toBeNull()
  })
  test('simulation rejects unknown operation', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'x', input: {} })).toBe('operation'))
  test('simulation rejects negative input', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'text_to_image', input: { image: -1 } })).toBe('input.image'))
  test('simulation rejects missing declared input', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'text_to_image', input: {} })).toBe('input.image'))
  test('simulation rejects undeclared input key', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'text_to_image', input: { image: 1, other: 0 } })).toBe('input.other'))
  test('simulation rejects non-integer input', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'text_to_image', input: { image: 1.5 } })).toBe('input.image'))
  test('simulation rejects out-of-range input', () => expect(validateSimulationIntent(parseCapabilitySpec(specJson())!, { capability: 'image', operation: 'text_to_image', input: { image: 3 } })).toBe('input.image'))
  test('simulation input rows derive min/max and default from spec declaration', () => {
    const spec = parseCapabilitySpec(specJson())!
    expect(simulationInputRows(spec)).toEqual([{ name: 'image', min: 0, max: 2, step: 1, defaultValue: 0 }])
  })
  test('search matches name, code and capability case-insensitively', () => {
    const rows = [{ name: 'Hero', code: 'h1', capability: 'video' }, { name: 'Other', code: 'x', capability: 'image' }]
    expect(filterLogicalModels(rows, 'HERO')).toHaveLength(1)
    expect(filterLogicalModels(rows, 'image')).toHaveLength(1)
    expect(filterLogicalModels(rows, '')).toHaveLength(2)
  })
  test('pagination slices without mutating rows', () => {
    const rows = [1, 2, 3]; expect(pageLogicalModels(rows, 2, 2)).toEqual([3]); expect(rows).toEqual([1, 2, 3])
  })
  test('JSON object parser rejects primitives and arrays', () => { expect(parseJsonObject('null')).toBeNull(); expect(parseJsonObject('1')).toBeNull() })
})
