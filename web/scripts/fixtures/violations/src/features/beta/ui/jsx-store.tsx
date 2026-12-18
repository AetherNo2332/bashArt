import { create } from 'zustand'

interface PanelState {
  open: boolean
}

const usePanelStore = create<PanelState>()(() => ({ open: false }))

export function Panel() {
  const open = usePanelStore((state) => state.open)
  return <div data-open={open} />
}