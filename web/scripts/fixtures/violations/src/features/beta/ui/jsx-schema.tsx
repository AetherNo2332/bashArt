import { z } from 'zod'

const commandSchema = z.object({ canvasId: z.string() })

export function CommandForm({ raw }: { raw: string }) {
  const parsed = commandSchema.safeParse(JSON.parse(raw))
  return <pre>{String(parsed.success)}</pre>
}