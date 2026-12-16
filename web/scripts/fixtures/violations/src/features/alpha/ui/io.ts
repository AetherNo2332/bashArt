export async function load(url: string): Promise<unknown> {
  const response = await fetch(url)
  const cached = localStorage.getItem(url)
  return cached ?? response
}