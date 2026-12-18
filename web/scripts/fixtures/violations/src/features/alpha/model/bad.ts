import { useState } from 'react'

export function BadModel() {
  const [value] = useState(0)
  return { value }
}

export const hardcoded = '这里写死的中文'