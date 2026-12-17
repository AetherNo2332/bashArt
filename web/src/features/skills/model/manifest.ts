import type {
  PluginItem,
  PluginManifestField,
  PluginSettings,
} from './types'

/** 字段默认值按 kind 兜底（manifest 未给 defaultValue 时）。 */
function defaultForKind(kind: PluginManifestField['kind']): string | boolean | number {
  switch (kind) {
    case 'switch':
      return false
    case 'number':
      return 0
    default:
      return ''
  }
}

/** 归一化声明字段：补齐缺省项，保证前端按 kind 派生控件时无空值分叉。 */
export function normalizeManifestFields(
  fields: readonly PluginManifestField[],
): PluginManifestField[] {
  return fields.map((field) => ({
    key: field.key,
    label: field.label,
    kind: field.kind,
    options: field.options ?? [],
    required: field.required ?? false,
    defaultValue: field.defaultValue ?? null,
    placeholder: field.placeholder ?? '',
    help: field.help ?? '',
  }))
}

/** 由 manifest 声明构造空设置投影；值取声明默认值，未声明默认值按 kind 兜底。 */
export function emptyPluginSettings(plugin: PluginItem): PluginSettings {
  const values: Record<string, string | boolean | number> = {}
  for (const field of normalizeManifestFields(plugin.manifestFields)) {
    values[field.key] = field.defaultValue ?? defaultForKind(field.kind)
  }
  return { pluginId: plugin.id, values }
}
