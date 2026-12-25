const JSON_ONLY_FIELDS = [
  { key: 'payload', labelKey: 'admin.field.payload', kind: 'json' },
]

export const ADMIN_CONFIGS = [
  {
    id: 'alpha',
    group: 'F',
    route: '/admin/alpha',
    titleKey: 'admin.config.alpha.title',
    policyKey: 'runtime_policy',
    fields: JSON_ONLY_FIELDS,
  },
  {
    id: 'alpha',
    group: 'F',
    route: '/admin/alpha',
    titleKey: 'admin.config.alpha.title',
  },
]
