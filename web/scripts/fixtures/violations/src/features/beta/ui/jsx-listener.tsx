import { useEffect } from 'react'

export function Dialog() {
  useEffect(() => {
    const onKeyDown = () => undefined
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])
  return <div role="dialog" />
}