export function Panel() {
  const load = async () => {
    const response = await fetch('/api/panel')
    return response.json()
  }
  return <button onClick={load}>load</button>
}