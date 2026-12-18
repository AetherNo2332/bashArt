export function useIntervalPoll() {
  const timer = setInterval(() => undefined, 1000)
  void timer
}

export function useRecursivePoll() {
  const tick = () => {
    setTimeout(tick, 1000)
  }
  tick()
  void tick
}

export const pollingQueryOptions = { refetchInterval: 5000 }