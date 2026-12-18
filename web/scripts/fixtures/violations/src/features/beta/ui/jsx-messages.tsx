const labels = {
  'zh-CN': { title: 'beta' },
  'en-US': { title: 'beta' },
}

export function Title() {
  return <h1>{labels['zh-CN'].title}</h1>
}