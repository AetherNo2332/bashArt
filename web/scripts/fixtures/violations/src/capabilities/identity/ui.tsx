// G30 negative: capability packages carry no view duty: no .tsx, no React import, no JSX.
import { useState } from 'react'

export function IdentityPanel() {
  const [text] = useState('x')
  return <div>{text}</div>
}
