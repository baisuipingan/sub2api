const plainTextExtensions = ['.txt', '.md', '.json', '.csv'] as const
export const webSourceExtensions = ['.js', '.mjs', '.cjs', '.jsx', '.ts', '.tsx', '.css'] as const
export const workbenchTextExtensions = [...plainTextExtensions, '.html', '.htm', ...webSourceExtensions]

export function isWorkbenchTextFile(name: string) {
  const extension = name.slice(name.lastIndexOf('.')).toLowerCase()
  return workbenchTextExtensions.some(value => value === extension)
}

const projectTextExtensions = new Set([
  '.bash', '.cfg', '.conf', '.go', '.ini', '.log', '.markdown', '.ps1', '.py', '.rb', '.rs', '.sh', '.sql',
  '.toml', '.tsv', '.vue', '.xml', '.yaml', '.yml', '.zsh',
])
const projectTextNames = new Set([
  '.dockerignore', '.editorconfig', '.gitattributes', '.gitignore', 'dockerfile', 'license', 'makefile', 'readme',
])

export function isWorkbenchProjectTextFile(path: string) {
  const name = (path.split('/').at(-1) ?? '').toLowerCase()
  const extension = /\.[^.]+$/.exec(name)?.[0] ?? ''
  return isWorkbenchTextFile(name) || projectTextExtensions.has(extension) || projectTextNames.has(name) ||
    /^\.env\.(example|sample|template|dist)$/.test(name)
}
