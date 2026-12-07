const ignoredFolderParts = new Set(['.git', 'node_modules', '.ssh', '.aws', '.gnupg', '.kube', '.docker', '.secrets', 'secrets'])
const credentialNames = new Set(['.npmrc', '.pypirc', '.netrc', '.envrc', '.git-credentials', 'credentials.json', 'service-account.json'])
const systemFileNames = new Set(['.ds_store', 'thumbs.db'])

export function skipProjectFolderFile(path: string): boolean {
  const parts = path.toLowerCase().split('/')
  const name = parts.at(-1) ?? ''
  if (parts.some(part => ignoredFolderParts.has(part)) || systemFileNames.has(name)) return true
  if (/^\.env(?:\.|$)/.test(name)) return !/\.(example|sample|template|dist)$/.test(name)
  return credentialNames.has(name) || /^(?:id_rsa|id_ecdsa|id_ed25519|id_dsa)$|\.(?:key|p12|pfx|pem)$/.test(name)
}
