import type { ImageContent, Message } from '@earendil-works/pi-ai'
import { buildApiUrl } from '@/api/url'
import { imageInputEnabled, makeUserMessage, maxWorkbenchImageCount } from '../images'
import type { NativeCheckPoint } from '../protocol'
import { combineNativeSignals } from '../abort'
import { downloadNativeCloudFile } from './cloud'
import { remoteDeliveryVersion } from './deliveries'
import type { NativeSessionLease } from './index'

const maxHistoricalImageBytes = 512 * 1024
const maxAttachmentContextTurns = 3
const imageHydrationTimeoutMs = 12_000

export async function loadConversationImageInputs(
  lease: Pick<NativeSessionLease, 'listConversationFiles' | 'listFiles' | 'readFile'>,
  checkpoint: NativeCheckPoint,
  options: {
    signal: AbortSignal
    request(path: string, init: RequestInit): Promise<Response>
    cache: Map<string, ImageContent | null>
  },
): Promise<Message[]> {
  const { signal, request, cache } = options
  const messages = checkpoint.messages
  if (!checkpoint.policy.model.supports_vision) return messages
  const attachmentTurns = Object.entries(checkpoint.turnsByMessage ?? {})
    .filter(([, turn]) => turn.attachments?.length).reverse()
  if (!attachmentTurns.length) return messages

  const [files, manifest] = await Promise.all([lease.listFiles(), lease.listConversationFiles()])
  const local = new Map(files.map(file => [file.id, file]))
  const remote = new Map(manifest.map(file => [file.version_id, file]))
  const preceding = attachmentTurns.filter(([, turn]) => turn.attachments?.some(({ versionId }) =>
    imageInputEnabled(local.get(versionId)?.mime ?? remote.get(versionId)?.mime ?? ''))).slice(0, maxAttachmentContextTurns)
  const projected = messages.slice()
  const seen = new Set<string>()
  let images = 0
  let bytes = 0
  for (const [index, turn] of attachmentTurns) {
    const message = messages[Number(index)]
    if (message?.role !== 'user' || typeof message.content === 'string') continue
    const inMessage = message.content.filter(part => part.type === 'image')
    if (!inMessage.length) continue
    images += inMessage.length
    bytes += inMessage.reduce((total, part) => total + part.data.length, 0)
    for (const { versionId } of turn.attachments ?? []) seen.add(versionId)
  }
  for (const [index, turn] of preceding) {
    const position = Number(index)
    const message = messages[position]
    if (message?.role !== 'user') continue
    const content = typeof message.content === 'string'
      ? [{ type: 'text' as const, text: message.content }]
      : message.content.slice()
    if (content.some(part => part.type === 'image')) continue
    for (const { versionId } of turn.attachments ?? []) {
      if (images >= maxWorkbenchImageCount || bytes >= maxHistoricalImageBytes) return projected
      signal.throwIfAborted()
      const remoteFile = remote.get(versionId)
      const localFile = local.get(versionId)
      if (remoteFile?.state === 'revoked' || seen.has(versionId) || !imageInputEnabled(localFile?.mime ?? remoteFile?.mime ?? '')) continue
      seen.add(versionId)

      let image = cache.get(versionId)
      if (image === undefined) {
        try {
          let file: File
          if (localFile) {
            file = await lease.readFile(versionId)
          } else {
            if (remoteFile?.state !== 'synced') continue
            const transfer = combineNativeSignals([signal, AbortSignal.timeout(imageHydrationTimeoutMs)])
            const version = remoteDeliveryVersion(remoteFile)
            const cloudVersion = version.cloud!.versionId
            const access = await request(buildApiUrl(`/workbench/chat/resources/${encodeURIComponent(cloudVersion)}/access`), { signal: transfer })
            if (!access.ok) continue
            const grant = await access.json() as { data?: { url?: string } }
            if (!grant.data?.url) continue
            file = await downloadNativeCloudFile({ versionId: cloudVersion, name: version.name, mime: version.mime,
              bytes: version.bytes, sha256: version.sha256 }, grant.data.url, transfer)
          }
          const input = await makeUserMessage('', [file], signal)
          image = input.role === 'user' && typeof input.content !== 'string'
            ? input.content.find(part => part.type === 'image') ?? null
            : null
        } catch {
          signal.throwIfAborted()
          image = null
        }
        cache.set(versionId, image)
      }
      if (!image || bytes + image.data.length > maxHistoricalImageBytes) continue
      images++
      bytes += image.data.length
      content.push(image)
      projected[position] = { ...message, content }
    }
  }
  return projected
}
