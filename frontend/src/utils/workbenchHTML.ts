export const workbenchHTMLMime = 'text/html'
export const maxWorkbenchHTMLPreviewBytes = 2 * 1024 * 1024

export function isWorkbenchHTML(name: string): boolean {
  return /\.html?$/i.test(name)
}
