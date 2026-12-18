export function forceLight(): void {
  localStorage.setItem('bashcanvas:theme', 'light')
  document.documentElement.dataset.theme = 'light'
  const query = window.matchMedia('(prefers-color-scheme: dark)')
  void query.matches
}