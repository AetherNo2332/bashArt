export const keys = {
  list: (user: string) => ['drama', user, 'works'] as const,
  detail: (user: string, id: string) => ['drama', user, 'work', id] as const,
  context: (user: string, id: string, e?: string) =>
    ['drama', user, 'context', id, ...(e ? [e] : [])] as const,
}
