const EXISTING_MAPPER = {
  toRow: () => ({}),
  toValue: () => ({}),
}

function mapperFor(scope: string) {
  switch (scope) {
    case 'site_appearance':
      return EXISTING_MAPPER
    case 'new_hardcoded_scope':
      return EXISTING_MAPPER
    default:
      return EXISTING_MAPPER
  }
}

export const mapperForFixture = mapperFor
