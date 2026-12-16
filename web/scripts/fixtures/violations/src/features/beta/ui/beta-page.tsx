export function BetaPage({ result }: { result: { reason?: string } }) {
  if (result.reason === 'invalid_command') return <p>invalid</p>
  if (result.reason === 'entity_deleted') return <p>gone</p>
  return <p>ok</p>
}